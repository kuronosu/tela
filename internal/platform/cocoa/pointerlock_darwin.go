//go:build darwin

package cocoa

import (
	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/platform"
)

// The lock of the mouse (ADR-404). The window server stops moving the cursor
// with the mouse (CGAssociateMouseAndMouseCursorPosition), and AppKit's moves
// and drags go on, to the view under the cursor, with the distance in deltaX
// and deltaY. It is the accelerated one, y down, as SDL, GLFW and Chromium read
// it. The window server knows of no lock, so every way out ends it here:
//
//   - The window is no longer the key one, which is also another app, a sheet
//     or a panel in front (setFocused).
//   - The window goes to the Dock, is hidden or closes; the app is hidden.
//   - A menu opens, with the keyboard: its loop would take a mouse without a
//     cursor.
//
// CGWarpMouseCursorPosition holds the mouse still for a quarter of a second,
// unless the mouse and the cursor are associated right after it (GLFW, SDL).

var _ platform.PointerLockWindow = (*Window)(nil)

var plsel = struct{ deltaX, deltaY, currentRunLoop, currentMode, note darwin.SEL }{
	deltaX:         darwin.Sel("deltaX"),
	deltaY:         darwin.Sel("deltaY"),
	currentRunLoop: darwin.Sel("currentRunLoop"),
	currentMode:    darwin.Sel("currentMode"),
	note:           darwin.Sel("endPointerLock:"),
}

// LockPointer: see platform.PointerLockWindow. It is also refused while a menu
// is open or the user resizes the window.
func (w *Window) LockPointer() {
	if w.Closed() || w.lock.on {
		return
	}
	pool := darwin.PoolPush()
	defer darwin.PoolPop(pool)
	locked := w.focused && w.shown && !w.minimized && !tracking() && w.lockMouse()
	w.b.enqueue(w, platform.PointerLockEvent{Locked: locked, Time: w.b.Now()})
}

// UnlockPointer: see platform.PointerLockWindow.
func (w *Window) UnlockPointer() { w.endLock(false) }

// tracking reports whether AppKit runs a loop of its own for the mouse.
func tracking() bool {
	mode := darwin.Send(darwin.SendClass(app.runLoop, plsel.currentRunLoop), plsel.currentMode)
	return mode != 0 && darwin.GoString(mode) == trackingMode
}

// trackingMode is the name of a constant of AppKit and its value.
const trackingMode = "NSEventTrackingRunLoopMode"

func (w *Window) lockMouse() bool {
	w.setPassing(false) // a transparent window (transparent_darwin.go)
	p, _ := w.cursorInView()
	b := darwin.SendRect(w.view, sel.bounds)
	rest := w.lock.begin(p, platform.Size{W: float32(b.Size.Width), H: float32(b.Size.Height)}, w.b.Now())
	w.lockWarped = rest != p
	if w.lockWarped {
		w.warpCursor(rest)
	}
	if darwin.CGAssociateMouseAndMouseCursorPosition(false) != 0 {
		w.endLock(false)
		return false
	}
	w.updateCursorHidden()
	return true
}

// endLock ends the lock, and tells the app if tell.
func (w *Window) endLock(tell bool) {
	if !w.lock.on {
		return
	}
	pool := darwin.PoolPush()
	defer darwin.PoolPop(pool)
	if tell {
		w.b.enqueue(w, platform.PointerLockEvent{Time: w.b.Now()})
	}
	w.lock.end(&w.ptr, func(pe platform.PointerEvent) {
		pe.Kind, pe.Time = platform.PointerMouse, w.b.Now()
		w.b.enqueue(w, pe)
	})
	if w.lockWarped {
		w.warpCursor(w.lock.from)
	}
	darwin.CGAssociateMouseAndMouseCursorPosition(true)
	w.updateCursorHidden()
}

// warpCursor moves the cursor to p, in the view's points.
func (w *Window) warpCursor(p platform.Point) {
	in := darwin.SendPoint(w.view, isel.convertPointToView, darwin.CGPoint{X: float64(p.X), Y: float64(p.Y)}, darwin.ID(0))
	screen := darwin.SendPoint(w.ns, isel.convertToScreen, in)
	darwin.CGWarpMouseCursorPosition(darwin.CGPoint{X: screen.X, Y: primaryTop() - screen.Y})
	darwin.CGAssociateMouseAndMouseCursorPosition(true)
}

// lockedMove handles a move or a drag while the mouse is locked.
func (w *Window) lockedMove(ev darwin.ID) {
	d := platform.Point{X: float32(darwin.SendFloat(ev, plsel.deltaX)), Y: float32(darwin.SendFloat(ev, plsel.deltaY))}
	w.lock.motion(d, w.ptr.held, w.b.eventTime(ev), w.emitter(ev))
}

// wheelPos is where a scroll or a pinch is.
func (w *Window) wheelPos(ev darwin.ID) platform.Point {
	if w.lock.on {
		return w.lock.at
	}
	return w.eventPos(ev)
}

// lockNotes are the notifications that end a lock (settings_darwin.go has the
// observer).
func lockNotes() []darwin.ID {
	return []darwin.ID{
		appKitName("NSApplicationDidHideNotification"),
		appKitName("NSApplicationDidResignActiveNotification"),
		appKitName("NSMenuDidBeginTrackingNotification"),
	}
}

func (b *Backend) endLocks() {
	for _, w := range b.loop.Windows() {
		w.endLock(true)
	}
	b.pump()
}
