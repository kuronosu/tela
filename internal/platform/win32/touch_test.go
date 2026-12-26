package win32

import (
	"fmt"
	"image"
	"math"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

type touchLog []string

func (l *touchLog) emit(e platform.PointerEvent) {
	name := map[platform.PointerAction]string{platform.PointerMove: "move", platform.PointerDown: "down",
		platform.PointerUp: "up", platform.PointerCancel: "cancel"}[e.Action]
	*l = append(*l, fmt.Sprintf("%s %d %v,%v %d/%d", name, e.ID, e.Pos.X, e.Pos.Y, e.Button, e.Buttons))
}

func (l *touchLog) take() string {
	s := strings.Join(*l, "; ")
	*l = nil
	return s
}

func TestTouchMessages(t *testing.T) {
	var s touchState
	var log touchLog
	frame := uint32(0)
	at := func(id uint32, x float32) touchPoint {
		return touchPoint{id: id, flags: pointerInContact, frame: frame, pos: platform.Point{X: x, Y: 5}}
	}
	// expect gives a message to s, of a report of its own.
	expect := func(what string, msg uint32, p touchPoint, system bool, done bool, want string) {
		t.Helper()
		frame++
		p.frame = frame
		if got := s.message(msg, p, system, []touchPoint{p}, log.emit); got != done {
			t.Errorf("%s: handled = %v, want %v", what, got, done)
		}
		if got := log.take(); got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	flagged := func(p touchPoint, flags uint32) touchPoint { p.flags = flags; return p }

	expect("enter", wmPointerEnter, at(7, 1), false, true, "")
	expect("hover", wmPointerUpdate, flagged(at(7, 1), 0), false, true, "")
	expect("down", wmPointerDown, at(7, 1), false, true, "down 7 1,5 1/1")
	expect("move", wmPointerUpdate, at(7, 2.5), false, true, "move 7 2.5,5 0/1")
	expect("at rest", wmPointerUpdate, at(7, 2.5), false, true, "")
	expect("out of the window", wmPointerUpdate, at(7, -20), false, true, "move 7 -20,5 0/1")
	expect("up", wmPointerUp, flagged(at(7, -21), 0), false, true, "up 7 -21,5 1/0")
	expect("leave", wmPointerLeave, flagged(at(7, -21), 0), false, true, "")

	// What takes a finger, and what still comes of it.
	expect("down", wmPointerDown, at(8, 1), false, true, "down 8 1,5 1/1")
	expect("capture lost", wmPointerCaptureChanged, at(8, 1), false, true, "cancel 8 1,5 0/0")
	expect("move after it", wmPointerUpdate, at(8, 2), false, true, "")
	expect("up after it", wmPointerUp, flagged(at(8, 2), 0), false, true, "")
	for _, msg := range []uint32{wmPointerUpdate, wmPointerUp} {
		expect("down", wmPointerDown, at(8, 1), false, true, "down 8 1,5 1/1")
		expect("canceled", msg, flagged(at(8, 9), pointerCanceled|pointerInContact), false, true, "cancel 8 1,5 0/0")
	}
	expect("down", wmPointerDown, at(8, 1), false, true, "down 8 1,5 1/1")
	expect("leave without an up", wmPointerLeave, at(8, 1), false, true, "cancel 8 1,5 0/0")
	expect("down", wmPointerDown, at(8, 1), false, true, "down 8 1,5 1/1")
	expect("down without an up", wmPointerDown, at(8, 3), false, true, "cancel 8 1,5 0/0; down 8 3,5 1/1")
	s.cancel(log.emit)
	if got := log.take(); got != "cancel 8 3,5 0/0" || s.last != nil || len(s.fingers) != 0 {
		t.Errorf("cancel gave %q and left %v", got, s.fingers)
	}

	// The app's window buttons are out of the client area, and its own.
	expect("down on a button", wmNCPointerDown, at(9, 1), false, true, "down 9 1,5 1/1")
	expect("move on a button", wmNCPointerUpdate, at(9, 2), false, true, "move 9 2,5 0/1")
	expect("up on a button", wmNCPointerUp, at(9, 2), false, true, "up 9 2,5 1/0")

	// A caption or an edge is DefWindowProc's, whole, also if its loop
	// captures the finger.
	expect("down on a caption", wmNCPointerDown, at(10, 1), true, false, "")
	if s.last != nil {
		t.Error("a drag would start from a finger on the caption")
	}
	expect("move on a caption", wmNCPointerUpdate, at(10, 2), false, false, "")
	expect("move, captured", wmPointerUpdate, at(10, 3), false, false, "")
	s.cancel(log.emit)
	expect("up on a caption", wmNCPointerUp, at(10, 3), false, false, "")
	if len(s.fingers) != 0 {
		t.Errorf("fingers left: %v", s.fingers)
	}
	// Its move loop may keep the up: the next first finger shows it.
	expect("down on a caption", wmNCPointerDown, at(11, 1), true, false, "")
	expect("down", wmPointerDown, at(12, 1), false, true, "down 12 1,5 1/1")
	expect("the first down", wmPointerDown, flagged(at(13, 1), pointerPrimary|pointerInContact), false, true, "cancel 12 1,5 0/0; down 13 1,5 1/1")
	if len(s.fingers) != 1 {
		t.Errorf("%d fingers, want 1", len(s.fingers))
	}
	s.cancel(log.emit)
	log.take()
	expect("hover on a caption", wmNCPointerUpdate, flagged(at(10, 3), 0), false, false, "")
}

// The fingers of a report move together, once each, though every one has a
// message.
func TestTouchReport(t *testing.T) {
	var s touchState
	var log touchLog
	at := func(id, frame uint32, x float32) touchPoint {
		return touchPoint{id: id, flags: pointerInContact, frame: frame, pos: platform.Point{X: x}}
	}
	for id := range uint32(3) {
		p := at(id, 1, float32(id))
		s.message(wmPointerDown, p, id == 2, []touchPoint{p}, log.emit)
	}
	log.take()
	report := []touchPoint{at(1, 2, 11), at(0, 2, 10), at(2, 2, 12), at(5, 2, 15)}
	s.message(wmPointerUpdate, report[1], false, report, log.emit)
	if got, want := log.take(), "move 1 11,0 0/1; move 0 10,0 0/1"; got != want {
		t.Errorf("first message: %q, want %q", got, want)
	}
	s.message(wmPointerUpdate, report[0], false, report, log.emit)
	if got := log.take(); got != "" {
		t.Errorf("second message: %q", got)
	}
	if s.last == nil || s.last.id != 0 {
		t.Errorf("the last finger that moved is %v, want 0", s.last)
	}
}

func TestTouchPosition(t *testing.T) {
	// 100 units a pixel, on a second monitor.
	dev, display := image.Rect(0, 0, 192000, 108000), image.Rect(1920, 0, 3840, 1080)
	for _, tc := range []struct {
		px, himetric image.Point
		dev          image.Rectangle
		want         vec
	}{
		{image.Pt(1930, 20), image.Pt(1025, 2050), dev, vec{1930.25, 20.5}},
		{image.Pt(1930, 20), image.Pt(1025, 2050), image.Rectangle{}, vec{1930, 20}},
		{image.Pt(1930, 20), image.Pt(2050, 1025), dev, vec{1930, 20}}, // turned
	} {
		if got := touchPosition(tc.px, tc.himetric, tc.dev, display); math.Abs(got.x-tc.want.x) > 1e-9 || math.Abs(got.y-tc.want.y) > 1e-9 {
			t.Errorf("touchPosition(%v, %v, %v) = %v, want %v", tc.px, tc.himetric, tc.dev, got, tc.want)
		}
	}
}

func TestMouseOfFinger(t *testing.T) {
	for extra, want := range map[uint32]bool{0: false, 0x80: false, 0xFF515700: false /* a pen */, 0xFF515704: false,
		0xFF515780: true, 0xFF515783: true} {
		if got := fromTouch(uintptr(extra)); got != want {
			t.Errorf("fromTouch(%#x) = %v, want %v", extra, got, want)
		}
	}
	for extra, want := range map[uint32]bool{0: false, 0xFF515700: true, 0xFF515704: true, 0xFF515780: false} {
		if got := fromPen(uintptr(extra)); got != want {
			t.Errorf("fromPen(%#x) = %v, want %v", extra, got, want)
		}
	}
	for msg, want := range map[uint32]bool{wmMouseMove: true, wmLButtonDown: true, wmLastButton: true, wmNCMouseMove: true, wmNCLButtonDblClk: true,
		wmMouseWheel: false, wmMouseHWheel: false, wmNCMouseLeave: false, wmKeyDown: false, wmPointerDown: false} {
		if got := isPointingMessage(msg); got != want {
			t.Errorf("isPointingMessage(%#x) = %v, want %v", msg, got, want)
		}
	}
	for _, size := range []int{1, 1024, 1920, 3840, 7681} {
		for p := range size {
			if n := int64(absoluteCoord(p-100, -100, size)); n*int64(size)/65536 != int64(p) {
				t.Fatalf("pixel %d of %d comes back as %d", p, size, n*int64(size)/65536)
			}
		}
	}
	if got := absoluteCoord(5000, 0, 1920); got > 65535 {
		t.Errorf("a finger out of the screen is at %d", got)
	}
}

func TestEndsTouch(t *testing.T) {
	for _, tc := range []struct {
		msg    uint32
		wparam uintptr
		want   bool
	}{
		{wmCancelMode, 0, true}, {wmEnable, 0, true}, {wmEnable, 1, false}, {wmShowWindow, 0, true}, {wmShowWindow, 1, false},
		{wmSize, sizeMinimized, true}, {wmSize, 0, false}, {wmEnterSizeMove, 0, false},
	} {
		if got := endsTouch(tc.msg, tc.wparam); got != tc.want {
			t.Errorf("endsTouch(%#x, %d) = %v, want %v", tc.msg, tc.wparam, got, tc.want)
		}
	}
}
