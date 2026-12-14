package text

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
)

// bidiPara builds a paragraph from a small markup: <r> and <l> open an
// inline that isolates right to left and left to right (HTML's dir on an
// inline element), <s> an inline without unicode-bidi, </> closes the
// innermost one, and [n] is an inline box with ID n (8 px wide).
func bidiPara(markup string, dir Direction) *Paragraph {
	p := &Paragraph{Style: ParagraphStyle{Direction: dir, WhiteSpace: WhiteSpacePre}, Default: inter16}
	var open []int
	for s := markup; s != ""; {
		switch {
		case strings.HasPrefix(s, "<r>"), strings.HasPrefix(s, "<l>"), strings.HasPrefix(s, "<s>"):
			in := Inline{ID: len(p.Inlines), Style: inter16}
			switch s[1] {
			case 'r':
				in.UnicodeBidi, in.Direction = BidiIsolate, DirectionRTL
			case 'l':
				in.UnicodeBidi, in.Direction = BidiIsolate, DirectionLTR
			}
			open = append(open, p.OpenInline(in))
			s = s[3:]
		case strings.HasPrefix(s, "</>"):
			p.CloseInline(open[len(open)-1])
			open = open[:len(open)-1]
			s = s[3:]
		case s[0] == '[':
			j := strings.IndexByte(s, ']')
			id, err := strconv.Atoi(s[1:j])
			if err != nil {
				panic(err)
			}
			p.AddBox(InlineBox{ID: id, Width: 8, Height: 8})
			s = s[j+1:]
		default:
			j := strings.IndexAny(s, "<[")
			if j < 0 {
				j = len(s)
			}
			p.AddText(s[:j], inter16)
			s = s[j:]
		}
	}
	return p
}

// visualIDs is visual with the ID of each inline box.
func visualIDs(l *Layout, p *Paragraph) []string {
	var out []string
	var runs []LineRun
	for i := range l.NumLines() {
		var b strings.Builder
		runs = l.LineRuns(i, runs[:0])
		for _, r := range runs {
			switch {
			case r.Kind == RunBox && r.Box >= 0:
				b.WriteString("[" + strconv.Itoa(p.Boxes[r.Box].ID) + "]")
			case r.Kind == RunBox:
			case r.Level%2 == 0:
				for c := r.ClusterStart; c < r.ClusterEnd; c++ {
					cl := l.Cluster(c)
					b.WriteString(l.Text()[cl.TextStart:cl.TextEnd])
				}
			default:
				for c := r.ClusterEnd - 1; c >= r.ClusterStart; c-- {
					cl := l.Cluster(c)
					b.WriteString(l.Text()[cl.TextStart:cl.TextEnd])
				}
			}
		}
		out = append(out, b.String())
	}
	return out
}

