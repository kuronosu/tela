package core

import (
	"fmt"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/gfx"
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
	used := func() bool { return x.h.TouchUsed(x.w, 1, platform.Point{Y: 30}) }
	x.touch(platform.PointerDown, 25, 28)
	if used() {
		t.Error("the page around the window does not scroll")
	}
	x.hold(600 * time.Millisecond)
	if !used() {
		t.Error("the page scrolls with the finger that selected a word")
	}
	x.touch(platform.PointerUp, 25, 28)
	x.frame()
	if got := x.tree().selectedText(); got != "one" {
		t.Fatalf("selected %q", got)
	}
	_, e, _ := x.tree().touchEnds()
	px, py := e.at.X0+8, e.at.Y1+10
	x.touch(platform.PointerDown, px, py)
	if !used() {
		t.Error("the page scrolls with the finger on a handle")
	}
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

// TestTouchSelectionGone: what the selection is of goes away, or can no longer
// be selected.
func TestTouchSelectionGone(t *testing.T) {
	text := func(ps ...Child) Node { return p(append(ps, Text("one two"))...) }
	for _, tc := range []struct {
		name string
		then func() Node
	}{
		{"removed", func() Node { return nil }},
		{"invisible", func() Node { return text(Class("invisible")) }},
		{"inert, as behind a modal dialog", func() Node { return text(Inert(true)) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var show Setter[bool]
			x := newInput(t, div(Class("p-4"), Component(func() Node {
				on, set := UseState(true)
				if show = set; !on {
					return tc.then()
				}
				return text()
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
			if p := x.tree().handleAt(0); p.X != outOfView {
				t.Errorf("a handle at %v in the frame that changes the text", p)
			}
			x.frame()
			if s := &x.tree().touch; s.mode != touchNone || s.ui != (touchUI{}) {
				t.Errorf("left: %+v", s.ui)
			}
		})
	}
}

// TestTouchHandleDragLost: a mouse that presses takes the selection from the
// finger that drags a handle of it, whose next moves do nothing.
func TestTouchHandleDragLost(t *testing.T) {
	for _, tc := range []struct {
		name string
		node Child
		read func(tr *Tree) string
	}{
		{"static text", p(Text("one two three four five six seven")), func(tr *Tree) string { return tr.selectedText() }},
		{"a field", input(Key("f"), Class("block w-full p-0"), DefaultValue("one two three four five six seven")), func(tr *Tree) string {
			f := keyed(tr, "f").box.fld
			a, b, _ := f.ed.SelectionRange()
			return f.ed.Value()[a:b]
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := newInput(t, div(Class("p-4 text-base"), tc.node, button(Key("b"), Class("mt-40 h-10 w-20"), Text("x"))), 300, 300)
			x.touch(platform.PointerDown, 25, 28)
			x.hold(600 * time.Millisecond)
			x.touch(platform.PointerUp, 25, 28)
			x.frame()
			_, e, _ := x.tree().touchEnds()
			px, py := e.at.X0+8, e.at.Y1+10
			x.touch(platform.PointerDown, px, py)
			x.touch(platform.PointerMove, px+40, py)
			x.frame()
			was := tc.read(x.tree())
			if len(was) < 5 {
				t.Fatalf("selected %q", was)
			}
			// On a button, which leaves the selection.
			b := keyed(x.tree(), "b")
			r := x.tree().elemBounds(b)
			x.send(kindEv(platform.PointerDown, platform.PointerMouse, r.X0+5, r.Y0+5))
			x.frame()
			if s := &x.tree().touch; s.mode != touchNone || s.ui != (touchUI{}) {
				t.Errorf("the handles stay: %+v", s.ui)
			}
			x.touch(platform.PointerMove, px+90, py)
			x.frame()
			x.send(kindEv(platform.PointerUp, platform.PointerMouse, r.X0+5, r.Y0+5))
			x.touch(platform.PointerMove, px+120, py)
			x.touch(platform.PointerUp, px+120, py)
			x.frame()
			if got := tc.read(x.tree()); got != was {
				t.Errorf("the finger went on: %q, then %q", was, got)
			}
			if s := &x.tree().touch; s.drag != nil || s.ui != (touchUI{}) || x.tree().in.fdrag != nil || x.tree().tsel.drag != nil {
				t.Errorf("left: %+v", s)
			}
		})
	}
}

// TestTouchMenuWork: while the menu shows, a frame costs the same whatever the
// length of the page, and Select All goes and comes back with what there is.
func TestTouchMenuWork(t *testing.T) {
	var add Setter[int]
	open := func(n int) *inputHarness {
		x := newInput(t, Component(func() Node {
			n, set := UseState(n)
			add = set
			ps := []Child{Class("h-full overflow-y-auto p-4 text-base")}
			for i := range n {
				ps = append(ps, p(Key(i), Text("words")))
			}
			return div(ps...)
		}), 300, 300)
		x.touch(platform.PointerDown, 25, 28)
		x.hold(600 * time.Millisecond)
		x.touch(platform.PointerUp, 25, 28)
		x.frame()
		x.frame()
		return x
	}
	allocs := func(n int) float64 {
		tr := open(n).tree()
		// Without the checks of TestMain, which go through the page, and
		// under the race detector allocate more or less by chance.
		defer func(l, s, y bool) { checkLayers, checkSemantics, checkLayout = l, s, y }(checkLayers, checkSemantics, checkLayout)
		checkLayers, checkSemantics, checkLayout = false, false, false
		return testing.AllocsPerRun(5, func() { tr.requestRepaint(); tr.Frame() })
	}
	if short, long := allocs(20), allocs(400); long > short {
		t.Errorf("a frame allocates %v times with 20 paragraphs and %v with 400", short, long)
	}
	x := open(2)
	want := func(when string, items platform.EditItems) {
		t.Helper()
		x.b.Drain(x.h)
		x.frame()
		x.frame()
		if got := x.tree().touch.ui.items; got != items {
			t.Errorf("%s: %v, want %v", when, got, items)
		}
	}
	want("a word", platform.EditCopy|platform.EditSelectAll)
	x.tree().touchDo(platform.EditSelectAll, "", false)
	want("all", platform.EditCopy)
	add.Set(3)
	want("another paragraph", platform.EditCopy|platform.EditSelectAll)
}

// TestPenOnHandle: a pen drags a handle too, whatever its other button does,
// and what waits for its release runs then.
func TestPenOnHandle(t *testing.T) {
	x := newInput(t, div(Class("p-4 text-base"), p(Text("one two three four five six seven"))), 300, 300)
	x.touch(platform.PointerDown, 25, 28)
	x.hold(600 * time.Millisecond)
	x.touch(platform.PointerUp, 25, 28)
	x.frame()
	_, e, _ := x.tree().touchEnds()
	px, py := e.at.X0+8, e.at.Y1+10
	x.send(kindEv(platform.PointerMove, platform.PointerPen, px, py))
	x.send(kindEv(platform.PointerDown, platform.PointerPen, px, py))
	ended := false
	x.tree().in.afterPress = append(x.tree().in.afterPress, func() { ended = true })
	for _, a := range []platform.PointerAction{platform.PointerDown, platform.PointerUp} {
		e := kindEv(a, platform.PointerPen, px, py)
		e.Button = platform.ButtonSecondary
		if e.Buttons = platform.ButtonPrimary.Mask(); a == platform.PointerDown {
			e.Buttons |= e.Button.Mask()
		}
		x.send(e)
	}
	x.send(kindEv(platform.PointerMove, platform.PointerPen, px+60, py))
	x.send(kindEv(platform.PointerUp, platform.PointerPen, px+60, py))
	x.frame()
	if got := x.tree().selectedText(); len(got) < 8 || x.tree().touch.ui.handles != 2 || !ended {
		t.Errorf("selected %q, %+v; ended %v", got, x.tree().touch.ui, ended)
	}
	// Elsewhere it is a press like the mouse's.
	x.send(kindEv(platform.PointerDown, platform.PointerPen, 200, 200))
	x.send(kindEv(platform.PointerUp, platform.PointerPen, 200, 200))
	x.frame()
	if got := x.tree().selectedText(); got != "" || x.tree().touch.ui != (touchUI{}) {
		t.Errorf("selected %q, %+v", got, x.tree().touch.ui)
	}
}

// TestTouchEndsHover: a finger takes away the hover of a mouse that rests,
// which comes back when the mouse moves.
func TestTouchEndsHover(t *testing.T) {
	var log []string
	x := newInput(t, div(
		div(Key("a"), Class("h-20 hover:h-10"), On("mouseleave", func(MouseEvent) { log = append(log, "leave a") })),
		div(Key("b"), Class("h-20"), On("pointerdown", func(PointerEvent) { log = append(log, "down b") }))), 300, 300)
	hovered := func() bool { return keyed(x.tree(), "a").hoverN > 0 }
	x.send(kindEv(platform.PointerMove, platform.PointerMouse, 10, 5))
	if x.frame(); !hovered() {
		t.Fatal("no hover")
	}
	x.touch(platform.PointerDown, 10, 60)
	x.frame()
	if hovered() || fmt.Sprint(log) != "[leave a down b]" {
		t.Errorf("hovered %v, %v", hovered(), log)
	}
	x.touch(platform.PointerUp, 10, 60)
	if x.frame(); hovered() {
		t.Error("the hover came back without the mouse")
	}
	x.send(kindEv(platform.PointerMove, platform.PointerMouse, 11, 5))
	if !hovered() {
		t.Error("no hover after the mouse moved")
	}
}

// TestTouchContextMenu: a finger that stays asks for the context menu, where
// nothing on its path has a long press of its own.
func TestTouchContextMenu(t *testing.T) {
	var log []string
	note := func(s string) func(MouseEvent) {
		return func(e MouseEvent) { log = append(log, fmt.Sprint(s, e.Button == MouseButtonRight)) }
	}
	x := newInput(t, div(Class("text-base"),
		div(On("contextmenu", note("menu ")), p(Key("text"), Text("words here"), On("click", note("click ")))),
		div(On("contextmenu", note("menu ")), div(Key("own"), Class("h-10"), On("longpress", func(PointerEvent) { log = append(log, "long") }))),
		div(OnMouseContextMenu(note("menu ")), div(Key("mouse"), Class("h-10"), On("click", note("click "))))), 300, 300)
	for _, tc := range []struct{ key, want string }{
		{"text", "[menu true]"}, {"own", "[long]"}, {"mouse", "[click false]"},
	} {
		log = nil
		r := x.tree().elemBounds(keyed(x.tree(), tc.key))
		px, py := r.X0+10, r.Y0+10
		x.touch(platform.PointerDown, px, py)
		x.hold(600 * time.Millisecond)
		x.touch(platform.PointerUp, px, py)
		x.frame()
		if fmt.Sprint(log) != tc.want || x.tree().selectedText() != "" {
			t.Errorf("%s: %v, want %s; selected %q", tc.key, log, tc.want, x.tree().selectedText())
		}
	}
}

// TestPenContextMenu: the press that asked for the context menu does not select
// text behind it, nor drop the selection it is on.
func TestPenContextMenu(t *testing.T) {
	menus := 0
	x := newKeys(t, div(On("contextmenu", func(MouseEvent) { menus++ }), twoParas()), 400, 200)
	at, to := textAt(t, x.tree(), "a", 8, 0), textAt(t, x.tree(), "b", 3, 0)
	pen := func(a platform.PointerAction, p gfx.Point) { x.send(kindEv(a, platform.PointerPen, p.X, p.Y)) }
	for i, want := range []string{"", "brave"} {
		if want != "" {
			x.drag(textAt(t, x.tree(), "a", 6, 1), textAt(t, x.tree(), "a", 11, 1))
		}
		pen(platform.PointerMove, at)
		pen(platform.PointerDown, at)
		x.hold(600 * time.Millisecond)
		pen(platform.PointerMove, to)
		pen(platform.PointerMove, at)
		pen(platform.PointerMove, to)
		x.frame()
		if got := x.tree().selectedText(); got != want || menus != i+1 {
			t.Errorf("selected %q, want %q; %d menus", got, want, menus)
		}
		pen(platform.PointerMove, at)
		pen(platform.PointerUp, at)
		if got := x.tree().selectedText(); got != want {
			t.Errorf("selected %q after the release, want %q", got, want)
		}
	}
}
