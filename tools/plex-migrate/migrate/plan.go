package migrate

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/text/unicode/norm"

	"ply/internal/metadata"
	"ply/internal/store"
	"ply/tools/plex-migrate/plex"
)

// PathMap rewrites Plex file paths to the paths ply sees (a different mount
// prefix, e.g. Plex "/volume1/Movies" → ply "/Volumes/NAS/Movies"). Rules are
// "old=new"; the longest matching prefix wins.
type PathMap struct{ rules []pathRule }

type pathRule struct{ from, to string }

func ParsePathMap(specs []string) (PathMap, error) {
	var m PathMap
	for _, s := range specs {
		from, to, ok := strings.Cut(s, "=")
		if !ok || from == "" {
			return m, fmt.Errorf("path map %q: want old=new", s)
		}
		m.rules = append(m.rules, pathRule{filepath.Clean(from), filepath.Clean(to)})
	}
	sort.Slice(m.rules, func(i, j int) bool { return len(m.rules[i].from) > len(m.rules[j].from) })
	return m, nil
}

func (m PathMap) Map(p string) string {
	clean := filepath.Clean(p)
	for _, r := range m.rules {
		if clean == r.from || strings.HasPrefix(clean, r.from+string(filepath.Separator)) {
			return filepath.Join(r.to, strings.TrimPrefix(clean, r.from))
		}
	}
	return clean
}

// normPath is the join key: NFC-normalised and cleaned, so a macOS NFD path on
// one side matches the NFC path on the other. The original path is kept for
// looking for sidecars at the real on-disk location.
func normPath(p string) string { return norm.NFC.String(filepath.Clean(p)) }

type OpType string

// opOrder is the order reports list the op types in.
var opOrder = []OpType{OpMatchMovie, OpMatchShow, OpPoster, OpBackdrop, OpSeasonPoster, OpEpisodeStill, OpProgress, OpWatched}

const (
	OpMatchMovie   OpType = "match-movie"
	OpMatchShow    OpType = "match-show"
	OpPoster       OpType = "poster"
	OpBackdrop     OpType = "backdrop"
	OpSeasonPoster OpType = "season-poster"
	OpEpisodeStill OpType = "episode-still"
	OpProgress     OpType = "progress"
	OpWatched      OpType = "watched"
)

// Op is one planned migration step. Skip marks one apply leaves alone (no image
// in Plex, a sidecar that ply shows anyway), with the Reason.
type Op struct {
	Type    OpType
	Plex    plex.Item
	Slot    string // art ops: Plex's "poster" | "art" (backdrop)
	PlyID   int64  // the ply item: a film, an episode
	PlyShow string // the ply show, for a show's, season's or episode's art
	// Season and Episode are the slot of a season poster or an episode still, as ply
	// numbers it.
	Season, Episode int
	PositionSec     float64
	DurationSec     float64
	Watched         bool
	Refs            []metadata.Ref // match ops: the ids to try, in order (matchRefs)
	Skip            bool
	Reason          string
}

type Stats struct {
	PlexMovies, PlexShows, PlexSeasons, PlexEpisodes int
	JoinedMovies, JoinedEpisodes                     int
}

type Plan struct {
	Ops       []Op
	Stats     Stats
	Unmatched []string // Plex files with no ply item at the (mapped) path
}

