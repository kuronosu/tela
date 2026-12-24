package web

import (
	"slices"
	"syscall/js"
	"time"
)

// leave asks the user before the page is closed, reloaded or left while a
// window has unsaved changes. A page that listens to beforeunload is loaded
// again when the user comes back to it, where the browser would show it as it
// was, so it listens only meanwhile.
type leave struct {
	ls listeners
	// quiet is until when a navigation is the app's, which does not leave.
	quiet time.Duration
}

// SetUnsaved: see platform.UnsavedWindow.
func (w *Window) SetUnsaved(unsaved bool) {
	if w.Closed() || w.unsaved == unsaved {
		return
	}
	w.unsaved = unsaved
	b := w.b
	any := slices.ContainsFunc(b.loop.Windows(), func(w *Window) bool { return w.unsaved })
	switch l := &b.leave; {
	case !any:
		l.ls.release()
	case l.ls.list == nil:
		l.ls.on(global, "beforeunload", func(e js.Value) {
			if b.Now() < l.quiet {
				return
			}
			e.Call("preventDefault")
			e.Set("returnValue", true) // Chromium before 119, and Safari
		})
	}
}
