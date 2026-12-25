package core

import (
	"time"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
)

// Pointer lock (ADR-404, platform.PointerLockWindow), as the Pointer Lock
// specification has it: an element asks for the mouse, whose events are all
// its own while it has it, with the distance it moved.
//
// # While an element has the lock
//
//   - The mouse's pointer, mouse and wheel events target it, at the place where
//     the lock began, without a hit test, and bubble as usual. What is hovered
//     does not change: no enter or leave event, the same scrollbars and cursor.
//   - A press focuses, makes active and clicks as usual, but starts no drag,
//     long press or selection of text: the place does not change.
//   - Touch contacts and pens are not affected.
//
// A press does not span an end of the lock: its gestures are cancelled without
// a click, and the element that the mouse's events leave gets a pointercancel
// (at the start of a lock, unless it is inside the locked one). The release
// goes where the mouse's events go by then.
//
// # Its end
//
// The app releases it, or the user does with Escape: the first press, its
// repeats and its release go nowhere else. One that comes before the system has
// answered ends the request, and is the app's. It ends also when the window loses
// the focus or is hidden, and with an element that unmounts, that loses the focus
// it had (with Tab), or that could not keep it: hidden, disabled, inert or outside
// a modal overlay (usable).
//
// Every request that finds its element without the lock is answered with one
// OnPointerLockChange: true, and false when the lock ends, or only false. The
// answer comes after the code that asked has run (tellLock).
//
// The app cannot take back at once what the user took: after a lock that Escape,
// the system or the loss of the window's focus ended, requests are refused until
// the next press of a button or a key in the window, as a browser waits for a
// gesture. The focus that goes to another element is no such end: the press that
// moved it may be the one that asks for the lock of the other. A
// request from inside a handler that is told false does nothing, so that one that
// asks again there makes no chain of refusals.

// lockTimeout is how long the system has to answer a request for the lock:
// a Wayland compositor may never do it.
const lockTimeout = time.Second

// lockState is the pointer lock of a Tree (UI thread).
type lockState struct {
	// el has the lock when on is set, and waits for the system's answer
	// until the time until (backend clock) when it is not; nil for neither.
	el    *Element
	on    bool
	until time.Duration
	// esc is the Escape that released a lock, while escHeld says that it is
	// still down.
	esc     platform.KeyCode
	escHeld bool
	// focused: el, or something inside it, has had the focus since it asked.
	focused bool
	// barred: the user has not pressed anything since a lock was lost (loseLock).
	barred bool
	// telling: a handler that is told false runs, in some window (trk's).
	telling bool
}

// RequestPointerLock asks for the lock of the mouse for the element (the
// DOM's requestPointerLock): its pointer is hidden and stays where it is, and
// the mouse's events are the element's, with the distance it moved in
// MovementX and MovementY. OnPointerLockChange tells the answer, true or
// false, after the caller has returned. With the lock, or a request, of
// another element of the window it passes to this one; it does nothing when
// this one has either. The user leaves with Escape, and until they press a button
// or a key again a request is refused. From inside an OnPointerLockChange(false) it
// does nothing.
func (r ElementRef) RequestPointerLock() {
	if el := r.element(); el != nil {
		el.tree.requestLock(el)
	}
}

// ExitPointerLock releases the mouse when the element has it locked or has
// asked for it.
func (r ElementRef) ExitPointerLock() {
	if el := r.element(); el != nil && el.tree.lock.el == el {
		el.tree.endLock(true)
	}
}

// PointerLocked reports whether the element has the mouse locked.
func (r ElementRef) PointerLocked() bool {
	el := r.element()
	return el != nil && el.tree.lock.on && el.tree.lock.el == el
}

func (t *Tree) requestLock(el *Element) {
	l := &t.lock
	if l.el == el || t.trk.lock.telling {
		return
	}
	w := t.lockWindow()
	if w == nil || l.barred || !t.canLock(el) {
		t.tellLock(el, false)
		return
	}
	old := l.el
	l.el, l.focused = el, false
	t.lockFocus()
	if l.on {
		t.unlockMouse(old)
	}
	if old != nil {
		t.tellLock(old, false)
	}
	if l.on {
		// The system need not know: it locked the mouse for the window.
		t.lockMouse(el)
		t.tellLock(el, true)
		return
	}
	l.until = t.wv.host.backend.Now() + lockTimeout
	if old == nil {
		w.LockPointer()
	}
}

// lockWindow returns the tree's window when it can lock the mouse, else nil.
func (t *Tree) lockWindow() platform.PointerLockWindow {
	v := t.wv
	if v == nil || v.host.ended || v.hidden {
		return nil
	}
	w, _ := v.win.(platform.PointerLockWindow)
	return w
}

// unlockWindow tells the window to end the lock, or what was asked for.
func (t *Tree) unlockWindow() {
	if v := t.wv; v != nil && !v.host.ended {
		if w, ok := v.win.(platform.PointerLockWindow); ok {
			w.UnlockPointer()
		}
	}
}

// canLock reports whether el may have the lock now: it is usable, no modal
// window blocks its own, and the pointer is not the system's for a drag.
func (t *Tree) canLock(el *Element) bool {
	v := t.wv
	return t.usable(el) && !t.dnd.active && t.dnd.src == nil && (len(v.host.views) == 1 || v.host.modalOf(v) == nil)
}

// fixLock ends the lock, or the request, of an element that may not have it
// any more (fixFocus's twin).
func (t *Tree) fixLock() {
	if el := t.lock.el; el != nil && !t.canLock(el) {
		t.endLock(true)
	}
}

