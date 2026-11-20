package migrate

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strings"

	"ply/internal/metadata"
	"ply/internal/store"
	"ply/tools/plex-migrate/plex"
)

// Gap is one thing of Plex's that ply does not have: the op that would bring it
// over, why ply does not have it, and whether a run leaves it as it is (Keep: ply's
// own state is a person's choice or newer, or Plex's picture cannot be read).
type Gap struct {
	Op   Op
	Why  string
	Keep bool
}

// AuditReport is what an audit found: per op type how many were checked, the gaps,
// and the Plex files ply has no item for.
type AuditReport struct {
	Checked  map[OpType]int
	Gaps     []Gap
	Unjoined []string
}

// resumeSlack is how far ply's resume point may be from Plex's and still be the same.
const resumeSlack = 5 // seconds

// notMatched is the gap of an op whose title ply has not matched. The art of such
// a title comes with its match, so Render lists the title once, at the match, when
// it is listed there.
const notMatched = "not matched in ply"

// Audit checks, op by op, whether ply has what the plan would bring over (checkOp).
// The ops the plan itself skips are not gaps. st and src are only read.
func Audit(ctx context.Context, p *Plan, st *store.Store, src plex.Source, prog Progress) (*AuditReport, error) {
	r := &AuditReport{Checked: map[OpType]int{}, Unjoined: p.Unmatched}
	err := eachPending(ctx, p, st, src, prog, func(op *Op, g Gap) {
		r.Checked[op.Type]++
		if g.Why != "" {
			r.Gaps = append(r.Gaps, g)
		}
	})
	if err != nil {
		return nil, err
	}
	return r, nil
}

// SkipDone marks skipped the ops ply already has ("already in ply") and those a
// run is to leave alone (Gap.Keep, with its reason): a run again does only what is
// missing, and never undoes what was done in ply since.
func SkipDone(ctx context.Context, p *Plan, st *store.Store, src plex.Source, prog Progress) error {
	prog.say("Checking what ply already has…")
	return eachPending(ctx, p, st, src, prog, func(op *Op, g Gap) {
		switch {
		case g.Why == "":
			op.Skip, op.Reason = true, "already in ply"
		case g.Keep:
			op.Skip, op.Reason = true, g.Why
		}
	})
}

