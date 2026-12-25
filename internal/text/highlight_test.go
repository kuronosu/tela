package text

import (
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
)

// TestHighlightRects checks the highlight of one paragraph's part of a
// selection across paragraphs (ADR-271): inline boxes are left out, and a
// selection that goes on past the end of the text highlights the break of
// its last line, also when nothing else of the paragraph is selected.
func TestHighlightRects(t *testing.T) {
	highlight := func(l *Layout, s Selection, more bool) (out []gfx.Rect) {
		for _, r := range l.HighlightLineRects(s, more, AllLayers, nil, nil) {
			out = append(out, r.Rect)
		}
		return out
	}
	l := simple(t, "hello world", ParagraphStyle{}, inter16, 1000)
	space := spaceAdvance(l.sinfo[0].face, 16)
	end := l.Line(0).Width
	x6 := l.Caret(cur(6)).X
	s := NewSelection(cur(6), cur(11))
	if got := spansOn(l, highlight(l, s, false), 0); !nearSpans(got, [][2]float32{{x6, end}}) {
		t.Errorf("within the text: %v", got)
	}
	if got := spansOn(l, highlight(l, s, true), 0); !nearSpans(got, [][2]float32{{x6, end + space}}) {
		t.Errorf("past the end: %v, want the break highlighted", got)
	}
	// A selection that starts at the very end and goes on: only the break.
	at := NewSelection(cur(11), cur(11))
	if got := spansOn(l, highlight(l, at, true), 0); !nearSpans(got, [][2]float32{{end, end + space}}) {
		t.Errorf("from the end: %v", got)
	}
	if got := highlight(l, at, false); len(got) != 0 {
		t.Errorf("a collapsed selection highlights %v", got)
	}
	// Right to left: the break is on the left.
	rtl := simple(t, "שלום עולם", ParagraphStyle{Direction: DirectionRTL}, inter16, 1000)
	all := rtl.SelectAll()
	rs := highlight(rtl, all, true)
	ln := rtl.Line(0)
	if len(rs) != 1 || !near(rs[0].X0, ln.X-rtl.breakWidth(0)) || !near(rs[0].X1, ln.X+ln.Width) {
		t.Errorf("rtl: %v, line %+v", rs, ln)
	}

	// Inline boxes: SelectionRects covers them, HighlightLineRects does not.
	p := &Paragraph{Default: inter16}
	p.AddText("ab ", inter16)
	p.AddBox(InlineBox{ID: 1, Width: 30, Height: 10})
	p.AddText(" cd", inter16)
	b := NewLayout(layoutCollection(t), p)
	b.BreakLines(1000)
	box, _ := b.BoxRect(0)
	sel := b.SelectAll()
	covers := func(rs []gfx.Rect, x float32) bool {
		for _, r := range rs {
			if x > r.X0 && x < r.X1 {
				return true
			}
		}
		return false
	}
	mid := (box.X0 + box.X1) / 2
	if !covers(b.SelectionRects(sel, nil), mid) {
		t.Error("SelectionRects leaves the box out")
	}
	if covers(highlight(b, sel, false), mid) {
		t.Error("HighlightLineRects covers the box")
	}
}

