package text

import (
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
)

// checkGeometry checks what Geometry.Lines and Chars promise for the
// range [off, end) of l: they cover it in order, and a visible character
// has the box SelectionRects gives it, inside its line's.
func checkGeometry(t *testing.T, what string, l *Layout, off, end int) []TextLine {
	t.Helper()
	g := l.Geometry()
	lines := g.Lines(off, end)
	if len(lines) == 0 {
		t.Fatalf("%s: no lines", what)
	}
	at := off
	for i, ln := range lines {
		if ln.Start != at || ln.End < ln.Start {
			t.Fatalf("%s: line %d is [%d, %d), the last one ended at %d", what, i, ln.Start, ln.End, at)
		}
		at = ln.End
		c := ln.Start
		for _, ch := range g.Chars(ln, nil) {
			if ch.Start != c || ch.End <= ch.Start {
				t.Fatalf("%s: line %d: character [%d, %d) after %d", what, i, ch.Start, ch.End, c)
			}
			c = ch.End
			if r := ch.Rect; r.X1 > r.X0 && (r.X0 < ln.Rect.X0-0.01 || r.X1 > ln.Rect.X1+0.01 || r.Y0 < ln.Rect.Y0 || r.Y1 > ln.Rect.Y1) {
				t.Errorf("%s: character %q at %v is outside its line's %v", what, l.src[ch.Start:ch.End], r, ln.Rect)
			}
		}
		if c != ln.End {
			t.Fatalf("%s: line %d ends at %d, its characters at %d", what, i, ln.End, c)
		}
	}
	if at != end {
		t.Fatalf("%s: the lines end at %d, want %d", what, at, end)
	}
	return lines
}

func geometryTexts(l *Layout, lines []TextLine) string {
	var s []string
	for _, ln := range lines {
		q := fmt.Sprintf("%q", l.src[ln.Start:ln.End])
		if ln.Continued {
			q = "+" + q
		}
		s = append(s, q)
	}
	return strings.Join(s, " ")
}

func TestGeometryLines(t *testing.T) {
	st := TextStyle{Size: 16}
	pre := ParagraphStyle{WhiteSpace: WhiteSpacePreWrap}
	field := ParagraphStyle{WhiteSpace: WhiteSpacePreWrap, FinalLine: true}
	for _, tc := range []struct {
		name, text string
		ps         ParagraphStyle
		width      float32
		off, end   int // 0, 0: all of it
		want       string
	}{
		{"wrapped", "one two three four", ParagraphStyle{}, 60, 0, 0, `"one " "two " "three " "four"`},
		{"collapsed", "  one   two \n three  ", ParagraphStyle{}, 70, 0, 0, `"  one   two \n " "three  "`},
		{"a middle", "one two three four", ParagraphStyle{}, 60, 4, 11, `"two " "thr"`},
		{"newlines", "a\n\nb\n", pre, 200, 0, 0, `"a\n" "\n" "b\n"`},
		{"a field's newlines", "a\n\nb\n", field, 200, 0, 0, `"a\n" "\n" "b\n" ""`},
		{"a middle of a line", "one two three four", ParagraphStyle{}, 600, 4, 11, `+"two thr"`},
		{"empty", "", field, 200, 0, 0, `""`},
		{"clamped", "one two three four", ParagraphStyle{LineClamp: 2}, 60, 0, 0, `"one " "two three four"`},
		{"clamped away", "one two three four", ParagraphStyle{LineClamp: 1}, 60, 14, 18, `+"four"`},
		{"white space alone", "one   two", ParagraphStyle{}, 600, 4, 6, `+"  "`},
	} {
		l := simple(t, tc.text, tc.ps, st, tc.width)
		if tc.end == 0 {
			tc.end = len(tc.text)
		}
		lines := checkGeometry(t, tc.name, l, tc.off, tc.end)
		if got := geometryTexts(l, lines); got != tc.want {
			t.Errorf("%s: lines %s, want %s", tc.name, got, tc.want)
		}
		for i, ln := range lines {
			if h := ln.Rect.Y1 - ln.Rect.Y0; h <= 0 || i > 0 && ln.Rect.Y0 < lines[i-1].Rect.Y1 {
				t.Errorf("%s: line %d at %v", tc.name, i, ln.Rect)
			}
		}
	}
}

