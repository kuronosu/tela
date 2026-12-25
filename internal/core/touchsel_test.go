package core

import (
	"fmt"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/headless"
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

// TestSystemEditMenu: a window with a menu of its own gets it instead of
// core's.
func TestSystemEditMenu(t *testing.T) {
	b := headless.New(headless.Options{Size: platform.Size{W: 300, H: 300}, EditMenu: true})
	h, err := NewHost(b, Options{Config: Config{Fonts: testFonts, Flavor: testFlavor}, Root: div(Class("pt-20"),
		input(Key("f"), Class("block h-10 w-full p-0"), DefaultValue("one two")))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.stopTimer)
	b.Drain(h)
	w := h.Window().(*headless.Window)
	x := &inputHarness{t: t, b: b, h: h, w: w}
	tap := func(px float32) {
		x.touch(platform.PointerDown, px, 100)
		x.touch(platform.PointerUp, px, 100)
		x.frame()
	}
	closed := func() {
		w.SetEditMenu(nil)
		h.EditMenuClosed(w)
	}
	x.touch(platform.PointerDown, 10, 100)
	x.hold(600 * time.Millisecond)
	x.frame()
	if w.EditMenu() != nil {
		t.Error("the menu shows while the finger is down")
	}
	x.touch(platform.PointerUp, 10, 100)
	x.frame()
	all := platform.EditCut | platform.EditCopy | platform.EditPaste | platform.EditSelectAll
	m := w.EditMenu()
	if m == nil || m.Items != all || m.Area.Y < 80 || m.Area.Y > 110 || m.Area.H < 20 || m.Area.W < 10 {
		t.Fatalf("menu %+v", m)
	}
	if x.tree().touch.ui.items != 0 {
		t.Error("core draws its own too")
	}

	// The system closes it for a tap on the selection, which does not show it
	// again; the next one does.
	x.hold(time.Second)
	closed()
	x.frame()
	tap(10)
	if w.EditMenu() == nil {
		t.Error("closed before the tap: the tap shows it")
	}
	x.hold(time.Second)
	x.touch(platform.PointerDown, 10, 100)
	closed()
	x.touch(platform.PointerUp, 10, 100)
	x.frame()
	if x.tree().touch.menu {
		t.Error("the tap that closed the menu showed it again")
	}
	x.hold(time.Second)
	tap(10)

	h.EditMenuChosen(w, platform.EditSelectAll, "")
	closed()
	x.frame()
	if m := w.EditMenu(); m == nil || m.Items != platform.EditCut|platform.EditCopy|platform.EditPaste {
		t.Errorf("after Select All: %+v", m)
	}
	h.EditMenuChosen(w, platform.EditPaste, "pasted")
	closed()
	x.frame()
	if value := keyed(x.tree(), "f").box.fld.ed.Value(); value != "pasted" || w.EditMenu() != nil {
		t.Errorf("after Paste: %q, %+v", value, w.EditMenu())
	}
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