// lockFocus ends the lock, or the request, of an element that lost the focus.
func (t *Tree) lockFocus() {
	l := &t.lock
	switch f := t.foc.el; {
	case l.el == nil:
	case f != nil && isInside(f, l.el):
		l.focused = true
	case l.focused:
		t.endLock(true)
	}
}

// loseLock is endLock for an end by the user or the system.
func (t *Tree) loseLock(release bool) {
	t.lock.barred = t.lock.barred || t.lock.on
	t.endLock(release)
}

// endLock ends the lock, or the request, if there is one; release tells the
// window, which knows when the system did it.
func (t *Tree) endLock(release bool) {
	l := &t.lock
	el, on := l.el, l.on
	if el == nil {
		return
	}
	l.el, l.on = nil, false
	if release {
		t.unlockWindow()
	}
	if on {
		t.unlockMouse(el)
	}
	t.tellLock(el, false)
}

// HandlePointerLock handles the system's answer to a request for the lock, or
// its end of one. Call it on the UI thread.
func (t *Tree) HandlePointerLock(e platform.PointerLockEvent) {
	l := &t.lock
	switch {
	case !e.Locked:
		t.loseLock(false)
	case l.el == nil:
		t.unlockWindow() // too late: nobody waits for it
	case !t.canLock(l.el):
		t.endLock(true)
	case !l.on:
		l.on = true
		t.lockMouse(l.el)
		t.tellLock(l.el, true)
	}
	t.flushDiscrete()
}

// lockDeadline is when the request for the lock is given up.
func (t *Tree) lockDeadline() (time.Duration, bool) {
	return t.lock.until, t.lock.el != nil && !t.lock.on
}

func (t *Tree) tickLock(now time.Duration) {
	if at, ok := t.lockDeadline(); ok && at <= now {
		t.endLock(true)
	}
}

// lockKey takes from the app the Escape that releases the lock, until its
// release. Another press lets the app ask again.
func (t *Tree) lockKey(e platform.KeyEvent) bool {
	l := &t.lock
	if l.escHeld && e.Code == l.esc {
		if e.Action == platform.KeyRelease {
			l.escHeld = false
			return true
		}
		if e.Repeat {
			return true
		}
		l.escHeld = false // its release got lost
	}
	if e.Action != platform.KeyPress || e.Repeat {
		return false
	}
	if l.barred = false; l.el == nil || e.Key != platform.KeyEscape {
		return false
	}
	if !l.on {
		t.endLock(true)
		l.barred = true
		return false
	}
	l.esc, l.escHeld = e.Code, true
	t.loneAlt = false // menubarkeys.go
	t.loseLock(true)
	t.flushDiscrete()
	return true
}

// locked returns the element that every event of a pointer of kind k is for,
// or nil.
func (t *Tree) locked(k platform.PointerKind) *Element {
	if k != platform.PointerMouse || !t.lock.on {
		return nil
	}
	return t.lock.el
}

// lockMouse makes the mouse's events el's.
func (t *Tree) lockMouse(el *Element) {
	t.scr.wheel = wheelLatch{}
	t.gameLock()
	ps := t.in.ptrs[pointerKey{kind: platform.PointerMouse}]
	if ps == nil {
		return
	}
	if ps.buttons != 0 {
		if ps.target != nil && isInside(ps.target, el) {
			t.dropPress(ps, t.scr.now)
		} else {
			t.cancelMouse(ps, ps.target)
		}
	}
	ps.target = el
}

// unlockMouse ends what lockMouse began: the next frame finds what is under
// the pointer (rehover).
func (t *Tree) unlockMouse(el *Element) {
	t.scr.wheel = wheelLatch{}
	t.gameLock()
	t.scr.moved = true
	t.requestRepaint()
	ps := t.in.ptrs[pointerKey{kind: platform.PointerMouse}]
	if ps == nil {
		return
	}
	if ps.buttons != 0 {
		t.cancelMouse(ps, el)
	}
	ps.target = nil
	if len(ps.over) > 0 {
		ps.target = ps.over[0]
	}
}

// cancelMouse ends the press of the mouse ps with a pointercancel at el, after
// the code that runs now, which may be a build.
func (t *Tree) cancelMouse(ps *pointerState, el *Element) {
	t.dropPress(ps, t.scr.now)
	ps.buttons = 0
	t.gameHeld(0, false, gfx.Point{})
	e := t.pointerEvent(ps, platform.ButtonNone)
	t.enqueue(update{post: func() { fire(t, evPointerCancel, mountedAncestor(el), e, true) }})
}

// tellLock calls the OnPointerLockChange handlers of el after the code that
// runs now, also when el has unmounted or is disabled.
func (t *Tree) tellLock(el *Element, locked bool) {
	if v := t.wv; v != nil && v.dead.Load() {
		t = v.host.tree // the window closed: its own tree runs nothing more
	}
	t.enqueue(update{post: func() {
		if l := &t.trk.lock; !locked {
			l.telling = true
			defer func() { l.telling = false }()
		}
		for _, ep := range el.node.d.events {
			if ep.kind == evPointerLockChange {
				ep.Handler.(func(bool))(locked)
			}
		}
	}})
}

// LockedAt reports whether an element has the mouse locked, and whether the
// window point (x, y) is on it. For package telatest.
func (t *Tree) LockedAt(x, y float32) (locked, in bool) {
	if !t.lock.on {
		return false, false
	}
	hit, _ := t.hitTest(gfx.Point{X: x, Y: y})
	return true, hit != nil && isInside(hit, t.lock.el)
}
