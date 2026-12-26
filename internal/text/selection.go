package text

import (
	"strings"
	"unicode"

	"github.com/kuronosu/tela/internal/gfx"
)

// This file holds selections: ordering of cursors, selection rectangles,
// the selected text, and word, line and paragraph selections from a point
// (double and triple clicks) with drag extension by the same unit, after
// Parley's editing/selection.rs (no code was copied).

// selUnit is the unit a selection was made with, kept for drag extension.
type selUnit uint8

const (
	unitGrapheme selUnit = iota
	unitWord
	unitLine
	unitParagraph
)

// Selection is a range of text between two cursors: the anchor, where the
// selection started, and the focus, which moves (shift+arrow, drag). When
// they are equal the selection is collapsed to a caret. A Selection also
// remembers the horizontal position that vertical movement keeps (the
// "goal column", in px) and, for selections made by word, line or
// paragraph, that unit, for ExtendSelection.
//
// The zero value is a caret at the start of the text.
type Selection struct {
	Anchor, Focus Cursor

	goalX              float32
	hasGoal            bool
	unit               selUnit
	unitStart, unitEnd Cursor // the unit first selected, for unit drags
}

// NewSelection returns the selection from anchor to focus.
func NewSelection(anchor, focus Cursor) Selection {
	return Selection{Anchor: anchor, Focus: focus}
}

// CaretSelection returns the selection collapsed at c.
func CaretSelection(c Cursor) Selection { return Selection{Anchor: c, Focus: c} }

// IsCollapsed reports whether the selection is a caret (anchor and focus
// are the same cursor).
func (s Selection) IsCollapsed() bool { return s.Anchor == s.Focus }

// TextRange returns the selected bytes of the source text: from the
// smaller offset of anchor and focus to the larger one. Selections that
// Layout methods return hold snapped cursors; for others, SelectedText
// snaps first. The range can be empty for a selection that is not
// collapsed: one that holds only inline boxes (from before them to after
// them), or the two carets of a soft wrap or a bidi boundary.
func (s Selection) TextRange() (start, end int) {
	a, b := s.Anchor.Offset, s.Focus.Offset
	if a > b {
		a, b = b, a
	}
	return a, b
}

// GoalX returns the horizontal position that vertical movement keeps, and
// whether there is one (only after MoveUp, MoveDown and MovePage).
func (s Selection) GoalX() (float32, bool) { return s.goalX, s.hasGoal }

// before reports whether cursor a comes before b in logical order: by
// offset, then Upstream (before the inline boxes at the offset, or the end
// of a line) before Downstream.
func before(a, b Cursor) bool {
	if a.Offset != b.Offset {
		return a.Offset < b.Offset
	}
	return a.Affinity == Upstream && b.Affinity == Downstream
}

// ordered returns the snapped ends of s, the logically first one first.
func (l *Layout) ordered(s Selection) (start, end Cursor) {
	a, f := l.SnapCursor(s.Anchor), l.SnapCursor(s.Focus)
	if before(f, a) {
		return f, a
	}
	return a, f
}

// SelectedText returns the source text of the selection (TextRange of its
// snapped cursors).
func (l *Layout) SelectedText(s Selection) string {
	a, b := l.ordered(s)
	return l.src[a.Offset:b.Offset]
}

// RenderedText returns the text of the selection as it is laid out, for
// copying static text (Chromium's TextIterator, ADR-271): the characters
// after white-space processing (collapsed spaces once, the spaces removed
// at the start and end of lines and of the text left out, preserved
// newlines and tabs kept) and text-transform, without the inline boxes. A
// soft wrap adds nothing; text hidden by an ellipsis or line-clamp is
// included, as Chromium copies it.
func (l *Layout) RenderedText(s Selection) string { return l.RenderedParts(s, nil) }

// RenderedParts is RenderedText without the characters that part leaves out
// (nil leaves out none).
func (l *Layout) RenderedParts(s Selection, part PartFunc) string {
	var sb strings.Builder
	l.RenderedRunes(s, func(off int, r rune) {
		if part == nil || part(off) >= 0 {
			sb.WriteRune(r)
		}
	})
	return sb.String()
}