// BuildPlan joins the Plex library to ply by path and lists what would move. It
// reads each title's folder (for sidecar art), which takes a while on a network
// share: prog gets a step per title.
func BuildPlan(ctx context.Context, src plex.Source, plyItems []PlyItem, pm PathMap, prog Progress) (*Plan, error) {
	prog.say("Comparing Plex's library with ply's…")
	plexItems, err := src.Items(ctx)
	if err != nil {
		return nil, err
	}
	titles, compared := 0, 0
	for _, it := range plexItems {
		if it.Kind == plex.Movie || it.Kind == plex.Show {
			titles++
		}
	}
	compare := func() {
		prog.step(compared, titles, "titles compared")
		compared++
	}
	byPath := make(map[string]PlyItem, len(plyItems))
	for _, it := range plyItems {
		byPath[normPath(it.Path)] = it
	}
	join := func(files []string) []PlyItem {
		var out []PlyItem
		for _, f := range files {
			if it, ok := byPath[normPath(pm.Map(f))]; ok {
				out = append(out, it)
			}
		}
		return out
	}

	p := &Plan{}
	var episodes, seasons []plex.Item
	for _, it := range plexItems {
		switch it.Kind {
		case plex.Movie:
			compare()
			p.buildMovie(it, join)
		case plex.Show:
			// handled after episodes/seasons are collected
		case plex.Season:
			p.Stats.PlexSeasons++
			seasons = append(seasons, it)
		case plex.Episode:
			p.Stats.PlexEpisodes++
			episodes = append(episodes, it)
		}
	}
	for _, show := range plexItems {
		if show.Kind == plex.Show {
			compare()
			p.Stats.PlexShows++
			p.buildShow(show, episodes, seasons, join)
		}
	}
	return p, nil
}

// artOp plans copying the image Plex selected for op's slot into ply. A slot with
// sidecar artwork next to the media is skipped: ply shows the sidecar over any
// other picture, so the copy would never be seen.
func (p *Plan) artOp(op Op, sidecar bool) {
	switch {
	case op.Slot == "poster" && op.Plex.PosterURL == "":
		op.Skip, op.Reason = true, "no poster in Plex"
	case op.Slot == "art" && op.Plex.ArtURL == "":
		op.Skip, op.Reason = true, "no backdrop in Plex"
	case sidecar:
		op.Skip, op.Reason = true, "a sidecar is there (ply shows it)"
	}
	p.Ops = append(p.Ops, op)
}

func isArt(t OpType) bool {
	return t == OpPoster || t == OpBackdrop || t == OpSeasonPoster || t == OpEpisodeStill
}

func isMatch(t OpType) bool { return t == OpMatchMovie || t == OpMatchShow }

// SkipArt marks the art ops skipped, for why (the API mode cannot write ply's data
// folder).
func (p *Plan) SkipArt(why string) { p.skip(isArt, why) }

// SkipMatches marks the match ops skipped, for why (-no-match).
func (p *Plan) SkipMatches(why string) { p.skip(isMatch, why) }

func (p *Plan) skip(of func(OpType) bool, why string) {
	for i := range p.Ops {
		if op := &p.Ops[i]; of(op.Type) && !op.Skip {
			op.Skip, op.Reason = true, why
		}
	}
}

func (p *Plan) buildMovie(it plex.Item, join func([]string) []PlyItem) {
	p.Stats.PlexMovies++
	joined := join(it.Files)
	if len(joined) == 0 {
		p.Unmatched = append(p.Unmatched, it.Files...)
		return
	}
	p.Stats.JoinedMovies++
	first := joined[0]
	if refs := matchRefs(it.IDs, false); len(refs) > 0 {
		p.Ops = append(p.Ops, Op{Type: OpMatchMovie, Plex: it, PlyID: first.ID, Refs: refs})
	}
	// The art is the title's: one poster and one backdrop, whatever its versions.
	p.artOp(Op{Type: OpPoster, Plex: it, Slot: "poster", PlyID: first.ID}, hasMoviePoster(first.Path))
	p.artOp(Op{Type: OpBackdrop, Plex: it, Slot: "art", PlyID: first.ID}, hasMovieBackdrop(first.Path))
	p.watchOps(first, it)
}

