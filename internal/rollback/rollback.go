// Package rollback undoes a partially finished install.
//
// An install creates things in order — a prefix, a game directory, entries in
// Steam's files — and any step can fail or be interrupted. Leaving the debris
// behind is worse than it sounds: a prefix is hundreds of megabytes, and a
// half-populated game directory looks installed but is not.
//
// Steps are undone in reverse order, and every undo runs even if an earlier one
// fails: a rollback that stops at the first error leaves more behind than it
// removes.
package rollback

import (
	"fmt"
	"os"
	"strings"
)

// Step is one undoable action.
type Step struct {
	// Describe is what the user is told, e.g. "remove prefix /path".
	Describe string
	// Undo reverses the action. It must tolerate the action never having
	// happened: rollback can start before the step finished.
	Undo func() error
}

// Plan collects steps while work proceeds.
//
// The zero value is ready to use. It is not safe for concurrent use; an install
// runs on one goroutine.
type Plan struct {
	steps     []Step
	committed bool
}

// Add registers an undo step. Steps are undone newest first.
func (p *Plan) Add(describe string, undo func() error) {
	p.steps = append(p.steps, Step{Describe: describe, Undo: undo})
}

// AddRemoveDir registers deletion of a directory we created.
//
// onlyIfCreated guards the common case where the directory already existed:
// the install reused it, so removing it would destroy something that was not
// ours. Call it with the result of a check made *before* the directory was
// created.
func (p *Plan) AddRemoveDir(dir string, weCreatedIt bool) {
	if !weCreatedIt {
		return
	}
	p.Add("remove "+dir, func() error { return os.RemoveAll(dir) })
}

// Commit marks the work as finished. A committed plan does nothing on Run,
// so callers can safely `defer plan.Run()` and commit on the success path.
func (p *Plan) Commit() { p.committed = true }

// Empty reports whether there is anything to undo.
func (p *Plan) Empty() bool { return p.committed || len(p.steps) == 0 }

// Describe lists pending steps in the order they would be undone.
func (p *Plan) Describe() []string {
	if p.committed {
		return nil
	}
	out := make([]string, 0, len(p.steps))
	for i := len(p.steps) - 1; i >= 0; i-- {
		out = append(out, p.steps[i].Describe)
	}
	return out
}

// Run undoes every pending step, newest first, and returns a combined error.
//
// Every step is attempted even when earlier ones fail. A partial rollback that
// gives up halfway leaves the system in a state nobody planned for.
func (p *Plan) Run() error {
	if p.committed {
		return nil
	}

	var failures []string
	for i := len(p.steps) - 1; i >= 0; i-- {
		s := p.steps[i]
		if s.Undo == nil {
			continue
		}
		if err := s.Undo(); err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", s.Describe, err))
		}
	}
	p.steps = nil

	if len(failures) > 0 {
		return fmt.Errorf("rollback did not finish cleanly:\n  %s",
			strings.Join(failures, "\n  "))
	}
	return nil
}
