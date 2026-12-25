package win32

import (
	"image"
	"math"
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

func TestAbsolutePoint(t *testing.T) {
	primary := image.Rect(0, 0, 1920, 1080)
	virtual := image.Rect(-1280, -200, 1920, 1080)
	for _, tc := range []struct {
		x, y   int32
		screen image.Rectangle
		want   vec
	}{
		{0, 0, primary, vec{0, 0}},
		{65535, 65535, primary, vec{1920, 1080}},
		{0, 0, virtual, vec{-1280, -200}},
		{65535, 65535, virtual, vec{1920, 1080}},
		{13107, 13107, virtual, vec{-640, 56}},
	} {
		got := absolutePoint(tc.x, tc.y, tc.screen)
		if math.Sqrt(got.dist2(tc.want)) > 1e-6 {
			t.Errorf("absolutePoint(%d, %d) over %v = %v, want %v", tc.x, tc.y, tc.screen, got, tc.want)
		}
	}
}

func TestAbsoluteMotion(t *testing.T) {
	var a absoluteMotion
	step := func(device uintptr, x, y float64, want vec) {
		t.Helper()
		if got := a.move(device, vec{x, y}); got != want {
			t.Errorf("move to %v,%v = %v, want %v", x, y, got, want)
		}
	}
	step(1, 500, 500, vec{}) // the first tells no distance
	step(1, 510, 495, vec{10, -5})
	step(1, 700, 495, vec{190, 0}) // a fast move is not a jump
	step(2, 100, 100, vec{})       // another device
	step(2, 101, 100, vec{1, 0})

	// The pointer goes back to 500, and a position sent before it arrives.
	step(2, 900, 100, vec{799, 0})
	a.warped(vec{500, 100})
	step(2, 905, 100, vec{5, 0})
	step(2, 503, 100, vec{3, 0}) // the jump, with the mouse's own 3 pixels
	step(2, 510, 100, vec{7, 0})
}

func TestNearEdge(t *testing.T) {
	area := image.Rect(100, 100, 500, 300)
	for p, want := range map[vec]bool{
		{300, 200}: false, {200, 150}: false, {199, 200}: true, {401, 200}: true, {300, 149}: true, {300, 251}: true,
	} {
		if got := nearEdge(p, area); got != want {
			t.Errorf("nearEdge(%v) = %v, want %v", p, got, want)
		}
	}
}

func TestHoldRect(t *testing.T) {
	visible := image.Rect(100, 100, 500, 300)
	pixel := func(x, y int) image.Rectangle { return image.Rect(x, y, x+1, y+1) }
	for _, tc := range []struct {
		name    string
		from    image.Point
		over    bool
		visible image.Rectangle
		remote  bool
		want    image.Rectangle
	}{
		{"over the app", image.Pt(120, 130), true, visible, false, pixel(120, 130)},
		{"elsewhere", image.Pt(20, 30), false, visible, false, pixel(300, 200)},
		{"remote", image.Pt(120, 130), true, visible, true, visible},
		{"nothing visible", image.Pt(120, 130), false, image.Rectangle{}, false, image.Rectangle{}},
	} {
		if got := holdRect(tc.from, tc.over, tc.visible, tc.remote); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestClipIsOurs(t *testing.T) {
	ours := image.Rect(100, 100, 500, 300)
	for _, tc := range []struct {
		cur, ours image.Rectangle
		want      bool
	}{
		{ours, ours, true},
		{image.Rect(100, 100, 400, 300), ours, true}, // cut by a display change
		{image.Rect(0, 0, 1920, 1080), ours, false},  // none
		{image.Rect(0, 0, 800, 600), ours, false},    // another program's
		{ours, image.Rectangle{}, false},             // we set none
	} {
		if got := clipIsOurs(tc.cur, tc.ours); got != tc.want {
			t.Errorf("clipIsOurs(%v, %v) = %v, want %v", tc.cur, tc.ours, got, tc.want)
		}
	}
}

func TestLockMessages(t *testing.T) {
	for _, tc := range []struct {
		name         string
		msg          uint32
		wparam       uintptr
		ends, rehold bool
	}{
		{"menu", wmEnterMenuLoop, 0, true, false},
		{"move or size loop", wmEnterSizeMove, 0, true, false},
		{"cancel mode", wmCancelMode, 0, true, false},
		{"disabled", wmEnable, 0, true, false},
		{"enabled", wmEnable, 1, false, false},
		{"hidden", wmShowWindow, 0, true, false},
		{"shown", wmShowWindow, 1, false, false},
		{"destroyed", wmDestroy, 0, true, false},
		{"minimized", wmSize, sizeMinimized, true, true},
		{"resized", wmSize, 0, false, true},
		{"moved", wmMove, 0, false, true},
		{"displays", wmDisplayChange, 32, false, true},
		{"activated", wmActivate, 1, false, true},
		{"deactivated", wmActivate, 0, false, false}, // WM_KILLFOCUS follows
	} {
		if e, h := endsLock(tc.msg, tc.wparam), movesHold(tc.msg, tc.wparam); e != tc.ends || h != tc.rehold {
			t.Errorf("%s: ends %v, holds again %v, want %v, %v", tc.name, e, h, tc.ends, tc.rehold)
		}
	}
}

// TestPointerLocked: during a lock the pointer neither moves, enters nor
// leaves; the presses and the motion come from where it began.
func TestPointerLocked(t *testing.T) {
	var p pointerState
	var r recorder
	p.move(at(5, 5), true, r.emit)
	r.reset()

	p.lock(at(5, 5))
	if p.move(at(9, 9), true, r.emit) {
		t.Error("a move of a locked pointer arms the leave tracking")
	}
	p.leaveMessage(r.emit)
	p.motion(platform.Point{X: 3, Y: -2}, r.emit)
	p.motion(platform.Point{}, r.emit) // no distance, no event
	if got := p.button(platform.ButtonPrimary, true, at(8, 8), r.emit); got != captureSet {
		t.Errorf("press capture = %v, want set", got)
	}
	p.motion(platform.Point{X: 1}, r.emit)
	if got := p.button(platform.ButtonPrimary, false, at(8, 8), r.emit); got != captureRelease {
		t.Errorf("release capture = %v, want release", got)
	}
	if got, want := r.actions(), []platform.PointerAction{mv, down, mv, up}; !slices.Equal(got, want) {
		t.Fatalf("actions = %v, want %v", got, want)
	}
	for _, e := range r.events {
		if e.Pos != at(5, 5) {
			t.Errorf("%v at %v, want 5,5", e.Action, e.Pos)
		}
	}
	if e := r.events[2]; e.Motion != (platform.Point{X: 1}) || !e.Buttons.Has(platform.ButtonPrimary) {
		t.Errorf("motion with a button = %v of %v, want 1,0 with the primary held", e.Motion, e.Buttons)
	}

	// The app never saw it leave: now it does.
	r.reset()
	p.unlock()
	p.motion(platform.Point{X: 1}, r.emit) // on its way when the lock ended
	p.leaveMessage(r.emit)
	if got, want := r.actions(), []platform.PointerAction{leave}; !slices.Equal(got, want) {
		t.Errorf("after the lock: %v, want %v", got, want)
	}
}

// TestPointerLockedOutside: a lock that a key asked for, with the pointer
// elsewhere, or in the middle of a drag that left the window.
func TestPointerLockedOutside(t *testing.T) {
	var p pointerState
	var r recorder
	p.lock(at(-50, 5))
	p.button(platform.ButtonPrimary, true, at(100, 100), r.emit)
	p.button(platform.ButtonPrimary, false, at(100, 100), r.emit)
	p.unlock()
	p.leaveMessage(r.emit)
	p.move(at(5, 5), true, r.emit)
	if got, want := r.actions(), []platform.PointerAction{down, up, enter, mv}; !slices.Equal(got, want) {
		t.Errorf("pointer elsewhere: %v, want %v", got, want)
	}

	p, r = pointerState{}, recorder{}
	p.move(at(5, 5), true, r.emit)
	p.button(platform.ButtonPrimary, true, at(5, 5), r.emit)
	p.move(at(-5, 5), false, r.emit)
	r.reset()
	p.lock(at(-5, 5))
	p.captureLost(r.emit) // no leave with it
	p.unlock()
	p.leaveMessage(r.emit)
	if got, want := r.actions(), []platform.PointerAction{cancel, leave}; !slices.Equal(got, want) {
		t.Errorf("drag outside: %v, want %v", got, want)
	}
}
