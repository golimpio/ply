package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ply/internal/store"
)

// meta_extras_test.go tests GET /api/titles/{id}/extras (docs/M14-EXTRAS.md, "API"), as
// meta_trailers_test.go tests the trailers beside it.

// addExtraOf stores an extra of a title the way the scanner does: the row, then the reading
// of its name, which makes it an aside (no title of its own, never matched).
func addExtraOf(t *testing.T, m *menv, it store.Item) int64 {
	t.Helper()
	ctx := context.Background()
	it.Kind = store.KindExtra
	if it.Path == "" {
		it.Path = filepath.Join(m.env.dir, "extras", fmt.Sprintf("%s S%d.mkv", it.ExtraName, it.Season))
	}
	it.Root, it.Size, it.MTime, it.Container = m.env.dir, 1, 1, "mkv"
	if it.DurationSec == 0 {
		it.DurationSec = 60
	}
	id, err := m.store.UpsertItem(ctx, &it, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.store.SetParsed(ctx, []store.ParsedRow{{ID: id, Kind: it.Kind, Title: it.Title, Year: it.Year,
		Show: it.Show, Season: it.Season, Episode: it.Episode, OwnerDir: it.OwnerDir,
		ExtraType: it.ExtraType, ExtraName: it.ExtraName}}); err != nil {
		t.Fatal(err)
	}
	return id
}

func extrasOf(t *testing.T, m *menv, title int64) (TitleExtras, string) {
	t.Helper()
	rec := m.get(fmt.Sprintf("/api/titles/%d/extras", title))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET extras of %d = %d %s", title, rec.Code, rec.Body)
	}
	var out TitleExtras
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out, rec.Body.String()
}

// extraIDs is the extras' item ids, in the order they came in.
func extraIDs(extras []LocalExtra) []int64 {
	ids := make([]int64, len(extras))
	for i, e := range extras {
		ids[i] = e.ItemID
	}
	return ids
}

// A series' extras come in the page's order: by type as store.ExtraTypes orders them, then by
// season (the series' own first, then ascending), then by name ignoring case. A season's extra
// says its season; the series' own does not. A title with none has [], never null.
func TestTitleExtrasShapeAndOrder(t *testing.T) {
	m := newMetaEnv(t, apiToken)
	other := addExtraOf(t, m, store.Item{Title: "Cool Show", Show: "Cool Show", Season: 3,
		ExtraType: store.ExtraOther, ExtraName: "Unlocking Sherlock", DurationSec: 3540.2})
	level := addExtraOf(t, m, store.Item{Title: "Cool Show", Show: "Cool Show", Season: -1,
		ExtraType: store.ExtraFeaturette, ExtraName: "Making Sherlock"})
	// The two season-2 featurettes are named so that the order they come in is the name's,
	// ignoring case: "B" sorts after "a" only when case is ignored.
	b := addExtraOf(t, m, store.Item{Title: "Cool Show", Show: "Cool Show", Season: 2,
		ExtraType: store.ExtraFeaturette, ExtraName: "B"})
	a := addExtraOf(t, m, store.Item{Title: "Cool Show", Show: "Cool Show", Season: 2,
		ExtraType: store.ExtraFeaturette, ExtraName: "a"})
	// The type's order comes first: a featurette of a later season still comes before a
	// behind-the-scenes of an earlier one, so season-then-name alone gets these two wrong.
	late := addExtraOf(t, m, store.Item{Title: "Cool Show", Show: "Cool Show", Season: 3,
		ExtraType: store.ExtraFeaturette, ExtraName: "Z"})
	early := addExtraOf(t, m, store.Item{Title: "Cool Show", Show: "Cool Show", Season: 1,
		ExtraType: store.ExtraBehindTheScenes, ExtraName: "Gag reel"})
	// Season 0 (Specials) is a season like any other: it sorts after the series' own (-1)
	// and before season 2, and the JSON carries it as 0.
	special := addExtraOf(t, m, store.Item{Title: "Cool Show", Show: "Cool Show", Season: 0,
		ExtraType: store.ExtraFeaturette, ExtraName: "Special Feature"})

	got, body := extrasOf(t, m, m.showTitle)
	wantIDs := []int64{level, special, a, b, late, early, other}
	if ids := extraIDs(got.Extras); !slices.Equal(ids, wantIDs) {
		t.Fatalf("extras order = %v, want %v; body: %s", ids, wantIDs, body)
	}
	for i, want := range []struct{ name, typ string }{
		{"Making Sherlock", store.ExtraFeaturette}, {"Special Feature", store.ExtraFeaturette},
		{"a", store.ExtraFeaturette}, {"B", store.ExtraFeaturette},
		{"Z", store.ExtraFeaturette}, {"Gag reel", store.ExtraBehindTheScenes},
		{"Unlocking Sherlock", store.ExtraOther},
	} {
		if ex := got.Extras[i]; ex.Name != want.name || ex.Type != want.typ {
			t.Errorf("extras[%d] = %+v, want %q of type %q", i, ex, want.name, want.typ)
		}
	}
	if got.Extras[0].DurationSec != 60 || got.Extras[6].DurationSec != 3540.2 {
		t.Errorf("durations = %v, %v; want the rows' (60, 3540.2)", got.Extras[0].DurationSec, got.Extras[6].DurationSec)
	}

	// -1 is the one season without a number: the series' own has none, every season has its
	// number (0 is a season like any other).
	wantSeasons := []int{-1, 0, 2, 2, 3, 1, 3}
	for i, want := range wantSeasons {
		if s := got.Extras[i].Season; want < 0 {
			if s != nil {
				t.Errorf("extras[%d].season = %d, want none", i, *s)
			}
		} else if s == nil || *s != want {
			t.Errorf("extras[%d].season = %v, want %d", i, s, want)
		}
	}

	// Raw JSON, as a client reads it: "season" there on a season's extra, absent on the series'.
	var raw struct {
		Extras []map[string]any `json:"extras"`
	}
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		t.Fatal(err)
	}
	for i, want := range wantSeasons {
		v, there := raw.Extras[i]["season"]
		if want < 0 {
			if there {
				t.Errorf("the series' own extra has a season key: %v", raw.Extras[i])
			}
			continue
		}
		if !there || v != float64(want) {
			t.Errorf("extras[%d].season = %v (there: %v), want %d", i, v, there, want)
		}
	}
	if ex := raw.Extras[0]; ex["name"] != "Making Sherlock" || ex["type"] != store.ExtraFeaturette || ex["itemId"] != float64(level) {
		t.Errorf("the series' own extra = %v", ex)
	}

	// Extras are files: lookups off lists the same ones.
	m.src.Set(m.fake, false)
	off, offBody := extrasOf(t, m, m.showTitle)
	if !slices.Equal(extraIDs(off.Extras), wantIDs) {
		t.Errorf("lookups off: %s; want the same six", offBody)
	}

	// A title with none: an empty list, not null.
	none, noneBody := extrasOf(t, m, m.matrixTitle)
	if none.Extras == nil || len(none.Extras) != 0 || !strings.Contains(noneBody, `"extras":[]`) {
		t.Errorf("a title with no extras: %s", noneBody)
	}
}

