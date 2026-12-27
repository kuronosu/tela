package core

import (
	"cmp"
	"image"
	"image/color"
	"slices"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
	"github.com/kuronosu/tela/internal/layout"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/style"
)

// Insets (ADR-396): a phone's window is the whole screen, with the bars of
// the system, the cutouts of the screen and the on-screen keyboard over it
// (platform.Metrics).
//
// # Layout
//
// The content stays out of the insets as it stays below the fallback title
// bar (chrome.go): the root box gets them as borders in its layout style
// only, so the containing block of the page, of fixed boxes and of portal
// layers is the safe area, and the viewport units, the breakpoints and the
// floating elements see its size. Nothing is translated: a box, a pointer
// and a caret are in window coordinates.
//
// With Config.EdgeToEdge only the keyboard is kept out, and the classes
// pt-safe, pb-safe and the others give the rest (style.Context.Safe).
//
// # Painting
//
// The bands are what the window has outside the safe area. They show the
// canvas and the backgrounds of the edge boxes, which go on to the edges of
// the window (edgeBox.ext), gradients and images included, so that they have
// no seam where the safe area ends. An edge box is inside another one (its
// parent, or its containing block when it is absolute or fixed), is painted
// plain (no filter, mask, blend mode nor transform but a translation), and
//
//   - covers the safe area while nothing around it is scrolled, as a page
//     and the scrim of a dialog; or
//   - is a bar (edgeBox.bar): it covers one axis of the safe area and lies
//     along an edge of it, as a header, tabs at the bottom or a rail.
//
// A bar goes on beyond the sides where it meets the edge of the safe area
// (barSides), provided that the corners of that side are square, and at the
// ends of such a side, where a rounded corner goes with it to the edge of the
// window: tabs with rounded top corners have no gaps beside them on a phone
// held sideways. It stays where it is when something scrolls it along that
// axis (what rests at the end of a list is not a bar), and when a box that
// clips it does. Its shadows and its other borders go with its background; a
// border along a side that goes on is not painted, as it would be a line in
// the middle of the bar. What is thinner than minBar is a line, and stays.
//
// Everything else is cut where the safe area ends:
//
//   - The stacking contexts that are edge boxes in window space, and the
//     root, are bare: they are painted without the clip of the safe area,
//     with their opacity, their translation and their backdrop filter, and
//     put it around what they paint inside, but for the bare ones. So a sheet
//     that slides takes what it has beyond the safe area with it.
//   - The background of the other edge boxes, a page in flow or one that
//     scrolls, is painted twice: where it always was, under the clip, and in
//     the bands before that (paintBands). So the lists of the content are
//     those of a window without insets, and scroll as they do.
//
// A window without insets, every desktop's, has no edge boxes, and a desktop's
// app does not carry what finds them (phone.go).

// insetState is what the system puts over the window, and what the layout
// makes of it.
type insetState struct {
	safe     platform.Insets
	keyboard float32
	// edgeToEdge: the content goes under the bars (Config.EdgeToEdge).
	edgeToEdge bool
	// in is what the layout keeps the content out of.
	in platform.Insets
}

// SetInsets sets what the bars of the system and the cutouts of the screen
// cover of the window along its edges, and how much of its bottom the
// on-screen keyboard does (platform.Metrics).
func (t *Tree) SetInsets(safe platform.Insets, keyboard float32) {
	s := &t.insets
	if s.safe == safe && s.keyboard == keyboard {
		return
	}
	s.safe, s.keyboard = safe, keyboard
	left := platform.Insets{} // for the classes
	if s.in = safe; s.edgeToEdge {
		left, s.in = safe, platform.Insets{}
		left.Bottom = max(left.Bottom-keyboard, 0)
	}
	s.in.Bottom = max(s.in.Bottom, keyboard)
	t.cx.Safe = style.Sides[float32]{Top: left.Top, Right: left.Right, Bottom: left.Bottom, Left: left.Left}
	t.cx.Viewport = t.contentSize()
	t.restyleAll() // perf: only elements whose classes use vw, vh, breakpoints or the insets
}

// banded reports whether something of the window is outside the safe area.
func (t *Tree) banded() bool { return phoneOnly != nil && t.insets.in != (platform.Insets{}) }

