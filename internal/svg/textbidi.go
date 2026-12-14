package svg

import (
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/text"
)

// unicode-bidi (ADR-332). usvg ignores it; Tela follows Chromium, whose
// SVG text is a CSS inline formatting context: an element inside the text
// brackets its characters with the bidi control codes of CSS Writing Modes
// 3 (section 2.4.2) for its value and direction, the text element (the
// block container) applies bidi-override and isolate-override to all of
// its content, and its plaintext takes the paragraph direction from the
// first strong character. Package text adds the codes to the bidi input
// only (text.BidiSpan). Each chunk is shaped as one paragraph, so an
// element that spans chunks brackets its part of each.

// bidiRange is an element with its unicode-bidi and direction (span) and
// the characters it holds, [start, end) among those laid out.
type bidiRange struct {
	start, end int
	span       text.BidiSpan
}

// unicodeBidi maps the values of unicode-bidi.
var unicodeBidi = map[string]text.UnicodeBidi{
	"normal": text.BidiNormal, "embed": text.BidiEmbed, "isolate": text.BidiIsolate,
	"bidi-override": text.BidiOverride, "isolate-override": text.BidiIsolateOverride, "plaintext": text.BidiPlaintext,
}

// bidiOf returns the unicode-bidi of t (not inherited) and its direction
// (inherited).
func bidiOf(t *telem) bidiRange {
	var r bidiRange
	if v, ok := t.anc.own(tUnicodeBidi); ok {
		r.span.UnicodeBidi = unicodeBidi[v]
	}
	if v, _, ok := t.anc.find(tDirection); ok && v == "rtl" {
		r.span.Direction = text.DirectionRTL
	}
	return r
}

// chunkBidi returns the bidi spans of chunk ch of d (byte offsets of its
// text) and its paragraph direction, dir unless the text element's
// unicode-bidi is plaintext (auto).
func chunkBidi(d *textDesc, ch *chunk, dir text.Direction) ([]text.BidiSpan, text.Direction) {
	var out []text.BidiSpan
	switch d.root.span.UnicodeBidi {
	case text.BidiOverride, text.BidiIsolateOverride:
		out = append(out, text.BidiSpan{End: len(ch.text), Direction: d.root.span.Direction, UnicodeBidi: text.BidiOverride})
	case text.BidiPlaintext:
		dir = text.DirectionAuto
	}
	if len(d.bidi) == 0 {
		return out, dir
	}
	n := utf8.RuneCountInString(ch.text)
	e0, e1 := ch.laid0, ch.laid0+n
	var offs []int // the byte offset of each character of the chunk, and the end
	for _, r := range d.bidi {
		a, b := max(r.start, e0), min(r.end, e1)
		if a >= b {
			continue
		}
		if offs == nil {
			offs = make([]int, 0, n+1)
			for i := range ch.text {
				offs = append(offs, i)
			}
			offs = append(offs, len(ch.text))
		}
		sp := r.span
		sp.Start, sp.End = offs[a-e0], offs[b-e0]
		out = append(out, sp)
	}
	return out, dir
}
