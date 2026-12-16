package core

import (
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/text"
)

// Inline elements with a Dir isolate their text (unicode-bidi: isolate),
// as HTML's dir does; TestChromiumRTL's rtl_inline scene compares them
// with Chromium.

// dirPara returns the paragraph of the element with key k.
func dirPara(t *testing.T, tr *Tree, k any) *paragraph {
	t.Helper()
	el := keyed(tr, k)
	if el == nil || el.box.para == nil || el.box.para.lay == nil {
		t.Fatalf("%v has no paragraph", k)
	}
	return el.box.para
}

// clusterX returns the x of the cluster at byte offset off of p.
func clusterX(p *paragraph, off int) float32 {
	return p.lay.Cluster(p.lay.ClusterAt(off)).X
}

func TestDirInlineIsolates(t *testing.T) {
	var setDir Setter[string]
	app := Component(func() Node {
		d, set := UseState("rtl")
		setDir = set
		return div(Class("w-[400px]"),
			p(Key("p"), Text("abc "), span(Key("s"), Dir(d), Text("def!")), Text(" jkl")),
			p(Key("auto"), Text("x "), span(Dir("auto"), Text("مرحبا!")), Text(" y")),
			p(Key("plain"), Text("abc "), span(Class("font-bold"), Text("def!")), Text(" jkl")),
			p(Key("chip"), Text("x "), span(Dir("rtl"), Text("abc"), span(Key("b"), Class("inline-block size-3"))), Text(" y")),
		)
	})
	x := newKeys(t, app, 500, 300)
	tr := x.tree()
	s := "abc def! jkl"
	bang, d, f := strings.Index(s, "!"), strings.Index(s, "d"), strings.Index(s, "f")
	pp := dirPara(t, tr, "p")
	if pp.text != s {
		t.Fatalf("paragraph text %q", pp.text)
	}
	if in := pp.inlines[0]; in.UnicodeBidi != text.BidiIsolate || in.Direction != text.DirectionRTL {
		t.Errorf("Dir(rtl) inline: unicode-bidi %v, direction %v; want an isolate, right to left", in.UnicodeBidi, in.Direction)
	}
	// "!" ends the right-to-left text: on its left.
	if !(clusterX(pp, bang) < clusterX(pp, d)) {
		t.Errorf("Dir(rtl): ! at %g, d at %g; want ! on the left", clusterX(pp, bang), clusterX(pp, d))
	}
	// A hit on "!" is in the span.
	r := contentRect(windowRect(keyed(tr, "p").box), keyed(tr, "p").box.ld.Layout())
	cb := pp.lay.Cluster(pp.lay.ClusterAt(bang))
	ln := pp.lay.Line(0)
	if el := tr.HitTest(r.X0+cb.X+cb.Advance/2, r.Y0+ln.Baseline-2); el != keyed(tr, "s") {
		t.Errorf("hit on ! targets %v, want the span", el)
	}

	setDir.Set("")
	x.frame()
	pp = dirPara(t, tr, "p")
	if pp.inlines[0].UnicodeBidi != text.BidiNormal || !(clusterX(pp, bang) > clusterX(pp, f)) {
		t.Errorf("no Dir: unicode-bidi %v, ! at %g, f at %g; want no isolate and ! after f", pp.inlines[0].UnicodeBidi, clusterX(pp, bang), clusterX(pp, f))
	}
	setDir.Set("ltr")
	x.frame()
	pp = dirPara(t, tr, "p")
	if in := pp.inlines[0]; in.UnicodeBidi != text.BidiIsolate || in.Direction != text.DirectionLTR || !(clusterX(pp, bang) > clusterX(pp, f)) {
		t.Errorf("Dir(ltr): unicode-bidi %v, direction %v, ! at %g, f at %g", in.UnicodeBidi, in.Direction, clusterX(pp, bang), clusterX(pp, f))
	}

	// Dir("auto") isolates in the direction of the first strong
	// character: "!" on the left of the Arabic word.
	pa := dirPara(t, tr, "auto")
	if in := pa.inlines[0]; in.UnicodeBidi != text.BidiIsolate || in.Direction != text.DirectionRTL {
		t.Errorf("Dir(auto) on Arabic: unicode-bidi %v, direction %v", in.UnicodeBidi, in.Direction)
	}
	ab := strings.Index(pa.text, "!")
	for off := strings.Index(pa.text, "م"); off < ab; off++ {
		if c := pa.lay.Cluster(pa.lay.ClusterAt(off)); c.X <= clusterX(pa, ab) {
			t.Errorf("Dir(auto): Arabic at %g, ! at %g; want ! on the left", c.X, clusterX(pa, ab))
			break
		}
	}
	// Without a Dir, nothing isolates.
	for _, in := range dirPara(t, tr, "plain").inlines {
		if in.UnicodeBidi != text.BidiNormal {
			t.Errorf("inline without Dir: unicode-bidi %v", in.UnicodeBidi)
		}
	}
	// An inline-block at the end of an isolate is inside it: on the left
	// of its Latin text.
	pc := dirPara(t, tr, "chip")
	if bx := tr.boxWindowRect(keyed(tr, "b").box); !(bx.X1 <= r.X0+clusterX(pc, strings.Index(pc.text, "a"))+0.01) {
		t.Errorf("inline-block at the end of a Dir(rtl) span at %v, a at %g; want it on the left", bx, r.X0+clusterX(pc, strings.Index(pc.text, "a")))
	}
}

// TestDirInlineSelection: static text selection across an isolated
// inline is logical: a drag from the start of the line to its end selects
// the text in source order, a double click on a word inside the isolate
// selects it.
func TestDirInlineSelection(t *testing.T) {
	root := div(Class("w-[400px] p-2"),
		p(Key("p"), Text("abc "), span(Dir("rtl"), Text("def!")), Text(" jkl")))
	x := newKeys(t, root, 500, 200)
	tr := x.tree()
	s := "abc def! jkl"
	// "!" sits right after "abc " on screen: a drag from its left half
	// (after it, right to left) to the end of the line selects what
	// follows "!" logically.
	pp := dirPara(t, tr, "p")
	c := contentRect(windowRect(keyed(tr, "p").box), keyed(tr, "p").box.ld.Layout())
	cb := pp.lay.Cluster(pp.lay.ClusterAt(strings.Index(s, "!")))
	ln := pp.lay.Line(0)
	from := gfx.Point{X: c.X0 + cb.X + cb.Advance/4, Y: c.Y0 + ln.Top + ln.Height/2}
	x.drag(from, textAt(t, tr, "p", len(s), 1))
	if got, want := tr.SelectedText(), " jkl"; got != want {
		t.Errorf("drag from the left half of ! to the end selected %q, want %q", got, want)
	}
	x.clickAt(gfx.Point{X: 450, Y: 150}) // clears it
	x.drag(textAt(t, tr, "p", 0, -1), textAt(t, tr, "p", len(s), 1))
	if got := tr.SelectedText(); got != s {
		t.Errorf("drag over the line selected %q, want %q", got, s)
	}
	x.clickAt(gfx.Point{X: 450, Y: 150})
	w := textAt(t, tr, "p", strings.Index(s, "e"), 1)
	x.click(w.X, w.Y)
	x.click(w.X, w.Y)
	if got := tr.SelectedText(); got != "def" {
		t.Errorf("double click in the isolate selected %q, want %q", got, "def")
	}
}
