package core

import (
	"fmt"
	"image/color"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/layout"
	"github.com/kuronosu/tela/internal/platform"
)

// barList is a 200x200 scroll container (key "list") of 20 red rows of
// 50 px, with more in it after them.
func barList(list, row string, clicked *[]string, more ...Child) Node {
	c := []Child{Key("list"), Class("h-[200px] w-[200px] overflow-x-hidden overflow-y-auto " + list)}
	for i := range 20 {
		k := fmt.Sprintf("r%d", i)
		c = append(c, div(Key(k), Class("h-[50px] bg-[#ff0000] "+row), On("click", func(MouseEvent) { *clicked = append(*clicked, k) })))
	}
	return div(append(c, more...)...)
}

// TestOverlayBarOrder: where the overlay scrollbar of a container is among
// the positioned boxes of its stacking context (barorder.go), as painted and
// as hit: its thumb is at (193, 20), over a red row or under a blue box.
func TestOverlayBarOrder(t *testing.T) {
	const cover = "h-[120px] w-[60px] bg-[#0000ff] " // over the thumb, scrolled too
	var clicked []string
	list := func(l, r string, more ...Child) Node { return barList(l, r, &clicked, more...) }
	box := func(class string, c ...Child) Node {
		return div(append([]Child{Key("box"), Class(class), On("click", func(MouseEvent) { clicked = append(clicked, "box") })}, c...)...)
	}
	at := "absolute left-[150px] top-0 " // of the page or the list
	cases := []struct {
		name string
		kids []Child
		// hit is what is hit at the thumb: the list, or what covers it.
		hit string
	}{
		{"static rows", []Child{list("", "")}, "list"},
		{"relative rows", []Child{list("", "relative")}, "list"},
		{"relative list", []Child{list("relative", "relative")}, "list"},
		{"isolated list", []Child{list("isolate", "relative")}, "list"},
		{"flex list, z-index", []Child{list("flex flex-col", "shrink-0 z-10")}, "list"},
		{"effects", []Child{list("", "isolate")}, "list"},
		{"sticky", []Child{list("", "", box("sticky top-0 -mt-[1000px] h-[120px] bg-[#0000ff]"))}, "list"},

		// Contained or not.
		{"absolute, contained by the page", []Child{list("", "", box(at+cover))}, "box"},
		{"absolute, contained by the list", []Child{list("relative", "", box(at+cover))}, "list"},
		{"absolute, contained by a box in the list", []Child{list("", "", div(Class("relative -mt-[1000px]"), box(at+cover)))}, "list"},
		{"absolute, among relative rows", []Child{list("", "relative", box(at+cover))}, "box"},
		{"fixed", []Child{list("relative", "", box("fixed left-[150px] top-0 "+cover))}, "box"},
		{"fixed, among relative rows with a higher z-index", []Child{list("relative", "relative z-10", box("fixed left-[150px] top-0 "+cover))}, "list"},
		{"absolute, contained by a span", []Child{list("", "",
			div(Class("-mt-[1000px]"), span(Class("relative"), Text("a"), box("absolute -top-4 left-[140px] "+cover))))}, "list"},
		{"absolute in an atomic inline, contained by a span", []Child{list("", "",
			div(Class("-mt-[1000px]"), span(Class("relative"), Text("a"), span(Class("inline-block size-4"), box("absolute -top-4 left-[140px] "+cover)))))}, "list"},

		// The z-index.
		{"z 5 in the list", []Child{list("relative", "", box(at+"z-5 "+cover))}, "list"},
		{"z 5 in the list, a sibling with 3", []Child{list("relative", "", div(Class(at+"z-5 "+cover))), box(at + "z-3 " + cover)}, "list"},
		{"z 5 in the list, a sibling with 10", []Child{list("relative", "", div(Class(at+"z-5 "+cover))), box(at + "z-10 " + cover)}, "box"},
		// The highest participant of the list is not under the thumb.
		{"z 5 elsewhere in the list, a sibling with 3", []Child{list("relative", "", div(Class("absolute left-0 top-[100px] z-5 size-4"))), box(at + "z-3 " + cover)}, "list"},
		{"z 5 out of view in the list, a sibling with 3", []Child{list("relative", "", div(Class("absolute left-0 top-[900px] z-5 size-4"))), box(at + "z-3 " + cover)}, "list"},
		{"relative rows, a sibling after the list", []Child{list("", "relative"), box(at + cover)}, "box"},
		{"relative rows, a sibling before the list", []Child{box(at + cover), list("relative", "relative")}, "list"},
		// Negative ones never count.
		{"negative z in the list, a sibling after", []Child{list("relative", "", div(Class(at+"-z-5 "+cover))), box(at + cover)}, "box"},
		{"negative z in the list, a negative sibling", []Child{list("", "relative -z-5 opacity-99"), box(at + "-z-3 " + cover)}, "list"},

		// Inside inline elements that are stacking contexts.
		{"in a span with an effect", []Child{div(Class("leading-none"), span(Class("opacity-99"),
			div(Class("inline-block align-top h-[200px] w-[200px]"), list("", "relative"))))}, "list"},
		{"in a span with a negative z-index", []Child{div(Class("isolate leading-none"), span(Class("relative -z-10"),
			div(Class("inline-block align-top h-[200px] w-[200px]"), list("", "relative"))))}, "list"},
		// What is in an inline stacking context is not among the
		// participants around it.
		{"z 5 in a span with a negative z-index", []Child{list("relative", "",
			div(Class("-mt-[1000px]"), span(Class("relative -z-10"), Text("a"), box("absolute -top-4 left-[140px] z-5 "+cover)))), box(at + cover)}, "box"},
		{"z 5 in an atomic inline in a span with a negative z-index", []Child{list("relative", "",
			div(Class("-mt-[1000px]"), span(Class("relative -z-10"), Text("a"), span(Class("inline-block relative z-5 size-4")))))}, "list"},
		// Under the clip of what contains the list, and in a transform.
		{"in a scrolled and clipping box", []Child{div(Class("h-[280px] w-[290px] overflow-y-auto"),
			div(Class("overflow-hidden rounded-lg"), list("", "relative")), div(Class("h-[600px]")))}, "list"},
		{"in a transformed box", []Child{div(Class("translate-x-0 rotate-[0.001deg]"), list("", "relative"))}, "list"},
		{"in a fading box", []Child{div(Class("opacity-99"), list("", "relative"))}, "list"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			clicked = nil
			x := newScrollHost(t, div(append([]Child{Class("relative size-[300px] bg-white")}, c.kids...)...), 300, 300, Config{InstantScroll: true})
			x.wheel(notch(20, 150, 1)) // the bars show, wherever the mouse is
			x.settle()
			s := scr(t, x.tree(), "list")
			px, py := float32(193), float32(20)
			if g := s.geo[1]; !s.barVisible(1) || !g.thumb.Contains(gfx.Point{X: px, Y: py}) {
				t.Fatalf("the thumb is not at (%g, %g): %+v", px, py, g)
			}
			pix := x.w.Frame().RGBAAt(int(px), int(py))
			covered := pix == color.RGBA{B: 255, A: 255}
			if covered != (c.hit == "box") || pix == (color.RGBA{R: 255, A: 255}) {
				t.Errorf("pixel at the thumb: %v", pix)
			}
			if got := hitName(x.tree(), px, py); got != c.hit {
				t.Errorf("hit at the thumb: %s, want %s", got, c.hit)
			}
			if n := len(x.tree().in.hit.bars); n != 0 {
				t.Errorf("a hit test left %d containers", n)
			}
			was := s.pos.Y
			x.send(move(px, py), down(px, py), moveHeld(px, py+40), up(px, py+40))
			x.settle()
			if c.hit == "box" {
				if s.pos.Y != was {
					t.Errorf("a drag on what covers the thumb scrolled from %g to %g", was, s.pos.Y)
				}
				if strings.Join(clicked, " ") != "box" {
					t.Errorf("clicked %v, want the box", clicked)
				}
				return
			}
			if d := s.pos.Y - was; !approx(d, 40*s.max.Y/(s.geo[1].length-s.geo[1].thumbLen)) {
				t.Errorf("the thumb dragged 40 px scrolled %g", d)
			}
			if len(clicked) != 0 {
				t.Errorf("the drag clicked %v", clicked)
			}
		})
	}
}

