package core

import (
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
)

// fingerEv is touchEv of one of several fingers.
func fingerEv(a platform.PointerAction, id platform.PointerID, x, y float32) platform.PointerEvent {
	e := touchEv(a, x, y)
	e.ID = id
	return e
}

// What a finger does by the touch-action of the element it comes down on, of
// what is around it and of the list: it scrolls the list, which cancels the
// pointer, or the element has it.
func TestTouchAction(t *testing.T) {
	up, down, left, right := gfx.Point{Y: -10}, gfx.Point{Y: 10}, gfx.Point{X: -10}, gfx.Point{X: 10}
	for _, tc := range []struct {
		name             string
		list, around, el string
		way              gfx.Point // of each of six moves
		want             gfx.Point // the way the list goes, in moves
		drag             bool      // the element has OnDrag
		dragged          bool
	}{
		{name: "auto", way: up, want: down},
		{name: "none", el: "touch-none", way: up},
		{name: "none around it", around: "touch-none", way: up},
		{name: "none on the list", list: "touch-none", way: up},
		{name: "pan-y, down", el: "touch-pan-y", way: down, want: up},
		{name: "pan-y, across", el: "touch-pan-y", way: left},
		{name: "pan-y, aslant", el: "touch-pan-y", way: gfx.Point{X: 3, Y: -10}, want: down},
		{name: "pan-x and pan-y", el: "touch-pan-x", around: "touch-pan-y", way: up},
		{name: "pan-x, aslant", el: "touch-pan-x", way: gfx.Point{X: 10, Y: 3}, want: left},
		{name: "pan-down, the finger up", el: "touch-pan-down", way: up, want: down},
		{name: "pan-down, the finger down", el: "touch-pan-down", way: down},
		{name: "pan-left, the finger right", el: "touch-pan-left", way: right, want: left},
		{name: "pan-left, the finger left", el: "touch-pan-left", way: left},
		{name: "manipulation", el: "touch-manipulation", way: up, want: down},
		{name: "pinch-zoom", el: "touch-pinch-zoom", way: up},
		{name: "an inline element", el: "touch-none inline", way: up, want: down},

		{name: "a drag", drag: true, way: up, dragged: true},
		{name: "a drag, manipulation", drag: true, el: "touch-manipulation", way: up, dragged: true},
		{name: "a drag, pan-y across", drag: true, el: "touch-pan-y", way: left, dragged: true},
		{name: "a drag, pan-y", drag: true, el: "touch-pan-y", way: up, want: down},
		{name: "a drag, none", drag: true, el: "touch-none", way: up, dragged: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			moves, cancels, dragged := 0, 0, false
			args := []Child{Class("h-[900px] w-[900px] " + tc.el), Text("text"),
				On("pointermove", func(PointerEvent) { moves++ }), On("pointercancel", func(PointerEvent) { cancels++ })}
			if tc.drag {
				args = append(args, On("drag", func(DragEvent) { dragged = true }))
			}
			x := newScrollHost(t, div(Key("list"), Class("h-[300px] w-[300px] overflow-auto "+tc.list),
				div(Class("h-[900px] w-[900px] "+tc.around), div(args...))), 300, 300, Config{InstantScroll: true})
			s := keyed(x.tree(), "list").box.scr
			at := gfx.Point{X: 150, Y: 150}
			if strings.Contains(tc.el, "inline") {
				at = gfx.Point{X: 5, Y: 5} // on its text
			} else {
				x.tree().scrollDirect(s, gfx.Point{X: 300, Y: 300})
				x.settle()
			}
			from := s.pos
			x.send(fingerEv(platform.PointerDown, 7, at.X, at.Y))
			for range 6 {
				x.b.Advance(10 * time.Millisecond)
				at = at.Add(tc.way)
				x.send(fingerEv(platform.PointerMove, 7, at.X, at.Y))
			}
			d := s.pos.Sub(from)
			x.send(fingerEv(platform.PointerUp, 7, at.X, at.Y))
			sign := func(v float32) float32 {
				switch {
				case v > 0:
					return 10
				case v < 0:
					return -10
				}
				return 0
			}
			if got := (gfx.Point{X: sign(d.X), Y: sign(d.Y)}); got != tc.want {
				t.Errorf("the list scrolled by %v", d)
			}
			panned := tc.want != gfx.Point{}
			if panned != (cancels == 1) || !panned && moves != 6 {
				t.Errorf("the element heard %d moves and %d cancels", moves, cancels)
			}
			if dragged != tc.dragged {
				t.Errorf("dragged is %v", dragged)
			}
		})
	}
}

