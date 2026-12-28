package core

import (
	"math"
	"slices"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/layout"
	"github.com/kuronosu/tela/internal/style"
	"github.com/kuronosu/tela/internal/text"
)

// Inline boxes and atomic inlines of paragraphs (ARCHITECTURE section 11;
// ADR-066). The box phase gives a paragraph's text.Layout one text.Inline
// per inline element (Span, Strong, Em, Code, A, anything with display:
// inline), whose edges (margin, border and padding in the inline axis)
// take space on its lines, and one inline box per atomic inline, whose box
// is a child of the paragraph box (structure.go, box.go). This file paints
// and hit-tests them.
//
// # Fragments
//
// The text layout splits each inline into fragments (text.InlineFragment:
// one per line, and per bidi run that separates its content). A
// fragment's border box spans its content and the edges it has, without
// its margins, horizontally, and the content area of the element's font
// (its quantized ascent and descent around the baseline) grown by the
// vertical padding and borders, vertically: vertical padding and borders
// are painted, overlap the lines around, and do not change the line
// heights (CSS 2.1 section 10.6.1). Percentages of padding and margins are
// of the width of the content box, and count as 0 in the widths that the
// paragraph takes from its content (setBasis).
//
// # Painting
//
// Decorations follow box-decoration-break: slice (the CSS initial
// value): a fragment without its start or end edge is a slice of the box
// as if its fragments were laid side by side in the order of the text,
// left to right (right to left in a right-to-left paragraph). It is
// painted as that stitched box (shadows, backgrounds with their gradients
// positioned in it, borders, rounded corners at its real ends only),
// clipped to the fragment at the sides it lacks (Blink paints multi-line
// inline backgrounds the same way). Outlines are drawn around each
// fragment's border box.
//
// A paragraph paints line by line, as CSS 2.1 appendix E does: the
// decorations of the inline elements on the line (an element before the
// elements inside it), then the line's text, then the atomic inlines on
// it, each painted atomically like an in-flow block. A later line
// therefore covers what the decorations of an earlier one painted under
// it, and an inline's vertical padding covers the line above. Atomic
// inlines hidden by an ellipsis or line-clamp are not painted.
//
// A relative (or sticky) inline element is positioned: its content (its
// decorations, text with the highlight of the static selection over it,
// and atomic inlines, with the inline elements inside it) is painted
// by the paragraph's stacking context among its other participants
// (paint.go, "Stacking"; collectInlines), as CSS paints positioned
// descendants after in-flow content (appendix E, step 8): in tree order
// with the atomic inlines and the out-of-flow boxes of the paragraph's
// content, by its z-index, which makes it the stacking context of what it
// holds. It is under the overflow clip of the paragraph. In an absolute box
// on pages it is painted after the rest of its paragraph instead
// (inlineLayersOnPages). A relative one is moved by its insets with
// everything it holds (box.go: offsetInlines; text.Layout.SetInlineOffset,
// ADR-268).
//
// # Effects
//
// An inline element with an opacity, a filter, a backdrop filter, a
// mix-blend-mode or isolation: isolate is a stacking context (inlineGroups),
// so its content is painted like that of a positioned one, at z-index 0. All
// that it holds, over all its lines, is one group (inlineGroup): its
// positioned inline elements, atomic inlines and out-of-flow boxes are its
// participants and not those of the stacking context around it. Its backdrop
// filter covers the box around its fragments, with its corners: over several
// lines, Chromium's leaves out some of what is beside them. Transforms do not
// apply to inline elements (CSS Transforms 1); a clip path and a mask of one
// are not painted.
//
// # Hit-testing
//
// Hit-testing mirrors the painting order, the positioned inline elements
// first; in each part of the paragraph (text.Layout.InlineLayer), atomic inlines (as boxes, the
// paragraph box's children), then, on the text, the innermost element of
// the cluster under the point unless a fragment of a later line covers it,
// then the topmost fragment under the point (border box, corners not
// rounded), so an A with padding is clicked on its padding.

// fragments returns the inline fragments of the paragraph's current lines
// (prepare first).
func (p *paragraph) fragments() []text.InlineFragment {
	if p.lay == nil || len(p.inl) == 0 {
		return nil
	}
	key := [3]float32{p.brokeAt, p.alignedAt, 1}
	if p.fragAt != key || p.frags == nil {
		p.frags = p.lay.InlineFragments(p.frags[:0])
		if p.frags == nil {
			p.frags = []text.InlineFragment{}
		}
		p.fragAt = key
	}
	return p.frags
}

// decorated reports whether the paragraph paints more than its text:
// inline elements or atomic inlines.
func (p *paragraph) decorated() bool { return len(p.inl) > 0 || len(p.atoms) > 0 }

// outlinedInline reports whether an inline element of the paragraph paints
// an outline; with ilay, one outside its positioned ones, which paint
// theirs.
func (p *paragraph) outlinedInline(ilay bool) bool {
	for k := range p.inl {
		if ilay && p.lay.InlineLayer(k) >= 0 {
			continue
		}
		if cs := p.inlineStyle(k); cs != nil && hasOutline(cs) {
			return true
		}
	}
	return false
}

