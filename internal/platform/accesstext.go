package platform

import (
	"math"
	"slices"
	"sort"
	"sync"
)

// AccessTextLayout is where the text of a node is: its visual lines, soft
// wraps included, and the box of each character (contract v23, ADR-376).
// It is computed when it is first asked for, on the goroutine that asks,
// and does not change: any goroutine may use it, for as long as it likes,
// while the app goes on (it does not wait for the UI thread). Offsets are
// code points of the node's Text (an [AccessText]) or Value (a field), as
// in AccessNode.Selection; boxes are in logical px of the window, as
// AccessNode.Bounds, not clipped by what scrolls. A nil layout has no
// lines.
//
// A paragraph with inline elements has several text nodes: a line that goes
// on from one to the next has a part in each, the later one Continued. A
// bridge that gives the AT the text of the paragraph joins them.
//
//   - AT-SPI's Text: GetStringAtOffset and GetTextAtOffset by line (LineAt),
//     GetCharacterExtents (CharAt), GetRangeExtents (RangeRects),
//     GetOffsetAtPoint (OffsetAt).
//   - UIA's TextRange: Move and ExpandToEnclosingUnit by TextUnit_Line
//     (LineAt), GetBoundingRectangles (RangeRects), RangeFromPoint
//     (OffsetAt), the caret of ITextProvider2 (CharAt).
//   - NSAccessibility: accessibilityLineForIndex, RangeForLine and
//     InsertionPointLineNumber (LineAt, Lines), FrameForRange (the union of
//     RangeRects), RangeForPosition (OffsetAt).
type AccessTextLayout struct {
	src   AccessTextSource
	once  sync.Once
	lines []AccessLine
}

// AccessTextSource computes an AccessTextLayout, on any goroutine: it reads
// nothing that may change. Lines is called once, before Chars.
type AccessTextSource interface {
	// Lines returns the lines of the text, at least one: they cover it in
	// order without gaps.
	Lines() []AccessLine
	// Chars returns the characters of line i, which cover it likewise.
	Chars(i int) []AccessChar
	// Same reports whether o surely gives the same lines and characters,
	// without computing them.
	Same(o AccessTextSource) bool
}

// AccessLine is a visual line of a text.
type AccessLine struct {
	// Start and End are code points. White space at a soft wrap, the
	// newline and text that an ellipsis or a clamp hides are at the end of
	// their line; the newline that ends a field's text has an empty line
	// after it.
	Start, End int
	// Continued reports that the line has content of the paragraph before
	// this node's: it goes on from the node before.
	Continued bool
	// Rect is the box around its characters, as high as the line.
	Rect Rect
}

// AccessChar is a character as the user sees it (a grapheme cluster) and
// its box, which has no width when the character does not show.
type AccessChar struct {
	Start, End int
	Rect       Rect
}

// NewAccessTextLayout returns the layout that src computes.
func NewAccessTextLayout(src AccessTextSource) *AccessTextLayout {
	return &AccessTextLayout{src: src}
}

// Lines returns the lines, in order. The slice must not be modified.
func (l *AccessTextLayout) Lines() []AccessLine {
	if l == nil {
		return nil
	}
	l.once.Do(func() { l.lines = l.src.Lines() })
	return l.lines
}

// Chars returns the characters of line i, computed again by each call; nil
// for a line there is not.
func (l *AccessTextLayout) Chars(i int) []AccessChar {
	if i < 0 || i >= len(l.Lines()) {
		return nil
	}
	return l.src.Chars(i)
}

// LineAt returns the line of the character at offset (that at the end of
// the text: the last one), -1 without lines. The caret at a soft wrap is on
// the later line.
func (l *AccessTextLayout) LineAt(offset int) int {
	lines := l.Lines()
	return min(sort.Search(len(lines), func(i int) bool { return lines[i].End > offset }), len(lines)-1)
}