// TestClassicBarOrder: classic bars stay with their container: a positioned
// box that covers their gutter from outside its clip is over them.
func TestClassicBarOrder(t *testing.T) {
	var clicked []string
	x := newScrollHost(t, div(Class("relative size-[300px]"),
		barList("", "relative", &clicked, div(Key("box"), Class("absolute left-[150px] top-0 size-[60px]")))), 300, 300, Config{InstantScroll: true, ClassicScrollbars: true})
	if scr(t, x.tree(), "list").barsOut {
		t.Error("the classic bars are painted out of place")
	}
	for _, c := range []struct {
		y    float32
		want string
	}{{20, "box"}, {150, "list"}} {
		if got := hitName(x.tree(), 193, c.y); got != c.want {
			t.Errorf("hit at y %g: %s, want %s", c.y, got, c.want)
		}
	}
}

// TestNestedBarOrder: the bars of containers inside one another, whose
// highest participant is the same: the outer ones are painted last, and hit
// first. A container that no other one contains is on its own.
func TestNestedBarOrder(t *testing.T) {
	for _, c := range []struct{ inner, want string }{
		{"w-[200px]", "outer"}, // both bars at the right edge
		{"w-[100px]", "inner"}, // its bar is elsewhere
	} {
		root := div(Class("size-[300px]"),
			div(Key("outer"), Class("h-[200px] w-[200px] overflow-y-auto"),
				div(Key("inner"), Class("h-[190px] overflow-y-auto "+c.inner), div(Key("row"), Class("relative h-[600px] bg-[#ff0000]"))),
				div(Class("h-[400px]"))))
		x := newScrollHost(t, root, 300, 300, Config{InstantScroll: true})
		inner, outer := scr(t, x.tree(), "inner"), scr(t, x.tree(), "outer")
		if !inner.barsOut || !outer.barsOut {
			t.Fatalf("out of place: inner %v, outer %v", inner.barsOut, outer.barsOut)
		}
		x.tree().barActivity(inner)
		x.tree().barActivity(outer)
		x.send(move(50, 50))
		x.frame()
		var order []string
		for _, l := range x.tree().Layers() {
			if l.Kind == "scrollbars" && l.Element.box.parent != nil && l.Element.keyed {
				order = append(order, keyName(l.Element))
			}
		}
		if got := strings.Join(order, " "); got != "inner outer" {
			t.Errorf("painted %q, want inner outer", got)
		}
		at := inner.geo[1].thumb.Center()
		if got := hitName(x.tree(), at.X, at.Y); got != c.want {
			t.Errorf("%s: hit at the inner thumb: %s, want %s", c.inner, got, c.want)
		}
	}
}

