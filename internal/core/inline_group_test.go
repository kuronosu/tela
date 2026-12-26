package core

import (
	"fmt"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// TestInlineGroupDamage: inline elements with effects (inlineGroup), over
// several lines, with positioned, atomic and out-of-flow boxes in them, that
// change, fade, scroll and are clipped: every incremental frame equals a full
// rasterization, and every partial recording and place a full one.
func TestInlineGroupDamage(t *testing.T) {
	t.Parallel()
	for _, scale := range []float64{1, 1.5} {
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
				rows := []Child{Class("h-32 w-36 shrink-0 overflow-y-auto bg-slate-100 p-1 text-sm")}
				for i := range 10 {
					rows = append(rows, p(Key(i), Class("mb-1 h-6 bg-white"+on(i%3, "overflow-hidden rounded", "")), Text("ab "),
						span(Class("bg-amber-200 transition duration-100 hover:opacity-40"+on(3+i%3, "opacity-70", "")+on(i%4, "blur-[1px]", "")), Text("cd "),
							span(Class("sticky bg-lime-300"), Text("ef")), button(Class("size-3 bg-red-500"+on(6, "relative", ""))),
							span(Class("absolute -top-1 left-2 size-3 bg-sky-500"+on(6, "-z-10", ""))))))
				}
				return div(Class("flex gap-3 p-3 text-sm"),
					div(Class("relative w-36 shrink-0"+on(7, "opacity-80", "")),
						p(Text("ab "), span(Class("bg-amber-200 outline-red-500 transition-opacity hover:opacity-30"+on(0, "opacity-50", "")+on(1, "drop-shadow-md", "")),
							Text("one two three four "), span(Class("relative top-2 bg-emerald-300"+on(2, "-z-10", "z-10")), Text("up")),
							span(Class("inline-block size-4 overflow-auto bg-red-500"+on(3, "opacity-50", "")), div(Class("h-8 w-2 bg-black"))),
							span(Class("absolute right-0 top-3 size-4 bg-sky-500"+on(4, "z-20", ""))), Text(" five")), Text(" six")),
						div(Class("h-6 bg-sky-300")),
						div(Class("relative h-6 bg-violet-300"+on(3, "z-10", ""))),
						p(Class("h-6 overflow-auto bg-white"), Text("ab "), span(Class("top-2 bg-amber-200"+on(4, "opacity-50", "")+on(5, "relative", "")), Text("clipped "),
							span(Class("bg-rose-300"+on(6, "opacity-60", "relative")), Text("more and more"))))),
					div(rows...),
					p(Class("relative z-0 h-20 w-24 shrink-0 bg-lime-200"+on(5, "isolate", "")), Text("ab "),
						span(Class("bg-amber-200"+on(6, "mix-blend-multiply", "backdrop-blur-sm")), Text("blends "), span(Class("bg-sky-300"+on(7, "mix-blend-multiply", "")), Text("in it"))),
						span(Class("isolate bg-lime-300"), Text(" cd "), span(Class("inline-block overflow-auto bg-sky-300"+on(2, "mix-blend-multiply", "")), Text("ef")))))
			})
			x := newDamageHarness(t, root, 480, 160, scale, Config{}, 23)
			for i := range 100 {
				what := x.randomOp()
				if i%4 == 0 {
					v := x.rng.IntN(256)
					set.Set(v)
					what += fmt.Sprintf(" set(%d)", v)
				}
				x.frame(what)
			}
			if x.partial+x.shifted == 0 {
				t.Error("no frame was rasterized partially")
			}
		})
	}
}

