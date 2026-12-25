//go:build windows

package win32

import (
	"image"
	"syscall"
	"unsafe"

	"github.com/kuronosu/tela/internal/platform"
)

// The pointer lock (ADR-404): raw mouse input for the motion, ClipCursor to
// hold the pointer and WM_SETCURSOR to hide it. See "Pointer lock" in the
// package documentation; the rules are in pointerlock.go. SDL's and winit's
// Windows backends were the references.

var _ platform.PointerLockWindow = (*Window)(nil)

var (
	procRegisterRawInputDevices = user32.NewProc("RegisterRawInputDevices")
	procGetRawInputData         = user32.NewProc("GetRawInputData")
	procClipCursor              = user32.NewProc("ClipCursor")
	procGetClipCursor           = user32.NewProc("GetClipCursor")
	procSetCursorPos            = user32.NewProc("SetCursorPos")
	procCreateCursor            = user32.NewProc("CreateCursor")
	procGetForegroundWindow     = user32.NewProc("GetForegroundWindow")
)

const (
	ridInput            = 0x10000003
	ridevRemove         = 0x00000001
	rimTypeMouse        = 0
	hidPageGeneric      = 0x01
	hidUsageMouse       = 0x02
	smCxCursor          = 13
	smCyCursor          = 14
	smCxScreen          = 0
	smCyScreen          = 1
	smXVirtualScreen    = 76
	smYVirtualScreen    = 77
	smCxVirtualScreen   = 78
	smCyVirtualScreen   = 79
	smRemoteSession     = 0x1000
	maxJoinedRawInputs  = 256
	rawInputHeaderBytes = unsafe.Sizeof(rawInputHeader{})
)

// Flags of RAWMOUSE.usFlags.
const (
	mouseMoveAbsolute   = 0x01 // lastX and lastY are a position, not a distance
	mouseVirtualDesktop = 0x02 // over all the monitors, not the primary one
)

// rawInputDevice is RAWINPUTDEVICE.
type rawInputDevice struct {
	usagePage, usage uint16
	flags            uint32
	target           uintptr
}

// rawInputHeader is RAWINPUTHEADER: 24 bytes, 16 on 32-bit Windows.
type rawInputHeader struct {
	typ, size uint32
	device    uintptr
	wParam    uintptr
}

// rawMouse is RAWMOUSE. Its first union is aligned to 4 bytes.
type rawMouse struct {
	flags                   uint16
	_                       uint16
	buttonFlags, buttonData uint16
	rawButtons              uint32
	lastX, lastY            int32
	extra                   uint32
}

// rawInput is RAWINPUT of a mouse, the only device the backend asks for.
type rawInput struct {
	rawInputHeader
	mouse rawMouse
}

// lockState is what a window needs to hold the pointer and to give it back.
// Whether there is a lock is pointerState.locked.
type lockState struct {
	from   point           // where the pointer was on the screen, and goes back to
	clip   image.Rectangle // the confinement set, empty before it
	remote bool            // a remote desktop session
	abs    absoluteMotion
	warps  int32
}

// rawBuffers are used for one message at a time.
type rawBuffers struct {
	input rawInput
	size  uint32
	msg   msg
}

// LockPointer: see platform.PointerLockWindow. A window can have the
// thread's focus while another program is in the foreground, whose pointer it
// must not take.
func (w *Window) LockPointer() {
	if w.Closed() || w.ptr.locked {
		return
	}
	fg, _, _ := procGetForegroundWindow.Call()
	ok := w.focused && fg == w.hwnd && w.startLock()
	w.answerLock(ok)
}

// UnlockPointer: see platform.PointerLockWindow.
func (w *Window) UnlockPointer() { w.stopLock() }

func (w *Window) answerLock(locked bool) {
	w.b.enqueue(w, platform.PointerLockEvent{Locked: locked, Time: w.b.Now()})
	if !w.b.pumping {
		w.b.notify() // called outside a pass and a message
	}
}

func (w *Window) startLock() bool {
	var from point
	if r, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&from))); r == 0 || !w.registerRawMouse(true) {
		return false
	}
	if w.opts.Transparent {
		w.setPassing(false)
	}
	w.lock = lockState{from: from}
	x, y := w.screenToApp(int(from.x), int(from.y))
	w.ptr.lock(logicalPoint(x, y, w.scale()))
	if !w.holdPointer() {
		w.stopLock()
		return false
	}
	w.applyCursor()
	return true
}

