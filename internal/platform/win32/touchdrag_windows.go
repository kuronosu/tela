//go:build windows

package win32

import (
	"image"
	"unsafe"
)

// Drags with a finger (ADR-410).
//
// DoDragDrop follows the mouse and "does not support" a finger: its
// documentation asks to start it from the mouse messages that DefWindowProc
// makes, but then the app has no finger. So, as Chromium does, the finger of a
// drag moves the mouse with SendInput, with the primary button held from the
// start to its end. OLE has the capture and gets those messages; the mark
// keeps any other from the app (fingerMouse).

var procSendInput = user32.NewProc("SendInput")

// mouseInput is MOUSEINPUT, and mouseInputRec INPUT, whose largest member it is.
type mouseInput struct {
	dx, dy          int32
	data, flags, tm uint32
	extra           uintptr
}

type mouseInputRec struct {
	typ uint32
	mi  mouseInput
}

const (
	inputMouse            = 0
	mouseeventfMove       = 0x0001
	mouseeventfLeftDown   = 0x0002
	mouseeventfLeftUp     = 0x0004
	mouseeventfRightDown  = 0x0008
	mouseeventfRightUp    = 0x0010
	mouseeventfVirtualDsk = 0x4000
	mouseeventfAbsolute   = 0x8000

	smSwapButton = 23
)

func (b *Backend) moveMouse(p image.Point, flags uint32) bool {
	origin := image.Pt(metric(smXVirtualScreen), metric(smYVirtualScreen))
	in := mouseInputRec{typ: inputMouse, mi: mouseInput{
		dx:    absoluteCoord(p.X, origin.X, metric(smCxVirtualScreen)),
		dy:    absoluteCoord(p.Y, origin.Y, metric(smCyVirtualScreen)),
		flags: flags | mouseeventfMove | mouseeventfAbsolute | mouseeventfVirtualDsk,
		extra: touchSignature,
	}}
	n, _, _ := procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	b.fingerCursor = fingerCursor{true, point{int32(p.X), int32(p.Y)}}
	return n == 1
}

// pressForDrag presses the button for the finger of d, before DoDragDrop: where
// it came down, for the press to be the window's and not another program's, that
// the finger may be over by now. It reports false if the window is not there
// any more, the finger is up already, or Windows refuses the input.
func (b *Backend) pressForDrag(d *outgoingDrag) bool {
	if d.lifted || windowFromPoint(point{int32(d.start.X), int32(d.start.Y)}) != d.w.hwnd {
		return false
	}
	down := uint32(mouseeventfLeftDown)
	if metric(smSwapButton) != 0 {
		down = mouseeventfRightDown // the primary one
	}
	d.pressed = b.moveMouse(d.start, down)
	if d.pressed {
		b.moveMouse(d.at, 0) // DoDragDrop waits for a move
	}
	return d.pressed
}

// releaseForDrag lets the button go. Every way out of a drag with a finger goes
// through it: a button left pressed stays so on the user's desktop.
func (b *Backend) releaseForDrag(d *outgoingDrag) {
	if d == nil || !d.pressed {
		return
	}
	d.pressed = false
	up := uint32(mouseeventfLeftUp)
	if metric(smSwapButton) != 0 {
		up = mouseeventfRightUp
	}
	b.moveMouse(d.at, up)
}

// abortFingerDrag cancels the drag with a finger that started in w (nil: in any
// window), whose messages will not come any more. One whose finger is up drops:
// the WM_POINTERLEAVE after WM_POINTERUP comes before OLE asks.
func (b *Backend) abortFingerDrag(w *Window) {
	if d := b.integ.drag; d != nil && d.touch && !d.lifted && (w == nil || d.w == w) {
		d.lifted, d.aborted = true, true
		b.releaseForDrag(d)
	}
}

// dragFingerMoved follows the finger of the drag d.
func (b *Backend) dragFingerMoved(d *outgoingDrag, msg uint32, p touchPoint) {
	end, canceled := fingerEnds(msg, p.flags)
	switch {
	case canceled:
		b.abortFingerDrag(d.w)
	case end:
		d.lifted, d.at = true, p.px
		b.releaseForDrag(d)
	case p.px != d.at && !d.lifted:
		d.at = p.px
		if d.pressed {
			b.moveMouse(p.px, 0)
		}
	}
}
