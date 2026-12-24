//go:build linux

package atspi

import (
	"slices"
	"unicode"

	"github.com/kuronosu/tela/internal/platform"
)

// Text granularities of the Text interface, over a node's text as code
// points (AT-SPI offsets count characters):
//
//   - The words are those of UAX #29 (platform.AccessWords). A word segment
//     runs from a word's start to the next word's start (trailing spaces and
//     punctuation included), the "word start" boundary; "word end" runs from
//     one word's end to the next's.
//   - A sentence ends after ., ! or ? (and the closing quotes or brackets
//     after it) followed by white space, and at a line break. Sentence
//     start segments run from the first character after that white space;
//     end segments from the terminator's end.
//   - A line is one on the screen, soft wraps included, when the tree has
//     the layout of the text (textlayout.go), else a paragraph.
//   - A paragraph is what runs up to and including a line feed.

// AtspiTextGranularity values (GetStringAtOffset).
const (
	granChar      = 0
	granWord      = 1
	granSentence  = 2
	granLine      = 3
	granParagraph = 4
)

// AtspiTextBoundaryType values (GetTextAtOffset and its neighbors).
const (
	boundaryChar          = 0
	boundaryWordStart     = 1
	boundaryWordEnd       = 2
	boundarySentenceStart = 3
	boundarySentenceEnd   = 4
	boundaryLineStart     = 5
	boundaryLineEnd       = 6
)

// boundaries returns the sorted offsets that delimit text's segments of
// boundary type typ (one of the boundary constants), 0 and len(text)
// included.
func boundaries(text []rune, typ uint32) []int {
	n := len(text)
	b := []int{0}
	switch typ {
	case boundaryChar:
		for i := 1; i < n; i++ {
			b = append(b, i)
		}
	case boundaryWordStart, boundaryWordEnd:
		for _, w := range platform.AccessWords(text) {
			switch {
			case !w.Word:
			case typ == boundaryWordStart:
				b = append(b, w.Start)
			default:
				b = append(b, w.End)
			}
		}
	case boundarySentenceStart, boundarySentenceEnd:
		for i := 0; i < n; i++ {
			end := sentenceEnd(text, i)
			if end < 0 {
				continue
			}
			if typ == boundarySentenceEnd {
				b = append(b, end)
				continue
			}
			j := end
			for j < n && unicode.IsSpace(text[j]) {
				j++
			}
			b = append(b, j)
			i = j - 1
		}
	case boundaryLineStart:
		for i := 1; i < n; i++ {
			if text[i-1] == '\n' {
				b = append(b, i)
			}
		}
	case boundaryLineEnd:
		for i := 0; i < n; i++ {
			if text[i] == '\n' {
				b = append(b, i)
			}
		}
	}
	b = append(b, n)
	slices.Sort(b)
	return slices.Compact(b)
}

// sentenceEnd returns the offset after the sentence that ends at text[i]
// (a terminator followed by closing punctuation and white space, or a
// line feed), or -1 when no sentence ends there.
func sentenceEnd(text []rune, i int) int {
	switch text[i] {
	case '\n':
		return i
	case '.', '!', '?', '…':
	default:
		return -1
	}
	j := i + 1
	for j < len(text) && closing(text[j]) {
		j++
	}
	if j < len(text) && !unicode.IsSpace(text[j]) {
		return -1 // "3.14", "e.g.x": not an end
	}
	return j
}

func closing(r rune) bool {
	switch r {
	case '"', '\'', ')', ']', '}', '”', '’', '»':
		return true
	}
	return false
}

// segment returns the segment of text of boundary type typ around offset
// (which = 0), the one before it (-1) or the one after it (1), as
// [start, end) offsets. Outside the text it returns an empty segment at
// the nearest end. An offset at the end of the text is in the last
// segment.
func segment(text []rune, offset int, typ uint32, which int) (start, end int) {
	if typ == boundaryWordStart || typ == boundaryWordEnd {
		return segmentOf(wordBoundaries(text, offset, typ), len(text), offset, which)
	}
	return segmentOf(boundaries(text, typ), len(text), offset, which)
}

// wordBoundaries returns the word boundaries of type typ that segment needs
// at offset, with 0 and len(text): two on each side. Finding words is slow
// in a long text, and none goes over a line break: it looks at the
// paragraphs around the offset alone.
func wordBoundaries(text []rune, offset int, typ uint32) []int {
	n := len(text)
	offset = min(max(offset, 0), max(n-1, 0))
	lo, hi := offset, offset
	for step := 1; ; step *= 4 {
		// Another paragraph on each side at least, a few more each time.
		for want := lo - step; lo > 0 && (lo > want || text[lo-1] != '\n'); {
			lo--
		}
		for want := hi + step; hi < n && (hi < want || text[hi-1] != '\n'); {
			hi++
		}
		var b []int
		before, after := 0, 0
		for _, o := range boundaries(text[lo:hi], typ) {
			if o += lo; o == lo || o == hi {
				continue // the edges of what it looked at, which may be no boundaries
			}
			b = append(b, o)
			if o <= offset {
				before++
			} else {
				after++
			}
		}
		if (before >= 2 || lo == 0) && (after >= 2 || hi == n) {
			return slices.Compact(append(append([]int{0}, b...), n))
		}
	}
}

// segmentOf is segment with the boundaries b of a text of n characters.
func segmentOf(b []int, n, offset, which int) (start, end int) {
	if n == 0 {
		return 0, 0
	}
	offset = min(max(offset, 0), n)
	if offset == n {
		offset = n - 1
	}
	// b[i] <= offset < b[i+1]
	i, found := slices.BinarySearch(b, offset)
	if !found {
		i--
	}
	i += which
	if i < 0 {
		return 0, 0
	}
	if i+1 >= len(b) {
		return n, n
	}
	return b[i], b[i+1]
}

// stringAt implements GetStringAtOffset: the segment of granularity gran
// around offset.
func stringAt(text []rune, offset int, gran uint32) (start, end int) {
	switch gran {
	case granChar:
		return segment(text, offset, boundaryChar, 0)
	case granWord:
		return segment(text, offset, boundaryWordStart, 0)
	case granSentence:
		return segment(text, offset, boundarySentenceStart, 0)
	case granLine, granParagraph:
		return segment(text, offset, boundaryLineStart, 0)
	}
	return 0, 0
}

// clampRange returns [start, end) inside text, end -1 meaning the end.
func clampRange(text []rune, start, end int) (int, int) {
	n := len(text)
	if end < 0 || end > n {
		end = n
	}
	start = min(max(start, 0), n)
	if end < start {
		start, end = end, start
	}
	return start, end
}