// inlineEdgeWidths are the margins, borders and padding of an inline
// element's box, in px.
type inlineEdgeWidths struct {
	margin, border, padding layout.Insets
}

// left and right are the space it takes at the sides.
func (e *inlineEdgeWidths) left() float32  { return e.margin.Left + e.border.Left + e.padding.Left }
func (e *inlineEdgeWidths) right() float32 { return e.margin.Right + e.border.Right + e.padding.Right }

// edgeWidths returns the edges of an inline element with style cs (auto
// margins count as 0) in a content box of width basis, which percentages are
// of, its border widths snapped to the device pixels of display scale k
// (snapLineWidth). space is the container whose space-x-* gives it a margin
// (spaceStyle), or nil.
func edgeWidths(cs, space *style.ComputedStyle, k, basis float32) inlineEdgeWidths {
	if !finite32(basis) {
		basis = 0
	}
	m := func(d style.Dim) float32 {
		if d.Kind == style.DimLength {
			return d.LP.Resolve(basis)
		}
		return 0
	}
	lp := func(v style.LP) float32 { return max(v.Resolve(basis), 0) }
	e := inlineEdgeWidths{
		margin: layout.Insets{Top: m(cs.Margin.Top), Right: m(cs.Margin.Right), Bottom: m(cs.Margin.Bottom), Left: m(cs.Margin.Left)},
		border: layout.Insets{Top: snapLineWidth(cs.Border.Top.Width, float64(k)), Right: snapLineWidth(cs.Border.Right.Width, float64(k)),
			Bottom: snapLineWidth(cs.Border.Bottom.Width, float64(k)), Left: snapLineWidth(cs.Border.Left.Width, float64(k))},
		padding: layout.Insets{Top: lp(cs.Padding.Top), Right: lp(cs.Padding.Right),
			Bottom: lp(cs.Padding.Bottom), Left: lp(cs.Padding.Left)},
	}
	if space != nil {
		// As applySpace: at the inline end of its own direction, unless it
		// has a margin there.
		end, own := &e.margin.Right, cs.Margin.Right
		if directionOf(cs.Text.Direction) == layout.RTL {
			end, own = &e.margin.Left, cs.Margin.Left
		}
		if own == (style.Dim{Kind: style.DimLength}) {
			*end = space.SpaceX.Resolve(basis)
		}
	}
	return e
}

// percentEdges reports whether an inline element with style cs has edges in
// percent, x those that take space on its lines (edgeWidths).
func percentEdges(cs, space *style.ComputedStyle) (x, y bool) {
	m, pd := &cs.Margin, &cs.Padding
	x = m.Left.LP.Pct != 0 || m.Right.LP.Pct != 0 || pd.Left.Pct != 0 || pd.Right.Pct != 0 || space != nil && space.SpaceX.Pct != 0
	return x, m.Top.LP.Pct != 0 || m.Bottom.LP.Pct != 0 || pd.Top.Pct != 0 || pd.Bottom.Pct != 0
}

// fragBorderBox returns the border box of fragment f of an inline element
// with edges e, in the coordinates of the paragraph's content box.
func fragBorderBox(e *inlineEdgeWidths, f *text.InlineFragment) gfx.Rect {
	x0, x1 := f.X0, f.X1
	if f.Left {
		x0 += e.margin.Left
	}
	if f.Right {
		x1 -= e.margin.Right
	}
	return gfx.Rect{
		X0: x0, Y0: f.Baseline - f.Ascent - e.padding.Top - e.border.Top,
		X1: max(x0, x1), Y1: f.Baseline + f.Descent + e.padding.Bottom + e.border.Bottom,
	}
}

// fragBox returns the border box of fragment f of an inline element of the
// paragraph with style cs (fragBorderBox), its borders snapped at the
// scale the paragraph's inline edges were assembled at.
func (p *paragraph) fragBox(cs *style.ComputedStyle, f *text.InlineFragment) gfx.Rect {
	e := p.edges(f.Inline, cs)
	return fragBorderBox(&e, f)
}

// edges returns the edges of inline k of the paragraph, whose style is cs, at
// the scale they were assembled at and in the width of setBasis.
func (p *paragraph) edges(k int, cs *style.ComputedStyle) inlineEdgeWidths {
	return edgeWidths(cs, spaceStyle(p.inl[k].box), p.edgeK, p.edgeW)
}

// setBasis gives the layout the edges of its inline elements for a content
// box of width w, which their percentages are of.
func (p *paragraph) setBasis(w float32) {
	if !p.percent || p.edgeW == w || p.lay == nil {
		return
	}
	p.edgeW = w
	p.inkAt, p.fragAt = [3]float32{}, [3]float32{}
	for k := range p.inl {
		if cs := p.inlineStyle(k); cs != nil {
			e := p.edges(k, cs)
			if p.lay.SetInlineEdges(k, e.left(), e.right()) {
				p.brokeAt = float32(math.NaN())
			}
		}
	}
}

