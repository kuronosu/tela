//go:build darwin

package cocoa

import (
	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/platform"
)

var _ platform.UnsavedWindow = (*Window)(nil)

// unsavedReason names the automatic termination that is held, for debuggers.
const unsavedReason = "unsaved changes"

// SetUnsaved: see platform.UnsavedWindow (ADR-375). The window's close button
// shows a dot (documentEdited).
//
// A logout needs nothing more: it asks the app as Cmd+Q does, and the app's
// refusal, from its handlers of the quit or close request, cancels it
// (quit_darwin.go). But macOS kills without asking an app whose Info.plist
// allows it (NSSupportsSuddenTermination, NSSupportsAutomaticTermination), which
// Tela's do not: that is held while the window has unsaved changes. Both are
// counters of the process, so each window takes back what it added, once.
func (w *Window) SetUnsaved(unsaved bool) {
	switch {
	case unsaved == (w.saved != nil):
		return
	case !unsaved:
		w.saved()
		return
	case w.Closed():
		return
	}
	set := func(edited bool, sudden, automatic string) {
		pool := darwin.PoolPush()
		defer darwin.PoolPop(pool)
		darwin.Send(w.ns, darwin.Sel("setDocumentEdited:"), edited)
		process := darwin.SendClass(app.processInfo, darwin.Sel("processInfo"))
		darwin.Send(process, darwin.Sel(sudden))
		darwin.Send(process, darwin.Sel(automatic), darwin.AutoString(unsavedReason))
	}
	set(true, "disableSuddenTermination", "disableAutomaticTermination:")
	// For Close too: not a call of its own, which every app would link.
	w.saved = func() {
		w.saved = nil
		set(false, "enableSuddenTermination", "enableAutomaticTermination:")
	}
}
