package core

import (
	"fmt"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

func (x *inputHarness) touch(a platform.PointerAction, px, py float32) {
	x.send(kindEv(a, platform.PointerTouch, px, py))
}

// TestTouchHandleDragWork: the frames of a handle's drag build and lay out
// nothing.
func TestTouchHandleDragWork(t *testing.T) {
	x := newInput(t, div(Class("p-4 text-base"), p(Text("one two three four five six seven eight nine ten"))), 300, 300)
	x.touch(platform.PointerDown, 25, 28)
	x.hold(600 * time.Millisecond)
	x.touch(platform.PointerUp, 25, 28)
	x.frame()
	if got := x.tree().selectedText(); got != "one" {
		t.Fatalf("selected %q", got)
	}
	_, e, _ := x.tree().touchEnds()
	px, py := e.at.X0+8, e.at.Y1+10
	x.touch(platform.PointerDown, px, py)
	x.touch(platform.PointerMove, px+10, py)
	x.frame() // hides the menu
	was := x.tree().Stats()
	for i := range 20 {
		x.touch(platform.PointerMove, px+20+float32(i)*5, py)
		x.frame()
	}
	now := x.tree().Stats()
	if now.Frames < was.Frames+10 {
		t.Errorf("%d frames", now.Frames-was.Frames)
	}
	if now.Builds != was.Builds || now.Layouts != was.Layouts || now.Styles != was.Styles || now.Shapes != was.Shapes {
		t.Errorf("a drag works on the tree: %+v, then %+v", was, now)
	}
	if got := x.tree().selectedText(); len(got) < 15 {
		t.Errorf("selected %q", got)
	}
	x.touch(platform.PointerUp, px+100, py)
}

// TestTouchSelectionGone: what the selection is of goes away.
func TestTouchSelectionGone(t *testing.T) {
	var show Setter[bool]
	x := newInput(t, div(Class("p-4"), Component(func() Node {
		on, set := UseState(true)
		if show = set; !on {
			return nil
		}
		return p(Text("one two"))
	}), p(Text("other"))), 300, 300)
	x.touch(platform.PointerDown, 25, 28)
	x.hold(600 * time.Millisecond)
	x.touch(platform.PointerUp, 25, 28)
	x.frame()
	if s := &x.tree().touch; s.ui.handles != 2 || s.ui.items == 0 {
		t.Fatalf("%+v", s.ui)
	}
	show.Set(false)
	x.b.Drain(x.h)
	x.frame()
	x.frame()
	if s := &x.tree().touch; s.mode != touchNone || s.ui != (touchUI{}) {
		t.Errorf("left: %v", fmt.Sprintf("%+v", s.ui))
	}
}
