package core

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
)

// dragScrollHarness mounts root in a 400x300 headless window, starts an
// external drag of text over it, and returns the harness with wait (moves
// the clock by d, running what is due) and frame (one frame interval).
func dragScrollHarness(t *testing.T, root Node) (x *winHarness, w interface{ Inject(platform.Event) }, wait func(time.Duration), frame func()) {
	t.Helper()
	x = newWinHarness(t, Options{Root: root})
	hw := x.windows()[0]
	// The clock moves only when the test says (winHarness.drain runs
	// frames).
	wait = func(d time.Duration) {
		x.b.Advance(d)
		if at, ok := x.h.TimerArmed(); ok && at <= x.b.Now() {
			x.b.Wake()
		}
		x.b.Drain(x.h)
	}
	frame = func() { wait(x.b.FrameInterval()) }
	x.b.StartExternalDrag(platform.Data{{Type: platform.MIMEText, Bytes: []byte("XY")}}, platform.DropCopy)
	return x, hw, wait, frame
}

// dragRows returns n keyed rows of 50 px, keys k0, k1...
func dragRows(k string, n int) []Child {
	out := make([]Child, n)
	for i := range n {
		out[i] = div(Key(fmt.Sprintf("%s%d", k, i)), Class("h-[50px] shrink-0"), Textf("Row %d", i))
	}
	return out
}

// A drag that hovers near the edges of a scroll container scrolls it as
// it scrolls a text field (ADR-265, ADR-272; Chromium's drag-and-drop
// AutoscrollController): from 0.2 s after it entered the 20 px band
// inside the container's border box, every frame reveals the point 20 px
// past the pointer, so a pointer 5 px inside the bottom edge scrolls 16
// px a frame and one 5 px inside the top edge 15 px; the middle scrolls
// nothing, and frames stop at the extents.
func TestDragAutoscrollScrollContainer(t *testing.T) {
	root := div(Class("p-4"), div(append([]Child{Key("list"), Class("h-[200px] w-[200px] overflow-y-auto")}, dragRows("r", 20)...)...))
	x, w, wait, frame := dragScrollHarness(t, root)
	tr := x.h.Tree()
	s := scr(t, tr, "list")
	r := windowRect(s.box)
	cx := r.Center().X
	w.Inject(move(cx, r.Center().Y))
	wait(0)
	wait(time.Second)
	if s.pos.Y != 0 || x.windows()[0].FrameRequested() {
		t.Fatalf("the middle of the list scrolls it: %v, frames %v", s.pos, x.windows()[0].FrameRequested())
	}
	w.Inject(move(cx, r.Y1-5))
	wait(0)
	if x.windows()[0].FrameRequested() {
		t.Error("frames run during the delay")
	}
	wait(199 * time.Millisecond)
	if s.pos.Y != 0 {
		t.Fatalf("scrolled %v before the delay", s.pos.Y)
	}
	wait(time.Millisecond)
	base := s.pos.Y
	if base != 0 && base != 16 || !x.windows()[0].FrameRequested() {
		t.Fatalf("after the delay: scroll %v, frames %v", base, x.windows()[0].FrameRequested())
	}
	frame()
	if s.pos.Y != base+16 {
		t.Errorf("one step from 5 px inside the bottom edge scrolled %v, want 16", s.pos.Y-base)
	}
	for i := 0; i < 100 && x.windows()[0].FrameRequested(); i++ {
		frame()
	}
	if s.pos.Y != s.max.Y || s.max.Y != 800 || x.windows()[0].FrameRequested() {
		t.Errorf("at the extent: scroll %v (max %v), frames %v", s.pos.Y, s.max.Y, x.windows()[0].FrameRequested())
	}
	if s.pos.X != 0 {
		t.Errorf("scrolled sideways: %v", s.pos)
	}
	// Through the middle (the autoscroll stops) to the top edge: a new
	// delay, then 15 px a frame.
	w.Inject(move(cx, r.Center().Y))
	wait(0)
	w.Inject(move(cx, r.Y0+5))
	wait(199 * time.Millisecond)
	if s.pos.Y != 800 {
		t.Fatalf("scrolled to %v before the delay", s.pos.Y)
	}
	wait(time.Millisecond)
	base = s.pos.Y
	frame()
	if s.pos.Y != base-15 {
		t.Errorf("one step from 5 px inside the top edge: %v, want %v", s.pos.Y, base-15)
	}
	for i := 0; i < 100 && x.windows()[0].FrameRequested(); i++ {
		frame()
	}
	if s.pos.Y != 0 {
		t.Errorf("back at the start: scroll %v", s.pos.Y)
	}
	x.b.CancelDrag()
	wait(0)
	if x.windows()[0].FrameRequested() {
		t.Error("frames after the drag ended")
	}
}

