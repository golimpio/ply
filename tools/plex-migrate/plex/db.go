package plex

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	_ "modernc.org/sqlite"
)

// dbRelPath is the Plex library database within the data directory.
const dbRelPath = "Plug-in Support/Databases/com.plexapp.plugins.library.db"

// DBSource reads a read-only copy of Plex's library database, and its Metadata
// bundles for artwork. It never opens the live database read-write: OpenDB copies
// the database (and its WAL sidecars) to a scratch directory first.
type DBSource struct {
	db      *sql.DB
	dataDir string
	account int64
	cleanup func() // removes the local scratch copy
	typeCol string // metadata_items' type column: "metadata_type" (Plex DB) or "type"
}

// OpenDB copies the Plex database under dataDir to a scratch directory and opens
// the copy read-only. account is the Plex account id whose watch state to read
// (1 is usually the admin). The caller must Close it (which removes the scratch).
func OpenDB(ctx context.Context, dataDir string, account int64) (*DBSource, error) {
	src := filepath.Join(dataDir, filepath.FromSlash(dbRelPath))
	if _, err := os.Stat(src); err != nil {
		return nil, fmt.Errorf("plex database not found at %s: %w", src, err)
	}
	dst, cleanup, err := SnapshotDB(src)
	if err != nil {
		return nil, fmt.Errorf("copy plex database: %w", err)
	}
	db, err := sql.Open("sqlite", ReaderDSN(dst))
	if err != nil {
		cleanup()
		return nil, err
	}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		cleanup()
		return nil, fmt.Errorf("open plex database copy: %w", err)
	}
	typeCol, err := detectTypeCol(ctx, db)
	if err != nil {
		db.Close()
		cleanup()
		return nil, err
	}
	return &DBSource{db: db, dataDir: dataDir, account: account, cleanup: cleanup, typeCol: typeCol}, nil
}

// ReaderDSN opens a local SQLite copy read-only at the SQL level: query_only,
// not mode=ro, and no journal_mode pragma (the copy is opened as-is).
func ReaderDSN(path string) string {
	return (&url.URL{Scheme: "file", Path: path, RawQuery: "_pragma=busy_timeout(5000)&_pragma=query_only(1)"}).String()
}

// SnapshotDB copies a SQLite database and its WAL sidecars to a local scratch
// directory, returning the copy's path and a cleanup that removes it. The source
// is only read. Copying locally is what lets a WAL database on a network mount be
// read: modernc.org/sqlite's fcntl locking fails on SMB/AFP (the macOS Xfsctl
// crash), but a local copy locks normally.
func SnapshotDB(src string) (string, func(), error) {
	scratch, err := os.MkdirTemp("", "plex-migrate-")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { os.RemoveAll(scratch) }
	dst := filepath.Join(scratch, "library.db")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := copyFile(src+suffix, dst+suffix); err != nil {
			if suffix != "" && os.IsNotExist(err) {
				continue // a checkpointed database has no WAL sidecars
			}
			cleanup()
			return "", nil, err
		}
	}
	return dst, cleanup, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func (s *DBSource) Close() error {
	err := s.db.Close()
	if s.cleanup != nil {
		s.cleanup()
	}
	return err
}

// rowsAsMaps reads a query into one map per row (column name → value as text),
// so a column Plex added or renamed across versions does not break the scan.
func (s *DBSource) rowsAsMaps(ctx context.Context, query string, args ...any) ([]map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out []map[string]string
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := make(map[string]string, len(cols))
		for i, c := range cols {
			switch v := vals[i].(type) {
			case nil:
				m[c] = ""
			case []byte:
				m[c] = string(v)
			default:
				m[c] = fmt.Sprint(v)
			}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *DBSource) hasTable(ctx context.Context, name string) bool {
	var got string
	err := s.db.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&got)
	return err == nil
}

