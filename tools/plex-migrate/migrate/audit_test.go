package migrate

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ply/internal/metadata"
	"ply/internal/store"
	"ply/tools/plex-migrate/plex"
)

// auditFixture is a ply store with films and a show in every state the audit
// tells apart, the plan ops about them, and a Plex source with their pictures.
type auditFixture struct {
	st                         *store.Store
	src                        *fakeSource
	heat, alien, jaws, ran, up int64 // the films' items
	brazil, kes                int64 // not matched: by ply (a title named from the file), by hand
	ops                        []Op
}

func newAuditFixture(t *testing.T) *auditFixture {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "ply.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	media := filepath.Join(dir, "media")
	item := func(it store.Item) int64 {
		t.Helper()
		it.Root, it.Size, it.MTime, it.Container, it.DurationSec = media, 5, 1, "mkv", 1000
		it.Path = filepath.Join(media, it.Title+it.Show+".mkv")
		id, err := st.UpsertItem(ctx, &it, nil)
		must(err)
		return id
	}
	title := func(in store.TitleInput) int64 {
		t.Helper()
		id, err := st.UpsertTitle(ctx, &in)
		must(err)
		return id
	}
	f := &auditFixture{st: st}
	f.heat = item(store.Item{Kind: store.KindMovie, Title: "Heat", Year: 1995})
	f.alien = item(store.Item{Kind: store.KindMovie, Title: "Alien", Year: 1979})
	f.jaws = item(store.Item{Kind: store.KindMovie, Title: "Jaws", Year: 1975})
	f.ran = item(store.Item{Kind: store.KindMovie, Title: "Ran", Year: 1985})
	f.up = item(store.Item{Kind: store.KindMovie, Title: "Up", Year: 2009})
	f.brazil = item(store.Item{Kind: store.KindMovie, Title: "Brazil", Year: 1985})
	f.kes = item(store.Item{Kind: store.KindMovie, Title: "Kes", Year: 1969})
	item(store.Item{Kind: store.KindEpisode, Show: "Lost", Season: 1, Episode: 1})

	pic := store.PlexImagePrefix + strings.Repeat("a", 64) + ".jpg"
	heat := title(store.TitleInput{Title: store.Title{Kind: store.KindMovie, TMDBID: 949, Title: "Heat", Poster: "tmdb:/p.jpg",
		Backdrop: "tmdb:/b.jpg", Source: store.SourceTMDB}})
	must(st.SetItemMatch(ctx, f.heat, store.Match{TitleID: heat, State: store.MatchManual, Score: 1}))
	must(st.PinTitleArt(ctx, heat, "poster", pic))
	jaws2 := title(store.TitleInput{Title: store.Title{Kind: store.KindMovie, TMDBID: 999, Title: "Jaws 2", Source: store.SourceTMDB}})
	must(st.SetItemMatch(ctx, f.jaws, store.Match{TitleID: jaws2, State: store.MatchMatched, Score: 0.6}))
	// Plex's TMDB id is another than ply's, its IMDb id the same: the same film.
	ran := title(store.TitleInput{Title: store.Title{Kind: store.KindMovie, TMDBID: 11645, IMDbID: "tt0089881", Title: "Ran",
		Backdrop: "tmdb:/rb.jpg", Source: store.SourceTMDB}})
	must(st.SetItemMatch(ctx, f.ran, store.Match{TitleID: ran, State: store.MatchMatched, Score: 0.9}))
	must(st.PinTitleArt(ctx, ran, "backdrop", pic))
	// Matched by hand in ply to another film than Plex's.
	cars := title(store.TitleInput{Title: store.Title{Kind: store.KindMovie, TMDBID: 920, Title: "Cars", Source: store.SourceTMDB}})
	must(st.SetItemMatch(ctx, f.up, store.Match{TitleID: cars, State: store.MatchManual, Score: 1}))
	// A title with no id, named from the file: ply searched and found nothing good enough.
	// Its NFO gives the IMDb id Plex has, but no TMDB or TVDB id.
	release := title(store.TitleInput{Title: store.Title{Kind: store.KindMovie, Title: "Brazil.1985.1080p.BluRay",
		IMDbID: "tt0088846", Source: store.SourceNFO}})
	must(st.SetItemMatch(ctx, f.brazil, store.Match{TitleID: release, State: store.MatchUnmatched}))
	must(st.SetItemMatch(ctx, f.kes, store.Match{State: store.MatchManual})) // "unmatch" in ply
	lost := title(store.TitleInput{Title: store.Title{Kind: store.KindSeries, TVDBID: 73739, Title: "Lost", Source: store.SourceTVDB},
		Seasons: []store.Season{{Number: 1, Poster: "tvdb:/s1.jpg", Episodes: []store.Episode{
			{Season: 1, Number: 1, Still: "tvdb:/e1.jpg"}, {Season: 1, Number: 2, Still: "tvdb:/e2.jpg"}}}}})
	must(st.SetSeriesMatch(ctx, "Lost", store.Match{TitleID: lost, State: store.MatchManual, Score: 1}))
	must(st.PinSeasonPoster(ctx, lost, 1, pic))
	must(st.PinEpisodeStill(ctx, lost, 1, 2, pic))
	_, err = st.SetItemWatched(ctx, f.heat, true)
	must(err)
	_, err = st.SetProgress(ctx, f.jaws, 100, 1000)
	must(err)
	_, err = st.SetProgress(ctx, f.ran, 200, 1000) // played in ply, after Plex's last view
	must(err)

	movie := func(key, name string, year int) plex.Item {
		return plex.Item{RatingKey: key, Kind: plex.Movie, Title: name, Year: year}
	}
	heatP, alienP, jawsP, ranP, upP := movie("1", "Heat", 1995), movie("2", "Alien", 1979), movie("3", "Jaws", 1975),
		movie("4", "Ran", 1985), movie("5", "Up", 2009)
	brazilP, kesP := movie("6", "Brazil", 1985), movie("7", "Kes", 1969)
	ranP.Watch.LastViewed = time.Now().Add(-time.Hour).Unix()
	jawsP.Watch.LastViewed = time.Now().Add(time.Hour).Unix() // ply's row is older than Plex's view
	show := plex.Item{RatingKey: "10", Kind: plex.Show, Title: "Lost", Year: 2004}
	season := func(n int) plex.Item {
		return plex.Item{RatingKey: "1" + string(rune('0'+n)), Kind: plex.Season, Show: "Lost", Season: n}
	}
	ep := func(n int) plex.Item {
		return plex.Item{RatingKey: "2" + string(rune('0'+n)), Kind: plex.Episode, Show: "Lost", Season: 1, Episode: n}
	}
	// Plex can give Heat's backdrop and Jaws's poster; the file of the first episode's still is gone.
	f.src = &fakeSource{art: map[string][]byte{"1/art": jpeg('b'), "3/poster": jpeg('p')}}
	f.ops = []Op{
		{Type: OpMatchMovie, Plex: heatP, PlyID: f.heat, Refs: []metadata.Ref{{TMDBID: 949}}},
		{Type: OpMatchMovie, Plex: alienP, PlyID: f.alien, Refs: []metadata.Ref{{TMDBID: 348}}},
		{Type: OpMatchMovie, Plex: jawsP, PlyID: f.jaws, Refs: []metadata.Ref{{TMDBID: 578}, {IMDbID: "tt0073195"}}},
		{Type: OpMatchMovie, Plex: ranP, PlyID: f.ran, Refs: []metadata.Ref{{TMDBID: 1}, {IMDbID: "tt0089881"}}},
		{Type: OpMatchMovie, Plex: upP, PlyID: f.up, Refs: []metadata.Ref{{TMDBID: 14160}}},
		{Type: OpMatchMovie, Plex: brazilP, PlyID: f.brazil, Refs: []metadata.Ref{{TMDBID: 68}, {IMDbID: "tt0088846"}}},
		{Type: OpMatchMovie, Plex: kesP, PlyID: f.kes, Refs: []metadata.Ref{{TMDBID: 13384}}},
		{Type: OpPoster, Plex: brazilP, PlyID: f.brazil, Slot: "poster"},
		{Type: OpPoster, Plex: kesP, PlyID: f.kes, Slot: "poster"},
		{Type: OpPoster, Plex: heatP, PlyID: f.heat, Slot: "poster"},
		{Type: OpBackdrop, Plex: heatP, PlyID: f.heat, Slot: "art"},
		{Type: OpBackdrop, Plex: ranP, PlyID: f.ran, Slot: "art"},
		{Type: OpPoster, Plex: alienP, PlyID: f.alien, Slot: "poster"},
		{Type: OpPoster, Plex: jawsP, PlyID: f.jaws, Slot: "poster"},
		{Type: OpMatchShow, Plex: show, PlyShow: "Lost", Refs: []metadata.Ref{{TVDBID: 73739}}},
		{Type: OpMatchShow, Plex: plex.Item{Kind: plex.Show, Title: "Nope"}, PlyShow: "Nope", Refs: []metadata.Ref{{TVDBID: 1}}},
		{Type: OpSeasonPoster, Plex: season(1), PlyShow: "Lost", Season: 1, Slot: "poster"},
		{Type: OpSeasonPoster, Plex: season(5), PlyShow: "Lost", Season: 5, Slot: "poster"},
		{Type: OpEpisodeStill, Plex: ep(1), PlyShow: "Lost", Season: 1, Episode: 1, Slot: "poster"},
		{Type: OpEpisodeStill, Plex: ep(2), PlyShow: "Lost", Season: 1, Episode: 2, Slot: "poster"},
		{Type: OpEpisodeStill, Plex: ep(9), PlyShow: "Lost", Season: 1, Episode: 9, Slot: "poster"},
		{Type: OpWatched, Plex: heatP, PlyID: f.heat, Watched: true},
		{Type: OpWatched, Plex: alienP, PlyID: f.alien, Watched: true},
		{Type: OpWatched, Plex: jawsP, PlyID: f.jaws, Watched: true}, // a resume point, not watched
		{Type: OpWatched, Plex: movie("9", "Gone", 2001), PlyID: 9999, Watched: true},
		{Type: OpProgress, Plex: jawsP, PlyID: f.jaws, PositionSec: 105}, // within resumeSlack
		{Type: OpProgress, Plex: jawsP, PlyID: f.jaws, PositionSec: 300},
		{Type: OpProgress, Plex: ranP, PlyID: f.ran, PositionSec: 50},
		{Type: OpProgress, Plex: heatP, PlyID: f.heat, PositionSec: 600}, // ply's 0 is the watched mark's
		{Type: OpProgress, Plex: alienP, PlyID: f.alien, PositionSec: 60},
		{Type: OpPoster, Plex: upP, PlyID: f.up, Skip: true, Reason: "no poster in Plex"},
	}
	return f
}

