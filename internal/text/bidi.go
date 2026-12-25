package text

import (
	"fmt"
	"slices"
	"unicode"

	"github.com/go-text/typesetting/bidi"
)

// Bidi levels come from go-text's implementation of UAX #9, which passes
// the Unicode conformance tests (BidiTest.txt, BidiCharacterTest.txt).
// Its runs end at every level change since go-text commit cf60e2d (before,
// they ended only where the direction changed, so levels 0 and 2 shared a
// run and an Arabic-Indic number after Latin text could not be reordered
// correctly).

// bidiLevels resolves the embedding level of every rune (UAX #9 up to rule
// L1 at paragraph separators and the end of the text; L1 at line ends is
// applied per line). The text is split into bidi paragraphs at paragraph
// separators (newlines), which keep the base level, and all paragraphs use
// base. The returned slice is appended to out.
func bidiLevels(p *bidi.Paragraph, text []rune, base uint8, out []uint8) []uint8 {
	dir := bidi.LeftToRight
	if base == 1 {
		dir = bidi.RightToLeft
	}
	if base == 0 && leftToRight(text) {
		n := len(out)
		out = slices.Grow(out, len(text))[:n+len(text)]
		clear(out[n:])
		return out
	}
	start := 0
	for i := 0; i <= len(text); i++ {
		if i < len(text) && !isParagraphSeparator(text[i]) {
			continue
		}
		if i > start {
			runs := p.Segment(text[start:i], dir)
			n := len(out)
			for k := range runs.NumRuns() {
				r := runs.Run(k)
				for range r.End - r.Start {
					out = append(out, uint8(r.Level))
				}
			}
			if len(out)-n != i-start {
				// Cannot happen: the segment holds no paragraph separator.
				panic(fmt.Sprintf("internal/text: bidi returned %d levels for %d runes", len(out)-n, i-start))
			}
		}
		if i < len(text) {
			out = append(out, base)
		}
		start = i + 1
	}
	return out
}

// leftToRight reports text that is all at level 0 in a left-to-right
// paragraph, whatever its order: characters before the Hebrew block and
// the dashes, quotes and dots of General Punctuation. None of them has a
// right-to-left or Arabic-number class or is an explicit formatting
// character, and without those the numbers are at the level of the text
// (UAX #9, rule W7) and so are the neutrals (N1, N2).
func leftToRight(text []rune) bool {
	for _, r := range text {
		if r >= 0x590 && (r < 0x2010 || r > 0x2027) {
			return false
		}
	}
	return true
}

// The explicit formatting characters of UAX #9 (table 1).
const (
	bidiLRE = '‪'
	bidiRLE = '‫'
	bidiPDF = '‬'
	bidiLRO = '‭'
	bidiRLO = '‮'
	bidiLRI = '⁦'
	bidiRLI = '⁧'
	bidiFSI = '⁨'
	bidiPDI = '⁩'
)

// controls returns the bidi control codes that open and close the text of
// b, as CSS Writing Modes 3 injects them (section 2.4.2): open in order,
// close in order, and how many of each.
func (b *BidiSpan) controls() (open, close [2]rune, n int) {
	rtl := b.Direction == DirectionRTL
	pick := func(l, r rune) rune {
		if rtl {
			return r
		}
		return l
	}
	switch b.UnicodeBidi {
	case BidiEmbed:
		return [2]rune{pick(bidiLRE, bidiRLE)}, [2]rune{bidiPDF}, 1
	case BidiIsolate:
		return [2]rune{pick(bidiLRI, bidiRLI)}, [2]rune{bidiPDI}, 1
	case BidiOverride:
		return [2]rune{pick(bidiLRO, bidiRLO)}, [2]rune{bidiPDF}, 1
	case BidiIsolateOverride:
		return [2]rune{bidiFSI, pick(bidiLRO, bidiRLO)}, [2]rune{bidiPDF, bidiPDI}, 2
	case BidiPlaintext:
		return [2]rune{bidiFSI}, [2]rune{bidiPDI}, 1
	}
	return open, close, 0
}