// SafeArea returns the part of the window that shows content, in window
// coordinates: the window less the insets.
func (t *Tree) SafeArea() gfx.Rect {
	in, w, h := &t.insets.in, t.viewport.W, t.viewport.H
	r := gfx.Rect{X0: min(in.Left, w), Y0: min(in.Top, h)}
	r.X1, r.Y1 = max(w-in.Right, r.X0), max(h-in.Bottom, r.Y0)
	return r
}

// contentSize returns the logical size of the window's content area: the
// window less the insets and the fallback title bar.
func (t *Tree) contentSize() gfx.Size { return t.contentArea().Size() }

// contentArea returns the content area in window coordinates: the safe area
// below the fallback title bar.
func (t *Tree) contentArea() gfx.Rect {
	r := t.SafeArea()
	r.Y0 = min(r.Y0+t.chrome.h, r.Y1)
	return r
}

// bandBorders adds the insets and the band of the fallback title bar to
// the root's layout style ls.
func (t *Tree) bandBorders(ls *layout.Style) {
	add := func(b *layout.Dim, v float32) {
		switch {
		case v <= 0:
		case b.Unit == layout.UnitPx:
			*b = layout.Px(b.Value + v)
		default:
			*b = layout.Px(v)
		}
	}
	a := t.contentArea()
	add(&ls.Border.Top, a.Y0)
	add(&ls.Border.Right, t.viewport.W-a.X1)
	add(&ls.Border.Bottom, t.viewport.H-a.Y1)
	add(&ls.Border.Left, a.X0)
}

// ---------------------------------------------------------------------
// Edge boxes.

// edgeBox is what the place gives a box whose background reaches the edges
// of the window. A changed one is another pointer.
type edgeBox struct {
	// ext is the border box its background is painted for.
	ext gfx.Rect
	// sides are the sides it goes on beyond, whether the window has a band
	// there or not.
	sides uint8
	// bar: it covers one axis of the safe area, or has rounded corners. Its
	// decorations and its overflow clip are those of ext (barGeom).
	bar bool
	// bare: it is painted without the clip of the safe area, as the stacking
	// context that paints it is.
	bare bool
}

// The sides of a box, in the order of boxGeom.bw: side 1<<i is between the
// corners i and i+1.
const (
	sideTop uint8 = 1 << iota
	sideRight
	sideBottom
	sideLeft

	sidesX, sidesY = sideLeft | sideRight, sideTop | sideBottom
)

const (
	// edgeSlack is how far from the edge of the safe area a box still meets
	// it: layouts round.
	edgeSlack = 1
	// minBar is the least thickness of a bar: a separator or the track of a
	// progress bar along the edge would fill a whole band.
	minBar = 12
)

// placeEdge decides, when bx is placed, whether it is an edge box, and
// reports whether that changed.
func (t *Tree) placeEdge(bx, parent *Box) bool {
	return (bx.edge != nil || t.banded()) && phoneOnly.place(t, bx, parent)
}

func (t *Tree) placeEdgeBox(bx, parent *Box) bool {
	old := bx.edge
	e, ok := t.edgeOf(bx, parent)
	switch {
	case !ok && old == nil || ok && old != nil && *old == e:
		return false
	case !ok:
		bx.edge = nil
	default:
		n := e // allocated here alone
		bx.edge = &n
	}
	if old == nil || !ok || old.bare != e.bare {
		t.lay.needFull = true // lists that no input of theirs tells
	}
	return true
}

