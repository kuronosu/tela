package core

import (
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
)

func TestNegativeSpaceOverlaps(t *testing.T) {
	tr := newTestTree(t, 400, 400, div(
		div(Key("row"), Class("flex -space-x-2"),
			div(Key("a0"), Class("size-10 shrink-0")), div(Key("a1"), Class("size-10 shrink-0")), div(Key("a2"), Class("size-10 shrink-0"))),
		div(Key("col"), Class("flex flex-col -space-y-3"),
			div(Key("c0"), Class("h-10 w-10")), div(Key("c1"), Class("h-10 w-10")), div(Key("c2"), Class("h-10 w-10"))),
		div(Key("blk"), Class("-space-y-4"),
			div(Key("b0"), Class("h-10")), div(Key("b1"), Class("h-10")), div(Key("b2"), Class("h-10"))),
		div(Key("both"), Class("flex gap-2 -space-x-2"), div(Key("g0"), Class("size-10")), div(Key("g1"), Class("size-10"))),
	), nil)
	tr.Frame()
	// Each avatar starts 32 px after the previous one: 40 less the 8 of
	// the negative margin.
	wantRect(t, mustFind(t, tr, "a0"), 0, 0, 40, 40)
	wantRect(t, mustFind(t, tr, "a1"), 32, 0, 40, 40)
	wantRect(t, mustFind(t, tr, "a2"), 64, 0, 40, 40)
	wantRect(t, mustFind(t, tr, "row"), 0, 0, 400, 40)
	// Vertically (flex column and block flow): 40 less 12, and less 16.
	wantRect(t, mustFind(t, tr, "c1"), 0, 40+28, 40, 40)
	wantRect(t, mustFind(t, tr, "c2"), 0, 40+56, 40, 40)
	wantRect(t, mustFind(t, tr, "col"), 0, 40, 400, 3*40-2*12)
	wantRect(t, mustFind(t, tr, "b1"), 0, 40+96+24, 400, 40)
	wantRect(t, mustFind(t, tr, "blk"), 0, 40+96, 400, 3*40-2*16)
	// The gap and the space are independent: 8 px of gap, -8 of margin.
	wantRect(t, mustFind(t, tr, "g1"), 40, 40+96+88, 40, 40)
}

func TestSpaceCountsTheLastChildInTheDOMSense(t *testing.T) {
	tr := newTestTree(t, 400, 200, div(
		div(Key("hid"), Class("flex space-x-4"),
			div(Key("h0"), Class("size-10")), div(Key("h1"), Class("size-10")), div(Key("hx"), Class("hidden size-10"))),
		div(Key("own"), Class("flex space-x-4"),
			div(Key("o0"), Class("size-10 mr-1")), div(Key("o1"), Class("size-10"))),
	), nil)
	tr.Frame()
	// The hidden last child is still the last child: h1 keeps its margin,
	// which a flex container as wide as the window does not show; the
	// width of a fit-content one does (the gallery compares it with
	// Chromium).
	wantRect(t, mustFind(t, tr, "h1"), 56, 0, 40, 40)
	// A margin of the child on that side wins over the space.
	wantRect(t, mustFind(t, tr, "o1"), 44, 40, 40, 40)
}

func TestSpaceFollowsTheContainerStyle(t *testing.T) {
	// A restyle of the container (a class change) maps its children again.
	var set func(string)
	comp := func() Node {
		c, st := UseStateSet("flex space-x-4")
		set = st
		return div(Class(c), div(Key("x0"), Class("size-10")), div(Key("x1"), Class("size-10")))
	}
	tr := newTestTree(t, 400, 200, Component(comp), nil)
	tr.Frame()
	wantRect(t, mustFind(t, tr, "x1"), 56, 0, 40, 40)
	set("flex -space-x-2")
	tr.Frame()
	wantRect(t, mustFind(t, tr, "x1"), 32, 0, 40, 40)
	set("flex")
	tr.Frame()
	wantRect(t, mustFind(t, tr, "x1"), 40, 0, 40, 40)
}

// spacedRect returns the border box of the element with key, an inline element
// of a paragraph at the origin or an atomic inline.
func spacedRect(t *testing.T, tr *Tree, key string) gfx.Rect {
	t.Helper()
	if el := keyed(tr, key); el.box.inPara != nil {
		return el.box.inPara.para.inlineRects(el, nil)[0]
	}
	return mustFind(t, tr, key).Rect
}

