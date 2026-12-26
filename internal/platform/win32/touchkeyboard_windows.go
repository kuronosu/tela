package win32

import (
	"image"
	"math"
	"sync"
	"time"
	"unsafe"
)

// The touch keyboard of Windows (ADR-437), as in Chromium
// (VirtualKeyboardControllerWin, OnScreenKeyboardDisplayManagerInputPane):
//
//   - It is asked for when a field has the focus and what the user last pressed
//     with was a finger or a pen, and again at a tap in a field that has it,
//     since the user may have closed it. A mouse asks for none, nor closes it.
//     Whether a hardware keyboard makes it needless is for TryShow to say:
//     Chromium has not looked for one since Windows 10 1803.
//   - It is let go when the field, or the window, loses the focus.
//   - The last request within 300 ms counts, or it would flicker when the focus
//     goes from a field to another.
//   - The calls wait for other processes and for this window's messages, so they
//     are not made on the UI thread. A single-threaded apartment without a message
//     loop would hang the programs that broadcast messages, so each call has a
//     thread of its own and leaves nothing behind.
//   - What the keyboard covers is not told to the app: the platform contract has
//     nothing for it.

const (
	inputPaneRuntimeClass  = "Windows.UI.ViewManagement.InputPane"
	iidStrInputPaneInterop = "75cf2c57-9195-4931-8332-f0b409e916af"
	iidStrInputPane        = "640ada70-06f3-4c87-a678-9829c9127c28"
	iidStrInputPane2       = "8a6b3f26-7090-4793-944c-c3f2cde26276" // Windows 10 1703

	vtInputPaneGetForWindow = 6 + 0 // IInputPaneInterop
	vtInputPaneOccludedRect = 6 + 4 // IInputPane
	vtInputPane2TryShow     = 6 + 0
	vtInputPane2TryHide     = 6 + 1

	tapSlop = 18 // logical pixels: gesture.TouchSlop
)

var touchKeyboardDelay = 300 * time.Millisecond // shorter in the tests

// touchKeyboard is the backend's side of it, on the UI thread.
type touchKeyboard struct {
	touched bool    // the last press was a finger's or a pen's
	w       *Window // has it for a field
	timer   *time.Timer
	calling sync.Mutex
}

// syncTouchKeyboard shows or hides the keyboard as the focus and the field of
// the window say.
func (w *Window) syncTouchKeyboard() {
	k := &w.b.touchKeyboard
	field := !w.Closed() && w.focused && w.ime.state != nil
	tapped := w.ime.tapped
	w.ime.tapped = false
	switch {
	case field && k.touched && (tapped || k.w != w):
		k.w = w
		k.ask(w.hwnd, true)
	case !field && k.w == w:
		k.w = nil
		k.ask(w.hwnd, false)
	}
}

func (k *touchKeyboard) ask(hwnd uintptr, show bool) {
	k.stop()
	k.timer = time.AfterFunc(touchKeyboardDelay, func() {
		k.calling.Lock()
		defer k.calling.Unlock()
		setTouchKeyboard(hwnd, show)
	})
}

func (k *touchKeyboard) stop() {
	if k.timer != nil {
		k.timer.Stop()
	}
}

// isTap reports whether a finger that goes up at end only tapped, and did not
// scroll: both are places on the screen.
func (w *Window) isTap(start, end image.Point) bool {
	d := end.Sub(start)
	return math.Hypot(float64(d.X), float64(d.Y)) <= tapSlop*w.scale()
}

// tapped says that a finger or a pen tapped the window: after the delivery pass,
// a field that has the focus asks for the keyboard.
func (w *Window) tapped() { w.ime.tapped, w.ime.dirty = true, true }

// mousePress notes a button of the mouse, or the mouse message that Windows makes
// of a pen.
func (w *Window) mousePress(msg uint32, extra uintptr) {
	switch msg {
	case wmLButtonDown, wmRButtonDown, wmMButtonDown, wmXButtonDown:
		w.b.touchKeyboard.touched = fromPen(extra)
	case wmLButtonUp:
		if fromPen(extra) {
			w.tapped()
		}
	}
}

// setTouchKeyboard shows or hides the keyboard for a window. It does nothing
// where Windows has none, or refuses. A variable, for the tests.
var setTouchKeyboard = func(hwnd uintptr, show bool) {
	if !winRTAvailable() {
		return
	}
	const roInitSingleThreaded = 0 // as Chromium's thread for it
	_ = onRoThread(roInitSingleThreaded, func() error {
		_, err := callInputPane(hwnd, show)
		return err
	})
}

// callInputPane calls TryShow or TryHide, and returns their answer.
func callInputPane(hwnd uintptr, show bool) (done bool, err error) {
	id := guidOf(iidStrInputPaneInterop)
	interop, err := activationFactory(inputPaneRuntimeClass, &id)
	if err != nil {
		return false, err
	}
	defer interop.release()
	id = guidOf(iidStrInputPane)
	var pane comObject
	if hr := interop.call(vtInputPaneGetForWindow, hwnd, uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&pane))); hr < 0 {
		return false, hresultError("InputPane.GetForWindow", hr)
	}
	defer pane.release()
	method := vtInputPane2TryHide
	if show {
		method = vtInputPane2TryShow
		var covered struct{ x, y, w, h float32 }
		if pane.call(vtInputPaneOccludedRect, uintptr(unsafe.Pointer(&covered))) >= 0 && covered.h > 0 {
			return true, nil // it shows already, and would flicker
		}
	}
	id = guidOf(iidStrInputPane2)
	pane2, hr := pane.query(&id)
	if hr < 0 {
		return false, hresultError("IInputPane2", hr)
	}
	defer pane2.release()
	var ok uint8
	if hr := pane2.call(method, uintptr(unsafe.Pointer(&ok))); hr < 0 {
		return false, hresultError("InputPane.TryShow or TryHide", hr)
	}
	return ok != 0, nil
}
