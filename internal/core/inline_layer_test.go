package core

import (
	"bytes"
	"fmt"
	"testing"
)

// TestInlineLayerDamage: positioned inline elements, painted among the
// boxes of their stacking context (Box.ilay), that move, change their
// z-index and position, lose their neighbors and are clipped and scrolled:
// every incremental frame equals a full rasterization, and every partial
// recording and place a full one.
func TestInlineLayerDamage(t *testing.T) {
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
					rows = append(rows, p(Key(i), Class("mb-1 h-6 bg-white"+on(i%3, "overflow-hidden", "")), Text("ab "),
						span(Class("top-2 bg-amber-200 hover:z-20 hover:bg-rose-500"+on(3+i%3, "relative", "static")+on(i%4, "z-10", "")), Text("cd"),
							span(Class("absolute -top-1 left-2 size-3 bg-sky-500"+on(6, "-z-10", ""))))))
				}
				var held Child = span(Class("absolute left-3 top-2 size-4 bg-sky-500"))
				if n>>7&1 == 1 {
					held = Text("more")
				}
				return div(Class("flex gap-3 p-3 text-sm"),
					div(Class("w-36 shrink-0"),
						p(Text("ab "), span(Class("relative top-3 bg-amber-200 outline-red-500 hover:left-2 hover:z-10"+on(0, "outline-2", "")), Text("one "), held),
							span(Class("relative -ml-3 bg-emerald-300"+on(1, "z-20", "")), Text("two "), span(Class("inline-block size-4 bg-red-500"+on(2, "relative top-1", ""))))),
						div(Class("h-6 bg-sky-300")),
						div(Class("relative h-6 bg-violet-300"+on(3, "z-10", ""))),
						p(Class("h-6 overflow-auto bg-white"), Text("ab "), span(Class("relative top-2 bg-amber-200"+on(4, "opacity-50", "")), Text("clipped")))),
					div(rows...),
					p(Class("relative z-0 h-20 w-24 shrink-0 overflow-hidden bg-white"+on(5, "opacity-80", "")), Text("ab "),
						span(Class("relative top-1/2 bg-amber-200"), Text("half"))))
			})
			x := newDamageHarness(t, root, 480, 160, scale, Config{}, 17)
			for i := range 80 {
				what := x.randomOp()
				if i%3 == 0 {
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

// Hit-testing follows the painting order of positioned inline elements: the
// element on top takes the point, where its offset moves it.
func TestInlineLayerHit(t *testing.T) {
	for _, tc := range []struct {
		name string
		root Node
		x, y float32
		want string
	}{
		{"over the block after it", div(p(Key("p"), Text("aa "), span(Key("s"), Class("relative top-3"), Text("span"))), div(Key("b"), Class("h-6"))), 35, 28, "s"},
		{"under a positioned box after it", div(p(Key("p"), Text("aa "), span(Key("s"), Class("relative top-3"), Text("span"))), div(Key("b"), Class("relative h-6"))), 35, 28, "b"},
		{"over it with a z-index", div(p(Key("p"), Text("aa "), span(Key("s"), Class("relative z-10 top-3"), Text("span"))), div(Key("b"), Class("relative h-6"))), 35, 28, "s"},
		{"behind the text's block", div(p(Key("p"), Text("aa "), span(Key("s"), Class("relative -z-10 top-3"), Text("span"))), div(Key("b"), Class("h-6"))), 35, 28, "b"},
		{"where it was", div(p(Key("p"), Text("aa "), span(Key("s"), Class("relative top-6"), Text("span")))), 35, 5, "p"},
		{"not on it", div(p(Key("p"), Text("aa "), span(Key("s"), Class("relative top-3"), Text("span"))), div(Key("b"), Class("h-6"))), 5, 28, "b"},
		{"clipped by its paragraph", div(p(Key("p"), Class("h-6 overflow-hidden"), Text("aa "), span(Key("s"), Class("relative top-3"), Text("span"))), div(Key("b"), Class("h-6"))), 35, 28, "b"},
		{"an atomic inline in it", div(p(Key("p"), Text("aa "), span(Key("s"), Class("relative top-3"), Text("x "), span(Key("i"), Class("inline-block size-6")))), div(Key("b"), Class("h-6"))), 45, 28, "i"},
		{"a box it holds, over a later span", div(p(Key("p"), span(Key("s"), Class("relative z-10"), Text("aaaa"), span(Key("a"), Class("absolute left-2 top-0 h-4 w-20"))), span(Key("n"), Class("relative z-0"), Text("bbbbbb")))), 45, 8, "a"},
		{"a box held by an earlier span", div(p(Key("p"), span(Key("s"), Class("relative"), Text("aaaa"), span(Key("a"), Class("absolute left-2 top-0 h-4 w-20"))), span(Key("n"), Class("relative"), Text("bbbbbb")))), 45, 8, "n"},
		{"a held box out of its paragraph", div(p(Key("p"), span(Key("s"), Class("relative z-10"), Text("aaaa"), span(Key("a"), Class("absolute left-0 top-10 size-6")))), div(Key("b"), Class("relative h-20"))), 5, 45, "a"},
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

// Insets in percent of an inline element follow the height of its
// containing block, and count as auto when it has none.
func TestInlinePercentTop(t *testing.T) {
	var set Setter[string]
	root := Component(func() Node {
		c, s := UseState("h-20")
		set = s
		return div(Class("text-sm "+c), div(Class("h-4")), Text("aa "), span(Key("s"), Class("relative top-1/2"), Text("span")))
	})
	tr := newTestTree(t, 300, 200, div(Class("flex flex-col"), root), nil)
	top := func() float32 {
		tr.Frame()
		el := keyed(tr, "s")
		pb := el.box.inPara
		return pb.para.inlineRects(el, nil)[0].Y0
	}
	base := top() - 40
	for _, tc := range []struct {
		class string
		want  float32
	}{{"h-40", 80}, {"min-h-40", 0}, {"h-40 p-4", 64}, {"h-auto", 0}, {"h-20", 40}} {
		set.Set(tc.class)
		if got := top() - base; !near(got, tc.want, 0.01) {
			t.Errorf("%s: moved by %g, want %g", tc.class, got, tc.want)
		}
	}
}

// A z-index that changes alone moves the element among the boxes of a
// stacking context whose list does not paint it: that of a scroll container
// around it.
func TestInlineLayerZChange(t *testing.T) {
	t.Parallel()
	rows := []Child{Class("h-32 w-36 overflow-y-auto text-sm")}
	for i := range 10 {
		rows = append(rows, p(Key(i), Class("h-6"), span(Key(fmt.Sprint("s", i)), Class("relative py-4 bg-amber-200 hover:z-20"), Text("row"))))
	}
	x := newDamageHarness(t, div(rows...), 200, 160, 1, Config{}, 1)
	x.move(5, 30)
	x.frame("hover")
	if got := hitName(x.tree(), 5, 24+22); got != "s1" {
		t.Errorf("over the next row's: %s, want s1", got)
	}
	x.move(180, 5)
	x.frame("leave")
	if got := hitName(x.tree(), 5, 24+22); got != "s2" {
		t.Errorf("after leaving, over the next row's: %s, want s2", got)
	}
}

// On pages, a positioned inline element is painted over the block after its
// paragraph, and under it with a negative z-index, on every page it is split
// across, as in a PDF of Chromium's. In an absolute box beside a broken row,
// which pages place on its own, it stays with the box.
func TestInlineLayerOnPages(t *testing.T) {
	const red, green, blue, white = "#ff0000", "#00ff00", "#0000ff", "#ffffff"
	span := func(class string) Node {
		return p(Class("whitespace-pre"), span(Class("pr-10 pb-5 bg-[#ff0000] "+class), Text("aa\nbb\ncc\ndd")))
	}
	at := func(pages []PrintPage, page, x, y int) string {
		c := rasterPage(pages[page], 400, 1000).RGBAAt(x, y)
		return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
	}
	doc := func(class string) Node {
		return div(Class("text-[16px] leading-[24px]"), block("952", "bg-[#00ff00]"), span(class), block("100", "bg-[#0000ff]"))
	}
	for _, c := range []struct {
		class string
		over  string // where the span's padding meets the block
	}{{"relative", red}, {"relative -z-10", blue}, {"", blue}} {
		pages := paginate(t, 400, 1000, doc(c.class))
		wantCuts(t, pages, 0, 1000, 1000, 1148)
		// The last line, the second of its page, has the end padding.
		for _, q := range []struct {
			page, x, y int
			want       string
		}{{0, 5, 900, green}, {0, 200, 990, white}, {1, 45, 36, red}, {1, 45, 58, c.over}, {1, 45, 80, blue}} {
			if got := at(pages, q.page, q.x, q.y); got != q.want {
				t.Errorf("%q: page %d at (%d, %d) is %s, want %s", c.class, q.page, q.x, q.y, got, q.want)
			}
		}
	}
	// The absolute box is beside a row that a page breaks.
	aside := func(class string) Node {
		return div(Class("relative text-[16px] leading-[24px]"),
			div(Class("absolute left-[200px] top-[960px]"), span(class)),
			div(Class("flex"), div(Class("w-[100px]"), lines(60, "")), div(Class("w-[100px]"), lines(60, ""))))
	}
	pos, plain := paginate(t, 400, 1000, aside("relative")), paginate(t, 400, 1000, aside(""))
	if len(pos) != len(plain) || len(pos) < 2 {
		t.Fatalf("%d and %d pages, want the same and more than one", len(pos), len(plain))
	}
	for i := range pos {
		if !bytes.Equal(rasterPage(pos[i], 400, 1000).Pix, rasterPage(plain[i], 400, 1000).Pix) {
			t.Errorf("page %d: a positioned span in an absolute box is not where it is without a position", i)
		}
	}
}
