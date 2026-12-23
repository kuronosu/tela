package core

import (
	"math"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/style"
)

// touch-action (ADR-358): what a finger scrolls, and zooms in a browser, where
// it comes down. A container pans with it when its touch-action and that of
// every element between it and the finger allow the movement, and the page
// around the app when all of them up to the root do (Pointer Events, "Details
// of touch-action values"). It is decided when the finger has moved enough to
// be a pan, once: it may then turn back.
//
// With auto or manipulation on all of them, the drags of the elements (OnDrag,
// Draggable) come before the pans, and the page leaves the finger to an element
// that follows it (touchUsed). Another value says which movements the elements
// have for themselves, so theirs are the others and only them.

// touchAllow is what touch-action allows from an element up to another.
type touchAllow struct {
	style.TouchAction
	// said: one of the elements has a value that keeps something from it.
	said bool
}

var touchAny = touchAllow{TouchAction: style.TouchAuto.Allowed()}

// up adds el, the next element up.
func (a *touchAllow) up(el *Element) {
	cs := el.box.cs
	if cs == nil || cs.Display == style.DisplayContents || el.box.inPara != nil {
		return // it does not apply to inline elements
	}
	v := cs.TouchAction.Allowed()
	if v == touchAny.TouchAction {
		return
	}
	a.TouchAction &= v
	a.said = true
}

// pans reports whether a finger that moved by d may pan: the way it moved the
// most counts, as in Chromium (TouchActionFilter).
func (a touchAllow) pans(d gfx.Point) bool {
	var dir style.TouchAction
	switch across := math.Abs(float64(d.X)) > math.Abs(float64(d.Y)); {
	case across && d.X > 0:
		dir = style.TouchPanLeft
	case across:
		dir = style.TouchPanRight
	case d.Y > 0:
		dir = style.TouchPanUp
	default:
		dir = style.TouchPanDown
	}
	return a.TouchAction&dir != 0
}

// touchAt returns what touch-action allows from el up to the page.
func touchAt(el *Element) touchAllow {
	a := touchAny
	for ; el != nil; el = el.styleParent() {
		a.up(el)
	}
	return a
}

// TouchZooms reports whether the page may zoom with a finger that was pressed
// in window w and another one: touch-action allows it where it was. UI thread.
func (h *Host) TouchZooms(w platform.Window, id platform.PointerID) bool {
	v := h.viewOf(w)
	if v == nil {
		return true
	}
	ps := v.tree.in.ptrs[pointerKey{platform.PointerTouch, id}]
	return ps == nil || touchAt(ps.capture).TouchAction&style.TouchPinchZoom != 0
}