// bidiInlines are the inlines with a unicode-bidi other than normal
// (Inline.UnicodeBidi), while NewLayout shapes: the control codes of each
// (spans, tree order), the nearest of them around each (parent, -1 for
// none) and the innermost of them that holds each rune of the processed
// text (rune, -1 for none).
type bidiInlines struct {
	spans  []BidiSpan
	parent []int32
	rune   []int32
}

// inlineBidi returns the inlines of p with a unicode-bidi other than
// normal, and which of them hold each rune of pt, the processed text, in
// tree order: a character by its source offset, an inline box by its
// index, and the placeholder of an empty inline (tags, see
// addPlaceholders) when that inline is the one or inside it. Offsets alone
// cannot tell a box or a placeholder at the edge of an inline from one
// next to it. Nil when p has none.
func inlineBidi(p *Paragraph, pt *procText, tags []int32) *bidiInlines {
	var idx []int // the inlines with a unicode-bidi, indices into p.Inlines
	for i := range p.Inlines {
		if p.Inlines[i].UnicodeBidi != BidiNormal {
			idx = append(idx, i)
		}
	}
	if len(idx) == 0 {
		return nil
	}
	b := &bidiInlines{spans: make([]BidiSpan, len(idx)), parent: make([]int32, len(idx)), rune: make([]int32, len(pt.runes))}
	ends := make([]int, len(idx)) // the end of each one's subtree in p.Inlines
	for k, i := range idx {
		in := &p.Inlines[i]
		b.spans[k] = BidiSpan{Start: in.Start, End: in.End, Direction: in.Direction, UnicodeBidi: in.UnicodeBidi}
		e := i + 1
		for e < len(p.Inlines) && p.Inlines[e].Depth > in.Depth {
			e++
		}
		ends[k] = e
		b.parent[k] = -1
		for j := k - 1; j >= 0; j-- {
			if i < ends[j] { // idx[j] < i: inside the subtree of idx[j]
				b.parent[k] = int32(j)
				break
			}
		}
	}
	nb := int32(len(p.Boxes))
	for r := range pt.runes {
		b.rune[r] = -1
		bi := pt.box[r]
		s := pt.src[r]
		if r == 0 {
			s = pt.first
		}
		// The innermost is the last one in tree order that holds the
		// rune. perf: a test per rune and inline with a unicode-bidi.
		for k := len(idx) - 1; k >= 0; k-- {
			in := &p.Inlines[idx[k]]
			var holds bool
			switch {
			case bi < 0:
				holds = int32(in.Start) <= s && s < int32(in.End)
			case bi < nb:
				holds = int32(in.BoxStart) <= bi && bi < int32(in.BoxEnd)
			default:
				e := int(tags[bi-nb])
				holds = idx[k] <= e && e < ends[k]
			}
			if holds {
				b.rune[r] = int32(k)
				break
			}
		}
	}
	return b
}

