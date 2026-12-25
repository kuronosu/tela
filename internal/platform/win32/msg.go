package win32

import (
	"strings"

	"github.com/kuronosu/tela/internal/platform"
)

// Window message numbers and flags that the pure decoders below depend on.
// The rest of the messages live in the Windows-only files.
const (
	wmDestroy       = 0x0002
	wmMove          = 0x0003
	wmSize          = 0x0005
	sizeMinimized   = 1
	wmActivate      = 0x0006
	wmEnable        = 0x000A
	wmShowWindow    = 0x0018
	wmCancelMode    = 0x001F
	wmDisplayChange = 0x007E
	wmEnterMenuLoop = 0x0211
	wmEnterSizeMove = 0x0231
	wmDPIChanged    = 0x02E0

	wmKeyFirst    = 0x0100
	wmKeyDown     = 0x0100
	wmKeyUp       = 0x0101
	wmChar        = 0x0102
	wmDeadChar    = 0x0103
	wmSysKeyDown  = 0x0104
	wmSysKeyUp    = 0x0105
	wmSysChar     = 0x0106
	wmSysDeadChar = 0x0107
	wmKeyLast     = 0x0109 // WM_UNICHAR
	wmMouseMove   = 0x0200
	wmLButtonDown = 0x0201
	wmLButtonUp   = 0x0202
	wmRButtonDown = 0x0204
	wmRButtonUp   = 0x0205
	wmMButtonDown = 0x0207
	wmMButtonUp   = 0x0208
	wmMouseWheel  = 0x020A
	wmXButtonDown = 0x020B
	wmXButtonUp   = 0x020C
	wmLastButton  = 0x020D // WM_XBUTTONDBLCLK
	wmMouseHWheel = 0x020E
	xButton1      = 0x0001
	xButton2      = 0x0002
	wheelDelta    = 120 // one notch of a classic wheel
)

// loword returns the low 16 bits of a message parameter (LOWORD).
func loword(v uintptr) uint16 { return uint16(v) }

// hiword returns bits 16 to 31 of a message parameter (HIWORD).
func hiword(v uintptr) uint16 { return uint16(v >> 16) }

// pointFromLParam decodes the signed client coordinates that mouse messages
// carry in lParam (GET_X_LPARAM, GET_Y_LPARAM). They are signed: while the
// mouse is captured, positions left of or above the window are negative.
func pointFromLParam(lp uintptr) (x, y int) {
	return int(int16(loword(lp))), int(int16(hiword(lp)))
}

// buttonFromMessage maps a mouse button message to the platform button and
// whether it is a press. Windows reports the logical buttons (WM_LBUTTON* is
// the primary button even when the user swapped the buttons), which is what
// platform.ButtonPrimary means. ok is false for other messages and for
// unknown X buttons.
func buttonFromMessage(msg uint32, wparam uintptr) (btn platform.PointerButton, down, ok bool) {
	switch msg {
	case wmLButtonDown:
		return platform.ButtonPrimary, true, true
	case wmLButtonUp:
		return platform.ButtonPrimary, false, true
	case wmRButtonDown:
		return platform.ButtonSecondary, true, true
	case wmRButtonUp:
		return platform.ButtonSecondary, false, true
	case wmMButtonDown:
		return platform.ButtonMiddle, true, true
	case wmMButtonUp:
		return platform.ButtonMiddle, false, true
	case wmXButtonDown, wmXButtonUp:
		down = msg == wmXButtonDown
		switch hiword(wparam) {
		case xButton1:
			return platform.ButtonBack, down, true
		case xButton2:
			return platform.ButtonForward, down, true
		}
	}
	return platform.ButtonNone, false, false
}

// wheelSteps converts a WM_MOUSEWHEEL or WM_MOUSEHWHEEL wParam to wheel
// notches in the DOM sign convention: Windows reports "wheel rolled away
// from the user" (scroll up) and "rolled right" as positive deltas, so
// vertical steps are negated (positive Y scrolls toward the end of the
// content). Wheels with fine resolution and precision touchpads report
// deltas below 120, which become fractional steps. ok is false for other
// messages.
func wheelSteps(msg uint32, wparam uintptr) (steps platform.Point, ok bool) {
	delta := float32(int16(hiword(wparam))) / wheelDelta
	switch msg {
	case wmMouseWheel:
		return platform.Point{Y: -delta}, true
	case wmMouseHWheel:
		return platform.Point{X: delta}, true
	}
	return platform.Point{}, false
}

// wheelMods returns the modifiers of a wheel message, given the ones held and
// whether a Ctrl key is down, AltGr's fake one too. For the pinch of a precision
// touchpad Windows sends WM_MOUSEWHEEL with MK_CONTROL and presses no key, so
// GetKeyState does not know of it; Chromium takes the flag as Ctrl too
// (KeyStateFlags in ui/events/win/events_win_utils.cc).
func wheelMods(wparam uintptr, held platform.Modifiers, ctrlDown bool) platform.Modifiers {
	if wparam&mkControl != 0 && !ctrlDown {
		held |= platform.ModCtrl
	}
	return held
}

// modifiersFrom builds the platform modifier set from the state of the four
// shortcut keys.
func modifiersFrom(shift, ctrl, alt, super bool) platform.Modifiers {
	var m platform.Modifiers
	if shift {
		m |= platform.ModShift
	}
	if ctrl {
		m |= platform.ModCtrl
	}
	if alt {
		m |= platform.ModAlt
	}
	if super {
		m |= platform.ModSuper
	}
	return m
}

// modifiersFromState builds the platform modifier set from the state of the
// individual shortcut keys. On a layout with AltGr (altGrLayout), a held
// right Alt is AltGr and Windows holds a fake left Ctrl with it: neither is
// reported as Ctrl or Alt (ADR-050), so the right Alt does not count and the
// left Ctrl only counts when the right Alt is up, or when the window saw the
// press of that Ctrl (lctrlPressed: the fake one is never delivered). A left
// Ctrl that was already down when the window got the focus cannot be told
// from the fake one while AltGr is held.
func modifiersFromState(shift, lctrl, rctrl, lalt, ralt, super, altGrLayout, lctrlPressed bool) platform.Modifiers {
	altGr := altGrLayout && ralt
	return modifiersFrom(shift, rctrl || (lctrl && (!altGr || lctrlPressed)), lalt || (ralt && !altGr), super)
}

// sanitizeTitle makes a window title safe for the W functions: invalid
// UTF-8 becomes U+FFFD, and NUL characters, which would end the string
// early, are dropped.
func sanitizeTitle(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "")
}