// edgeOf returns the edge box of bx, a child of parent, both placed.
func (t *Tree) edgeOf(bx, parent *Box) (e edgeBox, ok bool) {
	if !t.banded() {
		return e, false
	}
	win := gfx.Rect{X1: t.viewport.W, Y1: t.viewport.H}
	if parent == nil {
		return edgeBox{ext: win, sides: sidesX | sidesY, bare: true}, true
	}
	const slack = edgeSlack
	u, a := bx.u, t.contentArea()
	spanX := u.X0 <= a.X0+slack && u.X1 >= a.X1-slack
	spanY := u.Y0 <= a.Y0+slack && u.Y1 >= a.Y1-slack
	if !spanX && !spanY {
		return e, false // most boxes
	}
	cs := bx.pcs
	if cs == nil || cs.WillChange || !cs.Filter.IsEmpty() ||
		cs.MixBlendMode != gfx.SrcOver || !cs.ClipPath.IsNone() || !cs.Mask.IsNone() ||
		cs.Position == style.PositionSticky || bx.flt != nil || layoutActive(bx) {
		return e, false
	}
	moved := !cs.Transform.IsIdentity()
	if moved && !translates(&cs.Transform) {
		return e, false
	}
	outer := parent
	if cs.Position == style.PositionAbsolute || cs.Position == style.PositionFixed {
		outer = containingBlock(bx)
	}
	if outer == nil || outer.edge == nil {
		return e, false
	}
	e.sides = sidesX | sidesY
	if e.bar = !spanX || !spanY || cs.Radius != (style.Corners[style.LP]{}) || outer.edge.bar; e.bar {
		if e.sides = barSides(bx, outer, u, a, spanX, spanY); e.sides == 0 {
			return e, false
		}
	}
	// The stacking context that paints it: the boxes on the way that are not
	// edge boxes paint nothing around it.
	sc := parent
	for ; sc.parent != nil && !stacking(sc); sc = sc.parent {
	}
	for b := parent; b != outer && b != nil; b = b.parent {
		if b.edge == nil && stacking(b) && (grouped(b) || b.pcs.MixBlendMode != gfx.SrcOver || !b.pcs.Mask.IsNone() || !b.pcs.ClipPath.IsNone()) {
			return e, false
		}
	}
	// How far the scroll containers around it move it, to the left and up. A
	// bar is not moved across its edge (barSides).
	var x0, x1, y float32
	for s := bx.space; s != nil; s = s.outer() {
		if s.own() {
			return e, false
		}
		if s.rtl {
			x0 += s.max.X
		} else {
			x1 += s.max.X
		}
		y += s.max.Y
	}
	// A side that leaves the edge of the safe area at some offset stays
	// where it is: the content goes on beyond it.
	e.ext = u
	grow := func(by float32) float32 { // the offset is rounded to a device pixel
		if by > 0 {
			return by + slack
		}
		return 0
	}
	if e.sides&sideTop != 0 {
		e.ext.Y0 = min(u.Y0, win.Y0)
	}
	if e.sides&sideLeft != 0 && u.X0+x0 <= a.X0+slack {
		e.ext.X0 = min(u.X0, win.X0-grow(x0))
	}
	if e.sides&sideRight != 0 && u.X1-x1 >= a.X1-slack {
		e.ext.X1 = max(u.X1, win.X1+grow(x1))
	}
	if e.sides&sideBottom != 0 && u.Y1-y >= a.Y1-slack {
		e.ext.Y1 = max(u.Y1, win.Y1+grow(y))
	}
	if e.bar && e.sides&t.bandSides() == 0 {
		return e, false // nothing to paint
	}
	e.bare = bareBox(sc) && bx.space == nil && stacking(bx)
	if !e.bare && (moved || grouped(bx)) {
		return e, false // its effects are around its content too
	}
	return e, true
}

