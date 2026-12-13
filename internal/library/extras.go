package library

import (
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"ply/internal/store"
)

// Extras, as Plex lays them out and as release groups name them: in a folder, by a
// suffix on the file name, or by a marker word in it (docs/M14-EXTRAS.md, "Reading
// rules").
var (
	// reExtraName is Plex's "<name>-featurette" and the other suffixes, with no space
	// before the dash. Group 1 is the name, group 2 the type.
	reExtraName = regexp.MustCompile(`(?i)^(.*)-(behindthescenes|deleted|featurette|interview|scene|short|other)$`)
	// reExtraMarker is the scene style: the table's markers as whole words, one named
	// alternative per type. The words of a marker may be split by ".", "_", "-" or space.
	reExtraMarker = regexp.MustCompile(`(?i)\b(?:(?P<behindthescenes>behind[\s._-]+the[\s._-]+scenes|making[\s._-]+of)|` +
		`(?P<deleted>deleted[\s._-]+scenes?)|(?P<featurette>featurettes?)|(?P<interview>interviews?)|` +
		`(?P<other>extras?|bonus|bloopers?|gag[\s._-]+reel))\b`)
	// reSeasonOnly is the season a series' extra names in its stem, before the marker.
	reSeasonOnly = regexp.MustCompile(`(?i)\b(?:s|season[\s._-]*)(\d{1,2})\b`)
)

// extraDirs are the folders a film or a show keeps its extras in, by type. A folder is
// matched case-insensitively and with "." and "_" read as spaces (see extraTypeOfDir).
var extraDirs = map[string]string{
	"featurettes":       store.ExtraFeaturette,
	"behind the scenes": store.ExtraBehindTheScenes,
	"deleted scenes":    store.ExtraDeleted,
	"interviews":        store.ExtraInterview,
	"scenes":            store.ExtraScene,
	"shorts":            store.ExtraShort,
	"other":             store.ExtraOther,
	"extras":            store.ExtraOther,
	"extra":             store.ExtraOther,
	"bonus":             store.ExtraOther,
}

// extraLabels are the types' labels in the singular: an extra's name when the file name
// does not give one ("Featurette", "Extra").
var extraLabels = map[string]string{
	store.ExtraFeaturette:      "Featurette",
	store.ExtraBehindTheScenes: "Behind the scenes",
	store.ExtraDeleted:         "Deleted scene",
	store.ExtraInterview:       "Interview",
	store.ExtraScene:           "Scene",
	store.ExtraShort:           "Short",
	store.ExtraOther:           "Extra",
}

// filmRootDirs are the extras folder names that a films root may also use for its films: at
// a films root, a folder with one of these names holds films, not extras (docs/M14-EXTRAS.md,
// "Reading rules"). The unambiguous dumps (Featurettes, Behind The Scenes, Deleted Scenes,
// Interviews) are extras folders wherever they are, so they are not here.
var filmRootDirs = map[string]bool{
	"scenes": true, "shorts": true, "other": true, "extras": true, "extra": true, "bonus": true,
}

// extraTypeOfDir is the type of an extras folder, and whether name is one. clean reads
// "." and "_" as spaces and collapses them, so the names match as they read.
func extraTypeOfDir(name string) (typ string, ok bool) {
	typ, ok = extraDirs[strings.ToLower(clean(name))]
	return typ, ok
}

// isFilmRootDir reports whether dir is a folder straight in a films root whose name is also
// an extras folder: at a films root that is a folder of films ("Shorts" holds short films).
func isFilmRootDir(dir, root string) bool {
	return filepath.Clean(filepath.Dir(dir)) == filepath.Clean(root) &&
		filmRootDirs[strings.ToLower(clean(filepath.Base(dir)))]
}

// markerType is the type of the marker reExtraMarker matched: each alternative is a
// named group whose name is the type's own (store's Extra* consts).
func markerType(i []int) string {
	for at, name := range reExtraMarker.SubexpNames() {
		if at > 0 && i[2*at] >= 0 {
			return strings.ToLower(name)
		}
	}
	return ""
}

