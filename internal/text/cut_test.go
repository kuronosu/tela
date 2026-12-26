package text

import (
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
)

// cutParagraph has words with ligatures and points inside them, in elements
// with edges, boxes and an anchor, one after the other.
func cutParagraph(ps ParagraphStyle) *Paragraph {
	auto, shy := ligStyle(HyphensAuto, "en"), ligStyle(HyphensManual, "en")
	under := auto
	under.Decoration.Lines = DecorationUnderline
	p := &Paragraph{Style: ps, Default: auto}
	p.AddText("The office has ", auto)
	in := p.OpenInline(Inline{Left: 5, Right: 7, Style: under})
	p.AddText("sufficient", under)
	p.CloseInline(in)
	p.AddText(" officers, ", auto)
	p.AddBox(InlineBox{Width: 20, Height: 10})
	p.AddBox(InlineBox{Anchor: true})
	p.AddText(ligShy+"\taffiliation ", shy)
	in = p.OpenInline(Inline{Left: 3, Style: auto})
	p.AddText("traffic", auto)
	p.CloseInline(in)
	p.AddText(" ends", auto)
	return p
}

// checkClusters checks that the runs, the boxes and the inlines of l agree
// with its clusters.
func checkClusters(t *testing.T, l *Layout) {
	t.Helper()
	next := int32(0)
	for i, r := range l.runs {
		if r.c0 != next || l.clusters[r.c0].r0 != r.r0 || l.clusters[r.c1-1].r1 != r.r1 {
			t.Fatalf("run %d has clusters [%d, %d) after %d", i, r.c0, r.c1, next)
		}
		for c := r.c0; c < r.c1; c++ {
			if cl := l.clusters[c]; cl.run != int32(i) || c > r.c0 && cl.r0 != l.clusters[c-1].r1 || cl.g1 > int32(len(l.glyphs)) {
				t.Fatalf("cluster %d %+v is not of run %d", c, cl, i)
			}
		}
		next = r.c1
	}
	if int(next) != len(l.clusters) || len(l.cin) != len(l.clusters) || len(l.ext) != len(l.clusters) {
		t.Fatalf("%d clusters: runs to %d, %d inlines, %d edges", len(l.clusters), next, len(l.cin), len(l.ext))
	}
	for b, c := range l.boxClus {
		if l.runs[l.clusters[c].run].box != int32(b) {
			t.Fatalf("box %d is not at cluster %d", b, c)
		}
	}
	for i, in := range l.inlines {
		for c, k := range l.cin {
			if (k == int32(i)) != (in.c0 <= int32(c) && int32(c) < in.c1) {
				t.Fatalf("inline %d has clusters [%d, %d), cluster %d is of %d", i, in.c0, in.c1, c, k)
			}
		}
	}
}

// TestCutClusters breaks lines inside ligatures at many widths: at each one
// the layout is as a new one, and the words that no line cuts are whole.
func TestCutClusters(t *testing.T) {
	coll := hyphenCollection(t)
	for _, ps := range []ParagraphStyle{{}, {Align: AlignJustify}, {WhiteSpace: WhiteSpacePreWrap}, {WrapStyle: TextWrapBalance}, {WrapStyle: TextWrapPretty}, {LineClamp: 3}} {
		l := NewLayout(coll, cutParagraph(ps))
		whole := slices.Clone(l.clusters)
		glyphs := len(l.glyphs)
		narrow := l.MinContentWidth()
		cut := 0
		for w := float32(0); w < 700; w += 7 {
			old := l.Geometry()
			chars := old.Lines(0, len(old.src))
			l.BreakLines(w)
			if got := old.Lines(0, len(old.src)); !slices.Equal(got, chars) {
				t.Fatalf("%+v at %g: the lines of the Geometry before changed", ps, w)
			}
			cut += len(l.cuts)
			checkClusters(t, l)
			fresh := NewLayout(coll, cutParagraph(ps))
			fresh.BreakLines(w)
			if !slices.Equal(l.clusters, fresh.clusters) || !slices.Equal(l.glyphs, fresh.glyphs) || !reflect.DeepEqual(l.lines, fresh.lines) {
				t.Fatalf("%+v at %g: the layout is not as a new one", ps, w)
			}
			for c, li := range l.cline {
				if li != fresh.cline[c] || li >= 0 && l.cx[c] != fresh.cx[c] {
					t.Fatalf("%+v at %g: cluster %d is not where it is in a new layout", ps, w, c)
				}
			}
			// The intrinsic widths do not depend on the lines, nor change them.
			lines := lineTexts(l)
			l.SetBoxIntrinsic(0, 21, 21)
			l.SetBoxIntrinsic(0, 20, 20)
			if got := l.MinContentWidth(); got != narrow {
				t.Fatalf("%+v at %g: min-content width %g, was %g", ps, w, got, narrow)
			}
			if !slices.Equal(l.clusters, fresh.clusters) || !slices.Equal(l.glyphs, fresh.glyphs) || !slices.Equal(lineTexts(l), lines) {
				t.Fatalf("%+v at %g: the intrinsic widths changed the lines", ps, w)
			}
			b := gfx.NewBuilder()
			l.PaintScaled(b, gfx.Pt(0, 0), 1)
			b.Finish()
		}
		if cut == 0 {
			t.Errorf("%+v: no line ends inside a ligature", ps)
		}
		l.BreakLines(float32(math.Inf(1)))
		if len(l.glyphs) != glyphs || len(l.clusters) != len(whole) {
			t.Errorf("%+v: %d glyphs and %d clusters on one line, were %d and %d", ps, len(l.glyphs), len(l.clusters), glyphs, len(whole))
		}
	}
}