// RenderedRunes calls f with each character of RenderedText and its offset in
// the source text.
func (l *Layout) RenderedRunes(s Selection, f func(off int, r rune)) {
	a, b := l.ordered(s)
	if a.Offset >= b.Offset {
		return
	}
	for ci := range l.clusters {
		c := &l.clusters[ci]
		if c.flags&cfBox != 0 {
			continue
		}
		cs, ce := l.clusterRange(int32(ci))
		if ce <= a.Offset || cs >= b.Offset {
			continue
		}
		if l.removedSpace(int32(ci)) {
			// A collapsible space removed at the end of a line: it stands
			// for the space between two words at a soft wrap, nothing
			// before a forced break or at the end of the text.
			if ln := &l.lines[l.cline[ci]]; ln.reason != BreakSoft && ln.reason != BreakEmergency {
				continue
			}
		}
		for r := c.r0; r < c.r1; r++ {
			// The runes whose source characters are in the selection (a
			// ligature or grapheme cluster cut by the selection keeps its
			// selected characters).
			off := int(l.text.src[r])
			if r == 0 {
				off = int(l.text.first)
			}
			if off >= a.Offset && off < b.Offset {
				f(off, l.text.runes[r])
			}
		}
	}
}

// SelectionRects appends the rectangles that highlight the selection to
// dst and returns it: one rectangle per run of visually adjacent selected
// content on a line, lines from top to bottom and rectangles left to right
// within a line, each as tall as its line box. Bidi text splits a logical
// range into several rectangles. Parts of ligatures are selected by
// grapheme cluster (the advance is split evenly). An inline box is
// selected when the selection covers it (see Affinity). The ellipsis is
// highlighted when the selection holds any of the text it hides.
//
// When the selection goes on past the end of a line (to a later line),
// the line's highlight is extended by the width of a space at its end edge
// (after the content and hanging white space: on the right in a
// left-to-right paragraph, on the left in a right-to-left one), for soft
// wraps and forced breaks alike. This is how Chromium paints selected line
// breaks; the last line of the paragraph is never extended. The rectangles
// do not overlap.
func (l *Layout) SelectionRects(s Selection, dst []gfx.Rect) []gfx.Rect {
	var buf [16]LineRect
	for _, r := range l.selectionRectsIn(s, highlight{layer: AllLayers}, buf[:0]) {
		dst = append(dst, r.Rect)
	}
	return dst
}

// PartFunc splits the text of a paragraph into the parts that a selection
// treats alike (the text of one inline element): it returns the part of the
// character at source offset off, negative for one that the selection leaves
// out (user-select: none).
type PartFunc func(off int) int

// LineRect is a rectangle of the content of line Line of a layout, of part
// Part of its text (0 without a PartFunc).
type LineRect struct {
	gfx.Rect
	Line, Part int
}

// AllLayers is the paint layer of HighlightLineRects that takes the
// clusters of every layer.
const AllLayers = -2

// HighlightLineRects is SelectionRects for the part of a selection that spans
// several paragraphs (static text, ADR-271), as Chromium highlights each text
// fragment:
//
//   - The inline boxes are left out, since the content of an atomic inline is
//     highlighted by its own paragraph.
//   - A rectangle covers the line box and the content area of its text (the
//     ascent and descent of its font), which reaches out of the line box when
//     the line height is small or an inline offset moves it (offset.go).
//   - A selected line break extends the text that ends the line, so a line
//     that ends in an inline box shows none. When more reports that the
//     selection goes on past the end of this text (into a later paragraph),
//     that of its last selected line shows too, also when nothing before it on
//     that line is selected.
//   - part (nil for one part, 0) says which text is left out, and gives each
//     part rectangles of its own.
//
// Only the clusters of paint layer layer count: AllLayers for all of them;
// else -1 for those outside every positioned inline, k for those whose
// innermost positioned inline is k (InlineLayer), for a paragraph that paints
// its positioned inlines in layers of their own (PaintLineLayer). The
// ellipsis is in layer -1.
func (l *Layout) HighlightLineRects(s Selection, more bool, layer int, part PartFunc, dst []LineRect) []LineRect {
	h := highlight{more: more, layer: int32(max(layer, AllLayers)), part: part, static: true}
	return l.selectionRectsIn(s, h, dst)
}

// highlight is what selectionRectsIn returns the rectangles of.
type highlight struct {
	// static selects the rules of HighlightLineRects over those of
	// SelectionRects.
	static bool
	more   bool
	// noBreaks leaves the line breaks out.
	noBreaks bool
	layer    int32
	part     PartFunc
}

