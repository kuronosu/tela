package core

import (
	"bytes"
	"encoding/json"
	"image"
	"slices"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/style"
)

// Inline boxes and atomic inlines (inline.go, structure.go): box
// generation, hit-testing on fragments, hover repaints, focus into
// buttons in text, semantics bounds and the inspect JSON.

func TestAtomicInlineStructure(t *testing.T) {
	root := div(
		p(Key("p"), Text("Click "), button(Key("b"), Text("Save")), Text(" now")),
		div(Key("lone"), button(Key("b2"), Text("Alone"))),
		div(Key("flex"), Class("flex"), button(Key("b3"), Text("Item"))),
		div(Key("block"), Text("x"), button(Key("b4"), Class("block"), Text("Block"))),
	)
	tr := newTestTree(t, 400, 300, root, nil)
	tr.Frame()
	// A paragraph with an atomic inline: one paragraph box, the button is
	// its child.
	pb := keyed(tr, "p").box
	b := keyed(tr, "b").box
	if pb.mode != modeParagraph || len(pb.kids) != 1 || pb.kids[0] != b || b.parent != pb {
		t.Fatalf("p: mode %v, kids %v", pb.mode, pb.kids)
	}
	// The button sits on the line, after "Click ".
	lay := pb.para.lay
	if lay.NumLines() != 1 {
		t.Errorf("%d lines, want 1", lay.NumLines())
	}
	bl := b.ld.Layout()
	if bl.Location.X < 30 || bl.Location.Y < 0 || bl.Location.Y > 4 {
		t.Errorf("button at %v", bl.Location)
	}
	// A lone button in a block is on a line too: an anonymous line box,
	// its paragraph is the div's.
	if lone := keyed(tr, "lone").box; lone.mode != modeParagraph || len(lone.kids) != 1 {
		t.Errorf("lone: mode %v kids %d", lone.mode, len(lone.kids))
	}
	// In a flex container a button is a flex item; display: block is
	// block-level.
	if fb := keyed(tr, "flex").box; fb.mode != modeContainer || fb.kids[0] != keyed(tr, "b3").box {
		t.Errorf("flex: the button is not a flex item")
	}
	if bb := keyed(tr, "block").box; bb.mode != modeContainer || len(bb.kids) != 2 {
		t.Errorf("block button: mode %v, %d kids", bb.mode, len(bb.kids))
	}
}

func TestInlineHitTest(t *testing.T) {
	root := div(Class("p-0"),
		p(Key("p"), Class("w-[300px] leading-6"),
			Text("Go "), anchor(Key("a"), Class("px-4 py-1"), Text("docs")), Text(" or "),
			button(Key("b"), Class("px-2"), Text("Save")), Text(" or "),
			code(Key("c"), Class("bg-slate-100 px-1"), Text("x"))),
	)
	tr := newTestTree(t, 400, 300, root, nil)
	tr.Frame()
	pb := keyed(tr, "p").box
	frags := pb.para.fragments()
	if len(frags) != 2 {
		t.Fatalf("%d fragments, want 2", len(frags))
	}
	a := pb.para.fragBox(keyed(tr, "a").box.cs, &frags[0])
	// The padding of the link: left of its text, and above the line box
	// is outside the paragraph box (py-1 grows 4 px past the content area,
	// which is 2 px inside the 24 px line).
	if got := hitName(tr, a.X0+2, 12); got != "a" {
		t.Errorf("on the link's padding: %s, want a", got)
	}
	if got := hitName(tr, a.X0+a.Width()/2, 12); got != "a" {
		t.Errorf("on the link's text: %s, want a", got)
	}
	if got := hitName(tr, a.X0-2, 12); got != "p" {
		t.Errorf("before the link: %s, want p", got)
	}
	bl := keyed(tr, "b").box.ld.Layout()
	if got := hitName(tr, bl.Location.X+3, bl.Location.Y+bl.Size.H/2); got != "b" {
		t.Errorf("on the button's padding: %s, want b", got)
	}
	cb := pb.para.fragBox(keyed(tr, "c").box.cs, &frags[1])
	if got := hitName(tr, cb.X0+1, 12); got != "c" {
		t.Errorf("on the code's padding: %s, want c", got)
	}
}

func TestInlineHoverRepaint(t *testing.T) {
	root := div(Class("p-4"),
		p(Class("w-[300px]"), Text("Read the "), anchor(Key("a"), Class("rounded px-1 hover:bg-sky-200 hover:px-2"), Text("documentation")), Text(" first.")),
		p(Text("Second "), span(Class("rounded-md bg-amber-100 px-2 shadow-sm hover:bg-amber-300"), Text("chip")), Text(" end")),
	)
	x := newDamageHarness(t, root, 400, 200, 2, Config{}, 1)
	frag := func() gfx.Rect {
		pb := keyed(x.tree(), "a").box.inPara
		r := pb.para.inlineRects(keyed(x.tree(), "a"), nil)[0]
		c := contentRect(pb.u, pb.ld.Layout())
		return r.Translate(c.X0, c.Y0)
	}
	before := frag()
	x.move(before.X0+10, before.Y0+5)
	x.frame("hover link")
	after := frag()
	// hover:px-2 lays the paragraph out again: the link is 8 px wider.
	if d := after.Width() - before.Width(); d < 7.9 || d > 8.1 {
		t.Errorf("the hovered link is %g px wider, want 8", d)
	}
	x.move(10, 180)
	x.frame("leave")
	x.move(80, 50)
	x.frame("hover chip")
	x.move(10, 180)
	x.frame("leave chip")
}

