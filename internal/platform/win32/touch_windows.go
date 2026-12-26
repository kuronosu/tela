//go:build windows

package win32

import (
	"image"
	"syscall"
	"unsafe"

	"github.com/kuronosu/tela/internal/platform"
)

// Fingers (ADR-410): the calls behind touch.go. Chromium's HWNDMessageHandler
// was the reference.

var (
	procGetPointerInfo        = user32.NewProc("GetPointerInfo")
	procGetPointerFrameInfo   = user32.NewProc("GetPointerFrameInfo")
	procGetPointerDeviceRects = user32.NewProc("GetPointerDeviceRects")
	procGetMessageExtraInfo   = user32.NewProc("GetMessageExtraInfo")
)

const ptTouch = 2 // PT_TOUCH

// pointerInfo is POINTER_INFO.
type pointerInfo struct {
	pointerType, id, frame, flags uint32
	device, target                uintptr
	pixel, himetric               point // predicted
	pixelRaw, himetricRaw         point
	time, history                 uint32
	inputData                     int32
	keyStates                     uint32
	performanceCount              uint64
	buttonChange                  int32
	_                             uint32 // C aligns it to 8 bytes on 32-bit Windows too
}

// readPointers fills buf with what Windows knows of the pointer id, or of all
// the pointers of its report, and returns how many there are, 0 if it knows
// nothing. A variable, for the tests: there is no touch screen in them.
var readPointers = func(id uint32, report bool, buf []pointerInfo) int {
	if report && available(procGetPointerFrameInfo) {
		n := uint32(len(buf))
		if r, _, _ := procGetPointerFrameInfo.Call(uintptr(id), uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&buf[0]))); r != 0 {
			return min(int(n), len(buf))
		}
	}
	if r, _, _ := procGetPointerInfo.Call(uintptr(id), uintptr(unsafe.Pointer(&buf[0]))); r == 0 {
		return 0
	}
	return 1
}

// onPointer handles a WM_POINTER message, and reports whether it is of a finger
// of the app's: DefWindowProc must not see it. The other pointers, pens, become
// the mouse messages that DefWindowProc makes.
func (w *Window) onPointer(msg uint32, wparam, lparam uintptr) bool {
	b := w.b
	id := uint32(loword(wparam))
	drag := b.integ.drag
	if drag != nil && (drag.w != w || !drag.touch || drag.finger != id) {
		drag = nil
	}
	infos := b.pointers[:]
	infos = infos[:readPointers(id, msg == wmPointerUpdate || msg == wmNCPointerUpdate, infos)]
	switch {
	case len(infos) == 0 && drag == nil && w.touch.finger(id) == nil,
		len(infos) > 0 && infos[0].pointerType != ptTouch:
		return false
	}
	nonClient := msg >= wmNCPointerUpdate && msg <= wmNCPointerUp
	x, y := pointFromLParam(lparam)
	p := touchPoint{id: id, flags: pointerInContact, px: image.Pt(x, y), pos: w.touchPos(vec{float64(x), float64(y)})}
	if !nonClient {
		p.flags = uint32(hiword(wparam))
	}
	frame := make([]touchPoint, 0, len(infos))
	for i := range infos {
		q := w.touchPoint(&infos[i])
		frame = append(frame, q)
		if q.id == id {
			p = q
		}
	}
	if len(frame) == 0 {
		frame = append(frame, p)
	}
	if (msg == wmPointerDown || msg == wmNCPointerDown) && p.flags&pointerPrimary != 0 {
		b.touchKeyboard.touched = true
		b.abortFingerDrag(nil) // its finger is up, and nobody said so
		if !b.fingerCursor.on {
			b.fingerCursor.set() // where the mouse rests
		}
	}
	if drag != nil {
		b.dragFingerMoved(drag, msg, p)
		return true
	}
	system := false
	if nonClient {
		ax, ay := w.screenToApp(p.px.X, p.px.Y)
		system = !w.appButtonAt(uintptr(hiword(wparam)), ax, ay)
	}
	if f := w.touch.finger(id); msg == wmPointerUp && f != nil && !f.system && w.isTap(f.start, p.px) {
		w.tapped()
	}
	w.mods = w.modifiers()
	return w.touch.message(msg, p, system, frame, w.touchEvent)
}

