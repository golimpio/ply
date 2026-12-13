package metadata_test

import (
	"context"
	"errors"
	"testing"

	"ply/internal/metadata"
	"ply/internal/store"
)

func TestWorkerCollectionMissing(t *testing.T) {
	e := newWEnv(t)
	e.withMatrix()
	e.fake.Movies[603].Collection = &store.Collection{TMDBID: 2344, Name: "The Matrix Collection", Poster: "tmdb:/cp.jpg"}
	e.addMovie("Movies/The Matrix (1999).mkv", "The Matrix", 1999)
	e.once()

	cols, err := e.st.Collections(e.ctx)
	if err != nil || len(cols) != 1 {
		t.Fatalf("Collections = %v, %v", cols, err)
	}
	cid := cols[0].ID

	e.fake.Collections = map[int64]*metadata.CollectionDetails{
		2344: {
			ID:   2344,
			Name: "The Matrix Collection",
			Parts: []metadata.MovieResult{
				// Unsorted order from TMDB, includes a library movie (603) and two missing parts (one movie, one series).
				{ID: 605, Title: "The Matrix Revolutions", ReleaseDate: "2003-11-05", PosterPath: "/rev.jpg", VoteAverage: 6.7},
				{ID: 603, Title: "The Matrix", ReleaseDate: "1999-03-30", PosterPath: "/mat.jpg", VoteAverage: 8.2},
				{ID: 604, Title: "The Matrix Reloaded", ReleaseDate: "2003-05-15", PosterPath: "/rel.jpg", VoteAverage: 7.0},
				{ID: 9001, MediaType: "tv", Name: "The Animatrix Series", FirstAirDate: "2003-06-03", PosterPath: "/ani.jpg", VoteAverage: 7.4},
			},
		},
	}

	got, err := e.w.CollectionMissing(context.Background(), cid)
	if err != nil {
		t.Fatalf("CollectionMissing: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("len(missing) = %d (%+v), want 3", len(got), got)
	}
	// Sorted in release order; library film 603 excluded.
	if got[0].TMDBID != 604 || got[0].Kind != store.KindMovie || got[0].Poster != "tmdb:/rel.jpg" || got[0].Year != 2003 {
		t.Errorf("got[0] = %+v", got[0])
	}
	if got[1].TMDBID != 9001 || got[1].Kind != store.KindSeries || got[1].Title != "The Animatrix Series" || got[1].Poster != "tmdb:/ani.jpg" {
		t.Errorf("got[1] = %+v", got[1])
	}
	if got[2].TMDBID != 605 || got[2].Title != "The Matrix Revolutions" {
		t.Errorf("got[2] = %+v", got[2])
	}
	if e.fake.Count("Collection(2344)") != 1 {
		t.Errorf("TMDB Collection calls = %d, want 1", e.fake.Count("Collection(2344)"))
	}

	// Second call within TTL uses cache without calling TMDB again.
	got2, err := e.w.CollectionMissing(context.Background(), cid)
	if err != nil || len(got2) != 3 {
		t.Fatalf("cached CollectionMissing = %+v, %v", got2, err)
	}
	if e.fake.Count("Collection(2344)") != 1 {
		t.Errorf("TMDB Collection calls after cache hit = %d, want 1", e.fake.Count("Collection(2344)"))
	}

	// Language change invalidates ref and refreshes from TMDB.
	e.src.SetLanguage("fr-FR")
	if _, err := e.w.CollectionMissing(context.Background(), cid); err != nil {
		t.Fatalf("refreshed CollectionMissing: %v", err)
	}
	if e.fake.Count("Collection(2344)") != 2 {
		t.Errorf("TMDB Collection calls after language change = %d, want 2", e.fake.Count("Collection(2344)"))
	}

	// Lookups off returns ErrLookupsOff.
	e.src.Set(e.fake, false)
	if _, err := e.w.CollectionMissing(context.Background(), cid); !errors.Is(err, metadata.ErrLookupsOff) {
		t.Errorf("lookups off err = %v, want ErrLookupsOff", err)
	}
}

func TestWorkerCollectionMissingNFOSetAndNotFound(t *testing.T) {
	e := newWEnv(t)
	e.write("Movies/Alpha (2020).nfo", "<movie><title>Alpha</title><year>2020</year><set><name>Local Set</name></set></movie>")
	e.addMovie("Movies/Alpha (2020).mkv", "Alpha", 2020)
	e.once()

	cols, err := e.st.Collections(e.ctx)
	if err != nil || len(cols) != 1 {
		t.Fatalf("Collections = %v, %v", cols, err)
	}

	got, err := e.w.CollectionMissing(context.Background(), cols[0].ID)
	if err != nil || got != nil {
		t.Fatalf("NFO set CollectionMissing = %+v, %v; want nil, nil", got, err)
	}

	if _, err := e.w.CollectionMissing(context.Background(), 99999); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("missing collection err = %v, want ErrNotFound", err)
	}
}