// The opacity of an inline element fades without a build, a restyle or a
// layout, and paints only around it.
func TestInlineOpacityTransition(t *testing.T) {
	x := newInput(t, div(Class("p-4"),
		p(Key("p"), Text("ab "), span(Key("s"), Class("bg-red-500 transition-opacity duration-300 ease-linear hover:opacity-50"), Text("span")), Text(" more text")),
		div(Class("h-40 bg-blue-500"))), 200, 260)
	x.frame()
	group := func() bool {
		bx := x.cs("p")
		return bx.ilay && len(bx.para.layers) == 1 && bx.para.layers[0].group
	}
	if group() {
		t.Error("a span with opacity 1 is a group")
	}
	x.send(move(45, 28))
	x.frame()
	before := x.tree().Stats()
	x.runFor(100 * time.Millisecond)
	after := x.tree().Stats()
	if o := x.cs("s").cs.Opacity; o >= 1 || o <= 0.5 || !group() {
		t.Errorf("mid-transition the opacity is %v, group %v", o, group())
	}
	if after.Frames <= before.Frames || after.Builds != before.Builds || after.Styles != before.Styles || after.Layouts != before.Layouts || after.Shapes != before.Shapes {
		t.Errorf("the transition costs more than paint: %+v -> %+v", before, after)
	}
	if d := x.tree().LastDamage(); d.Full || len(d.Rects) != 1 || d.Rects[0].Dx() > 50 || d.Rects[0].Dy() > 30 {
		t.Errorf("damage of a frame: %+v, want the span", d)
	}
	x.send(move(5, 250))
	x.settleFinite()
	if ba := x.cs("s").anim; ba != nil || group() {
		t.Errorf("after the transition: animation %+v, group %v", ba, group())
	}
}

// Hit-testing follows the painting order of an inline element with an effect:
// it is over the blocks after it, and what it holds is in its group.
func TestInlineGroupHit(t *testing.T) {
	over := div(Key("b"), Class("h-6"))
	for _, tc := range []struct {
		name string
		root Node
		x, y float32
		want string
	}{
		{"over the block after it", div(p(Text("aa "), span(Key("s"), Class("opacity-50 pb-3"), Text("span"))), over), 35, 28, "s"},
		{"without an effect", div(p(Text("aa "), span(Key("s"), Class("pb-3"), Text("span"))), over), 35, 28, "b"},
		{"under a positioned box after it", div(p(Text("aa "), span(Key("s"), Class("blur-sm pb-3"), Text("span"))), div(Key("b"), Class("relative h-6"))), 35, 28, "b"},
		{"its z-index does nothing", div(p(Text("aa "), span(Key("s"), Class("opacity-50 z-10 pb-3"), Text("span"))), div(Key("b"), Class("relative h-6"))), 35, 28, "b"},
		{"a z-index in it stays in it", div(p(Text("aa "), span(Class("opacity-50"), span(Key("s"), Class("relative z-10 pb-3"), Text("span")))), div(Key("b"), Class("relative h-6"))), 35, 28, "b"},
		{"of no opacity", div(p(Text("aa "), span(Key("s"), Class("opacity-0 pb-3"), Text("span"))), over), 35, 28, "s"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := newTestTree(t, 300, 100, div(Class("text-sm"), tc.root), nil)
			tr.Frame()
			if got := hitName(tr, tc.x, tc.y); got != tc.want {
				t.Errorf("hit %q, want %q", got, tc.want)
			}
		})
	}
}

// On pages, an inline element with an effect is a group on each of the pages
// it is on, over the blocks after it, also in an absolute box.
func TestInlineGroupOnPages(t *testing.T) {
	faded := func(class string) Node {
		return p(Class("whitespace-pre"), span(Class("pr-10 pb-5 bg-[#ff0000] "+class), Text("aa\nbb\ncc "), span(Class("relative pr-10 bg-[#ff0000]")), Text("\ndd")))
	}
	for _, c := range []struct {
		name string
		root Node
		x    int
		over string
	}{
		{"in the flow", div(Class("text-[16px] leading-[24px]"), block("952", "bg-[#00ff00]"), faded("opacity-50"), block("100", "bg-[#0000ff]")), 0, "#80007f"},
		{"blurred", div(Class("text-[16px] leading-[24px]"), block("952", "bg-[#00ff00]"), faded("opacity-50 blur-[0.1px]"), block("100", "bg-[#0000ff]")), 0, "#80007f"},
		{"in an absolute box", div(Class("relative text-[16px] leading-[24px]"),
			div(Class("absolute left-[200px] top-[952px]"), faded("opacity-50")),
			div(Class("flex"), div(Class("w-[100px]"), lines(60, "")), div(Class("w-[100px]"), lines(60, "")))), 200, "#ff7f7f"},
	} {
		pages := paginate(t, 400, 1000, c.root)
		if len(pages) < 2 {
			t.Fatalf("%s: %d pages", c.name, len(pages))
		}
		for _, q := range []struct {
			page, x, y int
			want       string
		}{{0, 8, 985, "#ff7f7f"}, {1, 45, 12, "#ff7f7f"}, {1, 45, 36, "#ff7f7f"}, {1, 45, 58, c.over}} {
			px := rasterPage(pages[q.page], 400, 1000).RGBAAt(c.x+q.x, q.y)
			if got := fmt.Sprintf("#%02x%02x%02x", px.R, px.G, px.B); got != q.want {
				t.Errorf("%s: page %d at (%d, %d) is %s, want %s", c.name, q.page, q.x, q.y, got, q.want)
			}
		}
	}
}