// bidiInput returns the input of the bidi algorithm for the processed text
// with bidi spans: its runes with the control codes of every span around
// the runes it holds (a rune belongs to the spans whose range holds the
// source offset of the character that produced it, and to the inlines of
// inl that hold it, inside those spans), closed before each paragraph
// separator and opened again after it, so that every bidi paragraph is
// balanced (CSS Writing Modes 3, section 2.4.2). idx maps each rune of the
// input to its rune in pt, or -1 for a control code: the text and its
// offsets are unchanged, only the levels see the codes. inl may be nil.
func bidiInput(pt *procText, spans []BidiSpan, inl *bidiInlines) ([]rune, []int32) {
	n := len(pt.runes)
	ns := len(spans)
	extra := 4 * ns
	if inl != nil {
		extra += 4 * len(inl.spans)
	}
	in := make([]rune, 0, n+extra)
	idx := make([]int32, 0, cap(in))
	emit := func(r rune, i int32) {
		in = append(in, r)
		idx = append(idx, i)
	}
	// A span is k < ns for spans[k], ns+k for inl.spans[k].
	span := func(k int32) *BidiSpan {
		if int(k) < ns {
			return &spans[k]
		}
		return &inl.spans[int(k)-ns]
	}
	// cur holds the spans whose codes are open, outermost first; closeTo
	// closes them down to the first k.
	var cur, next []int32
	closeTo := func(k int) {
		for len(cur) > k {
			_, cl, c := span(cur[len(cur)-1]).controls()
			for _, r := range cl[:c] {
				emit(r, -1)
			}
			cur = cur[:len(cur)-1]
		}
	}
	openAll := func(ks []int32) {
		for _, k := range ks {
			o, _, c := span(k).controls()
			for _, r := range o[:c] {
				emit(r, -1)
			}
			cur = append(cur, k)
		}
	}
	var open []int // the spans that hold the current rune, outermost first
	nextSpan := 0
	for i := range n {
		s := int(pt.src[i])
		if i == 0 {
			s = int(pt.first)
		}
		for len(open) > 0 && spans[open[len(open)-1]].End <= s {
			open = open[:len(open)-1]
		}
		for ; nextSpan < ns && spans[nextSpan].Start <= s; nextSpan++ {
			if spans[nextSpan].End > s && spans[nextSpan].UnicodeBidi != BidiNormal {
				open = append(open, nextSpan)
			}
		}
		next = next[:0]
		for _, k := range open {
			next = append(next, int32(k))
		}
		if inl != nil {
			m := len(next)
			for k := inl.rune[i]; k >= 0; k = inl.parent[k] {
				next = append(next, int32(ns)+k)
			}
			slices.Reverse(next[m:])
		}
		r := pt.runes[i]
		if isParagraphSeparator(r) {
			closeTo(0)
			emit(r, int32(i))
			openAll(next)
			continue
		}
		k := 0
		for k < len(cur) && k < len(next) && cur[k] == next[k] {
			k++
		}
		closeTo(k)
		openAll(next[k:])
		emit(r, int32(i))
	}
	closeTo(0)
	return in, idx
}

// dropControls returns the levels of the n runes of the text from the
// levels of the bidi input in that bidiInput made (idx), without those of its
// control codes. sep has, for each rune, one more than the lowest level of the
// isolate controls before it (0 without one; nil when there are none): rule L2
// orders two isolates with nothing between them apart, as what is around them.
func dropControls(in []rune, levels []uint8, idx []int32, n int) (out, sep []uint8) {
	out = make([]uint8, n)
	at := uint8(0)
	for k, i := range idx {
		if i < 0 {
			switch in[k] {
			case bidiLRI, bidiRLI, bidiFSI, bidiPDI:
				if at == 0 || levels[k]+1 < at {
					at = levels[k] + 1
				}
			}
			continue
		}
		out[i] = levels[k]
		if at != 0 {
			if sep == nil {
				sep = make([]uint8, n)
			}
			sep[i], at = at, 0
		}
	}
	return out, sep
}

// isParagraphSeparator reports the characters of bidi class B.
func isParagraphSeparator(r rune) bool {
	switch r {
	case '\n', '\r', 0x1C, 0x1D, 0x1E, 0x85, 0x2029:
		return true
	}
	return false
}

// firstStrongDirection implements rules P2 and P3 of UAX #9 for
// DirectionAuto: the level of the first character of bidi class L, R or AL,
// skipping isolated text; 0 when there is none. The classes are
// approximated from scripts and general categories: letters of
// right-to-left scripts (and RLM, ALM) are R or AL, other letters (and LRM)
// are L.
func firstStrongDirection(text []rune) uint8 {
	depth := 0
	for _, r := range text {
		switch {
		case r == 0x2066 || r == 0x2067 || r == 0x2068: // LRI, RLI, FSI
			depth++
			continue
		case r == 0x2069: // PDI
			if depth > 0 {
				depth--
			}
			continue
		case depth > 0:
			continue
		case isParagraphSeparator(r):
			continue
		}
		if d, ok := strongDirection(r); ok {
			return d
		}
	}
	return 0
}

