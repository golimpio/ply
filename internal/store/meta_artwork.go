package store

import (
	"context"
	"database/sql"
	"fmt"
)

// ArtSeason is the owner kind of a season's local artwork, as in
// "local:season:<titleID>:<season>".
const ArtSeason = "season"

// LiveImageRefs returns every image ref the library still uses (titles, seasons,
// episodes, people, collections and the cached external filmography): the
// providers' and the images ply holds itself ("plex:/…", PinTitleArt), so the
// image cache can drop the files of refs that are gone. Sidecar artwork
// (items.local_*, series_matches.local_*, seasons.local_poster) is an absolute
// path served in place, not a cached file, so it is not needed here.
func (s *Store) LiveImageRefs(ctx context.Context) (map[string]bool, error) {
	rows, err := s.ro.QueryContext(ctx, `
		SELECT poster FROM titles WHERE poster <> ''
		UNION SELECT backdrop FROM titles WHERE backdrop <> ''
		UNION SELECT logo FROM titles WHERE logo <> ''
		UNION SELECT poster FROM seasons WHERE poster <> ''
		UNION SELECT still FROM episodes WHERE still <> ''
		UNION SELECT profile FROM people WHERE profile <> ''
		UNION SELECT poster FROM collections WHERE poster <> ''
		UNION SELECT backdrop FROM collections WHERE backdrop <> ''
		UNION SELECT poster FROM person_filmography WHERE poster <> ''
		UNION SELECT backdrop FROM person_filmography WHERE backdrop <> ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	refs := map[string]bool{}
	for rows.Next() {
		var ref string
		if err := rows.Scan(&ref); err != nil {
			return nil, err
		}
		refs[ref] = true
	}
	return refs, rows.Err()
}

// PlexImagePrefix starts the ref of an image ply holds itself, imported from Plex
// ("plex:/<sha256>.jpg", metadata.ImportPlexImage).
const PlexImagePrefix = "plex:/"

// artPins is the artwork imported from Plex on a title's seasons (poster, by season)
// and episodes (still, by season and number), carried across a rewrite of its
// seasons (upsertTitleTx).
type artPins struct {
	posters map[int]string
	stills  map[[2]int]string
}

func loadArtPins(ctx context.Context, tx *sql.Tx, titleID int64) (artPins, error) {
	pins := artPins{posters: map[int]string{}, stills: map[[2]int]string{}}
	rows, err := tx.QueryContext(ctx, `
		SELECT season, -1, poster FROM seasons WHERE title_id = ?1 AND poster LIKE ?2
		UNION ALL SELECT season, episode, still FROM episodes WHERE title_id = ?1 AND still LIKE ?2`,
		titleID, PlexImagePrefix+"%")
	if err != nil {
		return pins, err
	}
	defer rows.Close()
	for rows.Next() {
		var season, episode int
		var ref string
		if err := rows.Scan(&season, &episode, &ref); err != nil {
			return pins, err
		}
		if episode < 0 {
			pins.posters[season] = ref
		} else {
			pins.stills[[2]int{season, episode}] = ref
		}
	}
	return pins, rows.Err()
}

// PinTitleArt sets a title's "poster" or "backdrop" to ref over what the provider
// gave (the artwork imported from Plex). Like any artwork the slot then stays pinned:
// a refresh keeps it, and a season's or episode's pin survives a fetch that writes
// all the seasons again (a TVDB show's) while the numbering stays. It returns
// ErrNotFound for an unknown title.
func (s *Store) PinTitleArt(ctx context.Context, titleID int64, slot, ref string) error {
	var query string
	switch slot {
	case "poster":
		query = `UPDATE titles SET poster = ? WHERE id = ?`
	case "backdrop":
		query = `UPDATE titles SET backdrop = ? WHERE id = ?`
	default:
		return fmt.Errorf("store: no title artwork slot %q", slot)
	}
	return s.pin(ctx, query, ref, titleID)
}

// PinSeasonPoster is PinTitleArt for a season's poster. It returns ErrNotFound
// when the title has no such season (yet).
func (s *Store) PinSeasonPoster(ctx context.Context, titleID int64, season int, ref string) error {
	return s.pin(ctx, `UPDATE seasons SET poster = ? WHERE title_id = ? AND season = ?`, ref, titleID, season)
}

// PinEpisodeStill is PinTitleArt for an episode's still. It returns ErrNotFound
// when the title has no such episode (yet).
func (s *Store) PinEpisodeStill(ctx context.Context, titleID int64, season, episode int, ref string) error {
	return s.pin(ctx, `UPDATE episodes SET still = ? WHERE title_id = ? AND season = ? AND episode = ?`,
		ref, titleID, season, episode)
}

func (s *Store) pin(ctx context.Context, query string, args ...any) error {
	res, err := s.exec(ctx, prioLow, query, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetSeasonArt records the sidecar poster found next to a show's season ("" when
// there is none). A season that is not stored yet is left alone: the art is read
// again once the title's seasons are written.
func (s *Store) SetSeasonArt(ctx context.Context, titleID int64, season int, poster string) error {
	return s.write(ctx, prioLow, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE seasons SET local_poster = ? WHERE title_id = ? AND season = ?`,
			poster, titleID, season)
		return err
	})
}