// TestInlineContainingBlockChanges changes what the absolute boxes in a span
// have for a containing block, and what that scrolls in, while the boxes
// stay where they are: the incremental layout and place are those of a whole
// one (checkLayout), and so are the pixels.
func TestInlineContainingBlockChanges(t *testing.T) {
	dot := func(class string) Node { return span(Class("absolute size-3 bg-red-500 " + class)) }
	for name, c := range map[string]struct {
		p, span [2]string
		kid     func() Node
	}{
		"padding": {span: [2]string{"relative bg-sky-200", "relative bg-sky-200 pb-2"}, kid: func() Node { return dot("bottom-0") }},
		"position and padding, with a transition": {span: [2]string{"transition-all bg-sky-200 py-2", "sticky transition-all bg-sky-200"}, kid: func() Node { return dot("bottom-0") }},
		"position, in a paragraph that scrolls": {p: [2]string{"h-8 overflow-auto", "h-8 overflow-auto"}, span: [2]string{"", "relative"},
			kid: func() Node { return dot("") }},
		"position, around a button": {p: [2]string{"h-8 overflow-auto", "h-8 overflow-auto"}, span: [2]string{"", "relative"},
			kid: func() Node { return span(Class("inline-block size-5 bg-sky-300"), dot("")) }},
		"a paragraph that no longer scrolls": {p: [2]string{"h-8 overflow-auto", ""}, span: [2]string{"relative", "relative"},
			kid: func() Node { return span(Class("inline-block size-5 overflow-auto"), div(Class("h-9")), dot("")) }},
	} {
		t.Run(name, func(t *testing.T) {
			var set Setter[int]
			root := Component(func() Node {
				n, s := UseState(0)
				set = s
				return div(Class("w-24 text-sm"), p(Class(c.p[n]), span(Class(c.span[n]), Text("one two three four five six seven "), c.kid())))
			})
			x := newDamageHarness(t, root, 120, 120, 1.25, Config{}, 1)
			x.move(20, 10)
			for i := range 6 {
				x.inject(platform.ScrollEvent{Pos: platform.Point{X: 20, Y: 10}, Delta: platform.Point{Y: 7}, Phase: platform.ScrollPhaseUpdate})
				x.frame("scroll")
				set.Set(1 - i%2)
				for range 12 {
					x.frame("change")
				}
			}
		})
	}
}

// TestInlineContainingBlockClip makes a span the containing block of an
// absolute box, which the clip of the paragraph cuts then: the list of the
// scroll container that paints the box is recorded again.
func TestInlineContainingBlockClip(t *testing.T) {
	var set Setter[int]
	root := Component(func() Node {
		n, s := UseState(0)
		set = s
		return div(p(div(Class("relative overflow-auto"),
			p(Class("overflow-clip"), span(Class([]string{"", "", "relative"}[n]),
				p(Class("absolute"), Text("abc")), Text("one"))))),
			span(Class([]string{"", "relative left-[10%]", "relative left-[10%]"}[n]), span(div(Class([]string{"", "mt-[5%]", "mt-[5%]"}[n])))))
	})
	x := newDamageHarness(t, root, 300, 200, 1, Config{}, 1)
	for _, n := range []int{1, 2} {
		set.Set(n)
		x.frame("position")
	}
}
