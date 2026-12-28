package core

import (
	"fmt"
	"image"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
)

// hoistedCellsScene is a scroll container holding a grid of positioned
// cells with text (the days of calendars: kit's Day cell is `relative`),
// so every cell is a hoisted participant of the root stacking context,
// painted in a chunk of its own after the container's content and before
// its scrollbars.
func hoistedCellsScene(ref *ElementRef, rows int) Node {
	comp := func() Node {
		*ref = UseElementRef()
		weeks := make([]Child, rows)
		for w := range weeks {
			days := make([]Child, 7)
			for d := range days {
				n := w*7 + d
				cls := "relative flex size-8 items-center justify-center text-sm"
				if n%9 == 0 {
					cls += " rounded-md bg-slate-100"
				}
				days[d] = div(Key(d), Class(cls), Textf("%d", n%31+1))
			}
			weeks[w] = div(Key(w), Class("flex gap-1 rounded bg-slate-50"), Fragment(days...))
		}
		return div(Class("flex h-screen flex-col bg-white"),
			div(Class("h-10 shrink-0 bg-slate-800 px-3 text-white"), Text("Header")),
			div(AttachRef(*ref), Class("grow overflow-y-auto bg-white"),
				div(Class("flex flex-col gap-1 p-4"), div(Class("text-sm font-medium"), Text("October 2026")), Fragment(weeks...))))
	}
	return Component(comp)
}

// TestScrollShiftsHoistedCells checks that scrolling a container whose
// content is hundreds of positioned cells shifts their pixels with the
// content (they continue the shifted group, ADR-161) instead of damaging
// every cell at its old and new position: a few rectangles, a small
// rasterized area, and the pixels of a full rendering.
func TestScrollShiftsHoistedCells(t *testing.T) {
	for _, scale := range []float64{1, 2} {
		t.Run(fmt.Sprintf("x%g", scale), func(t *testing.T) {
			var ref ElementRef
			x := newDamageHarness(t, hoistedCellsScene(&ref, 60), 360, 420, scale, Config{InstantScroll: true}, 1)
			ref.ScrollBy(0, 24)
			x.frame("first scroll")
			for i := range 6 {
				ref.ScrollBy(0, 21)
				x.frame(fmt.Sprintf("scroll %d", i))
				checkShifted(t, x, scale, fmt.Sprintf("scroll %d", i))
			}
		})
	}
}

// checkShifted checks that the last frame of x, a scroll in a window of
// 360x420, shifted the pixels of a container, and rasterized little: the
// exposed strip, the scrollbars and their fade, the anti-aliased edges of the
// scrollport.
func checkShifted(t *testing.T, x *damageHarness, scale float64, what string) {
	t.Helper()
	d, area := x.tree().LastDamage(), 0
	for _, r := range d.Rects {
		area += r.Dx() * r.Dy()
	}
	if full := int(360*scale) * int(420*scale); d.Full || len(d.Shifts) != 1 || area > full/6 {
		t.Errorf("%s: full %v, %d shifts, %d device px rasterized of %d (%d rectangles): the cells were damaged instead of shifted", what, d.Full, len(d.Shifts), area, full, len(d.Rects))
	}
}