// inlineStyle returns the style of inline k of the paragraph, or nil when
// its element is gone.
func (p *paragraph) inlineStyle(k int) *style.ComputedStyle {
	if k < 0 || k >= len(p.inl) {
		return nil
	}
	el := p.inl[k]
	if el == nil || !el.mounted || el.box.cs == nil {
		return nil
	}
	return el.box.cs
}

// stitched returns the box that the fragment frags[i] is a slice of: the
// fragments of its inline laid side by side in text order, as one box
// with the height of frags[i], in content box coordinates.
func (p *paragraph) stitched(frags []text.InlineFragment, i int, cs *style.ComputedStyle, r gfx.Rect) gfx.Rect {
	k := frags[i].Inline
	rtl := p.lay.InlineRTL(k)
	var before, total float32
	first, last := -1, -1
	// Fragments are by line, then left to right: text order is left to
	// right within a line, or right to left in a right-to-left inline (a
	// right-to-left paragraph, or an inline element with Dir("rtl")).
	for j := range frags {
		f := &frags[j]
		if f.Inline != k {
			continue
		}
		if first < 0 || f.Line < frags[first].Line || f.Line == frags[first].Line && (f.X0 < frags[first].X0) != rtl {
			first = j
		}
		if last < 0 || f.Line > frags[last].Line || f.Line == frags[last].Line && (f.X0 > frags[last].X0) != rtl {
			last = j
		}
		w := p.fragBox(cs, f).Width()
		total += w
		switch {
		case f.Line < frags[i].Line:
			before += w
		case f.Line == frags[i].Line && !rtl && f.X0 < frags[i].X0:
			before += w
		case f.Line == frags[i].Line && rtl && f.X0 > frags[i].X0:
			before += w
		}
	}
	// The ends of the box that are not on the lines (hidden by
	// line-clamp or text-overflow) are beyond the visible fragments: far
	// enough that no rounded corner reaches them.
	more := max(r.Height(), 1)
	if f := &frags[first]; (rtl && !f.Right) || (!rtl && !f.Left) {
		before += more
		total += more
	}
	if f := &frags[last]; (rtl && !f.Left) || (!rtl && !f.Right) {
		total += more
	}
	if rtl {
		x1 := r.X1 + before
		return gfx.Rect{X0: x1 - total, Y0: r.Y0, X1: x1, Y1: r.Y1}
	}
	x0 := r.X0 - before
	return gfx.Rect{X0: x0, Y0: r.Y0, X1: x0 + total, Y1: r.Y1}
}

// paintParagraph paints the text, the inline decorations and the atomic
// inlines of paragraph box bx whose content box is at origin, line by
// line (see the top of this file). What is invisible of it is not painted,
// each element by its own visibility.
//
// When its stacking context paints its positioned inline elements
// (Box.ilay), it paints only the content whose innermost one is part (-1:
// the content outside them), else all of it.
func (p *painter) paintParagraph(bx *Box, origin gfx.Point, part int) {
	para := bx.para
	l := para.lay
	frags := para.fragments()
	paints := p.textPaints(bx)
	for _, k := range para.atoms {
		// Their sizes place the text on the lines, also where they are
		// culled (record.go).
		p.dep(k)
	}
	// The content of positioned inline elements (relative spans) is
	// painted after the rest, each in its layer, in tree order (CSS 2.1
	// appendix E, step 8; text.Layout.InlineLayer).
	layered := len(para.posInl) > 0
	paintLayer := func(layer int) {
		// The static selection (textsel.go), line by line: over the
		// decorations of the inline elements, under the text, the part of
		// each layer with it (Chromium paints the highlight with each text
		// fragment).
		hl := p.selHighlight(bx, layered, layer)
		fi := 0
		for li := range l.NumLines() {
			for ; fi < len(frags) && frags[fi].Line == li; fi++ {
				if !layered || l.InlineLayer(frags[fi].Inline) == layer {
					p.paintFragment(para, frags, fi, origin)
				}
			}
			p.paintSelBg(hl, origin, li)
			if layered {
				l.PaintLineLayer(p.b, origin, li, float32(p.scale), paints, layer)
			} else {
				l.PaintLineRecolored(p.b, origin, li, float32(p.scale), paints)
			}
			p.paintSelText(l, hl, origin, li, layered, layer)
			for i, k := range para.atoms {
				if k.parent == bx && l.BoxLine(para.atomBox[i]) == li && (!layered || l.BoxLayer(para.atomBox[i]) == layer) {
					p.paintFlow(k)
				}
			}
		}
	}
	paintLayer(part)
	if part < 0 && !bx.ilay && layered {
		p.paintLayersHere(bx, origin, paintLayer)
	}
	if part < 0 && bx.ioutl && !outlineRoot(bx) {
		// The outlines of a paragraph painted in flow are painted by its
		// outline root, after its in-flow content (paint.go, "Outlines").
		return
	}
	p.paintInlineOutlines(bx, origin, part)
}