// A relative inline element whose insets change (hover:top-2) moves with
// its content and its absolute children, repainted where it was and where
// it goes (ADR-268).
func TestInlineRelativeOffsetChange(t *testing.T) {
	root := div(Class("p-4"),
		p(Key("p"), Class("w-[300px]"), Text("A "),
			span(Key("s"), Class("relative rounded bg-amber-100 px-1 hover:top-2 hover:left-3"), Text("tooltip"),
				span(Key("bar"), Class("absolute top-full left-0 h-1 w-full bg-amber-500"))),
			Text(" anchor.")),
	)
	x := newDamageHarness(t, root, 400, 200, 2, Config{}, 1)
	frag := func() gfx.Rect {
		pb := keyed(x.tree(), "s").box.inPara
		r := pb.para.inlineRects(keyed(x.tree(), "s"), nil)[0]
		c := contentRect(pb.u, pb.ld.Layout())
		return r.Translate(c.X0, c.Y0)
	}
	bar := func() gfx.Rect { return x.tree().boxWindowRect(keyed(x.tree(), "bar").box) }
	f0, b0 := frag(), bar()
	if !near(b0.Y0, f0.Y1, 0.01) || !near(b0.X0, f0.X0, 0.01) || !near(b0.Width(), f0.Width(), 0.01) {
		t.Errorf("bar %v, want under the span %v", b0, f0)
	}
	x.move(f0.X0+10, f0.Y0+5)
	x.frame("hover")
	f1, b1 := frag(), bar()
	if !near(f1.X0, f0.X0+12, 0.01) || !near(f1.Y0, f0.Y0+8, 0.01) {
		t.Errorf("hovered span %v, want %v moved by (12, 8)", f1, f0)
	}
	if !near(b1.X0, b0.X0+12, 0.01) || !near(b1.Y0, b0.Y0+8, 0.01) {
		t.Errorf("hovered bar %v, want %v moved by (12, 8)", b1, b0)
	}
	x.move(10, 180)
	x.frame("leave")
	if f2 := frag(); !near(f2.X0, f0.X0, 0.01) || !near(f2.Y0, f0.Y0, 0.01) {
		t.Errorf("span %v after leaving, want %v", f2, f0)
	}
}

// An absolute box in a button of a relative box, whose content is a
// paragraph: placed in the relative box, also when it starts or stops being
// one (a badge in a Button).
func TestAbsoluteInAtomicInline(t *testing.T) {
	step := func(outer, inner string) func() Node {
		return func() Node {
			return div(Class("p-4"), div(Class("h-20 w-40 "+outer),
				button(Class("h-6 w-20 bg-red-500"), div(Key("a"), Class("top-1/2 left-1/2 size-4 bg-blue-500 "+inner)))))
		}
	}
	tr := newTestTree(t, 200, 200, step("relative", "absolute")(), nil)
	tr.Frame()
	wantRect(t, mustFind(t, tr, "a"), 16+80, 16+40, 16, 16)
	likeMounted(t, 200, 200, step("", "absolute"), step("relative", "absolute"))
	likeMounted(t, 200, 200, step("", "absolute"), step("translate-x-2", "absolute"))
	likeMounted(t, 200, 200, step("relative", "absolute"), step("", "absolute"))
	likeMounted(t, 200, 200, step("relative", ""), step("relative", "absolute"))
}