// barSides returns the sides that bx, which covers the safe area a along the
// axes spanX and spanY, goes on beyond as a bar. u is its border box and
// outer, an edge box, contains it.
func barSides(bx, outer *Box, u, a gfx.Rect, spanX, spanY bool) uint8 {
	// The sides that meet the edge.
	var at uint8
	if spanX || spanY && min(u.X1, a.X1)-max(u.X0, a.X0) >= minBar {
		if u.X0 <= a.X0+edgeSlack {
			at |= sideLeft
		}
		if u.X1 >= a.X1-edgeSlack {
			at |= sideRight
		}
	}
	if spanY || spanX && min(u.Y1, a.Y1)-max(u.Y0, a.Y0) >= minBar {
		if u.Y0 <= a.Y0+edgeSlack {
			at |= sideTop
		}
		if u.Y1 >= a.Y1-edgeSlack {
			at |= sideBottom
		}
	}
	// Those that a box around it moves, clips or has a border along.
	if !outer.edge.bar {
		b := &outer.pcs.Border
		for i, side := range [4]*style.Border{&b.Top, &b.Right, &b.Bottom, &b.Left} {
			if side.Width > 0 {
				at &^= 1 << i
			}
		}
	}
	fixed := bx.pcs.Position == style.PositionFixed
	for c := outer; c != nil && at != 0; c = containingBlock(c) {
		if c.edge == nil || c.parent == nil && fixed { // the root does not scroll what is fixed
			break
		}
		if s := c.scr; s != nil {
			if !spanX && (s.max.X > 0 || c.parent != nil && userAxis(c.pcs.OverflowX)) {
				at &^= sidesX
			}
			if !spanY && (s.max.Y > 0 || c.parent != nil && userAxis(c.pcs.OverflowY)) {
				at &^= sidesY
			}
		}
		if clipsOverflow(c.pcs) {
			at &= c.edge.sides
		}
		fixed = c.pcs.Position == style.PositionFixed
	}
	// The sides it lies along, whose corners are square, and their ends.
	r := &bx.pcs.Radius
	corners := [4]style.LP{r.TopLeft, r.TopRight, r.BottomRight, r.BottomLeft}
	var along uint8
	for i := range corners {
		side := uint8(1) << i
		if at&side != 0 && (side&sidesY != 0 || spanY) && corners[i] == (style.LP{}) && corners[(i+1)%4] == (style.LP{}) {
			along |= side
		}
	}
	ends := uint8(0)
	if along&sidesX != 0 {
		ends |= sidesY
	}
	if along&sidesY != 0 {
		ends |= sidesX
	}
	return along | at&ends
}

// translates reports whether m does nothing but move the box.
func translates(m *style.Transform) bool {
	return m.Rotate == 0 && m.ScaleX == 1 && m.ScaleY == 1 && m.SkewX == 0 && m.SkewY == 0
}

// bandSides returns the sides of the window that something covers.
func (t *Tree) bandSides() (sides uint8) {
	in := &t.insets.in
	for i, v := range [4]float32{in.Top, in.Right, in.Bottom, in.Left} {
		if v > 0 {
			sides |= 1 << i
		}
	}
	return sides
}

// grouped reports whether bx has effects, now or as they change, around what
// it paints that an edge box may have when it is bare.
func grouped(bx *Box) bool {
	return bx.pcs.Opacity < 1 || !bx.pcs.BackdropFilter.IsEmpty() || deferredLayer(bx)
}

// markEdges marks, for a partial place, the boxes that are edge boxes or
// may become one: it depends on the offsets of the scroll containers around
// them, which their place does not read otherwise.
func (t *Tree) markEdges() {
	if t.banded() {
		phoneOnly.mark(t)
	}
}

func (t *Tree) markEdgeBoxes() {
	var walk func(b *Box)
	walk = func(b *Box) {
		for _, k := range b.kids {
			if k.pcs == nil || k.ls.Display == layout.DisplayNone {
				continue
			}
			if k.edge != nil {
				t.markPlace(k)
			} else if _, ok := t.edgeOf(k, b); ok {
				t.markPlace(k)
			}
			if k.edge != nil || k.hasPart {
				walk(k)
			}
		}
	}
	if t.rootBox != nil {
		walk(t.rootBox)
	}
}

// sameEdge reports whether placed box bx is an edge box as when it was
// placed, by its paint style now.
func (t *Tree) sameEdge(bx *Box) bool {
	return !t.banded() || bx.parent == nil || phoneOnly.same(t, bx)
}

func (t *Tree) sameEdgeBox(bx *Box) bool {
	e, ok := t.edgeOf(bx, bx.parent)
	return ok == (bx.edge != nil) && (!ok || e == *bx.edge)
}

// bgGeom returns the geometry the background and the backdrop of bx are
// painted with.
func (p *painter) bgGeom(bx *Box) boxGeom {
	if bx.edge == nil {
		return p.geom(bx)
	}
	if bx.edge.bar {
		return p.barGeom(bx)
	}
	return p.geomOf(bx.pcs, bx.edge.ext)
}