// paintInlineOutlines paints the outlines of the inline elements of
// paragraph box bx, whose content box is at origin: those that paintParagraph
// paints with part.
func (p *painter) paintInlineOutlines(bx *Box, origin gfx.Point, part int) {
	para := bx.para
	frags := para.fragments()
	for i := range frags {
		f := &frags[i]
		if k := para.lay.InlineLayer(f.Inline); (bx.ilay || part >= 0) && k != part || !bx.ilay && part < 0 && bx.groupHolds(k) {
			continue
		}
		cs := p.inlinePaintStyle(para, f.Inline)
		if cs == nil || cs.Visibility != style.VisibilityVisible || cs.Outline.Width <= 0 || cs.Outline.Color.A == 0 ||
			cs.Outline.Style == style.BorderNone || cs.Outline.Style == style.BorderHidden {
			continue
		}
		r := para.fragBox(cs, f).Translate(origin.X, origin.Y)
		g := p.geomOf(cs, r)
		if !g.border.Rect.Empty() {
			p.paintOutlineOf(cs, &g)
		}
	}
}

// paintFragment paints the decorations of fragment frags[i] (shadows,
// background, border), a slice of its stitched box when it lacks an edge.
func (p *painter) paintFragment(para *paragraph, frags []text.InlineFragment, i int, origin gfx.Point) {
	f := &frags[i]
	cs := p.inlinePaintStyle(para, f.Inline)
	if cs == nil || cs.Visibility != style.VisibilityVisible || !hasDecorations(cs) {
		return
	}
	r := para.fragBox(cs, f)
	if !(r.Width() > 0) || !(r.Height() > 0) {
		return
	}
	pad := para.edges(f.Inline, cs).padding
	var mask func() *gfx.DisplayList
	if cs.BackgroundClip == style.BackgroundText {
		// Its glyphs: those of its line (the background is clipped to the
		// fragment).
		mask = func() *gfx.DisplayList { return p.lineMask(para.lay, f.Line, origin) }
	}
	if f.Left && f.Right {
		g := p.geomOf(cs, r.Translate(origin.X, origin.Y))
		p.paintDecor(cs, &g, &g, pad, false, mask)
		return
	}
	s := para.stitched(frags, i, cs, r).Translate(origin.X, origin.Y)
	r = r.Translate(origin.X, origin.Y)
	const far = 1 << 24
	clip := gfx.Rect{X0: -far, Y0: -far, X1: far, Y1: far}
	if !f.Left {
		clip.X0 = p.snap(r.X0)
	}
	if !f.Right {
		clip.X1 = p.snap(r.X1)
	}
	g := p.geomOf(cs, s)
	p.b.PushClipRect(clip)
	p.paintDecor(cs, &g, &g, pad, false, mask)
	p.b.PopClip()
}

// hasDecorations reports whether a box with style cs paints decorations
// under its content.
func hasDecorations(cs *style.ComputedStyle) bool {
	if cs.BackgroundColor.A > 0 || len(cs.Backgrounds) > 0 || len(cs.BoxShadows) > 0 {
		return true
	}
	for _, b := range [4]*style.Border{&cs.Border.Top, &cs.Border.Right, &cs.Border.Bottom, &cs.Border.Left} {
		if b.Width > 0 && b.Color.A > 0 && b.Style != style.BorderNone && b.Style != style.BorderHidden {
			return true
		}
	}
	return false
}

// decorInk returns a rectangle that contains what the inline decorations
// of the paragraph paint, for a content box at c: the fragments' border
// boxes grown by their shadows and outlines.
func (p *paragraph) decorInk(c gfx.Point) gfx.Rect {
	var u gfx.Rect
	frags := p.fragments()
	for i := range frags {
		f := &frags[i]
		cs := p.inlineStyle(f.Inline)
		if cs == nil {
			continue
		}
		r := p.fragBox(cs, f)
		g := float32(1)
		for j := range cs.BoxShadows {
			if s := &cs.BoxShadows[j]; !s.Inset {
				g = max(g, float32(math.Abs(float64(s.OffsetX)))+float32(math.Abs(float64(s.OffsetY)))+max(s.Spread, 0)+1.5*max(s.Blur, 0)+2)
			}
		}
		if o := &cs.Outline; o.Width > 0 {
			g = max(g, max(o.Offset, 0)+o.Width+2)
		}
		// A slice paints its stitched box cut to its own width: the
		// shadows reach beyond its border box at the edges it has and
		// above and below it, never further.
		u = u.Union(r.Outset(g))
	}
	if u.Empty() {
		return u
	}
	return u.Translate(c.X, c.Y)
}