// TestRenderedText checks the text copied from static text (ADR-271): the
// laid-out characters, white space processed and transformed, without
// inline boxes, a soft wrap's space kept, removed spaces at a forced break
// and at the end dropped.
func TestRenderedText(t *testing.T) {
	l := simple(t, "  hello    brave\n world  ", ParagraphStyle{}, inter16, 1000)
	if got := l.RenderedText(l.SelectAll()); got != "hello brave world" {
		t.Errorf("collapsed: %q", got)
	}
	// Part of the text: from inside "brave" to inside "world".
	src := l.Text()
	a, b := strings.Index(src, "rave"), strings.Index(src, "rld")
	if got := l.RenderedText(NewSelection(cur(a), cur(b))); got != "rave wo" {
		t.Errorf("part: %q", got)
	}
	// A soft wrap keeps the space between the words.
	w := simple(t, "hello world foo", ParagraphStyle{}, inter16, 60)
	if w.NumLines() < 2 {
		t.Fatalf("did not wrap: %v", lineTexts(w))
	}
	if got := w.RenderedText(w.SelectAll()); got != "hello world foo" {
		t.Errorf("wrapped: %q", got)
	}
	// Preserved newlines and spaces; the space before a forced break of
	// pre-line is removed.
	pre := simple(t, "a  b\nc", ParagraphStyle{WhiteSpace: WhiteSpacePre}, inter16, 1000)
	if got := pre.RenderedText(pre.SelectAll()); got != "a  b\nc" {
		t.Errorf("pre: %q", got)
	}
	pl := simple(t, "a  b \nc", ParagraphStyle{WhiteSpace: WhiteSpacePreLine}, inter16, 1000)
	if got := pl.RenderedText(pl.SelectAll()); got != "a b\nc" {
		t.Errorf("pre-line: %q", got)
	}
	// text-transform.
	up := inter16
	up.Transform = TransformUppercase
	u := simple(t, "Straße", ParagraphStyle{}, up, 1000)
	if got := u.RenderedText(u.SelectAll()); got != "STRASSE" {
		t.Errorf("uppercase: %q", got)
	}
	// Inline boxes are left out.
	p := &Paragraph{Default: inter16}
	p.AddText("ab", inter16)
	p.AddBox(InlineBox{ID: 1, Width: 30, Height: 10})
	p.AddText("cd", inter16)
	bx := NewLayout(layoutCollection(t), p)
	bx.BreakLines(1000)
	if got := bx.RenderedText(bx.SelectAll()); got != "abcd" {
		t.Errorf("boxes: %q", got)
	}
	if got := l.RenderedText(NewSelection(cur(3), cur(3))); got != "" {
		t.Errorf("collapsed selection: %q", got)
	}
}