// The space between the inline-level children of a paragraph is a margin at the
// inline end of each, as Tailwind's rule. The boxes are Chromium 159's (left,
// top and width in a block 384 px wide; the top of an atomic inline only).
func TestSpaceInParagraphs(t *testing.T) {
	word := func(name, s string, props ...Child) Node {
		return span(append([]Child{Key(name), Text(s)}, props...)...)
	}
	ib := func(name, class string, props ...Child) Node {
		return div(append([]Child{Key(name), Class("inline-block size-10 align-top " + class)}, props...)...)
	}
	rtl, ltr := Dir("rtl"), Dir("ltr")
	for _, c := range []struct {
		name string
		p    Node
		h    float32
		want [][3]float32
	}{
		{"rtl child", p(Key("p"), Class("space-x-4"), word("0", "aaa"), word("1", "bbb", rtl), word("2", "ccc")), 24,
			[][3]float32{{0, -1, 26.72}, {58.72, -1, 29.14}, {87.86, -1, 27.17}}},
		{"ltr child", p(Key("p"), Class("space-x-4"), rtl, word("0", "aaa", rtl), word("1", "bbb", ltr), word("2", "ccc", rtl)), 24,
			[][3]float32{{357.28, -1, 26.72}, {296.14, -1, 29.14}, {268.97, -1, 27.17}}},
		// No white space, so the line does not break at the margins.
		{"no break", p(Key("p"), Class("w-20 space-x-4"), word("0", "aaa"), word("1", "bbb"), word("2", "ccc")), 24,
			[][3]float32{{0, -1, 26.72}, {42.72, -1, 29.14}, {87.86, -1, 27.17}}},
		{"negative", p(Key("p"), Class("-space-x-2"), word("0", "aaa"), word("1", "bbb")), 24,
			[][3]float32{{0, -1, 26.72}, {18.72, -1, 29.14}}},
		{"atomic", p(Key("p"), Class("space-x-4"), ib("0", ""), ib("1", "", rtl), ib("2", "mr-1"), ib("3", "")), 40,
			[][3]float32{{0, 0, 40}, {72, 0, 40}, {112, 0, 40}, {156, 0, 40}}},
		{"both axes", p(Key("p"), Class("w-20 -space-x-2 space-y-4"), ib("0", ""), ib("1", ""), ib("2", "")), 96,
			[][3]float32{{0, 0, 40}, {32, 0, 40}, {0, 56, 40}}},
		{"nested", p(Key("p"), span(Class("space-x-4"), word("0", "aaa"), ib("1", ""), word("2", "ccc"))), 40,
			[][3]float32{{0, -1, 26.72}, {42.72, 0, 40}, {98.72, -1, 27.17}}},
		{"own margin", p(Key("p"), Class("space-x-4"), word("0", "aaa", Class("px-1")), Text("x"), word("1", "bbb", Class("mr-1")), word("2", "ccc")), 24,
			[][3]float32{{0, -1, 34.72}, {59.39, -1, 29.14}, {92.53, -1, 27.17}}},
	} {
		tr := newTestTree(t, 384, 200, div(c.p), nil)
		tr.Frame()
		if h := mustFind(t, tr, "p").Rect.Height(); h != c.h {
			t.Errorf("%s: the paragraph is %g high, want %g", c.name, h, c.h)
		}
		for i, w := range c.want {
			r := spacedRect(t, tr, string(rune('0'+i)))
			if !near(r.X0, w[0], 0.05) || !near(r.Width(), w[2], 0.05) || w[1] >= 0 && r.Y0 != w[1] {
				t.Errorf("%s: child %d at %g, %g, %g wide; want %v", c.name, i, r.X0, r.Y0, r.Width(), w)
			}
		}
	}
}

func TestSpaceInParagraphFollowsTheContainerStyle(t *testing.T) {
	var set func(string)
	comp := func() Node {
		c, st := UseStateSet("space-x-4")
		set = st
		return p(Class(c), span(Key("s"), Class("inline-block w-10"), Text("a")), span(Text("b")), span(Key("e"), Text("c")))
	}
	tr := newTestTree(t, 384, 200, Component(comp), nil)
	tr.Frame()
	at := spacedRect(t, tr, "e").X0
	for _, c := range []struct {
		class string
		d     float32
	}{{"-space-x-1", -40}, {"", -32}, {"space-x-4", 0}} {
		set(c.class)
		tr.Frame()
		if x := spacedRect(t, tr, "e").X0; !near(x-at, c.d, 0.01) {
			t.Errorf("%q moves the last child by %g, want %g", c.class, x-at, c.d)
		}
	}
}

// The space follows a change of the container's class and of its last child,
// for its atomic inlines and those of a span too.
func TestSpaceFollowsTheChildren(t *testing.T) {
	btn := func(key string) Node { return button(Key(key), Class("h-6 w-20 bg-red-500")) }
	block := func(key string) Node { return div(Key(key), Class("h-6 bg-green-500")) }
	inDiv := func(class string, kids ...Child) func() Node {
		return func() Node {
			return div(div(append([]Child{Class(class)}, kids...)...), block("after"))
		}
	}
	inSpan := func(class string, kids ...Child) func() Node {
		return func() Node { return p(span(append([]Child{Class(class)}, kids...)...)) }
	}
	abs := div(Key("abs"), Class("absolute size-4 bg-blue-500"))
	for _, c := range []struct {
		name     string
		from, to func() Node
	}{
		{"x on", inDiv("", btn("a"), btn("b"), block("c")), inDiv("space-x-4", btn("a"), btn("b"), block("c"))},
		{"x off", inDiv("space-x-4", btn("a"), btn("b"), block("c")), inDiv("", btn("a"), btn("b"), block("c"))},
		{"y", inDiv("space-y-4", btn("a"), btn("b"), block("c")), inDiv("space-y-1", btn("a"), btn("b"), block("c"))},
		{"span", inSpan("space-x-4", btn("a"), btn("b")), inSpan("space-x-1", btn("a"), btn("b"))},
		{"out of flow in a span", inSpan("space-x-4", abs, btn("b")), inSpan("space-x-1", abs, btn("b"))},
		{"a block after a button", inDiv("space-y-4", block("a"), btn("b")), inDiv("space-y-4", block("a"), btn("b"), block("c"))},
		{"one less in a span", inSpan("space-x-4", btn("a"), btn("b"), div(Class("hidden"))), inSpan("space-x-4", btn("a"), btn("b"))},
		{"the last was hidden", inDiv("space-y-4", block("a"), div(Class("hidden"))), inDiv("space-y-4", block("a"))},
		{"the last is hidden", inDiv("space-y-4", block("a")), inDiv("space-y-4", block("a"), div(Class("hidden")))},
	} {
		t.Run(c.name, func(t *testing.T) { likeMounted(t, 200, 120, c.from, c.to) })
	}
}
