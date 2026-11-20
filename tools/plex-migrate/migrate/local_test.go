package migrate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ply/internal/config"
	"ply/internal/metadata"
	"ply/internal/store"
	"ply/tools/plex-migrate/plex"
)

func jpeg(tag byte) []byte { return []byte{0xFF, 0xD8, 0xFF, tag} }

// The local target copies the images Plex selected into ply's data folder and pins
// them in the matched titles' slots, over the provider's: nothing is written next
// to the media.
func TestLocalTargetArt(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "ply.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	media := filepath.Join(dir, "media")
	moviePath := filepath.Join(media, "Movie (2020).mkv")
	epPath := filepath.Join(media, "Show", "Season 01", "Show S01E01.mkv")
	otherPath := filepath.Join(media, "Other (2021).mkv")
	for _, p := range []string{moviePath, epPath, otherPath} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("video"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	item := func(it store.Item) int64 {
		t.Helper()
		it.Root, it.Size, it.MTime, it.Container, it.DurationSec = media, 5, 1, "mkv", 100
		id, err := st.UpsertItem(ctx, &it, nil)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	movieID := item(store.Item{Kind: store.KindMovie, Title: "Movie", Year: 2020, Path: moviePath})
	epID := item(store.Item{Kind: store.KindEpisode, Title: "Show", Show: "Show", Season: 1, Episode: 1, Path: epPath})
	otherID := item(store.Item{Kind: store.KindMovie, Title: "Other", Year: 2021, Path: otherPath}) // not matched

	film, err := st.UpsertTitle(ctx, &store.TitleInput{Title: store.Title{Kind: store.KindMovie, TMDBID: 1, Title: "Movie",
		Year: 2020, Poster: "tmdb:/p.jpg", Backdrop: "tmdb:/b.jpg", Source: store.SourceTMDB}})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetItemMatch(ctx, movieID, store.Match{TitleID: film, State: store.MatchMatched, Score: 0.9}); err != nil {
		t.Fatal(err)
	}
	series, err := st.UpsertTitle(ctx, &store.TitleInput{Title: store.Title{Kind: store.KindSeries, TMDBID: 2, Title: "Show",
		Poster: "tmdb:/sp.jpg", Backdrop: "tmdb:/sb.jpg", Source: store.SourceTMDB},
		Seasons: []store.Season{{Number: 1, Poster: "tmdb:/s1.jpg", Episodes: []store.Episode{{Season: 1, Number: 1, Still: "tmdb:/e1.jpg"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetSeriesMatch(ctx, "Show", store.Match{TitleID: series, State: store.MatchMatched, Score: 0.9}); err != nil {
		t.Fatal(err)
	}

	src := &fakeSource{art: map[string][]byte{
		"10/poster": jpeg('p'), "10/art": jpeg('b'), "20/poster": jpeg('s'), "20/art": jpeg('w'),
		"21/poster": jpeg('n'), "22/poster": jpeg('e'),
	}}
	target := NewLocalTarget(st, dir, nil)
	defer target.Close()
	for _, op := range []Op{
		{Type: OpPoster, Plex: plex.Item{RatingKey: "10", Kind: plex.Movie}, Slot: "poster", PlyID: movieID},
		{Type: OpBackdrop, Plex: plex.Item{RatingKey: "10", Kind: plex.Movie}, Slot: "art", PlyID: movieID},
		{Type: OpPoster, Plex: plex.Item{RatingKey: "20", Kind: plex.Show}, Slot: "poster", PlyShow: "Show"},
		{Type: OpBackdrop, Plex: plex.Item{RatingKey: "20", Kind: plex.Show}, Slot: "art", PlyShow: "Show"},
		{Type: OpSeasonPoster, Plex: plex.Item{RatingKey: "21", Kind: plex.Season}, Slot: "poster", PlyShow: "Show", Season: 1},
		{Type: OpEpisodeStill, Plex: plex.Item{RatingKey: "22", Kind: plex.Episode}, Slot: "poster", PlyID: epID,
			PlyShow: "Show", Season: 1, Episode: 1},
	} {
		if err := target.Art(ctx, op, src); err != nil {
			t.Fatalf("%s %s: %v", op.Type, op.Plex.RatingKey, err)
		}
	}

	// Each slot holds a plex:/ ref to the bytes Plex had, in <data>/images/plex.
	images := filepath.Join(dir, "images")
	wantRef := func(slot, got string, b []byte) {
		t.Helper()
		file, ok := metadata.PlexFile(got)
		if !ok {
			t.Errorf("%s = %q, want a plex:/ ref", slot, got)
			return
		}
		if stored, err := os.ReadFile(filepath.Join(images, "plex", file)); err != nil || !bytes.Equal(stored, b) {
			t.Errorf("%s: stored %q, %v; want %q", slot, stored, err, b)
		}
	}
	ft, _ := st.GetTitle(ctx, film)
	wantRef("film poster", ft.Poster, jpeg('p'))
	wantRef("film backdrop", ft.Backdrop, jpeg('b'))
	sh, _ := st.GetTitle(ctx, series)
	wantRef("show poster", sh.Poster, jpeg('s'))
	wantRef("show backdrop", sh.Backdrop, jpeg('w'))
	if se, _ := st.Seasons(ctx, series); len(se) == 1 {
		wantRef("season poster", se[0].Poster, jpeg('n'))
	} else {
		t.Errorf("seasons = %+v", se)
	}
	if eps, _ := st.Episodes(ctx, series); len(eps) == 1 {
		wantRef("episode still", eps[0].Still, jpeg('e'))
	} else {
		t.Errorf("episodes = %+v", eps)
	}
	if got := filesIn(t, media); len(got) != 3 {
		t.Errorf("media folder = %v, want just the three videos", got)
	}

	// Skipped, not failed: an unmatched film, an image Plex does not have, a season
	// the matched title does not have.
	for name, op := range map[string]Op{
		"unmatched": {Type: OpPoster, Plex: plex.Item{RatingKey: "10", Kind: plex.Movie}, Slot: "poster", PlyID: otherID},
		"no image":  {Type: OpPoster, Plex: plex.Item{RatingKey: "99", Kind: plex.Movie}, Slot: "poster", PlyID: movieID},
		"no season": {Type: OpSeasonPoster, Plex: plex.Item{RatingKey: "21", Kind: plex.Season}, Slot: "poster", PlyShow: "Show", Season: 5},
	} {
		var skip skipped
		if err := target.Art(ctx, op, src); !errors.As(err, &skip) {
			t.Errorf("%s: %v, want skipped", name, err)
		}
	}
}

// Without a key a match is skipped, with the reason, not counted as done: the
// summary of a run with no key says why nothing was matched. Any other error
// stays a failure.
func TestLocalTargetMatchWithoutKey(t *testing.T) {
	for _, name := range []string{config.TMDBKeyEnv, config.TVDBKeyEnv, config.TVDBPINEnv} {
		t.Setenv(name, "")
	}
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "ply.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	target := NewLocalTarget(st, dir, nil)
	defer target.Close()
	ctx := context.Background()
	media := filepath.Join(dir, "media")
	var film int64
	for _, it := range []store.Item{
		{Kind: store.KindMovie, Title: "The Matrix", Year: 1999, Path: filepath.Join(media, "The Matrix (1999).mkv")},
		{Kind: store.KindEpisode, Title: "Lost", Show: "Lost", Season: 1, Episode: 1, Path: filepath.Join(media, "Lost S01E01.mkv")},
	} {
		it.Root, it.Size, it.MTime, it.Container, it.DurationSec = media, 5, 1, "mkv", 100
		id, err := st.UpsertItem(ctx, &it, nil)
		if err != nil {
			t.Fatal(err)
		}
		if it.Kind == store.KindMovie {
			film = id
		}
	}

	var skip skipped
	err = target.MatchMovie(ctx, film, []metadata.Ref{{TMDBID: 603}})
	if !errors.As(err, &skip) || !strings.HasPrefix(string(skip), "not matched: ") {
		t.Errorf("film with no key: %v, want a not-matched skip", err)
	}
	err = target.MatchShow(ctx, "Lost", []metadata.Ref{{TVDBID: 73739}, {TMDBID: 4607}})
	if !errors.As(err, &skip) || !strings.HasPrefix(string(skip), "not matched: ") {
		t.Errorf("show with no key: %v, want a not-matched skip", err)
	}

	boom := errors.New("boom")
	if err := skippedMatch(boom); err != boom {
		t.Errorf("skippedMatch(other error) = %v, want it unchanged", err)
	}
	if err := skippedMatch(fmt.Errorf("x: %w", metadata.ErrNoTMDB)); !errors.As(err, &skip) || !strings.Contains(string(skip), "TMDB key") {
		t.Errorf("skippedMatch(ErrNoTMDB) = %v, want the no-TMDB-key skip", err)
	}
}

// The tool finds the keys where ply does: the values of PLY_TMDB_KEY,
// PLY_TVDB_KEY and PLY_TVDB_PIN first, then ply's settings table. With the
// variables unset the keys stored in ply's settings are the ones used (the tool
// once passed the variables' names as the keys, which shadowed the stored ones:
// every TVDB match got a 401).
func TestLocalSettingsKeys(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "ply.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for key, value := range map[string]string{
		metadata.SettingTMDBKey: "stored-tmdb", metadata.SettingTVDBKey: "stored-tvdb", metadata.SettingTVDBPIN: "stored-pin",
	} {
		if err := st.SetSetting(ctx, key, value); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{config.TMDBKeyEnv, config.TVDBKeyEnv, config.TVDBPINEnv} {
		t.Setenv(name, "")
	}
	r := localSettings(st, nil).Resolve(ctx)
	if r.KeySource != metadata.KeyFromSettings || r.TVDBKeySource != metadata.KeyFromSettings || r.TVDBPINSource != metadata.KeyFromSettings {
		t.Errorf("no variables: sources = %q %q %q, want the settings table's", r.KeySource, r.TVDBKeySource, r.TVDBPINSource)
	}

	t.Setenv(config.TMDBKeyEnv, " env-tmdb ")
	t.Setenv(config.TVDBKeyEnv, "env-tvdb")
	t.Setenv(config.TVDBPINEnv, "env-pin")
	r = localSettings(st, nil).Resolve(ctx)
	if r.KeySource != metadata.KeyFromEnv || r.TVDBKeySource != metadata.KeyFromEnv || r.TVDBPINSource != metadata.KeyFromEnv {
		t.Errorf("variables set: sources = %q %q %q, want the environment's", r.KeySource, r.TVDBKeySource, r.TVDBPINSource)
	}
	if r.Key() != "env-tmdb" || r.TVDBKey() != "env-tvdb" || r.TVDBPIN() != "env-pin" {
		t.Error("variables set: the keys in use are not the variables' values (trimmed)")
	}
}

// Watch state goes straight to the progress table.
func TestLocalTargetWatch(t *testing.T) {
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
	target := NewLocalTarget(st, dir, nil)
	defer target.Close()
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