// TestHighlightParts checks a selection over the texts of several inline
// elements (Chromium 159): the text of a negative part is neither
// highlighted nor copied, the others have rectangles of their own, and the
// break of a line belongs to the text that ends it.
func TestHighlightParts(t *testing.T) {
	src := "aa none ccc"
	l := simple(t, src, ParagraphStyle{}, inter16, 1000)
	x := func(off int) float32 { return l.Caret(cur(off)).X }
	space := spaceAdvance(l.sinfo[0].face, 16)
	parts := func(none, c int) PartFunc {
		return func(off int) int {
			switch {
			case off >= 3 && off < 7:
				return none
			case off >= 8:
				return c
			}
			return 0
		}
	}
	rects := func(more bool, part PartFunc) (out []LineRect) {
		return l.HighlightLineRects(l.SelectAll(), more, AllLayers, part, nil)
	}
	check := func(name string, got []LineRect, want ...LineRect) {
		t.Helper()
		ok := len(got) == len(want)
		for i := 0; ok && i < len(got); i++ {
			ok = near(got[i].X0, want[i].X0) && near(got[i].X1, want[i].X1) && got[i].Part == want[i].Part
		}
		if !ok {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	r := func(x0, x1 float32, part int) LineRect {
		return LineRect{Rect: gfx.Rect{X0: x0, X1: x1}, Part: part}
	}
	check("select-none", rects(true, parts(-1, 0)), r(0, x(3), 0), r(x(7), x(11)+space, 0))
	check("colors", rects(true, parts(0, 1)), r(0, x(8), 0), r(x(8), x(11)+space, 1))
	check("select-none at the end", rects(true, parts(0, -1)), r(0, x(8), 0))
	if got := l.RenderedParts(l.SelectAll(), parts(-1, 0)); got != "aa  ccc" {
		t.Errorf("copied %q, want it without the part left out", got)
	}
}

// TestHighlightLineBreak checks the break of a line that ends in an inline
// box, which has none, and in a bigger font, which has its space (Chromium
// 159).
func TestHighlightLineBreak(t *testing.T) {
	p := &Paragraph{Default: inter16}
	p.AddText("ab", inter16)
	p.AddBox(InlineBox{Width: 30, Height: 10})
	l := NewLayout(layoutCollection(t), p)
	l.BreakLines(1000)
	got := l.HighlightLineRects(l.SelectAll(), true, AllLayers, nil, nil)
	if x := l.Caret(Cursor{Offset: 2, Affinity: Upstream}).X; len(got) != 1 || !near(got[0].X1, x) {
		t.Errorf("a line that ends in a box: %v, want the text alone, up to %v", got, x)
	}

	big := inter16
	big.Size = 32
	p = &Paragraph{Default: inter16}
	p.AddText("ab ", inter16)
	p.AddText("cd", big)
	l = NewLayout(layoutCollection(t), p)
	l.BreakLines(1000)
	got = l.HighlightLineRects(l.SelectAll(), true, AllLayers, nil, nil)
	ln := l.Line(0)
	if want := ln.X + ln.Width + l.spaceOf(l.clusters[l.ClusterAt(3)].style); len(got) != 2 || !near(got[1].X1, want) {
		t.Errorf("a line that ends in a bigger font: %v, want the break up to %v", got, want)
	}
	// The big text is higher than its line box of 24px.
	si := &l.sinfo[l.clusters[l.ClusterAt(3)].style]
	if y0, y1 := ln.Baseline-si.ascent, ln.Baseline+si.descent; y0 >= ln.Top || !near(got[1].Y0, y0) || !near(got[1].Y1, max(y1, ln.Top+ln.Height)) || got[0].Y0 != ln.Top {
		t.Errorf("heights %v, want the line's %v and the big font's %v to %v", got, ln, y0, y1)
	}
}

// TestMovedInlineHit checks the text under a point of an inline that an
// offset moves down over the next line (Chromium 159): the inline's where it
// is painted, the line's elsewhere.
func TestMovedInlineHit(t *testing.T) {
	st := inter16
	p := &Paragraph{Default: st, Style: ParagraphStyle{WhiteSpace: WhiteSpacePre}}
	p.AddText("aaaa ", st)
	k := p.OpenInline(Inline{Style: st})
	p.AddText("move", st)
	p.CloseInline(k)
	p.AddText("\nbbbbbbbbbbbbbbbb", st)
	l := NewLayout(layoutCollection(t), p)
	l.BreakLines(400)
	x := l.Caret(cur(7)).X
	if got := l.HitTest(x, 36); got.Offset < 10 {
		t.Fatalf("the point is on %v, want the second line", got)
	}
	l.SetInlineOffset(k, 0, 24)
	if got := l.HitTest(x, 36); got.Offset != 7 {
		t.Errorf("on the moved text: %v, want offset 7", got)
	}
	if got := l.SelectedText(l.SelectWordAt(x, 36)); got != "move" {
		t.Errorf("the word on the moved text: %q", got)
	}
	if got := l.HitTest(5, 36); got.Offset < 10 {
		t.Errorf("beside the moved text: %v, want the second line", got)
	}
}

// TestAfterSpaces checks where a double click of Windows ends.
func TestAfterSpaces(t *testing.T) {
	l := simple(t, "one  two\u00a0three\nfour", ParagraphStyle{WhiteSpace: WhiteSpacePreWrap}, inter16, 1000)
	for _, c := range []struct{ at, want int }{{3, 5}, {8, 10}, {15, 15}, {20, 20}, {1, 1}} {
		if got := l.AfterSpaces(cur(c.at)); got.Offset != c.want {
			t.Errorf("after %d: %v, want %d", c.at, got, c.want)
		}
	}
	// At the end of a wrapped line the space hangs or collapses: it is taken
	// too.
	w := simple(t, "hello world foo", ParagraphStyle{}, inter16, 60)
	if got := w.AfterSpaces(cur(5)); got.Offset != 6 {
		t.Errorf("at a wrap: %v, want 6", got)
	}
}
