package library

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"ply/internal/store"
)

func TestTrailerOf(t *testing.T) {
	m, tv := Root{Path: "/m", Kind: KindMovies}, Root{Path: "/tv", Kind: KindShows}
	vivre := "/m/Vivre sa vie (1962)"
	film := func(dir, title string, year int) Parsed {
		return Parsed{Kind: store.KindTrailer, Title: title, Year: year, OwnerDir: dir}
	}
	show := func(name string) Parsed {
		return Parsed{Kind: store.KindTrailer, Title: name, Show: name, OwnerDir: "/tv/" + name} // titled after the show: the player says so
	}
	for _, c := range []struct {
		root Root
		path string
		want Parsed
		ok   bool
	}{
		{m, vivre + "/Vivre sa vie (1962)-trailer.mp4", film(vivre, "Vivre sa vie", 1962), true},
		{m, vivre + "/Trailers/Bande-annonce.mkv", film(vivre, "Vivre sa vie", 1962), true},
		{m, vivre + "/trailer/x.mp4", film(vivre, "Vivre sa vie", 1962), true},
		{m, "/m/Heat (1995)-trailer.mp4", film("/m", "Heat", 1995), true},
		{m, "/m/Heat (1995).trailer.mkv", film("/m", "Heat", 1995), true},
		{m, "/m/Heat (1995) - trailer.mkv", film("/m", "Heat", 1995), true},
		{m, "/m/Trailers/x.mp4", Parsed{Kind: store.KindTrailer}, true}, // nobody's
		{tv, "/tv/The Wire/The Wire-trailer.mp4", show("The Wire"), true},
		{tv, "/tv/The Wire/Trailers/s1.mp4", show("The Wire"), true},
		{tv, "/tv/The Wire/Season 1/Trailers/t.mp4", show("The Wire"), true},
		{tv, "/tv/Trailer Park Boys/Season 1/Trailer Park Boys S01E01.mkv", Parsed{}, false},
		{m, "/m/The Trailer (2020).mkv", Parsed{}, false},
		{m, "/m/Trailer (2020)/Trailer (2020).mkv", Parsed{}, false},
	} {
		got, ok := trailerOf(c.root, c.path)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("trailerOf(%s) = %+v, %v; want %+v, %v", c.path, got, ok, c.want, c.ok)
		}
		if p := ParseNameIn(c.root, c.path); c.ok && p != c.want {
			t.Errorf("ParseNameIn(%s) = %+v; want %+v", c.path, p, c.want)
		}
	}
}

func TestShowDir(t *testing.T) {
	for path, want := range map[string]string{
		"/tv/The Wire/Season 1/x.mkv": "/tv/The Wire",
		"/tv/The Wire/x.mkv":          "/tv/The Wire",
		"/tv/Season 1/x.mkv":          "/tv", // the root is the show's folder
		"/tv/x S01E01.mkv":            "/tv",
	} {
		if got := ShowDir("/tv", path); got != want {
			t.Errorf("ShowDir(%s) = %s, want %s", path, got, want)
		}
	}
}

func kindOf(e *env, path string) (kind, owner string) {
	e.t.Helper()
	if err := e.raw().QueryRow(`SELECT kind, owner_dir FROM items WHERE path = ?`, path).Scan(&kind, &owner); err != nil {
		e.t.Fatalf("%s: %v", path, err)
	}
	return kind, owner
}