// An absolute box in an atomic inline of a span that is positioned, or has a
// filter, is placed in the span, as Chromium 159 places it: from the first of
// its fragments to the last.
func TestAbsoluteInAtomicInlineOfSpan(t *testing.T) {
	const long = "bb and more words that go on several lines "
	doc := func(para, class, text, atom, abs string) Node {
		return div(Class("relative p-1"), p(Class(para), Text("aa "),
			span(Class(class), Text(text), span(Class(atom), Text("x"), span(Key("a"), Class("absolute size-[6px] bg-blue-500 "+abs))), Text(" cc")), Text(" dd")))
	}
	for _, c := range []struct {
		class, text, atom, abs string
		x, y                   float32
	}{
		{"relative px-2", "bb ", "inline-block", "right-0 top-0", 91.38, 6},
		{"relative px-2", "bb ", "inline-block", "left-[3px] bottom-0", 29.27, 20},
		{"relative px-2", "bb ", "inline-flex", "left-1/2 top-1/2", 61.81, 16},
		{"relative border-2 left-[5px] top-[3px]", "bb ", "inline-block", "right-0 top-0", 82.38, 9},
		{"relative px-2", long, "inline-block", "right-0 top-0", 181.45, 6},
		{"relative px-2", long, "inline-flex", "left-[3px] bottom-0", 29.27, 44},
		{"blur-[2px]", "bb ", "inline-block", "right-0 top-0", 75.38, 6},
		{"relative px-2", "bb ", "inline-block relative", "left-0 top-0", 58.14, 4},
		{"opacity-50", "bb ", "inline-block", "right-0 top-0", 234, 0},
	} {
		tr := newTestTree(t, 240, 120, doc("", c.class, c.text, c.atom, c.abs), nil)
		tr.Frame()
		if r := keyed(tr, "a").box.u; !near(r.X0, c.x, 0.06) || !near(r.Y0, c.y, 0.06) || r.Width() != 6 {
			t.Errorf("%q, %q, %q: the box is at %.2f, %.2f, want %.2f, %.2f", c.class, c.atom, c.abs, r.X0, r.Y0, c.x, c.y)
		}
	}
	var parts []Node
	for _, class := range []string{"relative px-2", "", "relative top-1", "blur-sm", "relative px-2 bottom-1", "opacity-50"} {
		for _, abs := range []string{"right-0 top-0", "left-1/2 bottom-0", ""} {
			parts = append(parts, doc("", class, "bb ", "inline-block", abs))
		}
	}
	likeFresh(t, func(part Node) Node { return part }, parts...)

	// What the paragraph clips of the span, it clips of the box.
	for _, atom := range []string{"inline-block", "contents"} {
		tr := newTestTree(t, 240, 120, doc("h-6 overflow-hidden", "relative", "bb ", atom, "left-0 top-4 h-10 w-4"), nil)
		tr.Frame()
		if a, b := hitName(tr, 30, 24), hitName(tr, 30, 35); a != "a" || b == "a" {
			t.Errorf("%s: %q in the paragraph and %q under it, want the box only in it", atom, a, b)
		}
	}
}

// An inline element that held a block, holds nothing, and is a block then:
// it has the height of nothing.
func TestInlineElementEmptied(t *testing.T) {
	step := func(class string, kids ...Child) func() Node {
		return func() Node {
			return div(div(append(kids, Class(class))...), div(Class("h-6 bg-green-500")))
		}
	}
	tall := div(Class("size-10 bg-red-500"))
	for _, class := range []string{"block", "inline-block", "flex", "absolute"} {
		t.Run(class, func(t *testing.T) {
			likeMounted(t, 200, 100, step("inline", tall), step("inline"), step(class))
			likeMounted(t, 200, 100, step("block", tall), step("contents"), step(class))
		})
	}
}

// The static position of an absolute box: where it would be with its
// display, also when that changes, and between blocks beside an inline element
// without content.
func TestStaticPositionOfAbsolute(t *testing.T) {
	abs := func(class string) Node { return div(Key("a"), Class("absolute size-4 bg-blue-500 "+class)) }
	beside := func(class string) func() Node {
		return func() Node { return div(button(Class("h-6 w-20 bg-red-500")), abs(class)) }
	}
	likeMounted(t, 200, 100, beside(""), beside("inline-block"))
	likeMounted(t, 200, 100, beside("inline-block"), beside(""))

	tr := newTestTree(t, 200, 100, div(span(), abs(""), div(Class("size-10")), Text("text")), nil)
	tr.Frame()
	wantRect(t, mustFind(t, tr, "a"), 0, 0, 16, 16)
}

func TestTruncatedAtomHidden(t *testing.T) {
	root := div(Class("p-0"), p(Key("p"), Class("w-[120px] truncate"),
		Text("A long line of text that is truncated "), button(Key("b"), Class("bg-red-500 px-2"), Text("Hidden"))))
	tr := newTestTree(t, 300, 100, root, nil)
	dl, _ := tr.Frame()
	b := keyed(tr, "b").box
	if !b.hiddenAtom {
		t.Fatal("the truncated button is not hidden")
	}
	if got := hitName(tr, 2, 10); got != "p" {
		t.Errorf("at the paragraph's start: %s, want p", got)
	}
	red := gfx.Paint(b.cs.BackgroundColor)
	for _, c := range dl.All() {
		if f, ok := c.(gfx.FillRect); ok && f.Paint == red {
			t.Errorf("the hidden button's background is painted: %+v", f)
		}
	}
}

func TestInlineFocusOrder(t *testing.T) {
	var r recorder
	root := div(p(Text("Press "), button(Key("one"), r.mouse("click", "one"), Text("One")), Text(" or "),
		button(Key("two"), r.mouse("click", "two"), Text("Two")), Text(".")))
	x := newKeys(t, root, 400, 200)
	x.tab()
	if f := focusedName(x.tree()); f != "one" {
		t.Fatalf("first Tab focuses %s", f)
	}
	x.tab()
	if f := focusedName(x.tree()); f != "two" {
		t.Fatalf("second Tab focuses %s", f)
	}
	x.enter()
	if got := r.String(); got != "click:two" {
		t.Errorf("Enter: %q", got)
	}
	r.reset()
	cx, cy := x.center("one")
	x.click(cx, cy)
	if got := r.String(); got != "click:one" {
		t.Errorf("click: %q", got)
	}
}

