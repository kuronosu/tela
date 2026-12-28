package core

import (
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/layout"
	"github.com/kuronosu/tela/internal/style"
	"github.com/kuronosu/tela/internal/text"
)

// Hit-testing (ARCHITECTURE section 14) finds the element under a point:
// the box tree is walked in the reverse of the paint order of paint.go
// (stacking contexts, z-index, hoisted positioned boxes, in-flow boxes),
// with the geometry of the last paint (what is on screen), so it agrees
// with the pixels:
//
//   - a box is hit inside its snapped border box with its rounded
//     corners; outlines and shadows are not hit (CSS);
//   - the overflow clips of the ancestors that clip it in paint, with
//     their rounded corners, cut it, and so do the clip paths of the
//     stacking contexts it is in (cssfx.go);
//   - transforms (including the paint-phase deferred ones, TranslateFn)
//     are undone, so a scaled or moved box is hit where it is drawn; a
//     box with a singular transform (scale-0) is hit nowhere;
//   - a box with pointer-events: none or visibility: hidden is not hit
//     itself, but its descendants may be (both inherit, and a descendant
//     may set them back, as in CSS);
//   - inside a paragraph, a point on text hits the inline element (Span,
//     Strong, A...) whose text it is (text.Layout.HitTestLayer), or the
//     paragraph's element; a point on the border box of an inline
//     element's fragment (its padding, inline.go) hits that element; an
//     atomic inline (a button in the text) is hit as a box, a child of the
//     paragraph box; a point between lines or beside them hits the
//     paragraph's element.
//
// Disabled elements are hit like the others; dispatch skips their
// handlers (input.go). Inert elements (an exiting Presence child, the
// Inert prop) are not hit, nor are those outside the active modal overlay
// (overlay.go), whose ancestors are crossed but not hit themselves; pick
// mode's hit test (PickTest) hits both, and ignores pointer-events. The
// geometry is where boxes are painted (Box.u,
// the layout without the scroll offsets), and the point is moved into the
// scroll space of each box it is compared with (toSpace: the offsets of
// the scroll containers whose content layers hold it), so a scroll moves
// what is hit without placing the boxes again. A visible scrollbar takes
// the hit before what is painted under it, and after what is painted over
// it (barorder.go); the press then targets the container, and hitTest
// returns the bar with it.

// hitter is the state of a hit test. It reuses the painter for the
// snapped geometry and the collection of stacking participants.
type hitter struct {
	painter
	// bar is the scrollbar part the hit test found (scrollbar).
	bar barHit
	// box is the box whose hit gave the element found: the box itself,
	// or the paragraph box of the inline element hit (textsel.go reads
	// it); onText is the paragraph box when the point is on a cluster of
	// its text (not an inline box), for the auto cursor. A pointer keeps
	// both (hitPointer).
	box, onText *Box
	// pick: the hit test of pick mode (Tree.PickTest), which ignores
	// pointer-events and inertness.
	pick bool
	// only, when set, restricts the hit test to the boxes of one element
	// (Tree.ActionPoint): its box onlyBox, onlyBox's ancestors (the keys)
	// and its descendants; the others are not hit, as if not painted.
	only    map[*Box]bool
	onlyBox *Box
	// all: the participants are collected whether or not they may be under
	// the point, inside a container with a bar there that is painted among
	// them: its place is after the highest one (barorder.go).
	all bool
}

// HitTest returns the element under the point (x, y) of the window, in
// logical pixels: the primitive whose handlers an event there targets,
// the root for a point on nothing else, and nil outside the window or
// before the first frame.
func (t *Tree) HitTest(x, y float32) *Element {
	el, _ := t.hitTest(gfx.Point{X: x, Y: y})
	return el
}

// hitTest returns the element under pt and the scrollbar part there, if
// pt is on a visible scrollbar.
func (t *Tree) hitTest(pt gfx.Point) (*Element, barHit) {
	rb := t.rootBox
	h := &t.in.hit
	h.box, h.onText = nil, nil
	if rb == nil || rb.pcs == nil || !(gfx.Rect{X1: t.viewport.W, Y1: t.viewport.H}).Contains(pt) {
		return nil, barHit{}
	}
	h.t, h.scale = t, float64(t.scale)
	t.in.hitTests++
	if t.banded() && !t.SafeArea().Contains(pt) {
		// Nothing but backgrounds is painted there (insets.go).
		h.box = rb
		return hitTarget(rb), barHit{}
	}
	el := h.stacked(rb, pt)
	bar := h.bar
	h.bar = barHit{}
	clear(h.items)
	h.items = h.items[:0]
	return el, bar
}

