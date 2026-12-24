package text

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/go-text/typesetting/bidi"
)

// TestSegmentASCII compares the ASCII path with the Unicode one over every
// short text of the characters that the rules tell apart, and random ones.
func TestSegmentASCII(t *testing.T) {
	check := func(runes []rune) {
		fast, slow := make([]uint8, len(runes)+1), make([]uint8, len(runes)+1)
		segmentASCII(runes, fast)
		segmentUnicode(runes, slow)
		if !slices.Equal(fast, slow) {
			t.Fatalf("%q:\n got %v\nwant %v", string(runes), fast, slow)
		}
	}
	const kinds = "aB1_:.,;'\" -?(/)$%"
	var all func(p []rune, n int)
	all = func(p []rune, n int) {
		if len(p) > 0 {
			check(p)
		}
		if n == 0 {
			return
		}
		for _, r := range kinds {
			all(append(p, r), n-1)
		}
	}
	all(make([]rune, 0, 8), 4)
	rnd := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		runes := make([]rune, 1+rnd.IntN(24))
		for i := range runes {
			if rnd.IntN(2) == 0 {
				runes[i] = []rune(kinds)[rnd.IntN(len(kinds))]
			} else {
				runes[i] = ' ' + rune(rnd.IntN('~'-' '+1))
			}
		}
		check(runes)
	}
}

// TestLeftToRightLevels compares the levels of text without right-to-left
// characters with those of the bidi algorithm.
func TestLeftToRightLevels(t *testing.T) {
	rnd := rand.New(rand.NewPCG(3, 4))
	var p bidi.Paragraph
	for range 20000 {
		runes := make([]rune, 1+rnd.IntN(16))
		for i := range runes {
			switch rnd.IntN(6) {
			case 0:
				runes[i] = 0x2010 + rune(rnd.IntN(0x18))
			case 1:
				runes[i] = rune(rnd.IntN(0x590))
			default:
				runes[i] = rune(rnd.IntN(0x100))
			}
		}
		if !leftToRight(runes) {
			t.Fatalf("%q is not left to right", string(runes))
		}
		var slow []uint8
		start := 0
		for i := 0; i <= len(runes); i++ {
			if i < len(runes) && !isParagraphSeparator(runes[i]) {
				continue
			}
			if i > start {
				runs := p.Segment(runes[start:i], bidi.LeftToRight)
				for k := range runs.NumRuns() {
					r := runs.Run(k)
					for range r.End - r.Start {
						slow = append(slow, uint8(r.Level))
					}
				}
			}
			if i < len(runes) {
				slow = append(slow, 0)
			}
			start = i + 1
		}
		if got := bidiLevels(&p, runes, 0, nil); !slices.Equal(got, slow) {
			t.Fatalf("%q:\n got %v\nwant %v", string(runes), got, slow)
		}
	}
}

// clearShapes empties the cache of shaped runs.
func clearShapes() {
	shapeMu.Lock()
	defer shapeMu.Unlock()
	shapeRuns.young, shapeRuns.old = nil, nil
}

