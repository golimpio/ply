package metadata

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"ply/internal/store"
)

const (
	collectionTTL   = 24 * time.Hour
	collectionFetch = 8 * time.Second
)

// collectionLister is a provider that can fetch TMDB collection parts.
type collectionLister interface {
	Collection(ctx context.Context, id int64) (*CollectionDetails, error)
}

// CollectionPart is one title belonging to a TMDB collection.
type CollectionPart struct {
	Kind          string
	TMDBID        int64
	Title         string
	OriginalTitle string
	Year          int
	ReleaseDate   string
	Poster        string
	Backdrop      string
	Rating        float64
	VoteCount     int
	Popularity    float64
}

type collectionCacheEntry struct {
	ref       string
	parts     []CollectionPart
	checkedAt time.Time
}

func sortCollectionParts(parts []CollectionPart) {
	slices.SortStableFunc(parts, func(a, b CollectionPart) int {
		da, db := a.ReleaseDate, b.ReleaseDate
		if da == "" {
			da = "9999"
		}
		if db == "" {
			db = "9999"
		}
		if c := cmp.Compare(da, db); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Year, b.Year); c != 0 {
			return c
		}
		return cmp.Compare(a.TMDBID, b.TMDBID)
	})
}

func buildCollectionParts(d *CollectionDetails) []CollectionPart {
	if d == nil || len(d.Parts) == 0 {
		return nil
	}
	parts := make([]CollectionPart, 0, len(d.Parts))
	for _, r := range d.Parts {
		kind := store.KindMovie
		title := strings.TrimSpace(r.Title)
		orig := strings.TrimSpace(r.OriginalTitle)
		date := strings.TrimSpace(r.ReleaseDate)
		if r.MediaType == "tv" {
			kind = store.KindSeries
			if n := strings.TrimSpace(r.Name); n != "" {
				title = n
			}
			if on := strings.TrimSpace(r.OriginalName); on != "" {
				orig = on
			}
			if fd := strings.TrimSpace(r.FirstAirDate); fd != "" {
				date = fd
			}
		}
		if title == "" || r.ID <= 0 {
			continue
		}
		parts = append(parts, CollectionPart{
			Kind:          kind,
			TMDBID:        r.ID,
			Title:         title,
			OriginalTitle: orig,
			Year:          yearOf(date),
			ReleaseDate:   date,
			Poster:        ImageRef(r.PosterPath),
			Backdrop:      ImageRef(r.BackdropPath),
			Rating:        r.VoteAverage,
			VoteCount:     r.VoteCount,
			Popularity:    r.Popularity,
		})
	}
	sortCollectionParts(parts)
	return parts
}

// CollectionMissing returns the titles of a collection that are not in the
// library, in release order. Returns nil when the collection has no TMDB id
// (such as an NFO set) or when online lookups are off (ErrLookupsOff).
func (w *Worker) CollectionMissing(ctx context.Context, collectionID int64) ([]CollectionPart, error) {
	col, err := w.o.Store.GetCollection(ctx, collectionID)
	if err != nil {
		return nil, err
	}
	if col.TMDBID <= 0 {
		return nil, nil
	}

	p, r := w.o.Source.Provider(ctx)
	if p == nil {
		return nil, ErrLookupsOff
	}
	from, ok := p.TMDB.(collectionLister)
	if !ok {
		return nil, nil
	}

	ref := fmt.Sprintf("tmdb:%d@%s", col.TMDBID, r.Language)
	now := w.now()

	w.mu.Lock()
	cached, hasCached := w.collectionCache[col.TMDBID]
	f, failed := w.collectionFailed[col.TMDBID]
	w.mu.Unlock()

	var parts []CollectionPart
	if hasCached && cached.ref == ref {
		parts = cached.parts
		if now.Sub(cached.checkedAt) < collectionTTL {
			return w.filterMissingCollectionParts(ctx, col, parts)
		}
	}

	if failed && f.ref != ref {
		failed, f = false, fetchFailure{}
	}
	if failed && now.Before(f.until) {
		missing, ferr := w.filterMissingCollectionParts(ctx, col, parts)
		if ferr != nil {
			return nil, ferr
		}
		return missing, f.err
	}

	fctx, cancel := context.WithTimeout(ctx, collectionFetch)
	details, err := from.Collection(fctx, col.TMDBID)
	cancel()
	if err != nil {
		w.noteFailure(ctx, w.collectionFailed, col.TMDBID, ref, f.attempts, err, now)
		missing, ferr := w.filterMissingCollectionParts(ctx, col, parts)
		if ferr != nil {
			return nil, ferr
		}
		return missing, err
	}

	parts = buildCollectionParts(details)
	w.mu.Lock()
	delete(w.collectionFailed, col.TMDBID)
	w.collectionCache[col.TMDBID] = collectionCacheEntry{ref: ref, parts: parts, checkedAt: now}
	w.mu.Unlock()

	return w.filterMissingCollectionParts(ctx, col, parts)
}

func (w *Worker) filterMissingCollectionParts(ctx context.Context, col store.CollectionDetail, parts []CollectionPart) ([]CollectionPart, error) {
	if len(parts) == 0 {
		return nil, nil
	}
	var movieIDs, seriesIDs []int64
	for _, part := range parts {
		if part.Kind == store.KindSeries {
			seriesIDs = append(seriesIDs, part.TMDBID)
		} else {
			movieIDs = append(movieIDs, part.TMDBID)
		}
	}
	haveMovies, err := w.o.Store.LibraryTMDBIDs(ctx, store.KindMovie, movieIDs)
	if err != nil {
		return nil, err
	}
	haveSeries, err := w.o.Store.LibraryTMDBIDs(ctx, store.KindSeries, seriesIDs)
	if err != nil {
		return nil, err
	}

	type titleKey struct {
		kind  string
		title string
		year  int
	}
	localTitles := make(map[titleKey]bool, len(col.Titles))
	for _, t := range col.Titles {
		localTitles[titleKey{kind: t.Kind, title: strings.ToLower(strings.TrimSpace(t.Title)), year: t.Year}] = true
	}

	var missing []CollectionPart
	for _, part := range parts {
		if part.Kind == store.KindSeries {
			if haveSeries[part.TMDBID] {
				continue
			}
		} else if haveMovies[part.TMDBID] {
			continue
		}
		if localTitles[titleKey{kind: part.Kind, title: strings.ToLower(part.Title), year: part.Year}] {
			continue
		}
		missing = append(missing, part)
	}
	return missing, nil
}
