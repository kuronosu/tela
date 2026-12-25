package platform

import "time"

// PointerLockWindow is a [Window] that can lock the mouse: hide its pointer,
// hold it where it is and tell only how it moves, to turn a camera or to drag
// a value without an edge (contract v27, ADR-404). It is optional: the caller
// asks with a type assertion, and without it a lock is refused.
//
// While the lock is active:
//
//   - The motion comes as [PointerEvent]s with PointerMove, whose Pos is where
//     the pointer was when the lock began and whose Motion is the distance.
//     Moves that a backend joins into one add up their Motion.
//   - Presses, releases and [ScrollEvent]s come as always, with that Pos. There
//     is no enter nor leave.
//   - The cursor is not shown, whatever SetCursor says; the last shape set is
//     back with the pointer.
//
// The user can always leave: the backend ends the lock when the window loses
// the keyboard focus, before its [FocusEvent], and when it is hidden or closed.
// The layer above ends it with Escape (a browser does so itself, and gives no
// key event).
type PointerLockWindow interface {
	// LockPointer asks the system for the lock. A [PointerLockEvent] answers,
	// never inside the call: Locked when it is active, not Locked when it is
	// refused, as it is without the keyboard focus. A Wayland compositor may
	// never answer: the caller gives up with UnlockPointer. With a lock active
	// or asked for it does nothing. UI thread.
	LockPointer()
	// UnlockPointer ends the lock, or what was asked for, without an event:
	// the pointer is back where it was, or as near as the system allows. It does
	// nothing without one. An answer that was already on its way may still come,
	// and so may motion: the caller ignores them. UI thread.
	UnlockPointer()
}

// PointerLockEvent answers [PointerLockWindow].LockPointer, or tells that the
// system ended the lock.
type PointerLockEvent struct {
	Locked bool
	Time   time.Duration
}