// endLock ends the lock on the system's side, and tells the app.
func (w *Window) endLock() {
	if w.ptr.locked {
		w.stopLock()
		w.answerLock(false)
	}
}

// freePointers makes room for a modal loop that needs the mouse and the
// fingers and that Windows does not announce with a message (a popup menu with
// TPM_NONOTIFY), or only once the dialog is there.
func (b *Backend) freePointers() {
	for _, w := range b.loop.Windows() {
		w.endLock()
		w.cancelTouch()
	}
}

// stopLock gives the pointer back. Every way out of a lock goes through it:
// what it does not undo stays on the user's desktop.
func (w *Window) stopLock() {
	if !w.ptr.locked {
		return
	}
	w.ptr.unlock()
	w.registerRawMouse(false)
	var cur rect
	if r, _, _ := procGetClipCursor.Call(uintptr(unsafe.Pointer(&cur))); r == 0 || clipIsOurs(cur.image(), w.lock.clip) {
		procClipCursor.Call(0)
	}
	procSetCursorPos.Call(uintptr(w.lock.from.x), uintptr(w.lock.from.y))
	w.lock = lockState{}
	// SetCursorPos brings a WM_MOUSEMOVE and a WM_SETCURSOR to the window that
	// is there now. If it is another one, the tracking armed here answers with
	// the WM_MOUSELEAVE that the lock kept from the app.
	w.tracking, w.ncTracking = false, false
	if w.ptr.inside {
		w.track(false)
		w.applyCursor()
	}
}

// registerRawMouse asks for the WM_INPUT messages of the mice, or for no
// more. The buttons and the wheel keep their own messages (no RIDEV_NOLEGACY).
func (w *Window) registerRawMouse(on bool) bool {
	d := rawInputDevice{usagePage: hidPageGeneric, usage: hidUsageMouse, target: w.hwnd}
	if !on {
		d.flags, d.target = ridevRemove, 0
	}
	r, _, _ := procRegisterRawInputDevices.Call(uintptr(unsafe.Pointer(&d)), 1, unsafe.Sizeof(d))
	return r != 0
}

// holdPointer confines the pointer (holdRect). It also puts it there.
func (w *Window) holdPointer() bool {
	l := &w.lock
	origin := w.appToScreen(image.Point{})
	area := image.Rectangle{Max: w.client}.Add(image.Pt(int(origin.x), int(origin.y)))
	from := image.Pt(int(l.from.x), int(l.from.y))
	over := from.In(area) && windowFromPoint(l.from) == w.hwnd && !w.osButtonAt(w.screenToApp(from.X, from.Y))
	l.remote = metric(smRemoteSession) != 0
	hold := holdRect(from, over, area.Intersect(monitorInfoOf(monitorFromWindow(w.hwnd)).monitor.image()), l.remote)
	if hold.Empty() {
		return false
	}
	c := rectFrom(hold)
	if r, _, _ := procClipCursor.Call(uintptr(unsafe.Pointer(&c))); r == 0 {
		return false
	}
	l.clip = hold
	return true
}

// lockAfter runs after every message of a window with a lock.
func (w *Window) lockAfter(msg uint32, wparam uintptr) {
	if movesHold(msg, wparam) && !w.holdPointer() {
		w.endLock()
	}
}

// lockMessage handles the messages that a lock answers differently, reporting
// whether it did.
func (w *Window) lockMessage(msg uint32, wparam, lparam uintptr) (uintptr, bool) {
	if endsLock(msg, wparam) {
		w.endLock()
		return 0, false
	}
	switch msg {
	case wmInput:
		w.onRawInput(lparam)
		// DefWindowProc too: it frees the input.
	case wmNCHitTest:
		// No caption, resize border or see-through pixel takes a press.
		return htClient, true
	case wmSetCursor:
		w.applyCursor()
		return 1, true
	case wmMouseMove:
		x, y := pointFromLParam(lparam)
		if p := clientToScreen(w.hwnd, image.Pt(x, y)); !image.Pt(int(p.x), int(p.y)).In(w.lock.clip) && !w.holdPointer() {
			// Windows drops the confinement without a message at times.
			w.endLock()
		}
		return 0, true
	case wmNCMouseMove:
		return 0, true
	case wmMouseLeave:
		w.tracking = false
		return 0, true
	case wmNCMouseLeave:
		w.ncTracking = false
		return 0, true
	}
	return 0, false
}

