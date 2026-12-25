package text

import (
	"math"
	"slices"
	"strings"
	"testing"
)

// span returns the bidi span of the first occurrence of sub in s.
func bidiSpanOf(s, sub string, dir Direction, ub UnicodeBidi) BidiSpan {
	i := strings.Index(s, sub)
	if i < 0 {
		panic("no " + sub)
	}
	return BidiSpan{Start: i, End: i + len(sub), Direction: dir, UnicodeBidi: ub}
}

// TestBidiSpans checks unicode-bidi on elements (CSS Writing Modes 3,
// section 2.4) against what Chromium 159 shows for the same SVG text
// (tspans with unicode-bidi and direction): the visual order of the
// clusters, the source text of each.
func TestBidiSpans(t *testing.T) {
	all := func(s string, dir Direction, ub UnicodeBidi) BidiSpan {
		return BidiSpan{End: len(s), Direction: dir, UnicodeBidi: ub}
	}
	iso := func(s string, parts ...any) (out []BidiSpan) {
		for i := 0; i < len(parts); i += 2 {
			out = append(out, bidiSpanOf(s, parts[i].(string), parts[i+1].(Direction), BidiIsolate))
		}
		return out
	}
	type tc struct {
		name string
		dir  Direction
		text string
		bidi []BidiSpan
		want string
	}
	cases := []tc{
		{"override rtl, ltr paragraph", DirectionLTR, "abc def", []BidiSpan{all("abc def", DirectionRTL, BidiOverride)}, "fed cba"},
		{"override rtl, rtl paragraph", DirectionRTL, "abc def", []BidiSpan{all("abc def", DirectionRTL, BidiOverride)}, "fed cba"},
		{"override ltr, rtl paragraph", DirectionRTL, "abc def", []BidiSpan{all("abc def", DirectionLTR, BidiOverride)}, "abc def"},
		// Brackets are mirrored glyphs at an odd level; their source text
		// is reversed like the rest.
		{"override rtl on an element", DirectionLTR, "abc def (g) xyz",
			[]BidiSpan{bidiSpanOf("abc def (g) xyz", "def (g)", DirectionRTL, BidiOverride)}, "abc )g( fed xyz"},
		{"embed rtl keeps ltr words", DirectionLTR, "abc def ghi xyz",
			[]BidiSpan{bidiSpanOf("abc def ghi xyz", "def ghi", DirectionRTL, BidiEmbed)}, "abc def ghi xyz"},
		{"isolate-override rtl", DirectionLTR, "abc def ghi xyz",
			[]BidiSpan{bidiSpanOf("abc def ghi xyz", "def ghi", DirectionRTL, BidiIsolateOverride)}, "abc ihg fed xyz"},
		{"embed ltr inside override rtl", DirectionRTL, "abcdef",
			[]BidiSpan{all("abcdef", DirectionRTL, BidiOverride), bidiSpanOf("abcdef", "cd", DirectionLTR, BidiEmbed)}, "fecdba"},
		{"override ltr inside override rtl", DirectionLTR, "abcdefghij",
			[]BidiSpan{bidiSpanOf("abcdefghij", "cdefgh", DirectionRTL, BidiOverride), bidiSpanOf("abcdefghij", "ef", DirectionLTR, BidiOverride)}, "abhgefdcij"},
		// Without the isolate the number after the Arabic word is AN and
		// sits left of it; isolated, it is a neutral between Arabic and
		// Latin, which takes the paragraph's direction.
		{"no isolate", DirectionLTR, "abc مرحبا 123 def", nil, "abc 123 ابحرم def"},
		{"isolate ltr", DirectionLTR, "abc مرحبا 123 def",
			[]BidiSpan{bidiSpanOf("abc مرحبا 123 def", "123", DirectionLTR, BidiIsolate)}, "abc ابحرم 123 def"},
		// plaintext isolates in the direction of the first strong
		// character, so "!" ends the Arabic text, on its left.
		{"no plaintext", DirectionLTR, "abc مرحبا! def", nil, "abc ابحرم! def"},
		{"plaintext", DirectionLTR, "abc مرحبا! def",
			[]BidiSpan{bidiSpanOf("abc مرحبا! def", "مرحبا!", DirectionLTR, BidiPlaintext)}, "abc !ابحرم def"},
		// Isolates with nothing between them are ordered by what is around
		// them, not as one text of their level.
		{"rtl isolates side by side", DirectionLTR, "אבגדהו", iso("אבגדהו", "אבג", DirectionRTL, "דהו", DirectionRTL), "גבאוהד"},
		{"ltr isolates in rtl", DirectionRTL, "abcdef", iso("abcdef", "abc", DirectionLTR, "def", DirectionLTR), "defabc"},
		{"isolates of both directions in rtl", DirectionRTL, "abcdefghi",
			iso("abcdefghi", "abc", DirectionRTL, "def", DirectionLTR, "ghi", DirectionRTL), "ghidefabc"},
		{"isolates in an isolate", DirectionLTR, "abcdefghi",
			iso("abcdefghi", "abcdef", DirectionRTL, "abc", DirectionLTR, "def", DirectionLTR, "ghi", DirectionRTL), "defabcghi"},
		{"a number in an isolate between rtl ones", DirectionLTR, "12אבג34דהו",
			iso("12אבג34דהו", "אבג", DirectionRTL, "34", DirectionLTR, "דהו", DirectionRTL), "12גבא34והד"},
		// A left-to-right override shows Arabic letters in logical order.
		{"override ltr on Arabic", DirectionLTR, "مرحبا abc", []BidiSpan{all("مرحبا abc", DirectionLTR, BidiOverride)}, "مرحبا abc"},
		{"normal span", DirectionLTR, "abc def", []BidiSpan{all("abc def", DirectionRTL, BidiNormal)}, "abc def"},
		{"empty span", DirectionLTR, "abc def", []BidiSpan{{Start: 3, End: 3, Direction: DirectionRTL, UnicodeBidi: BidiOverride}}, "abc def"},
	}
	for _, c := range cases {
		p := &Paragraph{Text: c.text, Style: ParagraphStyle{Direction: c.dir}, Default: inter16, Bidi: c.bidi}
		l := NewLayout(layoutCollection(t), p)
		l.BreakLines(float32(math.Inf(1)))
		if got := visual(l)[0]; got != c.want {
			t.Errorf("%s: %q: visual %q, want %q", c.name, c.text, got, c.want)
		}
		// The clusters cover the source text in logical order: the
		// spans change levels, not the text or its offsets.
		end := 0
		for i := range l.NumClusters() {
			cl := l.Cluster(i)
			if cl.TextStart != end {
				t.Errorf("%s: cluster %d starts at %d, want %d", c.name, i, cl.TextStart, end)
			}
			end = cl.TextEnd
		}
		if end != len(c.text) {
			t.Errorf("%s: clusters end at %d, want %d", c.name, end, len(c.text))
		}
	}

	// An override of Arabic in a right-to-left paragraph shows it as
	// without one, every character at an odd level.
	s := `This is "مرحبا العالم!" Arabic.`
	l := NewLayout(layoutCollection(t), &Paragraph{Text: s, Style: ParagraphStyle{Direction: DirectionRTL}, Default: inter16,
		Bidi: []BidiSpan{all(s, DirectionRTL, BidiOverride)}})
	var logical []string
	for i := range l.NumClusters() {
		cl := l.Cluster(i)
		logical = append(logical, s[cl.TextStart:cl.TextEnd])
		if cl.Level%2 != 1 {
			t.Errorf("override: cluster %d %q at level %d", i, s[cl.TextStart:cl.TextEnd], cl.Level)
		}
	}
	slices.Reverse(logical)
	if got, want := visual(l)[0], strings.Join(logical, ""); got != want {
		t.Errorf("override of %q: visual %q, want %q", s, got, want)
	}
}