// TestScrollShiftsNestedCells: the positioned boxes inside a box that clips
// them (another scroll container, a card with overflow-hidden) are all led by
// it in the scroll space around it, and shift with that space one by one
// (findUnits pairs them by what they paint), at any depth and whichever of
// the containers scrolls.
func TestScrollShiftsNestedCells(t *testing.T) {
	rows := func(n int, class string) []Child {
		out := make([]Child, n)
		for i := range out {
			out[i] = div(Key(i), Class("h-8 shrink-0 border-b px-2 text-sm hover:bg-amber-200 "+class), Textf("Row number %d", i))
		}
		return out
	}
	list := func(key, class string, kids ...Child) Node {
		return div(append([]Child{Key(key), Class("shrink-0 bg-white " + class)}, kids...)...)
	}
	page := func(kids ...Child) Node {
		return div(append([]Child{Key("page"), Class("flex h-screen flex-col gap-4 overflow-y-auto bg-slate-100 p-4")},
			append(kids, div(Class("h-[900px] shrink-0")))...)...)
	}
	card := func(k string) Node { return list(k, "relative overflow-hidden rounded-xl", rows(8, "relative")...) }
	inner := list("inner", "h-60 overflow-y-auto rounded-lg", rows(30, "relative")...)
	for _, c := range []struct {
		name    string
		root    Node
		scrolls []string
	}{
		{"a list in a page", page(inner), []string{"page", "inner"}},
		{"three levels", page(list("mid", "h-72 overflow-y-auto p-2", inner, div(Class("h-80")))), []string{"page", "mid", "inner"}},
		{"rows with a z-index", page(list("inner", "h-60 overflow-y-auto", rows(30, "relative z-10")...)), []string{"page", "inner"}},
		{"cards", page(card("a"), card("b"), card("c")), []string{"page"}},
		{"a wide list", page(list("inner", "overflow-x-auto", list("wide", "w-[900px]", rows(8, "relative")...))), []string{"page", "inner"}},
	} {
		for _, scale := range []float64{1, 1.5, 2} {
			t.Run(fmt.Sprintf("%s x%g", c.name, scale), func(t *testing.T) {
				x := newDamageHarness(t, c.root, 360, 420, scale, Config{InstantScroll: true}, 3)
				by := func(key string, d float32) {
					s := scr(t, x.tree(), key) // it overflows in one axis
					x.tree().scrollDirect(s, s.pos.Add(gfx.Point{X: d, Y: d}))
				}
				for _, key := range c.scrolls {
					by(key, 6)
					x.frame("first scroll of " + key)
					for i := range 6 {
						by(key, 12)
						what := fmt.Sprintf("%s, scroll %d", key, i)
						x.frame(what)
						checkShifted(t, x, scale, what)
					}
				}
				// All of them in any order, with the pointer over the rows.
				for i := range 60 {
					if i%7 == 0 {
						x.move(float32(20+x.rng.IntN(330)), float32(x.rng.IntN(420)))
					}
					for _, key := range c.scrolls {
						if x.rng.IntN(2) == 0 {
							by(key, float32(x.rng.IntN(61)-30))
						}
					}
					x.frame(fmt.Sprintf("random %d", i))
				}
			})
		}
	}
}

// TestMergeRectsManyScattered checks that thousands of scattered damage
// rectangles (glyphs of cells far apart, which no pair merges cheaply)
// are merged into at most maxDamageRects rectangles that cover them all,
// through the grid of clusterRects (ADR-161: merged pair by pair, they
// took hundreds of milliseconds per frame).
func TestMergeRectsManyScattered(t *testing.T) {
	var in []image.Rectangle
	for y := range 60 {
		for x := range 40 {
			in = append(in, image.Rect(x*32+12, y*32+10, x*32+20, y*32+22))
		}
	}
	out := mergeRects(in)
	if len(out) == 0 || len(out) > maxDamageRects {
		t.Fatalf("%d rectangles, want 1 to %d", len(out), maxDamageRects)
	}
	for _, r := range in {
		covered := false
		for _, o := range out {
			if r.In(o) {
				covered = true
				break
			}
		}
		if !covered {
			t.Fatalf("%v is in no merged rectangle", r)
		}
	}
	// Below the threshold the pairwise merge alone runs, as before.
	small := []image.Rectangle{image.Rect(0, 0, 10, 10), image.Rect(10, 0, 20, 10), image.Rect(200, 200, 210, 210)}
	if got := mergeRects(small); len(got) != 2 || got[0] != image.Rect(0, 0, 20, 10) || got[1] != small[2] {
		t.Errorf("small input merged to %v", got)
	}
}