// CharAt returns the character at offset; at the end of the text, or on an
// empty line, one without characters nor width where the caret goes. ok is
// false without lines.
func (l *AccessTextLayout) CharAt(offset int) (c AccessChar, ok bool) {
	i := l.LineAt(offset)
	if i < 0 {
		return AccessChar{}, false
	}
	chars := l.Chars(i)
	for _, c := range chars {
		if offset < c.End {
			return c, true
		}
	}
	ln := l.lines[i]
	c = AccessChar{Start: ln.End, End: ln.End, Rect: ln.Rect}
	if n := len(chars); n > 0 {
		c.Rect = chars[n-1].Rect
		// Past the last character, in the direction the text runs.
		if n < 2 || chars[n-2].Rect.X <= c.Rect.X {
			c.Rect.X += c.Rect.W
		}
	}
	c.Rect.W = 0
	return c, true
}

// RangeRects returns the boxes of the characters from start to end: one for
// each run of them side by side on a line (several on a line that mixes
// directions). It is empty when none shows.
func (l *AccessTextLayout) RangeRects(start, end int) []Rect {
	var out []Rect
	for i, ln := range l.Lines() {
		if ln.End <= start || ln.Start >= end {
			continue
		}
		first := len(out)
		for _, c := range l.Chars(i) {
			if c.End <= start || c.Start >= end || c.Rect.W <= 0 {
				continue
			}
			if n := len(out); n > first {
				if r := &out[n-1]; r.Y == c.Rect.Y && r.H == c.Rect.H && besides(*r, c.Rect) {
					x := min(r.X, c.Rect.X)
					r.W, r.X = max(r.X+r.W, c.Rect.X+c.Rect.W)-x, x
					continue
				}
			}
			out = append(out, c.Rect)
		}
	}
	return out
}

// besides reports whether the boxes a and b touch on the x axis.
func besides(a, b Rect) bool {
	const eps = 0.05
	return b.X <= a.X+a.W+eps && a.X <= b.X+b.W+eps
}

// OffsetAt returns the offset of the character at (x, y), of the nearest
// one when none is there, -1 without lines.
func (l *AccessTextLayout) OffsetAt(x, y float32) int {
	best, at := math.Inf(1), -1
	for i, ln := range l.Lines() {
		if d := distance(ln.Rect, x, y); d < best {
			best, at = d, i
		}
	}
	if at < 0 {
		return -1
	}
	off := l.lines[at].Start
	best = math.Inf(1)
	for _, c := range l.Chars(at) {
		if d := distance(c.Rect, x, y); d < best {
			best, off = d, c.Start
		}
	}
	return off
}

// distance returns the squared distance from (x, y) to r.
func distance(r Rect, x, y float32) float64 {
	dx := max(float64(r.X)-float64(x), 0, float64(x)-float64(r.X+r.W))
	dy := max(float64(r.Y)-float64(y), 0, float64(y)-float64(r.Y+r.H))
	return dx*dx + dy*dy
}

// Equal reports whether l and o have the same lines and characters. It
// computes them when their sources cannot tell.
func (l *AccessTextLayout) Equal(o *AccessTextLayout) bool {
	if l == o {
		return true
	}
	if l == nil || o == nil {
		return false
	}
	if l.src.Same(o.src) {
		return true
	}
	if !slices.Equal(l.Lines(), o.Lines()) {
		return false
	}
	for i := range l.lines {
		if !slices.Equal(l.src.Chars(i), o.src.Chars(i)) {
			return false
		}
	}
	return true
}

// FixedAccessText returns the layout with these lines, and the characters
// of each: what came over the wire (package remote), or a bridge's test.
func FixedAccessText(lines []AccessLine, chars [][]AccessChar) *AccessTextLayout {
	return NewAccessTextLayout(&fixedText{lines, chars})
}

type fixedText struct {
	lines []AccessLine
	chars [][]AccessChar
}

func (f *fixedText) Lines() []AccessLine          { return f.lines }
func (f *fixedText) Chars(i int) []AccessChar     { return f.chars[i] }
func (f *fixedText) Same(o AccessTextSource) bool { return f == o }
