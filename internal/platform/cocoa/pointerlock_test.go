package cocoa

import (
	"fmt"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

func TestMouseLock(t *testing.T) {
	size := platform.Size{W: 100, H: 80}
	at := func(x, y float32) platform.Point { return platform.Point{X: x, Y: y} }
	var s pointerScript
	var l mouseLock
	emit := func(e platform.PointerEvent) {
		s.emit(e)
		if e.Motion != (platform.Point{}) {
			s.out[len(s.out)-1] += fmt.Sprintf(" by %v,%v", e.Motion.X, e.Motion.Y)
		}
	}

	// In the middle of a press: the button is held through the lock.
	s.p.entered(at(30, 40), emit)
	s.p.button(platform.ButtonPrimary, true, at(30, 40), emit)
	if rest := l.begin(at(30, 40), size, 10); rest != at(30, 40) {
		t.Errorf("the cursor is held at %v, want it left where it is", rest)
	}
	s.out = nil
	l.motion(at(-7, 1), s.p.held, 9, emit)
	l.motion(at(500, 1), s.p.held, 10, emit)
	s.expect(t, "a move from before the lock, and the jump")
	l.motion(at(3, -2), s.p.held, 11, emit)
	l.button(&s.p, platform.ButtonPrimary, false, emit)
	l.button(&s.p, platform.ButtonSecondary, true, emit)
	s.expect(t, "locked", "move 30,40 held1 by 3,-2", "up 30,40 b1", "down 30,40 b2 held2")
	l.end(&s.p, emit)
	s.expect(t, "the end over the view")
	s.p.button(platform.ButtonSecondary, false, at(30, 40), emit)
	s.p.move(at(31, 40), true, emit)
	s.expect(t, "after it", "up 30,40 b2", "move 31,40")

	// The pointer is outside, which the app knows.
	s.p = pointerState{}
	if rest := l.begin(at(-20, 10), size, 0); rest != at(50, 40) || l.at != rest {
		t.Errorf("from outside, the cursor is held at %v and the events are at %v, want the middle", rest, l.at)
	}
	l.button(&s.p, platform.ButtonPrimary, true, emit)
	l.button(&s.p, platform.ButtonPrimary, false, emit)
	l.end(&s.p, emit)
	s.expect(t, "from outside", "down 50,40 b1 held1", "up 50,40 b1")

	// A drag that left the view: its leave waits for the release, or for the
	// end of the lock when the release came during it.
	for _, early := range []bool{true, false} {
		s.p = pointerState{inside: true, leavePending: true, held: platform.ButtonPrimary.Mask()}
		l.begin(at(-20, 10), size, 0)
		if early {
			l.button(&s.p, platform.ButtonPrimary, false, emit)
			s.expect(t, "a release", "up 50,40 b1")
			l.end(&s.p, emit)
			s.expect(t, "the leave", "leave -20,10")
			continue
		}
		l.end(&s.p, emit)
		s.expect(t, "the end in a drag")
		s.p.button(platform.ButtonPrimary, false, at(-20, 10), emit)
		s.expect(t, "its release", "up -20,10 b1", "leave -20,10")
	}

	// Near an edge a press would resize the window.
	if rest := l.begin(at(99, 40), size, 0); rest != at(50, 40) || l.at != at(99, 40) {
		t.Errorf("at an edge, the cursor is held at %v and the events are at %v, want the middle and the edge", rest, l.at)
	}
}