// partAt returns the part of the character at source offset off.
func (h *highlight) partAt(off int) int {
	if h.part == nil {
		return 0
	}
	return h.part(off)
}

// span is a rectangle of a line before its neighbors are joined to it.
type span struct {
	x0, x1, y0, y1 float32
	part           int
}

// selectionRectsIn appends the rectangles of selection s that h asks for to
// dst.
func (l *Layout) selectionRectsIn(s Selection, h highlight, dst []LineRect) []LineRect {
	a, b := l.ordered(s)
	if h.more && len(l.lines) > 0 {
		// Past the end of the text: the end is the end of the text.
		b = l.docEnd()
		if before(b, a) {
			a = b
		}
	}
	if a == b && !h.more || len(l.lines) == 0 {
		return dst
	}
	pa := l.snap(a.Offset)
	pb := l.snap(b.Offset)
	la := l.caretFor(pa, a.Affinity).line
	lb := l.caretFor(pb, b.Affinity).line
	if la > lb {
		la, lb = lb, la
	}
	var buf [lineElemsBuf]velem
	var spans [16]span
	for li := la; li <= lb; li++ {
		ln := &l.lines[li]
		elems := l.lineElems(int(li), buf[:0])
		iv := spans[:0]
		add := func(x0, x1 float32, at span) {
			if !(x1 > x0) || at.part < 0 {
				return
			}
			at.x0, at.x1 = x0, x1
			if n := len(iv); n > 0 && x0 <= iv[n-1].x1+stopEpsilon {
				if p := &iv[n-1]; p.y0 == at.y0 && p.y1 == at.y1 && p.part == at.part {
					p.x1 = max(p.x1, x1)
					return
				}
			}
			iv = append(iv, at)
		}
		// When the selection goes on past this line, its break is
		// highlighted at the end edge.
		brk := lineBreak{}
		if !h.noBreaks && (li < lb && a.Offset < b.Offset || h.more && li == lb) {
			brk = l.lineBreakAt(int(li), elems, &h)
		}
		if l.base == 1 {
			add(brk.x0, brk.x1, brk.at)
		}
		for i := range elems {
			el := &elems[i]
			switch {
			case el.ci == ciEllipsis:
				if h.layer < 0 && l.selectsHidden(int(li), a, b, &h) {
					add(el.x0, el.x1, l.spanAt(ln, el, &h))
				}
			case h.layer != AllLayers && l.clusterLayer(el.ci) != h.layer:
				// Another layer's.
			case el.box:
				k := l.clusterText(el.ci)
				if !h.static && !before(Cursor{k, Upstream}, a) && !before(b, Cursor{k, Downstream}) {
					add(el.x0, el.x1, l.spanAt(ln, el, &h))
				}
			default:
				j0, j1 := l.selectedGraphemes(el.ci, a.Offset, b.Offset)
				if j0 < j1 {
					at := l.spanAt(ln, el, &h)
					x0, x1 := el.stopX(j0), el.stopX(j1)
					if el.rtl {
						x0, x1 = el.stopX(el.g-j1), el.stopX(el.g-j0)
					}
					if ln.hyphen >= 0 && j1 == el.g && el.ci == l.hyphenOwner(ln.c0, ln.c1) {
						// The hyphen is selected with the character before it.
						hx := ln.hyx + el.x0 - l.cx[el.ci]
						x0, x1 = min(x0, hx), max(x1, hx+ln.hyw)
					}
					add(x0, x1, at)
				}
			}
		}
		if l.base == 0 {
			add(brk.x0, brk.x1, brk.at)
		}
		for _, v := range iv {
			dst = append(dst, LineRect{gfx.Rect{X0: v.x0, Y0: v.y0, X1: v.x1, Y1: v.y1}, int(li), v.part})
		}
	}
	return dst
}

// spanAt returns the vertical extent and the part of the highlight of
// element el of line ln.
func (l *Layout) spanAt(ln *lineData, el *velem, h *highlight) span {
	out := span{y0: ln.top + el.dy, y1: ln.top + ln.height + el.dy}
	if el.ci < 0 {
		return out
	}
	out.part = h.partAt(l.clusterText(el.ci))
	if h.static && !el.box {
		si := &l.sinfo[l.clusters[el.ci].style]
		base := ln.baseline + el.dy
		out.y0 = min(ln.top, base-si.ascent)
		out.y1 = max(ln.top+ln.height, base+si.descent)
	}
	return out
}

