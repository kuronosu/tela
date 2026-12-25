//go:build linux

package wayland

import (
	"time"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/wayland/protocols"
)

// The pointer lock (platform.PointerLockWindow, ADR-404):
// zwp_pointer_constraints_v1 holds the pointer, zwp_relative_pointer_v1 tells
// its motion. Both objects live as long as the lock, or the wait for it.
//
//   - The constraint is oneshot: once the compositor ends the lock, it must not
//     come back by itself when the pointer returns, as a persistent one does.
//   - A surface has at most one constraint per seat: a second one is a protocol
//     error (already_constrained), even while the first waits.
//   - No set_cursor_position_hint: it is for a client that draws a cursor of its
//     own elsewhere. Without it the compositor leaves the pointer where it held
//     it, which is what the contract asks, and no commit is needed.
//   - The leave of the seat's pointer or keyboard ends the lock too: it may come
//     before unlocked, which may not come at all when only the keyboard went, to
//     a launcher.

const (
	pointerConstraintsVersion = 1
	relativePointerVersion    = 1
)

var _ platform.PointerLockWindow = (*Window)(nil)

// lockGlobals are the two managers, nil without them, with the names of their
// globals.
type lockGlobals struct {
	constraints     *protocols.ZwpPointerConstraintsV1
	relative        *protocols.ZwpRelativePointerManagerV1
	constraintsName uint32
	relativeName    uint32
}

// lockGlobalRemoved ends the locks when the compositor withdraws one of the globals.
func (b *Backend) lockGlobalRemoved(name uint32) {
	g := &b.locks
	switch {
	case g.constraints != nil && name == g.constraintsName:
		b.endLocks()
		g.constraints.Destroy()
		g.constraints = nil
	case g.relative != nil && name == g.relativeName:
		b.endLocks()
		g.relative.Destroy()
		g.relative = nil
	}
}

func (b *Backend) endLocks() {
	for _, w := range b.loop.Windows() {
		w.endLock()
	}
}

// pointerLock is a window's lock, asked for or active (pointerState.locked of
// its seat).
type pointerLock struct {
	s      *seat
	locked *protocols.ZwpLockedPointerV1
	motion *protocols.ZwpRelativePointerV1
}

// LockPointer: see platform.PointerLockWindow. The seat is the one whose pointer
// is over the window.
func (w *Window) LockPointer() {
	b := w.b
	if w.Closed() || w.lock != nil {
		return
	}
	s := w.lockSeat()
	if s == nil || b.locks.constraints == nil || b.locks.relative == nil {
		b.enqueue(w, platform.PointerLockEvent{Time: b.Now()})
		return
	}
	l := &pointerLock{s: s}
	w.lock = l
	l.motion = b.locks.relative.GetRelativePointer(s.pointer)
	l.motion.SetRelativeMotionHandler(func(e protocols.ZwpRelativePointerV1RelativeMotionEvent) {
		us := uint64(e.UtimeHi)<<32 | uint64(e.UtimeLo)
		s.ptr.relative(e.DxUnaccel, e.DyUnaccel, b.eventTime(uint32(us/1000)))
	})
	l.locked = b.locks.constraints.LockPointer(w.surface, s.pointer, nil, protocols.ZwpPointerConstraintsV1LifetimeOneshot)
	l.locked.SetLockedHandler(func(protocols.ZwpLockedPointerV1LockedEvent) { w.lockGranted() })
	l.locked.SetUnlockedHandler(func(protocols.ZwpLockedPointerV1UnlockedEvent) { w.endLock() })
}

// lockSeat returns the seat that can lock its pointer to the window: it is over
// it, neither a drag nor the compositor (a caption press) has it, and the
// seat's keyboard, if any, is in the window. Else nil.
func (w *Window) lockSeat() *seat {
	if !w.focused {
		return nil
	}
	for _, s := range w.b.seats {
		if s.pointer != nil && s.ptr.focus == w && !s.ptr.taken && s.ptr.osHeld == 0 && (s.kbd == nil || s.kbd.focus == w) {
			return s
		}
	}
	return nil
}

// lockGranted is the compositor's locked event.
func (w *Window) lockGranted() {
	b, s := w.b, w.lock.s
	s.flushPointer() // what came before is not the lock's
	// A press of the compositor's (a caption) while the answer was on its way:
	// its release is dropped as one that the app never saw pressed.
	s.ptr.osHeld, s.ptr.captionPending, s.ptr.edge = 0, false, 0
	w.endResize()
	s.ptr.locked = true
	s.applyCursor(w.cursor) // hides it
	b.enqueue(w, platform.PointerLockEvent{Locked: true, Time: b.Now()})
}

// UnlockPointer: see platform.PointerLockWindow.
func (w *Window) UnlockPointer() {
	l := w.lock
	if l == nil {
		return
	}
	w.lock = nil
	l.locked.Destroy()
	l.motion.Destroy()
	s := l.s
	if !s.ptr.locked {
		return // only asked for
	}
	s.flushPointer()
	s.ptr.locked = false
	s.ptr.edge = w.resizeEdgeAt(s.ptr.pos)
	s.applyCursor(s.cursorFor(w))
}

// endLock ends the lock, or refuses what was asked for, and tells the app.
func (w *Window) endLock() {
	if w.lock == nil {
		return
	}
	w.UnlockPointer()
	w.b.enqueue(w, platform.PointerLockEvent{Time: w.b.Now()})
}

// endLock ends the lock of the seat to w, which may be nil.
func (s *seat) endLock(w *Window) {
	if w != nil && w.lock != nil && w.lock.s == s {
		w.endLock()
	}
}

// relative adds a motion of the locked pointer to those of the frame.
func (p *pointerState) relative(dx, dy float64, t time.Duration) {
	if !p.locked || dx == 0 && dy == 0 {
		return
	}
	p.moved[0] += dx
	p.moved[1] += dy
	p.movedAt, p.hasMoved = t, true
}

// emitMotion emits the motion added up by relative, as one event.
func (p *pointerState) emitMotion() {
	if !p.hasMoved {
		return
	}
	e := p.event(platform.PointerMove, platform.ButtonNone, p.movedAt)
	e.Motion = platform.Point{X: float32(p.moved[0]), Y: float32(p.moved[1])}
	p.moved, p.hasMoved = [2]float64{}, false
	p.out = append(p.out, windowEvent{p.focus, e})
}

// flushMotion queues the motion that no wl_pointer.frame followed in what was
// read: the protocol does not say that a frame comes after a relative_motion.
func (b *Backend) flushMotion() {
	for _, s := range b.seats {
		if s.ptr.hasMoved && len(s.ptr.out) == 0 {
			s.ptr.emitMotion()
			b.enqueue(s.ptr.out[0].w, s.ptr.out[0].ev)
			s.ptr.out = nil
		}
	}
}
