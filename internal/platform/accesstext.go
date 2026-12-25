package platform

import (
	"image/color"
	"slices"
	"sort"
	"sync"
	"unicode/utf8"
)

// AccessTextLayout is where the text of a node is: its visual lines, soft
// wraps included, and the box of each character (contract v23, ADR-376).
// It is computed when it is first asked for, on the goroutine that asks,
// and does not change: any goroutine may use it, for as long as it likes,
// while the app goes on (it does not wait for the UI thread). Offsets are
// code points of the node's Text (an [AccessText]) or Value (a field), as
// in AccessNode.Selection; boxes are in logical px, where AccessNode.Bounds
// is, not clipped by what scrolls: [AccessTree.Layout] has them in the window.
// A nil layout has no lines.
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
	text *accessTextLines
	at   Point // what the boxes of text are moved by
}

// accessTextLines holds the lines of a text, computed once for its layout
// and those made of it with Moved.
type accessTextLines struct {
	src   AccessTextSource
	once  sync.Once
	lines []AccessLine
}

func (t *accessTextLines) get() []AccessLine {
	t.once.Do(func() { t.lines = t.src.Lines() })
	return t.lines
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
	return &AccessTextLayout{text: &accessTextLines{src: src}}
}

// Moved returns the layout with every box moved by d. It shares the lines
// with l, which stays as it is.
func (l *AccessTextLayout) Moved(d Point) *AccessTextLayout {
	if l == nil || d == (Point{}) {
		return l
	}
	return &AccessTextLayout{text: l.text, at: l.at.add(d)}
}

// Lines returns the lines, in order. The slice must not be modified.
func (l *AccessTextLayout) Lines() []AccessLine {
	lines := l.own()
	if len(lines) == 0 || l.at == (Point{}) {
		return lines
	}
	lines = slices.Clone(lines)
	for i := range lines {
		lines[i].Rect = lines[i].Rect.moved(l.at)
	}
	return lines
}

// own returns the lines with the boxes that the source gave them.
func (l *AccessTextLayout) own() []AccessLine {
	if l == nil {
		return nil
	}
	return l.text.get()
}

// Chars returns the characters of line i, computed again by each call; nil
// for a line there is not.
func (l *AccessTextLayout) Chars(i int) []AccessChar {
	if i < 0 || i >= len(l.own()) {
		return nil
	}
	chars := l.text.src.Chars(i)
	if l.at == (Point{}) {
		return chars
	}
	chars = slices.Clone(chars)
	for j := range chars {
		chars[j].Rect = chars[j].Rect.moved(l.at)
	}
	return chars
}

