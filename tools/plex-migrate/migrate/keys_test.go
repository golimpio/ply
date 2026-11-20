package migrate

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"ply/internal/metadata"
	"ply/internal/store"
	"ply/tools/plex-migrate/plex"
)

// fakeProviders answers TMDB's configuration and TVDB's login, the calls a key test
// makes, with the given statuses, and records what was asked.
type fakeProviders struct {
	tmdb, tvdb *httptest.Server
	mu         sync.Mutex
	asked      []string
}

func newFakeProviders(t *testing.T, tmdbStatus, tvdbStatus int) *fakeProviders {
	f := &fakeProviders{}
	answer := func(name string, status int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			f.mu.Lock()
			f.asked = append(f.asked, name+" "+r.URL.Path)
			f.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			if status == http.StatusOK {
				w.Write([]byte(body))
			} else {
				w.Write([]byte(`{"status_code":7,"status_message":"refused","status":"failure","message":"refused"}`))
			}
		}
	}
	f.tmdb = httptest.NewServer(answer("tmdb", tmdbStatus, `{"images":{"secure_base_url":"https://img.test/t/p/","poster_sizes":["w500"]}}`))
	f.tvdb = httptest.NewServer(answer("tvdb", tvdbStatus, `{"status":"success","data":{"token":"t"}}`))
	t.Cleanup(f.tmdb.Close)
	t.Cleanup(f.tvdb.Close)
	return f
}

func (f *fakeProviders) settings(t *testing.T, tmdbKey, tvdbKey string, lookupsOff bool) *metadata.Settings {
	st, err := store.Open(filepath.Join(t.TempDir(), "ply.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if lookupsOff {
		if err := st.SetSetting(context.Background(), metadata.SettingEnabled, "false"); err != nil {
			t.Fatal(err)
		}
	}
	return metadata.NewSettings(metadata.SettingsOptions{
		Store: st, KeyEnv: tmdbKey, TVDBKeyEnv: tvdbKey, Language: "en-US",
		BaseURL: f.tmdb.URL, TVDBBaseURL: f.tvdb.URL,
	})
}

func (f *fakeProviders) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.asked)
}