// alive reports whether bx was painted and its element still exists and
// takes events: a box of an element unmounted since the last frame stays
// in its parent's children until the next box phase, and the boxes of an
// exiting Presence child are inert (presence.go).
func alive(bx *Box) bool {
	return bx.pcs != nil && bx.owner != nil && bx.owner.mounted && !bx.owner.inert
}

// takes reports whether box bx may be hit with its subtree: alive and not
// outside the active modal overlay. For pick mode (hitter.pick), inert
// boxes and those outside the modal are hit too.
func (h *hitter) takes(bx *Box) bool {
	if h.only != nil && !h.only[bx] && !boxUnder(bx, h.onlyBox) {
		return false
	}
	if h.pick {
		return bx.pcs != nil && bx.owner != nil && bx.owner.mounted
	}
	return alive(bx) && !blockedBox(bx)
}

// boxUnder reports whether bx is top or one of its descendants.
func boxUnder(bx, top *Box) bool {
	for b := bx; b != nil; b = b.parent {
		if b == top {
			return true
		}
	}
	return false
}

// PickTest returns the element under the point (x, y) of the window as
// pick mode finds it (instrument_pick.go), which Chrome's inspect picker
// follows: the box painted there, whatever its pointer-events, and inert
// elements (the Inert prop, an exiting Presence child, what an open modal
// blocks) included; boxes that are not painted (visibility: hidden) are
// still not hit. Otherwise it is HitTest.
func (t *Tree) PickTest(x, y float32) *Element {
	t.in.hit.pick = true
	el, _ := t.hitTest(gfx.Point{X: x, Y: y})
	t.in.hit.pick = false
	return el
}

// hitTarget returns the element a hit on box bx targets: its own, or the
// enclosing primitive of an anonymous box.
func hitTarget(bx *Box) *Element {
	if bx.el != nil {
		return bx.el
	}
	return bx.owner
}

// toSpace moves point p from scroll space from to scroll space to (the
// coordinates boxes painted in them use: see Box.u and layer.go).
func toSpace(p gfx.Point, from, to *scroller) gfx.Point {
	if from == to {
		return p
	}
	return moveSpace(p, from, to)
}

// moveSpace is toSpace between different spaces (kept apart so that
// toSpace inlines).
func moveSpace(p gfx.Point, from, to *scroller) gfx.Point {
	return p.Add(shiftOf(to)).Sub(shiftOf(from))
}

// contentSpace returns the scroll space of the content of bx: its own
// when its content moves (a content layer), else the one bx is in.
func contentSpace(bx *Box) *scroller {
	if s := bx.scr; s != nil && s.chunked {
		return s
	}
	return bx.space
}

// stacked hit-tests the stacking context bx; p is in the coordinates of
// the scroll space bx is painted in (its own transform not applied yet).
func (h *hitter) stacked(bx *Box, p gfx.Point) *Element {
	if !bx.hitBounds.Contains(p) {
		return nil
	}
	if bx != h.t.rootBox && !bx.pcs.Transform.IsIdentity() {
		inv, ok := bx.pcs.Transform.Matrix(bx.u).Invert()
		if !ok {
			return nil // a singular transform draws nothing
		}
		p = inv.Apply(p)
	}
	if bx != h.t.rootBox && !bx.pcs.ClipPath.IsNone() && !inClipPath(bx, p) {
		return nil // clipped away with everything it paints (cssfx.go)
	}
	start, first := len(h.items), len(h.bars)
	h.collectAt(bx, p)
	h.sortItems(start, first)
	items := h.items[start:]
	el := h.stackedOrder(bx, items, p)
	clear(h.items[start:])
	h.items = h.items[:start]
	return el
}