// TestGeometryChars: the boxes of characters, of a right-to-left word and
// of a ligature's parts.
func TestGeometryChars(t *testing.T) {
	l := simple(t, "ab אבג", ParagraphStyle{}, TextStyle{Size: 16}, 400)
	ln := checkGeometry(t, "bidi", l, 0, len(l.src))
	ch := l.Geometry().Chars(ln[0], nil)
	if len(ch) != 6 {
		t.Fatalf("%d characters", len(ch))
	}
	if !(ch[0].Rect.X0 < ch[1].Rect.X0 && ch[3].Rect.X0 > ch[4].Rect.X0 && ch[4].Rect.X0 > ch[5].Rect.X0) {
		t.Errorf("the order on screen: %v", ch)
	}
	for _, c := range ch {
		var u gfx.Rect
		for _, r := range l.SelectionRects(NewSelection(Cursor{Offset: c.Start}, Cursor{Offset: c.End}), nil) {
			u = u.Union(r)
		}
		if d := math.Abs(float64(u.X0-c.Rect.X0)) + math.Abs(float64(u.X1-c.Rect.X1)); d > 0.01 {
			t.Errorf("%q at %v, selected %v", l.src[c.Start:c.End], c.Rect, u)
		}
	}
	// A letter with a combining mark and an emoji sequence are one each.
	s := "é👨‍👩‍👧x"
	l = simple(t, s, ParagraphStyle{}, TextStyle{Size: 16}, 400)
	ln = checkGeometry(t, "clusters", l, 0, len(s))
	if ch := l.Geometry().Chars(ln[0], nil); len(ch) != 3 || s[ch[2].Start:] != "x" {
		t.Errorf("characters %v", ch)
	}
}

// TestGeometryRandom: the promises hold for any text, range, width, clamp
// and white space.
func TestGeometryRandom(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	parts := []string{"a", "fi", " ", "  ", "\n", "\t", "é", "אב", "ع", "漢字", "👨‍👩‍👧", "\u00ad", "\u200b", "long-word", "ffi"}
	n := 400
	if testing.Short() {
		n = 80
	}
	for i := range n {
		var b strings.Builder
		for range r.IntN(20) {
			b.WriteString(parts[r.IntN(len(parts))])
		}
		s := b.String()
		st := TextStyle{Size: 16}
		ps := ParagraphStyle{WhiteSpace: WhiteSpace(r.IntN(int(WhiteSpacePreLine) + 1)), LineClamp: r.IntN(4), Align: []TextAlign{AlignStart, AlignCenter, AlignJustify}[r.IntN(3)]}
		ps.FinalLine = r.IntN(3) == 0
		if r.IntN(3) == 0 {
			ps.TextOverflow = TextOverflowEllipsis
		}
		l := simple(t, s, ps, st, float32(10+r.IntN(200)))
		var cuts []int
		for k := range s {
			cuts = append(cuts, k)
		}
		cuts = append(cuts, len(s))
		x, y := cuts[r.IntN(len(cuts))], cuts[r.IntN(len(cuts))]
		what := fmt.Sprintf("%d: %q %+v [%d, %d)", i, s, ps, min(x, y), max(x, y))
		checkGeometry(t, what, l, 0, len(s))
		checkGeometry(t, what, l, min(x, y), max(x, y))
	}
}

// TestGeometryIsASnapshot: a Geometry keeps its lines while the Layout's
// change, on another goroutine too (go test -race), and a Layout nobody
// took one of allocates no array again.
func TestGeometryIsASnapshot(t *testing.T) {
	s := "one two three four five six\u00a0seven"
	l := simple(t, s, ParagraphStyle{Align: AlignCenter}, TextStyle{Size: 16}, 80)
	g := l.Geometry()
	if l.Geometry() != g {
		t.Error("another geometry with nothing changed")
	}
	want := g.Lines(0, len(s))
	wantChars := g.Chars(want[1], nil)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 200 {
				got := g.Lines(0, len(s))
				if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(g.Chars(got[1], nil), wantChars) {
					t.Error("the geometry changed")
					return
				}
			}
		})
	}
	for i := range 50 {
		l.BreakLines(float32(60 + i))
		l.AlignTo(float32(200 + i))
		l.SetScale(float32(1 + i%3))
		l.Geometry()
	}
	wg.Wait()
	if l.SetScale(1); l.Geometry() == g || reflect.DeepEqual(l.Geometry().Lines(0, len(s)), want) {
		t.Error("the lines at another width are the same")
	}
	l.BreakLines(80)
	if l.Geometry() == g || !reflect.DeepEqual(l.Geometry().Lines(0, len(s)), want) {
		t.Error("the lines at the first width differ")
	}
	l.BreakLines(80) // its own arrays again
	if n := testing.AllocsPerRun(20, func() { l.BreakLines(70); l.AlignTo(90) }); n > 0 {
		p := simple(t, s, ParagraphStyle{Align: AlignCenter}, TextStyle{Size: 16}, 80)
		if m := testing.AllocsPerRun(20, func() { p.BreakLines(70); p.AlignTo(90) }); n != m {
			t.Errorf("%v allocations, %v without a geometry", n, m)
		}
	}
}