// fragmentsBox returns the union of the fragments' border boxes, for a
// content box at c (the hit bounds of the decorations).
func (p *paragraph) fragmentsBox(c gfx.Point) gfx.Rect {
	var u gfx.Rect
	frags := p.fragments()
	for i := range frags {
		if cs := p.inlineStyle(frags[i].Inline); cs != nil {
			u = u.Union(p.fragBox(cs, &frags[i]))
		}
	}
	if u.Empty() {
		return u
	}
	return u.Translate(c.X, c.Y)
}

// fragmentAt returns the topmost fragment whose border box holds the
// point (content box coordinates) and whose element takes pointer events
// and is in layer (text.Layout.InlineLayer, or text.AllLayers), with its
// line, or -1.
func (p *paragraph) fragmentAt(pt gfx.Point, layer int) (k, line int) {
	frags := p.fragments()
	for i := len(frags) - 1; i >= 0; i-- {
		f := &frags[i]
		if layer != text.AllLayers && p.lay.InlineLayer(f.Inline) != layer {
			continue
		}
		cs := p.inlineStyle(f.Inline)
		if cs == nil || cs.PointerEvents != style.PointerEventsAuto || cs.Visibility != style.VisibilityVisible {
			continue
		}
		if p.fragBox(cs, f).Contains(pt) {
			return f.Inline, f.Line
		}
	}
	return -1, -1
}

// inlineIndex returns the index of inline element el in the paragraph, or
// -1.
func (p *paragraph) inlineIndex(el *Element) int {
	for k, e := range p.inl {
		if e == el {
			return k
		}
	}
	return -1
}

// inlineRects appends the border boxes of the fragments of inline element
// el to dst, in the coordinates of the paragraph's content box.
func (p *paragraph) inlineRects(el *Element, dst []gfx.Rect) []gfx.Rect {
	k := p.inlineIndex(el)
	if k < 0 {
		return dst
	}
	cs := p.inlineStyle(k)
	if cs == nil {
		return dst
	}
	for _, f := range p.fragments() {
		if f.Inline == k {
			dst = append(dst, p.fragBox(cs, &f))
		}
	}
	return dst
}

// Out-of-flow boxes in a paragraph's inline content are children of the
// block that holds the paragraph (structure.go, ADR-176). The box records
// its paragraph and its place in the text (Box.anchor), and the paragraph
// box gives layout its static position and, when a positioned inline
// element holds it, its containing block (ADR-268).

// InlineParagraph implements layout.InlineAnchored: the paragraph box b's
// content was hoisted from, while it is b's sibling.
func (b *Box) InlineParagraph() layout.Node {
	if a := b.anchor; a != nil && a.para != nil && a.parent == b.parent {
		return a
	}
	return nil
}

// anchoredIn returns the paragraph of b that places box c (laid out at a
// border-box width w), its lines prepared for that width; nil if b does
// not place c.
func (b *Box) anchoredIn(c layout.Node, w float32) (*Box, *paragraph) {
	cb, _ := c.(*Box)
	p := b.para
	if cb == nil || cb.anchor != b || p == nil || p.lay == nil || p.empty {
		return nil, nil
	}
	// An anonymous paragraph box has no edges: its content box is its
	// border box.
	p.setHeight(layout.InlineHeight(b))
	p.prepare(b.tree, w)
	return cb, p
}

// StaticPosition implements layout.InlinePlacer, as Blink places
// out-of-flow inline items (text/anchor.go): for a box that was
// inline-level, its anchor's place on its line and the line's top, with
// the box's left edge there when the anchor is left-to-right text and its
// right edge when it is right-to-left ("XX <span absolute>YY" in a
// right-to-left paragraph has the box's left edge after "XX "); for a
// block-level one, the start of its line in the paragraph's direction, or
// of the next line after content on its own.
func (b *Box) StaticPosition(c layout.Node, w float32) (x, y float32, right, ok bool) {
	cb, p := b.anchoredIn(c, w)
	if cb == nil {
		return 0, 0, false, false
	}
	l := p.lay
	ap, found := l.AnchorPosition(int(cb.anchorBox))
	if !found {
		// Hidden by text-overflow or line-clamp: at the ellipsis.
		ca := l.Caret(text.Cursor{Offset: int(cb.anchorOff), Affinity: text.Upstream})
		ap = text.AnchorPos{X: ca.X, Top: ca.Top, Height: ca.Height, Line: ca.Line, RTL: l.RTL(),
			AfterContent: int(cb.anchorOff) > l.Line(ca.Line).TextStart}
	}
	if cb.cs != nil && cb.cs.InlineOrigin {
		return ap.X, ap.Top, ap.RTL, true
	}
	y = ap.Top
	if ap.AfterContent {
		y += ap.Height
	}
	if l.RTL() {
		x = w
	}
	return x, y, l.RTL(), true
}

