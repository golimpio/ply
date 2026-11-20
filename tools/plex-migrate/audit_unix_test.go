//go:build unix

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ply/internal/store"
)

// -audit reports what ply lacks and works from a copy of ply's database, which it
// leaves as it was, byte for byte.
func TestRunAudit(t *testing.T) {
	ctx := context.Background()
	data := t.TempDir()
	film := filepath.Join(t.TempDir(), "Heat (1995).mkv")
	if err := os.WriteFile(film, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(data, "ply.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertItem(ctx, &store.Item{Kind: store.KindMovie, Title: "Heat", Year: 1995, Path: film,
		Root: filepath.Dir(film), Size: 1, MTime: 1, Container: "mkv", DurationSec: 100}, nil); err != nil {
		t.Fatal(err)
	}
	st.Close()
	before, err := os.ReadFile(filepath.Join(data, "ply.db"))
	if err != nil {
		t.Fatal(err)
	}
	// ply's database and its folder read-only: opening it would fail (the
	// control), so the audit has to work from a copy.
	for _, p := range []string{filepath.Join(data, "ply.db"), data} {
		if err := os.Chmod(p, 0o555); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { os.Chmod(data, 0o755); os.Chmod(filepath.Join(data, "ply.db"), 0o644) })
	if live, err := store.Open(filepath.Join(data, "ply.db")); err == nil {
		live.Close()
		t.Skip("ply.db opens although read-only (root?): the control fails")
	}

	c, out, _ := testConsole(false)
	j := &job{src: oneFilm{film}, plyData: data, con: c}
	if err := j.runAudit(ctx); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"match-movie, not matched in ply (1):\n  Heat (1995)", "watched, watched in Plex, not in ply (1):"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("report lacks %q:\n%s", want, out.String())
		}
	}
	after, err := os.ReadFile(filepath.Join(data, "ply.db"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("-audit changed ply's database")
	}
}