// Nested containers: the innermost one that overflows under the drag
// scrolls (Chromium's FindAutoscrollable), also when the pointer is in the
// band of an outer one too. Once it is at its extent, the outer one
// scrolls only when the point the step reveals is past its own edge: the
// inner one sits at that edge (ScrollRectToVisible bubbles), not when it
// is inside.
func TestDragAutoscrollNested(t *testing.T) {
	for _, atEdge := range []bool{true, false} {
		t.Run(fmt.Sprintf("at edge %v", atEdge), func(t *testing.T) {
			above := "h-[150px] shrink-0"
			if !atEdge {
				above = "h-[50px] shrink-0"
			}
			inner := append([]Child{Key("inner"), Class("h-[150px] shrink-0 overflow-y-auto")}, dragRows("i", 10)...)
			root := div(Key("outer"), Class("flex flex-col h-[300px] w-[200px] overflow-y-auto"),
				div(Class(above)), div(inner...), div(Class("h-[400px] shrink-0")))
			x, w, wait, frame := dragScrollHarness(t, root)
			tr := x.h.Tree()
			in, out := scr(t, tr, "inner"), scr(t, tr, "outer")
			r := windowRect(in.box)
			w.Inject(move(r.Center().X, r.Y1-5))
			wait(0)
			wait(200 * time.Millisecond)
			for i := 0; i < 10 && x.windows()[0].FrameRequested(); i++ {
				frame()
			}
			if in.pos.Y == 0 || out.pos.Y != 0 {
				t.Fatalf("while the inner list moves: inner %v, outer %v; want only the inner one", in.pos.Y, out.pos.Y)
			}
			for i := 0; i < 200 && x.windows()[0].FrameRequested(); i++ {
				frame()
			}
			// The outer list moves its own content under the drag, which
			// scrolls it from there on: a new delay.
			wait(200 * time.Millisecond)
			for i := 0; i < 200 && x.windows()[0].FrameRequested(); i++ {
				frame()
			}
			wantOut := float32(0)
			if atEdge {
				wantOut = out.max.Y
			}
			if in.pos.Y != in.max.Y || out.pos.Y != wantOut || x.windows()[0].FrameRequested() {
				t.Errorf("at rest: inner %v (max %v), outer %v (want %v), frames %v", in.pos.Y, in.max.Y, out.pos.Y, wantOut, x.windows()[0].FrameRequested())
			}
			x.b.CancelDrag()
			wait(0)
		})
	}
}

