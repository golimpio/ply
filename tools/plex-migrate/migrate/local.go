package migrate

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"ply/internal/config"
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
// running ply server is needed. An ffprobe that does not run stops it before
// anything is changed: every file would fail to probe. prog gets a line per
// folder, the scan's steps (folders read, then files probed) and a summary.
func SetupLocalLibrary(ctx context.Context, dataDir string, src plex.Source, pm PathMap, ffprobeBin string, log *slog.Logger, prog Progress) (*store.Store, []PlyItem, error) {
	if err := probe.CheckPrograms(ctx, probe.FFprobeProgram(ffprobeBin)); err != nil {
		return nil, nil, err
	}
	prober := probe.FFprobe{Bin: ffprobeBin}
	st, err := store.Open(filepath.Join(dataDir, "ply.db"))
	if err != nil {
		return nil, nil, fmt.Errorf("open ply database: %w", err)
	}
	libs, err := src.Libraries(ctx)
	if err != nil {
		st.Close()
		return nil, nil, err
	}
	prog.say("Adding Plex's library folders to ply:")
	var roots []library.Root
	for _, lib := range libs {
		kind := FolderKind(lib)
		for _, p := range lib.Paths {
			mapped := pm.Map(p)
			_, err := st.AddFolder(ctx, mapped, kind, false)
			switch {
			case errors.Is(err, store.ErrFolderExists):
				prog.say("  already in ply  [%s] %s", kind, mapped)
			case err != nil:
				prog.say("  NOT ADDED       [%s] %s: %v", kind, mapped, err)
				continue
			default:
				prog.say("  added           [%s] %s", kind, mapped)
			}
			roots = append(roots, library.Root{Path: mapped, Kind: kind})
		}
	}
	if len(roots) == 0 {
		st.Close()
		return nil, nil, fmt.Errorf("no Plex library folders to add (check the Plex libraries and -path-map)")
	}
	scanner := library.NewScanner(ctx, st, prober, rootPathsOf(roots), log)
	scanner.SetSettle(0) // a migration indexes every file, however recently changed
	scanner.SetRoots(roots)
	dirs := 0
	scanner.SetPace(func(_ context.Context, done, total int) error {
		if total == 0 { // a walk: another PacePerDirs directories read
			dirs += library.PacePerDirs
			prog.step(dirs, 0, "folders read")
		} else {
			prog.step(done, total, "files probed")
		}
		return nil
	})
	prog.say("Scanning the media (this can take a while)…")
	if err := scanner.Scan(ctx); err != nil {
		st.Close()
		return nil, nil, fmt.Errorf("scan media: %w", err)
	}
	items, err := ReadPlyItems(ctx, dataDir)
	if err != nil {
		st.Close()
		return nil, nil, err
	}
	prog.say("Scanned: %d files in ply's library.", len(items))
	return st, items, nil
}

// FolderKind is the type a ply folder gets for a Plex library's folders.
func FolderKind(lib plex.Library) string {
	if lib.Kind == plex.Show {
		return library.KindShows
	}
	return library.KindMovies
}

func rootPathsOf(roots []library.Root) []string {
	paths := make([]string, len(roots))
	for i, r := range roots {
		paths[i] = r.Path
	}
	return paths
}

// LocalTarget applies the migration directly to a ply store, in process. Art goes
// into ply's data folder (<data>/images/plex) and is pinned in its title's slot;
// matches use ply's metadata worker (skipped when no key is set); watch state goes
// to the progress table.
type LocalTarget struct {
	store  *store.Store
	worker *metadata.Worker
	images string // <data>/images
}

// NewLocalTarget builds the in-process applier over the open store of the ply data
// directory dataDir. The keys are ply's (localSettings); without them, matching is
// skipped, and so is the artwork of the titles that are not matched (watch state
// still migrates).
func NewLocalTarget(st *store.Store, dataDir string, log *slog.Logger) *LocalTarget {
	return &LocalTarget{
		store:  st,
		worker: metadata.NewWorker(metadata.WorkerOptions{Store: st, Source: localSettings(st, log), Logger: log}),
		images: filepath.Join(dataDir, "images"),
	}
}

// localSettings finds the TMDB and TVDB keys where ply does: PLY_TMDB_KEY,
// PLY_TVDB_KEY and PLY_TVDB_PIN (their values), then ply's settings table, then
// the keys built into the binary.
func localSettings(st *store.Store, log *slog.Logger) *metadata.Settings {
	env := func(name string) string { return strings.TrimSpace(os.Getenv(name)) }
	return metadata.NewSettings(metadata.SettingsOptions{
		Store: st, KeyEnv: env(config.TMDBKeyEnv), KeyDefault: metadata.DefaultKey,
		TVDBKeyEnv: env(config.TVDBKeyEnv), TVDBKeyDefault: metadata.DefaultTVDBKey, TVDBPINEnv: env(config.TVDBPINEnv),
		Language: config.DefaultMetadataLang, Logger: log,
	})
}