// TestCutCaret checks the caret and hit-testing around a point inside a
// ligature: a place at the end of the line and another at the start of the next.
func TestCutCaret(t *testing.T) {
	l := NewLayout(hyphenCollection(t), &Paragraph{Text: "of\u00adfice", Default: ligStyle(HyphensManual, "")})
	if n := l.NumClusters(); n != 4 {
		t.Fatalf("%d clusters, want o, ffi, c and e", n)
	}
	l.BreakLines(30)
	if got := lineTexts(l); !slices.Equal(got, []string{"of\u00ad", "fice"}) || !l.Line(0).Hyphen {
		t.Fatalf("lines %q", got)
	}
	at := len("of\u00ad")
	up, down := l.Caret(Cursor{at, Upstream}), l.Caret(Cursor{at, Downstream})
	if up.Line != 0 || down.Line != 1 || down.X != 0 {
		t.Errorf("caret %v before the break, %v after it", up, down)
	}
	if c := l.HitTest(1, l.Line(1).Top+1); c.Offset != at {
		t.Errorf("the start of the second line is at %d, want %d", c.Offset, at)
	}
}

// randomParagraph has words with ligatures, points and opportunities inside
// them, in both directions, among white space, elements with edges, boxes and
// anchors, in a random style.
func randomParagraph(r *rand.Rand) *Paragraph {
	words := []string{"office", "efficient", "of\u00adfice", "ef\u00adfi\u00adcient", "dif\u200bficult", "traffic,", "affiliation", "officeofficeoffice",
		" ", " ", " ", " ", "  ", "\t", "\n", "\u00ad", "\u200b", "f", "f", "ffl", "e\u0301", "12", "-", "\u6f22\u5b57", "\U0001F468\u200d\U0001F469\u200d\U0001F467",
		"\u05d0\u05d1\u05d2 ", "\u0644\u0627", "\u0644\u00ad\u0627", "\u0633\u0644\u0627\u0645", "\u0644\u0644\u00ad\u0647"}
	one := func(n int) bool { return r.IntN(n) == 0 }
	style := func() TextStyle {
		s := ligStyle(HyphensAuto, "en")
		if one(3) {
			s.Hyphens, s.Language = Hyphens(r.IntN(3)), []string{"", "es", "ar"}[r.IntN(3)]
		}
		if one(4) {
			s.Size = 31
		}
		if one(8) {
			s.LetterSpacing, s.Features = 2, []Feature{{"liga", 1}}
		}
		if one(3) {
			s.Decoration.Lines = DecorationUnderline
		}
		return s
	}
	ps := ParagraphStyle{Direction: Direction(r.IntN(3)), Align: TextAlign(r.IntN(int(AlignJustify) + 1)), WrapStyle: TextWrapStyle(r.IntN(3)), FinalLine: one(4)}
	if one(2) {
		ps.WhiteSpace = WhiteSpace(r.IntN(int(WhiteSpaceBreakSpaces) + 1))
	}
	if one(3) {
		ps.WordBreak, ps.OverflowWrap = WordBreak(r.IntN(3)), OverflowWrap(r.IntN(3))
	}
	if one(3) {
		ps.LineClamp = 1 + r.IntN(4)
	}
	if one(4) {
		ps.TextOverflow = TextOverflowEllipsis
	}
	p := &Paragraph{Style: ps, Default: style()}
	styles, open := []TextStyle{p.Default}, []int(nil)
	least := -20 * r.IntN(2) // of the edges
	for range 1 + r.IntN(24) {
		switch k := r.IntN(12); {
		case k == 0 && len(open) < 4:
			in := Inline{Style: style(), Left: float32(least + r.IntN(30)), Right: float32(least + r.IntN(30)), Percent: one(4)}
			if one(6) {
				in.UnicodeBidi, in.Direction = UnicodeBidi(r.IntN(4)), Direction(r.IntN(2))
			}
			open, styles = append(open, p.OpenInline(in)), append(styles, in.Style)
		case k == 1 && len(open) > 0:
			p.CloseInline(open[len(open)-1])
			open, styles = open[:len(open)-1], styles[:len(styles)-1]
		case k == 2:
			p.AddBox(InlineBox{Width: float32(r.IntN(40)), Height: float32(r.IntN(30)), Anchor: one(2), Align: BoxAlign(r.IntN(5))})
		default:
			p.AddText(words[r.IntN(len(words))], styles[len(styles)-1])
		}
	}
	for _, i := range slices.Backward(open) {
		p.CloseInline(i)
	}
	return p
}