// collectAt appends to h.items the participants of the stacking context
// whose descendants are under bx that may be hit at p (in bx's scroll
// space): painter.collect, without the subtrees whose bounds miss p, unless
// h.all.
func (h *hitter) collectAt(bx *Box, p gfx.Point) {
	if bx.ilay {
		h.collectInlines(bx, -1, false, func(k *Box) {
			s := bx.space
			if k.parent != bx {
				s = bx.parent.space // an out-of-flow box of its content, its sibling
			}
			h.collectBoxAt(k, toSpace(p, bx.space, s), s)
		})
		return
	}
	for _, k := range bx.kids {
		if !k.withAnchor() {
			h.collectBoxAt(k, p, bx.space)
		}
	}
}

// collectBoxAt is collectAt for child k of a box in scroll space s, and p
// in s.
func (h *hitter) collectBoxAt(k *Box, p gfx.Point, s *scroller) {
	pk := toSpace(p, s, k.space)
	// (The out-of-flow boxes collected with a paragraph can be outside its
	// bounds.)
	if !h.all && !k.ilay && !k.hitBounds.Contains(pk) || k.ls.Display == layout.DisplayNone || k.pcs == nil || k.hiddenAtom {
		return
	}
	if participant(k) {
		h.items = append(h.items, paintItem{bx: k, z: zIndex(k), space: k.space})
		if stacking(k) {
			return
		}
	}
	all := h.all
	if k.barsOut() {
		if !all {
			_, part := k.scr.barAt(pk)
			h.all = part != barNone
		}
		if h.all {
			h.bars = append(h.bars, k.scr)
		}
	}
	if !h.all || k.hasPart {
		h.collectAt(k, pk)
	}
	h.all = all
}

// stackedOrder walks the layers of stacking context bx from the top:
// its scrollbars, participants with z >= 0 and the bars among them, the
// content and in-flow children, the participants with a negative z, the box
// itself.
func (h *hitter) stackedOrder(bx *Box, items []paintItem, p gfx.Point) *Element {
	if bx.scr != nil {
		if el := h.scrollbar(bx, p); el != nil {
			return el
		}
	}
	i := len(items) - 1
	for ; i >= 0 && items[i].z >= 0; i-- {
		if el := h.hoisted(bx, items[i], p); el != nil {
			return el
		}
	}
	if el := h.inner(bx, p); el != nil {
		return el
	}
	for ; i >= 0; i-- {
		if el := h.hoisted(bx, items[i], p); el != nil {
			return el
		}
	}
	if h.self(bx, p) {
		h.box = bx
		return hitTarget(bx)
	}
	return nil
}

// hoisted hit-tests participant it of stacking context root, inside the
// overflow clips of its containing-block chain (paintHoisted's clips); p
// is in root's scroll space.
func (h *hitter) hoisted(root *Box, it paintItem, p gfx.Point) *Element {
	e := it.bx
	pe := toSpace(p, root.space, e.space)
	if !e.hitBounds.Contains(pe) || !h.takes(e) {
		return nil
	}
	if it.piece > 0 && clipsOverflow(e.pcs) && !h.inClip(e, pe) {
		return nil
	}
	cb := containingBlock(e)
	for a := e.parent; a != nil && e != root; a = a.parent {
		if a == cb {
			if clipsOverflow(a.pcs) && !h.inClip(a, toSpace(p, root.space, a.space)) {
				return nil
			}
			cb = containingBlock(a)
		}
		if a == root {
			break
		}
	}
	switch {
	case it.piece == pieceBars:
		return h.scrollbar(e, pe)
	case it.piece > 0:
		return h.content(e, pe, int(it.piece-1))
	case stacking(e):
		return h.stacked(e, pe)
	}
	return h.flowBox(e, pe)
}

// flowBox hit-tests a box painted atomically: its children and content
// above itself.
func (h *hitter) flowBox(bx *Box, p gfx.Point) *Element {
	if el := h.inner(bx, p); el != nil {
		return el
	}
	if h.self(bx, p) {
		h.box = bx
		return hitTarget(bx)
	}
	return nil
}

// inner hit-tests the in-flow children (topmost first) and the content of
// bx, inside its overflow clip; p is in bx's scroll space.
func (h *hitter) inner(bx *Box, p gfx.Point) *Element {
	if s := bx.scr; s != nil && !s.barsOut {
		if el := h.scrollbar(bx, p); el != nil {
			return el
		}
	}
	if clipsOverflow(bx.pcs) && !h.inClip(bx, p) {
		return nil
	}
	layer := text.AllLayers
	if bx.ilay {
		layer = -1
	}
	return h.content(bx, p, layer)
}

