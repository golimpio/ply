package migrate

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"ply/internal/store"
	"ply/tools/plex-migrate/plex"
)

// The local target writes a sidecar and records it in the store so ply serves it
// without a rescan, and sets watch state directly.
func TestLocalTargetArtAndWatch(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "ply.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	mediaPath := filepath.Join(dir, "media", "Movie (2020).mkv")
	if err := os.MkdirAll(filepath.Dir(mediaPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mediaPath, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	id, err := st.UpsertItem(ctx, &store.Item{
		Kind: store.KindMovie, Title: "Movie", Year: 2020, Path: mediaPath,
		Root: filepath.Dir(mediaPath), Size: 5, MTime: 1, Container: "mkv", DurationSec: 100,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	src := &fakeSource{art: map[string][]byte{"10/poster": {0xFF, 0xD8, 'p'}}}
	target := NewLocalTarget(st, nil)
	defer target.Close()

	op := Op{Type: OpPoster, Plex: plex.Item{RatingKey: "10", Kind: plex.Movie, PosterURL: "/thumb"},
		Slot: "poster", PlyID: id, Target: moviePosterTarget(mediaPath)}
	if err := target.Art(ctx, op, src, false); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(op.Target); err != nil || len(b) < 3 || b[2] != 'p' {
		t.Fatalf("sidecar = %v, %v", b, err)
	}
	// Recorded so ply serves it (positive control: the item exists and joins).
	got, err := st.LocalArt(ctx, store.ArtItem, id, "poster")
	if err != nil || got != op.Target {
		t.Errorf("local_poster = %q, %v; want %q", got, err, op.Target)
	}

	if err := target.SetProgress(ctx, id, 30, 100); err != nil {
		t.Fatal(err)
	}
	if err := target.SetWatched(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	// Read the row back: marking watched stored a watched_at (positive control).
	p, err := st.SetProgress(ctx, id, 30, 100)
	if err != nil || p == nil || p.WatchedAt == 0 {
		t.Errorf("watched state not stored: %+v, %v", p, err)
	}
}