// lineBreak is the highlight of the break of a line, empty for none.
type lineBreak struct {
	x0, x1 float32
	at     span
}

// lineBreakAt returns the highlight of the break of line li, whose elements
// are elems: as wide as a space of the text that ends the line, after it.
func (l *Layout) lineBreakAt(li int, elems []velem, h *highlight) lineBreak {
	ln := &l.lines[li]
	end := lineBreak{x0: ln.x + ln.width + ln.hang, at: span{y0: ln.top, y1: ln.top + ln.height}}
	if l.base == 1 {
		end.x0 = ln.x
	}
	w := l.breakWidth(li)
	if h.static {
		// The element at the end edge that takes space, or a forced break
		// alone on its line.
		last, wide := -1, false
		for i := range elems {
			switch k := &elems[i]; {
			case k.x1 > k.x0:
				if l.base == 0 || !wide {
					last, wide = i, true
				}
			case last < 0 && k.ci >= 0 && l.clusters[k.ci].flags&cfTag == 0:
				last = i
			}
		}
		if last >= 0 && elems[last].ci >= 0 {
			el := &elems[last]
			if el.box || h.layer != AllLayers && l.clusterLayer(el.ci) != h.layer {
				return lineBreak{}
			}
			end.at = l.spanAt(ln, el, h)
			w = l.spaceOf(l.clusters[el.ci].style)
			if ln.hyphen < 0 {
				end.x0 = el.x1
				if l.base == 1 {
					end.x0 = el.x0
				}
			}
		} else if h.layer >= 0 {
			return lineBreak{}
		}
	}
	end.x1 = end.x0 + w
	if l.base == 1 {
		end.x0, end.x1 = end.x0-w, end.x0
	}
	return end
}

// selectedGraphemes returns the range [j0, j1) of the grapheme clusters of
// text cluster ci (counted from its logical start) inside the bytes
// [a, b).
func (l *Layout) selectedGraphemes(ci int32, a, b int) (j0, j1 int32) {
	cs, ce := l.clusterRange(ci)
	if ce <= a || cs >= b {
		return 0, 0
	}
	g := int32(l.clusters[ci].graph)
	if g <= 1 || (a <= cs && ce <= b) {
		if a <= cs && ce <= b {
			return 0, max(g, 1)
		}
		return 0, 0
	}
	j0, j1 = g, 0
	lo := cs
	for j := int32(0); j < g; j++ {
		hi := ce
		if j+1 < g {
			hi = l.graphemeOffset(ci, j+1)
		}
		if a <= lo && hi <= b {
			j0, j1 = min(j0, j), max(j1, j+1)
		}
		lo = hi
	}
	return j0, j1
}

// selectsHidden reports whether the selection [a, b) holds text hidden on
// line li (by its ellipsis, and by line-clamp for the last line).
func (l *Layout) selectsHidden(li int, a, b Cursor, h *highlight) bool {
	ln := &l.lines[li]
	hit := func(c int32) bool {
		cs, ce := l.clusterRange(c)
		if h.partAt(cs) < 0 {
			return false
		}
		if l.clusters[c].flags&cfBox != 0 {
			return !before(Cursor{cs, Upstream}, a) && !before(b, Cursor{cs, Downstream})
		}
		return cs < b.Offset && ce > a.Offset
	}
	for c := ln.c0; c < ln.c1; c++ {
		if l.cline[c] < 0 && hit(c) {
			return true
		}
	}
	if li == len(l.lines)-1 {
		for c := l.hiddenFrom; c < int32(len(l.clusters)); c++ {
			if hit(c) {
				return true
			}
			if cs, _ := l.clusterRange(c); cs >= b.Offset {
				break
			}
		}
	}
	return false
}

// breakWidth returns the width of the highlight of line li's break: a
// space in the first available font of the style of the line's last
// cluster.
func (l *Layout) breakWidth(li int) float32 {
	ln := &l.lines[li]
	st := uint16(0)
	if ln.c1 > ln.c0 {
		st = l.clusters[ln.c1-1].style
	}
	return l.spaceOf(st)
}

