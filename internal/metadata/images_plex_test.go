package metadata

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// An imported image is stored once, named by its content, readable by everyone,
// and its ref leads back to it.
func TestImportPlexImage(t *testing.T) {
	c := newCache(t, newImageServer(t, nil))
	ref, err := ImportPlexImage(c.dir, jpegBytes)
	if err != nil {
		t.Fatal(err)
	}
	file, ok := PlexFile(ref)
	if !ok || filepath.Ext(file) != ".jpg" {
		t.Fatalf("ref = %q", ref)
	}
	path, err := c.PlexImage(file)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || !bytes.Equal(b, jpegBytes) {
		t.Fatalf("stored = %q, %v", b, err)
	}
	if runtime.GOOS != "windows" {
		// CreateTemp makes 0600; a ply running as another user must still read it.
		if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o644 {
			t.Errorf("mode = %o, want 644", fi.Mode().Perm())
		}
	}
	// The same picture again is the same ref and the same single file: not written
	// again (the folder is read-only here), but made young again, so that Prune
	// leaves it alone until the caller pins it.
	old := time.Now().Add(-2 * plexPruneGrace).Truncate(time.Second)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		plex := filepath.Join(c.dir, plexDir)
		if err := os.Chmod(plex, 0o555); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(plex, 0o755)
	}
	again, err := ImportPlexImage(c.dir, jpegBytes)
	if fi, _ := os.Stat(path); time.Since(fi.ModTime()) > time.Minute {
		t.Errorf("re-import did not refresh the mtime: %v", fi.ModTime())
	}
	if runtime.GOOS != "windows" {
		os.Chmod(filepath.Join(c.dir, plexDir), 0o755)
	}
	if err != nil || again != ref {
		t.Errorf("again = %q, %v; want %q", again, err, ref)
	}
	if got := filesUnder(t, filepath.Join(c.dir, plexDir)); len(got) != 1 {
		t.Errorf("files = %v, want one", got)
	}
	// Another picture is another file, by its own type.
	pref, err := ImportPlexImage(c.dir, pngBytes)
	if pf, _ := PlexFile(pref); err != nil || pref == ref || filepath.Ext(pf) != ".png" {
		t.Errorf("png ref = %q, %v", pref, err)
	}
	wref, err := ImportPlexImage(c.dir, webpBytes)
	if wf, _ := PlexFile(wref); err != nil || filepath.Ext(wf) != ".webp" {
		t.Errorf("webp ref = %q, %v", wref, err)
	}
	if _, err := ImportPlexImage(c.dir, []byte("<html>not a picture</html>")); !errors.Is(err, ErrBadImage) {
		t.Errorf("not a picture: %v, want ErrBadImage", err)
	}
}

func TestPlexImageNames(t *testing.T) {
	c := newCache(t, newImageServer(t, nil))
	for _, bad := range []string{"", "abc.jpg", "../" + string(bytes.Repeat([]byte("a"), 64)) + ".jpg",
		string(bytes.Repeat([]byte("A"), 64)) + ".jpg", string(bytes.Repeat([]byte("a"), 64)) + ".gif"} {
		if _, err := c.PlexImage(bad); !errors.Is(err, ErrBadImage) {
			t.Errorf("PlexImage(%q) = %v, want ErrBadImage", bad, err)
		}
	}
	missing := string(bytes.Repeat([]byte("0"), 64)) + ".jpg"
	if _, err := c.PlexImage(missing); !errors.Is(err, ErrImageUnavailable) {
		t.Errorf("a valid name with no file: %v, want ErrImageUnavailable", err)
	}
	if _, ok := PlexFile("tmdb:/" + missing); ok {
		t.Error("a TMDB ref read as an imported one")
	}
}

// Prune drops an imported image nothing uses any more, and keeps the one in use and
// one just imported (its pin may be on its way).
func TestPrunePlexImages(t *testing.T) {
	c := newCache(t, newImageServer(t, nil))
	keep, err := ImportPlexImage(c.dir, jpegBytes)
	if err != nil {
		t.Fatal(err)
	}
	gone, err := ImportPlexImage(c.dir, pngBytes)
	if err != nil {
		t.Fatal(err)
	}
	young, err := ImportPlexImage(c.dir, webpBytes)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * plexPruneGrace)
	for _, ref := range []string{keep, gone} {
		f, _ := PlexFile(ref)
		if err := os.Chtimes(filepath.Join(c.dir, plexDir, f), old, old); err != nil {
			t.Fatal(err)
		}
	}
	// A temp file of an import under way is left alone.
	if err := os.WriteFile(filepath.Join(c.dir, plexDir, ".dl-123"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	n, err := c.Prune(t.Context(), map[string]bool{keep: true}, nil)
	if err != nil || n != 1 {
		t.Fatalf("pruned %d, %v; want 1", n, err)
	}
	kf, _ := PlexFile(keep)
	gf, _ := PlexFile(gone)
	if _, err := c.PlexImage(kf); err != nil {
		t.Errorf("the image in use was pruned: %v", err)
	}
	if _, err := c.PlexImage(gf); !errors.Is(err, ErrImageUnavailable) {
		t.Errorf("the unused image is still there: %v", err)
	}
	if yf, _ := PlexFile(young); func() error { _, err := c.PlexImage(yf); return err }() != nil {
		t.Error("a just-imported image was pruned")
	}
	if _, err := os.Stat(filepath.Join(c.dir, plexDir, ".dl-123")); err != nil {
		t.Errorf("a temp file was pruned: %v", err)
	}
	// No plex folder at all is not an error.
	empty := newCache(t, newImageServer(t, nil))
	if _, err := empty.Prune(t.Context(), nil, nil); err != nil {
		t.Errorf("prune without a plex folder: %v", err)
	}
}
