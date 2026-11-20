package migrate

import "fmt"

// Progress tells the user what a long step is doing. A nil func is not called.
type Progress struct {
	// Say is a line to keep: a folder added, an op skipped or failed, a summary.
	Say func(line string)
	// Step is how far a long step is, replaced by the next one: done of total
	// (total 0: not known yet) and what is counted or being worked on.
	Step func(done, total int, what string)
}

func (p Progress) say(format string, args ...any) {
	if p.Say != nil {
		p.Say(fmt.Sprintf(format, args...))
	}
}

func (p Progress) step(done, total int, what string) {
	if p.Step != nil {
		p.Step(done, total, what)
	}
}