// What scrolls is found up the box tree from the element under the drag:
// an Input whose text fits is not autoscrollable, so its container is; a
// container the user cannot scroll (overflow hidden) is skipped for the
// one around it; nothing scrolls from inside a box fixed to the window,
// and the window (the root) scrolls like any container.
func TestDragAutoscrollFindsTheContainer(t *testing.T) {
	type tc struct {
		name   string
		root   Node
		target string // the key of the element the drag hovers near its bottom edge
		moves  string // the key of the container that scrolls, "" for none, "root" for the window
	}
	field := div(append([]Child{Key("list"), Class("h-[200px] w-[200px] overflow-y-auto")},
		append(dragRows("r", 3), input(Key("in"), Class("block h-[40px] w-full"), DefaultValue("short")), div(Class("h-[400px]")))...)...)
	hidden := div(append([]Child{Key("list"), Class("h-[200px] w-[200px] overflow-y-auto")},
		div(Class("h-[100px]")), div(append([]Child{Key("clip"), Class("h-[150px] overflow-hidden")}, dragRows("c", 10)...)...), div(Class("h-[400px]")))...)
	page := func(fixed bool) Node {
		cls := "absolute bottom-0 left-0 h-10 w-full"
		if fixed {
			cls = "fixed bottom-0 left-0 h-10 w-full"
		}
		return div(Class("relative"), div(Class("h-[1000px]")), div(Key("bar"), Class(cls)))
	}
	for _, c := range []tc{
		{"input that fits", field, "in", "list"},
		{"overflow hidden", hidden, "clip", "list"},
		{"fixed to the window", page(true), "bar", ""},
		{"window", page(false), "bar", "root"},
	} {
		t.Run(c.name, func(t *testing.T) {
			x, w, wait, frame := dragScrollHarness(t, c.root)
			tr := x.h.Tree()
			var s *scroller
			switch c.moves {
			case "root":
				s = tr.rootBox.scr
			case "":
			default:
				s = scr(t, tr, c.moves)
			}
			b := tr.boxWindowRect(keyed(tr, c.target).box)
			// Near the bottom edge of the target and of what scrolls.
			edge := float32(300)
			if s != nil && s != tr.rootBox.scr {
				edge = windowRect(s.box).Y1
			}
			py := min(b.Y1, edge) - 5
			w.Inject(move(b.Center().X, py))
			wait(0)
			wait(200 * time.Millisecond)
			for i := 0; i < 5; i++ {
				frame()
			}
			if s == nil {
				if tr.rootBox.scr != nil && tr.rootBox.scr.pos.Y != 0 || x.windows()[0].FrameRequested() {
					t.Errorf("something scrolled from inside a fixed box: root %v, frames %v", tr.rootBox.scr.pos, x.windows()[0].FrameRequested())
				}
				return
			}
			if s.pos.Y == 0 {
				t.Errorf("%s did not scroll", c.moves)
			}
			if c.name == "overflow hidden" && scr(t, tr, "clip").pos.Y != 0 {
				t.Error("the overflow-hidden box scrolled")
			}
			x.b.CancelDrag()
			wait(0)
		})
	}
}

// Content that an autoscroll moves under a drag that rests is hit again at
// once: the row under the drag gets its events, the window answers for it
// and the drop caret of a field shows, all without another drag event.
func TestDragAutoscrollRetargets(t *testing.T) {
	l := &dndLog{}
	accept := On("dragover", func(e DragEvent) { e.PreventDefault() })
	rows := []Child{Key("list"), Class("h-[200px] w-[200px] overflow-y-auto"),
		div(l.target("a", Class("h-[200px]"))...),
		div(append(l.target("b", Class("h-[40px]")), div(Class("h-full"), accept))...),
		input(Key("in"), Class("block h-[260px] w-full"), DefaultValue("short"))}
	x, w, wait, frame := dragScrollHarness(t, div(rows...))
	tr := x.h.Tree()
	s := scr(t, tr, "list")
	r := windowRect(s.box)
	w.Inject(move(r.X0+40, r.Y1-5))
	wait(0)
	if got := l.take(); got != "enter:a over:a" {
		t.Fatalf("at the drag's move: %q", got)
	}
	hw := x.windows()[0]
	if e, _ := hw.DropAnswer(); e != platform.DropNone {
		t.Fatalf("the first row accepts: %v", e)
	}
	wait(200 * time.Millisecond)
	for range 3 { // 16 px each: b is under the drag after the first
		frame()
	}
	if got := l.take(); !strings.HasPrefix(got, "enter:b leave:a over:b") {
		t.Errorf("after the scroll moved b under the drag: %q", got)
	}
	if e, _ := hw.DropAnswer(); e != platform.DropCopy {
		t.Errorf("b accepts the drag, the window answers %v", e)
	}
	for i := 0; i < 100 && hw.FrameRequested(); i++ {
		frame()
	}
	if s.pos.Y != s.max.Y {
		t.Errorf("scrolled to %v of %v", s.pos.Y, s.max.Y)
	}
	if c, ok := tr.dropCaret(fieldOf(t, tr, "in")); !ok || c.Offset == 0 {
		t.Errorf("drop caret %v %v in the field that came under the drag", c, ok)
	}
	x.b.CancelDrag()
	wait(0)
}