// shapeCorpus are paragraphs whose runs repeat with other fonts, features,
// languages, directions and text around them.
func shapeCorpus() []Paragraph {
	fams := []string{"Inter", "Noto Sans Arabic", "Noto Color Emoji"}
	base := TextStyle{Families: fams}
	var out []Paragraph
	for _, s := range []string{
		"Task number 12", "12 - 34", "12-34", "A -> B", "a -> b", "(A) - (a)", "To Ty Wa", "To", "Ty", "office", "3x4", "e\u0301",
		"ب", "بب", "ببب", "مرحبا", "مرحبا بكم", "بكم", "مرحبا 2024 بكم", "ab مرحبا cd", "שלום", "שָׁלוֹם", "नमस्ते", "क्षि",
		"日本語の文章", "漢字, 漢", "Привет", "Ελλάδα", "😀", "👨\u200d👩\u200d👧", "👨 👩", "🇯🇵🇯🇵", "a\u200db", "i\u0307", "1/2", "\u0301a", "",
	} {
		for _, st := range []TextStyle{
			base,
			{Families: fams, Weight: 700},
			{Families: fams, Size: 24},
			{Families: fams, LetterSpacing: 1},
			{Families: fams, Numeric: NumericTabular | NumericSlashedZero},
			{Families: fams, Features: []Feature{{"calt", 0}, {"ss01", 1}}},
			{Families: fams, Features: []Feature{{"ss01", 1}, {"calt", 0}}},
			{Families: fams, Language: "tr"},
			{Families: fams, Style: StyleItalic},
			{Families: []string{"JetBrains Mono"}},
		} {
			for _, dir := range []Direction{DirectionLTR, DirectionRTL} {
				out = append(out, Paragraph{Text: s, Style: ParagraphStyle{Direction: dir}, Default: st})
			}
		}
	}
	// The same runs next to others: a span of another weight ends the run,
	// and Arabic letters join across it.
	bold := TextStyle{Families: fams, Weight: 700}
	for _, parts := range [][2]string{{"ب", "ب"}, {"بب", "ب"}, {"ب", "بب"}, {"ب", " ب"}, {"To", "Ty"}, {"a", "\u0301"}, {"123456ب", "ب"}, {"قب", "ب"}} {
		for _, dir := range []Direction{DirectionLTR, DirectionRTL} {
			p := Paragraph{Style: ParagraphStyle{Direction: dir}, Default: base}
			p.AddText(parts[0], base)
			p.AddText(parts[1], bold)
			q := Paragraph{Style: ParagraphStyle{Direction: dir}, Default: base}
			q.AddText(parts[0], bold)
			q.AddText(parts[1], base)
			out = append(out, p, q)
		}
	}
	return out
}

// TestShapeCache lays the corpus out in several orders with the cache of
// shaped runs warm, and compares every glyph with the one of a cache that
// has nothing.
func TestShapeCache(t *testing.T) {
	c := layoutCollection(t)
	corpus := shapeCorpus()
	type result struct {
		runs     []run
		clusters []cluster
		glyphs   []glyphData
	}
	lay := func(p *Paragraph) result {
		l := NewLayout(c, p)
		return result{l.runs, l.clusters, l.glyphs}
	}
	want := make([]result, len(corpus))
	for i := range corpus {
		clearShapes()
		want[i] = lay(&corpus[i])
	}
	clearShapes()
	rnd := rand.New(rand.NewPCG(5, 6))
	calls := shapeCalls.Load()
	for range 3 {
		for _, i := range rnd.Perm(len(corpus)) {
			got := lay(&corpus[i])
			if !slices.Equal(got.runs, want[i].runs) || !slices.Equal(got.clusters, want[i].clusters) || !slices.Equal(got.glyphs, want[i].glyphs) {
				t.Fatalf("%q in %+v:\n got %v\nwant %v", corpus[i].Text, corpus[i].Default, got, want[i])
			}
		}
	}
	if n := int(shapeCalls.Load() - calls); n > len(corpus)*2 {
		t.Errorf("%d runs shaped for 3 times %d paragraphs: the cache does not work", n, len(corpus))
	}
}

// TestShapeCacheBound fills the cache with more runs than it holds.
func TestShapeCacheBound(t *testing.T) {
	c := layoutCollection(t)
	clearShapes()
	defer clearShapes()
	size := func() int {
		shapeMu.Lock()
		defer shapeMu.Unlock()
		return len(shapeRuns.young) + len(shapeRuns.old)
	}
	for i := range 3*maxCachedRuns + 10 {
		NewLayout(c, &Paragraph{Text: fmt.Sprint("n", i)})
		// A run in use stays, however many others come.
		calls := shapeCalls.Load()
		NewLayout(c, &Paragraph{Text: "in use"})
		if n := shapeCalls.Load() - calls; n > 0 && i > 0 {
			t.Fatalf("after %d runs the one in use was shaped again", i)
		}
		if n := size(); n > 2*maxCachedRuns {
			t.Fatalf("the cache holds %d runs, more than %d", n, 2*maxCachedRuns)
		}
	}
	clearShapes()
	long := make([]byte, maxCachedRun+1)
	for i := range long {
		long[i] = 'a'
	}
	NewLayout(c, &Paragraph{Text: string(long)})
	if n := size(); n != 0 {
		t.Errorf("the cache holds a run of %d runes, more than %d", len(long), maxCachedRun)
	}
}
