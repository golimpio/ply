package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	ttyEvery    = 100 * time.Millisecond // how often a terminal's status line is redrawn
	logEvery    = 10 * time.Second       // how often a status goes to output that is not a terminal
	statusWidth = 79                     // a longer status line would wrap, and \r redraws only its last row
	clearLine   = "\r\033[K"
)

// console writes what the tool says: lines to keep, and a status line for the
// long steps, which a terminal shows in place and other output (a log file)
// gets every logEvery, from the last line to keep. Writes through writer, the
// log's, end the status line first, so a warning does not land in the middle of
// it. The prompt goes to prompt (stderr), so that it is seen when the output goes
// to a file.
type console struct {
	mu     sync.Mutex
	out    io.Writer
	prompt io.Writer
	tty    bool
	every  time.Duration
	now    func() time.Time
	last   time.Time // when a status was last shown
	open   bool      // a status line is on the terminal, unfinished
}

func newConsole(out, prompt *os.File) *console {
	c := &console{out: out, prompt: prompt, every: logEvery, now: time.Now}
	if fi, err := out.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
		c.tty, c.every = true, ttyEvery
	}
	return c
}

// finish ends the status line: the tool is about to exit, perhaps with an error
// printed after it.
func (c *console) finish() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.endStatus()
}

// Say prints a line to keep. Not on a terminal, it also starts the wait for the
// next status: a step that ends within logEvery of its line gets none, and a log
// does not end on a "0%" that looks stuck.
func (c *console) Say(line string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.endStatus()
	fmt.Fprintln(c.out, line)
	if !c.tty {
		c.last = c.now()
	}
}

// Step shows how far a long step is: done of total (0: not known) and what.
func (c *console) Step(done, total int, what string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if t := c.now(); c.last.IsZero() || t.Sub(c.last) >= c.every {
		c.last = t
	} else {
		return
	}
	line := statusLine(done, total, what)
	if !c.tty {
		fmt.Fprintln(c.out, line)
		return
	}
	if r := []rune(line); len(r) > statusWidth {
		line = string(r[:statusWidth-1]) + "…"
	}
	fmt.Fprint(c.out, clearLine+line)
	c.open = true
}

func statusLine(done, total int, what string) string {
	if total <= 0 {
		return fmt.Sprintf("  %d %s", done, what)
	}
	return fmt.Sprintf("  %d/%d (%d%%) %s", done, total, done*100/total, what)
}

func (c *console) endStatus() {
	if c.open {
		fmt.Fprint(c.out, clearLine)
		c.open = false
	}
}

// writer returns w behind the console: a write to it ends the status line first.
func (c *console) writer(w io.Writer) io.Writer {
	return writerFunc(func(p []byte) (int, error) {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.endStatus()
		return w.Write(p)
	})
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// confirm asks question and reads the answer from in: "y" or "yes", in any case,
// is yes; anything else, the end of the input or the end of ctx (Ctrl-C) is no.
// On the end of ctx the read is left behind: the tool is about to exit.
func (c *console) confirm(ctx context.Context, in io.Reader, question string) bool {
	c.mu.Lock()
	c.endStatus()
	fmt.Fprint(c.prompt, question+" [y/N] ")
	c.mu.Unlock()
	answer := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(in).ReadString('\n')
		answer <- line
	}()
	select {
	case <-ctx.Done():
		fmt.Fprintln(c.prompt)
		return false
	case a := <-answer:
		if !strings.HasSuffix(a, "\n") {
			fmt.Fprintln(c.prompt) // the input ended: no Enter ended the prompt's line
		}
		if a == "" {
			fmt.Fprintln(c.prompt, "No answer: the input ended (not a terminal?). Pass -yes to apply without asking.")
		}
		a = strings.ToLower(strings.TrimSpace(a))
		return a == "y" || a == "yes"
	}
}