// A film's folder with one version, its trailer and a featurette: one film, one
// trailer and one extra. A series' scene-style extra is an extra too, never an episode
// for review.
func TestScanIndexesExtras(t *testing.T) {
	t.Run("films", func(t *testing.T) {
		e := newEnv(t)
		root := filepath.Join(t.TempDir(), "Movies")
		dir := filepath.Join(root, "Heat (1995)")
		for _, f := range []string{"Heat (1995) - 1080p.mkv", "Heat (1995)-trailer.mp4", "Featurettes/f.mkv"} {
			write(t, filepath.Join(dir, f), f)
		}
		e.setRoots(movies(root))
		if n := e.countRaw(`SELECT COUNT(*) FROM items WHERE kind = 'movie'`); n != 1 {
			t.Errorf("films: %d, want 1", n)
		}
		if kind, owner := kindOf(e, filepath.Join(dir, "Heat (1995)-trailer.mp4")); kind != store.KindTrailer || owner != dir {
			t.Errorf("the trailer: %s, %s", kind, owner)
		}
		featurette := filepath.Join(dir, "Featurettes/f.mkv")
		if kind, owner := kindOf(e, featurette); kind != store.KindExtra || owner != dir {
			t.Errorf("the featurette: %s, %s; want an extra of %s", kind, owner, dir)
		}
		if owner, typ, name := extraRow(e, featurette); owner != dir || typ != store.ExtraFeaturette || name != "f" {
			t.Errorf("the featurette = %q, %q of %q", typ, name, owner)
		}
	})

	t.Run("series", func(t *testing.T) {
		e := newEnv(t)
		root := filepath.Join(t.TempDir(), "TV")
		showDir := filepath.Join(root, "Sherlock")
		path := filepath.Join(showDir, "Season 3", "Sherlock.S03.Extra.Unlocking.Sherlock.mkv")
		write(t, path, "e")
		e.setRoots(shows(root))
		if kind, owner := kindOf(e, path); kind != store.KindExtra || owner != showDir {
			t.Fatalf("the extra: %s, %s; want an extra of %s", kind, owner, showDir)
		}
		if owner, typ, name := extraRow(e, path); owner != showDir || typ != store.ExtraOther || name != "Unlocking Sherlock" {
			t.Errorf("the extra = %q, %q of %q", typ, name, owner)
		}
		if n := e.countRaw(`SELECT COUNT(*) FROM items WHERE path = ? AND needs_review = 0`, path); n != 1 {
			t.Errorf("the extra is flagged for review")
		}
		// The extra is not an episode of the show: nobody has to review Sherlock.
		list, err := e.st.ReviewList(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range list {
			if r.Show == "Sherlock" {
				t.Errorf("the review list has Sherlock: %+v", r)
			}
		}
	})
}

// A trailer an earlier version indexed as a film is a trailer once the folder is read again.
func TestRereadTurnsOldRowsIntoTrailers(t *testing.T) {
	e := newEnv(t)
	root := filepath.Join(t.TempDir(), "Movies")
	path := filepath.Join(root, "Film (2000)", "Film (2000)-trailer.mp4")
	write(t, filepath.Join(root, "Film (2000)", "Film (2000).mkv"), "f")
	write(t, path, "t")
	e.setRoots(movies(root))
	e.execRaw(`UPDATE items SET kind = 'movie', owner_dir = '', title = 'Film (2000)-trailer' WHERE path = ?`, path)
	var rerr error
	e.s.Reread([]string{root}, func(_ string, err error) { rerr = err })
	e.s.Wait()
	if kind, owner := kindOf(e, path); rerr != nil || kind != store.KindTrailer || owner != filepath.Dir(path) {
		t.Errorf("after the reread: %s, %s, %v", kind, owner, rerr)
	}
}

// A file ply wrote itself is indexed at once, not after the settle time a scan waits for.
func TestIndexFileSkipsSettle(t *testing.T) {
	e := newEnv(t)
	root := filepath.Join(t.TempDir(), "Movies")
	write(t, filepath.Join(root, "Film (2000)", "Film (2000).mkv"), "f")
	e.setRoots(movies(root))
	e.s.SetSettle(time.Hour)
	changed := 0
	e.s.OnChanged(func() { changed++ })
	path := filepath.Join(root, "Film (2000)", "Film (2000)-trailer.mp4")
	write(t, path, "t")
	if _, err := e.s.ScanDirs(context.Background(), []Dir{{Path: filepath.Dir(path)}}); err != nil {
		t.Fatal(err)
	}
	if n := e.countRaw(`SELECT COUNT(*) FROM items WHERE path = ?`, path); n != 0 {
		t.Fatal("control: a scan indexed a file written just now")
	}
	id, err := e.s.IndexFile(context.Background(), path)
	if err != nil || id == 0 {
		t.Fatalf("IndexFile = %d, %v", id, err)
	}
	if kind, owner := kindOf(e, path); kind != store.KindTrailer || owner != filepath.Dir(path) || changed != 1 {
		t.Errorf("indexed: %s, %s; library changed %d times, want 1", kind, owner, changed)
	}
}

func TestIndexFileOutsideRoots(t *testing.T) {
	e := newEnv(t)
	e.setRoots(movies(filepath.Join(t.TempDir(), "Movies")))
	path := filepath.Join(t.TempDir(), "elsewhere.mp4")
	write(t, path, "x")
	if _, err := e.s.IndexFile(context.Background(), path); !errors.Is(err, ErrNotInRoot) {
		t.Errorf("IndexFile outside the folders: %v, want ErrNotInRoot", err)
	}
}

// Roots are the folders the scanner has now, with their types.
func TestScannerRoots(t *testing.T) {
	e := newEnv(t)
	m := movies(filepath.Join(t.TempDir(), "Movies"))
	e.setRoots(m)
	if got := e.s.Roots(); len(got) != 1 || got[0] != m {
		t.Errorf("Roots = %v, want [%v]", got, m)
	}
}