// TestInlineBidi checks inlines with a unicode-bidi (an inline element
// with HTML's dir) against Chromium 159: the visual order of each line of
// paragraphs with white-space: pre and the same markup, read from the
// positions of every character and inline-block. Each isolating case is
// followed by the same text without isolation where the two differ.
func TestInlineBidi(t *testing.T) {
	for _, c := range []struct {
		markup string
		dir    Direction
		want   []string
	}{
		// "!" is a neutral at the end of right-to-left text: on its left.
		{"abc <r>def!</> jkl", DirectionLTR, []string{"abc !def jkl"}},
		{"abc <s>def!</> jkl", DirectionLTR, []string{"abc def! jkl"}},
		// An isolate is a neutral to the number after it, which goes
		// with the Latin text instead of the Arabic.
		{"abc <l>مرحبا</> 123 def", DirectionLTR, []string{"abc ابحرم 123 def"}},
		{"abc <s>مرحبا</> 123 def", DirectionLTR, []string{"abc 123 ابحرم def"}},
		{"مرحبا <l>abc!</> عالم", DirectionRTL, []string{"ملاع abc! ابحرم"}},
		{"مرحبا <s>abc!</> عالم", DirectionRTL, []string{"ملاع !abc ابحرم"}},
		// Inline boxes belong to an isolate in tree order: [1] is its last
		// content, at its offset, and [0] is before it, at its offset too.
		{"x <r>abc[1]</>[2] y", DirectionLTR, []string{"x [1]abc[2] y"}},
		{"x [0]<r>abc</> y", DirectionLTR, []string{"x [0]abc y"}},
		{"x <r>[3]</> y", DirectionLTR, []string{"x [3] y"}},
		// Nested isolates.
		{"a <r>ب <l>c!</> ج</> f", DirectionLTR, []string{"a ج c! ب f"}},
		{"a <r>ب <s>c!</> ج</> f", DirectionLTR, []string{"a ج !c ب f"}},
		// An empty isolate, and one closed and opened again at a newline.
		{"abc <r></> def", DirectionLTR, []string{"abc  def"}},
		{"x <r>abc\ndef</> y", DirectionLTR, []string{"x abc\n", "def y"}},
	} {
		p := bidiPara(c.markup, c.dir)
		l := NewLayout(layoutCollection(t), p)
		l.BreakLines(float32(math.Inf(1)))
		if got := visualIDs(l, p); !slices.Equal(got, c.want) {
			t.Errorf("%q: visual %q, want %q", c.markup, got, c.want)
		}
		end := 0
		for i := range l.NumClusters() {
			cl := l.Cluster(i)
			if cl.TextStart != end {
				t.Errorf("%q: cluster %d starts at %d, want %d", c.markup, i, cl.TextStart, end)
			}
			end = cl.TextEnd
		}
		if end != len(p.Text) {
			t.Errorf("%q: clusters end at %d, want %d", c.markup, end, len(p.Text))
		}
	}

	// An empty inline inside an isolate, before its last box, stays
	// inside it, between the box and the text, as in Chromium (the box
	// at 12.45..20.45 px, the empty inline's padding at 20.45..24.45, "a"
	// from 24.45).
	p := bidiPara("x <r>abc<s></>[1]</> y", DirectionLTR)
	p.Inlines[1].Left = 4
	l := NewLayout(layoutCollection(t), p)
	l.BreakLines(float32(math.Inf(1)))
	if got, want := visualIDs(l, p), []string{"x [1]abc y"}; !slices.Equal(got, want) {
		t.Errorf("empty inline in an isolate: visual %q, want %q", got, want)
	}
	var iso, empty InlineFragment
	for _, f := range l.InlineFragments(nil) {
		switch f.Inline {
		case 0:
			iso = f
		case 1:
			empty = f
		}
	}
	a := l.Cluster(l.ClusterAt(strings.Index(p.Text, "a"))).X
	if b, _ := l.BoxRect(0); !(iso.X0 <= b.X0 && b.X1 <= empty.X0 && empty.X1 <= a && empty.X1-empty.X0 == 4) {
		t.Errorf("empty inline at %g..%g, box %v, a at %g, isolate %g..%g: want the empty inline between the box and the text",
			empty.X0, empty.X1, b, a, iso.X0, iso.X1)
	}
}

// TestInlineBidiEdges checks that the start edge of an inline is on its
// right when it isolates right to left in a left-to-right paragraph (CSS
// 2.1 section 8.6, as Chromium 159 places the padding of a wrapped
// dir="rtl" span), and that an inline inside it has its direction.
func TestInlineBidiEdges(t *testing.T) {
	for _, c := range []struct {
		markup string
		in     int
		rtl    bool
	}{
		{"aaa <s>bbbb cccc dddd eeee ffff gggg</> hhh", 0, false},
		{"aaa <r>bbbb cccc dddd eeee ffff gggg</> hhh", 0, true},
		{"aaa <r>b <s>bbbb cccc dddd eeee ffff gggg</></> hhh", 1, true},
		{"aaa <l>b <s>bbbb cccc dddd eeee ffff gggg</></> hhh", 1, false},
	} {
		p := bidiPara(c.markup, DirectionLTR)
		p.Style.WhiteSpace = WhiteSpaceNormal
		p.Inlines[c.in].Left, p.Inlines[c.in].Right = 10, 30
		l := NewLayout(layoutCollection(t), p)
		l.BreakLines(180)
		if l.NumLines() < 2 {
			t.Fatalf("%q: %d lines", c.markup, l.NumLines())
		}
		var first, last InlineFragment
		for _, f := range l.InlineFragments(nil) {
			if f.Inline != c.in {
				continue
			}
			if f.Line == 0 {
				first = f
			}
			last = f
		}
		if first.Left == c.rtl || first.Right != c.rtl {
			t.Errorf("%q: first fragment has left edge %v, right edge %v; want the start edge only (rtl %v)", c.markup, first.Left, first.Right, c.rtl)
		}
		if last.Left != c.rtl || last.Right == c.rtl {
			t.Errorf("%q: last fragment has left edge %v, right edge %v; want the end edge only (rtl %v)", c.markup, last.Left, last.Right, c.rtl)
		}
	}
}

