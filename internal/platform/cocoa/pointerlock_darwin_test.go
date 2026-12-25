//go:build darwin

package cocoa

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/platform"
)

// motionEvent builds a mouseMoved (kCGEventMouseMoved, 5) or
// leftMouseDragged (6) NSEvent that tells dx, dy, from a CGEvent: AppKit's own
// constructor has no deltas.
func (s *session) motionEvent(typ uint32, dx, dy int64) darwin.ID {
	cg := darwin.CGEventCreateMouseEvent(0, typ, s.globalPoint(platform.Point{X: 60, Y: 60}), 0)
	if cg == 0 {
		return 0
	}
	defer darwin.CFRelease(cg)
	darwin.CGEventSetIntegerValueField(cg, 4, dx) // kCGMouseEventDeltaX
	darwin.CGEventSetIntegerValueField(cg, 5, dy) // kCGMouseEventDeltaY
	return darwin.SendClass(app.event, tsel.withCGEvent, cg)
}

// TestPointerLock: the pointer, parked outside the window, is held in its
// middle and hidden; the moves tell their distance there; giving it back, and
// each of what ends the lock, puts it where it was.
func TestPointerLock(t *testing.T) {
	const moved, dragged = 5, 6
	var before, after darwin.CGPoint
	mouse := func() darwin.CGPoint { return darwin.SendPoint(darwin.ID(app.event), tpsel.mouseLocation) }
	hidden := func(s *session, when string, want bool) {
		if s.w.cursorHidden != want {
			s.t.Errorf("%s: cursor hidden %v, want %v", when, s.w.cursorHidden, want)
		}
	}
	lock := func(s *session) {
		s.w.setFocused(true)
		s.w.LockPointer()
		s.w.LockPointer() // does nothing
		hidden(s, "locked", true)
	}
	s := runSteps(t, "tela pointer lock", true, 250*time.Millisecond, func(s *session) {
		s.w.ptr = pointerState{} // the pointer is parked, whatever AppKit told before
		before = mouse()
		lock(s)
	}, func(s *session) {
		if p, in := s.w.cursorInView(); !in {
			s.t.Errorf("locked, the cursor is at %v, want it over the view", p)
		}
		s.w.lock.jump = true // AppKit may have told a move of its own
		s.toView("mouseMoved:", s.motionEvent(moved, 90, 90))
		s.toView("mouseMoved:", s.motionEvent(moved, 7, -3))
		s.toView("mouseEntered:", s.crossEvent(darwin.NSEventTypeMouseEntered, platform.Point{X: 10, Y: 10}, 0))
		s.toView("mouseDown:", s.mouseEvent(darwin.NSEventTypeLeftMouseDown, platform.Point{X: 20, Y: 20}, 0, 0, 1))
		s.toView("mouseDragged:", s.motionEvent(dragged, 5, 2))
		s.toView("mouseUp:", s.mouseEvent(darwin.NSEventTypeLeftMouseUp, platform.Point{X: 20, Y: 20}, 0, 0, 1))
	}, func(s *session) {
		s.w.UnlockPointer()
		s.w.UnlockPointer()
		hidden(s, "given back", false)
	}, func(s *session) {
		after = mouse()
		lock(s)
		darwin.Send(s.w.delegate, darwin.Sel("windowDidResignKey:"), darwin.ID(0))
		hidden(s, "without the focus", false)
		s.w.LockPointer()
		hidden(s, "refused", false)
	}, func(s *session) {
		lock(s)
		darwin.Send(notificationCenter(), darwin.Sel("postNotificationName:object:"),
			appKitName("NSMenuDidBeginTrackingNotification"), darwin.ID(0))
		hidden(s, "with a menu open", false)
	}, func(s *session) {
		lock(s)
		s.w.SetVisible(false)
		hidden(s, "with the window hidden", false)
	})
	if s == nil {
		return
	}
	if dx, dy := after.X-before.X, after.Y-before.Y; dx*dx+dy*dy > 4 {
		t.Errorf("the pointer is back at %v, want %v", after, before)
	}
	var got []string
	locked := false
	for _, e := range s.events {
		switch e := e.(type) {
		case platform.PointerLockEvent:
			locked = e.Locked
			got = append(got, fmt.Sprint("lock ", e.Locked))
		case platform.FocusEvent:
			got = append(got, fmt.Sprint("focus ", e.Focused))
		case platform.PointerEvent:
			if !locked && (e.Action == platform.PointerEnter || e.Action == platform.PointerLeave) {
				continue // AppKit's own, of the pointer that was over the window and went back
			}
			got = append(got, fmt.Sprintf("%s by %g,%g", pointerString(e), e.Motion.X, e.Motion.Y))
		}
	}
	if s.simulated && len(got) > 0 && got[0] == "focus true" {
		got = got[1:] // the simulated focus, given before the script
	}
	want := []string{
		"lock true",
		"move 100,75 by 7,-3",
		"down 100,75 button=1 held=1 by 0,0",
		"move 100,75 held=1 by 5,2",
		"up 100,75 button=1 by 0,0",
		"lock true", "lock false", "focus false", "lock false",
		"focus true", "lock true", "lock false",
		"lock true", "lock false", "focus false",
	}
	if !s.key {
		want = want[:len(want)-1] // AppKit takes no focus from a window without it
	}
	t.Logf("got:\n  %s", strings.Join(got, "\n  "))
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("want:\n  %s", strings.Join(want, "\n  "))
	}
}
