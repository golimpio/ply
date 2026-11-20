package migrate

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"ply/internal/metadata"
	"ply/tools/plex-migrate/plex"
)

// stubTarget answers every match with match and every image with art; watch
// state always goes through.
type stubTarget struct{ match, art error }

func (s stubTarget) MatchMovie(context.Context, int64, []metadata.Ref) error { return s.match }
func (s stubTarget) MatchShow(context.Context, string, []metadata.Ref) error { return s.match }
func (s stubTarget) SetProgress(context.Context, int64, float64, float64) error {
	return nil
}
func (s stubTarget) SetWatched(context.Context, int64, bool) error { return nil }
func (s stubTarget) Art(context.Context, Op, plex.Source) error    { return s.art }

// A key the provider refuses stops Apply at that op, with the fix: it is not
// about one title, and the thousands of matches after it would each fail the
// same way. A failure about one title does not stop it (TestApplyProgress).
func TestApplyStopsWhenTheKeyIsRefused(t *testing.T) {
	heat := plex.Item{Kind: plex.Movie, Title: "Heat", Year: 1995}
	lost := plex.Item{Kind: plex.Show, Title: "Lost", Year: 2004}
	p := &Plan{Ops: []Op{
		{Type: OpWatched, Plex: heat, PlyID: 1, Watched: true},
		{Type: OpMatchShow, Plex: lost, PlyShow: "Lost"},
		{Type: OpMatchMovie, Plex: heat, PlyID: 1},
		{Type: OpWatched, Plex: heat, PlyID: 2, Watched: true},
	}}
	var steps, lines []string
	prog := Progress{
		Say:  func(s string) { lines = append(lines, s) },
		Step: func(done, total int, what string) { steps = append(steps, what) },
	}
	refused := &metadata.Error{Op: "tvdb GET /series/73739/extended", Status: 401, Message: "TVDB rejected the key or PIN"}
	err := Apply(context.Background(), p, &fakeSource{}, stubTarget{match: refused}, prog)
	if !errors.Is(err, refused) || !strings.Contains(err.Error(), "Settings") || !strings.Contains(err.Error(), "match-show Lost (2004)") {
		t.Fatalf("err = %v, want the refusal, where it stopped and the fix", err)
	}
	if want := []string{"watched Heat (1995)", "match-show Lost (2004)"}; !slices.Equal(steps, want) {
		t.Errorf("ops worked on = %q, want it to stop at the refused match", steps)
	}
	if want := []string{"1 done, 0 skipped, 1 failed"}; !slices.Equal(lines, want) {
		t.Errorf("lines = %q, want %q", lines, want)
	}
}

// BuildPlan says what it does and steps through the titles (films and shows,
// one folder read each): on a network share this takes a while.
func TestBuildPlanProgress(t *testing.T) {
	_, src, plyItems := libraryFixture(t) // a film and a show
	var steps, lines []string
	prog := Progress{
		Say:  func(s string) { lines = append(lines, s) },
		Step: func(done, total int, what string) { steps = append(steps, fmt.Sprintf("%d/%d %s", done, total, what)) },
	}
	if _, err := BuildPlan(context.Background(), src, plyItems, PathMap{}, prog); err != nil {
		t.Fatal(err)
	}
	if want := []string{"0/2 titles compared", "1/2 titles compared"}; !slices.Equal(steps, want) {
		t.Errorf("steps = %q, want %q", steps, want)
	}
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "Comparing") {
		t.Errorf("lines = %q, want the step named", lines)
	}
}

// Apply shows a step before each op it works on (done of the ops not skipped by
// the plan), a line for each failure, and counts the skips by reason instead of
// a line per skip: a library can have thousands of them.
func TestApplyProgress(t *testing.T) {
	heat := plex.Item{Kind: plex.Movie, Title: "Heat", Year: 1995}
	p := &Plan{Ops: []Op{
		{Type: OpWatched, Plex: heat, PlyID: 1, Watched: true},
		{Type: OpPoster, Plex: heat, PlyID: 1, Slot: "poster"},
		{Type: OpBackdrop, Plex: heat, PlyID: 1, Slot: "art"},
		{Type: OpMatchMovie, Plex: heat, PlyID: 1},
		{Type: OpWatched, Plex: heat, PlyID: 2, Skip: true},
	}}
	var steps, lines []string
	prog := Progress{
		Say:  func(s string) { lines = append(lines, s) },
		Step: func(done, total int, what string) { steps = append(steps, fmt.Sprintf("%d/%d %s", done, total, what)) },
	}
	target := stubTarget{match: errors.New("boom"), art: skipped("not matched in ply yet")}
	err := Apply(context.Background(), p, &fakeSource{}, target, prog)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Apply err = %v, want the match failure", err)
	}

	wantSteps := []string{
		"0/4 watched Heat (1995)", "1/4 poster Heat (1995)", "2/4 backdrop Heat (1995)", "3/4 match-movie Heat (1995)",
	}
	if !slices.Equal(steps, wantSteps) {
		t.Errorf("steps = %q, want %q", steps, wantSteps)
	}
	wantLines := []string{
		"FAIL match-movie Heat (1995): boom",
		"skipped 2: not matched in ply yet",
		"1 done, 2 skipped, 1 failed",
	}
	if !slices.Equal(lines, wantLines) {
		t.Errorf("lines = %q, want %q", lines, wantLines)
	}
}
