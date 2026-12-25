//go:build teladev

package core

import (
	"slices"

	"github.com/kuronosu/tela/internal/devloop"
)

// What the child runtimes of tela dev share: the desktop's (devrun.go), a
// phone's (devrun_phone.go) and the browser's (devrun_js.go).

// devReportFrames bounds how many frames the report waits for the seed to
// end (core drops it after devSeedFrames frames).
const devReportFrames = 2 * devSeedFrames

// appDevSave adapts App.DevState.Save: nil keeps nothing.
func appDevSave(f func() ([]byte, error)) func() ([]byte, error) {
	return func() ([]byte, error) {
		if f == nil {
			return nil, nil
		}
		return f()
	}
}

// appDevRestore adapts App.DevState.Restore: it is not called when Save
// returned no bytes.
func appDevRestore(f func([]byte) error) func([]byte) error {
	return func(b []byte) error {
		if f == nil || len(b) == 0 {
			return nil
		}
		return f(b)
	}
}

// devSeedCounts is the supervisor's view of a seed report: the hook slots
// and the engine state kept, the components that reset, and for tela dev
// -v the slots the previous build could not keep and the components that
// kept their state across a rename (ADR-309).
func devSeedCounts(r DevSeedReport) devloop.StateReport {
	kept := r.Restored + r.Fields + r.Scrolls
	if r.Focus {
		kept++
	}
	lines := slices.Clone(r.Dropped)
	for _, c := range r.Renamed {
		lines = append(lines, c+" kept its state")
	}
	if r.Composition {
		lines = append(lines, "the IME composition of the focused field goes on")
	}
	return devloop.StateReport{Kept: kept, Reset: len(r.Remounted), Lines: lines}
}

// devSeedOpen reports whether the tree still holds the snapshot it is
// restoring.
func (t *Tree) devSeedOpen() bool {
	d := t.devState()
	return d != nil && d.seed != nil
}