// TestRandomBreaks breaks random paragraphs again and again, at random widths
// and after changes of their boxes, edges and scale: each time the layout is as
// a new one with the same changes, and a Geometry taken before keeps its lines.
func TestRandomBreaks(t *testing.T) {
	coll := hyphenCollection(t)
	n := uint64(600)
	if testing.Short() {
		n = 100
	}
	for seed := range n {
		r := rand.New(rand.NewPCG(seed, 9))
		p := randomParagraph(r)
		l := NewLayout(coll, p)
		widths := []float32{float32(math.Inf(1)), float32(math.NaN()), 0, -5, float32(r.IntN(300)), float32(r.IntN(300)), float32(r.IntN(300))}
		sizes, edges, scale := map[int]gfx.Size{}, map[int]gfx.Point{}, float32(1)
		set := func(l *Layout) {
			l.SetScale(scale)
			for i, s := range sizes {
				l.SetBoxSize(i, s.W, s.H, 0)
				l.SetBoxIntrinsic(i, s.W/2, s.W+5)
			}
			for i, e := range edges {
				l.SetInlineEdges(i, e.X, e.Y)
			}
		}
		for step := range 8 {
			g := l.Geometry()
			lines := g.Lines(0, len(g.src))
			if len(p.Boxes) > 0 {
				sizes[r.IntN(len(p.Boxes))] = gfx.Size{W: float32(r.IntN(60) - 10), H: float32(r.IntN(30))}
			}
			if len(p.Inlines) > 0 {
				edges[r.IntN(len(p.Inlines))] = gfx.Pt(float32(r.IntN(20)), float32(r.IntN(20)))
			}
			scale = []float32{1, 1, 1.25, 2}[r.IntN(4)]
			w := widths[r.IntN(len(widths))]
			fresh := NewLayout(coll, p)
			for _, l := range []*Layout{l, fresh} {
				set(l)
				l.BreakLines(w)
			}
			what := fmt.Sprintf("seed %d, step %d: %q %+v at %g", seed, step, p.Text, p.Style, w)
			if !slices.Equal(g.Lines(0, len(g.src)), lines) {
				t.Fatalf("%s: the lines of the Geometry before changed", what)
			}
			if !slices.Equal(l.clusters, fresh.clusters) || !slices.Equal(l.glyphs, fresh.glyphs) || !slices.Equal(l.lines, fresh.lines) ||
				!slices.Equal(l.items, fresh.items) || !slices.Equal(l.frags, fresh.frags) || !slices.Equal(l.cline, fresh.cline) {
				t.Fatalf("%s: the layout is not as a new one", what)
			}
			if a, b := [4]float32{l.width, l.height, l.MinContentWidth(), l.MaxContentWidth()}, [4]float32{fresh.width, fresh.height, fresh.MinContentWidth(), fresh.MaxContentWidth()}; a != b {
				t.Fatalf("%s: size, min- and max-content width %v, of a new one %v", what, a, b)
			}
			for c, li := range l.cline {
				if li >= 0 && l.cx[c] != fresh.cx[c] {
					t.Fatalf("%s: cluster %d is not where it is in a new layout", what, c)
				}
			}
			b := gfx.NewBuilder()
			l.PaintScaled(b, gfx.Point{}, scale)
			b.Finish()
			for i := range len(l.src) + 1 {
				l.Caret(Cursor{i, Downstream})
			}
		}
	}
}
