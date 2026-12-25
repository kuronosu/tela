//go:build windows

package win32

import (
	"sync"
	"syscall"

	"golang.org/x/sys/windows"

	"github.com/kuronosu/tela/internal/platform"
)

// registry maps window handles to the Go objects behind them. Windows calls
// WndProc on the thread that owns the window, and several Backends may live
// on several threads, so the maps are guarded.
var registry = struct {
	mu       sync.RWMutex
	windows  map[uintptr]*Window
	backends map[uintptr]*Backend // message-only windows
	creating map[uint32]*Window   // per thread: the window inside CreateWindowExW
}{
	windows:  map[uintptr]*Window{},
	backends: map[uintptr]*Backend{},
	creating: map[uint32]*Window{},
}

func lookup(hwnd uintptr) (w *Window, b *Backend) {
	registry.mu.RLock()
	w, b = registry.windows[hwnd], registry.backends[hwnd]
	creating := w == nil && b == nil && len(registry.creating) > 0
	registry.mu.RUnlock()
	if creating {
		w = adopt(hwnd)
	}
	return w, b
}

// adopt registers a window that NewWindow is creating, at the first message
// CreateWindowExW sends it (WM_GETMINMAXINFO), so that the sizing messages
// sent during creation are answered for it (a frameless window's
// WM_NCCALCSIZE, the size limits). Only Tela windows use this window
// procedure, and a thread creates one at a time.
func adopt(hwnd uintptr) *Window {
	tid := windows.GetCurrentThreadId()
	registry.mu.Lock()
	defer registry.mu.Unlock()
	w := registry.creating[tid]
	if w == nil {
		return nil
	}
	delete(registry.creating, tid)
	w.hwnd = hwnd
	registry.windows[hwnd] = w
	return w
}

var (
	wndProcOnce sync.Once
	wndProcAddr uintptr
)

// wndProcPtr returns the stdcall function pointer of wndProc. The callback
// is created once: syscall.NewCallback allocates from a table of limited
// size that is never freed.
func wndProcPtr() uintptr {
	wndProcOnce.Do(func() { wndProcAddr = syscall.NewCallback(wndProc) })
	return wndProcAddr
}

// wndProc is the window procedure of every Tela window and of the
// message-only window. A message for a window that is not (yet, or any
// longer) registered, such as the ones sent while CreateWindowExW runs or
// DestroyWindow tears a window down, gets the default handling.
//
// A panic in the handler is recovered here, because it cannot unwind
// through the Windows frames above: the Backend records it, stops the loop,
// and Run raises it again.
func wndProc(hwnd, msg, wparam, lparam uintptr) (ret uintptr) {
	w, b := lookup(hwnd)
	if w != nil {
		b = w.b
	}
	if b == nil || b.failed {
		return defWindowProc(hwnd, msg, wparam, lparam)
	}
	defer func() {
		if r := recover(); r != nil {
			b.fail(r)
			ret = 0
		}
	}()
	if w == nil {
		return b.message(hwnd, uint32(msg), wparam, lparam)
	}
	ret = w.message(uint32(msg), wparam, lparam)
	if w.ptr.locked {
		w.lockAfter(uint32(msg), wparam)
	}
	// Run a pass for the events this message queued. Inside the modal loops
	// of DefWindowProc this is the only place that runs one; outside, it
	// saves a round trip through the message queue.
	if b.dirty {
		b.pump()
	}
	return ret
}