func TestInlineSemanticsBounds(t *testing.T) {
	tr, _ := snapshotOf(t, div(Class("p-0"),
		p(Key("p"), Class("w-[200px]"), Text("Go to "), anchor(Href("/x"), Class("px-4"), Text("docs")), Text(" now")),
	))
	link := mustNode(t, tr, "link", "docs")
	// The bounds hold the padding (px-4: 16 px) before the text of "docs".
	lay := keyed(tr, "p").box.para.lay
	c := lay.Cluster(lay.ClusterAt(strings.Index(lay.Text(), "docs")))
	if d := c.X - link.Bounds.X0; d < 15.9 || d > 16.1 {
		t.Errorf("link bounds %v start %g before its text, want 16 (padding)", link.Bounds, d)
	}
}

func TestInspectInlineFragments(t *testing.T) {
	tr := newTestTree(t, 400, 300, div(
		p(Key("p"), Class("w-[120px]"), Text("Some "), span(Class("bg-amber-100 px-2"), Text("decorated text that wraps")), Text(" and "), button(Text("ok"))),
	), nil)
	tr.Frame()
	n := mustFind(t, tr, "p")
	if len(n.Fragments) < 2 || n.Fragments[0].Inline != 0 || n.Fragments[1].Line != n.Fragments[0].Line+1 {
		t.Errorf("fragments %+v", n.Fragments)
	}
	if len(n.Children) != 1 || !n.Children[0].InlineBox || n.Children[0].Kind != "button" {
		t.Fatalf("children %+v", n.Children)
	}
	b, err := json.Marshal(n.JSON())
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{`"inline":["span"]`, `"fragments":[{"inline":0,"line":1,"rect":{"x":0,`, `"inlineBox":true`} {
		if !strings.Contains(s, want) {
			t.Errorf("JSON lacks %s:\n%s", want, s)
		}
	}
}

// TestFieldLines checks the height of lines with a field: as high as an h-9
// field alone, and of three lines when a w-full field breaks the text around
// it, whatever room its own width would leave. The heights are Chromium's
// (TestConformForms of internal/webhtml).
func TestFieldLines(t *testing.T) {
	field := func() Node { return input(Class("w-full h-9 border px-3")) }
	root := div(Class("w-[380px]"),
		div(Key("lone"), field()),
		p(Key("text"), Text("For "), field(), Text(" people")),
	)
	tr := newTestTree(t, 400, 300, root, nil)
	tr.Frame()
	for key, want := range map[string]float32{"lone": 36, "text": 84} {
		if h := keyed(tr, key).box.ld.Layout().Size.H; h != want {
			t.Errorf("%s: %g high, want %g", key, h, want)
		}
	}
}

