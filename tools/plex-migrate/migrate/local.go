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

// LocalOptions sets up SetupLocalLibrary.
type LocalOptions struct {
	DataDir string  // ply's data directory: its ply.db is opened or created
	FFprobe string  // the ffprobe binary ("" → "ffprobe" on PATH)
	PathMap PathMap // Plex paths → ply paths
	NoMatch bool    // the titles are not to be matched: no key is needed
	Log     *slog.Logger
	Prog    Progress // a line per folder, the scan's steps (folders read, then files probed), a summary
}

// SetupLocalLibrary opens (or creates) the ply database, adds the Plex library
// folders and scans them with ply's own scanner, so the items exist for the path
// join. It returns the open store and the indexed items; the caller closes the
// store. This is what makes the tool self-contained: no running ply server is
// needed. What the migration needs from outside is checked before any folder is
// added: an ffprobe that runs (every file would fail to probe), and, unless
// NoMatch, the TMDB and TVDB keys the matches need (CheckKeys).
func SetupLocalLibrary(ctx context.Context, src plex.Source, o LocalOptions) (*store.Store, []PlyItem, error) {
	if err := probe.CheckPrograms(ctx, probe.FFprobeProgram(o.FFprobe)); err != nil {
		return nil, nil, err
	}
	prog, pm := o.Prog, o.PathMap
	prober := probe.FFprobe{Bin: o.FFprobe}
	st, err := store.Open(filepath.Join(o.DataDir, "ply.db"))
	if err != nil {
		return nil, nil, fmt.Errorf("open ply database: %w", err)
	}
	libs, err := src.Libraries(ctx)
	if err == nil && !o.NoMatch {
		prog.say("Checking the TMDB and TVDB keys…")
		var items []plex.Item
		if items, err = src.Items(ctx); err == nil {
			err = CheckKeys(ctx, localSettings(st, o.Log), items)
		}
	}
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
	scanner := library.NewScanner(ctx, st, prober, rootPathsOf(roots), o.Log)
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
	items, err := ReadPlyItems(ctx, o.DataDir)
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
// directory dataDir. The keys are ply's (localSettings), checked by SetupLocalLibrary
// before anything is done.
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
	titleID, err := titleOf(ctx, t.store, op)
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

// titleOf returns the ply title an op is about: the film's, or the show's (for a
// show, season or episode); 0 when it is not matched.
func titleOf(ctx context.Context, st *store.Store, op Op) (int64, error) {
	t, _, err := matchOf(ctx, st, op)
	return t.ID, err
}

// matchOf returns the title op's item or show is matched to, and the state of the
// match (store.MatchManual for a person's choice). The title is the zero Title when
// there is none, or when it is of local files alone (no TMDB or TVDB id,
// metadata.HasRemote): ply keeps such a title, named from the file or its NFO
// (which may give an IMDb id), for an item it could not match, and a match links
// the item to another title.
func matchOf(ctx context.Context, st *store.Store, op Op) (t store.Title, state string, err error) {
	var titleID int64
	if op.PlyShow == "" {
		e, err := st.GetEntry(ctx, op.PlyID)
		if errors.Is(err, store.ErrNotFound) {
			return t, "", nil
		}
		if err != nil {
			return t, "", err
		}
		titleID, state = e.TitleID, e.MatchState
	} else {
		sm, err := st.GetSeriesMatch(ctx, op.PlyShow)
		if errors.Is(err, store.ErrNotFound) {
			return t, "", nil
		}
		if err != nil {
			return t, "", err
		}
		titleID, state = sm.TitleID, sm.State
	}
	if titleID == 0 {
		return t, state, nil
	}
	if t, err = st.GetTitle(ctx, titleID); err != nil {
		return store.Title{}, state, err
	}
	if !metadata.HasRemote(t) {
		return store.Title{}, state, nil
	}
	return t, state, nil
}

// Close stops the metadata worker's background work.
func (t *LocalTarget) Close() {
	if t.worker != nil {
		t.worker.Close()
	}
}