// barGeom returns the geometry that bar bx is painted with: that of its box
// grown to the edges of the window, with the radii it has, and without the
// borders of the sides that go on in a band.
func (p *painter) barGeom(bx *Box) boxGeom {
	g := p.geom(bx)
	g.border.Rect = p.snapRect(bx.edge.ext)
	grown := bx.edge.sides & p.t.bandSides()
	for i := range g.bw {
		if grown&(1<<i) != 0 {
			g.bw[i] = 0
		}
	}
	g.padding = insetRRect(g.border, g.bw[0], g.bw[1], g.bw[2], g.bw[3])
	return g
}

// barBox reports whether bx is a bar.
func barBox(bx *Box) bool { return bx.edge != nil && bx.edge.bar }

// bareBox reports whether bx is painted without the clip of the safe area,
// which it puts around its content.
func bareBox(bx *Box) bool { return bx.edge != nil && bx.edge.bare }

// openSafe pushes the clip of the safe area around what bare box bx paints
// inside; it reports whether it did, for closeSafe.
func (p *painter) openSafe(bx *Box) bool {
	if !bareBox(bx) {
		return false
	}
	p.b.PushClipRect(p.snapRect(p.t.SafeArea()))
	return true
}

func (p *painter) closeSafe(open bool) {
	if open {
		p.b.PopClip()
	}
}

// paintItem paints participant it of stacking context sc: inside the safe
// area, and its background in the bands, unless it paints both itself. An
// inline element has no background there.
func (p *painter) paintItem(sc *Box, it paintItem) {
	e := it.bx
	if !bareBox(sc) || it.piece == 0 && bareBox(e) {
		p.paintHoisted(sc, it)
		return
	}
	if it.piece == 0 && (e.edge != nil || e.hasEdge) {
		p.paintBands(sc, e)
	}
	open := p.openSafe(sc)
	p.paintHoisted(sc, it)
	p.closeSafe(open)
}

// paintBands paints in the bands the backgrounds of e, a participant of bare
// stacking context sc, and of the edge boxes in it; with e nil, of those
// that sc paints in flow.
func (p *painter) paintBands(sc, e *Box) {
	if !bareBox(sc) {
		return
	}
	start := len(p.edges)
	if e != nil {
		p.edgeStack(e)
	} else {
		p.edgeFlow(sc)
	}
	edges := slices.DeleteFunc(p.edges[start:], func(b *Box) bool {
		cs := b.pcs
		return cs.BackgroundColor.A == 0 && len(cs.Backgrounds) == 0 && (!b.edge.bar || len(cs.BoxShadows) == 0 && cs.Border == (style.ComputedStyle{}).Border)
	})
	win, safe := gfx.Rect{X1: p.t.viewport.W, Y1: p.t.viewport.H}, p.snapRect(p.t.SafeArea())
	for i, band := range [...]gfx.Rect{
		{X1: win.X1, Y1: safe.Y0},
		{Y0: safe.Y1, X1: win.X1, Y1: win.Y1},
		{Y0: safe.Y0, X1: safe.X0, Y1: safe.Y1},
		{X0: safe.X1, Y0: safe.Y0, X1: win.X1, Y1: safe.Y1},
	} {
		if len(edges) == 0 || band.Empty() {
			continue
		}
		p.b.PushClipRect(band)
		for _, b := range edges {
			clips := p.pushBarClips(b, sc)
			piece := p.piece
			p.piece = pieceBand - boxPiece(i)
			st := p.enter(b.space, b, b, sc)
			p.piece = piece
			if st != enterKept {
				p.paintEdge(b)
			}
			if st == enterNew {
				p.leave()
			}
			for range clips {
				p.b.PopClip()
			}
		}
		p.b.PopClip()
	}
	clear(p.edges[start:])
	p.edges = p.edges[:start]
}

// pushBarClips pushes the overflow clips of the bars that edge box b, painted
// by stacking context sc, is in, and returns how many: the rounded corners of
// a bar cut what is in it in the bands too.
func (p *painter) pushBarClips(b, sc *Box) (n int) {
	for c := b; c != sc; {
		if c = containingBlock(c); c == nil || !barBox(c) {
			break
		}
		p.odep(c)
		if clipsOverflow(c.pcs) && c.space == p.space && p.pushOverflowClip(c) {
			n++
		}
	}
	return n
}