// eachPending runs checkOp on each op the plan does not skip, with a step each.
func eachPending(ctx context.Context, p *Plan, st *store.Store, src plex.Source, prog Progress, fn func(*Op, Gap)) error {
	total, done := p.Pending(), 0
	for i := range p.Ops {
		op := &p.Ops[i]
		if op.Skip {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		prog.step(done, total, "checked")
		done++
		g, err := checkOp(ctx, st, src, *op)
		if err != nil {
			return fmt.Errorf("%s %s: %w", op.Type, opDesc(*op), err)
		}
		fn(op, g)
	}
	return nil
}

// checkOp says whether ply has what op would bring over (Why ""), and if not why:
// each title matched to the title Plex's ids name, Plex's chosen pictures pinned in
// their slots, the watched flag, the resume point within resumeSlack.
func checkOp(ctx context.Context, st *store.Store, src plex.Source, op Op) (Gap, error) {
	g := Gap{Op: op}
	if op.Type == OpProgress || op.Type == OpWatched {
		var err error
		g.Why, g.Keep, err = watchGap(ctx, st, op)
		return g, err
	}
	t, state, err := matchOf(ctx, st, op)
	switch {
	case err != nil:
		return g, err
	case t.ID == 0 && state == store.MatchManual:
		g.Why, g.Keep = "left unmatched by hand in ply", true
		return g, nil
	case t.ID == 0:
		g.Why = notMatched
		return g, nil
	}
	titleID := t.ID
	var ref string
	switch op.Type {
	case OpMatchMovie, OpMatchShow:
		switch {
		case matchesRefs(t, op.Refs):
		case state == store.MatchManual:
			// The tool's own matches are by Plex's ids, so this one is a person's, made in ply.
			g.Why, g.Keep = "matched by hand in ply to another title: "+titleIDs(t), true
		default:
			g.Why = "matched to another title in ply: " + titleIDs(t)
		}
		return g, nil
	case OpPoster:
		ref = t.Poster
	case OpBackdrop:
		ref = t.Backdrop
	case OpSeasonPoster:
		seasons, err := st.Seasons(ctx, titleID)
		if err != nil {
			return g, err
		}
		i := slices.IndexFunc(seasons, func(s store.Season) bool { return s.Number == op.Season })
		if i < 0 {
			g.Why, g.Keep = "the matched title has no such season", true
			return g, nil
		}
		ref = seasons[i].Poster
	case OpEpisodeStill:
		ep, err := st.GetEpisode(ctx, titleID, op.Season, op.Episode)
		if errors.Is(err, store.ErrNotFound) {
			g.Why, g.Keep = "the matched title has no such episode", true
			return g, nil
		}
		if err != nil {
			return g, err
		}
		ref = ep.Still
	}
	if strings.HasPrefix(ref, store.PlexImagePrefix) {
		return g, nil
	}
	// Plex's picture may be one it cannot give (a bundle file gone, a web address).
	if _, err := src.Art(ctx, op.Plex, op.Slot); errors.Is(err, plex.ErrNoArt) {
		g.Why, g.Keep = "Plex's picture cannot be read", true
		return g, nil
	} else if err != nil {
		return g, err
	}
	g.Why = "ply shows another picture, not Plex's"
	return g, nil
}

// watchGap checks the watched flag or the resume point. One ply changed after
// Plex's last view, by a play in ply, is ply's to keep. A position of 0 is not a
// play: it is what marking a file watched leaves.
func watchGap(ctx context.Context, st *store.Store, op Op) (why string, keep bool, err error) {
	e, err := st.GetEntry(ctx, op.PlyID)
	if errors.Is(err, store.ErrNotFound) {
		return "the ply item is gone", true, nil
	}
	if err != nil {
		return "", false, err
	}
	pr := e.Progress
	switch {
	case op.Type == OpWatched && (pr == nil || !pr.Watched()):
		return "watched in Plex, not in ply", false, nil
	case op.Type == OpProgress && pr == nil:
		return "a resume point in Plex, none in ply", false, nil
	case op.Type == OpProgress && math.Abs(pr.PositionSec-op.PositionSec) > resumeSlack:
		if pr.PositionSec > 0 && pr.UpdatedAt/1e9 > op.Plex.Watch.LastViewed {
			return "the resume point differs: played in ply since", true, nil
		}
		return "the resume point differs", false, nil
	}
	return "", false, nil
}

// matchesRefs reports whether the title is one Plex's ids name.
func matchesRefs(t store.Title, refs []metadata.Ref) bool {
	for _, ref := range refs {
		if (ref.TMDBID > 0 && ref.TMDBID == t.TMDBID) || (ref.TVDBID > 0 && ref.TVDBID == t.TVDBID) ||
			(ref.IMDbID != "" && ref.IMDbID == t.IMDbID) {
			return true
		}
	}
	return false
}

// subject names the ply film or show an op is about, the same for its match and its art.
func subject(op Op) string {
	if op.PlyShow != "" {
		return "show " + op.PlyShow
	}
	return fmt.Sprint("item ", op.PlyID)
}

func titleIDs(t store.Title) string {
	ids := []string{fmt.Sprintf("%q", t.Title)}
	if t.TMDBID > 0 {
		ids = append(ids, fmt.Sprintf("tmdb %d", t.TMDBID))
	}
	if t.TVDBID > 0 {
		ids = append(ids, fmt.Sprintf("tvdb %d", t.TVDBID))
	}
	return strings.Join(ids, ", ")
}

// Render lists the counts, then every gap, grouped by op type and reason, and the
// Plex files ply has no item for. "missing" are the gaps a run brings over; "kept"
// those it leaves as ply has them.
func (r *AuditReport) Render() string {
	var b strings.Builder
	missing, kept := map[OpType]int{}, map[OpType]int{}
	byWhy := map[OpType]map[string][]string{}
	waiting := map[OpType]int{} // art gaps of titles listed as not matched
	unmatched := map[string]bool{}
	for _, g := range r.Gaps {
		if isMatch(g.Op.Type) && g.Why == notMatched {
			unmatched[subject(g.Op)] = true
		}
	}
	for _, g := range r.Gaps {
		if g.Keep {
			kept[g.Op.Type]++
		} else {
			missing[g.Op.Type]++
		}
		if isArt(g.Op.Type) && g.Why == notMatched && unmatched[subject(g.Op)] {
			waiting[g.Op.Type]++
			continue
		}
		if byWhy[g.Op.Type] == nil {
			byWhy[g.Op.Type] = map[string][]string{}
		}
		byWhy[g.Op.Type][g.Why] = append(byWhy[g.Op.Type][g.Why], opDesc(g.Op))
	}
	fmt.Fprintf(&b, "Plex files with no item in ply: %d\n", len(r.Unjoined))
	b.WriteString("                 checked  missing     kept\n")
	for _, t := range opOrder {
		if n := r.Checked[t]; n > 0 {
			fmt.Fprintf(&b, "  %-14s %7d  %7d  %7d\n", t, n, missing[t], kept[t])
		}
	}
	for _, t := range opOrder {
		if n := waiting[t]; n > 0 {
			fmt.Fprintf(&b, "\n%s, %s (%d): of titles listed above, comes over with their match\n", t, notMatched, n)
		}
		for _, why := range slices.Sorted(maps.Keys(byWhy[t])) {
			titles := byWhy[t][why]
			fmt.Fprintf(&b, "\n%s, %s (%d):\n", t, why, len(titles))
			for _, s := range titles {
				fmt.Fprintf(&b, "  %s\n", s)
			}
		}
	}
	if len(r.Unjoined) > 0 {
		fmt.Fprintf(&b, "\nPlex files with no item in ply (%d):\n", len(r.Unjoined))
		for _, f := range r.Unjoined {
			fmt.Fprintf(&b, "  %s\n", f)
		}
	}
	return b.String()
}

// OpenPlySnapshot opens a copy of <dataDir>/ply.db and reads its items, for
// reading: what is done to the copy never reaches ply's own, and the items and
// the store are of the same moment. The caller calls done.
func OpenPlySnapshot(ctx context.Context, dataDir string) (st *store.Store, items []PlyItem, done func(), err error) {
	dst, cleanup, err := plex.SnapshotDB(filepath.Join(dataDir, "ply.db"))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("copy ply database: %w", err)
	}
	if st, err = store.Open(dst); err != nil {
		cleanup()
		return nil, nil, nil, fmt.Errorf("open the copy of ply's database: %w", err)
	}
	done = func() { st.Close(); cleanup() }
	if items, err = readPlyItems(ctx, dst); err != nil {
		done()
		return nil, nil, nil, err
	}
	return st, items, done, nil
}