// matchSkip is why a match is skipped, not failed: lookups are off, a provider
// is not set up, or the provider has no such title. The artwork of a title not
// matched waits for a later run; watch state still moves. "" for any other error.
func matchSkip(err error) skipped {
	switch {
	case errors.Is(err, metadata.ErrLookupsOff):
		return "not matched: metadata lookups are off"
	case errors.Is(err, metadata.ErrNoTMDB):
		return "not matched: no TMDB key (ply settings or PLY_TMDB_KEY)"
	case errors.Is(err, metadata.ErrNoTVDB):
		return "not matched: no TVDB key (ply settings or PLY_TVDB_KEY)"
	case errors.Is(err, metadata.ErrNoSuchTitle):
		return "not matched: the provider does not know its id"
	}
	return ""
}

func skipMatchErr(err error) bool { return matchSkip(err) != "" }

// skippedMatch turns a match error that is a skip into one Apply counts as such.
func skippedMatch(err error) error {
	if s := matchSkip(err); s != "" {
		return s
	}
	return err
}

func (t *LocalTarget) MatchMovie(ctx context.Context, id int64, refs []metadata.Ref) error {
	return skippedMatch(matchFirst(refs, func(ref metadata.Ref) error { return t.worker.MatchMovie(ctx, id, ref) }, skipMatchErr))
}

func (t *LocalTarget) MatchShow(ctx context.Context, show string, refs []metadata.Ref) error {
	return skippedMatch(matchFirst(refs, func(ref metadata.Ref) error { return t.worker.MatchShow(ctx, show, ref) }, skipMatchErr))
}

func (t *LocalTarget) SetProgress(ctx context.Context, id int64, positionSec, durationSec float64) error {
	_, err := t.store.SetProgress(ctx, id, positionSec, durationSec)
	return err
}

func (t *LocalTarget) SetWatched(ctx context.Context, id int64, watched bool) error {
	_, err := t.store.SetItemWatched(ctx, id, watched)
	return err
}

// Art copies the image Plex selected for op's slot into ply's data folder and pins
// it in the title's, season's or episode's slot, over the provider's: a refresh
// keeps it, and nothing is written next to the media. The slot is the matched
// title's, so an op whose title is not matched yet is skipped (a run once ply has
// matched it does it).
func (t *LocalTarget) Art(ctx context.Context, op Op, src plex.Source) error {
	titleID, err := t.titleOf(ctx, op)
	if err != nil {
		return err
	}
	if titleID == 0 {
		return skipped("not matched in ply yet")
	}
	b, err := src.Art(ctx, op.Plex, op.Slot)
	if errors.Is(err, plex.ErrNoArt) {
		return skipped("no image in Plex")
	}
	if err != nil {
		return err
	}
	ref, err := metadata.ImportPlexImage(t.images, b)
	if err != nil {
		return err
	}
	switch op.Type {
	case OpPoster:
		err = t.store.PinTitleArt(ctx, titleID, "poster", ref)
	case OpBackdrop:
		err = t.store.PinTitleArt(ctx, titleID, "backdrop", ref)
	case OpSeasonPoster:
		err = t.store.PinSeasonPoster(ctx, titleID, op.Season, ref)
	case OpEpisodeStill:
		err = t.store.PinEpisodeStill(ctx, titleID, op.Season, op.Episode, ref)
	}
	if errors.Is(err, store.ErrNotFound) {
		return skipped("the matched title has no such season or episode")
	}
	return err
}

// titleOf returns the ply title an art op's slot belongs to: the film's, or the
// show's; 0 when it is not matched.
func (t *LocalTarget) titleOf(ctx context.Context, op Op) (int64, error) {
	if op.PlyShow == "" {
		e, err := t.store.GetEntry(ctx, op.PlyID)
		if errors.Is(err, store.ErrNotFound) {
			return 0, nil
		}
		return e.TitleID, err
	}
	sm, err := t.store.GetSeriesMatch(ctx, op.PlyShow)
	if errors.Is(err, store.ErrNotFound) {
		return 0, nil
	}
	return sm.TitleID, err
}

// Close stops the metadata worker's background work.
func (t *LocalTarget) Close() {
	if t.worker != nil {
		t.worker.Close()
	}
}