// TestBarOrderDamage: containers whose bars start and stop being out of
// place, move among the participants of their stacking context, scroll,
// show, grow and fade: every incremental frame equals a full rasterization,
// and every partial recording and place a full one (TestMain).
func TestBarOrderDamage(t *testing.T) {
	for _, scale := range []float64{1, 1.5, 2} {
		t.Run(fmt.Sprintf("x%g", scale), func(t *testing.T) {
			var set Setter[int]
			root := Component(func() Node {
				n, s := UseState(0)
				set = s
				on := func(i int, a, b string) string {
					if n>>i&1 == 1 {
						return " " + a
					}
					return " " + b
				}
				rows := []Child{Key("list"), Class("h-32 w-36 shrink-0 bg-slate-100 text-sm overflow-y-auto" +
					on(3, "isolate", "") + on(4, "scrollbar-classic", "") + on(5, "relative", "") + on(12, "opacity-80", "") + on(13, "overflow-x-hidden", ""))}
				count := 12
				if n>>6&1 == 1 {
					count = 2 // it does not overflow
				}
				for i := range count {
					z := ""
					if i == 1 {
						z = on(1, "z-20", "") + on(2, "-z-10", "")
					}
					rows = append(rows, div(Key(i), Class("h-6 w-40 bg-amber-200 hover:bg-rose-400"+on(0, "relative", "")+z), Textf("Row %d", i)))
				}
				if n>>7&1 == 1 {
					rows = append(rows, div(Key("abs"), Class("absolute left-28 top-2 h-10 w-10 bg-sky-500/80"+on(8, "z-10", ""))))
				}
				inner := []Child{Class("h-20 w-28 overflow-auto bg-emerald-100" + on(9, "sticky top-0", "relative"))}
				for i := range 6 {
					inner = append(inner, div(Key(i), Class("h-6 w-40 bg-violet-300"+on(10, "relative", ""))))
				}
				return div(Class("relative flex h-screen gap-3 bg-white p-3"),
					// (A group around the list, record.go.)
					div(Class("shrink-0"), div(rows...), div(Class("h-1 bg-sky-300")), div(Class("h-1 bg-red-300")), div(Class("h-1 bg-sky-300"))),
					div(Class("h-36 w-36 shrink-0 overflow-y-auto rounded-lg bg-slate-200"), div(Class("h-4")), div(inner...), div(Class("relative h-60 w-10 bg-teal-300"))),
					div(Class("absolute left-32 top-16 size-8 bg-pink-500"+on(11, "z-15", ""))))
			})
			x := newDamageHarness(t, root, 340, 170, scale, Config{InstantScroll: true}, 7)
			n := 0
			step := func(bits ...int) {
				t.Helper()
				for _, b := range bits {
					n ^= 1 << b
				}
				set.Set(n)
				x.frame(fmt.Sprintf("state %014b", n))
			}
			wheel := func(px, py, d float32) {
				x.move(px, py)
				x.inject(notch(px, py, d))
				x.frame(fmt.Sprintf("wheel %g at (%g,%g)", d, px, py))
			}
			over := func() {
				x.move(152, 40) // over the bar of the list
				x.frame("over the bar")
				x.frame("over the bar")
				x.move(60, 133) // over its horizontal one
				x.frame("over the horizontal bar")
				x.move(285, 60) // over that of the container in the other one
				x.frame("over the inner bar")
				x.move(60, 40)
				x.frame("over a row")
			}
			for _, bits := range [][]int{{0}, {10}, {10}, {1}, {11}, {2}, {1}, {2}, {3}, {3}, {4}, {4}, {5}, {7}, {8}, {5}, {6}, {6}, {10}, {9}, {12}, {12}, {6}, {13}, {13}, {6}, {0}, {0}, {0}, {7}, {0, 7}} {
				step(bits...)
				over()
				wheel(60, 60, 1)
				wheel(230, 60, 1)
				wheel(60, 60, -1)
			}
			for i := range 40 {
				x.b.Advance(overlayHold / 16)
				x.b.Wake()
				x.frame(fmt.Sprintf("fade %d", i))
			}
			for range 150 {
				if x.rng.IntN(3) == 0 {
					step(x.rng.IntN(14))
					continue
				}
				x.frame(x.randomOp())
			}
			if x.shifted == 0 || x.partial == 0 {
				t.Errorf("%d frames: %d full, %d shifted, %d partial", x.frames, x.full, x.shifted, x.partial)
			}
		})
	}
}