// TestInlineBidiCursor checks hit-testing, carets, visual movement and
// selection across an isolate: offsets stay those of the source, and
// positions follow the visual order "abc !def jkl" of "abc <r>def!</>
// jkl".
func TestInlineBidiCursor(t *testing.T) {
	p := bidiPara("abc <r>def!</> jkl", DirectionLTR)
	l := NewLayout(layoutCollection(t), p)
	l.BreakLines(float32(math.Inf(1)))
	s := p.Text
	clusterOf := func(off int) Cluster { return l.Cluster(l.ClusterAt(off)) }
	bang, d, f := clusterOf(strings.Index(s, "!")), clusterOf(strings.Index(s, "d")), clusterOf(strings.Index(s, "f"))
	if !(bang.X < d.X && d.X < f.X) || bang.Level != 1 || d.Level != 2 {
		t.Fatalf("! at %g (level %d), d at %g (level %d), f at %g: want !, d, f from left to right", bang.X, bang.Level, d.X, d.Level, f.X)
	}
	line := l.Line(0)
	// Hits: the left half of "!" is after it (right to left), the left
	// half of "d" before it.
	if got, want := l.HitTest(bang.X+bang.Advance/4, line.Baseline).Offset, strings.Index(s, "!")+1; got != want {
		t.Errorf("hit on the left of !: offset %d, want %d", got, want)
	}
	if got, want := l.HitTest(d.X+d.Advance/4, line.Baseline).Offset, strings.Index(s, "d"); got != want {
		t.Errorf("hit on the left of d: offset %d, want %d", got, want)
	}
	// The caret after "f" (upstream) is at its right edge, after "!" at
	// its left edge.
	if got, want := l.Caret(Cursor{Offset: strings.Index(s, "f") + 1, Affinity: Upstream}).X, f.X+f.Advance; math.Abs(float64(got-want)) > 0.01 {
		t.Errorf("caret after f at %g, want %g", got, want)
	}
	if got, want := l.Caret(Cursor{Offset: strings.Index(s, "!") + 1, Affinity: Upstream}).X, bang.X; math.Abs(float64(got-want)) > 0.01 {
		t.Errorf("caret after ! at %g, want %g", got, want)
	}

	// Moving right from the start of the line visits every caret
	// position once, from left to right.
	sel := NewSelection(Cursor{}, Cursor{})
	prev := l.Caret(sel.Focus).X
	steps := 0
	for {
		next := l.Move(sel, MoveRight, false)
		if next.Focus == sel.Focus {
			break
		}
		x := l.Caret(next.Focus).X
		if !(x > prev) {
			t.Fatalf("move right from %v to %v: caret x %g after %g", sel.Focus, next.Focus, x, prev)
		}
		prev, sel = x, next
		if steps++; steps > len(s) {
			t.Fatal("move right does not end")
		}
	}
	if steps != len([]rune(s)) {
		t.Errorf("moving right took %d steps, want %d (one per character)", steps, len([]rune(s)))
	}
	// And back.
	for steps = 0; ; steps++ {
		next := l.Move(sel, MoveLeft, false)
		if next.Focus == sel.Focus {
			break
		}
		x := l.Caret(next.Focus).X
		if !(x < prev) {
			t.Fatalf("move left from %v to %v: caret x %g after %g", sel.Focus, next.Focus, x, prev)
		}
		prev, sel = x, next
	}
	if sel.Focus.Offset != 0 {
		t.Errorf("moving left ends at %v, want offset 0", sel.Focus)
	}

	// Selecting "c de" logically selects "c " and, apart, "de" on screen
	// ("!" between them, on the left of "d", is not selected).
	a, b := strings.Index(s, "c"), strings.Index(s, "e")+1
	rects := l.SelectionRects(NewSelection(Cursor{Offset: a}, Cursor{Offset: b}), nil)
	slices.SortFunc(rects, func(p, q gfx.Rect) int { return cmp.Compare(p.X0, q.X0) })
	c := clusterOf(a)
	if len(rects) != 2 {
		t.Fatalf("selection of %q: %d rects %v, want 2", s[a:b], len(rects), rects)
	}
	e := clusterOf(b - 1)
	if math.Abs(float64(rects[0].X0-c.X)) > 0.01 || math.Abs(float64(rects[0].X1-bang.X)) > 0.01 ||
		math.Abs(float64(rects[1].X0-d.X)) > 0.01 || math.Abs(float64(rects[1].X1-(e.X+e.Advance))) > 0.01 {
		t.Errorf("selection of %q: rects %v; want [%g, %g] and [%g, %g]", s[a:b], rects, c.X, bang.X, d.X, e.X+e.Advance)
	}
	if got := l.SelectedText(NewSelection(Cursor{Offset: a}, Cursor{Offset: b})); got != "c de" {
		t.Errorf("selected text %q, want %q", got, "c de")
	}
}
