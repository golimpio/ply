package plex

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

// fixtureDB builds a small Plex database on the real schema (testdata/plex-schema.sql,
// dumped from a live server) plus one artwork bundle, under a temp data dir, and
// returns the data dir. The rows are shaped like a real library's: new-agent
// plex:// guids with their external ids as tag_type 314 tags, watch state in
// metadata_item_settings by guid.
func fixtureDB(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	dbDir := filepath.Join(dir, "Plug-in Support", "Databases")
	if err := os.MkdirAll(dbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dbDir, "com.plexapp.plugins.library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema, err := os.ReadFile(filepath.Join("testdata", "plex-schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(schema)); err != nil {
		t.Fatalf("schema: %v", err)
	}
	exec := func(q string, args ...any) {
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO library_sections (id,name,section_type,agent) VALUES
		(1,'Films',1,'tv.plex.agents.movie'),(2,'Series',2,'tv.plex.agents.series')`)
	exec(`INSERT INTO section_locations (id,library_section_id,root_path) VALUES (1,1,'/media/Movies'),(2,2,'/media/TV')`)
	// movie 10: a legacy agent guid (the id is in the guid itself), watched partway.
	exec(`INSERT INTO metadata_items (id,library_section_id,metadata_type,guid,hash,title,year,user_thumb_url)
		VALUES (10,1,1,'com.plexapp.agents.imdb://tt0107302?lang=en','ffffffffffffffffffffffffffffffffffffffff','Kalifornia',1993,'metadata://posters/x')`)
	// movie 11: the new agent (plex:// guid, ids in tags), an uploaded poster with a bundle on disk.
	exec(`INSERT INTO metadata_items (id,library_section_id,metadata_type,guid,hash,title,year,user_thumb_url)
		VALUES (11,1,1,'plex://movie/5d776825880197001ec967c8','a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0','The Matrix',1999,'upload://posters/custom')`)
	// show 20, season 21, episode 22.
	exec(`INSERT INTO metadata_items (id,library_section_id,metadata_type,guid,hash,title,year)
		VALUES (20,2,2,'plex://show/abc','b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0','Breaking Bad',2008)`)
	exec(`INSERT INTO metadata_items (id,library_section_id,parent_id,"index",metadata_type,guid,title) VALUES (21,2,20,1,3,'plex://season/s1','Season 1')`)
	exec(`INSERT INTO metadata_items (id,library_section_id,parent_id,"index",metadata_type,guid,title,user_thumb_url)
		VALUES (22,2,21,1,4,'plex://episode/def','Pilot','metadata://posters/y')`)
	exec(`INSERT INTO media_items (id,metadata_item_id) VALUES (100,10),(101,11),(102,22)`)
	exec(`INSERT INTO media_parts (id,media_item_id,file) VALUES (1000,100,'/media/Movies/Kalifornia (1993).mkv'),
		(1001,101,'/media/Movies/The Matrix (1999).mkv'),
		(1002,102,'/media/TV/Breaking Bad/Season 01/Breaking Bad S01E01.mkv')`)
	// External ids are tag_type 314; tag 7 is a genre (tag_type 1) that only looks like one.
	exec(`INSERT INTO tags (id,tag,tag_type) VALUES (1,'tmdb://603',314),(2,'imdb://tt0133093',314),
		(3,'tmdb://1396',314),(4,'tvdb://81189',314),(5,'imdb://tt0959621',314),(7,'tmdb://999',1)`)
	exec(`INSERT INTO taggings (metadata_item_id,tag_id) VALUES (11,1),(11,2),(20,3),(20,4),(22,5),(10,7)`)
	// Watch state is per account and keyed by guid; account 2's row must be ignored.
	exec(`INSERT INTO metadata_item_settings (account_id,guid,rating,view_offset,view_count,last_viewed_at) VALUES
		(1,'com.plexapp.agents.imdb://tt0107302?lang=en',8.0,60000,1,1700000000),
		(1,'plex://episode/def',NULL,0,1,1700000001),
		(2,'plex://movie/5d776825880197001ec967c8',NULL,30000,3,1700000002)`)
	// The play history: a row for movie 11 there is not watch state.
	exec(`INSERT INTO metadata_item_views (account_id,guid,metadata_type,title,viewed_at)
		VALUES (1,'plex://movie/5d776825880197001ec967c8',1,'The Matrix',1700000003)`)

	// The custom poster bundle for movie 11: Uploads/posters/<file>.
	bundle := filepath.Join(dir, "Metadata", "Movies", "a", "1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0.bundle", "Uploads", "posters")
	if err := os.MkdirAll(bundle, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundle, "custom"), []byte{0xFF, 0xD8, 0xFF, 0xE0, 'p', 'o', 's', 't'}, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func itemByKey(items []Item, key string) (Item, bool) {
	for _, it := range items {
		if it.RatingKey == key {
			return it, true
		}
	}
	return Item{}, false
}

func TestDBItems(t *testing.T) {
	dir := fixtureDB(t)
	s, err := OpenDB(context.Background(), dir, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	items, err := s.Items(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	movie, ok := itemByKey(items, "10")
	if !ok {
		t.Fatal("movie 10 missing")
	}
	if movie.Kind != Movie || movie.Title != "Kalifornia" || movie.Year != 1993 {
		t.Errorf("movie = %+v", movie)
	}
	if movie.IDs.IMDb != "tt0107302" {
		t.Errorf("legacy imdb id = %q", movie.IDs.IMDb)
	}
	if len(movie.Files) != 1 || movie.Files[0] != "/media/Movies/Kalifornia (1993).mkv" {
		t.Errorf("movie files = %v", movie.Files)
	}
	if movie.Watch.OffsetMS != 60000 || movie.Watch.ViewCount != 1 || movie.Watch.LastViewed != 1700000000 || movie.Watch.UserRating != 8 {
		t.Errorf("movie watch = %+v", movie.Watch)
	}
	if movie.IDs.TMDB != 0 {
		t.Errorf("a genre tag was read as a TMDB id: %+v", movie.IDs)
	}

	// The new agent's ids come from the tag_type 314 tags.
	matrix, ok := itemByKey(items, "11")
	if !ok || matrix.IDs.TMDB != 603 || matrix.IDs.IMDb != "tt0133093" {
		t.Fatalf("movie 11 = %+v (ok=%v)", matrix, ok)
	}
	// Another account's state and the play history are not this account's watch
	// state (positive control: movie 10's row was read above).
	if matrix.Watch != (Watch{}) {
		t.Errorf("movie 11 watch = %+v, want none", matrix.Watch)
	}

	show, ok := itemByKey(items, "20")
	if !ok || show.Kind != Show || show.IDs.TMDB != 1396 || show.IDs.TVDB != 81189 {
		t.Fatalf("show = %+v (ok=%v)", show, ok)
	}
	season, ok := itemByKey(items, "21")
	if !ok || season.Kind != Season || season.Show != "Breaking Bad" || season.Season != 1 {
		t.Fatalf("season = %+v (ok=%v)", season, ok)
	}
	ep, ok := itemByKey(items, "22")
	if !ok || ep.Kind != Episode || ep.Show != "Breaking Bad" || ep.Season != 1 || ep.Episode != 1 || ep.IDs.IMDb != "tt0959621" {
		t.Fatalf("episode = %+v (ok=%v)", ep, ok)
	}
	if len(ep.Files) != 1 || ep.Files[0] != "/media/TV/Breaking Bad/Season 01/Breaking Bad S01E01.mkv" {
		t.Errorf("episode files = %v", ep.Files)
	}
	if ep.Watch.ViewCount != 1 || ep.Watch.OffsetMS != 0 {
		t.Errorf("episode watch = %+v, want watched", ep.Watch)
	}
}

func TestDBLibraries(t *testing.T) {
	dir := fixtureDB(t)
	s, err := OpenDB(context.Background(), dir, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	libs, err := s.Libraries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(libs) != 2 {
		t.Fatalf("libraries = %+v", libs)
	}
	byKey := map[string]Library{}
	for _, l := range libs {
		byKey[l.Key] = l
	}
	if l := byKey["1"]; l.Kind != Movie || len(l.Paths) != 1 || l.Paths[0] != "/media/Movies" {
		t.Errorf("movie library = %+v", l)
	}
	if l := byKey["2"]; l.Kind != Show || len(l.Paths) != 1 || l.Paths[0] != "/media/TV" {
		t.Errorf("show library = %+v", l)
	}
}

// writeArt puts an image file under the Plex data dir.
func writeArt(t *testing.T, dir string, rel string, b []byte) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// Art reads the very file the selection's URL names (verified on a real server):
// metadata:// in the bundle's Contents/_combined, upload:// in its Uploads, media://
// under Media/localhost; a season's and an episode's in their show's bundle.
func TestDBArt(t *testing.T) {
	dir := fixtureDB(t)
	// movie 10 is metadata://posters/x; a newer candidate beside it is not the pick.
	writeArt(t, dir, "Metadata/Movies/f/fffffffffffffffffffffffffffffffffffffff.bundle/Contents/_combined/posters/x", []byte("selected"))
	writeArt(t, dir, "Metadata/Movies/f/fffffffffffffffffffffffffffffffffffffff.bundle/Contents/_combined/posters/z", []byte("newer"))
	// episode 22 is metadata://posters/y, in show 20's bundle.
	writeArt(t, dir, "Metadata/TV Shows/b/0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0.bundle/Contents/_combined/posters/y", []byte("still"))
	writeArt(t, dir, "Media/localhost/a/bcd.bundle/Contents/Thumbnails/thumb1.jpg", []byte("frame"))
	s, err := OpenDB(context.Background(), dir, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	items, _ := s.Items(context.Background())
	art := func(it Item, slot string) string {
		t.Helper()
		b, err := s.Art(context.Background(), it, slot)
		if err != nil {
			t.Fatalf("%s %s art: %v", it.RatingKey, slot, err)
		}
		return string(b)
	}
	if m, _ := itemByKey(items, "10"); art(m, "poster") != "selected" {
		t.Error("movie 10: not the selected poster")
	}
	if m, _ := itemByKey(items, "11"); art(m, "poster") != "\xFF\xD8\xFF\xE0post" {
		t.Error("movie 11: not the uploaded poster")
	}
	ep, _ := itemByKey(items, "22")
	if show, _ := itemByKey(items, "20"); ep.Hash != show.Hash || show.Hash == "" {
		t.Errorf("episode bundle = %q, want the show's %q", ep.Hash, show.Hash)
	}
	if art(ep, "poster") != "still" {
		t.Error("episode 22: not its still")
	}
	if art(Item{Kind: Episode, PosterURL: "media://a/bcd.bundle/Contents/Thumbnails/thumb1.jpg"}, "poster") != "frame" {
		t.Error("media:// thumbnail not read")
	}
	// Not read (positive controls above): no selection, a file that is not there, an
	// address on the web, a path that would leave the bundle.
	m10, _ := itemByKey(items, "10")
	for name, it := range map[string]Item{
		"no backdrop":  m10,
		"missing file": {Kind: Movie, Hash: m10.Hash, PosterURL: "metadata://posters/gone"},
		"https":        {Kind: Episode, Hash: m10.Hash, PosterURL: "https://images.plex.tv/photo?url=x"},
		"escape":       {Kind: Movie, Hash: m10.Hash, PosterURL: "upload://../../../../../Plug-in Support/Databases/com.plexapp.plugins.library.db"},
	} {
		slot := "poster"
		if name == "no backdrop" {
			slot = "art"
		}
		if _, err := s.Art(context.Background(), it, slot); err != ErrNoArt {
			t.Errorf("%s: %v, want ErrNoArt", name, err)
		}
	}
}

func TestDBOpenMissing(t *testing.T) {
	if _, err := OpenDB(context.Background(), t.TempDir(), 1); err == nil {
		t.Error("OpenDB on a dir with no database should fail")
	}
}

// The real Plex database names the type column "metadata_type", not the API's
// "type". The reader must introspect it (this failed on a live server before).
func TestDBItemsMetadataTypeColumn(t *testing.T) {
	dir := t.TempDir()
	dbDir := filepath.Join(dir, "Plug-in Support", "Databases")
	if err := os.MkdirAll(dbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dbDir, "com.plexapp.plugins.library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		`CREATE TABLE library_sections (id INTEGER PRIMARY KEY, name TEXT)`,
		`CREATE TABLE metadata_items (id INTEGER PRIMARY KEY, library_section_id INTEGER, parent_id INTEGER,
			"index" INTEGER, metadata_type INTEGER, guid TEXT, hash TEXT, title TEXT, year INTEGER, thumb_url TEXT, user_thumb_url TEXT)`,
		`CREATE TABLE media_items (id INTEGER PRIMARY KEY, metadata_item_id INTEGER)`,
		`CREATE TABLE media_parts (id INTEGER PRIMARY KEY, media_item_id INTEGER, file TEXT)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		`INSERT INTO library_sections VALUES (1,'Movies')`,
		`INSERT INTO metadata_items (id,library_section_id,metadata_type,guid,title,year)
			VALUES (10,1,1,'com.plexapp.agents.imdb://tt0107302?lang=en','Kalifornia',1993)`,
		`INSERT INTO media_items VALUES (100,10)`,
		`INSERT INTO media_parts VALUES (1000,100,'/media/Movies/Kalifornia (1993).mkv')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	s, err := OpenDB(context.Background(), dir, 1)
	if err != nil {
		t.Fatalf("OpenDB with a metadata_type column: %v", err)
	}
	defer s.Close()
	items, err := s.Items(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	m, ok := itemByKey(items, "10")
	if !ok || m.Kind != Movie || m.Title != "Kalifornia" || m.IDs.IMDb != "tt0107302" {
		t.Fatalf("movie = %+v (ok=%v)", m, ok)
	}
	if len(m.Files) != 1 || m.Files[0] != "/media/Movies/Kalifornia (1993).mkv" {
		t.Errorf("files = %v", m.Files)
	}
}

// SnapshotDB copies the database and its WAL sidecars to a local scratch dir and
// cleans it up. This is what lets a WAL database on a network mount be read.
func TestSnapshotDB(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.db")
	db, err := sql.Open("sqlite", src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE t (x INTEGER); INSERT INTO t VALUES (42)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	// Sidecars as a WAL database has them (empty here: the copy must carry them).
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.WriteFile(src+suffix, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dst, cleanup, err := SnapshotDB(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if _, err := os.Stat(dst + suffix); err != nil {
			t.Errorf("copy missing %q: %v", suffix, err)
		}
	}
	d, err := sql.Open("sqlite", ReaderDSN(dst))
	if err != nil {
		t.Fatal(err)
	}
	var x int
	if err := d.QueryRow("SELECT x FROM t").Scan(&x); err != nil || x != 42 {
		t.Fatalf("read copy = %d, %v", x, err)
	}
	d.Close()
	scratch := filepath.Dir(dst)
	cleanup()
	if _, err := os.Stat(scratch); !os.IsNotExist(err) {
		t.Errorf("cleanup left the scratch dir: %v", err)
	}
}