// detectTypeCol finds metadata_items' type column. The Plex database calls it
// "metadata_type"; the HTTP API (and some fixtures) call it "type". Introspecting
// it keeps the reader working across Plex versions instead of hardcoding a name.
func detectTypeCol(ctx context.Context, db *sql.DB) (string, error) {
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(metadata_items)`)
	if err != nil {
		return "", fmt.Errorf("metadata_items schema: %w", err)
	}
	defer rows.Close()
	var hasType, hasMetaType bool
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			return "", err
		}
		switch name {
		case "metadata_type":
			hasMetaType = true
		case "type":
			hasType = true
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	switch {
	case hasMetaType:
		return "metadata_type", nil
	case hasType:
		return "type", nil
	}
	return "", fmt.Errorf("metadata_items has no type column (metadata_type or type)")
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

func atoi64(s string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return n
}

func atof(s string) float64 {
	f, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f
}

// Libraries returns the sections and their folders. The kind is taken from the
// metadata types present (1 movie, 2 show); a section with neither is skipped.
func (s *DBSource) Libraries(ctx context.Context) ([]Library, error) {
	secs, err := s.rowsAsMaps(ctx, `SELECT id, name FROM library_sections`)
	if err != nil {
		return nil, fmt.Errorf("library_sections: %w", err)
	}
	hasLoc := s.hasTable(ctx, "section_locations")
	var out []Library
	for _, sec := range secs {
		id := sec["id"]
		var typ string
		_ = s.db.QueryRowContext(ctx,
			fmt.Sprintf(`SELECT %s FROM metadata_items WHERE library_section_id=? AND %s IN (1,2) LIMIT 1`, s.typeCol, s.typeCol), id).Scan(&typ)
		kind, ok := KindOfType(atoi(typ))
		if !ok {
			continue // music, photos, …: out of scope
		}
		lib := Library{Key: id, Title: sec["name"], Kind: kind}
		if hasLoc {
			locs, err := s.rowsAsMaps(ctx, `SELECT root_path FROM section_locations WHERE library_section_id=?`, id)
			if err == nil {
				for _, l := range locs {
					if l["root_path"] != "" {
						lib.Paths = append(lib.Paths, l["root_path"])
					}
				}
			}
		}
		out = append(out, lib)
	}
	return out, nil
}

// Items returns the movies, shows, seasons and episodes flattened, with their
// files, external ids, selected artwork references and watch state.
func (s *DBSource) Items(ctx context.Context) ([]Item, error) {
	mi, err := s.rowsAsMaps(ctx, fmt.Sprintf(`SELECT * FROM metadata_items WHERE %s IN (1,2,3,4)`, s.typeCol))
	if err != nil {
		return nil, fmt.Errorf("metadata_items: %w", err)
	}
	byID := make(map[string]map[string]string, len(mi))
	for _, m := range mi {
		byID[m["id"]] = m
	}

	files := map[string][]string{}
	fr, err := s.rowsAsMaps(ctx, fmt.Sprintf(`SELECT mi.id AS id, mp.file AS file
		FROM metadata_items mi
		JOIN media_items m ON m.metadata_item_id = mi.id
		JOIN media_parts mp ON mp.media_item_id = m.id
		WHERE mi.%s IN (1,4)`, s.typeCol))
	if err != nil {
		return nil, fmt.Errorf("media_parts: %w", err)
	}
	for _, f := range fr {
		if f["file"] != "" {
			files[f["id"]] = append(files[f["id"]], f["file"])
		}
	}

	guids, err := s.externalIDs(ctx)
	if err != nil {
		return nil, err
	}
	watch, err := s.watchState(ctx)
	if err != nil {
		return nil, err
	}

	var out []Item
	for _, m := range mi {
		kind, ok := KindOfType(atoi(m[s.typeCol]))
		if !ok {
			continue
		}
		it := Item{
			RatingKey: m["id"],
			Kind:      kind,
			Title:     m["title"],
			Year:      atoi(m["year"]),
			GUID:      m["guid"],
			Hash:      m["hash"],
			IDs:       ParseIDs(m["guid"], guids[m["id"]]),
			Files:     files[m["id"]],
			PosterURL: firstNonEmpty(m["user_thumb_url"], m["thumb_url"]),
			ArtURL:    firstNonEmpty(m["user_art_url"], m["art_url"]),
			Custom:    m["user_thumb_url"] != "",
			Watch:     watch[m["guid"]],
		}
		// A season's and an episode's images are in their show's bundle.
		switch kind {
		case Season:
			show := byID[m["parent_id"]]
			it.Show, it.Hash = show["title"], show["hash"]
			it.Season = atoi(m["index"])
		case Episode:
			season := byID[m["parent_id"]]
			show := byID[season["parent_id"]]
			it.Show, it.Hash = show["title"], show["hash"]
			it.Season = atoi(season["index"])
			it.Episode = atoi(m["index"])
		}
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Title < out[j].Title
	})
	return out, nil
}

// tagTypeExternalID is the tags.tag_type of an item's external ids under the new
// Plex agents ("imdb://tt0133093", "tmdb://603", "tvdb://81189"; the API's Guid
// array); taggings links them to their items. Their guid is plex://… and has none.
const tagTypeExternalID = 314

// externalIDs returns each item's external id tags, by metadata item id.
func (s *DBSource) externalIDs(ctx context.Context) (map[string][]string, error) {
	out := map[string][]string{}
	if !s.hasTable(ctx, "tags") || !s.hasTable(ctx, "taggings") {
		return out, nil
	}
	rows, err := s.rowsAsMaps(ctx, `SELECT tg.metadata_item_id AS id, t.tag AS tag
		FROM taggings tg JOIN tags t ON t.id = tg.tag_id WHERE t.tag_type = ?`, tagTypeExternalID)
	if err != nil {
		return nil, fmt.Errorf("external ids: %w", err)
	}
	for _, r := range rows {
		out[r["id"]] = append(out[r["id"]], r["tag"])
	}
	return out, nil
}

// watchState returns the account's view state by item guid (metadata_items.guid):
// metadata_item_settings holds it. metadata_item_views is the play history, a row
// per play with no resume position, so it is not read.
func (s *DBSource) watchState(ctx context.Context) (map[string]Watch, error) {
	out := map[string]Watch{}
	if !s.hasTable(ctx, "metadata_item_settings") {
		return out, nil
	}
	rows, err := s.rowsAsMaps(ctx, `SELECT guid, view_offset, view_count, last_viewed_at, rating
		FROM metadata_item_settings WHERE account_id = ?`, s.account)
	if err != nil {
		return nil, fmt.Errorf("watch state: %w", err)
	}
	for _, r := range rows {
		if r["guid"] == "" {
			continue
		}
		out[r["guid"]] = Watch{
			OffsetMS:   atoi64(r["view_offset"]),
			ViewCount:  atoi64(r["view_count"]),
			LastViewed: atoi64(r["last_viewed_at"]),
			UserRating: atof(r["rating"]),
		}
	}
	return out, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// Art reads the image Plex selected for slot ("poster" or "art"): the file its
// URL (user_thumb_url / user_art_url) names, in the Plex data folder.
func (s *DBSource) Art(ctx context.Context, it Item, slot string) ([]byte, error) {
	u := it.PosterURL
	if slot == "art" {
		u = it.ArtURL
	}
	path, ok := s.imagePath(it, u)
	if !ok {
		return nil, ErrNoArt
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNoArt
	}
	return b, err
}

// imagePath maps an image URL as the Plex database holds it to its file:
//
//   - metadata://<rest>: an image of the agent's, <bundle>/Contents/_combined/<rest>
//   - upload://<rest>: one the user uploaded, <bundle>/Uploads/<rest>
//   - media://<rest>: a thumbnail Plex made from the video, Media/localhost/<rest>
//
// The bundle is the item's own, or its show's for a season or an episode (Items
// gives them the show's hash). Anything else (an http address, a path that would
// leave its folder) is not read.
func (s *DBSource) imagePath(it Item, u string) (string, bool) {
	scheme, rest, ok := strings.Cut(u, "://")
	if !ok || !filepath.IsLocal(filepath.FromSlash(rest)) {
		return "", false
	}
	rest = filepath.FromSlash(rest)
	if scheme == "media" {
		return filepath.Join(s.dataDir, "Media", "localhost", rest), true
	}
	if len(it.Hash) < 2 {
		return "", false
	}
	sub := "TV Shows"
	if it.Kind == Movie {
		sub = "Movies"
	}
	bundle := filepath.Join(s.dataDir, "Metadata", sub, it.Hash[:1], it.Hash[1:]+".bundle")
	switch scheme {
	case "metadata":
		return filepath.Join(bundle, "Contents", "_combined", rest), true
	case "upload":
		return filepath.Join(bundle, "Uploads", rest), true
	}
	return "", false
}