// Near the edge of a list an Input whose text overflows scrolls the list,
// as one whose text fits does (Chromium), and near its own right edge its
// text too.
func TestDragAutoscrollInputInAList(t *testing.T) {
	const long = "The quick brown fox jumps over the lazy dog, again and again and again"
	root := div(append([]Child{Key("list"), Class("h-[200px] w-[200px] overflow-y-auto")},
		div(Class("h-[160px]")), input(Key("in"), Class("block h-[600px] w-full"), DefaultValue(long)))...)
	for _, side := range []bool{false, true} {
		x, w, wait, frame := dragScrollHarness(t, root)
		tr := x.h.Tree()
		s, f := scr(t, tr, "list"), fieldOf(t, tr, "in")
		r := windowRect(s.box)
		at := r.Center().X
		if side {
			at = r.X1 - 17 // beside the scrollbar
		}
		w.Inject(move(at, r.Y1-5))
		wait(0)
		wait(200 * time.Millisecond)
		y, tx := s.pos.Y, f.scrollX
		frame()
		if s.pos.Y != y+16 {
			t.Errorf("side %v: a step scrolled the list %v, want 16", side, s.pos.Y-y)
		}
		if moved := f.scrollX != tx; moved != side {
			t.Errorf("side %v: the text scrolled from %v to %v", side, tx, f.scrollX)
		}
		x.b.CancelDrag()
		wait(0)
	}
}

// The point a step reveals moves on the window as the content does, through
// the transforms: a list turned a quarter turn scrolls on the window's
// horizontal axis.
func TestDragAutoscrollThroughTransforms(t *testing.T) {
	x, _, wait, _ := dragScrollHarness(t, div(Class("p-8"),
		div(append([]Child{Key("list"), Class("h-[200px] w-[200px] rotate-90 scale-50 overflow-y-auto")}, dragRows("r", 20)...)...)))
	wait(0)
	tr := x.h.Tree()
	got := tr.onWindow(keyed(tr, "list").box, gfx.Point{Y: 10})
	if math.Abs(float64(got.X+5)) > 1e-4 || math.Abs(float64(got.Y)) > 1e-4 {
		t.Errorf("10 px down the turned list are %v on the window, want (-5, 0)", got)
	}
	x.b.CancelDrag()
}

// An inner list drawn at half size moves its content by half its step on the
// window: at its extent's last 10 px the point of the step goes back 5, not
// 10, and is still past the outer list's edge.
func TestDragAutoscrollScaledInnerList(t *testing.T) {
	inner := append([]Child{Key("inner"), Class("h-[200px] w-[200px] origin-top-left scale-50 shrink-0 overflow-y-auto")}, dragRows("i", 10)...)
	x, w, wait, _ := dragScrollHarness(t, div(Key("outer"), Class("flex flex-col h-[100px] w-[200px] overflow-y-auto"), div(inner...), div(Class("h-[400px] shrink-0"))))
	tr := x.h.Tree()
	in, out := scr(t, tr, "inner"), scr(t, tr, "outer")
	tr.scrollDirect(in, gfx.Point{Y: in.max.Y - 10})
	wait(0)
	w.Inject(move(50, 95)) // the point is at 115, 16 px past the edge
	wait(0)
	if tr.dnd.asS != in {
		t.Fatalf("the drag autoscrolls %v, want the inner list", tr.dnd.asS)
	}
	tr.dragAutoscrollStep(true)
	if in.pos.Y != in.max.Y || out.pos.Y != 11 {
		t.Errorf("inner %v of %v, outer %v: want the inner at its end and the outer moved by the 11 px left", in.pos.Y, in.max.Y, out.pos.Y)
	}
	x.b.CancelDrag()
}

// An Input narrower than its default width is not overflow of the box
// around it, which would scroll sideways.
func TestInputIsNoOverflow(t *testing.T) {
	x := newWinHarness(t, Options{Root: div(Key("list"), Class("h-[200px] w-[200px] overflow-auto"), input(Class("w-full h-4"), DefaultValue("short")))})
	if s := scr(t, x.h.Tree(), "list"); s.max != (gfx.Point{}) {
		t.Errorf("the box around an Input that fits scrolls by %v", s.max)
	}
}