// extraOf reads path as one of a film's or a show's extras, and says false when it is
// none of them. A root with no type reads as films do.
func extraOf(r Root, path string) (Parsed, bool) {
	dir := filepath.Dir(path)
	stem := baseStem(path)

	// Plex's folder: the direct parent is one of the extras folders — but never the root
	// itself, whose own name can be one (a root of "Shorts" holds films, and a show called
	// "Extras" keeps its numbered episodes), for every kind.
	folderType, inExtrasDir := extraTypeOfDir(filepath.Base(dir))
	if filepath.Clean(dir) == filepath.Clean(r.Path) {
		inExtrasDir = false
	}
	// At a films root the ambiguous names are folders of films: "Shorts" holds short films,
	// and taking it for extras would make every one of them invisible (IR1).
	if inExtrasDir && r.Kind != KindShows && isFilmRootDir(dir, r.Path) {
		inExtrasDir = false
	}
	if inExtrasDir {
		p := Parsed{Kind: store.KindExtra, ExtraType: folderType, ExtraName: extraName(stem, folderType)}
		if r.Kind == KindShows {
			// The show's own folder can be named like an extras folder too (a show called
			// "Extras"): when it is the only folder below the root, a numbered episode in it
			// stays an episode.
			if dirs, _ := dirsBelow(r.Path, path); len(dirs) == 1 {
				if _, found := matchEpisode(stem); found {
					return Parsed{}, false
				}
			}
			return seriesExtra(r.Path, path, p, stem), true
		}
		owner := filepath.Dir(dir)
		if filepath.Clean(owner) == filepath.Clean(r.Path) {
			return p, true // an extras folder straight in a films root is nobody's
		}
		// A film's extra keeps Season 0, the field's zero: Show "" is what says that it has
		// no season at all, so that the API's extraSeason does not read it as Specials.
		p.OwnerDir = owner
		p.Title, p.Year = parseMovie(dirStem(filepath.Base(owner)))
		return p, true
	}

	// Plex's suffix on the name: "<name>-featurette".
	if m := reExtraName.FindStringSubmatch(stem); m != nil {
		typ := strings.ToLower(m[2])
		p := Parsed{Kind: store.KindExtra, ExtraType: typ, ExtraName: extraName(m[1], typ)}
		if r.Kind == KindShows {
			// A numbered episode is an episode, whatever its suffix says (IR3), as a
			// marker word's does not make one.
			if _, found := matchEpisode(stem); found {
				return Parsed{}, false
			}
			return seriesExtra(r.Path, path, p, m[1]), true
		}
		p.OwnerDir = dir
		p.Title, p.Year = parseMovie(m[1])
		return p, true
	}

	// The scene style: a marker word in the name.
	i := reExtraMarker.FindStringSubmatchIndex(stem)
	if i == nil {
		return Parsed{}, false
	}
	typ := markerType(i)
	if r.Kind == KindShows {
		if _, found := matchEpisode(stem); found {
			return Parsed{}, false // a real episode, whatever its title says
		}
		return seriesExtra(r.Path, path, Parsed{Kind: store.KindExtra, ExtraType: typ,
			ExtraName: extraName(stem[i[1]:], typ)}, stem[:i[0]]), true
	}
	// A film's: the marker comes after the film's year, never before it ("Extras (2005)"
	// is a film).
	title, year := parseMovie(stem[:i[0]])
	if year == 0 {
		return Parsed{}, false
	}
	return Parsed{Kind: store.KindExtra, ExtraType: typ, ExtraName: extraName(stem[i[1]:], typ),
		Title: title, Year: year, OwnerDir: dir}, true
}

// seriesExtra fills the show's fields of a series' extra: the show is the file's show
// folder, and Title is the show's (what the player calls it). The season is the
// enclosing Season folder's, else one the stem names before the marker, else -1.
func seriesExtra(root, path string, p Parsed, before string) Parsed {
	p.OwnerDir = extraShowDir(root, path)
	p.Show = ShowName(root, p.OwnerDir)
	p.Title = p.Show
	p.Season = -1
	dirs, _ := dirsBelow(root, path)
	for _, dir := range slices.Backward(dirs) {
		if season, ok := seasonOfDir(dir); ok {
			p.Season = season
			return p
		}
	}
	if m := reSeasonOnly.FindStringSubmatch(before); m != nil {
		p.Season, _ = strconv.Atoi(m[1])
	}
	return p
}

// extraShowDir is ShowDir for an extra: a Season folder is not the show's folder, nor is
// the extras folder the file itself sits in. A root that is the show's own folder names
// the show itself.
func extraShowDir(root, path string) string {
	dirs, under := dirsBelow(root, path)
	if !under {
		return ShowDir(root, path)
	}
	extrasDir := filepath.Dir(path)
	_, inExtras := extraTypeOfDir(filepath.Base(extrasDir))
	for _, dir := range dirs {
		full := filepath.Join(root, dir)
		if isSeasonDir(dir) || (inExtras && filepath.Clean(full) == filepath.Clean(extrasDir)) {
			continue
		}
		return full
	}
	return root
}

// extraName is an extra's name from the part of the file name that gives it: junk cut,
// cleaned, and the type's label when nothing is left.
func extraName(s, typ string) string {
	if name := clean(cutJunk(s)); name != "" {
		return name
	}
	return extraLabels[typ]
}
