package migrate

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"ply/internal/metadata"
	"ply/tools/plex-migrate/plex"
)

// fakeSource is an in-memory plex.Source.
type fakeSource struct {
	libs  []plex.Library
	items []plex.Item
	art   map[string][]byte // ratingKey + "/" + slot → bytes
}

func (f *fakeSource) Libraries(context.Context) ([]plex.Library, error) { return f.libs, nil }
func (f *fakeSource) Items(context.Context) ([]plex.Item, error)        { return f.items, nil }
func (f *fakeSource) Art(_ context.Context, it plex.Item, slot string) ([]byte, error) {
	if b, ok := f.art[it.RatingKey+"/"+slot]; ok {
		return b, nil
	}
	return nil, plex.ErrNoArt
}
func (f *fakeSource) Close() error { return nil }

func fixturePlyDB(t *testing.T, items []PlyItem) string {
	t.Helper()
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "ply.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, kind TEXT, path TEXT, show TEXT,
		season INTEGER, episode INTEGER, title_id INTEGER, duration_sec REAL)`); err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		title := sql.NullInt64{Int64: it.TitleID, Valid: it.TitleID != 0}
		if _, err := db.Exec(`INSERT INTO items VALUES (?,?,?,?,?,?,?,?)`,
			it.ID, it.Kind, it.Path, it.Show, it.Season, it.Episode, title, it.DurationSec); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestReadPlyItems(t *testing.T) {
	want := []PlyItem{
		{ID: 1, Kind: "movie", Path: "/m/A.mkv", DurationSec: 7200},
		{ID: 2, Kind: "episode", Path: "/t/S/Season 01/S01E01.mkv", Show: "S", Season: 1, Episode: 1, TitleID: 9, DurationSec: 2400},
	}
	dir := fixturePlyDB(t, want)
	got, err := ReadPlyItems(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("items = %+v", got)
	}
	if got[0].ID != 1 || got[0].Path != "/m/A.mkv" || got[0].TitleID != 0 {
		t.Errorf("movie = %+v", got[0])
	}
	if got[1].Show != "S" || got[1].Season != 1 || got[1].Episode != 1 || got[1].TitleID != 9 {
		t.Errorf("episode = %+v", got[1])
	}
}

func TestPathMap(t *testing.T) {
	pm, err := ParsePathMap([]string{"/volume1=/mnt", "/volume1/Movies=/mnt/Movies"})
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"/volume1/Movies/A.mkv": "/mnt/Movies/A.mkv", // longest prefix wins
		"/volume1/TV/B.mkv":     "/mnt/TV/B.mkv",
		"/other/C.mkv":          "/other/C.mkv",
	}
	for in, want := range cases {
		if got := pm.Map(in); got != want {
			t.Errorf("Map(%q) = %q, want %q", in, got, want)
		}
	}
	if _, err := ParsePathMap([]string{"bad"}); err == nil {
		t.Error("a spec without '=' should fail")
	}
}

// libraryFixture builds a Plex movie + show/season/episode and matching ply items
// under a real temp media root, so sidecar detection works on disk.
func libraryFixture(t *testing.T) (root string, src *fakeSource, plyItems []PlyItem) {
	t.Helper()
	root = t.TempDir()
	moviePath := filepath.Join(root, "Movies", "The Matrix (1999).mkv")
	epPath := filepath.Join(root, "TV", "Breaking Bad", "Season 01", "Breaking Bad S01E01.mkv")
	for _, p := range []string{moviePath, epPath} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("video"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	src = &fakeSource{
		items: []plex.Item{
			{RatingKey: "10", Kind: plex.Movie, Title: "The Matrix", Year: 1999, IDs: plex.IDs{TMDB: 603},
				Files: []string{moviePath}, PosterURL: "/thumb", ArtURL: "/art", Watch: plex.Watch{OffsetMS: 60000, ViewCount: 1}},
			{RatingKey: "20", Kind: plex.Show, Title: "Breaking Bad", IDs: plex.IDs{TMDB: 1396}, PosterURL: "/thumb"},
			{RatingKey: "21", Kind: plex.Season, Show: "Breaking Bad", Season: 1, PosterURL: "/thumb"},
			{RatingKey: "22", Kind: plex.Episode, Show: "Breaking Bad", Season: 1, Episode: 1,
				Files: []string{epPath}, PosterURL: "/thumb", Watch: plex.Watch{ViewCount: 1}},
		},
		art: map[string][]byte{
			"10/poster": {0xFF, 0xD8, 'm'}, "10/art": {0xFF, 0xD8, 'b'},
			"20/poster": {0xFF, 0xD8, 's'}, "21/poster": {0xFF, 0xD8, 'n'}, "22/poster": {0xFF, 0xD8, 'e'},
		},
	}
	plyItems = []PlyItem{
		{ID: 1, Kind: "movie", Path: moviePath, DurationSec: 7200},
		{ID: 2, Kind: "episode", Path: epPath, Show: "Breaking Bad", Season: 1, Episode: 1, DurationSec: 2400},
	}
	return root, src, plyItems
}

func opsOfType(p *Plan, t OpType) []Op {
	var out []Op
	for _, op := range p.Ops {
		if op.Type == t {
			out = append(out, op)
		}
	}
	return out
}

func TestBuildPlan(t *testing.T) {
	root, src, plyItems := libraryFixture(t)
	p, err := BuildPlan(context.Background(), src, plyItems, PathMap{}, Progress{})
	if err != nil {
		t.Fatal(err)
	}
	s := p.Stats
	if s.PlexMovies != 1 || s.JoinedMovies != 1 || s.PlexShows != 1 || s.PlexSeasons != 1 || s.PlexEpisodes != 1 || s.JoinedEpisodes != 1 {
		t.Errorf("stats = %+v", s)
	}
	if len(p.Unmatched) != 0 {
		t.Errorf("unmatched = %v", p.Unmatched)
	}
	if mm := opsOfType(p, OpMatchMovie); len(mm) != 1 || mm[0].PlyID != 1 || len(mm[0].Refs) != 1 || mm[0].Refs[0].TMDBID != 603 {
		t.Errorf("match-movie = %+v", mm)
	}
	if ms := opsOfType(p, OpMatchShow); len(ms) != 1 || ms[0].PlyShow != "Breaking Bad" || len(ms[0].Refs) != 1 || ms[0].Refs[0].TMDBID != 1396 {
		t.Errorf("match-show = %+v", ms)
	}
	// One poster and one backdrop per title: the film's by its item, the show's by its
	// ply name; the show has no backdrop in Plex.
	po := opsOfType(p, OpPoster)
	if len(po) != 2 || po[0].PlyID != 1 || po[0].PlyShow != "" || po[0].Skip || po[1].PlyShow != "Breaking Bad" || po[1].Skip {
		t.Errorf("poster ops = %+v", po)
	}
	bo := opsOfType(p, OpBackdrop)
	if len(bo) != 2 || bo[0].PlyID != 1 || bo[0].Skip || bo[1].PlyShow != "Breaking Bad" || !bo[1].Skip {
		t.Errorf("backdrop ops = %+v", bo)
	}
	if sp := opsOfType(p, OpSeasonPoster); len(sp) != 1 || sp[0].PlyShow != "Breaking Bad" || sp[0].Season != 1 {
		t.Errorf("season poster = %+v", sp)
	}
	if es := opsOfType(p, OpEpisodeStill); len(es) != 1 || es[0].PlyShow != "Breaking Bad" || es[0].Season != 1 || es[0].Episode != 1 || es[0].PlyID != 2 {
		t.Errorf("episode still = %+v", es)
	}
	if pr := opsOfType(p, OpProgress); len(pr) != 1 || pr[0].PlyID != 1 || pr[0].PositionSec != 60 {
		t.Errorf("progress = %+v", pr)
	}
	if w := opsOfType(p, OpWatched); len(w) != 2 { // movie + episode
		t.Errorf("watched = %+v", w)
	}
	// The plan only reads the media folders.
	if got := filesIn(t, root); len(got) != 2 {
		t.Errorf("media folder = %v, want just the two videos", got)
	}
}

// filesIn lists the files under dir.
func filesIn(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out = append(out, p)
		}
		return nil
	})
	return out
}

func TestBuildPlanSkipsExistingSidecar(t *testing.T) {
	root, src, plyItems := libraryFixture(t)
	// An existing movie poster: the plan must skip it (positive control: it exists).
	existing := filepath.Join(root, "Movies", "The Matrix (1999)-poster.jpg")
	if err := os.WriteFile(existing, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := BuildPlan(context.Background(), src, plyItems, PathMap{}, Progress{})
	if err != nil {
		t.Fatal(err)
	}
	// ply shows the sidecar over any other picture: copying Plex's would change nothing.
	for _, op := range opsOfType(p, OpPoster) {
		if op.Plex.Kind == plex.Movie {
			if !op.Skip {
				t.Error("a film with a sidecar poster should be skipped")
			}
			return
		}
	}
	t.Fatal("no poster op for the film")
}

func TestBuildPlanUnmatched(t *testing.T) {
	_, src, _ := libraryFixture(t)
	// No ply items at all: nothing joins.
	p, err := BuildPlan(context.Background(), src, nil, PathMap{}, Progress{})
	if err != nil {
		t.Fatal(err)
	}
	if p.Stats.JoinedMovies != 0 || p.Stats.JoinedEpisodes != 0 {
		t.Errorf("nothing should join: %+v", p.Stats)
	}
	if len(p.Unmatched) == 0 {
		t.Error("unmatched files should be reported")
	}
}

type recordedCall struct {
	Method string
	Path   string
	Body   map[string]any
}

func fakePly(t *testing.T) (*httptest.Server, *[]recordedCall, *sync.Mutex) {
	t.Helper()
	return fakePlyWith(t, nil)
}

// fakePlyWith answers each call with status(call), or 200 when status is nil.
func fakePlyWith(t *testing.T, status func(recordedCall) int) (*httptest.Server, *[]recordedCall, *sync.Mutex) {
	t.Helper()
	var mu sync.Mutex
	var calls []recordedCall
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		c := recordedCall{r.Method, r.URL.Path, body}
		mu.Lock()
		calls = append(calls, c)
		mu.Unlock()
		code := http.StatusOK
		if status != nil {
			code = status(c)
		}
		w.WriteHeader(code)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls, &mu
}

// The API mode migrates matches and watch state; the artwork, which goes into
// ply's data folder, needs the local mode.
func TestApplyAPI(t *testing.T) {
	root, src, plyItems := libraryFixture(t)
	srv, calls, mu := fakePly(t)
	p, err := BuildPlan(context.Background(), src, plyItems, PathMap{}, Progress{})
	if err != nil {
		t.Fatal(err)
	}
	art := 0
	for _, op := range p.Ops {
		if isArt(op.Type) && !op.Skip {
			art++
		}
	}
	if art == 0 { // positive control for SkipArt
		t.Fatal("the plan has no art to skip")
	}
	p.SkipArt(ArtNeedsLocal)
	for _, op := range p.Ops {
		if isArt(op.Type) && !op.Skip {
			t.Errorf("art op left after SkipArt: %+v", op)
		}
	}
	var lines []string
	if err := Apply(context.Background(), p, src, NewPlyClient(srv.URL, "tok"), Progress{Say: func(s string) { lines = append(lines, s) }}); err != nil {
		t.Fatal(err)
	}
	if got := filesIn(t, root); len(got) != 2 {
		t.Errorf("media folder = %v, want just the two videos", got)
	}
	if len(lines) == 0 || !strings.Contains(lines[len(lines)-1], "0 failed") {
		t.Errorf("summary = %q", lines)
	}
	// The API saw the match and watch calls.
	mu.Lock()
	defer mu.Unlock()
	paths := map[string]bool{}
	for _, c := range *calls {
		paths[c.Method+" "+c.Path] = true
	}
	for _, want := range []string{"PUT /api/items/1/match", "PUT /api/shows/Breaking Bad/match", "PUT /api/items/1/progress", "PUT /api/items/1/watched", "PUT /api/items/2/watched"} {
		if !paths[want] {
			t.Errorf("missing API call %q; got %v", want, paths)
		}
	}
}

// A show from Plex's legacy TheTVDB agent has only a TVDB id: it is matched by it
// (ply takes tvdbId), while a film with only a TVDB id is not matched at all (TVDB
// has no films).
func TestMatchByTVDBID(t *testing.T) {
	_, src, plyItems := libraryFixture(t)
	src.items[0].IDs = plex.IDs{TVDB: 5}     // the film
	src.items[1].IDs = plex.IDs{TVDB: 81189} // the show
	p, err := BuildPlan(context.Background(), src, plyItems, PathMap{}, Progress{})
	if err != nil {
		t.Fatal(err)
	}
	if p.Stats.JoinedMovies != 1 { // positive control for the absent film match
		t.Fatalf("the film should join: %+v", p.Stats)
	}
	if mm := opsOfType(p, OpMatchMovie); len(mm) != 0 {
		t.Errorf("a film with only a TVDB id was matched: %+v", mm)
	}
	ms := opsOfType(p, OpMatchShow)
	if len(ms) != 1 || len(ms[0].Refs) != 1 || ms[0].Refs[0].TVDBID != 81189 {
		t.Fatalf("match-show = %+v", ms)
	}

	srv, calls, mu := fakePly(t)
	if err := Apply(context.Background(), p, src, NewPlyClient(srv.URL, "tok"), Progress{}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, c := range *calls {
		if c.Path == "/api/shows/Breaking Bad/match" {
			if len(c.Body) != 1 || c.Body["tvdbId"] != float64(81189) {
				t.Errorf("show match body = %v, want {tvdbId: 81189}", c.Body)
			}
			return
		}
	}
	t.Errorf("no show match call; got %+v", *calls)
}

// A show with both ids is matched at TVDB first (ply's shows come from TVDB; a TMDB
// id would pin it to TMDB), and by its TMDB id when ply cannot use the TVDB one
// (409: no TVDB key).
func TestMatchShowPrefersTVDB(t *testing.T) {
	_, src, plyItems := libraryFixture(t)
	src.items[1].IDs = plex.IDs{TMDB: 1396, TVDB: 81189}
	p, err := BuildPlan(context.Background(), src, plyItems, PathMap{}, Progress{})
	if err != nil {
		t.Fatal(err)
	}
	ms := opsOfType(p, OpMatchShow)
	if len(ms) != 1 {
		t.Fatalf("match-show = %+v", ms)
	}
	bodies := func(status func(recordedCall) int) []map[string]any {
		srv, calls, mu := fakePlyWith(t, status)
		if err := NewPlyClient(srv.URL, "tok").MatchShow(context.Background(), "Breaking Bad", ms[0].Refs); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		defer mu.Unlock()
		var out []map[string]any
		for _, c := range *calls {
			out = append(out, c.Body)
		}
		return out
	}
	if got := bodies(nil); len(got) != 1 || got[0]["tvdbId"] != float64(81189) {
		t.Errorf("with TVDB set up: bodies = %v, want one {tvdbId: 81189}", got)
	}
	noTVDB := func(c recordedCall) int {
		if _, ok := c.Body["tvdbId"]; ok {
			return http.StatusConflict
		}
		return http.StatusOK
	}
	if got := bodies(noTVDB); len(got) != 2 || got[1]["tmdbId"] != float64(1396) {
		t.Errorf("without TVDB: bodies = %v, want tvdbId then {tmdbId: 1396}", got)
	}
	// A failure that is not about the id (a server error) is reported, and the TMDB
	// id is not tried: it would pin the show to TMDB over a passing outage.
	srv, calls, mu := fakePlyWith(t, func(recordedCall) int { return http.StatusInternalServerError })
	if err := NewPlyClient(srv.URL, "tok").MatchShow(context.Background(), "Breaking Bad", ms[0].Refs); err == nil {
		t.Error("a 500 should be reported")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(*calls) != 1 {
		t.Errorf("after a 500: %d calls, want 1 (no fallback)", len(*calls))
	}
}

// matchFirst moves to the next id only for the errors next allows.
func TestMatchFirst(t *testing.T) {
	refs := []metadata.Ref{{TVDBID: 1}, {TMDBID: 2}}
	var tried []metadata.Ref
	match := func(fail error) func(metadata.Ref) error {
		tried = nil
		return func(r metadata.Ref) error {
			tried = append(tried, r)
			if r.TVDBID != 0 {
				return fail
			}
			return nil
		}
	}
	if err := matchFirst(refs, match(metadata.ErrNoTVDB), skipMatchErr); err != nil || len(tried) != 2 {
		t.Errorf("no TVDB: err = %v, tried %v; want the TMDB id to match", err, tried)
	}
	boom := errors.New("boom")
	if err := matchFirst(refs, match(boom), skipMatchErr); !errors.Is(err, boom) || len(tried) != 1 {
		t.Errorf("other error: err = %v, tried %v; want it to stop at the first", err, tried)
	}
}