// TestBarOrderRecordsLittle: a hover on a row under a bar out of place, and
// the fade of the bar, record no list of the stacking context.
func TestBarOrderRecordsLittle(t *testing.T) {
	var clicked []string
	x := newDamageHarness(t, div(Class("size-[300px] bg-white"), barList("", "relative hover:bg-[#00ff00]", &clicked)), 300, 300, 1, Config{InstantScroll: true}, 1)
	x.move(50, 20)
	x.frame("show")
	x.inject(notch(50, 20, 1))
	x.frame("scroll")
	x.frame("hover after the scroll")
	x.move(50, 70)
	x.frame("hover")
	tr := x.tree()
	if tr.lay.root.paint == tr.lay.paints {
		t.Error("a hover recorded the list of the root")
	}
	x.b.Advance(overlayHold + overlayFade/2)
	x.b.Wake()
	x.frame("fade")
	if n := tr.lay.recorded - recordedOf(tr, layerBars); n != 0 {
		t.Errorf("a fade recorded %d layers besides the scrollbars", n)
	}
}

// TestBarOrderStartsToScroll: a container whose overlay bars start and stop
// being shown, with nothing else that its stacking context reads changed.
func TestBarOrderStartsToScroll(t *testing.T) {
	var set Setter[int]
	root := Component(func() Node {
		n, s := UseState(0)
		set = s
		x := "overflow-x-hidden"
		if n == 1 {
			x = "overflow-x-auto"
		}
		return div(Class("size-[300px] bg-white"),
			div( // a group (record.go)
				div(Key("list"), Class("h-[100px] w-[200px] overflow-y-auto "+x), div(Class("relative h-[80px] w-[400px] bg-red-500"))),
				div(Class("h-1")), div(Class("h-1")), div(Class("h-1"))))
	})
	x := newDamageHarness(t, root, 300, 300, 1, Config{InstantScroll: true}, 1)
	for i := range 4 {
		shows := i%2 == 0
		x.move(50, 50)
		x.frame("away from the bar")
		set.Set(1 - i%2)
		x.frame("another overflow")
		x.move(50, 95)
		x.frame("near the bar")
		s := scr(t, x.tree(), "list")
		if s.barsOut != shows || s.barVisible(0) != shows {
			t.Errorf("step %d: out of place %v, visible %v, want %v", i, s.barsOut, s.barVisible(0), shows)
		}
	}
}