// spaceOf returns the advance of a space in the first available font of
// style st.
func (l *Layout) spaceOf(st uint16) float32 {
	si := &l.sinfo[st]
	return spaceAdvance(si.face, si.size)
}

// SelectAll returns the selection of the whole text.
func (l *Layout) SelectAll() Selection {
	return NewSelection(l.docStart(), l.docEnd())
}

// docStart and docEnd are the ends of the text: before inline boxes that
// begin it, after those that end it.
func (l *Layout) docStart() Cursor { return l.canon(l.snap(0), Upstream) }
func (l *Layout) docEnd() Cursor   { return l.canon(l.snap(len(l.src)), Downstream) }

// SelectWordAt returns the selection of the word under the point (x, y),
// for a double click: the UAX #29 word (letters, digits and what joins
// them, such as "don't" or "3.14") of the cluster nearest to the point on
// its line, or the run of white space, or of other characters
// (punctuation, symbols, emoji), between two words. On an inline box it
// selects the box. On an ellipsis it selects the hidden text.
func (l *Layout) SelectWordAt(x, y float32) Selection {
	start, end := l.wordAt(x, y)
	return Selection{Anchor: start, Focus: end, unit: unitWord, unitStart: start, unitEnd: end}
}

// AfterSpaces returns the cursor after the spaces at c, up to a line break of
// the text: where a double click ends its selection on Windows, after the
// spaces that follow the word (Chromium's AppendTrailingWhitespace).
func (l *Layout) AfterSpaces(c Cursor) Cursor {
	c = l.SnapCursor(c)
	end := c.Offset
	for i := range l.clusters {
		k := &l.clusters[i]
		cs, ce := l.clusterRange(int32(i))
		if cs < c.Offset || k.flags&cfTag != 0 {
			continue
		}
		if k.flags&(cfBox|cfNewline) != 0 || !l.isSpaceRune(k.r0) {
			break
		}
		end = ce
	}
	if end == c.Offset {
		return c
	}
	return l.canon(l.snap(end), Upstream)
}

// wordAt returns the ends of the word under (x, y) (see SelectWordAt).
func (l *Layout) wordAt(x, y float32) (start, end Cursor) {
	li, e, moved := l.movedAt(x, y)
	if !moved {
		li = l.lineAtY(y)
	}
	var buf [lineElemsBuf]velem
	elems := l.lineElems(li, buf[:0])
	if len(elems) == 0 {
		c := l.hitLine(li, x)
		return c, c
	}
	if !moved {
		e, _ = l.nearestStop(elems, x)
	}
	// Prefer an element with an advance: past the end of a line, the
	// trailing break or collapsed space is not what the user points at.
	for e > 0 && !(elems[e].x1 > elems[e].x0) && x >= elems[e].x0 {
		e--
	}
	el := &elems[e]
	switch {
	case el.ci == ciEllipsis:
		// From the visible text next to the ellipsis to the end of the
		// hidden text.
		var twin Cursor
		ok := false
		if el.rtl && e+1 < len(elems) {
			twin, ok = l.stopCursor(li, &elems[e+1], 0)
		} else if !el.rtl && e > 0 {
			twin, ok = l.stopCursor(li, &elems[e-1], elems[e-1].g)
		}
		h, hok := l.hiddenCursor(li)
		if !ok || !hok {
			c := l.hitLine(li, x)
			return c, c
		}
		if before(h, twin) {
			return h, twin
		}
		return twin, h
	case el.box:
		k := l.clusterText(el.ci)
		return l.canon(textPos{off: k}, Upstream), l.canon(textPos{off: k}, Downstream)
	}
	r := l.clusters[el.ci].r0
	s, t := l.segmentAt(r)
	return l.runeCursor(s, Downstream), l.runeCursor(t, Upstream)
}

// segmentAt returns the processed runes [s, t) of the segment that holds
// rune r: the word (segWordStart to segWordEnd) that contains it, or the
// maximal run of white space, or of other characters, between words.
func (l *Layout) segmentAt(r int32) (s, t int32) {
	n := int32(len(l.text.runes))
	segs := l.segs
	// Rune r is in a word when the nearest word boundary at or before it
	// is a word start.
	for i := r; i >= 0; i-- {
		if segs[i]&segWordStart != 0 {
			t = i + 1
			for t < n && segs[t]&segWordEnd == 0 {
				t++
			}
			return i, t
		}
		if segs[i]&segWordEnd != 0 {
			break
		}
	}
	space := l.isSpaceRune(r)
	s, t = r, r+1
	for s > 0 && segs[s]&(segWordEnd|segWordStart) == 0 && l.isSpaceRune(s-1) == space {
		s--
	}
	for t < n && segs[t]&(segWordStart|segWordEnd) == 0 && l.isSpaceRune(t) == space {
		t++
	}
	return s, t
}