// TestInlinePercent checks that percentages of the boxes in a paragraph refer
// to its width, whatever its text takes of it, in its height too. The numbers
// are Chromium 159's.
func TestInlinePercent(t *testing.T) {
	box := Key("box")
	ab := func(c Child) []Child { return []Child{Text("a "), c, Text(" b")} }
	padded := func() []Child { return ab(span(box, Class("inline-block py-[10%] pl-[10%]"), Text("abc"))) }
	square := image.NewRGBA(image.Rect(0, 0, 24, 24))
	for _, c := range []struct {
		name, in, class string // the parent's classes and the paragraph's
		content         []Child
		w, h            float32 // the paragraph's
		box             [4]float32
	}{
		{"inline-block", "", "", []Child{span(box, Class("inline-block ml-[10%] pl-[10%]"), Text("abc")), span(Class("inline-block"), Text("next"))}, 400, 24, [4]float32{40, 0, 67.67, 24}},
		{"margin at the end", "", "", ab(span(box, Class("inline-block mr-[10%]"), Text("abc"))), 400, 24, [4]float32{13.36, 0, 27.67, 24}},
		{"padding above and below", "", "", ab(span(box, Class("inline-block py-[10%]"), Text("abc"))), 400, 104, [4]float32{13.36, 0, 27.67, 104}},
		{"margin above and below", "", "", ab(button(box, Class("my-[10%]"), Text("OK"))), 400, 104, [4]float32{13.36, 40, 22.89, 24}},
		{"input", "", "", ab(input(box, Class("mr-[10%] pl-[10%]"))), 400, 24, [4]float32{13.36, 0, 288, 24}},
		{"textarea", "", "", ab(Primitive(style.KindTextarea, box, Class("w-[30%] p-[5%]"))), 400, 94, [4]float32{13.36, 0, 120, 88}},
		{"button", "", "", ab(button(box, Class("w-full px-[10%]"), Text("OK"))), 400, 72, [4]float32{0, 24, 400, 24}},
		{"image", "", "", ab(img(box, Class("inline-block w-[100px] m-[5%]"), Src(square))), 400, 140, [4]float32{33.36, 20, 100, 100}},
		{"inline-flex", "", "", ab(span(box, Class("inline-flex min-w-[40%] pl-[10%]"), Text("abc"))), 400, 24, [4]float32{13.36, 0, 160, 24}},
		{"inline-grid", "", "", ab(span(box, Class("inline-grid max-w-[20%] p-[5%]"), Text("one two"))), 400, 88, [4]float32{13.36, 0, 80, 88}},
		{"lines", "", "w-[150px]", []Child{Text("some words "), span(box, Class("inline-block ml-[10%] pt-[10%]"), Text("abc")), Text(" and some more after it")}, 150, 87, [4]float32{110.88, 0, 27.67, 39}},
		{"flex item", "flex", "", padded(), 55.19, 59.03, [4]float32{13.36, 0, 33.19, 35.03}},
		{"grid item", "grid grid-cols-2", "", padded(), 200, 64, [4]float32{13.36, 0, 47.67, 64}},
		{"fit-content", "", "w-fit", padded(), 55.19, 59.03, [4]float32{13.36, 0, 33.19, 35.03}},
		{"min width", "", "w-fit min-w-[300px]", padded(), 300, 84, [4]float32{13.36, 0, 57.67, 84}},
		{"min width in a column", "flex flex-col items-start", "min-w-[300px]", padded(), 300, 84, [4]float32{13.36, 0, 57.67, 84}},
		{"min width, absolute", "relative", "absolute min-w-[300px]", padded(), 300, 84, [4]float32{13.36, 0, 57.67, 84}},
	} {
		para := p(append([]Child{Key("p"), Class(c.class)}, c.content...)...)
		tr := newTestTree(t, 400, 300, div(Class("w-[400px]"), div(Class(c.in), para, div(Text("after")))), nil)
		tr.Frame()
		size, l := keyed(tr, "p").box.ld.Layout().Size, keyed(tr, "box").box.ld.Layout()
		got := [6]float32{size.W, size.H, l.Location.X, l.Location.Y, l.Size.W, l.Size.H}
		want := [6]float32{c.w, c.h, c.box[0], c.box[1], c.box[2], c.box[3]}
		for i := range got {
			if d := got[i] - want[i]; d < -0.05 || d > 0.05 {
				t.Errorf("%s: the paragraph's size and the box's rectangle are %.2f, want %.2f", c.name, got, want)
				break
			}
		}
	}
}

// TestTextWiderThanBox checks that text with a word wider than its box has
// the height of the lines it paints: "and/or a" fits beside no URL at the
// width of the box, though it would at the width of the URL.
func TestTextWiderThanBox(t *testing.T) {
	const url = "https://example.com/a/long/path"
	root := div(Class("w-[400px] text-sm"),
		p(Key("block"), Class("w-20"), Text(url+" and/or a note")),
		p(Key("spans"), Class("w-20"), Text(url), span(Text(" and/or a")), Text(" note")),
		div(Class("flex flex-col items-start"), p(Key("bubble"), Class("max-w-20"), Text(url+" and/or a note"))),
		div(Class("relative"), p(Key("abs"), Class("absolute max-w-20"), Text(url+" and/or a note"))),
	)
	tr := newTestTree(t, 400, 300, root, nil)
	tr.Frame()
	for _, key := range []string{"block", "spans", "bubble", "abs"} {
		b := keyed(tr, key).box
		b.para.prepare(tr, b.ld.Layout().Size.W)
		if n, h := b.para.lay.NumLines(), b.ld.Layout().Size.H; n != 3 || h != 60 {
			t.Errorf("%s: %d lines, %g high, want 3 and 60", key, n, h)
		}
	}
}

// TestHitAreaOfInlineElements: where the elements of a paragraph are hit
// follows its width, whatever the lines were broken at before.
func TestHitAreaOfInlineElements(t *testing.T) {
	var build func(int)
	mount := func(in ...Child) *Tree {
		tr := newTestTree(t, 300, 100, Component(func() Node {
			n, set := UseStateSet(0)
			build = set
			return div(p(in...), p(Text([]string{"a", "b"}[n])))
		}), nil)
		tr.Frame()
		return tr
	}
	t.Run("invisible", func(t *testing.T) {
		tr := mount(Dir("rtl"), Class("invisible"), Text("some "), span(Text("words")))
		tr.SetViewport(gfx.Size{W: 200, H: 100})
		tr.Frame()
		build(1)
		tr.Frame() // TELA_CHECK_LAYOUT compares the areas
	})
	t.Run("after a size query", func(t *testing.T) {
		ref := NewElementRef()
		tr := mount(Class("w-56 text-center"), Text("some "), span(Class("relative left-30"), AttachRef(ref), Text("words")))
		b := ref.Bounds()
		pb := tr.rootBox.kids[0].kids[0]
		pb.para.breakAt(tr, 40)
		tr.markPlace(pb)
		build(1)
		tr.Frame()
		if got := tr.HitTest(b.X+b.Width/2, b.Y+b.Height/2); got != ref.element() {
			t.Errorf("a click at %v is on %v", b, got)
		}
	})
}