// ContainingBlock implements layout.InlinePlacer: for box c held by a
// relative or sticky inline element of the paragraph, the padding boxes of
// the element's fragments on its first and last lines, from the left edge
// of the first to the right edge of the last (empty when the last ends
// before the first starts) and from the top of the first to the bottom of
// the last, as Chromium does across lines (CSS 2.1 section 10.1 leaves it
// undefined). For an atomic inline c it is that of the absolute boxes that
// escape c, its lines laid out already (measureInline).
func (b *Box) ContainingBlock(c layout.Node, w float32) (gfx.Rect, bool) {
	if cb, _ := c.(*Box); cb != nil && cb.parent == b {
		return b.para.padding(int(cb.anchorCB))
	}
	cb, p := b.anchoredIn(c, w)
	if cb == nil {
		return gfx.Rect{}, false
	}
	return p.padding(int(cb.anchorCB))
}

// inlineContains reports whether the inline element of box bx is the
// containing block of the absolute boxes in it: it is positioned or has a
// filter, by the style that its transitions go to (containsPositioned).
func inlineContains(bx *Box) bool {
	cs := bx.cs
	if ba := bx.anim; ba != nil && ba.target != nil {
		cs = ba.target
	}
	return cs != nil && (inlinePositioned(cs) || !cs.Filter.IsEmpty() || !cs.BackdropFilter.IsEmpty())
}

// inlinePositioned reports whether an inline element with style cs is
// positioned: relative or sticky (an absolute one is out of flow).
func inlinePositioned(cs *style.ComputedStyle) bool {
	return cs.Position == style.PositionRelative || cs.Position == style.PositionSticky
}

// padding returns the containing block that inline element k makes
// (Box.ContainingBlock), false for none.
func (p *paragraph) padding(k int) (gfx.Rect, bool) {
	cs := p.inlineStyle(k)
	if cs == nil {
		return gfx.Rect{}, false
	}
	e := p.edges(k, cs)
	first, last := -1, -1
	var r gfx.Rect
	var right float32
	for _, f := range p.fragments() {
		if f.Inline != k {
			continue
		}
		pad := fragBorderBox(&e, &f)
		pad.Y0 += e.border.Top
		pad.Y1 -= e.border.Bottom
		if f.Left {
			pad.X0 += e.border.Left
		}
		if f.Right {
			pad.X1 -= e.border.Right
		}
		switch {
		case first < 0 || f.Line < first:
			first, r = f.Line, pad
		case f.Line == first:
			r.X0, r.Y0 = min(r.X0, pad.X0), min(r.Y0, pad.Y0)
		}
		switch {
		case f.Line > last:
			last, right, r.Y1 = f.Line, pad.X1, pad.Y1
		case f.Line == last:
			right, r.Y1 = max(right, pad.X1), max(r.Y1, pad.Y1)
		}
	}
	if first < 0 {
		return gfx.Rect{}, false
	}
	r.X1 = max(right, r.X0)
	return r, true
}

// Positioned inline elements among the participants of their stacking
// context (Box.ilay).

// inlineGroups reports whether the inline element of box bx paints all that it
// holds as one group: it has an effect, or an animation of one runs.
func inlineGroups(bx *Box) bool {
	cs := bx.cs
	return cs.Opacity < 1 || !cs.Filter.IsEmpty() || !cs.BackdropFilter.IsEmpty() || cs.MixBlendMode != gfx.SrcOver || cs.Isolate ||
		bx.anim != nil && bx.anim.layer
}

// inlineLayer is inline element k of a paragraph that is painted on its own
// (paragraph.posInl), its z-index (0 for auto), whether it is a stacking
// context and whether that is painted as a group (inlineGroup).
type inlineLayer struct {
	k             int
	z             int32
	stacks, group bool
}

// noteLayers notes the inline elements of posInl and how they paint. blend
// reports that an atomic inline blends with what is behind it; noteLayers
// reports whether one or an inline element does.
func (p *paragraph) noteLayers(blend bool) bool {
	for _, k := range p.posInl {
		blend = blend || p.inlineStyle(k).MixBlendMode != gfx.SrcOver
	}
	old := p.layers
	same := len(old) == len(p.posInl) && p.blends == blend
	p.layers, p.blends = p.layers[:0], blend
	for i, k := range p.posInl {
		bx := p.inl[k].box
		l := inlineLayer{k: k, group: inlineGroups(bx)}
		if inlinePositioned(bx.cs) {
			l.stacks = bx.cs.Position == style.PositionSticky
			if bx.cs.ZIndex.Explicit {
				l.z, l.stacks = bx.cs.ZIndex.Value, true
			}
		}
		l.group = l.group || l.stacks && blend // it isolates what blends in it
		l.stacks = l.stacks || l.group
		same = same && old[i] == l // read before the append writes index i
		p.layers = append(p.layers, l)
	}
	if !same {
		p.zver++
	}
	return blend
}

// isGroup reports whether inline element k is painted as a group.
func (p *paragraph) isGroup(k int) bool {
	i, ok := slices.BinarySearchFunc(p.layers, k, func(l inlineLayer, k int) int { return l.k - k })
	return ok && p.layers[i].group
}

