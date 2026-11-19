package migrate

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"ply/internal/library"
	"ply/internal/metadata"
	"ply/internal/probe"
	"ply/internal/store"
	"ply/tools/plex-migrate/plex"
)

// SetupLocalLibrary opens (or creates) the ply database at dataDir, adds the
// Plex library folders (mapped through pm) and scans them with ply's own
// scanner, so the items exist for the path join. It returns the open store and
// the indexed items; the caller closes the store. ffprobeBin names ffprobe
// ("" → "ffprobe" on PATH). This is what makes the tool self-contained: no
// running ply server is needed.
func SetupLocalLibrary(ctx context.Context, dataDir string, src plex.Source, pm PathMap, ffprobeBin string, log *slog.Logger) (*store.Store, []PlyItem, error) {
	st, err := store.Open(filepath.Join(dataDir, "ply.db"))
	if err != nil {
		return nil, nil, fmt.Errorf("open ply database: %w", err)
	}
	libs, err := src.Libraries(ctx)
	if err != nil {
		st.Close()
		return nil, nil, err
	}
	var roots []library.Root
	for _, lib := range libs {
		kind := library.KindMovies
		if lib.Kind == plex.Show {
			kind = library.KindShows
		}
		for _, p := range lib.Paths {
			mapped := pm.Map(p)
			if _, err := st.AddFolder(ctx, mapped, kind, false); err != nil && !errors.Is(err, store.ErrFolderExists) {
				if log != nil {
					log.Warn("could not add library folder", "path", mapped, "err", err)
				}
				continue
			}
			roots = append(roots, library.Root{Path: mapped, Kind: kind})
		}
	}
	if len(roots) == 0 {
		st.Close()
		return nil, nil, fmt.Errorf("no Plex library folders to add (check the Plex libraries and -path-map)")
	}
	scanner := library.NewScanner(ctx, st, probe.FFprobe{Bin: ffprobeBin}, rootPathsOf(roots), log)
	scanner.SetSettle(0) // a migration indexes every file, however recently changed
	scanner.SetRoots(roots)
	if err := scanner.Scan(ctx); err != nil {
		st.Close()
		return nil, nil, fmt.Errorf("scan media: %w", err)
	}
	items, err := ReadPlyItems(ctx, dataDir)
	if err != nil {
		st.Close()
		return nil, nil, err
	}
	return st, items, nil
}

func rootPathsOf(roots []library.Root) []string {
	paths := make([]string, len(roots))
	for i, r := range roots {
		paths[i] = r.Path
	}
	return paths
}

// LocalTarget applies the migration directly to a ply store, in process. Art
// writes the sidecar and records it so ply serves it at once (no rescan needed);
// matches use ply's metadata worker (skipped when no TMDB key is set); watch
// state goes to the progress table.
type LocalTarget struct {
	store  *store.Store
	worker *metadata.Worker
}

// NewLocalTarget builds the in-process applier over an open store. The TMDB key
// is read from the ply settings table or PLY_TMDB_KEY; without it, matching is
// skipped (artwork and watch state still migrate).
func NewLocalTarget(st *store.Store, log *slog.Logger) *LocalTarget {
	settings := metadata.NewSettings(metadata.SettingsOptions{
		Store: st, KeyEnv: "PLY_TMDB_KEY", TVDBKeyEnv: "PLY_TVDB_KEY", TVDBPINEnv: "PLY_TVDB_PIN",
		Language: "en-US", Logger: log,
	})
	return &LocalTarget{
		store:  st,
		worker: metadata.NewWorker(metadata.WorkerOptions{Store: st, Source: settings, Logger: log}),
	}
}

// Matching is skipped, not failed, when lookups are off, a provider is not set
// up, or the provider has no such title: the artwork and watch state still move.
func skipMatchErr(err error) bool {
	return errors.Is(err, metadata.ErrLookupsOff) || errors.Is(err, metadata.ErrNoTMDB) ||
		errors.Is(err, metadata.ErrNoTVDB) || errors.Is(err, metadata.ErrNoSuchTitle)
}

func (t *LocalTarget) MatchMovie(ctx context.Context, id int64, tmdb int64, imdb string) error {
	if tmdb == 0 && imdb == "" {
		return nil
	}
	err := t.worker.MatchMovie(ctx, id, metadata.Ref{TMDBID: tmdb, IMDbID: imdb})
	if skipMatchErr(err) {
		return nil
	}
	return err
}

func (t *LocalTarget) MatchShow(ctx context.Context, show string, tmdb int64, imdb string) error {
	if tmdb == 0 && imdb == "" {
		return nil
	}
	err := t.worker.MatchShow(ctx, show, metadata.Ref{TMDBID: tmdb, IMDbID: imdb})
	if skipMatchErr(err) {
		return nil
	}
	return err
}

func (t *LocalTarget) SetProgress(ctx context.Context, id int64, positionSec, durationSec float64) error {
	_, err := t.store.SetProgress(ctx, id, positionSec, durationSec)
	return err
}

func (t *LocalTarget) SetWatched(ctx context.Context, id int64, watched bool) error {
	_, err := t.store.SetItemWatched(ctx, id, watched)
	return err
}

// Art writes the sidecar, then records it in the store so ply serves it without
// waiting for a rescan. A show/season whose title is not matched yet is left for
// the scanner to pick up (the file is written regardless).
func (t *LocalTarget) Art(ctx context.Context, op Op, src plex.Source, force bool) error {
	if err := writeSidecar(ctx, op, src, force); err != nil {
		return err
	}
	if _, err := os.Stat(op.Target); err != nil {
		return nil // nothing was written (no image in Plex)
	}
	var err error
	switch op.Type {
	case OpPoster:
		if op.Plex.Kind == plex.Movie {
			err = t.store.SetItemArt(ctx, op.PlyID, store.Art{Poster: op.Target})
		} else {
			err = t.store.SetSeriesArt(ctx, op.PlyShow, store.Art{Poster: op.Target})
		}
	case OpBackdrop:
		err = t.store.SetItemArt(ctx, op.PlyID, store.Art{Backdrop: op.Target})
	case OpEpisodeStill:
		err = t.store.SetItemArt(ctx, op.PlyID, store.Art{Thumb: op.Target})
	case OpSeasonPoster:
		var sm store.SeriesMatch
		sm, err = t.store.GetSeriesMatch(ctx, op.PlyShow)
		if err == nil {
			err = t.store.SetSeasonArt(ctx, sm.TitleID, op.Plex.Season, op.Target)
		}
	}
	if errors.Is(err, store.ErrNotFound) {
		return nil // not matched yet; the sidecar is there for the next scan
	}
	return err
}

// Close stops the metadata worker's background work.
func (t *LocalTarget) Close() {
	if t.worker != nil {
		t.worker.Close()
	}
}