// TestInlineElementOfNoWidth: an inline element in a paragraph that is left 0
// pixels wide does not keep the size it had.
func TestInlineElementOfNoWidth(t *testing.T) {
	likeMounted(t, 200, 100,
		func() Node { return button(span(Key("s"), Class("bg-red-500"), input(Key("i")))) },
		func() Node { return button(button(Key("b")), span(Key("s"), Class("bg-red-500"))) },
	)
}

// TestVisibilityInParagraph checks that each inline element paints, is hit and
// is selected by its own visibility, not by the paragraph's: what is invisible
// paints as if it were transparent.
func TestVisibilityInParagraph(t *testing.T) {
	var ref ElementRef
	content := func(own, inner string) func() Node {
		return func() Node {
			return div(Class("p-4"), p(Class(own), Text("MMM "), span(AttachRef(ref), Class(inner), Text("WWWW")), Text(" MM")))
		}
	}
	show := func(own, inner string) (*Tree, *image.RGBA) {
		ref = NewElementRef()
		tr := newTestTree(t, 200, 60, content(own, inner)(), nil)
		dl, _ := tr.Frame()
		return tr, tr.Rasterize(dl, 1)
	}
	_, blank := show("invisible", "")
	_, hidden := show("", "text-transparent")
	for _, deco := range []string{"", "bg-sky-200 underline", "outline-2 outline-offset-4 outline-blue-500", "relative left-1", "bg-red-500 bg-clip-text text-transparent"} {
		deco = "text-blue-500 " + deco
		for _, c := range []struct {
			own, inner string
			want       *image.RGBA
			text       string
			hit        bool
		}{
			{own: "invisible", inner: "visible " + deco, text: "WWWW", hit: true},
			{own: "", inner: "invisible " + deco, want: hidden, text: "MMM  MM"},
			{own: "invisible", inner: deco, want: blank},
		} {
			want := c.want
			if want == nil {
				_, want = show("text-transparent", deco)
				if bytes.Equal(want.Pix, blank.Pix) {
					t.Fatalf("%q paints nothing", deco)
				}
			}
			tr, got := show(c.own, c.inner)
			if !bytes.Equal(got.Pix, want.Pix) {
				t.Errorf("%q in %q: wrong pixels", c.inner, c.own)
			}
			b := ref.Bounds()
			if hit := tr.HitTest(b.X+b.Width/2, b.Y+b.Height/2) == ref.element(); hit != c.hit {
				t.Errorf("%q in %q: hit %v", c.inner, c.own, hit)
			}
			tr.selectAll()
			if s := tr.SelectedText(); s != c.text {
				t.Errorf("%q in %q: selected %q, want %q", c.inner, c.own, s, c.text)
			}
		}
	}
	states := []func() Node{content("", ""), content("invisible", "visible"), content("invisible", ""), content("", "invisible")}
	for _, from := range states {
		for _, to := range states {
			ref = NewElementRef()
			likeMounted(t, 200, 60, from, to)
		}
	}
}

// inlineCase is a paragraph in a box 400 px wide and how Chromium 159 lays it
// out: its size and the rectangles of its element with the key "box", one for
// each fragment of an inline one.
type inlineCase struct {
	name, class string // the paragraph's classes
	content     []Child
	w, h        float32
	box         [][4]float32
}

func (c *inlineCase) check(t *testing.T) {
	t.Helper()
	tr := newTestTree(t, 400, 600, div(Class("w-[400px]"), p(append([]Child{Key("p"), Class(c.class)}, c.content...)...)), nil)
	tr.Frame()
	pb, el := keyed(tr, "p").box, keyed(tr, "box")
	got := [][4]float32{{pb.u.Width(), pb.u.Height()}}
	rects := []gfx.Rect{el.box.u}
	if el.box.inPara != nil {
		rects = pb.para.inlineRects(el, nil)
	}
	for _, r := range rects {
		got = append(got, [4]float32{r.X0, r.Y0, r.Width(), r.Height()})
	}
	want := append([][4]float32{{c.w, c.h}}, c.box...)
	if !slices.EqualFunc(got, want, func(a, b [4]float32) bool {
		return near(a[0], b[0], 0.05) && near(a[1], b[1], 0.05) && near(a[2], b[2], 0.05) && near(a[3], b[3], 0.05)
	}) {
		t.Errorf("%s: the paragraph's size and the box's rectangles are %.2f, want %.2f", c.name, got, want)
	}
}