// paintEdge paints the background of edge box b in the list being recorded,
// and all the decorations of a bar.
func (p *painter) paintEdge(b *Box) {
	p.dep(b)
	if b.pcs.Visibility == style.VisibilityVisible {
		g := p.bgGeom(b)
		if b.edge.bar {
			p.paintDecor(b.pcs, &g, &g, b.ld.Layout().Padding, false, nil)
			return
		}
		p.paintBackground(b.pcs, &g, b.ld.Layout().Padding, false, nil)
	}
}

// edgeFlow appends to p.edges the edge boxes that bx paints in flow, in
// tree order.
func (p *painter) edgeFlow(bx *Box) {
	p.kdep(bx)
	for _, k := range bx.kids {
		if k.edge == nil || k.ls.Display == layout.DisplayNone || participant(k) {
			continue
		}
		p.edgeAdd(k)
		p.edgeFlow(k)
	}
}

func (p *painter) edgeAdd(b *Box) {
	p.odep(b)
	p.dep(b)
	p.edges = append(p.edges, b)
}

// edgeStack appends participant e and the edge boxes painted with it, in
// painting order.
func (p *painter) edgeStack(e *Box) {
	if e.edge != nil {
		p.edgeAdd(e)
	}
	if !stacking(e) {
		p.edgeFlow(e)
		return
	}
	start := len(p.items)
	p.collect(e)
	items := p.items[start:]
	slices.SortStableFunc(items, func(a, b paintItem) int { return cmp.Compare(a.z, b.z) })
	flow := false
	for _, it := range items {
		if it.z >= 0 && !flow {
			flow = true
			p.edgeFlow(e)
		}
		if it.piece == 0 && (it.bx.edge != nil || it.bx.hasEdge) {
			p.edgeStack(it.bx)
		}
	}
	if !flow {
		p.edgeFlow(e)
	}
	p.items = p.items[:start]
}

// ---------------------------------------------------------------------
// The colors of the bars.

// setInsets gives the tree of v the insets of its window.
func (v *winView) setInsets(safe platform.Insets, keyboard float32) {
	if v.tree.insets.safe != safe {
		v.barsTold = false // the bars are over other pixels, damaged or not
	}
	v.tree.SetInsets(safe, keyboard)
}

// noDamage is the damage of a frame that shows what the window already does;
// nil is the whole window.
var noDamage = []image.Rectangle{}

// tellBarColors gives v's window the colors that the frame it shows has under
// the bars of the system, when they changed. damage is that of its present.
func (v *winView) tellBarColors(damage []image.Rectangle) {
	if phoneOnly != nil {
		phoneOnly.colors(v, damage)
	}
}

func (v *winView) sendBarColors(damage []image.Rectangle) {
	w, ok := v.win.(platform.BarColorer)
	t := v.tree
	safe := t.insets.safe
	if !ok || safe.Top <= 0 && safe.Bottom <= 0 || t.LastFrame() == nil {
		return
	}
	now := v.bars
	size := t.pixels(t.scale)
	for i, at := range [2]float32{safe.Top / 2, t.viewport.H - safe.Bottom/2} {
		y := min(max(int(at*t.scale), 0), size.Max.Y-1)
		row := image.Rect(0, y, size.Max.X, y+1)
		if v.barsTold && damage != nil && !slices.ContainsFunc(damage, row.Overlaps) {
			continue
		}
		now[i] = t.rowColor(row)
	}
	if !v.barsTold || now != v.bars {
		v.bars, v.barsTold = now, true
		w.SetBarColors(now[0], now[1])
	}
}

// rowColor returns the average color of the pixels of the last frame in
// row. The pixels of a frame that the GPU drew are not at hand, so the
// rasterizer draws them.
func (t *Tree) rowColor(row image.Rectangle) color.NRGBA {
	img := image.NewRGBA(row)
	raster.Clear(img, image.Rectangle{}, t.clearColor())
	raster.Render(img, t.LastFrame(), raster.Options{Scale: t.scale, Workers: 1})
	var r, g, b int
	for i := 0; i < len(img.Pix); i += 4 {
		r, g, b = r+int(img.Pix[i]), g+int(img.Pix[i+1]), b+int(img.Pix[i+2])
	}
	n := max(row.Dx(), 1)
	return color.NRGBA{R: uint8(r / n), G: uint8(g / n), B: uint8(b / n), A: 255}
}