// content hit-tests the in-flow children and the content of bx, or, of a
// paragraph whose positioned inline elements are painted by its stacking
// context (Box.ilay), those in layer (text.Layout.InlineLayer).
func (h *hitter) content(bx *Box, p gfx.Point, layer int) *Element {
	for i := len(bx.kids) - 1; i >= 0; i-- {
		k := bx.kids[i]
		if layer != text.AllLayers && bx.atomLayer(i) != layer {
			continue
		}
		pk := toSpace(p, bx.space, k.space)
		if !k.hitBounds.Contains(pk) || k.ls.Display == layout.DisplayNone || !h.takes(k) || participant(k) || k.hiddenAtom {
			continue
		}
		if el := h.flowBox(k, pk); el != nil {
			return el
		}
	}
	if bx.mode == modeParagraph {
		if el := h.text(bx, toSpace(p, bx.space, contentSpace(bx)), layer); el != nil {
			h.box = bx
			return el
		}
	}
	return nil
}

// scrollbar returns the scroll container bx when p is on one of its
// visible scrollbars, recording the part hit.
func (h *hitter) scrollbar(bx *Box, p gfx.Point) *Element {
	i, part := bx.scr.barAt(p)
	if part == barNone {
		return nil
	}
	h.bar = barHit{s: bx.scr, axis: i, part: part, at: p}
	h.box = bx
	return hitTarget(bx)
}

// self reports whether bx itself is hit: inside its border box, visible
// and accepting pointer events.
func (h *hitter) self(bx *Box, p gfx.Point) bool {
	cs := bx.pcs
	if cs.Visibility != style.VisibilityVisible || bx.portal {
		return false // a portal layer is not hit itself (portal.go)
	}
	if h.pick {
		return rrectContains(h.geom(bx).border, p) // pointer-events and the modal play no part
	}
	if cs.PointerEvents == style.PointerEventsNone {
		return false
	}
	if bx != h.t.rootBox && bx.owner != nil && bx.owner.outside != outsideNo {
		return false // outside the active modal (overlay.go); the root takes the press
	}
	return rrectContains(h.geom(bx).border, p)
}

// inClip reports whether p is inside the overflow clip of bx.
func (h *hitter) inClip(bx *Box, p gfx.Point) bool {
	return rrectContains(h.overflowClip(bx), p)
}

// text returns the inline element whose text of paragraph box bx is under
// p (in the scroll space of bx's content), or nil for a point off the text
// or on text of the paragraph's own element (the caller hit-tests the box
// itself next). layer is content's.
func (h *hitter) text(bx *Box, p gfx.Point, layer int) *Element {
	para := bx.para
	if para == nil || para.lay == nil || para.empty {
		return nil
	}
	c := contentRect(bx.u, bx.ld.Layout())
	lp := gfx.Point{X: p.X - c.X0, Y: p.Y - c.Y0}
	fk, fline := -1, -1
	if len(para.inl) > 0 {
		// The decorations of inline elements (inline.go): under the text
		// of their line, over the lines before.
		fk, fline = para.fragmentAt(lp, layer)
	}
	frag := func() *Element {
		if fk >= 0 && para.inl[fk].mounted {
			return para.inl[fk]
		}
		return nil
	}
	hit, ok := para.lay.HitTestLayer(lp.X, lp.Y, layer)
	if ok && hit.Box < 0 {
		cs := bx.cs
		if hit.Cluster >= 0 {
			cs = targetStyle(bx, para.targetAt(para.lay.Cluster(hit.Cluster).TextStart))
		}
		if cs.Visibility == style.VisibilityVisible {
			h.onText = bx // on its text or its ellipsis (the auto cursor)
		}
	}
	if !ok || hit.Cluster < 0 || hit.Box >= 0 {
		return frag()
	}
	if fk >= 0 && fline > hit.Line {
		return frag()
	}
	owner := bx.owner
	for el := para.targetAt(para.lay.Cluster(hit.Cluster).TextStart); el != nil && el != owner; el = el.styleParent() {
		if !el.mounted || el.kind != elemPrimitive || !h.pick && (el.inert || el.outside != outsideNo) {
			continue
		}
		if cs := el.box.cs; cs != nil && (h.pick || cs.PointerEvents == style.PointerEventsAuto) && cs.Visibility == style.VisibilityVisible {
			return el
		}
	}
	return frag()
}