// TestInlineSizingKeywords: what a box adds to the width of a text that takes
// the width of its content follows the width of its own class.
func TestInlineSizingKeywords(t *testing.T) {
	ab := func(class string) []Child {
		return []Child{Text("a "), span(Key("box"), Class("inline-block "+class), Text("one two three")), Text(" b")}
	}
	flex := []Child{Text("a "), span(Key("box"), Class("inline-flex w-min"), span(Text("one two")), span(Text("three four"))), Text(" b")}
	for _, c := range []inlineCase{
		{"w-min in w-fit", "w-fit", ab("w-min"), 66.27, 72, [][4]float32{{13.36, 0, 38.75, 72}}},
		{"w-max in w-fit", "w-fit", ab("w-max"), 130.92, 24, [][4]float32{{13.36, 0, 103.41, 24}}},
		{"w-min max-w-5 in w-fit", "w-fit", ab("w-min max-w-5"), 47.52, 72, [][4]float32{{13.36, 0, 20, 72}}},
		{"w-min min-w-20 in w-fit", "w-fit", ab("w-min min-w-20"), 107.52, 48, [][4]float32{{13.36, 0, 80, 48}}},
		{"inline-flex w-min in w-fit", "w-fit", flex, 94.39, 48, [][4]float32{{13.36, 0, 66.88, 48}}},
		{"w-min in w-min", "w-min", ab("w-min"), 38.75, 120, [][4]float32{{0, 24, 38.75, 72}}},
		{"w-max in w-min", "w-min", ab("w-max"), 103.41, 72, [][4]float32{{0, 24, 103.41, 24}}},
		{"w-max with padding in w-min", "w-min", ab("w-max px-[5px] mx-[7px]"), 127.41, 72, [][4]float32{{7, 24, 113.41, 24}}},
	} {
		c.check(t)
	}
}

// TestInlineBoxEdges: a box is never narrower or lower than its padding, is on
// the baseline of its last line, also of one in a flex box, and
// the length of a calc() of its edges counts in the width of a text that takes
// the width of its content.
func TestInlineBoxEdges(t *testing.T) {
	ab := func(class string) []Child {
		return []Child{Text("a "), span(Key("box"), Class(class), Text("x")), Text(" b")}
	}
	for _, c := range []inlineCase{
		{"inline-flex narrower than its padding", "", ab("inline-flex w-[20px] px-[24px]"), 400, 24, [][4]float32{{13.36, 0, 48, 24}}},
		{"in w-fit", "w-fit", ab("inline-flex w-[20px] px-[24px]"), 75.52, 24, [][4]float32{{13.36, 0, 48, 24}}},
		{"by its max-width", "w-fit", ab("inline-flex max-w-[20px] px-[24px]"), 75.52, 24, [][4]float32{{13.36, 0, 48, 24}}},
		{"inline-block", "w-fit", ab("inline-block w-[20px] px-[24px]"), 75.52, 24, [][4]float32{{13.36, 0, 48, 24}}},
		{"lower", "", ab("inline-flex h-[20px] py-[24px]"), 400, 48, [][4]float32{{13.36, 0, 8.67, 48}}},
		{"a flex box in a block", "w-fit", []Child{div(Key("box"), Class("flex w-[20px] px-[24px]"), Text("x"))}, 48, 24, [][4]float32{{0, 0, 48, 24}}},
		{"flex in inline-block", "", []Child{Text("a "), span(Key("box"), Class("inline-block"), span(Class("flex"), Text("x")))}, 400, 24, [][4]float32{{13.36, 0, 8.67, 24}}},
		{"calc padding", "w-fit", ab("inline-block px-[calc(10%+5px)]"), 46.19, 48, [][4]float32{{13.36, 0, 27.89, 24}}},
		{"calc margin", "w-fit", ab("inline-flex ml-[calc(10%+5px)]"), 41.19, 48, [][4]float32{{22.47, 0, 8.67, 24}}},
		{"calc padding in w-min", "w-min", ab("inline-block px-[calc(10%+5px)]"), 18.67, 72, [][4]float32{{0, 24, 22.39, 24}}},
		{"calc padding below 0", "w-fit", ab("inline-block px-[calc(10%-30px)]"), 36.19, 24, [][4]float32{{13.36, 0, 8.67, 24}}},
		{"calc padding of a block", "w-fit", []Child{div(Key("box"), Class("px-[calc(10%+5px)]"), Text("x"))}, 18.67, 24, [][4]float32{{0, 0, 18.67, 24}}},
	} {
		c.check(t)
	}
}

// TestInlineNegativeMargins: a margin larger than its box pulls what follows,
// and counts in the widths of the text, whose parts it does not hide.
func TestInlineNegativeMargins(t *testing.T) {
	box := Key("box")
	next := func(class string) []Child { // the box is what follows
		return []Child{Text("aaaaaaaa"), span(Class("inline-block w-5 "+class), Text("xx")), span(box, Class("inline-block"), Text("next"))}
	}
	own := func(class string) []Child {
		return []Child{Text("aaaa"), span(box, Class("inline-block size-5 "+class)), Text("next")}
	}
	for _, c := range []inlineCase{
		{"left", "", next("-ml-10"), 400, 24, [][4]float32{{51.25, 0, 32.42, 24}}},
		{"right", "", next("-mr-10"), 400, 24, [][4]float32{{51.25, 0, 32.42, 24}}},
		{"left in w-fit", "w-fit", next("-ml-10"), 83.67, 24, [][4]float32{{51.25, 0, 32.42, 24}}},
		{"left in w-min", "w-min", next("-ml-10"), 71.25, 48, [][4]float32{{0, 24, 32.42, 24}}},
		{"top", "", own("-mt-10"), 400, 24, [][4]float32{{35.63, -2, 20, 20}}},
		{"bottom", "", own("-mb-10"), 400, 24, [][4]float32{{35.63, 38, 20, 20}}},
		{"first, before a word that does not fit", "w-5", []Child{span(Class("inline-block w-[10px] -ml-[30px]")), span(box, Text("longword"))},
			20, 48, [][4]float32{{0, 26, 70, 20}}},
		{"first, in w-min", "w-min", []Child{span(Class("inline-block w-[10px] -ml-[30px]")), span(box, Text("longword"))},
			70, 24, [][4]float32{{-20, 2, 70, 20}}},
		{"of an inline element, before its text", "w-5", []Child{span(Class("-ml-[90px]"), Text("aa ")), span(box, Text("longword"))},
			20, 24, [][4]float32{{-67.73, 2, 70, 20}}},
		{"of an inline element, after text that does not fit", "w-5", []Child{span(Class("-mr-[90px]"), Text("aa ")), span(box, Text("longword"))},
			20, 48, [][4]float32{{0, 26, 70, 20}}},
	} {
		c.check(t)
	}
}