// TestBidiSpanLines checks that an override is closed at a paragraph
// separator and opened again after it, that trailing white space still
// goes to the paragraph's end edge (rule L1), and that hit-testing and
// carets use the source offsets.
func TestBidiSpanLines(t *testing.T) {
	s := "abc \ndef"
	p := &Paragraph{Text: s, Style: ParagraphStyle{WhiteSpace: WhiteSpacePre}, Default: inter16,
		Bidi: []BidiSpan{{End: len(s), Direction: DirectionRTL, UnicodeBidi: BidiOverride}}}
	l := NewLayout(layoutCollection(t), p)
	l.BreakLines(float32(math.Inf(1)))
	if got, want := visual(l), []string{"cba \n", "fed"}; !slices.Equal(got, want) {
		t.Fatalf("visual %q, want %q", got, want)
	}
	// "a" is the rightmost letter of the first line: the caret before it
	// (offset 0) is at its right edge, and a hit at the left edge of the
	// line is after "c".
	c0, c3 := l.Caret(Cursor{Offset: 0}), l.Caret(Cursor{Offset: 3, Affinity: Upstream})
	if !(c0.X > c3.X) || !c0.RTL {
		t.Errorf("caret at 0: x %g (rtl %v), at 3: x %g; want the caret at 0 right of the one at 3, right to left", c0.X, c0.RTL, c3.X)
	}
	if hit := l.HitTest(l.Line(0).X+0.5, l.Line(0).Baseline); hit.Offset != 3 {
		t.Errorf("hit at the left edge of line 0: offset %d, want 3", hit.Offset)
	}
}

// TestBidiSpanValidate checks the panics on malformed bidi spans.
func TestBidiSpanValidate(t *testing.T) {
	for _, c := range []struct {
		name string
		bidi []BidiSpan
	}{
		{"outside", []BidiSpan{{Start: 0, End: 9}}},
		{"inside a rune", []BidiSpan{{Start: 1, End: 2}}},
		{"overlap", []BidiSpan{{Start: 0, End: 3}, {Start: 2, End: 4}}},
		{"order", []BidiSpan{{Start: 2, End: 4}, {Start: 0, End: 2}}},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: no panic", c.name)
				}
			}()
			NewLayout(layoutCollection(t), &Paragraph{Text: "éabcd", Default: inter16, Bidi: c.bidi})
		}()
	}
	// Nested, siblings and equal ranges are fine.
	NewLayout(layoutCollection(t), &Paragraph{Text: "abcdef", Default: inter16, Bidi: []BidiSpan{
		{Start: 0, End: 6}, {Start: 0, End: 6}, {Start: 1, End: 2}, {Start: 2, End: 2}, {Start: 3, End: 5}, {Start: 4, End: 5},
	}})
}
