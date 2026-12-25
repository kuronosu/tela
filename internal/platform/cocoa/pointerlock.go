package cocoa

import (
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// mouseLock is the lock of a window's mouse (ADR-404) without what AppKit does
// for it (pointerlock_darwin.go): what the app is told while it is on.
type mouseLock struct {
	on     bool
	at     platform.Point // Pos of every event
	from   platform.Point // where the pointer was, in the view's points
	inside bool           // from is over the view
	since  time.Duration
	jump   bool // the next motion may have the way that the cursor was moved
}

// lockMargin is how near an edge of the view the cursor is not held: AppKit
// takes a press there for the start of a resize (SDL moves the cursor to the
// middle for the same reason).
const lockMargin = 8

// begin starts the lock with the pointer at p of a view of size s. rest is
// where to hold the cursor, over the view, so that AppKit gives the view the
// events.
func (l *mouseLock) begin(p platform.Point, s platform.Size, now time.Duration) (rest platform.Point) {
	middle := platform.Point{X: s.W / 2, Y: s.H / 2}
	*l = mouseLock{on: true, at: p, from: p, inside: inBounds(p, s), since: now, jump: true}
	if !l.inside {
		l.at = middle
	}
	if p.X < lockMargin || p.Y < lockMargin || p.X > s.W-lockMargin || p.Y > s.H-lockMargin {
		return middle
	}
	return p
}

// motion handles a move or a drag by d at t.
func (l *mouseLock) motion(d platform.Point, held platform.Buttons, t time.Duration, emit func(platform.PointerEvent)) {
	if t < l.since {
		return // it waited in the queue since before the lock
	}
	if l.jump {
		l.jump = false
		return
	}
	emit(platform.PointerEvent{Action: platform.PointerMove, Pos: l.at, Motion: d, Buttons: held})
}

// button is pointerState.button without an enter or a leave.
func (l *mouseLock) button(p *pointerState, btn platform.PointerButton, down bool, emit func(platform.PointerEvent)) {
	inside, pending := p.inside, p.leavePending
	p.inside, p.leavePending = true, false
	p.button(btn, down, l.at, emit)
	p.inside, p.leavePending = inside, pending
}

// end ends the lock: the pointer is where it was, and the app is told if that
// is not where it left it.
func (l *mouseLock) end(p *pointerState, emit func(platform.PointerEvent)) {
	l.on = false
	p.leavePending = false
	if l.inside {
		p.entered(l.from, emit)
	} else {
		p.exited(l.from, emit)
	}
}
