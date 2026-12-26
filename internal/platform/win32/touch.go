package win32

import (
	"image"
	"math"
	"slices"

	"github.com/kuronosu/tela/internal/platform"
)

// The pure half of fingers (touch_windows.go): what the WM_POINTER messages of
// touch screens say goes in as data, and the pointer events come out. See
// "Fingers" in the package documentation.

const (
	wmNCPointerUpdate       = 0x0241
	wmNCPointerDown         = 0x0242
	wmNCPointerUp           = 0x0243
	wmPointerUpdate         = 0x0245
	wmPointerDown           = 0x0246
	wmPointerUp             = 0x0247
	wmPointerEnter          = 0x0249
	wmPointerLeave          = 0x024A
	wmPointerCaptureChanged = 0x024C

	pointerInContact = 0x0004 // POINTER_FLAG_INCONTACT
	pointerPrimary   = 0x2000 // POINTER_FLAG_PRIMARY: it came down with no other finger on the screen
	pointerCanceled  = 0x8000 // POINTER_FLAG_CANCELED
)

// touchPoint is what a message says of one finger.
type touchPoint struct {
	id, flags uint32
	frame     uint32         // the report of the touch screen it is of, 0 if unknown
	pos       platform.Point // the app's logical pixels
	px        image.Point    // on the screen
}

// finger is a finger on the window, from its down to its up or a cancel.
type finger struct {
	touchPoint
	start image.Point // where it came down, on the screen
	// system: it came down on the frame or in a caption region, its messages
	// go to DefWindowProc, and the app hears nothing of it.
	system bool
}

// touchState is the fingers on a window.
type touchState struct {
	fingers []*finger
	last    *finger // the app's that came down or moved last
}

func (s *touchState) finger(id uint32) *finger {
	for _, f := range s.fingers {
		if f.id == id {
			return f
		}
	}
	return nil
}

func (s *touchState) drop(f *finger) {
	s.fingers = slices.DeleteFunc(s.fingers, func(g *finger) bool { return g == f })
	if s.last == f {
		s.last = nil
	}
}

// message handles a message of the finger p. system says, for a down, whether
// it is DefWindowProc's; frame is every finger that the touch screen reported
// with p. It reports whether the message ends here: DefWindowProc would make
// mouse messages and gestures of it.
func (s *touchState) message(msg uint32, p touchPoint, system bool, frame []touchPoint, emit func(platform.PointerEvent)) (done bool) {
	f := s.finger(p.id)
	if msg == wmPointerDown || msg == wmNCPointerDown {
		for _, g := range slices.Clone(s.fingers) {
			if g == f || p.flags&pointerPrimary != 0 {
				s.lose(g, emit) // its end never came: a move loop takes it
			}
		}
		f = &finger{touchPoint: p, start: p.px, system: system}
		s.fingers = append(s.fingers, f)
		if !system {
			s.last = f
			s.emit(f, platform.PointerEvent{Action: platform.PointerDown, Button: platform.ButtonPrimary, Buttons: platform.ButtonPrimary.Mask()}, emit)
		}
		return !system
	}
	end, canceled := fingerEnds(msg, p.flags)
	switch {
	case f == nil:
		// It hovers, or the app has had its cancel.
		return msg != wmNCPointerUpdate && msg != wmNCPointerUp
	case f.system:
		if end {
			s.drop(f)
		}
		return false
	case canceled:
		s.lose(f, emit)
	case end:
		s.drop(f)
		f.touchPoint = p
		s.emit(f, platform.PointerEvent{Action: platform.PointerUp, Button: platform.ButtonPrimary}, emit)
	default:
		// All the fingers of the report, for their moves to be queued
		// together. The others' own messages follow, and say the same.
		for _, q := range frame {
			g := s.finger(q.id)
			if g == nil || g.system || q.flags&(pointerInContact|pointerCanceled) != pointerInContact || q.frame != 0 && q.frame == g.frame {
				continue
			}
			moved := q.pos != g.pos // a finger at rest is reported too
			g.touchPoint = q
			if moved {
				s.last = g
				s.emit(g, platform.PointerEvent{Action: platform.PointerMove, Buttons: platform.ButtonPrimary.Mask()}, emit)
			}
		}
	}
	return true
}