// TestBarOrderHitAfterDrop: a press on a list that takes it away, or its
// scrolling, is followed by a hit test (the cursor's) before the next frame
// places the boxes: the list has no bars any more.
func TestBarOrderHitAfterDrop(t *testing.T) {
	for _, after := range []string{"unmounted", "overflow-visible"} {
		t.Run(after, func(t *testing.T) {
			var clicked []string
			root := Component(func() Node {
				gone, set := UseState(false)
				list := barList("", "relative", &clicked)
				if gone && after == "unmounted" {
					list = nil
				} else if gone {
					list = div(Key("list"), Class("h-[200px] w-[200px] overflow-visible"), div(Class("relative h-[1000px]")))
				}
				return div(Class("relative size-[300px] bg-white"), On("click", func(MouseEvent) { set.Set(true) }), list)
			})
			x := newScrollHost(t, root, 300, 300, Config{InstantScroll: true})
			x.wheel(notch(20, 100, 1)) // the bars show
			x.settle()
			if s := scr(t, x.tree(), "list"); !s.barsOut || !s.barVisible(1) {
				t.Fatalf("out of place %v, visible %v", s.barsOut, s.barVisible(1))
			}
			x.send(move(100, 20), down(100, 20), up(100, 20))
			x.tree().HitTest(193, 20)
			x.settle()
			if got := hitName(x.tree(), 193, 20); got == "r0" {
				t.Errorf("hit where the list was: %s", got)
			}
		})
	}
}