func (l *Layout) isSpaceRune(r int32) bool {
	return l.text.box[r] < 0 && unicode.IsSpace(l.text.runes[r])
}

// runeCursor returns the cursor at the boundary before processed rune r.
func (l *Layout) runeCursor(r int32, a Affinity) Cursor {
	off := len(l.src)
	if int(r) < len(l.text.runes) {
		off = int(l.text.src[r])
	}
	return l.canon(l.snap(off), a)
}

// SelectLineAt returns the selection of the visual line at y, for a
// triple click in editors that select lines: from the line's start to its
// end (MoveLineStart and MoveLineEnd, so a final forced break or collapsed
// space is not included).
func (l *Layout) SelectLineAt(x, y float32) Selection {
	_ = x
	li := l.lineAtY(y)
	start, end := l.lineStart(li), l.lineEnd(li)
	return Selection{Anchor: start, Focus: end, unit: unitLine, unitStart: start, unitEnd: end}
}

// SelectParagraphAt returns the selection of the paragraph under the point
// (x, y), for a triple click as browsers do it: the text between forced
// breaks that holds the hit position, including the forced break that
// ends it.
func (l *Layout) SelectParagraphAt(x, y float32) Selection {
	start, end := l.paragraphAt(l.HitTest(x, y))
	return Selection{Anchor: start, Focus: end, unit: unitParagraph, unitStart: start, unitEnd: end}
}

// paragraphAt returns the ends of the paragraph (text between forced
// breaks, the final break included) that holds c.
func (l *Layout) paragraphAt(c Cursor) (start, end Cursor) {
	n := int32(len(l.clusters))
	// The cluster that holds the position: paragraphs only change after
	// forced breaks, so the cluster after the offset (after its inline
	// boxes) is in the same paragraph as the position whatever the
	// affinity.
	p := l.snap(c.Offset)
	ci := p.ci
	if p.j == 0 {
		_, ci = l.gapClusters(p.off)
	}
	s := ci
	for s > 0 && l.clusters[s-1].flags&cfNewline == 0 {
		s--
	}
	e := ci
	for e < n && l.clusters[e].flags&cfNewline == 0 {
		e++
	}
	if e < n {
		e++ // the forced break that ends the paragraph
	}
	// Upstream puts the start before inline boxes that begin the
	// paragraph; at the end of the text, Downstream puts the end after
	// final boxes, and after a forced break Upstream keeps the boxes that
	// begin the next paragraph out.
	start = l.slotCursor(s, 0, Upstream)
	if e == n {
		end = l.slotCursor(e, 0, Downstream)
	} else {
		end = l.slotCursor(e, 0, Upstream)
	}
	return start, end
}

// ExtendSelection moves the focus of s to the point (x, y), for a drag:
// to the caret position under the point, or, for a selection made with
// SelectWordAt, SelectLineAt or SelectParagraphAt, to the edge of the
// word, line or paragraph under the point, keeping the unit first selected
// inside the selection.
func (l *Layout) ExtendSelection(s Selection, x, y float32) Selection {
	var ts, te Cursor
	switch s.unit {
	case unitWord:
		ts, te = l.wordAt(x, y)
	case unitLine:
		li := l.lineAtY(y)
		ts, te = l.lineStart(li), l.lineEnd(li)
	case unitParagraph:
		ts, te = l.paragraphAt(l.HitTest(x, y))
	default:
		return Selection{Anchor: s.Anchor, Focus: l.HitTest(x, y)}
	}
	us, ue := l.SnapCursor(s.unitStart), l.SnapCursor(s.unitEnd)
	out := s
	out.hasGoal = false
	if before(ts, us) {
		out.Anchor, out.Focus = ue, ts
	} else {
		out.Anchor, out.Focus = us, te
		if before(te, ue) {
			out.Focus = ue
		}
	}
	return out
}
