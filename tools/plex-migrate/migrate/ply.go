// Package migrate joins a Plex library to a ply library by exact file path and
// moves the title matches, the chosen artwork and the watch state across. It only
// reads Plex and the media folders, and writes ply through a PlyTarget: a running
// server's API (PlyClient) or the ply database and data folder in process
// (LocalTarget).
package migrate

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"ply/internal/metadata"
	"ply/tools/plex-migrate/plex"
)

// PlyItem is a ply library item, read for the path join.
type PlyItem struct {
	ID          int64
	Kind        string // "movie" | "episode"
	Path        string
	Show        string
	Season      int
	Episode     int
	TitleID     int64 // 0 = not matched
	DurationSec float64
}

// ReadPlyItems reads ply's items from a read-only copy of <dataDir>/ply.db.
func ReadPlyItems(ctx context.Context, dataDir string) ([]PlyItem, error) {
	// Snapshot locally first: a WAL database on a network mount cannot be opened
	// in place (modernc.org/sqlite's fcntl fails on SMB/AFP). On the real machine
	// the copy is local and fast. Read-only at the SQL level.
	dst, cleanup, err := plex.SnapshotDB(filepath.Join(dataDir, "ply.db"))
	if err != nil {
		return nil, fmt.Errorf("copy ply database: %w", err)
	}
	defer cleanup()
	return readPlyItems(ctx, dst)
}

// readPlyItems reads the items of the ply database at dbPath, read-only.
func readPlyItems(ctx context.Context, dbPath string) ([]PlyItem, error) {
	db, err := sql.Open("sqlite", plex.ReaderDSN(dbPath))
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx,
		`SELECT id, kind, path, show, season, episode, title_id, duration_sec FROM items`)
	if err != nil {
		return nil, fmt.Errorf("read ply items (is -ply-data a ply data dir?): %w", err)
	}
	defer rows.Close()
	var out []PlyItem
	for rows.Next() {
		var it PlyItem
		var titleID sql.NullInt64
		if err := rows.Scan(&it.ID, &it.Kind, &it.Path, &it.Show, &it.Season, &it.Episode, &titleID, &it.DurationSec); err != nil {
			return nil, err
		}
		it.TitleID = titleID.Int64
		out = append(out, it)
	}
	return out, rows.Err()
}

// PlyClient calls a running ply server's API (matching, progress, watched).
type PlyClient struct {
	base  string
	token string
	http  *http.Client
}

func NewPlyClient(base, token string) *PlyClient {
	return &PlyClient{
		base:  strings.TrimRight(base, "/"),
		token: token,
		http:  &http.Client{Timeout: 60 * time.Second},
	}
}

func (c *PlyClient) do(ctx context.Context, method, path string, body any) error {
	var rdr *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	} else {
		rdr = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &statusError{method: method, path: path, status: resp.Status, code: resp.StatusCode}
	}
	return nil
}

// statusError is a ply API answer that is not a success.
type statusError struct {
	method, path, status string
	code                 int
}

func (e *statusError) Error() string { return fmt.Sprintf("ply %s %s: %s", e.method, e.path, e.status) }

// tryNextID reports whether a match answer leaves another id worth trying: ply
// answers 409 when the provider the id needs is not set up, and 400 when it does
// not know the title.
func tryNextID(err error) bool {
	var se *statusError
	return errors.As(err, &se) && (se.code == http.StatusConflict || se.code == http.StatusBadRequest)
}

// matchBody is the request body for a one-id ref (matchRefs makes those): the ply
// match API takes exactly one id.
func matchBody(ref metadata.Ref) map[string]any {
	switch {
	case ref.TMDBID > 0:
		return map[string]any{"tmdbId": ref.TMDBID}
	case ref.TVDBID > 0:
		return map[string]any{"tvdbId": ref.TVDBID}
	}
	return map[string]any{"imdbId": ref.IMDbID}
}

// MatchMovie links a ply movie item to a title by id (a manual, pinned match).
func (c *PlyClient) MatchMovie(ctx context.Context, id int64, refs []metadata.Ref) error {
	path := fmt.Sprintf("/api/items/%d/match", id)
	return matchFirst(refs, func(ref metadata.Ref) error { return c.do(ctx, http.MethodPut, path, matchBody(ref)) }, tryNextID)
}

// MatchShow links a whole ply show (by its ply name) to a title by id.
func (c *PlyClient) MatchShow(ctx context.Context, show string, refs []metadata.Ref) error {
	path := "/api/shows/" + url.PathEscape(show) + "/match"
	return matchFirst(refs, func(ref metadata.Ref) error { return c.do(ctx, http.MethodPut, path, matchBody(ref)) }, tryNextID)
}

// SetProgress sets an item's resume position (ply marks watched at >= 90%).
func (c *PlyClient) SetProgress(ctx context.Context, id int64, positionSec, durationSec float64) error {
	return c.do(ctx, http.MethodPut, fmt.Sprintf("/api/items/%d/progress", id),
		map[string]any{"positionSec": positionSec, "durationSec": durationSec})
}

// SetWatched sets an item's watched flag.
func (c *PlyClient) SetWatched(ctx context.Context, id int64, watched bool) error {
	return c.do(ctx, http.MethodPut, fmt.Sprintf("/api/items/%d/watched", id),
		map[string]any{"watched": watched})
}

// ArtNeedsLocal is why the API mode migrates no artwork: the images go into ply's
// data folder, which the local mode writes.
const ArtNeedsLocal = "artwork needs the local mode (leave out -ply-url)"

// Art is not done over the API (ArtNeedsLocal); runAPI marks the art ops skipped.
func (c *PlyClient) Art(context.Context, Op, plex.Source) error {
	return skipped(ArtNeedsLocal)
}