// The gaps the fixture has: what ply lacks, and (kept) what a run is to leave.
var fixtureGaps = map[string]string{
	"match-movie Alien (1979)":    "not matched in ply",
	"match-movie Jaws (1975)":     `matched to another title in ply: "Jaws 2", tmdb 999`,
	"match-movie Up (2009)":       `matched by hand in ply to another title: "Cars", tmdb 920 (kept)`,
	"match-movie Brazil (1985)":   "not matched in ply",
	"match-movie Kes (1969)":      "left unmatched by hand in ply (kept)",
	"poster Brazil (1985)":        "not matched in ply",
	"poster Kes (1969)":           "left unmatched by hand in ply (kept)",
	"match-show Nope":             "not matched in ply",
	"backdrop Heat (1995)":        "ply shows another picture, not Plex's",
	"poster Alien (1979)":         "not matched in ply",
	"poster Jaws (1975)":          "ply shows another picture, not Plex's",
	"season-poster Lost season 5": "the matched title has no such season (kept)",
	"episode-still Lost S01E01":   "Plex's picture cannot be read (kept)",
	"episode-still Lost S01E09":   "the matched title has no such episode (kept)",
	"watched Alien (1979)":        "watched in Plex, not in ply",
	"watched Jaws (1975)":         "watched in Plex, not in ply",
	"watched Gone (2001)":         "the ply item is gone (kept)",
	"progress Jaws (1975) 300s":   "the resume point differs",
	"progress Ran (1985) 50s":     "the resume point differs: played in ply since (kept)",
	"progress Heat (1995) 600s":   "the resume point differs",
	"progress Alien (1979) 60s":   "a resume point in Plex, none in ply",
}

