package main

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"ply/internal/library"
	"ply/internal/store"
)

// rereadPrefix starts the settings that remember a folder whose items are to be read
// again as the type it was given says (Scanner.Reread). A folder given a type on the
// command line for the first time is known to be one only until it is saved, so the
// note is made before it is saved and forgotten once the items are read: a start that
// ends in between finds the note at the next one.
const rereadPrefix = "m7.reread."

// prepareFolders is what the start does with the library folders before the scanner
// gets them: it takes the types the saved folders have now (before), notes the folders
// a flag types for the first time as to be read again, and only then saves the flag
// folders (startupRoots). The order is the point: once a folder is saved it is no longer
// new, so the note has to exist by then.
func prepareFolders(ctx context.Context, st *store.Store, flags []library.Root, log *slog.Logger) (roots []library.Root, before map[string]string, err error) {
	if before, err = storedKinds(ctx, st); err != nil {
		return nil, nil, err
	}
	if err = markRereads(ctx, st, firstTyped(flags, before)); err != nil {
		return nil, nil, err
	}
	roots, err = startupRoots(ctx, st, flags, log)
	return roots, before, err
}

// markRereads notes the folders to read again. Call it before the folders are saved.
func markRereads(ctx context.Context, st *store.Store, paths []string) error {
	for _, p := range paths {
		if err := st.SetSetting(ctx, rereadPrefix+p, "1"); err != nil {
			return fmt.Errorf("noting that %s is to be read again: %w", p, err)
		}
	}
	return nil
}

// pendingRereads are the folders that were noted and not yet read again, sorted.
func pendingRereads(ctx context.Context, st *store.Store) ([]string, error) {
	noted, err := st.SettingsWithPrefix(ctx, rereadPrefix)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(noted))
	for k := range noted {
		paths = append(paths, strings.TrimPrefix(k, rereadPrefix))
	}
	slices.Sort(paths)
	return paths, nil
}

// rereadPending has the scanner read the noted folders again, in the background, and
// forgets each one once it has been looked at. One whose reading failed stays noted for
// the next start. Call it after the scanner has its roots.
func rereadPending(ctx context.Context, st *store.Store, scanner *library.Scanner, log *slog.Logger) {
	paths, err := pendingRereads(ctx, st)
	if err != nil {
		log.Warn("reading the folders to read again", "err", err)
		return
	}
	if len(paths) == 0 {
		return
	}
	scanner.Reread(paths, forgetReread(ctx, st, log))
}

// forgetReread is what is done with a folder the scanner has looked at: the note goes
// when the folder was read, and stays when it could not be, for the next start.
func forgetReread(ctx context.Context, st *store.Store, log *slog.Logger) func(root string, err error) {
	return func(root string, err error) {
		if err != nil {
			return
		}
		if err := st.DeleteSetting(ctx, rereadPrefix+root); err != nil && ctx.Err() == nil {
			log.Warn("forgetting a folder that was read again", "folder", root, "err", err)
		}
	}
}

// The keys of the passes that read every typed folder again once, for a milestone that
// changes how a name is read: each says that the folders were read again for it, so a
// database that made the pass is not noted again. M13: an earlier version took a trailer
// for a film (or an episode) (docs/M13-TRAILERS.md, "Data"). M14: an episode-0 extra, or
// a scene-style extra taken for a version of its film (docs/M14-EXTRAS.md, "Data").
const (
	trailersRereadKey = "m13.trailers"
	extrasRereadKey   = "m14.extras"
)

// markRereadsOnce notes, once, under key, every typed folder as to be read again
// (rereadPending does it). Call it before rereadPending.
func markRereadsOnce(ctx context.Context, st *store.Store, roots []library.Root, key string) error {
	if _, done, err := st.GetSetting(ctx, key); err != nil || done {
		return err
	}
	var typed []string
	for _, r := range roots {
		if library.ValidKind(r.Kind) {
			typed = append(typed, r.Path)
		}
	}
	if err := markRereads(ctx, st, typed); err != nil {
		return err
	}
	return st.SetSetting(ctx, key, "1")
}

// markStartupRereads asks, once per milestone, for the typed folders to be read again:
// the start's half of the reread, after the scanner has its roots and before
// rereadPending reads them. A failure to note a pass is logged and does not stop the
// others: the next start retries it.
func markStartupRereads(ctx context.Context, st *store.Store, roots []library.Root, log *slog.Logger) {
	if err := markRereadsOnce(ctx, st, roots, trailersRereadKey); err != nil { // once: trailers taken for films
		log.Warn("noting the folders to read again for trailers", "err", err)
	}
	if err := markRereadsOnce(ctx, st, roots, extrasRereadKey); err != nil { // once: extras taken for episodes or versions
		log.Warn("noting the folders to read again for extras", "err", err)
	}
}
