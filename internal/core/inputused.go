package core

import "github.com/kuronosu/tela/internal/platform"

// What a backend inside another program's page needs to know about the input
// it delivers (package web, ADR-350): which keys, wheel events and side
// buttons the app used, so that it leaves the rest to the browser (Ctrl+T,
// F5, the wheel over content that does not scroll, the mouse's back
// button), and that a Tab past the last tab stop goes on with the page.

// tabLeaver is a platform window that is a part of a page: with TabLeaves
// true, Tab past its last tab stop, and Shift+Tab before its first, clears
// the focus and is not used, instead of wrapping around. Never inside a
// containing focus scope (a dialog), which keeps the focus.
type tabLeaver interface{ TabLeaves() bool }

// InputUsed reports whether the app used the last event of the kinds below
// that HandleEvent took; false for one that nothing wanted:
//
//   - a key press: a handler called PreventDefault, a text field or the
//     static selection took it, or it had a default action (Tab moved the
//     focus, Enter or Space activated a button, an arrow scrolled, Escape
//     closed an overlay, a router went back);
//   - a wheel event: a handler called PreventDefault, or a container
//     scrolled with it (a latched one at its end too);
//   - the release of the mouse's back or forward button: a listener of the
//     window used it (UseUnhandledMouseButton).
//
// UI thread.
func (h *Host) InputUsed() bool { return h.used }

// FocusLeft says that the keyboard focus goes to an element of the page
// around window w: nothing in the window keeps it, as after a click on
// nothing, so that Tab comes back in at the first or the last tab stop. A
// containing focus scope (a dialog) keeps it. UI thread.
func (h *Host) FocusLeft(w platform.Window) {
	if v := h.viewOf(w); v != nil {
		v.tree.focusLeft()
	}
}

func (t *Tree) focusLeft() {
	if t.activeScope() != nil {
		return
	}
	t.setFocus(nil, focusKeyboard)
	t.foc.start = nil
}
