package store

import (
	"context"
	"slices"
	"testing"
)

// extras_test.go tests the extra kind (docs/M14-EXTRAS.md): an extra is a library item
// owned by its film or series as a trailer is, found by the same owner rules, and never
// listed as a film or an episode.

// extraAt is an extra as the library reads one: the fields of the path it came from.
func extraAt(path, ownerDir, title string, year int, show string, season int) *Item {
	return &Item{Kind: KindExtra, Title: title, Year: year, Show: show, Season: season, OwnerDir: ownerDir,
		Path: path, Root: "/media", Size: 10, MTime: 5, Container: "mp4", DurationSec: 120,
		ExtraType: ExtraFeaturette, ExtraName: title}
}

// addExtra indexes an extra the way the scanner does: the row, then the reading of its
// name, which is what makes it an aside (no title of its own, never matched).
func addExtra(t *testing.T, s *Store, it *Item) int64 {
	t.Helper()
	ctx := context.Background()
	id, err := s.UpsertItem(ctx, it, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetParsed(ctx, []ParsedRow{{ID: id, Kind: it.Kind, Title: it.Title, Year: it.Year,
		Show: it.Show, Season: it.Season, Episode: it.Episode, OwnerDir: it.OwnerDir,
		ExtraType: it.ExtraType, ExtraName: it.ExtraName}}); err != nil {
		t.Fatal(err)
	}
	return id
}

// extraIDs is TitleExtras' ids, checking that only extras come back.
func extraIDs(t *testing.T, s *Store, titleID int64) []int64 {
	t.Helper()
	list, err := s.TitleExtras(context.Background(), titleID)
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, it := range list {
		if it.Kind != KindExtra {
			t.Errorf("TitleExtras gave a %s", it.Kind)
		}
		ids = append(ids, it.ID)
	}
	return ids
}

// Several versions of a film in its own folder share the extras of that folder; a
// trailer of the same folder is not one of them.
func TestTitleExtrasOwnFolder(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	dir := "/m/Heat (1995)"
	_, first := linkedMovie(t, s, dir+"/Heat (1995) - 1080p.mkv", "Heat", 1995, 949)
	_, second := linkedMovie(t, s, dir+"/Heat (1995) - 4K.mkv", "Heat", 1995, 949)
	if first != second {
		t.Fatalf("control: the two versions are one title: %d, %d", first, second)
	}
	ex := addExtra(t, s, extraAt(dir+"/Featurettes/Making of.mkv", dir, "Making of", 1995, "", 0))
	if e, err := s.GetEntry(ctx, ex); err != nil || e.Item.Kind != KindExtra || e.Item.ExtraType != ExtraFeaturette {
		t.Fatalf("control: the extra is there: %+v, %v", e.Item, err)
	}
	if got := extraIDs(t, s, first); len(got) != 1 || got[0] != ex {
		t.Errorf("extras = %v, want [%d]", got, ex)
	}
	if got := trailerIDs(t, s, first); len(got) != 0 {
		t.Errorf("trailers = %v, want none: kinds do not mix", got)
	}
}

// Loose films in one folder: the extra is the one whose name says it.
func TestTitleExtrasSharedRoot(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	_, alien := linkedMovie(t, s, "/m/Alien (1979).mkv", "Alien", 1979, 348)
	_, heat := linkedMovie(t, s, "/m/Heat (1995).mkv", "Heat", 1995, 949)
	ex := addExtra(t, s, extraAt("/m/Heat.1995.Featurette.Making.Heat.mkv", "/m", "Heat", 1995, "", 0))
	if e, err := s.GetEntry(ctx, ex); err != nil || e.Item.Kind != KindExtra {
		t.Fatalf("control: the extra is there: %+v, %v", e.Item, err)
	}
	if got := extraIDs(t, s, heat); len(got) != 1 || got[0] != ex {
		t.Errorf("Heat's extras = %v, want [%d]", got, ex)
	}
	if got := extraIDs(t, s, alien); len(got) != 0 {
		t.Errorf("Alien's extras = %v, want none (the name says Heat)", got)
	}
}

// A show's extra is found through the show's match, and keeps the season it belongs to.
func TestTitleExtrasSeries(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	addEpisode(t, s, "Sherlock", 3, 1)
	title, err := s.UpsertTitle(ctx, &TitleInput{Title: Title{Kind: KindSeries, TMDBID: 17635, Title: "Sherlock"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetSeriesMatch(ctx, "Sherlock", Match{TitleID: title, State: MatchMatched, Score: 0.9}); err != nil {
		t.Fatal(err)
	}
	ex := addExtra(t, s, extraAt("/media/Sherlock/Season 3/Sherlock.S03.Extra.Unlocking.Sherlock.mkv",
		"/media/Sherlock", "", 0, "Sherlock", 3))
	list, err := s.TitleExtras(ctx, title)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != ex || list[0].Show != "Sherlock" || list[0].Season != 3 {
		t.Errorf("extras = %+v, want [%d] (Sherlock, season 3)", list, ex)
	}
}

// An extras folder straight in a films root is nobody's: no title's extras list has it
// (Review Focus 5).
func TestTitleExtrasNobodys(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	_, heat := linkedMovie(t, s, "/m/Heat (1995).mkv", "Heat", 1995, 949)
	_, alien := linkedMovie(t, s, "/m/Alien (1979).mkv", "Alien", 1979, 348)
	ex := addExtra(t, s, extraAt("/m/Featurettes/x.mkv", "", "", 0, "", 0))
	if e, err := s.GetEntry(ctx, ex); err != nil || e.Item.Kind != KindExtra || e.Item.OwnerDir != "" {
		t.Fatalf("control: the extra is there: %+v, %v", e.Item, err)
	}
	if got := extraIDs(t, s, heat); len(got) != 0 {
		t.Errorf("Heat's extras = %v, want none", got)
	}
	if got := extraIDs(t, s, alien); len(got) != 0 {
		t.Errorf("Alien's extras = %v, want none", got)
	}
}

// An extra is not a film: no list, count, Continue or progress has it, and the watch
// mark does not give it one.
func TestExtrasStayOutOfLists(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	film, _ := linkedMovie(t, s, "/media/Heat (1995)/Heat (1995).mkv", "Heat", 1995, 949)
	ep := addEpisode(t, s, "The Wire", 1, 1)
	ex := addExtra(t, s, extraAt("/media/Heat (1995)/Featurettes/Making of.mkv", "/media/Heat (1995)",
		"Making of", 1995, "", 0))
	if e, err := s.GetEntry(ctx, ex); err != nil || e.Item.Kind != KindExtra || e.Item.MatchState != MatchDisabled {
		t.Fatalf("control: the extra is there and disabled: %+v, %v", e.Item, err)
	}

	list, err := s.ListItems(ctx, ListFilter{})
	if err != nil || len(list) != 2 || list[0].Item.Kind != KindMovie || list[1].Item.Kind != KindEpisode {
		t.Errorf("ListItems = %+v, %v; want the film and the episode", list, err)
	}
	if n, err := s.CountItems(ctx); err != nil || n != 2 {
		t.Errorf("CountItems = %d, %v; want 2", n, err)
	}
	if m, err := s.CountItemsByRoot(ctx); err != nil || m["/media"] != 2 {
		t.Errorf("CountItemsByRoot = %v, %v; want /media 2", m, err)
	}

	// Continue sees the film that was started (the positive control) and not the extra.
	if _, err := s.SetProgress(ctx, film, 600, 7200); err != nil {
		t.Fatal(err)
	}
	if list, err := s.Continue(ctx, 10); err != nil || len(list) != 1 || list[0].ID != film {
		t.Fatalf("control: Continue = %+v, %v; want the film alone", list, err)
	}
	if p, err := s.SetProgress(ctx, ex, 60, 120); err != nil || p != nil {
		t.Errorf("SetProgress on an extra = %+v, %v; want nothing stored", p, err)
	}
	if p := entryProgress(t, s, ex); p != nil {
		t.Errorf("the extra has progress %+v; want none", p)
	}
	if list, err := s.Continue(ctx, 10); err != nil || len(list) != 1 || list[0].ID != film {
		t.Errorf("Continue = %+v, %v; want the film alone", list, err)
	}

	// The watch mark's insert skips the extra; on the episode it writes one (the control).
	if _, err := s.SetItemWatched(ctx, ex, true); err != nil {
		t.Errorf("SetItemWatched on an extra: %v", err)
	}
	if p := entryProgress(t, s, ex); p != nil {
		t.Errorf("marking the extra watched gave it progress %+v; want none", p)
	}
	if _, err := s.SetItemWatched(ctx, ep, true); err != nil {
		t.Fatal(err)
	}
	if p := entryProgress(t, s, ep); p == nil || !p.Watched() {
		t.Errorf("control: marking the episode watched gave %+v; want a watch", p)
	}

	// The matcher's queue and the needs-attention list are the films': pending, the film is
	// due (the positive control) and the extra is not; unmatched, the film is listed and the
	// extra never.
	if err := s.SetItemMatch(ctx, film, Match{State: MatchPending}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetItemMatch(ctx, ex, Match{State: MatchPending}); err != nil {
		t.Fatal(err)
	}
	due, err := s.DueItems(ctx, 1, 10)
	if err != nil || len(due) != 1 || due[0].ID != film {
		t.Errorf("DueItems = %+v, %v; want the film alone", due, err)
	}
	if err := s.SetItemMatch(ctx, film, Match{State: MatchUnmatched}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetItemMatch(ctx, ex, Match{State: MatchUnmatched}); err != nil {
		t.Fatal(err)
	}
	review, err := s.ReviewList(ctx)
	if err != nil || len(review) != 1 || review[0].ItemID != film {
		t.Errorf("ReviewList = %+v, %v; want the film alone", review, err)
	}
}

// Listed is the one predicate for the kinds that are listed, and ExtraTypes is in the
// order the clients show the groups.
func TestListedKindsAndExtraTypes(t *testing.T) {
	if !Listed(KindMovie) || !Listed(KindEpisode) {
		t.Errorf("Listed = false for a film or an episode")
	}
	if Listed(KindTrailer) || Listed(KindExtra) {
		t.Errorf("Listed = true for an aside")
	}
	want := []string{ExtraFeaturette, ExtraBehindTheScenes, ExtraDeleted, ExtraInterview, ExtraScene, ExtraShort, ExtraOther}
	if len(ExtraTypes) != len(want) {
		t.Fatalf("ExtraTypes = %v, want %v", ExtraTypes, want)
	}
	for i, got := range ExtraTypes {
		if got != want[i] {
			t.Errorf("ExtraTypes[%d] = %q, want %q", i, got, want[i])
		}
	}
}

// Progress archived for a file that comes back as an extra is not given back: an extra has
// no progress, so Continue Watching must not list it. A film keeps its own (the control).
func TestRestoreArchivedSkipsAnExtra(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	const (
		filmPath  = "/lib/m.mp4"
		extraPath = "/lib/Making of-featurette.mkv"
	)
	film := movie(filmPath, "M")
	film.Root, film.Size = "/lib", 100
	// The extra's path before it is an extra: a film of the folder, played, read again as one.
	makingOf := movie(extraPath, "Making of")
	makingOf.Root, makingOf.Size = "/lib", 100
	for _, it := range []*Item{film, makingOf} {
		id, err := s.UpsertItem(ctx, it, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.SetProgress(ctx, id, 600, 7200); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.ArchiveAndDeleteRoot(ctx, "/lib", false); err != nil {
		t.Fatal(err)
	}
	got := archived(t, s)
	for _, p := range []string{filmPath, extraPath} {
		if r := got[p]; r.position != 600 || r.progressAt == 0 {
			t.Fatalf("control: %s archived as %+v, want its progress", p, r)
		}
	}

	// The file comes back as an extra, before its archived progress is restored.
	ex := extraAt(extraPath, "/lib", "Making of", 0, "", 0)
	ex.Root, ex.Size = "/lib", 100
	id := addExtra(t, s, ex)
	if e, err := s.GetEntry(ctx, id); err != nil || e.Item.Kind != KindExtra {
		t.Fatalf("control: the row is an extra: %+v, %v", e.Item, err)
	}
	if _, _, ok, err := s.RestoreArchived(ctx, id, extraPath, 100); err != nil || !ok {
		t.Fatalf("RestoreArchived = %v, %v; want ok", ok, err)
	}
	if p := entryProgress(t, s, id); p != nil {
		t.Errorf("the extra got the archived progress back: %+v", p)
	}
	if list, err := s.Continue(ctx, 10); err != nil || slices.ContainsFunc(list, func(e Entry) bool { return e.ID == id }) {
		t.Errorf("Continue = %+v, %v; the extra is in it", list, err)
	}
	if r, ok := archived(t, s)[extraPath]; ok {
		t.Errorf("the archive row of the extra survived the restore: %+v", r)
	}

	// A film still gets its own back (the positive control).
	id, err := s.UpsertItem(ctx, film, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok, err := s.RestoreArchived(ctx, id, filmPath, 100); err != nil || !ok {
		t.Fatalf("RestoreArchived = %v, %v; want ok", ok, err)
	}
	if p := entryProgress(t, s, id); p == nil || p.PositionSec != 600 {
		t.Errorf("the film's progress = %+v; want the archived 600", p)
	}
}

// An episode read again as an extra loses its match, its review flag and its progress,
// and keeps the type and name of the extra it is.
func TestSetParsedMakesAnExtra(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	id, err := s.UpsertItem(ctx, &Item{Kind: KindEpisode, Title: "Ep", Show: "Sherlock", Season: 3,
		Path: "/media/Sherlock/Season 3/Sherlock.S03.Extra.Unlocking.Sherlock.mkv", Root: "/media",
		Size: 10, MTime: 5, Container: "mkv", DurationSec: 3540, NeedsReview: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetProgress(ctx, id, 600, 3540); err != nil {
		t.Fatal(err)
	}
	if e, err := s.GetEntry(ctx, id); err != nil || !e.Item.NeedsReview || e.Progress == nil {
		t.Fatalf("control: the episode is flagged for review and started: %+v, %v", e.Item, err)
	}
	if err := s.SetParsed(ctx, []ParsedRow{{ID: id, Kind: KindExtra, Show: "Sherlock", Season: 3,
		ExtraType: ExtraFeaturette, ExtraName: "Unlocking Sherlock"}}); err != nil {
		t.Fatal(err)
	}
	e, err := s.GetEntry(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if e.Item.Kind != KindExtra || e.Item.TitleID != 0 || e.Item.MatchState != MatchDisabled ||
		e.Item.NeedsReview || e.Item.Show != "Sherlock" || e.Item.Season != 3 {
		t.Errorf("after SetParsed: %+v", e.Item)
	}
	if e.Item.ExtraType != ExtraFeaturette || e.Item.ExtraName != "Unlocking Sherlock" {
		t.Errorf("extra fields = %q, %q; want featurette, Unlocking Sherlock", e.Item.ExtraType, e.Item.ExtraName)
	}
	if e.Progress != nil {
		t.Errorf("the extra kept progress %+v; want none", e.Progress)
	}
}

// A film's row read again as an extra writes its extra fields and keeps it off the
// extras list of its own title; read again as a film they are cleared.
func TestSetParsedClearsExtraFields(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	item, title := linkedMovie(t, s, "/media/Heat (1995)/Heat (1995).mkv", "Heat", 1995, 949)
	if err := s.SetParsed(ctx, []ParsedRow{{ID: item, Kind: KindExtra, Title: "Making of", Year: 1995,
		OwnerDir: "/media/Heat (1995)", ExtraType: ExtraBehindTheScenes, ExtraName: "Making of"}}); err != nil {
		t.Fatal(err)
	}
	e, err := s.GetEntry(ctx, item)
	if err != nil || e.Item.Kind != KindExtra || e.Item.TitleID != 0 || e.Item.ExtraType != ExtraBehindTheScenes {
		t.Fatalf("as an extra: %+v, %v", e.Item, err)
	}
	if got := extraIDs(t, s, title); len(got) != 0 {
		t.Fatalf("extras = %v, want none: no film file is left below the folder", got)
	}
	if err := s.SetParsed(ctx, []ParsedRow{{ID: item, Kind: KindMovie, Title: "Heat", Year: 1995}}); err != nil {
		t.Fatal(err)
	}
	e, err = s.GetEntry(ctx, item)
	if err != nil || e.Item.Kind != KindMovie || e.Item.ExtraType != "" || e.Item.ExtraName != "" {
		t.Errorf("as a film again: %+v, %v", e.Item, err)
	}
}