// StrongDirection returns the direction of the first strong character of
// s that is not inside an isolate (UAX #9 rules P2 and P3, with the same
// approximation as DirectionAuto), and false when s has none. Core uses
// it for HTML's dir="auto", which looks at an element's text.
func StrongDirection(s string) (Direction, bool) {
	depth := 0
	for _, r := range s {
		switch {
		case r == 0x2066 || r == 0x2067 || r == 0x2068: // LRI, RLI, FSI
			depth++
			continue
		case r == 0x2069: // PDI
			if depth > 0 {
				depth--
			}
			continue
		case depth > 0:
			continue
		}
		if d, ok := strongDirection(r); ok {
			if d == 1 {
				return DirectionRTL, true
			}
			return DirectionLTR, true
		}
	}
	return DirectionLTR, false
}

// strongDirection returns 1 for characters of bidi class R or AL, 0 for L,
// and false for the others (approximated, see firstStrongDirection).
func strongDirection(r rune) (uint8, bool) {
	switch r {
	case 0x200E: // LRM
		return 0, true
	case 0x200F, 0x061C: // RLM, ALM
		return 1, true
	}
	if !unicode.IsLetter(r) {
		return 0, false
	}
	if isRTLLetter(r) {
		return 1, true
	}
	return 0, true
}

func isRTLLetter(r rune) bool {
	switch {
	case r >= 0x0590 && r <= 0x08FF, // Hebrew, Arabic, Syriac, Thaana, NKo, Samaritan, Mandaic, Arabic Extended
		r >= 0xFB1D && r <= 0xFDFF, // Hebrew and Arabic presentation forms A
		r >= 0xFE70 && r <= 0xFEFF, // Arabic presentation forms B
		r >= 0x10800 && r <= 0x10FFF, r >= 0x1E800 && r <= 0x1EFFF:
		return true
	}
	return false
}

// bidiWhitespace reports the characters that rule L1 resets to the
// paragraph level at the end of a line: white space (WS), segment and
// paragraph separators (S, B), boundary neutrals (BN, approximated by
// format and control characters) and explicit formatting characters.
func bidiWhitespace(r rune) bool {
	switch r {
	case ' ', '\t', '\n', 0x0B, 0x0C, '\r', 0x1C, 0x1D, 0x1E, 0x1F, 0x85,
		0x1680, 0x2028, 0x2029, 0x205F, 0x3000:
		return true
	}
	switch {
	case r >= 0x2000 && r <= 0x200A:
		return true
	case r == 0x00A0, r == 0x2007, r == 0x202F: // no-break spaces are CS, not WS
		return false
	case r == 0x200E || r == 0x200F || r == 0x061C: // marks are strong
		return false
	}
	return unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Cc, r)
}

// reorder implements rule L2 of UAX #9 on the items of one line: from the
// highest level down to the lowest odd level, every maximal sequence of
// items at that level or higher is reversed. levels[i] is the level of
// order[i]; both are permuted in place.
func reorder[T any](levels []uint8, order []T) {
	if len(levels) == 0 {
		return
	}
	hi, lowOdd := uint8(0), uint8(255)
	for _, l := range levels {
		hi = max(hi, l)
		if l%2 == 1 {
			lowOdd = min(lowOdd, l)
		}
	}
	if lowOdd == 255 {
		return // all even: nothing to reverse
	}
	for lvl := hi; lvl >= lowOdd; lvl-- {
		for i := 0; i < len(levels); {
			if levels[i] < lvl {
				i++
				continue
			}
			j := i
			for j < len(levels) && levels[j] >= lvl {
				j++
			}
			for a, b := i, j-1; a < b; a, b = a+1, b-1 {
				levels[a], levels[b] = levels[b], levels[a]
				order[a], order[b] = order[b], order[a]
			}
			i = j
		}
		if lvl == 0 {
			break
		}
	}
}
