package headless

import "github.com/kuronosu/tela/internal/platform"

// lockState is the lock of a window's pointer. Guarded by b.mu.
type lockState struct {
	on     bool // asked for and granted
	refuse bool // RefusePointerLock
	at     platform.Point
}

// LockPointer grants the lock when the window has the focus and
// RefusePointerLock was not called: see platform.PointerLockWindow.
func (w *Window) LockPointer() {
	b := w.b
	b.mu.Lock()
	defer b.mu.Unlock()
	if w.WindowState.Closed() || w.lock.on {
		return
	}
	w.lock.on = w.focused && !w.lock.refuse
	w.lock.at = w.pointer
	b.loop.Enqueue(w, platform.PointerLockEvent{Locked: w.lock.on, Time: b.now()})
	b.signal()
}

// UnlockPointer: see platform.PointerLockWindow.
func (w *Window) UnlockPointer() {
	w.b.mu.Lock()
	defer w.b.mu.Unlock()
	w.lock.on = false
}

// PointerLocked reports whether the window has the pointer locked.
func (w *Window) PointerLocked() bool {
	w.b.mu.Lock()
	defer w.b.mu.Unlock()
	return w.lock.on
}

// RefusePointerLock makes the "system" refuse the locks asked for from now on,
// or grant them again.
func (w *Window) RefusePointerLock(refuse bool) {
	w.b.mu.Lock()
	defer w.b.mu.Unlock()
	w.lock.refuse = refuse
}

// EndPointerLock ends the lock as the system may do at any time.
func (w *Window) EndPointerLock() {
	w.b.mu.Lock()
	w.endLock()
	w.b.mu.Unlock()
	w.b.signal()
}

// endLock ends the lock and queues its event; b.mu must be held.
func (w *Window) endLock() {
	if w.lock.on {
		w.lock.on = false
		w.b.loop.Enqueue(w, platform.PointerLockEvent{Time: w.b.now()})
	}
}

// lockedPointer gives e the place where the pointer is locked, and reports
// whether there is nothing to deliver.
func (w *Window) lockedPointer(e *platform.PointerEvent) (drop bool) {
	w.b.mu.Lock()
	defer w.b.mu.Unlock()
	if !w.lock.on || e.Kind != platform.PointerMouse {
		if e.Motion != (platform.Point{}) {
			panic("headless: Inject(PointerEvent) with a Motion and no locked pointer; call LockPointer first (backends tell the motion only then)")
		}
		return false
	}
	e.Pos = w.lock.at
	return e.Action == platform.PointerEnter || e.Action == platform.PointerLeave
}