// onRawInput handles WM_INPUT and takes the ones that wait behind it, so that
// a fast mouse costs an event for each pass and not for each report. It stops
// at a button's, whose own message comes next. No report allocates (SyscallN).
func (w *Window) onRawInput(lparam uintptr) {
	var sum vec
	m := &w.b.raw.msg
	button := w.readRawInput(lparam, &sum)
	for i := 0; i < maxJoinedRawInputs && !button; i++ {
		// It may run a sent message, which may end the lock.
		r, _, _ := syscall.SyscallN(procPeekMessageW.Addr(), uintptr(unsafe.Pointer(m)), w.hwnd, wmInput, wmInput, pmRemove)
		if r == 0 {
			break
		}
		wp, lp := m.wParam, m.lParam
		button = w.readRawInput(lp, &sum)
		defWindowProc(w.hwnd, wmInput, wp, lp)
	}
	if w.ptr.locked && sum != (vec{}) {
		w.mods = w.modifiers()
		w.ptr.motion(platform.Point{X: float32(sum.x), Y: float32(sum.y)}, w.emitFn)
	}
}

// readRawInput adds the distance of a WM_INPUT to sum, and reports whether a
// button changed with it.
func (w *Window) readRawInput(lparam uintptr, sum *vec) (button bool) {
	b := &w.b.raw
	b.size = uint32(unsafe.Sizeof(b.input))
	n, _, _ := syscall.SyscallN(procGetRawInputData.Addr(), lparam, ridInput, uintptr(unsafe.Pointer(&b.input)), uintptr(unsafe.Pointer(&b.size)), rawInputHeaderBytes)
	in := &b.input
	if int32(n) <= 0 || in.typ != rimTypeMouse || !w.ptr.locked || fromTouch(uintptr(in.mouse.extra)) {
		return false
	}
	d := vec{float64(in.mouse.lastX), float64(in.mouse.lastY)}
	if in.mouse.flags&mouseMoveAbsolute != 0 {
		p := absolutePoint(in.mouse.lastX, in.mouse.lastY, screenOf(&in.mouse))
		d = w.lock.abs.move(in.device, p)
		if w.lock.remote && nearEdge(p, w.lock.clip) {
			w.recenter()
		}
		d.x, d.y = d.x/w.scale(), d.y/w.scale()
	}
	sum.x += d.x
	sum.y += d.y
	return in.mouse.buttonFlags != 0
}

// recenter gives a remote pointer room to go on: it is the client's, which
// sends positions and stops at the edge of its screen. The client ignores a
// position equal to the last one it was sent (SDL), so they alternate.
func (w *Window) recenter() {
	l := &w.lock
	l.warps++
	c := l.clip.Min.Add(l.clip.Size().Div(2))
	c.X += int(l.warps & 1)
	procSetCursorPos.Call(uintptr(c.X), uintptr(c.Y))
	l.abs.warped(vec{float64(c.X), float64(c.Y)})
}

// screenOf returns the screen that the absolute position of m is over.
func screenOf(m *rawMouse) image.Rectangle {
	if m.flags&mouseVirtualDesktop == 0 {
		return image.Rect(0, 0, metric(smCxScreen), metric(smCyScreen))
	}
	origin := image.Pt(metric(smXVirtualScreen), metric(smYVirtualScreen))
	return image.Rectangle{Min: origin, Max: origin.Add(image.Pt(metric(smCxVirtualScreen), metric(smCyVirtualScreen)))}
}

func metric(index uintptr) int {
	r, _, _ := procGetSystemMetrics.Call(index)
	return int(int32(r))
}

// lockCursor returns the cursor of a lock: none, or in a remote session a
// blank one, since without a cursor the client ignores SetCursorPos (SDL).
func (b *Backend) lockCursor(remote bool) uintptr {
	if !remote {
		return 0
	}
	if b.blank == 0 {
		cx, cy := metric(smCxCursor), metric(smCyCursor)
		n := (cx + 15) / 16 * 2 * cy
		and, xor := make([]byte, n), make([]byte, n)
		for i := range and {
			and[i] = 0xFF
		}
		b.blank, _, _ = procCreateCursor.Call(b.hinst, 0, 0, uintptr(cx), uintptr(cy), uintptr(unsafe.Pointer(&and[0])), uintptr(unsafe.Pointer(&xor[0])))
	}
	return b.blank
}