// lastIn returns the last inline element inside inline element k, k for none.
func (p *paragraph) lastIn(k int) int {
	last := k
	for last+1 < len(p.inlines) && p.inlines[last+1].Depth > p.inlines[k].Depth {
		last++
	}
	return last
}

// holds reports whether inline element k is that of l or in it.
func (p *paragraph) holds(l inlineLayer, k int) bool { return l.k <= k && k <= p.lastIn(l.k) }

// anchorLayer returns the part of the paragraph of bx.anchor with the place of
// bx in the text, as atomLayer.
func (bx *Box) anchorLayer() int { return bx.anchor.para.lay.BoxLayer(int(bx.anchorBox)) }

// anchoredKids returns the out-of-flow boxes of the content of paragraph box
// bx, its siblings after it.
func (bx *Box) anchoredKids() []*Box {
	if bx.parent == nil {
		return nil
	}
	oof := bx.parent.kids[bx.kidIdx+1:]
	n := 0
	for n < len(oof) && oof[n].anchor == bx {
		n++
	}
	return oof[:n]
}

// withAnchor reports whether bx is an out-of-flow box that is collected with
// the paragraph whose content holds it (collectInlines).
func (bx *Box) withAnchor() bool {
	a := bx.anchor
	return a != nil && a.parent == bx.parent && a.kidIdx < bx.kidIdx && (a.ilay || a.groupHolds(bx.anchorLayer()))
}

// inGroup is withAnchor for an atomic inline of a paragraph that paints its
// groups itself.
func (bx *Box) inGroup() bool {
	a := bx.parent
	return a != nil && !a.ilay && a.mode == modeParagraph && a.groupHolds(a.atomLayer(int(bx.kidIdx)))
}

// groupHolds reports whether inline element k of paragraph box bx (-1 for
// none) is in a group that the paragraph paints itself (paintLayersHere).
func (bx *Box) groupHolds(k int) bool {
	pa := bx.para
	return k >= 0 && !bx.ilay && len(pa.posInl) > 0 &&
		slices.ContainsFunc(pa.layers, func(l inlineLayer) bool { return l.group && pa.holds(l, k) })
}

// inlineLayersOnPages reports whether the stacking context of paragraph box bx
// paints its positioned inline elements on pages: not those of an absolutely
// positioned box that is no stacking context, which pages can place on its own
// with what it paints (printAbs).
func inlineLayersOnPages(bx *Box) bool {
	for ; bx != nil && !stacking(bx); bx = bx.parent {
		if bx.pcs != nil && bx.pcs.Position == style.PositionAbsolute {
			return false
		}
	}
	return true
}

// collectInlines appends to p.items the positioned inline elements of
// paragraph box bx, which are painted by its stacking context (Box.ilay),
// and calls add for its atomic inlines and for the out-of-flow boxes of its
// content, its siblings after it, to append theirs: all in tree order. What
// is inside an element that is a stacking context goes with it, sorted by
// z-index around it; with nest, what is inside a group does not (inlineGroup
// collects it). in is the group whose content is collected, or -1 for the
// whole paragraph.
func (p *painter) collectInlines(bx *Box, in int, nest bool, add func(k *Box)) {
	pa, oof := bx.para, bx.anchoredKids()
	// open are the stacking contexts around what comes next: the last
	// inline inside each, the end of its boxes, its item and the first of
	// its containers in p.bars.
	type context struct {
		last, boxEnd, item, bars int
	}
	var buf [4]context
	open := buf[:0]
	// leave ends the contexts that do not hold inline k (or, for k < 0,
	// box b of the paragraph).
	leave := func(k, b int) {
		for n := len(open) - 1; n >= 0; n-- {
			c := open[n]
			if k >= 0 && k <= c.last || k < 0 && b < c.boxEnd {
				return
			}
			open = open[:n]
			p.sortItems(c.item+1, c.bars)
			own, in := p.items[c.item], p.items[c.item+1:]
			neg := 0
			for neg < len(in) && in[neg].z < 0 {
				neg++
			}
			copy(p.items[c.item:], in[:neg])
			p.items[c.item+neg] = own
			for i := c.item; i < len(p.items); i++ {
				p.items[i].z, p.items[i].space = own.z, own.space
			}
		}
	}
	// boxes adds the atomic inlines and out-of-flow boxes before box end
	// of the paragraph.
	i, j := 0, 0
	boxes := func(end int) {
		for {
			atom, out := math.MaxInt, math.MaxInt
			if i < len(pa.atoms) {
				atom = pa.atomBox[i]
			}
			if j < len(oof) {
				out = int(oof[j].anchorBox)
			}
			b := min(atom, out)
			if b >= end {
				return
			}
			leave(-1, b)
			if b == atom {
				if k := pa.atoms[i]; k.parent == bx {
					add(k)
				}
				i++
				continue
			}
			add(oof[j])
			j++
		}
	}
	skip := func(end int) {
		for i < len(pa.atoms) && pa.atomBox[i] < end {
			i++
		}
		for j < len(oof) && int(oof[j].anchorBox) < end {
			j++
		}
	}
	first, last, end := 0, len(pa.inlines)-1, math.MaxInt
	if in >= 0 {
		skip(pa.inlines[in].BoxStart)
		first, last, end = in+1, pa.lastIn(in), pa.inlines[in].BoxEnd
	}
	for _, l := range pa.layers {
		if l.k < first || l.k > last {
			continue
		}
		ln := &pa.inlines[l.k]
		boxes(ln.BoxStart)
		leave(l.k, 0)
		p.items = append(p.items, paintItem{bx: bx, z: l.z, piece: boxPiece(l.k + 1), space: contentSpace(bx)})
		switch {
		case nest && l.group:
			skip(ln.BoxEnd)
			first = pa.lastIn(l.k) + 1
		case l.stacks:
			open = append(open, context{pa.lastIn(l.k), ln.BoxEnd, len(p.items) - 1, len(p.bars)})
		}
	}
	boxes(end)
	leave(-1, math.MaxInt)
}

