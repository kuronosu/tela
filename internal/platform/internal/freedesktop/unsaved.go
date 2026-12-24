//go:build linux

package freedesktop

import "github.com/kuronosu/tela/internal/platform"

// Unsaved changes (ADR-375): while a window has some, the portal is asked to
// hold a logout (inhibit.go). GNOME shows the app and its reason in the dialog
// that a logout or a shutdown opens. xdg-desktop-portal-gtk without GNOME
// refuses, and sway has no Inhibit: nothing is held there, and nobody is told,
// since the app can do nothing about it.

// unsavedState is what holds the logout. UI thread.
type unsavedState struct {
	windows map[platform.Window]bool
	end     func() // nil while nothing is asked for
}

// SetUnsaved tells whether w has changes that were not saved. UI thread.
func (d *Desktop) SetUnsaved(w platform.Window, unsaved bool) {
	u := &d.unsaved
	if unsaved == u.windows[w] {
		return
	}
	if !unsaved {
		delete(u.windows, w)
		if len(u.windows) == 0 && u.end != nil {
			u.end()
			u.end = nil
		}
		return
	}
	if u.windows == nil {
		u.windows = map[platform.Window]bool{}
	}
	u.windows[w] = true
	if len(u.windows) > 1 || d.isClosed() || d.address() == "" {
		return
	}
	ended := false
	end := d.inhibit([]uint32{inhibitLogout}, false, d.strings.Get(platform.StringUnsavedReason, "There are unsaved changes"), func(error) {
		if !ended {
			u.end = nil
		}
	})
	u.end = func() { ended = true; end() }
}
