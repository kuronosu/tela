package core

import (
	"math"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/style"
)

// What a backend inside another program's page needs to know about the input
// it delivers (package web, ADR-350): which keys, wheel events and side
// buttons the app used, so that it leaves the rest to the browser (Ctrl+T,
// F5, the wheel over content that does not scroll, the mouse's back
// button), that a finger scrolls the page over what does not scroll, and that
// a Tab past the last tab stop goes on with the page.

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
//     scrolled with it (a latched one at its end too), which none does with
//     Ctrl;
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

// TouchUsed reports whether the app has a use for a finger that was pressed
// in window w and is now d away: it selects text, or something under it scrolls
// that way, is dragged, or follows the pointer (it has both OnPointerDown and
// OnPointerMove, as a slider or a drawing, and is not there to be clicked).
// Where a class says the touch-action, that is what counts, and not the last
// two (touchaction.go). The page may scroll with the ones it has none for. UI
// thread.
func (h *Host) TouchUsed(w platform.Window, id platform.PointerID, d platform.Point) bool {
	v := h.viewOf(w)
	return v != nil && v.tree.touchUsed(id, gfx.Point{X: d.X, Y: d.Y})
}

func (t *Tree) touchUsed(id platform.PointerID, d gfx.Point) bool {
	ps := t.in.ptrs[pointerKey{platform.PointerTouch, id}]
	switch {
	case t.pickSwallows():
		return true
	case ps == nil || d == (gfx.Point{}):
		return false
	case t.touch.word == ps || t.touch.drag != nil && t.touch.drag.ps == ps:
		return true // it selects text (touchsel.go)
	case ps.down == nil:
		return false
	}
	allow := touchAt(ps.down)
	if !allow.pans(d) {
		return true
	}
	// As recognizers does, whose drags these are. Not what they decided: the
	// pan of a list wins at its end too, where it moves nothing.
	inert, tap := outermostDisabled(ps.down), false
	for el := ps.down; el != nil && !allow.said; el = el.styleParent() {
		if inert != nil {
			if el == inert {
				inert = nil
			}
			continue
		}
		m := el.node.d.evMask
		if m&dragMask != 0 || el.node.d.draggable {
			return true
		}
		tap = tap || m&clickMask != 0 || el.box.kind == style.KindButton || el.box.kind == style.KindLabel
		if !tap && m&evPointerDown.mask() != 0 && m&evPointerMove.mask() != 0 {
			return true
		}
	}
	if math.Abs(float64(d.X)) > math.Abs(float64(d.Y)) {
		d.Y = 0
	} else {
		d.X = 0
	}
	s, contained := t.pickScroller(ps.down, gfx.Point{X: -d.X, Y: -d.Y})
	return s != nil || contained
}

// PressDrags reports whether the button of the mouse that is pressed in window
// w may start a drag and drop: it was pressed on a Draggable element or on
// selected text. The browser starts its drags by itself, so it is told of such
// a press before there is a drag. UI thread.
func (h *Host) PressDrags(w platform.Window) bool {
	v := h.viewOf(w)
	if v == nil {
		return false
	}
	ps := v.tree.in.ptrs[pointerKey{platform.PointerMouse, 0}]
	return ps != nil && ps.pressing && ps.mayDrag
}
