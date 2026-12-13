package library

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ply/internal/store"
)

// The Types table and the Reading rules, row by row (docs/M14-EXTRAS.md): Plex's
// folder and suffix layouts and the scene style, for films and series, and the names
// and films that must stay what they are.
func TestExtraOf(t *testing.T) {
	m := Root{Path: "/m", Kind: KindMovies}
	untyped := Root{Path: "/m"} // a folder nobody typed yet reads as films
	tv := Root{Path: "/tv", Kind: KindShows}
	sherlock := Root{Path: "/tv/Sherlock", Kind: KindShows} // a root that is the show's own folder
	tvExtras := Root{Path: "/tv/Extras", Kind: KindShows}   // ... named for an extras folder too
	shorts := Root{Path: "/m/Shorts", Kind: KindMovies}     // a films root named for an extras folder

	extra := func(typ, name string) Parsed {
		return Parsed{Kind: store.KindExtra, ExtraType: typ, ExtraName: name}
	}
	// A film's extra owns the folder above it; Title and Year are that folder's name
	// (or, scene style, the stem's).
	film := func(typ, name, dir, title string, year int) Parsed {
		p := extra(typ, name)
		p.OwnerDir, p.Title, p.Year = dir, title, year
		return p
	}
	// A series' extra is titled after the show, and owned by the show's folder.
	show := func(typ, name, showName string, season int) Parsed {
		p := extra(typ, name)
		p.Show, p.Title, p.OwnerDir, p.Season = showName, showName, "/tv/"+showName, season
		return p
	}

	tests := []struct {
		root Root
		path string
		want Parsed
		ok   bool
		kind string // not an extra: what ParseNameIn reads instead
	}{
		// Series, anywhere below the show's folder.
		{tv, "/tv/Sherlock/Season 3/Sherlock.S03.Extra.Unlocking.Sherlock.1080p.WEB-DL.AAC2.0.H.264-BS.mkv",
			show(store.ExtraOther, "Unlocking Sherlock", "Sherlock", 3), true, ""},
		{tv, "/tv/Sherlock/Sherlock.S03.Featurette.The.Fall.mkv",
			show(store.ExtraFeaturette, "The Fall", "Sherlock", 3), true, ""}, // the season comes from S03
		{tv, "/tv/Sherlock/Featurettes/Making Sherlock.mkv",
			show(store.ExtraFeaturette, "Making Sherlock", "Sherlock", -1), true, ""},
		{tv, "/tv/Sherlock/Season 2/Deleted Scenes/x.mkv",
			show(store.ExtraDeleted, "x", "Sherlock", 2), true, ""},
		{tv, "/tv/Sherlock/Specials/Featurettes/y.mkv",
			show(store.ExtraFeaturette, "y", "Sherlock", 0), true, ""},
		// A Specials folder is a Season folder: its numbered episodes stay episodes.
		{tv, "/tv/Sherlock/Specials/Sherlock.S00E01.The.Abominable.Bride.mkv", Parsed{}, false, store.KindEpisode},
		// An episode with a marker word in its title stays an episode.
		{tv, "/tv/The Office/Season 2/The.Office.S02E05.Extra.Credit.mkv", Parsed{}, false, store.KindEpisode},
		{tv, "/tv/Trailer Park Boys/Season 1/Trailer Park Boys S01E01.mkv", Parsed{}, false, store.KindEpisode},
		{tv, "/tv/Sherlock/Sherlock-behindthescenes.mkv",
			show(store.ExtraBehindTheScenes, "Sherlock", "Sherlock", -1), true, ""},
		{sherlock, "/tv/Sherlock/Extras/z.mkv",
			show(store.ExtraOther, "z", "Sherlock", -1), true, ""},
		// A root is never its own extras folder, for shows too (IR2): a show whose folder is
		// named like one keeps its numbered episodes, while its extras folders still work.
		{tvExtras, "/tv/Extras/Extras.S01E01.mkv", Parsed{}, false, store.KindEpisode},
		{tvExtras, "/tv/Extras/Featurettes/z.mkv",
			show(store.ExtraFeaturette, "z", "Extras", -1), true, ""},
		{tvExtras, "/tv/Extras/Season 1/Extras.S01E01.mkv", Parsed{}, false, store.KindEpisode},
		// A Plex suffix does not override an episode number (IR3).
		{tv, "/tv/Show/Show.S01E05-The-Interview.mkv", Parsed{}, false, store.KindEpisode},
		// The show's folder is the first folder below the root (ShowDir), even when it is
		// named like an extras folder: only the file's own extras folder is skipped.
		{tv, "/tv/Extras/Featurettes/x.mkv",
			show(store.ExtraFeaturette, "x", "Extras", -1), true, ""},
		{tv, "/tv/Show/Season 1/Disc 1/Featurettes/x.mkv",
			show(store.ExtraFeaturette, "x", "Show", 1), true, ""},
		{untyped, "/m/Heat (1995)/Featurettes/m.mkv",
			film(store.ExtraFeaturette, "m", "/m/Heat (1995)", "Heat", 1995), true, ""},

		// Films: the folder, the suffix and the scene style.
		{m, "/m/Heat (1995)/Featurettes/Making of.mkv",
			film(store.ExtraFeaturette, "Making of", "/m/Heat (1995)", "Heat", 1995), true, ""},
		{m, "/m/Heat (1995)/Behind.The.Scenes/a.mkv",
			film(store.ExtraBehindTheScenes, "a", "/m/Heat (1995)", "Heat", 1995), true, ""}, // dots read as spaces
		{m, "/m/Heat (1995)/Making of-featurette.mkv",
			film(store.ExtraFeaturette, "Making of", "/m/Heat (1995)", "Making of", 0), true, ""},
		{m, "/m/Heat (1995)/Featurettes/Featurette.mkv",
			film(store.ExtraFeaturette, "Featurette", "/m/Heat (1995)", "Heat", 1995), true, ""},
		{m, "/m/Heat.1995.Featurette.Making.Heat.1080p.mkv",
			film(store.ExtraFeaturette, "Making Heat", "/m", "Heat", 1995), true, ""},
		{m, "/m/Heat (1995)/Heat (1995) - Deleted Scenes.mkv",
			film(store.ExtraDeleted, "Deleted scene", "/m/Heat (1995)", "Heat", 1995), true, ""},
		// A marker before the year is a title, not an extra.
		{m, "/m/Extras (2005).mkv", Parsed{}, false, store.KindMovie},
		{m, "/m/Bonus.Track.2019.mkv", Parsed{}, false, store.KindMovie},
		// An extras folder straight in a films root is nobody's.
		{m, "/m/Featurettes/x.mkv", film(store.ExtraFeaturette, "x", "", "", 0), true, ""},
		// At a films root the collection names hold films, not extras (IR1); the unambiguous
		// dumps above stay extras, and inside a title's own folder all seven are extras folders.
		{m, "/m/Shorts/My Short (2020).mkv", Parsed{}, false, store.KindMovie},
		{m, "/m/Other/The Film (2019).mkv", Parsed{}, false, store.KindMovie},
		{m, "/m/Extras/x.mkv", Parsed{}, false, store.KindMovie},
		{m, "/m/Heat (1995)/Shorts/Making.mkv",
			film(store.ExtraShort, "Making", "/m/Heat (1995)", "Heat", 1995), true, ""},
		// A root is never its own extras folder: a films root named for one holds films, and
		// a show whose folder is named for one keeps its numbered episodes.
		{shorts, "/m/Shorts/My Short (2020).mkv", Parsed{}, false, store.KindMovie},
		{tv, "/tv/Extras/Extras.S01E01.mkv", Parsed{}, false, store.KindEpisode},
		// Trailers are trailers: trailerOf asks first.
		{m, "/m/Heat (1995)/Heat (1995)-trailer.mp4", Parsed{}, false, store.KindTrailer},
		{m, "/m/Heat (1995)/Trailers/t.mp4", Parsed{}, false, store.KindTrailer},
	}
	for _, c := range tests {
		got, ok := extraOf(c.root, c.path)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("extraOf(%s) = %+v, %v; want %+v, %v", c.path, got, ok, c.want, c.ok)
		}
		p := ParseNameIn(c.root, c.path)
		if c.ok {
			if p != c.want {
				t.Errorf("ParseNameIn(%s) = %+v; want %+v", c.path, p, c.want)
			}
			continue
		}
		if p.Kind != c.kind {
			t.Errorf("ParseNameIn(%s) = %+v; want a %s", c.path, p, c.kind)
		}
	}

	// Positive controls for the Specials rules: the folder is a season, and its
	// numbered episode keeps its number.
	if p := ParseNameIn(tv, "/tv/Sherlock/Specials/Sherlock.S00E01.The.Abominable.Bride.mkv"); p.Kind != store.KindEpisode ||
		p.Season != 0 || p.Episode != 1 {
		t.Errorf("the Specials episode = %+v; want season 0, episode 1", p)
	}
	if p := ParseNameIn(tv, "/tv/The Office/Season 2/The.Office.S02E05.Extra.Credit.mkv"); p.Kind != store.KindEpisode || p.Episode != 5 {
		t.Errorf("The Office's episode = %+v; want episode 5", p)
	}
	// Positive controls for the root rules: the film under a Shorts root keeps its name and
	// year, and the episode in the Extras show keeps its number.
	if p := ParseNameIn(shorts, "/m/Shorts/My Short (2020).mkv"); p.Kind != store.KindMovie || p.Title != "My Short" || p.Year != 2020 {
		t.Errorf("a film in a Shorts root = %+v; want My Short (2020)", p)
	}
	if p := ParseNameIn(tv, "/tv/Extras/Extras.S01E01.mkv"); p.Kind != store.KindEpisode || p.Show != "Extras" ||
		p.Season != 1 || p.Episode != 1 {
		t.Errorf("the Extras show's episode = %+v; want Extras S01E01", p)
	}
	// The same show as the root itself, at the root and in a Season folder (IR2).
	if p := ParseNameIn(tvExtras, "/tv/Extras/Extras.S01E01.mkv"); p.Kind != store.KindEpisode || p.Show != "Extras" ||
		p.Season != 1 || p.Episode != 1 {
		t.Errorf("the Extras root's own episode = %+v; want Extras S01E01", p)
	}
	if p := ParseNameIn(tvExtras, "/tv/Extras/Season 1/Extras.S01E01.mkv"); p.Kind != store.KindEpisode || p.Show != "Extras" ||
		p.Season != 1 || p.Episode != 1 {
		t.Errorf("the Extras root's Season 1 episode = %+v; want Extras S01E01", p)
	}
	// The films the collection names hold, and the episode a suffix must not take (IR1, IR3).
	if p := ParseNameIn(m, "/m/Other/The Film (2019).mkv"); p.Kind != store.KindMovie || p.Title != "The Film" || p.Year != 2019 {
		t.Errorf("a film in an Other root = %+v; want The Film (2019)", p)
	}
	if p := ParseNameIn(m, "/m/Extras/x.mkv"); p.Kind != store.KindMovie || p.Title != "x" {
		t.Errorf("a film in an Extras root = %+v; want the film x", p)
	}
	if p := ParseNameIn(tv, "/tv/Show/Show.S01E05-The-Interview.mkv"); p.Kind != store.KindEpisode ||
		p.Show != "Show" || p.Season != 1 || p.Episode != 5 {
		t.Errorf("a suffixed episode = %+v; want Show S01E05", p)
	}
}