// Before anything is done, the keys the matching needs are tested, each provider
// once: TMDB's for the films; for a show, the provider of its first id that has a
// key (a show whose only id is TVDB's needs TVDB's key). A key missing or refused,
// or lookups off, stops it with which, for how many titles, why and the fix.
func TestCheckKeys(t *testing.T) {
	film := plex.Item{Kind: plex.Movie, IDs: plex.IDs{TMDB: 949}}
	show := plex.Item{Kind: plex.Show, IDs: plex.IDs{TVDB: 73739, TMDB: 4607}}
	legacy := plex.Item{Kind: plex.Show, IDs: plex.IDs{TVDB: 81189}}         // Plex's old TheTVDB agent: only the TVDB id
	imdbShow := plex.Item{Kind: plex.Show, IDs: plex.IDs{IMDb: "tt0411008"}} // looked up at TVDB, then TMDB
	noIDs := plex.Item{Kind: plex.Movie}
	const ok, refused = http.StatusOK, http.StatusUnauthorized
	for _, tc := range []struct {
		name               string
		items              []plex.Item
		tmdbKey, tvdbKey   string
		tmdbSays, tvdbSays int
		lookupsOff         bool
		want               []string // in the error; none: no error
		asked              []string
	}{
		{name: "both keys work", items: []plex.Item{film, show}, tmdbKey: "k", tvdbKey: "k", tmdbSays: ok, tvdbSays: ok,
			asked: []string{"tmdb /configuration", "tvdb /login"}},
		{name: "shows on TMDB without a TVDB key: tested once", items: []plex.Item{film, show}, tmdbKey: "k", tmdbSays: ok, tvdbSays: ok,
			asked: []string{"tmdb /configuration"}},
		{name: "shows only, TVDB key only", items: []plex.Item{show, imdbShow}, tvdbKey: "k", tmdbSays: ok, tvdbSays: ok,
			asked: []string{"tvdb /login"}},
		{name: "an IMDb id with TMDB's key only", items: []plex.Item{imdbShow}, tmdbKey: "k", tmdbSays: ok, tvdbSays: ok,
			asked: []string{"tmdb /configuration"}},
		{name: "TVDB refuses", items: []plex.Item{film, show}, tmdbKey: "k", tvdbKey: "k", tmdbSays: ok, tvdbSays: refused,
			want:  []string{"TVDB (1 show):", "PIN", "-no-match", "No folder was added"},
			asked: []string{"tmdb /configuration", "tvdb /login"}},
		{name: "TMDB refuses, counted", items: []plex.Item{film, film, show}, tmdbKey: "k", tmdbSays: refused, tvdbSays: ok,
			want: []string{"TMDB (2 films, 1 show):", "rejected"}, asked: []string{"tmdb /configuration"}},
		{name: "no TMDB key for the films", items: []plex.Item{film}, tvdbKey: "k", tmdbSays: ok, tvdbSays: ok,
			want: []string{"TMDB (1 film): no key", "PLY_TMDB_KEY"}},
		{name: "a TVDB-only show with TMDB's key only", items: []plex.Item{film, legacy}, tmdbKey: "k", tmdbSays: ok, tvdbSays: ok,
			want: []string{"TVDB (1 show): no key"}, asked: []string{"tmdb /configuration"}},
		{name: "lookups off", items: []plex.Item{film, show}, tmdbKey: "k", tvdbKey: "k", tmdbSays: ok, tvdbSays: ok, lookupsOff: true,
			want: []string{"online lookups are off in ply's Settings.\nTurn them on there, or pass -no-match"}},
		{name: "nothing to match", items: []plex.Item{noIDs}, tmdbSays: ok, tvdbSays: ok},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeProviders(t, tc.tmdbSays, tc.tvdbSays)
			err := CheckKeys(context.Background(), f.settings(t, tc.tmdbKey, tc.tvdbKey, tc.lookupsOff), tc.items)
			if len(tc.want) == 0 && err != nil {
				t.Fatalf("err = %v, want none", err)
			}
			if len(tc.want) > 0 && err == nil {
				t.Fatalf("err = nil, want %q", tc.want)
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("err = %q, want %q in it", err, w)
				}
			}
			if got := f.calls(); !slices.Equal(got, tc.asked) {
				t.Errorf("asked %q, want %q", got, tc.asked)
			}
		})
	}
}

// Ctrl-C while a key is tested ends the check as a cancellation, not as a
// problem with the key.
func TestCheckKeysCancelled(t *testing.T) {
	f := newFakeProviders(t, http.StatusOK, http.StatusOK)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := CheckKeys(ctx, f.settings(t, "k", "", false), []plex.Item{{Kind: plex.Movie, IDs: plex.IDs{TMDB: 1}}})
	if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "Set the keys") {
		t.Errorf("err = %v, want the cancellation alone", err)
	}
}

// -no-match skips the matches and leaves every other op as planned.
func TestSkipMatches(t *testing.T) {
	_, src, plyItems := libraryFixture(t)
	p, err := BuildPlan(context.Background(), src, plyItems, PathMap{}, Progress{})
	if err != nil {
		t.Fatal(err)
	}
	count := func() (matches, others int) {
		for _, op := range p.Ops {
			switch {
			case op.Skip:
			case isMatch(op.Type):
				matches++
			default:
				others++
			}
		}
		return matches, others
	}
	matches, others := count()
	if matches == 0 || others == 0 { // positive control
		t.Fatalf("the plan has %d matches and %d other ops, want some of each", matches, others)
	}
	p.SkipMatches("-no-match")
	if m, o := count(); m != 0 || o != others {
		t.Errorf("after SkipMatches: %d matches, %d other ops; want 0 and %d", m, o, others)
	}
}

// A provider out of reach stops it too: every match would fail.
func TestCheckKeysUnreachable(t *testing.T) {
	f := newFakeProviders(t, http.StatusOK, http.StatusOK)
	s := f.settings(t, "k", "", false)
	f.tmdb.Close()
	err := CheckKeys(context.Background(), s, []plex.Item{{Kind: plex.Movie, IDs: plex.IDs{TMDB: 1}}})
	if err == nil || !strings.Contains(err.Error(), "could not reach TMDB") {
		t.Fatalf("err = %v, want TMDB out of reach", err)
	}
}
