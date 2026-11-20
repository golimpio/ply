//go:build unix

package migrate

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ply/internal/config"
	"ply/internal/store"
	"ply/tools/plex-migrate/plex"
)

// An ffprobe that does not run stops the setup before the ply database is
// touched, with a message that says how to fix it; one that runs gets past it.
func TestSetupLocalLibraryNeedsFFprobe(t *testing.T) {
	ctx := context.Background()

	data := t.TempDir()
	missing := filepath.Join(t.TempDir(), "ffprobe")
	_, _, err := SetupLocalLibrary(ctx, &fakeSource{}, LocalOptions{DataDir: data, FFprobe: missing})
	if err == nil || !strings.Contains(err.Error(), missing) || !strings.Contains(err.Error(), "-ffprobe") {
		t.Fatalf("missing ffprobe: err = %v, want the path and the -ffprobe hint", err)
	}
	if _, err := os.Stat(filepath.Join(data, "ply.db")); !os.IsNotExist(err) {
		t.Errorf("ply.db was created although ffprobe does not run: %v", err)
	}

	// Positive control: with an ffprobe that runs, the setup opens the database
	// and stops later, at the empty fake Plex library.
	ok := filepath.Join(t.TempDir(), "ffprobe")
	if err := os.WriteFile(ok, []byte("#!/bin/sh\necho 'ffprobe version 7.1'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	data = t.TempDir()
	_, _, err = SetupLocalLibrary(ctx, &fakeSource{}, LocalOptions{DataDir: data, FFprobe: ok})
	if err == nil || !strings.Contains(err.Error(), "no Plex library folders") {
		t.Fatalf("working ffprobe: err = %v, want the empty-library error", err)
	}
	if _, err := os.Stat(filepath.Join(data, "ply.db")); err != nil {
		t.Errorf("working ffprobe: ply.db not created: %v", err)
	}
}

// The setup says which folders it adds (or finds already in ply), shows the scan's
// steps (the folders read during the walk, then the files probed) and how many
// files the library holds at the end: a long scan of a network share is never silent.
func TestSetupLocalLibraryProgress(t *testing.T) {
	ctx := context.Background()
	media := t.TempDir()
	for i := range 120 { // more than PacePerDirs: the walk reports once
		if err := os.Mkdir(filepath.Join(media, fmt.Sprintf("d%03d", i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"Heat (1995).mkv", "Alien (1979).mkv"} {
		if err := os.WriteFile(filepath.Join(media, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ffprobe := filepath.Join(t.TempDir(), "ffprobe")
	script := "#!/bin/sh\n[ \"$1\" = -version ] && { echo 'ffprobe version 7.1'; exit 0; }\n" +
		`echo '{"format":{"format_name":"matroska","duration":"60"},"streams":[{"index":0,"codec_type":"video","codec_name":"h264"}]}'` + "\n"
	if err := os.WriteFile(ffprobe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	src := &fakeSource{libs: []plex.Library{{Kind: plex.Movie, Paths: []string{media}}},
		items: []plex.Item{{Kind: plex.Movie, Title: "Heat", IDs: plex.IDs{TMDB: 949}}, {Kind: plex.Movie, Title: "Alien", IDs: plex.IDs{TMDB: 348}}}}
	data := t.TempDir()

	setup := func() (lines, steps []string) {
		prog := Progress{
			Say:  func(s string) { lines = append(lines, s) },
			Step: func(done, total int, what string) { steps = append(steps, fmt.Sprintf("%d/%d %s", done, total, what)) },
		}
		st, items, err := SetupLocalLibrary(ctx, src, LocalOptions{DataDir: data, FFprobe: ffprobe, NoMatch: true, Prog: prog})
		if err != nil {
			t.Fatal(err)
		}
		st.Close()
		if len(items) != 2 {
			t.Fatalf("items = %+v, want the two films", items)
		}
		return lines, steps
	}
	lines, steps := setup()
	if !slices.Contains(lines, "  added           [movies] "+media) {
		t.Errorf("lines = %q, want the folder added", lines)
	}
	if last := lines[len(lines)-1]; last != "Scanned: 2 files in ply's library." {
		t.Errorf("last line = %q, want the summary", last)
	}
	if want := []string{"100/0 folders read", "0/2 files probed", "1/2 files probed"}; !slices.Equal(steps, want) {
		t.Errorf("steps = %q, want %q", steps, want)
	}

	// Run again on the same data: the folder is already there, and said so.
	lines, _ = setup()
	if !slices.Contains(lines, "  already in ply  [movies] "+media) {
		t.Errorf("second run: lines = %q, want the folder already in ply", lines)
	}

	// Matching on, and no key anywhere: the setup stops before it adds a folder (the
	// runs above, with -no-match, are the control: they add it).
	for _, name := range []string{config.TMDBKeyEnv, config.TVDBKeyEnv, config.TVDBPINEnv} {
		t.Setenv(name, "")
	}
	fresh := t.TempDir()
	_, _, err := SetupLocalLibrary(ctx, src, LocalOptions{DataDir: fresh, FFprobe: ffprobe})
	if err == nil || !strings.Contains(err.Error(), "TMDB (2 films): no key") {
		t.Fatalf("no key: err = %v, want the key check's error", err)
	}
	st, err := store.Open(filepath.Join(fresh, "ply.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if folders, err := st.Folders(ctx); err != nil || len(folders) != 0 {
		t.Errorf("no key: folders = %+v, %v; want none added", folders, err)
	}
}