// TestBarOrderRule compares the place of the bars among the participants of
// random trees with the rule read plainly: up the containing-block chain of
// every participant (contained).
func TestBarOrderRule(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	contained := func(b, c *Box) bool {
		for b = containingBlock(b); b != nil; b = containingBlock(b) {
			if b == c {
				return true
			}
		}
		return false
	}
	pick := func(s ...string) string { return s[rng.IntN(len(s))] + " " }
	var tree func(depth int) Node
	tree = func(depth int) Node {
		if rng.IntN(6) == 0 {
			// The containing block of the absolute boxes in a span.
			return div(Class(pick("", "relative", "overflow-y-auto h-10")), Text("ab "), span(Class(pick("", "relative")), Text("cd "),
				span(Class("inline-block "+pick("", "relative", "overflow-y-auto h-8")), div(Class("h-20 "+pick("absolute", "fixed", "relative", "")))),
				span(Class(pick("absolute", "fixed")+pick("", "z-3", "-z-3"))), tree(depth-1)))
		}
		c := []Child{Class(pick("", "", "", "relative", "absolute", "fixed", "sticky top-0") + pick("", "", "z-3", "-z-3", "z-7", "z-0") +
			pick("", "", "overflow-y-auto h-20 w-20", "overflow-auto h-20 w-20", "overflow-hidden h-20 w-20") +
			pick("", "", "", "", "translate-x-1", "opacity-50", "isolate", "scrollbar-classic") + pick("", "", "flex flex-col"))}
		n := rng.IntN(5)
		if rng.IntN(20) == 0 {
			n = 70 // runs of children (aggChunks)
		}
		for i := range n {
			if depth > 0 && i < 5 {
				c = append(c, tree(depth-1))
			} else {
				c = append(c, div(Class("h-10 "+pick("", "", "relative", "absolute"))))
			}
		}
		return div(c...)
	}
	moved, stayed := 0, 0
	for i := range 60 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			x := newScrollHost(t, div(tree(5), tree(5)), 300, 300, Config{})
			tr := x.tree()
			var check func(sc *Box)
			check = func(sc *Box) {
				p := painter{t: tr, scale: 1}
				p.collectStack(sc)
				if len(p.bars) != 0 {
					t.Fatalf("%d containers left", len(p.bars))
				}
				items := p.items
				// The containers in sc.
				var walk func(b *Box)
				walk = func(b *Box) {
					for _, k := range b.kids {
						if k.ls.Display == layout.DisplayNone {
							continue
						}
						if stacking(k) {
							check(k)
							continue
						}
						walk(k)
						s := k.scr
						if s == nil {
							continue
						}
						at, want := -1, -1
						for j, it := range items {
							if it.bx == k && it.piece == pieceBars {
								if at >= 0 {
									t.Fatalf("the bars of %s twice", tr.describeBox(k))
								}
								at = j
							} else if it.piece != pieceBars && it.z >= 0 && (contained(it.bx, k) || it.piece > 0 && it.bx == k) {
								want = j
							}
						}
						if !s.scrolls() || tr.classicBars(k.pcs) {
							want = -1
						}
						if s.barsOut != (want >= 0) || (at >= 0) != s.barsOut {
							t.Fatalf("bars of %s: out of place %v, item %d, highest participant %d", tr.describeBox(k), s.barsOut, at, want)
						}
						if at < 0 {
							stayed++
							continue
						}
						moved++
						// Only bars of containers in this one between.
						for j := want + 1; j < at; j++ {
							if it := items[j]; it.piece != pieceBars || !contained(it.bx, k) {
								t.Fatalf("something between the bars of %s and its highest participant", tr.describeBox(k))
							}
						}
						if at < want {
							t.Fatalf("the bars of %s are under its highest participant", tr.describeBox(k))
						}
					}
				}
				walk(sc)
			}
			check(tr.rootBox)
		})
	}
	if moved < 50 || stayed < 50 {
		t.Errorf("%d bars out of place, %d in place", moved, stayed)
	}
}

// TestBarOrderInsets: in a window with insets, whose root puts the clip of
// the safe area around each participant (insets.go), the bars among them are
// inside it too.
func TestBarOrderInsets(t *testing.T) {
	var clicked []string
	x := newDamageHarness(t, div(Class("h-full bg-white"), barList("", "relative", &clicked)), 300, 300, 1.5, Config{InstantScroll: true}, 1)
	x.w.SetInsets(platform.Insets{Top: 40, Bottom: 20}, 0)
	x.frame("insets")
	x.move(193, 60)
	x.frame("over the bar")
	x.inject(notch(193, 60, 1))
	x.frame("scroll")
	x.frame("after the scroll")
	at := scr(t, x.tree(), "list").geo[1].thumb.Center()
	if at.Y < 40 || hitName(x.tree(), at.X, at.Y) != "list" {
		t.Errorf("hit at the thumb, %v: %s, want list", at, hitName(x.tree(), at.X, at.Y))
	}
	if c := x.w.Frame().RGBAAt(int(at.X*1.5), int(at.Y*1.5)); c == (color.RGBA{R: 255, A: 255}) {
		t.Errorf("no thumb at %v", at)
	}
}
