package store

import (
	"context"
	"slices"
	"testing"
)

// A refresh keeps the artwork the library shows: the provider's current picture
// fills an empty slot, but never swaps one that is set (docs/M6-METADATA.md).
func TestRefreshPinsTitleArtwork(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	id, err := s.UpsertTitle(ctx, tmdbMovie(603, "The Matrix", 1999))
	if err != nil {
		t.Fatal(err)
	}
	// Positive control: the first fetch stored its art.
	got, err := s.GetTitle(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Poster != "tmdb:/p603.jpg" || got.Backdrop != "tmdb:/b603.jpg" || got.Logo != "tmdb:/l603.png" {
		t.Fatalf("first fetch art = %q %q %q", got.Poster, got.Backdrop, got.Logo)
	}
	// TMDB later returns different art; a refresh must keep the stored one.
	next := tmdbMovie(603, "The Matrix", 1999)
	next.Poster, next.Backdrop, next.Logo = "tmdb:/new.jpg", "tmdb:/newb.jpg", "tmdb:/newl.png"
	if _, err := s.UpsertTitle(ctx, next); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetTitle(ctx, id)
	if got.Poster != "tmdb:/p603.jpg" || got.Backdrop != "tmdb:/b603.jpg" || got.Logo != "tmdb:/l603.png" {
		t.Errorf("after refresh art = %q %q %q, want the pinned first ones", got.Poster, got.Backdrop, got.Logo)
	}
}

func TestRefreshFillsEmptyArtwork(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	in := tmdbMovie(1, "A", 2000)
	in.Poster, in.Backdrop, in.Logo = "", "", ""
	id, err := s.UpsertTitle(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertTitle(ctx, tmdbMovie(1, "A", 2000)); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetTitle(ctx, id)
	if got.Poster != "tmdb:/p1.jpg" || got.Backdrop != "tmdb:/b1.jpg" || got.Logo != "tmdb:/l1.png" {
		t.Errorf("empty art not filled: %q %q %q", got.Poster, got.Backdrop, got.Logo)
	}
}

func TestRefreshPinsSeasonPosterAndEpisodeStill(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	in := tmdbSeries(1396, "Breaking Bad", 2008)
	in.Seasons = []Season{{Number: 1, Poster: "tmdb:/s1.jpg", Episodes: []Episode{{Season: 1, Number: 1, Still: "tmdb:/e1.jpg"}}}}
	id, err := s.UpsertTitle(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	// Positive control: the first fetch stored the season poster and the still.
	se, err := s.Seasons(ctx, id)
	if err != nil || len(se) != 1 || se[0].Poster != "tmdb:/s1.jpg" {
		t.Fatalf("season = %+v, %v", se, err)
	}
	eps, _ := s.Episodes(ctx, id)
	if len(eps) != 1 || eps[0].Still != "tmdb:/e1.jpg" {
		t.Fatalf("episode = %+v", eps)
	}
	// A refresh with different art keeps both.
	next := tmdbSeries(1396, "Breaking Bad", 2008)
	next.Seasons = []Season{{Number: 1, Poster: "tmdb:/s1new.jpg", Episodes: []Episode{{Season: 1, Number: 1, Still: "tmdb:/e1new.jpg"}}}}
	if _, err := s.UpsertTitle(ctx, next); err != nil {
		t.Fatal(err)
	}
	se, _ = s.Seasons(ctx, id)
	if se[0].Poster != "tmdb:/s1.jpg" {
		t.Errorf("season poster swapped on refresh: %q", se[0].Poster)
	}
	eps, _ = s.Episodes(ctx, id)
	if eps[0].Still != "tmdb:/e1.jpg" {
		t.Errorf("episode still swapped on refresh: %q", eps[0].Still)
	}
	// A manual reset renumbers from the provider: it takes the fresh art.
	next.ResetSeasons = true
	if _, err := s.UpsertTitle(ctx, next); err != nil {
		t.Fatal(err)
	}
	se, _ = s.Seasons(ctx, id)
	if se[0].Poster != "tmdb:/s1new.jpg" {
		t.Errorf("reset season poster = %q, want the provider's new one", se[0].Poster)
	}
	eps, _ = s.Episodes(ctx, id)
	if eps[0].Still != "tmdb:/e1new.jpg" {
		t.Errorf("reset still = %q, want the provider's new one", eps[0].Still)
	}
}

// Artwork pinned over the provider's (imported from Plex) replaces what the match
// stored, and a refresh then keeps it like any artwork.
func TestPinArt(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	in := tmdbSeries(1396, "Breaking Bad", 2008)
	in.Seasons = []Season{{Number: 1, Poster: "tmdb:/s1.jpg", Episodes: []Episode{{Season: 1, Number: 1, Still: "tmdb:/e1.jpg"}}}}
	id, err := s.UpsertTitle(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	for _, pin := range []func() error{
		func() error { return s.PinTitleArt(ctx, id, "poster", "plex:/p.jpg") },
		func() error { return s.PinTitleArt(ctx, id, "backdrop", "plex:/b.jpg") },
		func() error { return s.PinSeasonPoster(ctx, id, 1, "plex:/s1.jpg") },
		func() error { return s.PinEpisodeStill(ctx, id, 1, 1, "plex:/e1.jpg") },
	} {
		if err := pin(); err != nil {
			t.Fatal(err)
		}
	}
	check := func(when string) {
		t.Helper()
		got, _ := s.GetTitle(ctx, id)
		se, _ := s.Seasons(ctx, id)
		eps, _ := s.Episodes(ctx, id)
		if got.Poster != "plex:/p.jpg" || got.Backdrop != "plex:/b.jpg" || len(se) != 1 || se[0].Poster != "plex:/s1.jpg" ||
			len(eps) != 1 || eps[0].Still != "plex:/e1.jpg" {
			t.Errorf("%s: art = %q %q %+v %+v", when, got.Poster, got.Backdrop, se, eps)
		}
	}
	check("pinned")
	if _, err := s.UpsertTitle(ctx, in); err != nil { // a refresh
		t.Fatal(err)
	}
	check("after a refresh")

	if err := s.PinSeasonPoster(ctx, id, 9, "plex:/s9.jpg"); err != ErrNotFound {
		t.Errorf("a season the title does not have: %v, want ErrNotFound", err)
	}
	if err := s.PinEpisodeStill(ctx, id, 1, 9, "plex:/e9.jpg"); err != ErrNotFound {
		t.Errorf("an episode the title does not have: %v, want ErrNotFound", err)
	}
	if err := s.PinTitleArt(ctx, id+100, "poster", "plex:/p.jpg"); err != ErrNotFound {
		t.Errorf("an unknown title: %v, want ErrNotFound", err)
	}
	if err := s.PinTitleArt(ctx, id, "logo", "plex:/l.png"); err == nil {
		t.Error("an unknown slot should be refused")
	}
	refs, err := s.LiveImageRefs(ctx)
	if err != nil || !refs["plex:/p.jpg"] || !refs["plex:/e1.jpg"] {
		t.Errorf("pinned refs are live: %v, %v", refs, err)
	}
}

// A TVDB show's fetch writes all its seasons again (ResetSeasons): the season posters
// and episode stills imported from Plex come back on the same numbers, while the
// provider's own art is taken fresh. A change of episode order renumbers the
// episodes: then the pins are dropped.
func TestPinArtSurvivesATVDBRefresh(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	show := func(tag string) *TitleInput {
		in := tvdbSeries(81189, "Lost")
		in.Seasons = []Season{{Number: 1, Poster: "tvdb:/s1" + tag + ".jpg", Episodes: []Episode{
			{Season: 1, Number: 1, Still: "tvdb:/e1" + tag + ".jpg"}, {Season: 1, Number: 2, Still: "tvdb:/e2" + tag + ".jpg"}}}}
		in.ResetSeasons = true
		return in
	}
	id, err := s.UpsertTitle(ctx, show("a"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PinSeasonPoster(ctx, id, 1, "plex:/s1.jpg"); err != nil {
		t.Fatal(err)
	}
	if err := s.PinEpisodeStill(ctx, id, 1, 1, "plex:/e1.jpg"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertTitle(ctx, show("b")); err != nil {
		t.Fatal(err)
	}
	se, _ := s.Seasons(ctx, id)
	eps, _ := s.Episodes(ctx, id)
	if len(se) != 1 || se[0].Poster != "plex:/s1.jpg" {
		t.Errorf("season after a TVDB refresh = %+v, want the pinned poster", se)
	}
	// Episode 2 is not pinned: it takes the refresh's still (the seasons really were
	// written again).
	if len(eps) != 2 || eps[0].Still != "plex:/e1.jpg" || eps[1].Still != "tvdb:/e2b.jpg" {
		t.Errorf("episodes after a TVDB refresh = %+v", eps)
	}

	// Another order, as the server switches one (Worker.SetEpisodeOrder: a fetch in the
	// new order, stored with it), renumbers the episodes: the pins are dropped.
	dvd := show("c")
	dvd.EpisodeOrder = OrderDVD
	if _, err := s.UpsertTitle(ctx, dvd); err != nil {
		t.Fatal(err)
	}
	se, _ = s.Seasons(ctx, id)
	eps, _ = s.Episodes(ctx, id)
	if len(se) != 1 || se[0].Poster != "tvdb:/s1c.jpg" || len(eps) != 2 || eps[0].Still != "tvdb:/e1c.jpg" {
		t.Errorf("after a fetch in another order: %+v %+v, want the provider's art", se, eps)
	}

	// The same through Store.SetEpisodeOrder, then a fetch in that order.
	if err := s.PinSeasonPoster(ctx, id, 1, "plex:/s1.jpg"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetEpisodeOrder(ctx, id, OrderAired); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertTitle(ctx, show("d")); err != nil {
		t.Fatal(err)
	}
	if se, _ = s.Seasons(ctx, id); len(se) != 1 || se[0].Poster != "tvdb:/s1d.jpg" {
		t.Errorf("after SetEpisodeOrder: %+v, want the provider's poster", se)
	}
}

func TestSeasonLocalArt(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	in := tmdbSeries(1, "Show", 2010)
	in.Seasons = []Season{{Number: 1, Poster: "tmdb:/s1.jpg"}}
	id, err := s.UpsertTitle(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.LocalArt(ctx, ArtSeason, id, "1"); err != ErrNotFound {
		t.Fatalf("no season art yet: %v", err)
	}
	if err := s.SetSeasonArt(ctx, id, 1, "/media/Show/season01-poster.jpg"); err != nil {
		t.Fatal(err)
	}
	got, err := s.LocalArt(ctx, ArtSeason, id, "1")
	if err != nil || got != "/media/Show/season01-poster.jpg" {
		t.Fatalf("season art = %q, %v", got, err)
	}
	// A refresh that rewrites the season keeps the local poster.
	if _, err := s.UpsertTitle(ctx, in); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.LocalArt(ctx, ArtSeason, id, "1"); got != "/media/Show/season01-poster.jpg" {
		t.Errorf("refresh dropped the local season poster: %q", got)
	}
	if _, err := s.LocalArt(ctx, ArtSeason, id, "not-a-number"); err != ErrNotFound {
		t.Errorf("a bad season slot: %v", err)
	}
}

func TestLiveImageRefs(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	// titles: poster, backdrop, logo
	if _, err := s.UpsertTitle(ctx, tmdbMovie(603, "The Matrix", 1999)); err != nil {
		t.Fatal(err)
	}
	// seasons.poster, episodes.still, people.profile, collections.poster/backdrop
	show := tmdbSeries(1396, "Breaking Bad", 2008)
	show.Seasons = []Season{{Number: 1, Poster: "tmdb:/s1.jpg", Episodes: []Episode{{Season: 1, Number: 1, Still: "tmdb:/e1.jpg"}}}}
	show.Credits = []Credit{{Person: Person{TMDBID: 6384, Name: "Keanu", Profile: "tmdb:/prof.jpg"}, Kind: CreditCast, Character: "Neo"}}
	show.Collection = &Collection{TMDBID: 1, Name: "C", Poster: "tmdb:/cp.jpg", Backdrop: "tmdb:/cb.jpg"}
	if _, err := s.UpsertTitle(ctx, show); err != nil {
		t.Fatal(err)
	}
	// person_filmography.poster/backdrop (the cached external credits)
	if _, err := s.rw.Exec(`INSERT INTO people (id, tmdb_id, name) VALUES (900, 900, 'F')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.rw.Exec(`INSERT INTO person_filmography (person_id, ord, kind, tmdb_id, title, poster, backdrop)
		VALUES (900, 0, 'movie', 901, 'X', 'tmdb:/fp.jpg', 'tmdb:/fb.jpg')`); err != nil {
		t.Fatal(err)
	}
	refs, err := s.LiveImageRefs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// One ref per UNION leg: dropping any leg from LiveImageRefs must fail this.
	for _, want := range []string{
		"tmdb:/p603.jpg", "tmdb:/b603.jpg", "tmdb:/l603.png", // titles
		"tmdb:/s1.jpg",                 // seasons
		"tmdb:/e1.jpg",                 // episodes
		"tmdb:/prof.jpg",               // people
		"tmdb:/cp.jpg", "tmdb:/cb.jpg", // collections
		"tmdb:/fp.jpg", "tmdb:/fb.jpg", // person_filmography
	} {
		if !refs[want] {
			t.Errorf("live ref missing: %q", want)
		}
	}
	if refs["tmdb:/gone.jpg"] {
		t.Errorf("a ref no title uses is live")
	}
}

// Migration 020 adds the season's local poster column, keeping the stored seasons.
func TestMigration020SeasonArt(t *testing.T) {
	old, path := openAtVersion(t, 19)
	if cols := columns(t, old.rw, "seasons"); slices.Contains(cols, "local_poster") {
		t.Fatal("positive control failed: version 19 already has local_poster")
	}
	if _, err := old.rw.Exec(`INSERT INTO titles (id, kind, tmdb_id, title, source, created_at, updated_at)
		VALUES (1, 'series', 1, 'Show', 'tmdb', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := old.rw.Exec(`INSERT INTO seasons (title_id, season, name, poster) VALUES (1, 1, 'Season 1', 'tmdb:/s1.jpg')`); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if cols := columns(t, s.rw, "seasons"); !slices.Contains(cols, "local_poster") {
		t.Fatalf("after migration: no local_poster column (%v)", cols)
	}
	se, err := s.Seasons(context.Background(), 1)
	if err != nil || len(se) != 1 || se[0].Poster != "tmdb:/s1.jpg" || se[0].LocalPoster != "" {
		t.Fatalf("stored season lost or changed: %+v, %v", se, err)
	}
}