// extraRow is an extra's fields as the scanner stored them.
func extraRow(e *env, path string) (owner, typ, name string) {
	e.t.Helper()
	if err := e.raw().QueryRow(`SELECT owner_dir, extra_type, extra_name FROM items WHERE path = ?`, path).
		Scan(&owner, &typ, &name); err != nil {
		e.t.Fatalf("%s: %v", path, err)
	}
	return owner, typ, name
}

// A re-reading that finds the same names leaves an extra's fields alone: readings
// carries them, so a root read again does not blank what the scan wrote.
func TestRereadKeepsExtrasFields(t *testing.T) {
	e := newEnv(t)
	root := filepath.Join(t.TempDir(), "Movies")
	path := filepath.Join(root, "Heat (1995)", "Featurettes", "Making of.mkv")
	write(t, path, "f")
	e.setRoots(movies(root))

	dir := filepath.Dir(filepath.Dir(path))
	if kind, owner := kindOf(e, path); kind != store.KindExtra || owner != dir {
		t.Fatalf("control: the featurette is an extra of %s: %s, %s", dir, kind, owner)
	}
	if owner, typ, name := extraRow(e, path); owner != dir || typ != store.ExtraFeaturette || name != "Making of" {
		t.Fatalf("control: extra = %q, %q of %q", typ, name, owner)
	}

	release := e.hold()
	defer release()
	if ids, err := e.s.reparse(context.Background(), root, nil); err != nil || len(ids) != 0 {
		t.Errorf("reparse = %v, %v; want nothing to change", ids, err)
	}
	if owner, typ, name := extraRow(e, path); owner != dir || typ != store.ExtraFeaturette || name != "Making of" {
		t.Errorf("after the re-read: extra = %q, %q of %q; want featurette, Making of of %q", typ, name, owner, dir)
	}
}

