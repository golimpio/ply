package main

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"ply/internal/metadata"
	"ply/tools/plex-migrate/migrate"
	"ply/tools/plex-migrate/plex"
)

// testConsole writes the output to out and the prompt to c.prompt (see promptOf).
func testConsole(tty bool) (*console, *strings.Builder, *time.Time) {
	var out, prompt strings.Builder
	clock := time.Unix(1000, 0)
	c := &console{out: &out, prompt: &prompt, tty: tty, every: logEvery, now: func() time.Time { return clock }}
	if tty {
		c.every = ttyEvery
	}
	return c, &out, &clock
}

func promptOf(c *console) string { return c.prompt.(*strings.Builder).String() }

// The tool ends an open status line before it exits, so that an error printed
// after it starts on a row of its own.
func TestConsoleFinish(t *testing.T) {
	c, out, _ := testConsole(true)
	c.finish() // nothing open: nothing written (control: below, something is)
	if out.Len() != 0 {
		t.Errorf("finish with no status wrote %q", out.String())
	}
	c.Step(1, 2, "files probed")
	c.finish()
	if got := out.String(); !strings.HasSuffix(got, "files probed"+clearLine) {
		t.Errorf("output = %q, want the status ended", got)
	}
}

// On a terminal the status line is redrawn in place, cut to one row, and ended
// before a line to keep or a log warning is written.
func TestConsoleTerminal(t *testing.T) {
	c, out, clock := testConsole(true)
	c.Step(1, 4, "files probed")
	c.Step(2, 4, "files probed") // within ttyEvery: not drawn
	*clock = clock.Add(ttyEvery)
	c.Step(3, 4, strings.Repeat("x", 200))
	io.WriteString(c.writer(out), "level=WARN msg=slow\n")
	c.Say("Scanned.")

	long := "  3/4 (75%) " + strings.Repeat("x", statusWidth-len("  3/4 (75%) ")-1) + "…"
	want := clearLine + "  1/4 (25%) files probed" + clearLine + long + clearLine + "level=WARN msg=slow\n" + "Scanned.\n"
	if got := out.String(); got != want {
		t.Errorf("output =\n%q\nwant\n%q", got, want)
	}
}

// Not a terminal (a log file): a status is a line of its own, at most every
// logEvery, and no control characters are written. A line to keep starts the
// wait again: a step done within logEvery of it shows no status, so the log
// does not end on a "0/N (0%)" that looks stuck.
func TestConsoleNotTerminal(t *testing.T) {
	c, out, clock := testConsole(false)
	c.Step(5, 0, "folders read")
	*clock = clock.Add(logEvery / 2)
	c.Step(10, 0, "folders read")
	*clock = clock.Add(logEvery)
	c.Step(1, 2, "files probed")
	*clock = clock.Add(logEvery) // a status would be due now (control: "files probed" above)
	c.Say("Scanned.")
	c.Step(0, 3, "checked")
	c.Say("Checked.")
	want := "  5 folders read\n  1/2 (50%) files probed\nScanned.\nChecked.\n"
	if got := out.String(); got != want {
		t.Errorf("output = %q, want %q", got, want)
	}
}

func TestConfirm(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want bool
	}{
		{"y\n", true}, {"YES\n", true}, {" yes \n", true}, {"y", true},
		{"\n", false}, {"n\n", false}, {"yep\n", false}, {"", false},
	} {
		c, out, _ := testConsole(true)
		if got := c.confirm(context.Background(), strings.NewReader(tc.in), "Apply?"); got != tc.want {
			t.Errorf("answer %q: confirm = %v, want %v", tc.in, got, tc.want)
		}
		// The question goes to the prompt's writer (stderr), not the output, which may be a file.
		if p := promptOf(c); !strings.HasPrefix(p, "Apply? [y/N] ") {
			t.Errorf("answer %q: prompt = %q, want the question first", tc.in, p)
		}
		if out.Len() != 0 {
			t.Errorf("answer %q: the output got %q", tc.in, out.String())
		}
		// No input at all (stdin at its end: nohup, cron) says why and names -yes.
		if hint := strings.Contains(promptOf(c), "-yes"); hint != (tc.in == "") {
			t.Errorf("answer %q: -yes hint = %v; prompt %q", tc.in, hint, promptOf(c))
		}
	}

	// Ctrl-C at the prompt (the end of ctx) is no, even with no answer coming.
	r, w := io.Pipe()
	defer w.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c, _, _ := testConsole(true)
	if c.confirm(ctx, r, "Apply?") {
		t.Error("confirm after the end of ctx = true, want false")
	}
}

// countingTarget counts the ops that reach it.
type countingTarget struct{ n *int }

func (c countingTarget) MatchMovie(context.Context, int64, []metadata.Ref) error { *c.n++; return nil }
func (c countingTarget) MatchShow(context.Context, string, []metadata.Ref) error { *c.n++; return nil }
func (c countingTarget) SetProgress(context.Context, int64, float64, float64) error {
	*c.n++
	return nil
}
func (c countingTarget) SetWatched(context.Context, int64, bool) error { *c.n++; return nil }
func (c countingTarget) Art(context.Context, migrate.Op, plex.Source) error {
	*c.n++
	return nil
}

// The plan is shown and nothing is applied until the answer is yes; -yes
// applies without asking.
func TestJobApplyAsksFirst(t *testing.T) {
	plan := &migrate.Plan{Ops: []migrate.Op{
		{Type: migrate.OpWatched, Plex: plex.Item{Kind: plex.Movie, Title: "Heat", Year: 1995}, PlyID: 1, Watched: true},
	}}
	for _, tc := range []struct {
		name, answer string
		yes          bool
		applied      int
	}{
		{"no", "n\n", false, 0},
		{"no answer", "", false, 0},
		{"yes", "y\n", false, 1},
		{"-yes", "", true, 1},
	} {
		c, out, _ := testConsole(false)
		var n int
		j := &job{con: c, in: strings.NewReader(tc.answer), yes: tc.yes}
		if err := j.apply(context.Background(), plan, countingTarget{&n}, "Nothing migrated."); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if n != tc.applied {
			t.Errorf("%s: %d ops applied, want %d", tc.name, n, tc.applied)
		}
		asked := strings.Contains(promptOf(c), "Apply this migration? [y/N]")
		if asked == tc.yes {
			t.Errorf("%s: asked = %v with -yes = %v; prompt %q", tc.name, asked, tc.yes, promptOf(c))
		}
		if done := strings.Contains(out.String(), "Done."); done != (tc.applied > 0) {
			t.Errorf("%s: output %q", tc.name, out.String())
		}
		if tc.applied == 0 && !strings.Contains(out.String(), "Nothing migrated.") {
			t.Errorf("%s: output %q, want the declined message", tc.name, out.String())
		}
		if !strings.HasPrefix(out.String(), plan.Render()) {
			t.Errorf("%s: output %q, want the plan shown first", tc.name, out.String())
		}
	}

	// Ctrl-C at the prompt: nothing applied, and the run ends with the
	// cancellation (exit 1), not as a plain "no".
	r, w := io.Pipe()
	defer w.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c, out, _ := testConsole(false)
	var n int
	j := &job{con: c, in: r}
	if err := j.apply(ctx, plan, countingTarget{&n}, "Nothing migrated."); !errors.Is(err, context.Canceled) {
		t.Errorf("Ctrl-C at the prompt: err = %v, want context.Canceled", err)
	}
	if n != 0 || strings.Contains(out.String(), "Nothing migrated.") {
		t.Errorf("Ctrl-C at the prompt: %d ops applied, output %q", n, out.String())
	}
}