// What a page around the app is told: whether it may scroll and zoom with a
// finger.
func TestTouchActionOfThePage(t *testing.T) {
	nop := func(PointerEvent) {}
	row := func(key, class string, args ...Child) Node {
		return div(append([]Child{Key(key), Class("h-10 w-full shrink-0 " + class)}, args...)...)
	}
	var own ElementRef
	follow := []Child{On("pointerdown", nop), On("pointermove", nop)}
	x := newScrollHost(t, Component(func() Node {
		own = UseElementRef()
		return div(Class("flex h-full flex-col"),
			row("plain", ""),
			row("none", "touch-none"),
			row("inside", "touch-pan-y", div(Class("h-full touch-pinch-zoom"))),
			row("follow", "", follow...),
			row("follow y", "touch-pan-y", follow...),
			row("up", "touch-pan-up touch-pinch-zoom", follow...),
			row("list", "touch-pan-y overflow-y-auto", div(Class("h-[500px]"))),
			// As aria.UsePress does with a finger.
			row("releases", "touch-none", AttachRef(own), On("pointerdown", func(e PointerEvent) { ReleasePointerCapture(own, e.PointerID) })),
			row("list in none", "touch-none", div(Class("h-full overflow-y-auto"), div(Class("h-[500px]")))),
		)
	}), 300, 600, Config{})
	up, down, left, right := platform.Point{X: 2, Y: -20}, platform.Point{X: 2, Y: 20}, platform.Point{X: -20, Y: 2}, platform.Point{X: 20, Y: 2}
	for _, tc := range []struct {
		key  string
		used [4]bool // up, down, left, right
		zoom bool
	}{
		{"plain", [4]bool{}, true},
		{"none", [4]bool{true, true, true, true}, false},
		{"inside", [4]bool{true, true, true, true}, false},
		{"follow", [4]bool{true, true, true, true}, true},
		{"follow y", [4]bool{false, false, true, true}, false},
		{"up", [4]bool{true, false, true, true}, true},
		{"list", [4]bool{true, false, true, true}, false}, // at its start
		{"releases", [4]bool{true, true, true, true}, false},
		{"list in none", [4]bool{true, true, true, true}, false},
	} {
		at := mustFind(t, x.tree(), tc.key).Rect
		x.send(fingerEv(platform.PointerDown, 7, at.X0+10, at.Y0+10))
		for i, d := range []platform.Point{up, down, left, right} {
			if got := x.h.TouchUsed(x.w, 7, d); got != tc.used[i] {
				t.Errorf("%s, a finger moved by %v: used %v", tc.key, d, got)
			}
		}
		if got := x.h.TouchZooms(x.w, 7); got != tc.zoom {
			t.Errorf("%s: zooms %v", tc.key, got)
		}
		x.send(fingerEv(platform.PointerUp, 7, at.X0+10, at.Y0+10))
	}
	if !x.h.TouchZooms(x.w, 7) {
		t.Error("a finger that is not there keeps the page from zooming")
	}
}

// The wheel with Ctrl, which a touchpad's pinch is too, does nothing by itself
// and is used only by a handler that prevents it.
func TestPinchOfATouchpad(t *testing.T) {
	var got []WheelEvent
	x := newInput(t, div(Class("flex h-full"),
		div(Key("list"), Class("w-20 overflow-y-auto"), On("wheel", func(e WheelEvent) { got = append(got, e) }), div(Class("h-[1000px]"))),
		div(Class("w-20"), On("wheel", func(e WheelEvent) { e.PreventDefault() }))), 160, 100)
	pinch := func(px float32) bool {
		e, _ := platform.PinchScroll(platform.Point{X: px, Y: 50}, 1.25, 0, x.b.Now())
		x.wheel(e)
		return x.h.InputUsed()
	}
	frames := x.tree().Stats().Frames
	if pinch(20) || x.offset("list") != 0 || x.tree().Stats().Frames != frames {
		t.Error("a pinch that nothing prevents is used, scrolls or draws")
	}
	if len(got) != 1 || !got[0].Ctrl || got[0].DeltaX != 0 || got[0].DeltaY > -22.3 || got[0].DeltaY < -22.4 {
		t.Errorf("the pinch is %+v", got)
	}
	if !pinch(120) {
		t.Error("a pinch that is prevented is not used")
	}
	x.wheel(platform.ScrollEvent{Pos: platform.Point{X: 20, Y: 50}, Delta: platform.Point{Y: 30}})
	if len(got) != 2 || got[1].Ctrl || x.offset("list") != 30 {
		t.Errorf("the scroll after it: %+v, the list at %v", got, x.offset("list"))
	}
}