// TestInlineEdgesInPercent: the padding and margins in percent of an inline
// element are of the width of its paragraph's content box, on every side, and
// count as 0 in the width that the paragraph takes from its content.
func TestInlineEdgesInPercent(t *testing.T) {
	ab := func(class, txt string) []Child {
		return []Child{Text("a "), span(Key("box"), Class(class), Text(txt)), Text(" b")}
	}
	const long = "some more words that go on several lines"
	for _, c := range []inlineCase{
		{"padding", "", ab("px-[10%]", "abc"), 400, 24, [][4]float32{{13.36, 2, 107.67, 20}}},
		{"padding and margin", "", ab("pl-[10%] ml-[5%]", "abc"), 400, 24, [][4]float32{{33.36, 2, 67.67, 20}}},
		{"above and below", "", ab("py-[10%]", "abc"), 400, 24, [][4]float32{{13.36, -38, 27.67, 100}}},
		{"calc", "", ab("px-[calc(10%+5px)]", "abc"), 400, 24, [][4]float32{{13.36, 2, 117.67, 20}}},
		{"negative", "", ab("ml-[-10%]", "abc"), 400, 24, [][4]float32{{-26.64, 2, 27.67, 20}}},
		{"empty", "", ab("px-[10%]", ""), 400, 24, [][4]float32{{13.36, 2, 80, 20}}},
		{"lines", "", ab("px-[10%]", long), 400, 48, [][4]float32{{13.36, 2, 312.56, 20}, {0, 26, 74.59, 20}}},
		{"lines of 150 px", "w-[150px]", ab("px-[10%]", long), 150, 72, [][4]float32{{13.36, 2, 98.88, 20}, {0, 26, 126.06, 20}, {0, 50, 107.78, 20}}},
		{"w-fit", "w-fit", ab("px-[10%]", "abc"), 55.19, 48, [][4]float32{{13.36, 2, 38.7, 20}}},
		{"margin in w-fit", "w-fit", ab("mr-[10%]", "abc"), 55.19, 48, [][4]float32{{13.36, 2, 27.67, 20}}},
		{"calc in w-fit", "w-fit", ab("px-[calc(10%+5px)]", "abc"), 65.19, 48, [][4]float32{{13.36, 2, 50.7, 20}}},
		{"negative in w-fit", "w-fit", ab("ml-[-10%]", "abc"), 55.19, 24, [][4]float32{{7.84, 2, 27.67, 20}}},
		{"w-min", "w-min", ab("px-[10%]", "abc"), 27.67, 72, [][4]float32{{0, 26, 33.2, 20}}},
		{"w-max", "w-max", ab("px-[10%]", "abc"), 55.19, 48, [][4]float32{{13.36, 2, 38.7, 20}}},
		{"in a padded paragraph", "w-fit px-5", ab("px-[10%]", "abc"), 95.19, 48, [][4]float32{{13.36, 2, 38.7, 20}}},
		{"in another", "", []Child{Text("a "), span(Class("px-[10%]"), Text("x "), span(Key("box"), Class("px-[10%]"), Text("y"))), Text(" b")}, 400, 24, [][4]float32{{66.47, 2, 88.91, 20}}},
	} {
		c.check(t)
	}
	var parts []Node
	for _, class := range []string{"", "px-[10%]", "px-[20%]", "py-[20%]", "py-[10%]", "ml-[-5%]", "px-2"} {
		parts = append(parts, p(ab(class+" bg-red-500", long)...))
	}
	for _, width := range []string{"w-fit", "w-[250px]"} {
		likeFresh(t, func(part Node) Node { return div(Class(width), part) }, parts...)
	}
	var sizes []Node
	for _, width := range []string{"w-[390px]", "w-[380px]", "w-[150px]", "w-fit"} {
		sizes = append(sizes, div(Class(width), p(ab("px-[10%] bg-red-500", "abc")...)))
	}
	likeFresh(t, func(part Node) Node { return div(part) }, sizes...)
}