// message dispatches a window message. A case handles the message and
// returns its result; the default is DefWindowProc.
func (w *Window) message(msg uint32, wparam, lparam uintptr) uintptr {
	if keyTrace != nil && (msg >= wmKeyFirst && msg <= wmKeyLast || isIMEMessage(msg)) {
		t, _, _ := procGetMessageTime.Call()
		keyTrace("msg %#x wparam %#x lparam %#x time %d", msg, wparam, lparam, int32(t))
	}
	if w.creating {
		// Inside CreateWindowExW: the window is not in the loop yet.
		switch msg {
		case wmGetMinMaxInfo:
			w.onGetMinMaxInfo(lparam)
			return 0
		case wmNCCalcSize:
			if w.opts.Transparent && w.style&wsThickFrame != 0 {
				return 0 // all client area (transparentMessage)
			}
			if w.opts.Frameless && !w.opts.Transparent {
				w.onNCCalcSize(wparam, lparam)
				return 0
			}
		}
		return defWindowProc(w.hwnd, uintptr(msg), wparam, lparam)
	}
	if mouseDisarmsMenu(msg) {
		// A click (in the client area, on the frame or a side button) or
		// a wheel between Alt's press and release: Alt was not alone.
		w.integ.keys.reset()
	}
	if endsTouch(msg, wparam) {
		w.cancelTouch()
	}
	if w.ptr.locked {
		if r, done := w.lockMessage(msg, wparam, lparam); done {
			return r
		}
	}
	if w.overlay {
		// DWM's caption buttons over a TitleBarOverlay window
		// (overlay_windows.go).
		if r, done := w.overlayMessage(msg, wparam, lparam); done {
			return r
		}
	}
	if w.opts.Transparent {
		// A layered window and its click-through (transparent_windows.go).
		if r, done := w.transparentMessage(msg, wparam, lparam); done {
			return r
		}
	}
	if r, done := w.fingerMouse(msg, wparam, lparam); done {
		return r
	}
	if d := &w.b.desk; msg == d.badgeMessage && d.badgeButton != nil {
		d.badgeButton(w) // it has a new task bar button (badge_windows.go)
	} else if d.badgeDisplay != nil && (msg == wmDPIChanged || msg == wmDisplayChange || msg == wmSettingChange) {
		d.badgeDisplay()
	}
	switch msg {
	case wmClose:
		// The app decides: it answers with Window.Close.
		w.b.enqueue(w, platform.CloseRequestedEvent{})
		return 0
	case wmQueryEndSession:
		if w.unsaved {
			return 0 // no (unsaved_windows.go)
		}

	case wmDestroy:
		// Windows destroys the window on its own (Close unregisters it
		// first, so its own WM_DESTROY does not come here): the HWND is
		// still valid, as it is not at WM_NCDESTROY, and a renderer's
		// swapchain on it goes now (surface.go).
		w.surfaceGone()

	case wmNCDestroy:
		w.destroyed()

	case wmSize:
		// The state first (a WindowStateEvent before the ConfigureEvent of
		// the same change).
		m := w.osMetrics()
		w.updateState()
		w.b.reconfigure(w, m)
		return 0
	case wmMove:
		w.updateState()
		return 0
	case wmShowWindow:
		w.onShowWindow(lparam)

	case wmNCCalcSize:
		if w.opts.Frameless {
			w.onNCCalcSize(wparam, lparam)
			return 0
		}
	case wmNCHitTest:
		return w.onNCHitTest(lparam)
	case wmNCMouseMove:
		w.onNCMouseMove(wparam, lparam)
		// DefWindowProc too: Windows 11 opens the snap layouts flyout from
		// the hover of an HTMAXBUTTON.
	case wmNCMouseLeave:
		w.onMouseLeave(true)
	case wmNCLButtonDown, wmNCLButtonUp, wmNCLButtonDblClk, wmNCRButtonDown, wmNCRButtonUp, wmNCRButtonDblClk,
		wmNCMButtonDown, wmNCMButtonUp, wmNCMButtonDblClk:
		if w.onNCButton(msg, wparam, lparam) {
			return 0
		}
		if r, ok := w.captionPress(msg, wparam, lparam); ok {
			return r
		}
	case wmNCXButtonDown, wmNCXButtonUp, wmNCXButtonDblClk:
		if w.onNCButton(msg, wparam, lparam) {
			return 1 // TRUE, as WM_NCXBUTTON* requires
		}

	case wmDPIChanged:
		w.onDPIChanged(wparam, lparam)
		return 0

	case wmGetMinMaxInfo:
		w.onGetMinMaxInfo(lparam)
		return 0

	case wmNCPaint, wmNCUAHDrawCaption, wmNCUAHDrawFrame:
		// Without composition DefWindowProc would draw a classic caption
		// and frame over the client area of a frameless window; with it,
		// answering these messages is what makes it draw them (redraw.go).
		if w.opts.Frameless && !compositionEnabled() {
			return 0
		}
		if msg == wmNCPaint && w.darkBar() {
			// The default paint lays a light line under the dark bar.
			r := defWindowProc(w.hwnd, uintptr(msg), wparam, lparam)
			w.paintBarSeam()
			return r
		}
	case wmUAHDrawMenu:
		// The themed menu bar asks its window to paint it (menubar_dark.go).
		if w.onUAHDrawMenu(lparam) {
			return 1
		}
	case wmUAHDrawMenuItem:
		if w.onUAHDrawMenuItem(lparam) {
			return 1
		}
	case wmNCActivate:
		r := w.onNCActivate(wparam, lparam)
		w.paintBarSeam()
		return r
	case wmSetText, wmSetIcon:
		return w.defNoFramePaint(msg, wparam, lparam)

	case wmDwmCompositionChanged, wmThemeChanged:
		// DWM switched composition, or the session reloaded its theme (a
		// reconnect does): extend the frame again and repaint.
		r := defWindowProc(w.hwnd, uintptr(msg), wparam, lparam)
		w.frameChanged()
		return r
	case wmDisplayChange:
		clear(w.b.refreshes)
		w.repaint(true)
	case wmPowerBroadcast:
		w.onPowerBroadcast(wparam)

	case wmEraseBkgnd:
		// Present covers the whole client area; erasing would flash.
		return 1

	case wmPaint:
		w.onPaint()
		return 0

	case wmSetFocus:
		w.setFocused(true)
		return 0
	case wmKillFocus:
		w.setFocused(false)
		w.integ.keys.reset()
		return 0

	case wmKeyDown, wmSysKeyDown:
		// The system keys are swallowed: a lone Alt or F10 would enter the
		// menu loop, and Alt and a character beeps. A window with a menu
		// bar opens it from them itself (menuKeyDown, menuKeyUp, menuChar:
		// the app has already got the keys). Alt+F4 (close) and Alt+Space
		// (the window menu) are the exceptions. A window without the
		// keyboard focus (SetFocus(NULL) sends the keys to the active
		// window as system keys) reports nothing.
		if w.focused {
			if w.kbd.down(w.kenv, msg, wparam, lparam) {
				w.integ.keys.reset()
				return defWindowProc(w.hwnd, uintptr(msg), wparam, lparam)
			}
			w.menuKeyDown(wparam, lparam)
		} else if isSystemShortcut(msg, uint32(wparam&0xFF), lparam) {
			return defWindowProc(w.hwnd, uintptr(msg), wparam, lparam)
		}
		return 0
	case wmKeyUp, wmSysKeyUp:
		if w.focused {
			w.kbd.up(w.kenv, msg, wparam, lparam)
			w.menuKeyUp(wparam)
		}
		return 0
	case wmChar, wmSysChar:
		if !w.kbd.char(w.kenv, wparam) && msg == wmChar && w.focused {
			break // not a key's text: an IME result or an injected message
		}
		if msg == wmSysChar && w.focused {
			w.menuChar(wparam)
		}
		return 0 // WM_SYSCHAR for DefWindowProc would beep (no menu mnemonic)
	case wmDeadChar, wmSysDeadChar:
		w.kbd.deadChar(w.kenv)
		return 0
	case wmSysCommand:
		if swallowSysCommand(wparam, lparam, w.barActive()) {
			return 0
		}
	case wmCommand:
		if w.onMenuCommand(wparam, lparam) {
			return 0
		}
	case wmExitMenuLoop, wmExitSizeMove:
		// The system's modal loops swallow key releases.
		w.kbd.releaseStale(w.kenv)
		if msg == wmExitMenuLoop {
			w.menuLoopExited()
		}
	case wmInputLangChange:
		forgetLayouts()
		w.b.layoutChanged()
		// The IMEs of the new language may read other forms.
		w.ime.placed, w.ime.dirty = false, true
		w.b.dirty = true

	case wmIMESetContext, wmIMEStartComposition, wmIMEComposition, wmIMEEndComposition, wmIMEChar, wmIMERequest:
		if r, ok := w.imeMessage(msg, wparam, lparam); ok {
			return r
		}
	case wmSettingChange, wmDwmColorizationColorChanged, wmSysColorChange:
		w.b.settingsChanged()
		w.repaint(false)
	case wmDeviceChange:
		if wparam == dbtDevNodesChanged {
			w.b.settingsChanged()
		}

	case wmGetObject:
		// A UI Automation client asks for the window's root (ADR-246).
		if r, ok := w.onGetObject(wparam, lparam); ok {
			return r
		}
	case wmTelaAccess:
		w.onAccessActions()
		return 0

	case wmSetCursor:
		// The app's cursor over its content, including its own title bar
		// regions; Windows' cursors over the frame (resize arrows).
		if code := uintptr(loword(lparam)); code == htClient || (len(w.regions) > 0 && isAppHit(code) && w.cursorOverAppRegion()) {
			w.applyCursor()
			return 1
		}

	case wmPointerDown, wmPointerUpdate, wmPointerUp, wmPointerEnter, wmPointerLeave, wmPointerCaptureChanged,
		wmNCPointerDown, wmNCPointerUpdate, wmNCPointerUp:
		if w.onPointer(msg, wparam, lparam) {
			return 0
		}
	case wmMouseMove:
		w.onMouseMove(lparam)
		return 0
	case wmMouseLeave:
		w.onMouseLeave(false)
		return 0
	case wmLButtonDown, wmLButtonUp, wmRButtonDown, wmRButtonUp, wmMButtonDown, wmMButtonUp:
		w.onButton(msg, wparam, lparam)
		return 0
	case wmXButtonDown, wmXButtonUp:
		w.onButton(msg, wparam, lparam)
		return 1 // TRUE: the message was handled, as WM_XBUTTON* requires
	case wmMouseWheel, wmMouseHWheel:
		w.onWheel(msg, wparam, lparam)
		return 0
	case wmCaptureChanged:
		w.onCaptureLost()
		return 0
	case wmCancelMode:
		w.onCaptureLost()
	}
	return defWindowProc(w.hwnd, uintptr(msg), wparam, lparam)
}