// LineAt returns the line of the character at offset (that at the end of
// the text: the last one), -1 without lines. The caret at a soft wrap is on
// the later line.
func (l *AccessTextLayout) LineAt(offset int) int {
	lines := l.own()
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
	ln := l.own()[i]
	c = AccessChar{Start: ln.End, End: ln.End, Rect: ln.Rect.moved(l.at)}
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
	for i, ln := range l.own() {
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

// OffsetAt returns the offset of the character at (x, y), -1 without lines.
// When none is there it is that of the nearest one on the line at that
// height, or on the nearest line.
func (l *AccessTextLayout) OffsetAt(x, y float32) int {
	at, lines := -1, l.own()
	var dx, dy float32
	for i, ln := range lines {
		r := ln.Rect.moved(l.at)
		h, v := outside(x, r.X, r.W), outside(y, r.Y, r.H)
		if at < 0 || v < dy || v == dy && h < dx {
			at, dx, dy = i, h, v
		}
	}
	if at < 0 {
		return -1
	}
	off := lines[at].Start
	for i, c := range l.Chars(at) {
		if h := outside(x, c.Rect.X, c.Rect.W); i == 0 || h < dx {
			off, dx = c.Start, h
		}
	}
	return off
}

// outside returns how far v is from the span of size from from.
func outside(v, from, size float32) float32 {
	return max(from-v, v-(from+size), 0)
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
	if l.at == o.at && l.text.src.Same(o.text.src) {
		return true
	}
	if !slices.Equal(l.Lines(), o.Lines()) {
		return false
	}
	for i := range l.own() {
		if !slices.Equal(l.Chars(i), o.Chars(i)) {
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

// AccessTextStyle is how the text of a node is written (contract v23,
// ADR-376): one node's text has one style, so the nodes of a paragraph are
// its runs of attributes. In an element with a transition it is the style
// at its end.
// It never changes: any goroutine may read it.
//
//   - AT-SPI's Text.GetAttributes and GetAttributeRun: family-name, size
//     (in points: Size*0.75), weight, style, underline and strikethrough,
//     fg-color, bg-color, with the node's language.
//   - UIA's TextRange.GetAttributeValue: FontName, FontSize (points),
//     FontWeight, IsItalic, UnderlineStyle, StrikethroughStyle,
//     ForegroundColor, BackgroundColor (COLORREF), and TextUnit_Format, a
//     run of equal styles.
//   - NSAccessibility's accessibilityAttributedString(for:): AXFont (a
//     dictionary: AXFontName, which is required, AXFontFamily, AXFontSize in
//     points, which are logical pixels, and the traits AXFontBold and
//     AXFontItalic, which have no constant), AXUnderline, AXStrikethrough,
//     AXForegroundColor and AXBackgroundColor (CGColorRef, not NSColor).
type AccessTextStyle struct {
	// Family is the family of the first font the text uses, not a CSS
	// generic; a character it lacks shows in another.
	Family string
	// Size is the font size in logical pixels, Weight the CSS weight
	// (400 is regular, 700 bold).
	Size                             float32
	Weight                           int
	Italic, Underline, Strikethrough bool
	// Color is the text's; Background the color behind it, that of the
	// elements around it drawn over each other, its alpha under 255 when
	// none of them is opaque (images and gradients do not count).
	Color, Background color.NRGBA
}

// AccessTextPosition is a place in the text of a node: the code point
// Offset of the text node Node's Text.
type AccessTextPosition struct {
	Node   AccessID
	Offset int
}

// AccessTextRange is the text the user selected in static text, across
// nodes: from Anchor, where the selection started, to Focus, which may come
// first. The zero value is no selection. (A field has its own, in
// AccessNode.Selection.)
type AccessTextRange struct {
	Anchor, Focus AccessTextPosition
}

// Selection returns the selection of static text (AccessUpdate.Selection).
func (t *AccessTree) Selection() AccessTextRange {
	if t == nil {
		return AccessTextRange{}
	}
	return t.sel
}

// SelectedRange returns the code points of the text node id that are in
// Selection, and whether any is.
//
//   - AT-SPI's Text.GetNSelections and GetSelection of the paragraph that
//     joins the nodes; the event text-selection-changed.
//   - UIA's ITextProvider.GetSelection of the document; the event
//     Text_TextSelectionChanged.
//   - NSAccessibility's accessibilitySelectedText and SelectedTextRange;
//     the notification AXSelectedTextChanged.
func (t *AccessTree) SelectedRange(id AccessID) (start, end int, ok bool) {
	n, in := t.Node(id)
	if !in || n.Kind != AccessText {
		return 0, 0, false
	}
	a, b := t.sel.Anchor, t.sel.Focus
	if _, in := t.Node(a.Node); !in {
		return 0, 0, false
	}
	if _, in := t.Node(b.Node); !in {
		return 0, 0, false
	}
	if a.Node == b.Node && a.Offset > b.Offset || t.before(b.Node, a.Node) {
		a, b = b, a
	}
	end = utf8.RuneCountInString(n.Text)
	switch {
	case id != a.Node && !t.before(a.Node, id), id != b.Node && !t.before(id, b.Node):
		return 0, 0, false
	}
	if id == a.Node {
		start = min(a.Offset, end)
	}
	if id == b.Node {
		end = min(b.Offset, end)
	}
	return start, end, start < end
}

// before reports whether node a comes before node b in tree order; a node
// comes before those inside it.
func (t *AccessTree) before(a, b AccessID) bool {
	pa, pb := t.path(a), t.path(b)
	for i := 0; i < len(pa) && i < len(pb); i++ {
		if pa[i] == pb[i] {
			continue
		}
		if i == 0 {
			return false
		}
		p, _ := t.Node(pa[i-1])
		for _, c := range p.Children {
			if c == pa[i] || c == pb[i] {
				return c == pa[i]
			}
		}
	}
	return len(pa) < len(pb)
}

// path returns the nodes from the root to id.
func (t *AccessTree) path(id AccessID) []AccessID {
	var out []AccessID
	for id != 0 {
		out = append(out, id)
		id, _ = t.Parent(id)
	}
	slices.Reverse(out)
	return out
}