func (p *Plan) buildShow(show plex.Item, episodes, seasons []plex.Item, join func([]string) []PlyItem) {
	// A representative joined episode gives the ply show name and folder.
	var rep *PlyItem
	var showFolder string
	for _, ep := range episodes {
		if ep.Show != show.Title {
			continue
		}
		if joined := join(ep.Files); len(joined) > 0 {
			rep = &joined[0]
			showFolder = showFolderOf(rep.Path)
			break
		}
	}
	if refs := matchRefs(show.IDs, true); rep != nil && len(refs) > 0 {
		p.Ops = append(p.Ops, Op{Type: OpMatchShow, Plex: show, PlyShow: rep.Show, Refs: refs})
	}
	if rep != nil {
		p.artOp(Op{Type: OpPoster, Plex: show, Slot: "poster", PlyShow: rep.Show}, hasShowPoster(showFolder))
		p.artOp(Op{Type: OpBackdrop, Plex: show, Slot: "art", PlyShow: rep.Show}, hasShowBackdrop(showFolder))
	}
	for _, se := range seasons {
		if se.Show != show.Title || rep == nil {
			continue
		}
		p.artOp(Op{Type: OpSeasonPoster, Plex: se, Slot: "poster", PlyShow: rep.Show, Season: se.Season},
			hasSeasonPoster(showFolder, se.Season))
	}
	for _, ep := range episodes {
		if ep.Show != show.Title {
			continue
		}
		joined := join(ep.Files)
		if len(joined) == 0 {
			p.Unmatched = append(p.Unmatched, ep.Files...)
			continue
		}
		p.Stats.JoinedEpisodes++
		ply := joined[0]
		p.artOp(Op{Type: OpEpisodeStill, Plex: ep, Slot: "poster", PlyID: ply.ID, PlyShow: ply.Show,
			Season: ply.Season, Episode: ply.Episode}, hasEpisodeStill(ply.Path))
		p.watchOps(ply, ep)
	}
}

// watchOps plans the watched flag, then the resume point: marking a file watched
// sets its position to 0, and a position set after it stays with the watched mark
// (a second viewing under way, as Plex has it). A resume point before
// store.NotStartedSec of a file not watched is one ply keeps no row for.
func (p *Plan) watchOps(ply PlyItem, it plex.Item) {
	watched := it.Watch.ViewCount > 0
	if watched {
		p.Ops = append(p.Ops, Op{Type: OpWatched, Plex: it, PlyID: ply.ID, Watched: true})
	}
	if it.Watch.OffsetMS > 0 {
		op := Op{Type: OpProgress, Plex: it, PlyID: ply.ID,
			PositionSec: float64(it.Watch.OffsetMS) / 1000, DurationSec: ply.DurationSec}
		if op.PositionSec < store.NotStartedSec && !watched {
			op.Skip, op.Reason = true, fmt.Sprintf("under %d s: ply keeps no resume point that early", store.NotStartedSec)
		}
		p.Ops = append(p.Ops, op)
	}
}

// Pending is how many ops are not skipped: what Apply would do.
func (p *Plan) Pending() int {
	n := 0
	for _, op := range p.Ops {
		if !op.Skip {
			n++
		}
	}
	return n
}

// Render is the dry-run report: coverage, planned vs skipped ops, unmatched files.
func (p *Plan) Render() string {
	var b strings.Builder
	s := p.Stats
	fmt.Fprintf(&b, "Plex library: %d movies, %d shows, %d seasons, %d episodes\n",
		s.PlexMovies, s.PlexShows, s.PlexSeasons, s.PlexEpisodes)
	fmt.Fprintf(&b, "Joined by path: %d/%d movies, %d/%d episodes\n",
		s.JoinedMovies, s.PlexMovies, s.JoinedEpisodes, s.PlexEpisodes)
	counts := map[OpType][2]int{} // [planned, skipped]
	for _, op := range p.Ops {
		c := counts[op.Type]
		if op.Skip {
			c[1]++
		} else {
			c[0]++
		}
		counts[op.Type] = c
	}
	b.WriteString("Operations (planned / skipped):\n")
	for _, t := range opOrder {
		if c, ok := counts[t]; ok {
			fmt.Fprintf(&b, "  %-14s %d / %d\n", t, c[0], c[1])
		}
	}
	if len(p.Unmatched) > 0 {
		fmt.Fprintf(&b, "Unmatched files (%d), first 20:\n", len(p.Unmatched))
		for i, f := range p.Unmatched {
			if i >= 20 {
				break
			}
			fmt.Fprintf(&b, "  %s\n", f)
		}
	}
	return b.String()
}