// The audit checks each op of the plan against ply and lists, with the reason,
// what ply does not have, and which of those a run leaves as ply has them. What
// ply has is not listed (the controls: a picture pinned in each kind of slot, a
// match by IMDb id, a resume point within 5 s), nor are the ops the plan skips.
func TestAudit(t *testing.T) {
	f := newAuditFixture(t)
	p := &Plan{Ops: f.ops, Unmatched: []string{"/plex/Gone (2001).mkv"}}
	r, err := Audit(context.Background(), p, f.st, f.src, Progress{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, g := range r.Gaps {
		why := g.Why
		if g.Keep {
			why += " (kept)"
		}
		got[opKey(g.Op)] += why
	}
	if !maps.Equal(got, fixtureGaps) {
		for k, v := range fixtureGaps {
			if got[k] != v {
				t.Errorf("%s: got %q, want %q", k, got[k], v)
			}
		}
		for k, v := range got {
			if _, ok := fixtureGaps[k]; !ok {
				t.Errorf("%s: a gap %q, want none", k, v)
			}
		}
	}
	checked := map[OpType]int{OpMatchMovie: 7, OpPoster: 5, OpBackdrop: 2, OpMatchShow: 2, OpSeasonPoster: 2,
		OpEpisodeStill: 3, OpWatched: 4, OpProgress: 5}
	if !maps.Equal(r.Checked, checked) {
		t.Errorf("checked = %v, want %v (the skipped op is not checked)", r.Checked, checked)
	}

	out := r.Render()
	for _, line := range []string{
		"Plex files with no item in ply: 1",
		"  match-movie          7        3        2",
		"\nmatch-movie, not matched in ply (2):\n  Alien (1979)\n  Brazil (1985)\n",
		// The art of titles listed as not matched is not listed again: it comes with their match.
		"\nposter, not matched in ply (2): of titles listed above, comes over with their match\n\n",
		"\nPlex files with no item in ply (1):\n  /plex/Gone (2001).mkv\n",
	} {
		if !strings.Contains(out, line) {
			t.Errorf("report lacks %q:\n%s", line, out)
		}
	}

	// A title with no id is not one to pin art in, for the migration either.
	for _, op := range []Op{f.ops[0], {PlyID: f.brazil}} { // control: Heat's title
		if id, err := titleOf(context.Background(), f.st, op); err != nil || (id == 0) != (op.PlyID == f.brazil) {
			t.Errorf("titleOf item %d = %d, %v", op.PlyID, id, err)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Audit(ctx, p, f.st, f.src, Progress{}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: err = %v, want context.Canceled", err)
	}
}

// The art of a title not matched whose match is not listed (-no-match skips the
// matches; a Plex item with no id has none) is listed in full: it is shown nowhere
// else. Control: the art of a title listed at its match is counted only.
func TestRenderArtOfTitlesNotListed(t *testing.T) {
	cop := Op{Type: OpPoster, Plex: plex.Item{Kind: plex.Movie, Title: "Cop", Year: 1988}, PlyID: 1}
	dog := Op{Type: OpPoster, Plex: plex.Item{Kind: plex.Movie, Title: "Dog", Year: 2022}, PlyID: 2}
	matchDog := Op{Type: OpMatchMovie, Plex: dog.Plex, PlyID: 2}
	r := &AuditReport{Checked: map[OpType]int{OpPoster: 2, OpMatchMovie: 1},
		Gaps: []Gap{{Op: matchDog, Why: notMatched}, {Op: cop, Why: notMatched}, {Op: dog, Why: notMatched}}}
	out := r.Render()
	for _, line := range []string{
		"\nposter, not matched in ply (1): of titles listed above, comes over with their match\n",
		"\nposter, not matched in ply (1):\n  Cop (1988)\n",
		"  poster               2        2        0",
	} {
		if !strings.Contains(out, line) {
			t.Errorf("report lacks %q:\n%s", line, out)
		}
	}
	if strings.Count(out, "Dog (2022)") != 1 {
		t.Errorf("Dog listed %d times, want once (at its match):\n%s", strings.Count(out, "Dog (2022)"), out)
	}
}

// SkipDone leaves planned only the gaps a run is to bring over: what ply has is
// skipped as already there, what ply is to keep with its reason.
func TestSkipDone(t *testing.T) {
	f := newAuditFixture(t)
	p := &Plan{Ops: f.ops}
	if err := SkipDone(context.Background(), p, f.st, f.src, Progress{}); err != nil {
		t.Fatal(err)
	}
	for _, op := range p.Ops {
		key := opKey(op)
		want, isGap := fixtureGaps[key]
		kept := strings.HasSuffix(want, " (kept)")
		switch {
		case op.Reason == "no poster in Plex": // skipped by the plan: left so
		case isGap && !kept && op.Skip:
			t.Errorf("%s: skipped (%s), want it planned: ply lacks it", key, op.Reason)
		case isGap && kept && (!op.Skip || op.Reason+" (kept)" != want):
			t.Errorf("%s: skip %v %q, want it kept: %q", key, op.Skip, op.Reason, want)
		case !isGap && (!op.Skip || op.Reason != "already in ply"):
			t.Errorf("%s: skip %v %q, want already in ply", key, op.Skip, op.Reason)
		}
	}
}

// The watch state Plex has comes over whole: watched and a second viewing under
// way, a resume point of a file not watched, and an audit afterwards finds no gap.
// A resume point before NotStartedSec of a file not watched is skipped: ply keeps
// none that early; one of a watched file is kept with the watched mark.
func TestWatchStateRoundTrip(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "ply.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var ids []int64
	for _, name := range []string{"Heat", "Alien", "Jaws", "Ran"} {
		id, err := st.UpsertItem(ctx, &store.Item{Kind: store.KindMovie, Title: name, Path: filepath.Join(dir, name+".mkv"),
			Root: dir, Size: 1, MTime: 1, Container: "mkv", DurationSec: 1000}, nil)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	p := &Plan{}
	p.watchOps(PlyItem{ID: ids[0], DurationSec: 1000}, plex.Item{Title: "Heat", Watch: plex.Watch{OffsetMS: 600_000, ViewCount: 2}})
	p.watchOps(PlyItem{ID: ids[1], DurationSec: 1000}, plex.Item{Title: "Alien", Watch: plex.Watch{OffsetMS: 300_000}})
	p.watchOps(PlyItem{ID: ids[3], DurationSec: 1000}, plex.Item{Title: "Ran", Watch: plex.Watch{OffsetMS: 10_000, ViewCount: 1}})
	p.watchOps(PlyItem{ID: ids[2], DurationSec: 1000}, plex.Item{Title: "Jaws", Watch: plex.Watch{OffsetMS: 10_000}})
	if p.Ops[0].Type != OpWatched || p.Ops[1].Type != OpProgress {
		t.Fatalf("ops = %+v, want watched before the resume point", p.Ops)
	}
	if last := p.Ops[len(p.Ops)-1]; !last.Skip || !strings.Contains(last.Reason, "under 30 s") {
		t.Errorf("a 10 s resume point of a file not watched: %+v, want skipped", last)
	}
	target := NewLocalTarget(st, dir, nil)
	defer target.Close()
	if err := Apply(ctx, p, &fakeSource{}, target, Progress{}); err != nil {
		t.Fatal(err)
	}
	if e, err := st.GetEntry(ctx, ids[3]); err != nil || e.Progress == nil || e.Progress.PositionSec != 10 {
		t.Errorf("Ran (watched, 10 s in): %+v, %v; want the resume point kept", e.Progress, err)
	}
	e, err := st.GetEntry(ctx, ids[0])
	if err != nil || e.Progress == nil || !e.Progress.Watched() || e.Progress.PositionSec != 600 {
		t.Fatalf("Heat after the migration: %+v, %v; want watched at 600 s", e.Progress, err)
	}
	r, err := Audit(ctx, p, st, &fakeSource{}, Progress{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Checked[OpWatched] != 2 || r.Checked[OpProgress] != 3 { // positive control: the ops were checked
		t.Fatalf("checked = %v", r.Checked)
	}
	if len(r.Gaps) != 0 {
		t.Errorf("gaps after the migration: %+v", r.Gaps)
	}
}

// The audit reads a copy of ply's database: what is done to the copy never
// reaches ply's own, and done removes the copy.
func TestOpenPlySnapshot(t *testing.T) {
	ctx := context.Background()
	scratch := t.TempDir()
	t.Setenv("TMPDIR", scratch)
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "ply.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, "k", "original"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertItem(ctx, &store.Item{Kind: store.KindMovie, Title: "Heat", Path: filepath.Join(dir, "Heat.mkv"),
		Root: dir, Size: 1, MTime: 1, Container: "mkv"}, nil); err != nil {
		t.Fatal(err)
	}
	st.Close()

	snap, items, done, err := OpenPlySnapshot(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Path != filepath.Join(dir, "Heat.mkv") {
		t.Errorf("items = %+v, want the one film", items)
	}
	if v, ok, err := snap.GetSetting(ctx, "k"); err != nil || !ok || v != "original" { // the copy has ply's data
		t.Fatalf("copy: %q %v %v", v, ok, err)
	}
	if left, _ := os.ReadDir(scratch); len(left) == 0 { // positive control: the copy is there
		t.Fatal("no copy in the scratch dir")
	}
	if err := snap.SetSetting(ctx, "k", "changed"); err != nil {
		t.Fatal(err)
	}
	done()
	if left, _ := os.ReadDir(scratch); len(left) != 0 {
		t.Errorf("done left %v behind", left)
	}

	st, err = store.Open(filepath.Join(dir, "ply.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if v, _, _ := st.GetSetting(ctx, "k"); v != "original" {
		t.Errorf("ply's own database = %q after a write to the copy, want it untouched", v)
	}
}

// opKey names an op in these tests: its type and title, and a resume point's position.
func opKey(op Op) string {
	k := string(op.Type) + " " + opDesc(op)
	if op.Type == OpProgress {
		k += fmt.Sprintf(" %gs", op.PositionSec)
	}
	return k
}
