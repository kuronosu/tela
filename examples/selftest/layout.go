package main

import (
	"math"
	"strings"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/core"
)

// layoutChecks are of boxes, text and what is painted. Their lengths are in
// pixels: those of the scale (h-10) follow the size of the text chosen in a phone.
var layoutChecks = []check{
	{name: "flex shares the width", run: func(t *T) {
		t.show(Div(Class("flex w-[300px] h-10 gap-[12px]"),
			Div(TestID("a"), Class("w-[60px]")), Div(TestID("b"), Class("flex-1")), Div(TestID("c"), Class("flex-2"))))
		a, b, c := t.box("#a"), t.box("#b"), t.box("#c")
		about(t, "the fixed one", a.W, 60)
		about(t, "flex-1", b.W, 72)
		about(t, "flex-2", c.W, 144)
		about(t, "the gap", c.X-(b.X+b.W), 12)
	}},
	{name: "grid with a span", run: func(t *T) {
		t.show(Div(Class("grid grid-cols-3 gap-[8px] w-[308px]"),
			Div(TestID("a"), Class("h-[40px] col-span-2")), Div(TestID("b"), Class("h-[40px]")), Div(TestID("c"), Class("h-[40px]"))))
		a, b, c := t.box("#a"), t.box("#b"), t.box("#c")
		about(t, "two columns", a.W, 202.67)
		about(t, "one column", b.W, 97.33)
		about(t, "the second row", c.Y-a.Y, 48)
		about(t, "its start", c.X, a.X)
	}},
	{name: "absolute and z-index", run: func(t *T) {
		t.show(Div(TestID("in"), Class("relative w-[200px] h-[100px] bg-white"),
			Div(Class("absolute inset-0 z-10 m-5 bg-[#ff0000]")),
			Div(TestID("br"), Class("absolute right-0 bottom-0 w-[150px] h-[80px] bg-[#0000ff]"))))
		in, br := t.box("#in"), t.box("#br")
		about(t, "right", br.X+br.W, in.X+in.W)
		about(t, "bottom", br.Y+br.H, in.Y+in.H)
		t.painted("#in", 0.5, 0.5, rgb(0xff0000))
		t.painted("#in", 0.95, 0.9, rgb(0x0000ff))
	}},
	{name: "borders, corners and gradients", run: func(t *T) {
		t.show(Div(Class("flex flex-col gap-4 p-4 bg-white"),
			Div(TestID("round"), Class("w-[100px] h-[100px] rounded-full bg-[#00ff00]")),
			Div(TestID("border"), Class("w-[100px] h-[40px] border-4 border-[#0000ff] bg-[#ffff00]")),
			Div(TestID("grad"), Class("w-[200px] h-[40px] bg-linear-to-r/srgb from-[#000000] to-[#ffffff]"))))
		t.painted("#round", 0.5, 0.5, rgb(0x00ff00))
		t.painted("#round", 0.03, 0.03, rgb(0xffffff))
		t.painted("#border", 0.02, 0.5, rgb(0x0000ff))
		t.painted("#border", 0.5, 0.5, rgb(0xffff00))
		t.paintedNear("#grad", 0.5, 0.5, rgb(0x808080), 6)
	}},
	{name: "opacity, transforms and blur", run: func(t *T) {
		t.show(Div(Class("flex flex-col gap-6 p-4 bg-white"),
			Div(TestID("half"), Class("w-[60px] h-[60px] bg-black opacity-50")),
			Div(TestID("turned"), Class("relative w-[60px] h-[60px]"), Div(Class("w-[60px] h-[20px] bg-[#ff0000] rotate-90 origin-top-left translate-x-5"))),
			Div(TestID("blur"), Class("w-[80px] h-[60px] overflow-hidden"), Div(Class("w-[40px] h-[60px] bg-black blur-sm")))))
		t.paintedNear("#half", 0.5, 0.5, rgb(0x808080), 4)
		t.painted("#turned", 0.15, 0.8, rgb(0xff0000))
		t.painted("#turned", 0.8, 0.8, rgb(0xffffff))
		b := t.box("#blur")
		if c := t.pixel(b.X+40, b.Y+30); c.R < 40 || c.R > 215 {
			t.errorf("the edge of the blurred box is %s, want a gray", hex(c))
		}
	}},
	{name: "text wraps and is cut", run: func(t *T) {
		const long = "The quick brown fox jumps over the lazy dog and runs away"
		t.show(Div(Class("p-4 flex flex-col gap-3"),
			Div(TestID("one"), Class("w-[200px] whitespace-nowrap"), Text("One line")),
			Div(TestID("wrapped"), Class("w-[200px]"), Text(long)),
			Div(TestID("cut"), Class("w-[200px] truncate"), Text(long)),
			Div(TestID("two"), Class("w-[200px] line-clamp-2"), Text(long))))
		line := t.box("#one").H
		if h := t.box("#wrapped").H; h < line*2.5 {
			t.errorf("the long text is %.1f high, want three lines of %.1f or more", h, line)
		}
		about(t, "truncate", t.box("#cut").H, line)
		about(t, "line-clamp-2", t.box("#two").H, line*2)
		if t.ink("#one") == 0 {
			t.errorf("no text is drawn")
		}
	}},
	{name: "every script has its letters", run: func(t *T) {
		for _, s := range []struct{ name, text string }{
			{"Latin", "Ñandú"}, {"Greek", "Ελλάδα"}, {"Cyrillic", "Привет"}, {"Arabic", "مرحبا"}, {"Hebrew", "שלום"},
			{"Devanagari", "नमस्ते"}, {"Thai", "สวัสดี"}, {"Chinese", "你好世界"}, {"Japanese", "こんにちは"}, {"Korean", "안녕하세요"}, {"emoji", "👩‍🚀🎉"},
		} {
			first := string([]rune(s.text)[:1])
			t.show(Div(Class("p-4 text-3xl flex gap-4"),
				Span(TestID("text"), Text(s.text)), Span(TestID("first"), Text(first)), Span(TestID("missing"), Text("\U0010FFFD"))))
			if n := t.ink("#text"); n < 40 {
				t.errorf("%s: %q draws %d pixels", s.name, s.text, n)
			}
			// A letter that no font has is the same box as any other.
			if a, b := t.box("#first"), t.box("#missing"); a.W == b.W && t.ink("#first") == t.ink("#missing") {
				t.errorf("%s: no font has %q", s.name, first)
			}
		}
	}},
	{name: "right to left", run: func(t *T) {
		t.show(Div(Dir("rtl"), TestID("row"), Class("flex w-[300px] ps-[20px]"), Div(TestID("a"), Class("w-[50px] h-5")), Div(TestID("b"), Class("w-[50px] h-5"))))
		row, a, b := t.box("#row"), t.box("#a"), t.box("#b")
		about(t, "the first is at the right", a.X+a.W, row.X+row.W-20)
		about(t, "the second at its left", b.X+b.W, a.X)
	}},
	{name: "dark mode and the theme", run: func(t *T) {
		scheme := func(s tela.ColorScheme) tela.Node {
			return Div(Scheme(s), TestID("box"), Class("w-20 h-20 bg-[#ff0000] dark:bg-[#0000ff]"))
		}
		t.show(scheme(tela.Light))
		t.painted("#box", 0.5, 0.5, rgb(0xff0000))
		t.show(scheme(tela.Dark))
		t.painted("#box", 0.5, 0.5, rgb(0x0000ff))
	}},
	{name: "a canvas draws", run: func(t *T) {
		t.show(Canvas(func(c *tela.Canvas) {
			c.FillStyle = tela.Hex("#ff0000")
			c.FillRect(0, 0, 50, 100)
			c.FillStyle = tela.Hex("#0000ff")
			c.BeginPath()
			c.Arc(75, 50, 20, 0, 2*math.Pi)
			c.Fill()
		}, TestID("canvas"), Class("w-[100px] h-[100px] bg-white")))
		t.painted("#canvas", 0.25, 0.5, rgb(0xff0000))
		t.painted("#canvas", 0.75, 0.5, rgb(0x0000ff))
		t.painted("#canvas", 0.95, 0.05, rgb(0xffffff))
	}},
	{name: "a list of 100,000 rows", run: func(t *T) {
		ref := core.NewElementRef()
		t.show(VirtualList(100_000, nil, func(i int) tela.Node { return Div(Class("h-10"), Textf("Row %d", i)) },
			ItemHeight(40), Ref(ref), Class("h-[400px]"), TestID("list")))
		if n := len(t.find("listitem")); n < 10 || n > 60 {
			t.errorf("%d rows are built, want those in view", n)
		}
		t.ui(func(*core.Host) { ref.ScrollToIndex(70_000, tela.AlignStart) })
		t.frame()
		if s := t.text("#list"); !strings.Contains(s, "Row 70000") || strings.Contains(s, "Row 1Row") {
			t.errorf("after a scroll to row 70000 the list has %q", s)
		}
	}},
}