// Rows an earlier version indexed under the old rules become extras once the typed
// folders are read again (docs/M14-EXTRAS.md, "Data"): an episode-0 extra, and a
// scene-style extra that was taken for a second version of its film.
func TestRereadMakesExtrasOfOldRows(t *testing.T) {
	e := newEnv(t)
	moviesRoot := filepath.Join(t.TempDir(), "Movies")
	tvRoot := filepath.Join(t.TempDir(), "TV")
	filmPath := filepath.Join(moviesRoot, "Heat.1995.mkv")
	versionPath := filepath.Join(moviesRoot, "Heat.1995.Featurette.Making.Heat.mkv")
	showDir := filepath.Join(tvRoot, "Sherlock")
	episodePath := filepath.Join(showDir, "Season 3", "Sherlock.S03.Extra.Unlocking.Sherlock.mkv")
	write(t, filmPath, "f")
	write(t, versionPath, "x")
	write(t, episodePath, "x")
	e.setRoots(movies(moviesRoot), shows(tvRoot))

	// The film a match, and the featurette stored as its second version.
	film := e.item(filmPath).Item
	e.matchMovie(film.ID, 949, store.MatchMatched)
	e.execRaw(`UPDATE items SET kind = 'movie', title = 'Heat', year = 1995, show = '', owner_dir = '',
		title_id = (SELECT title_id FROM items WHERE path = ?), match_state = 'matched',
		extra_type = '', extra_name = '' WHERE path = ?`, filmPath, versionPath)
	// The scene-style extra stored as an episode with no number, as the old reader took it.
	e.execRaw(`UPDATE items SET kind = 'episode', show = 'Sherlock', season = 3, episode = 0,
		needs_review = 1, owner_dir = '', title_id = NULL, match_state = 'disabled',
		extra_type = '', extra_name = '' WHERE path = ?`, episodePath)

	ctx := context.Background()
	heatID := e.item(filmPath).Item.TitleID
	if files, err := e.st.TitleFiles(ctx, heatID); err != nil || len(files) != 2 {
		t.Fatalf("control: Heat has %d files, %v; want the film and the featurette", len(files), err)
	}
	list, err := e.st.ReviewList(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(list, func(r store.ReviewEntry) bool { return r.Show == "Sherlock" }) {
		t.Fatalf("control: Sherlock is to be reviewed: %+v", list)
	}

	e.s.Reread([]string{moviesRoot, tvRoot}, nil)
	e.s.Wait()

	if kind, owner := kindOf(e, versionPath); kind != store.KindExtra || owner != moviesRoot {
		t.Errorf("the featurette = %s, %q; want an extra of %s", kind, owner, moviesRoot)
	}
	if owner, typ, name := extraRow(e, versionPath); owner != moviesRoot || typ != store.ExtraFeaturette || name != "Making Heat" {
		t.Errorf("the featurette = %q, %q of %q; want featurette, Making Heat", typ, name, owner)
	}
	if kind, owner := kindOf(e, episodePath); kind != store.KindExtra || owner != showDir {
		t.Errorf("the episode-0 extra = %s, %q; want an extra of %s", kind, owner, showDir)
	}
	if owner, typ, name := extraRow(e, episodePath); owner != showDir || typ != store.ExtraOther || name != "Unlocking Sherlock" {
		t.Errorf("the episode-0 extra = %q, %q of %q; want extra, Unlocking Sherlock", typ, name, owner)
	}
	if files, err := e.st.TitleFiles(ctx, heatID); err != nil || len(files) != 1 || files[0].Path != filmPath {
		t.Errorf("Heat's files = %+v, %v; want only the film", files, err)
	}
	list, err = e.st.ReviewList(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(list, func(r store.ReviewEntry) bool { return r.Show == "Sherlock" }) {
		t.Errorf("Sherlock is still to be reviewed: %+v", list)
	}
}

// Every folder name, suffix and label of the Types table reaches its type: a typo in a
// key or an alternative would otherwise silently take a file for nothing (the coverage
// TestIsPlexExtra had before M14).
func TestExtraTablesReachEveryType(t *testing.T) {
	m, tv := Root{Path: "/m", Kind: KindMovies}, Root{Path: "/tv", Kind: KindShows}

	// The folder names as the table reads them; case does not matter, nor "." for a space.
	folders := map[string]string{
		"Featurettes":       store.ExtraFeaturette,
		"Behind The Scenes": store.ExtraBehindTheScenes,
		"Deleted Scenes":    store.ExtraDeleted,
		"Interviews":        store.ExtraInterview,
		"Scenes":            store.ExtraScene,
		"Shorts":            store.ExtraShort,
		"Other":             store.ExtraOther,
		"Extras":            store.ExtraOther,
		"Extra":             store.ExtraOther,
		"Bonus":             store.ExtraOther,
	}
	for name, want := range folders {
		dir := strings.ReplaceAll(name, " ", ".")
		if got, ok := extraTypeOfDir(name); !ok || got != want {
			t.Errorf("extraTypeOfDir(%q) = %q, %v; want %q", name, got, ok, want)
		}
		path := "/m/Heat (1995)/" + dir + "/x.mkv"
		if p, ok := extraOf(m, path); !ok || p.ExtraType != want || p.ExtraName != "x" || p.OwnerDir != "/m/Heat (1995)" {
			t.Errorf("extraOf(%s) = %+v, %v; want a %s extra of /m/Heat (1995)", path, p, ok, want)
		}
		path = "/tv/Sherlock/Season 3/" + dir + "/x.mkv"
		if p, ok := extraOf(tv, path); !ok || p.ExtraType != want || p.ExtraName != "x" || p.Show != "Sherlock" || p.Season != 3 {
			t.Errorf("extraOf(%s) = %+v, %v; want a %s extra of Sherlock, season 3", path, p, ok, want)
		}
	}
	// Nothing sits in the folder map without reaching a type through the classifier.
	for name, want := range extraDirs {
		if got, ok := extraTypeOfDir(name); !ok || got != want {
			t.Errorf("extraDirs[%q] reaches %q, %v; want %q", name, got, ok, want)
		}
	}

	// Every Plex suffix, and every type's singular label.
	labels := map[string]string{
		store.ExtraFeaturette:      "Featurette",
		store.ExtraBehindTheScenes: "Behind the scenes",
		store.ExtraDeleted:         "Deleted scene",
		store.ExtraInterview:       "Interview",
		store.ExtraScene:           "Scene",
		store.ExtraShort:           "Short",
		store.ExtraOther:           "Extra",
	}
	for _, typ := range store.ExtraTypes {
		path := "/m/Heat (1995)/Making of-" + typ + ".mkv"
		if p, ok := extraOf(m, path); !ok || p.ExtraType != typ || p.ExtraName != "Making of" || p.OwnerDir != "/m/Heat (1995)" {
			t.Errorf("extraOf(%s) = %+v, %v; want the -%s suffix", path, p, ok, typ)
		}
		want, known := labels[typ]
		switch {
		case !known:
			t.Errorf("no singular label for %s", typ)
		case extraLabels[typ] != want || extraName("", typ) != want:
			t.Errorf("the %s label = %q, %q; want %q", typ, extraLabels[typ], extraName("", typ), want)
		}
	}

	// Every scene marker of the table, and each marker group names a type (the group name
	// is how extraOf learns the type).
	markers := map[string]string{
		"Featurette":        store.ExtraFeaturette,
		"Featurettes":       store.ExtraFeaturette,
		"Behind the Scenes": store.ExtraBehindTheScenes,
		"Making of":         store.ExtraBehindTheScenes,
		"Deleted Scene":     store.ExtraDeleted,
		"Deleted Scenes":    store.ExtraDeleted,
		"Interview":         store.ExtraInterview,
		"Interviews":        store.ExtraInterview,
		"Extra":             store.ExtraOther,
		"Extras":            store.ExtraOther,
		"Bonus":             store.ExtraOther,
		"Blooper":           store.ExtraOther,
		"Bloopers":          store.ExtraOther,
		"Gag Reel":          store.ExtraOther,
	}
	for marker, want := range markers {
		dir := strings.ReplaceAll(marker, " ", ".")
		path := "/m/Heat.1995." + dir + ".Name.mkv"
		if p, ok := extraOf(m, path); !ok || p.ExtraType != want || p.ExtraName != "Name" {
			t.Errorf("extraOf(%s) = %+v, %v; want a %s extra named Name", path, p, ok, want)
		}
	}
	for at, name := range reExtraMarker.SubexpNames() {
		if at == 0 {
			continue
		}
		if labels[name] == "" {
			t.Errorf("the marker group %q is not a type of store.ExtraTypes", name)
		}
	}
}
