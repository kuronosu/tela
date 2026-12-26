package text

import (
	"math"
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