// rrectContains reports whether p is inside rr (half-open edges, like
// gfx.Rect.Contains), its elliptical corners included.
func rrectContains(rr gfx.RRect, p gfx.Point) bool {
	r := rr.Rect
	if !r.Contains(p) {
		return false
	}
	// The corners: top-left, top-right, bottom-right, bottom-left.
	for i, c := range rr.Radii {
		if c.X <= 0 || c.Y <= 0 {
			continue
		}
		cx, cy := r.X0+c.X, r.Y0+c.Y
		inX, inY := p.X < cx, p.Y < cy
		switch i {
		case 1:
			cx, inX = r.X1-c.X, p.X > r.X1-c.X
		case 2:
			cx, inX = r.X1-c.X, p.X > r.X1-c.X
			cy, inY = r.Y1-c.Y, p.Y > r.Y1-c.Y
		case 3:
			cy, inY = r.Y1-c.Y, p.Y > r.Y1-c.Y
		}
		if !inX || !inY {
			continue
		}
		dx := float64(p.X-cx) / float64(c.X)
		dy := float64(p.Y-cy) / float64(c.Y)
		return float64(dx*dx)+float64(dy*dy) <= 1
	}
	return true
}

// ---------------------------------------------------------------------
// Local coordinates.

// geomBox returns the box whose border box gives el its local
// coordinates: its own box when it is in the box tree; for an inline
// element of a paragraph (which has no box of its own) the paragraph's;
// for a display: contents or not painted element, the nearest ancestor's.
func (t *Tree) geomBox(el *Element) *Box {
	for e := el; e != nil; e = e.styleParent() {
		if e.kind != elemPrimitive {
			continue
		}
		b := e.box
		if b.inPara != nil && alive(b.inPara) {
			return b.inPara
		}
		if b.pcs != nil && (b.parent != nil || b == t.rootBox) {
			return b
		}
	}
	return nil
}

// localPoint returns the window point p in the coordinates of el's border
// box: the scroll offsets and every transform of its box and of the box's
// ancestors undone, relative to its top-left corner.
func (t *Tree) localPoint(el *Element, p gfx.Point) gfx.Point {
	bx := t.geomBox(el)
	if bx == nil {
		return p
	}
	return t.boxPoint(bx, p)
}

// eventPoint returns the window point p as the events of el give it (LocalX
// and LocalY): from its border box, as localPoint; for a Canvas from its
// content box, which is where the coordinates of its drawing start (ADR-319).
func (t *Tree) eventPoint(el *Element, p gfx.Point) gfx.Point {
	l := t.localPoint(el, p)
	if bx := t.geomBox(el); bx != nil && bx.med != nil && bx.med.cnv != nil {
		l = l.Sub(bx.med.cnv.origin())
	}
	return l
}

// boxPoint returns the window point p in the coordinates of painted box
// bx's border box (localPoint).
func (t *Tree) boxPoint(bx *Box, p gfx.Point) gfx.Point {
	chain := t.in.chain[:0]
	for b := bx; b != nil; b = b.parent {
		chain = append(chain, b)
	}
	var space *scroller
	for i := len(chain) - 1; i >= 0; i-- {
		b := chain[i]
		p, space = toSpace(p, space, b.space), b.space
		if b == t.rootBox || b.pcs == nil || b.pcs.Transform.IsIdentity() {
			continue
		}
		if inv, ok := b.pcs.Transform.Matrix(b.u).Invert(); ok {
			p = inv.Apply(p)
		}
	}
	clear(chain)
	t.in.chain = chain[:0]
	return p.Sub(bx.u.Origin())
}

// windowRect returns the unsnapped border box of bx in window coordinates
// (transforms ignored): where it is painted, moved by the scroll offsets.
func windowRect(bx *Box) gfx.Rect {
	d := shiftOf(bx.space)
	return bx.u.Translate(-d.X, -d.Y)
}