// fingerEnds reports whether a message is the last one of a finger, and whether
// the system took it.
func fingerEnds(msg, flags uint32) (end, canceled bool) {
	switch {
	case msg == wmPointerCaptureChanged, msg == wmPointerLeave, flags&pointerCanceled != 0:
		return true, true
	case msg == wmPointerUp, msg == wmNCPointerUp:
		return true, false
	}
	return false, false
}

// cancel ends the app's fingers.
func (s *touchState) cancel(emit func(platform.PointerEvent)) {
	for _, f := range slices.Clone(s.fingers) {
		if !f.system {
			s.lose(f, emit)
		}
	}
}

func (s *touchState) lose(f *finger, emit func(platform.PointerEvent)) {
	s.drop(f)
	if !f.system {
		s.emit(f, platform.PointerEvent{Action: platform.PointerCancel}, emit)
	}
}

func (s *touchState) emit(f *finger, e platform.PointerEvent, emit func(platform.PointerEvent)) {
	e.ID, e.Pos = platform.PointerID(f.id), f.pos
	emit(e)
}

// endsTouch reports whether a message takes the fingers from the app: the
// window hides, or is disabled by a modal child or a dialog.
func endsTouch(msg uint32, wparam uintptr) bool {
	switch msg {
	case wmCancelMode:
		return true
	case wmEnable, wmShowWindow:
		return wparam == 0
	case wmSize:
		return wparam == sizeMinimized
	}
	return false
}

// touchPosition returns the place of a finger on the screen in pixels and their
// fractions: himetric, its place in the units of the device, whose area is dev
// and shows as display. It is px, the pixel that Windows says, where the two do
// not agree.
func touchPosition(px, himetric image.Point, dev, display image.Rectangle) vec {
	p := vec{float64(px.X), float64(px.Y)}
	if dev.Empty() || display.Empty() {
		return p
	}
	q := vec{
		float64(display.Min.X) + float64(himetric.X-dev.Min.X)*float64(display.Dx())/float64(dev.Dx()),
		float64(display.Min.Y) + float64(himetric.Y-dev.Min.Y)*float64(display.Dy())/float64(dev.Dy()),
	}
	if d := q.sub(p); math.Abs(d.x) > 1 || math.Abs(d.y) > 1 {
		return p
	}
	return q
}

// touchSignature is what GetMessageExtraInfo says of a mouse message that comes
// from a touch screen: 0xFF515700 in the bits of 0xFFFFFF00 for a pen or a
// finger, and 0x80 for the finger ("System Events and Mouse Messages").
const touchSignature = 0xFF515780

func fromTouch(extra uintptr) bool { return uint32(extra)&0xFFFFFF80 == touchSignature }

func fromPen(extra uintptr) bool { return uint32(extra)&0xFFFFFF80 == touchSignature&^0x80 }

// isPointingMessage reports whether msg is a move or a button of the mouse. The
// wheel is none, as in Chromium: a touchpad turns it.
func isPointingMessage(msg uint32) bool {
	return msg >= wmNCMouseMove && msg <= wmNCXButtonDblClk || msg >= wmMouseMove && msg <= wmLastButton && msg != wmMouseWheel
}

// absoluteCoord returns the coordinate of MOUSEEVENTF_ABSOLUTE for the pixel p
// of a screen of size pixels from origin: the first one that Windows takes back
// to p.
func absoluteCoord(p, origin, size int) int32 {
	size = max(size, 1)
	return int32((int64(min(max(p-origin, 0), size-1))*65536 + int64(size) - 1) / int64(size))
}
