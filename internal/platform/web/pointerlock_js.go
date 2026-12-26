package web

import (
	"syscall/js"

	"github.com/kuronosu/tela/internal/platform"
)

// pointerLock is the lock of the mouse, of which a document has one. The
// browser's target is the pad of the window that asked, so that the window's
// own listeners get the mouse's events.
//
// The browser has one request at a time. One made while it still owes the answer
// to another, which the app gave up after a second, waits for that answer: a grant
// is good for both, and after a refusal the browser is asked again.
type pointerLock struct {
	b      *Backend
	w      *Window // it asked for the lock, or has it
	on     bool    // it has it
	at     platform.Point
	asked  int  // the app's last request
	asking int  // the one that the browser has not answered, 0 without one
	events bool // the browser answers it with events only, and no promise
}

var _ platform.PointerLockWindow = (*Window)(nil)

func (l *pointerLock) listen() {
	l.b.ls.on(document, "pointerlockchange", func(js.Value) { l.changed(); l.b.pump() })
	l.b.ls.on(document, "pointerlockerror", func(js.Value) {
		if l.events && l.asking != 0 {
			l.answered(false)
			l.b.pump()
		}
	})
}

// LockPointer: see platform.PointerLockWindow. The browser grants it for some
// seconds after a click or a key.
func (w *Window) LockPointer() {
	l := &w.b.lock
	if w.Closed() || l.w == w {
		return
	}
	if !w.focused || w.pad.Get("requestPointerLock").Type() != js.TypeFunction { // a phone's browser has none
		w.b.loop.Enqueue(w, platform.PointerLockEvent{Time: w.b.Now()})
		return
	}
	l.w = w
	l.asked++
	if l.asking == 0 {
		l.ask(true)
	}
}

// UnlockPointer: see platform.PointerLockWindow.
func (w *Window) UnlockPointer() {
	if l := &w.b.lock; l.w == w {
		l.end(false)
	}
}

// ask makes the last request, for the motion without acceleration if raw, which
// some systems do not tell.
func (l *pointerLock) ask(raw bool) {
	l.asking = l.asked
	var args []any
	if raw {
		args = []any{props("unadjustedMovement", true)}
	}
	var promise js.Value
	err := try(func() { promise = l.w.pad.Call("requestPointerLock", args...) })
	if err != nil {
		l.asking = 0
		l.end(true)
		return
	}
	if l.events = !promise.Truthy(); l.events {
		return
	}
	await(promise, func(_ js.Value, err error) {
		no, _ := err.(js.Error)
		l.answered(raw && no.Value.Truthy() && no.Get("name").String() == "NotSupportedError")
		l.b.pump()
	})
}

// answered takes the browser's answer, which held tells; plain says that it is
// to be asked for the accelerated motion.
func (l *pointerLock) answered(plain bool) {
	n := l.asking
	l.asking = 0
	switch {
	case l.w == nil || l.on:
	case l.held():
		l.grant()
	case n != l.asked:
		l.ask(true) // the app gave up the one that was refused
	case plain:
		l.ask(false)
	default:
		l.end(true)
	}
}

// held reports whether the browser's lock is the one that was asked for.
func (l *pointerLock) held() bool { return document.Get("pointerLockElement").Equal(l.w.pad) }

// changed follows the browser's lock.
func (l *pointerLock) changed() {
	el := document.Get("pointerLockElement")
	if l.events && l.asking != 0 && el.Truthy() {
		l.answered(false)
	}
	switch {
	case l.w != nil && l.held():
		l.grant()
	case l.on:
		l.end(true) // the user left with Escape, or the browser ended it
	case l.w == nil && el.Truthy() && l.b.page.root.Call("contains", el).Bool():
		document.Call("exitPointerLock") // granted after the app gave up
	}
}

func (l *pointerLock) grant() {
	if l.on {
		return
	}
	l.on, l.at = true, l.w.ptr.at
	if l.w.ptr.caption {
		l.w.endCaption()
	}
	l.b.loop.Enqueue(l.w, platform.PointerLockEvent{Locked: true, Time: l.b.Now()})
}

// end ends the lock, or what was asked for, and tells the window if tell.
func (l *pointerLock) end(tell bool) {
	w := l.w
	if w == nil {
		return
	}
	l.w, l.on = nil, false
	if tell {
		l.b.loop.Enqueue(w, platform.PointerLockEvent{Time: l.b.Now()})
	}
	if document.Get("exitPointerLock").Type() == js.TypeFunction {
		document.Call("exitPointerLock")
	}
}

// locks reports whether w has the lock.
func (l *pointerLock) locks(w *Window) bool { return l.on && l.w == w }

// mouse gives ev, a mouse's that comes from e, the place where w's lock began
// and the motion, and reports whether there is nothing to deliver.
func (l *pointerLock) mouse(w *Window, e js.Value, ev *platform.PointerEvent) (drop bool) {
	if !l.locks(w) {
		w.ptr.at = ev.Pos
		return false
	}
	ev.Pos = l.at
	if ev.Action == platform.PointerMove {
		// The browser adds up the moves it joins.
		ev.Motion = eventPoint(e, "movementX", "movementY")
	}
	return ev.Action == platform.PointerEnter || ev.Action == platform.PointerLeave
}