// A title nobody has is a 404, as the trailers beside it are.
func TestTitleExtrasUnknownTitle(t *testing.T) {
	m := newMetaEnv(t, apiToken)
	// The control: the same route answers for a title that is there.
	wantStatus(t, m.get(fmt.Sprintf("/api/titles/%d/extras", m.matrixTitle)), http.StatusOK)
	rec := m.get("/api/titles/999999/extras")
	wantJSONError(t, rec, http.StatusNotFound)
	if body := rec.Body.String(); !strings.Contains(body, "title not found") {
		t.Errorf("body = %s, want %q", body, "title not found")
	}
}

// extraSeason: a series' extra says its season, season 0 (Specials) included; the series' own
// (-1) and a film's extra, which the scanner gives no season, say none.
func TestExtraSeason(t *testing.T) {
	for _, c := range []struct {
		what string
		it   store.Item
		want *int
	}{
		{"a film's", store.Item{Season: 0}, nil},
		{"the series' own", store.Item{Show: "Sherlock", Season: -1}, nil},
		{"Specials", store.Item{Show: "Sherlock", Season: 0}, new(int)}, // 0 is a season; optInt would say unknown
		{"a season", store.Item{Show: "Sherlock", Season: 3}, optInt(3)},
	} {
		got := extraSeason(c.it)
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Errorf("%s: extraSeason(%+v) = %v, want %v", c.what, c.it, got, c.want)
		}
	}
}

// A film's extra has no season, so its JSON has no season key: a season of 0 is a series'
// Specials, never a film's.
func TestTitleExtrasFilmExtraHasNoSeason(t *testing.T) {
	m := newMetaEnv(t, apiToken)
	film, err := m.store.GetEntry(context.Background(), m.mp4)
	if err != nil {
		t.Fatal(err)
	}
	ex := addExtraOf(t, m, store.Item{Title: film.Title, Year: film.Year, OwnerDir: filepath.Dir(film.Path),
		ExtraType: store.ExtraFeaturette, ExtraName: "Making of"})
	got, body := extrasOf(t, m, m.matrixTitle)
	if len(got.Extras) != 1 || got.Extras[0].ItemID != ex || got.Extras[0].Season != nil {
		t.Fatalf("a film's extras = %s; want its one extra with no season", body)
	}
	var raw struct {
		Extras []map[string]any `json:"extras"`
	}
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		t.Fatal(err)
	}
	if _, there := raw.Extras[0]["season"]; there {
		t.Errorf("a film's extra has a season key: %v", raw.Extras[0])
	}
}