func (w *Window) touchPoint(in *pointerInfo) touchPoint {
	px, hi := image.Pt(int(in.pixelRaw.x), int(in.pixelRaw.y)), image.Pt(int(in.himetricRaw.x), int(in.himetricRaw.y))
	var dev, display rect
	if in.device != 0 && available(procGetPointerDeviceRects) {
		procGetPointerDeviceRects.Call(in.device, uintptr(unsafe.Pointer(&dev)), uintptr(unsafe.Pointer(&display)))
	}
	return touchPoint{id: in.id, flags: in.flags, frame: in.frame, px: px, pos: w.touchPos(touchPosition(px, hi, dev.image(), display.image()))}
}

// touchPos converts a place on the screen to the app's logical pixels.
func (w *Window) touchPos(p vec) platform.Point {
	o := w.appToScreen(image.Point{})
	return platform.Point{X: float32((p.x - float64(o.x)) / w.scale()), Y: float32((p.y - float64(o.y)) / w.scale())}
}

func (w *Window) touchEvent(e platform.PointerEvent) {
	e.Kind, e.Mods, e.Time = platform.PointerTouch, w.mods, w.b.Now()
	w.b.queuePointer(w, e)
}

// cancelTouch ends the app's fingers on the window. What they do afterwards
// ends in onPointer.
func (w *Window) cancelTouch() {
	if len(w.touch.fingers) == 0 {
		return
	}
	w.mods = w.modifiers()
	w.touch.cancel(w.touchEvent)
	if !w.b.pumping {
		w.b.notify()
	}
}

// fingerCursor is where the cursor was when a finger came down, or where one
// brought it.
type fingerCursor struct {
	on bool
	at point
}

// fingerMouse keeps from the app the mouse messages that come from a finger,
// reporting whether it handled the message. They are the ones that
// DefWindowProc makes of a finger on the frame or in a caption region, which
// move the cursor too, so what a mouse does there works (captionPress), and
// ours during a drag. Windows also sends a WM_MOUSEMOVE without the mark when
// what is under the cursor changes, or a finger comes down: a move to where the
// cursor was then, or where the finger left it, is not the mouse's.
func (w *Window) fingerMouse(msg uint32, wparam, lparam uintptr) (uintptr, bool) {
	if !isPointingMessage(msg) {
		return 0, false
	}
	c := &w.b.fingerCursor
	client := msg >= wmMouseMove
	extra, _, _ := syscall.SyscallN(procGetMessageExtraInfo.Addr())
	if !fromTouch(extra) {
		w.mousePress(msg, extra)
		if !c.on {
			return 0, false
		}
		at := image.Pt(pointFromLParam(lparam))
		p := point{int32(at.X), int32(at.Y)}
		if client {
			p = clientToScreen(w.hwnd, at)
		}
		c.on = p == c.at && (msg == wmMouseMove || msg == wmNCMouseMove)
		if !c.on {
			return 0, false
		}
	} else {
		c.set()
	}
	if client {
		return 0, true
	}
	if x, y := w.screenPointToApp(lparam); msg != wmNCMouseMove && w.appButtonAt(uintptr(loword(wparam)), x, y) {
		return 0, true // DefWindowProc would draw the classic buttons
	}
	ret, ok := w.captionPress(msg, wparam, lparam)
	if ok {
		c.set() // the finger moved the window
		return ret, true
	}
	ret = defWindowProc(w.hwnd, uintptr(msg), wparam, lparam)
	if msg != wmNCMouseMove {
		c.set() // or sized it
	}
	return ret, true
}

func (c *fingerCursor) set() {
	r, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&c.at)))
	c.on = r != 0
}