// inlineBody paints positioned inline element k of paragraph box bx in the
// list being recorded, with the content of the paragraph that is in no
// other one inside it, or as a group.
func (p *painter) inlineBody(bx *Box, k int) {
	p.dep(bx)
	c := p.textRect(bx)
	bx.para.prepare(p.t, max(c.Width(), 0))
	if bx.para.isGroup(k) {
		p.inlineGroup(bx, k, c.Origin())
		return
	}
	p.paintParagraph(bx, c.Origin(), k)
}

// inlineGroup paints inline element k of paragraph box bx, whose content box is
// at origin, with all that it holds inside its effects: as paintStacked and
// stackBody paint a box.
func (p *painter) inlineGroup(bx *Box, k int, origin gfx.Point) {
	p.kdep(bx)
	if bx.parent != nil {
		p.kdep(bx.parent) // the out-of-flow boxes of its content
	}
	cull, within := p.cull, p.within
	pops := p.pushInlineEffects(bx.para, k, origin)
	if cs := bx.para.inlineStyle(k); cs != nil && (!cs.Filter.IsEmpty() || !cs.BackdropFilter.IsEmpty()) {
		p.cull = false // filters pull in what is around
	}
	p.within = bx
	start, first := len(p.items), len(p.bars)
	p.collectInlines(bx, k, true, p.collectBox)
	p.sortItems(start, first)
	items := p.items[start:]
	i := 0
	for ; i < len(items) && items[i].z < 0; i++ {
		p.paintHoisted(bx, items[i])
	}
	p.paintParagraph(bx, origin, k)
	for ; i < len(items); i++ {
		p.paintHoisted(bx, items[i])
	}
	p.items = p.items[:start]
	p.popEffects(pops)
	p.cull, p.within = cull, within
}

// pushInlineEffects is pushEffects for inline element k of a paragraph whose
// content box is at origin.
func (p *painter) pushInlineEffects(para *paragraph, k int, origin gfx.Point) int {
	cs := para.inlineStyle(k)
	if cs == nil {
		return 0
	}
	if !cs.BackdropFilter.IsEmpty() && cs.Visibility == style.VisibilityVisible && cs.Opacity > 0 {
		var u gfx.Rect
		frags := para.fragments()
		for i := range frags {
			if frags[i].Inline == k {
				u = u.Union(para.fragBox(cs, &frags[i]))
			}
		}
		if g := p.geomOf(cs, u.Translate(origin.X, origin.Y)); !g.border.Rect.Empty() {
			p.b.BackdropFilterOpacity(g.border, cs.Opacity, cs.BackdropFilter.List()...)
		}
	}
	if cs.Opacity < 1 || !cs.Filter.IsEmpty() || cs.MixBlendMode != gfx.SrcOver || para.blends {
		p.b.PushLayer(cs.Opacity, cs.MixBlendMode, cs.Filter.List()...)
		return pushedLayer
	}
	return 0
}

// paintLayersHere paints the inline elements of posInl of paragraph box bx,
// whose content box is at origin, after the rest of the paragraph (pages,
// inlineLayersOnPages), in tree order: a group with all that it holds, the
// others with paint.
func (p *painter) paintLayersHere(bx *Box, origin gfx.Point, paint func(k int)) {
	last := -1
	for _, k := range bx.para.posInl {
		switch {
		case k <= last: // in the group before
		case bx.para.isGroup(k):
			p.inlineGroup(bx, k, origin)
			last = bx.para.lastIn(k)
		default:
			paint(k)
		}
	}
}

// atomLayer returns the part of paragraph box bx with atomic inline i,
// bx.kids[i] (text.Layout.BoxLayer).
func (bx *Box) atomLayer(i int) int {
	if pa := bx.para; i < len(pa.atomBox) {
		return pa.lay.BoxLayer(pa.atomBox[i])
	}
	return -1
}
