package migrate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"ply/tools/plex-migrate/plex"
)

// PlyTarget is where the migration writes: a running ply server (PlyClient, over
// the API) or a local ply database (LocalTarget, in process). Art writes the
// sidecar and makes ply serve it; the others match titles and set watch state.
type PlyTarget interface {
	MatchMovie(ctx context.Context, id int64, tmdb int64, imdb string) error
	MatchShow(ctx context.Context, show string, tmdb int64, imdb string) error
	SetProgress(ctx context.Context, id int64, positionSec, durationSec float64) error
	SetWatched(ctx context.Context, id int64, watched bool) error
	Art(ctx context.Context, op Op, src plex.Source, force bool) error
}

// Apply executes the plan's non-skipped ops through target. It is idempotent:
// existing sidecars are left alone unless force, and a Plex item with no image
// writes nothing. Plex is only read.
func Apply(ctx context.Context, p *Plan, src plex.Source, target PlyTarget, force bool, log func(string)) error {
	var errs []error
	for _, op := range p.Ops {
		if op.Skip {
			continue
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var err error
		switch op.Type {
		case OpPoster, OpBackdrop, OpSeasonPoster, OpEpisodeStill:
			err = target.Art(ctx, op, src, force)
		case OpMatchMovie:
			err = target.MatchMovie(ctx, op.PlyID, op.TMDB, op.IMDb)
		case OpMatchShow:
			err = target.MatchShow(ctx, op.PlyShow, op.TMDB, op.IMDb)
		case OpProgress:
			err = target.SetProgress(ctx, op.PlyID, op.PositionSec, op.DurationSec)
		case OpWatched:
			err = target.SetWatched(ctx, op.PlyID, op.Watched)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s %s: %w", op.Type, opDesc(op), err))
			if log != nil {
				log(fmt.Sprintf("FAIL %s %s: %v", op.Type, opDesc(op), err))
			}
		} else if log != nil {
			log(fmt.Sprintf("ok   %s %s", op.Type, opDesc(op)))
		}
	}
	return errors.Join(errs...)
}

func opDesc(op Op) string {
	if op.Target != "" {
		return op.Target
	}
	if op.PlyShow != "" {
		return op.PlyShow
	}
	return fmt.Sprintf("ply item %d", op.PlyID)
}

// writeSidecar fetches the op's selected image from src and writes it to
// op.Target via temp+rename. An existing sidecar is left alone unless force; a
// Plex item with no image writes nothing.
func writeSidecar(ctx context.Context, op Op, src plex.Source, force bool) error {
	if !force {
		if _, err := os.Stat(op.Target); err == nil {
			return nil // a sidecar appeared since the plan; leave it
		}
	}
	b, err := src.Art(ctx, op.Plex, op.Slot)
	if err != nil {
		if errors.Is(err, plex.ErrNoArt) {
			return nil // nothing to migrate for this slot
		}
		return err
	}
	if len(b) == 0 {
		return nil
	}
	return writeFileAtomic(op.Target, b)
}

// writeFileAtomic writes b to target through a temp file in the same directory,
// renamed into place, so a half-written poster is never served.
func writeFileAtomic(target string, b []byte) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".migrate-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), target)
}
