//go:build linux

package wayland

import "github.com/kuronosu/tela/internal/platform"

var _ platform.UnsavedWindow = (*Window)(nil)

// SetUnsaved: see platform.UnsavedWindow. A logout is held (freedesktop,
// ADR-375).
func (w *Window) SetUnsaved(unsaved bool) {
	b := w.b
	b.Desktop()
	unsaved = unsaved && !w.Closed()
	b.desktop.SetUnsaved(w, unsaved)
	w.saved = nil
	if unsaved {
		// For Close: not a call of its own, which every app would link.
		w.saved = func() { b.desktop.SetUnsaved(w, false) }
	}
}
