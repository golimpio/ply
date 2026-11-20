package migrate

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"ply/internal/metadata"
	"ply/tools/plex-migrate/plex"
)

// PlyTarget is where the migration writes: a running ply server (PlyClient, over
// the API) or a local ply database (LocalTarget, in process). Art copies the image
// Plex selected into ply's data folder and pins it in its slot; the others match
// titles and set watch state.
type PlyTarget interface {
	MatchMovie(ctx context.Context, id int64, refs []metadata.Ref) error
	MatchShow(ctx context.Context, show string, refs []metadata.Ref) error
	SetProgress(ctx context.Context, id int64, positionSec, durationSec float64) error
	SetWatched(ctx context.Context, id int64, watched bool) error
	Art(ctx context.Context, op Op, src plex.Source) error
}

// skipped is the error of an op that had nothing to do (the title is not matched
// yet, Plex has no image): Apply reports it, and does not count it as a failure.
type skipped string

func (s skipped) Error() string { return string(s) }

// Apply executes the plan's non-skipped ops through target. It is idempotent: a
// run again sets the same matches, watch state and images (an imported image is
// named by its content). Plex is only read. prog gets a step before each op, a
// line for each op that failed, and a summary that counts the skips by reason.
// A key or PIN the provider refuses stops it (keyRefusedHint): that is not about
// one title, and every match after it would fail the same way.
func Apply(ctx context.Context, p *Plan, src plex.Source, target PlyTarget, prog Progress) error {
	total := 0
	for _, op := range p.Ops {
		if !op.Skip {
			total++
		}
	}
	var errs []error
	var done, skips int
	reasons := map[string]int{} // why ops were skipped -> how many
	summary := func() {
		for _, reason := range slices.Sorted(maps.Keys(reasons)) {
			prog.say("skipped %d: %s", reasons[reason], reason)
		}
		prog.say("%d done, %d skipped, %d failed", done, skips, len(errs))
	}
	for _, op := range p.Ops {
		if op.Skip {
			continue
		}
		if ctx.Err() != nil {
			summary()
			return ctx.Err()
		}
		prog.step(done+skips+len(errs), total, fmt.Sprintf("%s %s", op.Type, opDesc(op)))
		var err error
		switch op.Type {
		case OpPoster, OpBackdrop, OpSeasonPoster, OpEpisodeStill:
			err = target.Art(ctx, op, src)
		case OpMatchMovie:
			err = target.MatchMovie(ctx, op.PlyID, op.Refs)
		case OpMatchShow:
			err = target.MatchShow(ctx, op.PlyShow, op.Refs)
		case OpProgress:
			err = target.SetProgress(ctx, op.PlyID, op.PositionSec, op.DurationSec)
		case OpWatched:
			err = target.SetWatched(ctx, op.PlyID, op.Watched)
		}
		var skip skipped
		switch {
		case errors.As(err, &skip):
			skips++
			reasons[string(skip)]++
		case metadata.IsUnauthorized(err):
			errs = append(errs, err)
			summary()
			return fmt.Errorf("stopped at %s %s: %w\n%s", op.Type, opDesc(op), err, keyRefusedHint)
		case err != nil:
			errs = append(errs, fmt.Errorf("%s %s: %w", op.Type, opDesc(op), err))
			prog.say("FAIL %s %s: %v", op.Type, opDesc(op), err)
		default:
			done++
		}
	}
	summary()
	return errors.Join(errs...)
}

// keyRefusedHint is what to do when TMDB or TVDB refuses the key or the PIN.
const keyRefusedHint = "The provider refused the key or the PIN, so every match would fail the same way. " +
	"Fix it in ply's Settings (or PLY_TMDB_KEY, PLY_TVDB_KEY and PLY_TVDB_PIN) and run again: a run again is safe."

// matchRefs are the ids a match by Plex's external ids tries, one per Ref, in
// order: a film's TMDB then IMDb id (TVDB has no films); a show's TVDB, TMDB, then
// IMDb id. ply's shows come from TVDB with TMDB as the fallback (docs/M8-TVDB.md),
// and a match by TMDB id would pin the show to TMDB. A show from Plex's legacy
// TheTVDB agent has only the TVDB id.
func matchRefs(ids plex.IDs, show bool) []metadata.Ref {
	var refs []metadata.Ref
	if show && ids.TVDB > 0 {
		refs = append(refs, metadata.Ref{TVDBID: ids.TVDB})
	}
	if ids.TMDB > 0 {
		refs = append(refs, metadata.Ref{TMDBID: ids.TMDB})
	}
	if ids.IMDb != "" {
		refs = append(refs, metadata.Ref{IMDbID: ids.IMDb})
	}
	return refs
}

// matchFirst tries refs in order until one matches. An error for which next is
// true (the provider the id needs is not set up, or does not know the title) moves
// on to the next ref; any other error ends it. It returns the last error.
func matchFirst(refs []metadata.Ref, match func(metadata.Ref) error, next func(error) bool) error {
	var err error
	for _, ref := range refs {
		if err = match(ref); err == nil || !next(err) {
			return err
		}
	}
	return err
}

// opDesc names what an op is about, as Plex has it: "The Matrix (1999)",
// "Lost season 2", "Lost S02E05".
func opDesc(op Op) string {
	it := op.Plex
	switch {
	case it.Kind == plex.Season:
		return fmt.Sprintf("%s season %d", it.Show, it.Season)
	case it.Kind == plex.Episode:
		return fmt.Sprintf("%s S%02dE%02d", it.Show, it.Season, it.Episode)
	case it.Year > 0:
		return fmt.Sprintf("%s (%d)", it.Title, it.Year)
	case it.Title != "":
		return it.Title
	}
	return fmt.Sprintf("ply item %d", op.PlyID)
}
