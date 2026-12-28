package core

import (
	"cmp"
	"math"
	"slices"

	"github.com/kuronosu/tela/internal/fmath"
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/layout"
	"github.com/kuronosu/tela/internal/style"
	"github.com/kuronosu/tela/internal/text"
)

// Paint phase (ARCHITECTURE sections 8 and 13): how boxes are painted.
// The paint phase records them into layers and composes the frame from
// them (layer.go, whose top comment describes layers, composition and
// damage); place (below) prepares the geometry first.
//
// # What a box paints
//
// Each box paints, in this order (decorate.go):
//
//  1. its outer box shadows, last listed first (CSS paints the first
//     shadow on top); DrawShadow clips them to the outside of the border
//     box, as CSS does;
//  2. its background: the color, then the image layers from the last to
//     the first, in the background painting area (background-clip) with
//     its rounded corners. Gradient and image layers (url() through the
//     registered assets, tela.BgImage; assets.go) are sized, positioned
//     and tiled per background-size, -position, -repeat and -origin, and
//     blended per background-blend-mode in a group of their own;
//     background-clip: text paints them in a layer masked by the glyphs
//     of the box's text (cssfx.go). The root's background color is the
//     canvas, painted over the whole viewport first;
//  3. its inset box shadows, inside the padding box (the inner border
//     edge with the inner radii), last listed first;
//  4. its border;
//  5. its content, in its content box: a paragraph's text (broken and
//     aligned at the content width first) or an image (placed by
//     object-fit and clipped to the content box's rounded corners;
//     media.go), and
//     its in-flow children, both clipped to the padding box with the
//     inner radii when overflow is not visible;
//  6. its outline, outside the border box: right after 5 for an outline
//     root, else later, by its outline root (below, "Outlines").
//
// Boxes with visibility: hidden or collapse skip 1-6 for themselves but
// still paint their children, which may be visible.
//
// # Scroll containers
//
// The content and in-flow children of a scroll container (scroll.go) are
// painted under its overflow clip, which leaves out the classic scrollbar
// gutters, and moved by its scroll offset, snapped to device pixels; its
// scrollbars (scrollbar.go) are painted after everything it paints itself,
// before its outline. Every box is painted at its layout position without
// the scroll offsets (Box.u), in the scroll space of the nearest scroll
// container with a content layer on its containing-block chain
// (Box.space): the painter opens a chunk of that space where needed
// (layer.go: enter), and the compositor moves it by the offsets, so an
// absolutely positioned descendant whose containing block is outside a
// scroll container does not scroll with it (CSS), and fixed boxes never
// move with the root. A sticky box is painted in a scroll space of its
// own, moved by its sticky offset (sticky.go).
// The overlay scrollbars of a container whose positioned descendants would
// cover them are painted after those, by its stacking context (barorder.go).
//
// # Stacking (ARCHITECTURE section 13, simplified CSS 2 appendix E)
//
// A box creates a stacking context when it has a z-index other than auto
// and is positioned or a flex item, is fixed, sticky or floating
// (floating.go), has opacity < 1, a transform, a filter, a backdrop
// filter, a mix-blend-mode, a clip-path, a mask or isolation: isolate, or runs a
// transform animation (anim.go) or a layout animation (layoutanim.go). The root is a stacking context. z-index on a
// box that is neither positioned nor a flex item does nothing, as in CSS.
//
// A stacking context paints its own decorations (1-4), then its
// descendants that are positioned or stacking contexts with a negative
// z-index (lowest first, tree order among equals), then its content and
// in-flow children (5), then the outlines of the boxes it paints in flow
// and its own (6, below), then those with z-index auto or 0 in tree
// order, then those with a positive z-index (lowest first), and finally
// its scrollbars. Positioned boxes without a z-index paint like stacking
// contexts but their own positioned descendants belong to the enclosing
// stacking context. Such a hoisted box keeps the overflow clips of its
// ancestors that are on its containing-block chain (an absolute box
// escapes the clip of a static ancestor between it and its containing
// block, as in CSS). The positioned inline elements of a paragraph, and
// those with an effect, are participants too, without a box of their own
// (inline.go).
// Among the participants are also the overlay scrollbars of containers that
// are no stacking contexts, each right after the highest one that its
// container contains (barorder.go).
//
// Simplifications: an in-flow box paints atomically (its background, its
// text and its children together, in tree order), while CSS paints the
// backgrounds of all in-flow descendants before any of their text; the
// two differ only when a later sibling overlaps earlier text. Flex items
// paint in box order, not in order-modified document order.
//
// # Outlines
//
// Like Blink (ADR-335), and as CSS 2 appendix E paints outlines after the
// content, the outline of a box painted in flow is painted after every
// in-flow box of its outline root: the nearest ancestor that is the root,
// positioned or a stacking context, or that paints atomically as an inline
// block (a flex or grid item, CSS Flexbox 1 section 4.3, or an atomic
// inline: atomicFlow). The root paints them after its content and in-flow
// children, in tree order with a box's descendants before it, then its own
// outline (Blink's descendant and self outline phases, before the
// normal-flow and positive z-order children), so a later block does not
// cover an outline while a later positioned box does. Each is painted
// under the overflow clips of its ancestors, in the scroll space of its
// box, in chunks of its own as a hoisted box is (hoistChain), so a scroll
// container or an overflow-hidden ancestor clips it and moves it with its
// content without painting it before the blocks after the container. The
// outlines of a paragraph's inline elements go with the paragraph's
// unless it clips its content. Which boxes are outline items (Box.oitem,
// ioutl) and which subtrees hold some (Box.outl) is decided when the boxes
// are placed; the lists read it like the participants (record.go).
//
// # Effects
//
// Around a stacking context, in this order: its transform
// (PushTransform with Transform.Matrix of its unsnapped border box, around
// everything it paints, outline included), its clip path (cssfx.go), its
// backdrop filter (BackdropFilter over its border box, before anything
// else of the box is painted), and one layer (PushLayer) with its opacity,
// filters and blend mode (a mask layer, PushMaskLayer, when it has a CSS
// mask: cssfx.go), also pushed, with nothing else, by a stacking
// context whose descendants blend, to isolate them (cssfx.go). Since the
// layer is a backdrop root, the backdrop filter is drawn before it, faded
// by the box's opacity on its own (and not drawn at opacity 0): the
// filtered backdrop at opacity a, then the box's content in a layer at
// opacity a, which is how Chromium composites them (ADR-084). The box's
// filters and blend mode do not apply to its backdrop. On pages, the
// effects of some boxes are bracket markers that each slice of a page
// pushes for it (print.go, "Painting").
//
// # Pixel snapping
//
// Like Chromium, the border box of every box is snapped to device pixels
// before its decorations are painted: each edge, in absolute logical
// coordinates without the scroll offsets (the coordinates of the enclosing
// transform's space under a transform; the offsets are whole device
// pixels, so snapping commutes with them), becomes round(edge × scale) /
// scale, rounding halves up (gfx.RoundDevice: an edge a float32 hair below
// a half device pixel is on the half, as in Blink's fixed-point layout),
// so a box keeps whole device pixels and adjacent boxes stay adjacent.
// Border and outline widths and outline offsets are snapped like CSS line
// widths (snapLineWidth): a width of at least one device pixel is floored
// to whole device pixels, a smaller non-zero one becomes one device pixel;
// layout uses the same snapped border widths (stylemap.go, inline.go). Radii are not snapped. Text and
// images are positioned from the unsnapped layout (text is snapped by the
// rasterizer, ADR-029). Text selection highlights and scrollbar tracks and
// thumbs are snapped like border boxes, so that at fractional scales the
// highlights of consecutive lines meet without a seam and the bars stay
// sharp (ADR-075). The scale is the Tree's (SetScale); a new scale
// repaints, and lays text out again (line boxes are quantized in device
// pixels, ADR-159).

// painter is the state of one paint pass.
type painter struct {
	t     *Tree
	b     *gfx.Builder
	scale float64
	// items is a stack of the stacking-context participants being
	// painted; each stacking context uses the part it appended.
	items []paintItem
	// bars is a stack of the containers whose bars are to be placed among
	// the items being collected (barorder.go).
	bars  []*scroller
	clips []*Box // scratch for hoisted boxes' ancestor clips
	// full: place places every box (layer.go), or, with part, the boxes
	// whose place can have changed (place.go). ref: a reference recording
	// (Tree.ReferenceFrame, record.go's check), which leaves the boxes'
	// noted inputs and the kept interest rects alone.
	full, part, ref bool
	// The list being recorded (layer.go): the scroll space it is painted
	// in, its interest rect, whether boxes outside the interest rect are
	// skipped, its layer, and the lists of the enclosing layers.
	space    *scroller
	interest gfx.Rect
	cull     bool
	layer    *layer
	targets  []target
	acts     []uint8 // scratch of paintHoisted
	// Pages (print.go): page is the page, from 1, whose fragments below
	// its parts of the document fillList paints (0: the document's
	// list), and stitch the box split across pages whose decorations
	// paintSelf paints, nil for none.
	page   int
	stitch *stitch
	// apart: a box's decorations are being recorded in a list of their
	// own (printDecorOf). dy: the effects and overflow clips pushed are
	// moved down by dy (composeDecor: from where the document's list draws
	// a box to where its row's fragment is).
	apart bool
	dy    float32
	// oitems is a stack of the outline items being painted (each outline
	// root uses the part it appended). piece is what is painted of the box
	// whose chunks are being opened: the box, its outline, its scrollbars or
	// one of its positioned inline elements (hoistChain), or its background
	// in a band.
	oitems []*Box
	piece  boxPiece
	// within is the paragraph box with the inline element whose group is being
	// painted (inlineGroup), nil for none: the overflow clips of the box and of
	// those around it are around the group.
	within *Box
	// edges is a stack of the edge boxes whose backgrounds are painted in
	// the bands (insets.go).
	edges []*Box
}

// boxPiece is a part of a box that is painted on its own: the box itself
// (0), its outlines (pieceOutline, "Outlines"), its scrollbars out of place
// (pieceBars, barorder.go), of an edge box its background in band i of the
// window (pieceBand-i, insets.go) or, of a paragraph, its positioned inline
// element k (k+1, inline.go).
type boxPiece int32

const (
	pieceOutline boxPiece = -1
	pieceBars    boxPiece = -2
	pieceBand    boxPiece = -3 // and less
)

// paintItem is a box painted by its stacking context out of tree order, or
// a positioned inline element of paragraph box bx or the scrollbars of
// container bx (piece).
type paintItem struct {
	bx    *Box
	z     int32
	piece boxPiece
	// space is the scroll space it is in, or that of the inline element
	// that is its stacking context (placeBars).
	space *scroller
}

// place records, for bx and its subtree, the paint-phase style, the
// unsnapped border box where it is painted (u: its layout position,
// without the scroll offsets) and the scroll space it is painted in (the
// nearest scroll container with a content layer on its containing-block
// chain, layer.go), and its ink and hit bounds. parent is bx's layout
// parent, placed already (nil for the root).
func (p *painter) place(bx *Box, parent *Box) {
	if bx.ls.Display == layout.DisplayNone {
		p.noteNone(bx)
		return
	}
	t := p.t
	t.stats.Placed++
	// Its marks are taken now: one made while its subtree is placed is
	// for the next place (place.go).
	bx.placeDirty, bx.dirtyBelow = false, false
	l := bx.ld.Layout()
	prev := bx.pcs
	oldPCS, oldSpace, oldOrigin := bx.pcs, bx.space, bx.u.Origin()
	oldContent := oldSpace
	if s := bx.scr; s != nil && s.chunked {
		oldContent = s
	}
	bx.pcs = bx.cs
	if bx.deferPaint {
		// The paint-phase deferred props, evaluated on every paint of
		// the box; the Values they read repaint it when they change.
		bx.pcs = t.resolveDeferred(bx, style.PhasePaint)
		if !p.ref && bx.cs.HasTextColorFn() && (prev == nil || prev.Text.Color != bx.pcs.Text.Color) {
			// The text below it is recolored when it is painted
			// (colorfn.go).
			t.stampText(bx.el)
		}
	}
	loc := l.Location
	var space *scroller
	if parent != nil {
		// The layout position; the scroll space of the containing block
		// (its own content's, when it is a scroll container with a
		// content layer): an in-flow box moves with its parent's content,
		// an absolute one with its containing block's, a fixed one never
		// with the root's.
		loc = loc.Add(parent.u.Origin())
		if cb := containingBlock(bx); cb != nil && (bx.pcs.Position != style.PositionFixed || cb != t.rootBox) {
			space = contentSpace(cb)
		}
		if t.pr != nil {
			loc.X -= paperSlide(bx, parent)
		}
	}
	bx.space = space
	bx.u = gfx.RectFromOriginSize(loc, l.Size)
	if t.pr != nil && stuckOnPaper(bx) {
		off := p.stickyOffset(bx, space)
		bx.u = bx.u.Translate(off.X, off.Y)
	}
	switch {
	case parent == nil:
		if !p.part {
			t.unlistAll()
		}
	case bx.flt != nil:
		// A floating element is painted in a scroll space of its own,
		// moved to its place by the float pass (floating.go).
		bx.space = floatSpace(bx, space)
		p.listIn(bx, listedFloat)
	case isSticky(bx):
		// Painted in a scroll space of its own, moved by its sticky
		// offset (sticky.go).
		bx.space = stickySpace(bx, space)
		p.placeSticky(bx)
		p.listIn(bx, listedSticky)
	default:
		p.listIn(bx, 0)
	}
	t.semPainted(bx, oldPCS)
	if bx.space != oldSpace && (bx.flt != nil || bx.stick != nil) {
		t.semGeomBox(bx) // its sticky or floating shift applies, or no longer (ownShift)
	}
	if bx.lanim != nil || t.wantsLayoutAnim(bx) {
		// Layout animations (layoutanim.go): the flip of this frame.
		p.layoutPlace(bx)
	}
	if s := bx.scr; s != nil {
		p.offset(s)
		p.placeScroller(bx, s)
	}
	if bx.deferPaint {
		bx.layerSC = bx != t.rootBox && stacking(bx)
	}
	edgeCh := p.t.placeEdge(bx, parent) // insets.go
	// The hit bounds are in the coordinates of bx's scroll space: the
	// children in it count as they are, the content of bx's content layer
	// as bx's scrollport (it clips them), and children in other spaces
	// (boxes that escape a scroll container) make them unbounded.
	sub := bx.u
	if pa := bx.para; pa != nil && bx.mode == modeParagraph && (len(pa.inl) > 0 || len(pa.posInl) > 0) {
		// Which of its inline elements are positioned, and where they all
		// are: read below, and selfInk does not always prepare the
		// paragraph (its ink may be cached, or it is invisible), whose
		// lines a size query leaves at another width.
		pa.setHeight(layout.InlineHeight(bx))
		pa.prepare(t, max(contentRect(bx.u, l).Width(), 0))
	}
	ink := p.selfInk(bx)
	if bx.mode == modeParagraph && bx.para != nil && len(bx.para.inl) > 0 && (bx.scr == nil || !bx.scr.chunked) {
		// The fragments of inline elements are hit where they are
		// painted, outside the box too (vertical padding).
		sub = sub.Union(bx.para.fragmentsBox(contentRect(bx.u, l).Origin()))
	}
	part, content, blend := false, false, false
	chunked := bx.scr != nil && bx.scr.chunked
	// The weight of bx's own painting (record.go, "Groups"): the boxes it
	// paints in flow outside groups, and the participants its stacking
	// context paints.
	wt, parts := 1, 0
	switch {
	case bx.kind == style.KindTexture || bx.kind == style.KindCanvas:
		wt = groupMin // a list of its own, recorded for every frame it shows (texture.go, canvas.go)
	case bx.mode == modeImage && bx.doc() != nil:
		wt = 2 // a drawing: its commands
	}
	// A partial place (place.go) places the children that hold a change,
	// all of them when what they read of bx changed (its origin, its paint
	// style, its children, the scroll space of its content), and the whole
	// subtree when what the out-of-flow boxes in it read changed (the
	// scroll space of its content, its position, its containment).
	all, deep := true, false
	if p.part {
		g := t.plc.gen
		cb := containsPositioned(bx)
		deep = bx.placeDeep == g || contentSpace(bx) != oldContent || cb != bx.placedCB ||
			oldPCS == nil || oldPCS.Position != bx.pcs.Position
		all = deep || bx.u.Origin() != oldOrigin || bx.pcs != oldPCS || kidsOf(bx.kids) != bx.placedKids || edgeCh
		bx.placedCB = cb
	} else {
		bx.placedCB = containsPositioned(bx)
	}
	var agg kidAgg
	if len(bx.kids) > aggChunk {
		agg = p.aggChunks(bx, all, deep, chunked)
	} else {
		bx.runs = nil
		agg = p.aggKids(bx, bx.kids, all, deep, chunked)
	}
	if p.part && (bx.hasListed || agg.listed) && kidsOf(bx.kids) != bx.placedKids {
		// The sticky boxes and floating elements below may have changed
		// their order (a sort): they are listed again (place.go).
		t.plc.relist = true
	}
	bx.placedKids, bx.hasListed = kidsOf(bx.kids), agg.listed
	wt, parts = wt+agg.wt, parts+agg.parts
	blend, part, content = agg.blend, agg.part, agg.content
	if agg.unb {
		sub = unbounded
	} else {
		sub = sub.Union(agg.sub)
	}
	ink = ink.Union(agg.ink)
	if content {
		pad := paddingRect(bx.u, l)
		ink = ink.Union(pad)
		if sub != unbounded {
			sub = sub.Union(pad)
		}
	}
	if ink != bx.ink && !p.ref {
		t.lay.recull = true // the lists check what they culled (record.go)
	}
	bx.ilay = bx.mode == modeParagraph && bx.para != nil && bx.para.lay != nil && len(bx.para.posInl) > 0
	if bx.ilay {
		was := bx.para.zver
		if blend = bx.para.noteLayers(blend); bx.para.zver != was {
			bx.markAnchored()
		}
		bx.ilay = t.pr == nil || inlineLayersOnPages(bx)
	}
	if bx.ilay {
		part = true
		parts += len(bx.para.posInl)
	}
	bx.ink, bx.hasPart, bx.blendDesc, bx.hasEdge = ink, part, blend, agg.edge
	bx.oitem = hasOutline(bx.pcs)
	bx.ioutl = bx.mode == modeParagraph && bx.para != nil && !clipsOverflow(bx.pcs) && bx.para.outlinedInline(bx.ilay)
	bx.outl = agg.outl
	p.noteBars(bx, agg.above)
	if stacking(bx) {
		wt, parts = wt+parts, 0
	}
	bx.wt, bx.parts = uint16(min(wt, groupMin)), uint16(min(parts, groupMin))
	// A group stays one while it paints more than itself, so that a
	// weight that moves around the threshold (a descendant that starts
	// being painted out of tree order) does not move its lists.
	bx.grp = parent != nil && !deferredLayer(bx) && (wt >= groupMin || bx.grp && wt > 1)
	if sub != unbounded {
		// Grown by one pixel for the snapping of the painted edges.
		sub = sub.Outset(1)
	}
	bx.hitSub = sub
	bx.hitBounds = hitBounds(bx)
	p.notePlaced(bx)
	if bx.kind == style.KindCanvas && !p.ref {
		bx.med.cnv.queue() // its size or its style may have changed (canvas.go)
	}
}

// kidAgg is what place sums of the children of a box: the weights of
// their painting (record.go, "Groups"), whether they blend, have
// participants or paint in the box's content layer, and the union of
// their hit bounds (unb: unbounded) and inks.
type kidAgg struct {
	wt, parts                 int
	blend, part, content, unb bool
	// outl: an outline item is among them or below them (Box.outl).
	outl bool
	// edge: an edge box is (Box.hasEdge).
	edge bool
	// listed: a sticky box or a floating element is among them or below
	// them (place.go).
	listed bool
	// above is that of all of them (Box.above, barorder.go).
	above    uint8
	sub, ink gfx.Rect
	// For a run of the children of a box with many (aggChunks): cink is
	// the union of the inks of those painted in flow, which a list that
	// culls tests before the children (innerBody), and rel the indexes
	// of those a stacking context collects through (collect).
	cink gfx.Rect
	rel  []int32
}

func (a *kidAgg) add(b *kidAgg) {
	a.wt, a.parts = a.wt+b.wt, a.parts+b.parts
	a.blend, a.part, a.content, a.unb = a.blend || b.blend, a.part || b.part, a.content || b.content, a.unb || b.unb
	a.outl, a.edge = a.outl || b.outl, a.edge || b.edge
	a.listed = a.listed || b.listed
	a.above |= b.above
	a.sub, a.ink = a.sub.Union(b.sub), a.ink.Union(b.ink)
}

// kidRuns are the sums of the children of a box with many, by runs of
// aggChunk: aggs per run, dirty the runs that hold a marked child (set by
// markPlace), all that any may, and ver counts the changes of the runs'
// rel lists (what collect reads, record.go: colIn).
type kidRuns struct {
	aggs  []kidAgg
	dirty []uint64
	all   bool
	ver   uint32
}

// aggChunk is the number of children whose sums a box with more children
// keeps per run (Box.runs), so that a partial place of a box with
// thousands of children (a table's cells) sums only the runs that hold a
// placed child (place.go).
const aggChunk = 64

// mark marks the run of child i as holding one that is marked, and reports
// whether there is one.
func (r *kidRuns) mark(i int) bool {
	c := i / aggChunk
	if c/64 >= len(r.dirty) {
		return false
	}
	r.dirty[c/64] |= 1 << (c % 64)
	return true
}

// aggKids places the children kids of bx that the place places (all of
// them in a full place; with deep, their whole subtrees) and sums them.
// chunked reports that bx's content is a layer.
func (p *painter) aggKids(bx *Box, kids []*Box, all, deep, chunked bool) kidAgg {
	var a kidAgg
	for i, k := range kids {
		if p.placeKid(k, all) {
			if deep {
				k.placeDeep = p.t.plc.gen
			}
			p.place(k, bx)
		}
		if k.ls.Display == layout.DisplayNone {
			continue
		}
		pk := participant(k)
		switch {
		case pk:
			a.parts++
			if !stacking(k) {
				a.parts += int(k.parts)
			}
		case !chunked && !k.grp && !k.hiddenAtom:
			a.wt += int(k.wt)
			a.parts += int(k.parts)
		default:
			a.parts += int(k.parts)
		}
		a.blend = a.blend || blendsIn(k)
		a.listed = a.listed || k.listed != 0 || k.hasListed
		a.edge = a.edge || k.edge != nil || k.hasEdge
		if !k.hiddenAtom && (pk || k.hasPart) {
			a.rel = append(a.rel, int32(i))
			a.above |= aboveOf(k)
		}
		if !pk && !k.hiddenAtom {
			a.cink = a.cink.Union(k.ink)
		}
		switch {
		case k.space == bx.space:
			a.sub = a.sub.Union(k.hitBounds)
		case chunked && k.space == bx.scr && k.hitBounds != unbounded:
			a.content = true
		default:
			a.unb = true
		}
		a.part = a.part || pk || k.hasPart
		if !pk && !k.hiddenAtom && !atomicFlow(k) && (k.oitem || k.ioutl || k.outl) {
			a.outl = true
		}
		switch {
		case pk:
		case chunked:
			a.content = true
		default:
			a.ink = a.ink.Union(k.ink)
		}
	}
	return a
}

// aggChunks is aggKids for a box with more than aggChunk children, by
// runs: a partial place that places none of a run's children (the run's
// bit in kidRuns.dirty, set by markPlace) takes its sums from the last
// place.
func (p *painter) aggChunks(bx *Box, all, deep, chunked bool) kidAgg {
	n := (len(bx.kids) + aggChunk - 1) / aggChunk
	r := bx.runs
	if r == nil {
		r = &kidRuns{}
		bx.runs = r
	}
	redo := all || !p.part || r.all || len(r.aggs) != n || bx.placedKids != kidsOf(bx.kids)
	if redo {
		r.aggs = slices.Grow(r.aggs[:0], n)[:n]
		r.dirty = slices.Grow(r.dirty[:0], (n+63)/64)[:(n+63)/64]
		clear(r.dirty)
		r.all = false
	}
	var total kidAgg
	for c := range n {
		if w, m := c/64, uint64(1)<<(c%64); redo || r.dirty[w]&m != 0 {
			r.dirty[w] &^= m
			old := r.aggs[c]
			a := p.aggKids(bx, bx.kids[c*aggChunk:min((c+1)*aggChunk, len(bx.kids))], all, deep, chunked)
			if !slices.Equal(a.rel, old.rel) {
				r.ver++ // what collect reads of the run (record.go: colIn)
			}
			if a.cink != old.cink && !p.ref {
				p.t.lay.recull = true // what the lists culled with the run
			}
			r.aggs[c] = a
		}
		total.add(&r.aggs[c])
	}
	return total
}

// unbounded is the hit bounds of a subtree that cannot be culled.
var unbounded = gfx.Rect{X0: -1e30, Y0: -1e30, X1: 1e30, Y1: 1e30}

// hitBounds returns the hit bounds of bx from those of its subtree:
// transformed by its transform.
func hitBounds(bx *Box) gfx.Rect {
	if bx.hitSub == unbounded || bx == bx.tree.rootBox || bx.pcs.Transform.IsIdentity() {
		return bx.hitSub
	}
	return bx.pcs.Transform.Matrix(bx.u).TransformRect(bx.hitSub)
}

// offset snaps the painted offset of s to device pixels, like box edges,
// and decides whether its content moves (a content layer).
func (p *painter) offset(s *scroller) {
	pos := s.flip(s.pos) // negative x in a right-to-left container
	off := gfx.Point{X: p.snap(pos.X), Y: p.snap(pos.Y)}
	if off != s.soff {
		s.soff = off
		p.t.semScrolled(s.box)
		p.t.scr.moved = true
	}
	s.chunked = s.max.X > 0 || s.max.Y > 0 || off != (gfx.Point{})
	if p.t.pr != nil {
		// Pages move the document, and break a container that overflows only
		// sideways: its content is placed at its offset (paperSlide).
		s.chunked = s.box == p.t.rootBox || s.chunked && (s.max.Y > printEps || s.box.mode == modeField)
	}
}

// update places again, on a frame that only repaints, what can change
// without a build, a restyle or a layout: the boxes in marked, the scroll
// containers whose offsets or bars changed (setScroll and the bars mark
// them) and the boxes with paint-phase deferred props (whose hit bounds
// grow their ancestors'). What their lists read is compared (notePlaced;
// the text a TextColorFn recolors is stamped, stampText); it sets
// lay.needPlace when the boxes must be placed again first (a scroll
// container whose content starts or stops moving, a box that starts or
// stops being a layer of its own: scroll spaces and stacking change).
func (p *painter) update(marked []*Box) {
	t := p.t
	for _, bx := range marked {
		if s := bx.scr; s != nil && bx.pcs != nil {
			was := s.soff
			p.offset(s)
			p.placeScroller(bx, s)
			if t.pr != nil && !s.chunked && s.soff != was {
				// Its content has no layer: it is placed again (paperSlide).
				t.placeAll()
				t.stampText(bx.el)
				t.lay.needPlace = true
			}
		}
	}
	if len(t.stickies) > 0 {
		p.updateSticky()
	}
	for _, bx := range marked {
		if (bx.inPara != nil || contentsBox(bx)) && bx.el != nil && bx.el.mounted && bx.cs != nil && hasPhase(bx.cs, style.PhasePaint) {
			// An inline element's paint props (BgFn, TextColorFn), and a
			// display: contents element's TextColorFn, are read when the
			// paragraphs are recorded (inline.go, colorfn.go): the lists
			// that paint them are recorded again.
			t.stampText(bx.el)
			continue
		}
		if !bx.deferPaint || bx.pcs == nil || bx == t.rootBox || !t.inTree(bx) {
			continue
		}
		old := bx.pcs
		bx.pcs = t.resolveDeferred(bx, style.PhasePaint)
		t.semPainted(bx, old)
		if bx.lanim != nil {
			t.layoutUpdate(bx)
		}
		if old.Text.Color != bx.pcs.Text.Color && bx.cs.HasTextColorFn() {
			// The text below it is recolored when it is painted
			// (colorfn.go).
			t.stampText(bx.el)
		}
		if stacking(bx) != bx.layerSC || !p.t.sameEdge(bx) {
			// It starts or stops being a layer of its own, or an edge box
			// (insets.go): the boxes are placed again, and the lists that place it see it (record.go);
			// the inline elements marked go on (stampText).
			t.lay.needPlace = true
			continue
		}
		// BgFn, TextColorFn, BackgroundGradientFn, a layout animation's
		// corrections, or a step of an animation of its style: the lists
		// that read what changed are recorded again (record.go); the
		// compositor applies the translation and the opacity.
		p.notePlaced(bx)
		// The new hit bounds, and those of the ancestors in the same
		// space (they only grow: bounds that are too large cull less;
		// the next place, marked, makes them what a full place would).
		hb := hitBounds(bx)
		bx.hitBounds = hb
		t.markPlace(bx)
		for c, a := bx, bx.parent; a != nil && hb != unbounded; c, a = a, a.parent {
			if c.space != a.space || a.hitSub.ContainsRect(hb) {
				break // a scrollport (unchanged) or nothing new
			}
			a.hitSub = a.hitSub.Union(hb)
			hb = hitBounds(a)
			a.hitBounds = hb
			t.markPlace(a)
		}
	}
}

// paddingRect returns the padding box of a box whose border box is r.
func paddingRect(r gfx.Rect, l *layout.Layout) gfx.Rect {
	return r.InsetEdges(l.Border.Left, l.Border.Top, l.Border.Right, l.Border.Bottom)
}

// selfInk returns a rectangle (u coordinates) that contains what bx
// paints itself: its border box, outer shadows, outline and text.
func (p *painter) selfInk(bx *Box) gfx.Rect {
	// The result of the previous place, when nothing it depends on
	// changed (most boxes, most frames).
	key := inkKey{u: bx.u, cs: bx.pcs, edge: bx.edge, chunked: bx.scr != nil && bx.scr.chunked}
	if bx.mode == modeParagraph && bx.para != nil {
		key.lay = bx.para.lay
		key.content = contentRect(bx.u, bx.ld.Layout())
		if bx.para.decorated() {
			key.ver = bx.para.ver // its inline elements and boxes, and where they are
		}
	}
	if key == bx.inkKey {
		return bx.selfInkRect
	}
	r := p.computeSelfInk(bx)
	bx.inkKey, bx.selfInkRect = key, r
	return r
}

// inkKey is what selfInk depends on.
type inkKey struct {
	u, content gfx.Rect
	cs         *style.ComputedStyle
	lay        *text.Layout
	ver        uint64
	edge       *edgeBox
	chunked    bool
}

func (p *painter) computeSelfInk(bx *Box) gfx.Rect {
	cs := bx.pcs
	u := bx.u
	r := u.Outset(1)
	if bx.edge != nil {
		r = r.Union(bx.edge.ext.Outset(1))
		if bx.edge.bar {
			u = bx.edge.ext // its shadows'
		}
	}
	visible := cs.Visibility == style.VisibilityVisible
	for i := range cs.BoxShadows {
		if sh := &cs.BoxShadows[i]; visible && !sh.Inset {
			r = r.Union(u.Translate(sh.OffsetX, sh.OffsetY).Outset(max(sh.Spread, 0) + 1.5*max(sh.Blur, 0) + 2))
		}
	}
	if o := &cs.Outline; visible && o.Width > 0 {
		r = r.Union(bx.u.Outset(max(o.Offset, 0) + o.Width + 2))
	}
	// (The inline elements of an invisible paragraph may be visible.)
	if bx.mode == modeParagraph && bx.para != nil && bx.para.lay != nil && (visible || len(bx.para.inl) > 0) {
		l := bx.ld.Layout()
		if s := bx.scr; s != nil && s.chunked {
			// The text is in the box's content layer, behind its clip.
			return r.Union(paddingRect(bx.u, l))
		}
		c := contentRect(bx.u, l)
		bx.para.prepare(p.t, max(c.Width(), 0))
		r = r.Union(bx.para.inkRect(c.Origin()))
		if len(bx.para.inl) > 0 {
			r = r.Union(bx.para.decorInk(c.Origin()))
		}
	}
	return r
}

// ---------------------------------------------------------------------
// Stacking.

// flexItem reports whether bx is laid out by a flex (or grid) container,
// where z-index applies without positioning.
func flexItem(bx *Box) bool {
	if bx.parent == nil || bx.parent.pcs == nil {
		return false
	}
	switch bx.parent.pcs.Display {
	case style.DisplayFlex, style.DisplayInlineFlex, style.DisplayGrid, style.DisplayInlineGrid:
		return true
	}
	return false
}

// zIndex returns the z-index that orders bx in its stacking context: its
// z-index where it applies, else 0.
func zIndex(bx *Box) int32 {
	cs := bx.pcs
	if cs.ZIndex.Explicit && (cs.Position != style.PositionStatic || flexItem(bx)) {
		return cs.ZIndex.Value
	}
	return 0
}

// stacking reports whether bx creates a stacking context.
func stacking(bx *Box) bool {
	f := bx.bits().flags
	return f&sbStacks != 0 || f&sbZ != 0 && (f&sbPositioned != 0 || flexItem(bx)) || stacksByState(bx)
}

// stacksByStyle reports whether a box with paint style cs is a stacking
// context whatever its z-index and state.
func stacksByStyle(cs *style.ComputedStyle) bool {
	return cs.Position == style.PositionFixed || cs.Position == style.PositionSticky ||
		cs.Opacity < 1 || !cs.Transform.IsIdentity() || !cs.Filter.IsEmpty() ||
		!cs.BackdropFilter.IsEmpty() || cs.MixBlendMode != gfx.SrcOver || cs.Isolate || cs.WillChange || !cs.ClipPath.IsNone() ||
		!cs.Mask.IsNone()
}

// stacksByState reports whether bx is a stacking context by what it does:
// it floats (floating.go), runs a transform or opacity animation (anim.go)
// or a layout animation (layoutanim.go).
func stacksByState(bx *Box) bool {
	return bx.flt != nil || (bx.anim != nil && bx.anim.layer) || layoutActive(bx)
}

// participant reports whether bx is painted by its stacking context out of
// tree order: it is positioned or a stacking context.
func participant(bx *Box) bool {
	return bx.bits().flags&sbPositioned != 0 || stacking(bx)
}

// collect appends to p.items the participants of the stacking context
// whose descendants are under bx, in tree order: it does not look inside
// stacking contexts, but it does inside positioned boxes without one, and
// skips subtrees without participants (hasPart).
func (p *painter) collect(bx *Box) {
	if bx.ilay {
		p.collectInlines(bx, -1, true, p.collectBox)
		return
	}
	if r := bx.runs; r != nil {
		// Only the children that are participants or have some below
		// (the runs' rel); what the others are is bx's colIn (ver).
		p.kdep(bx)
		for c := range r.aggs {
			for _, i := range r.aggs[c].rel {
				p.collectKid(bx.kids[c*aggChunk+int(i)])
			}
		}
		return
	}
	for _, k := range bx.kids {
		p.collectKid(k)
	}
}

// collectKid is collect for child k, but for one that is collected with the
// paragraph that holds it (collectInlines).
func (p *painter) collectKid(k *Box) {
	if !k.withAnchor() && !k.inGroup() {
		p.collectBox(k)
	}
}

// collectBox appends to p.items box k, if it is a participant, and those
// below it.
func (p *painter) collectBox(k *Box) {
	p.odep(k)
	if k.ls.Display == layout.DisplayNone || k.hiddenAtom {
		return
	}
	if participant(k) {
		p.items = append(p.items, paintItem{bx: k, z: zIndex(k), space: k.space})
		if stacking(k) {
			return
		}
	}
	p.kdep(k) // its participants, through its children
	if k.hasPart {
		if k.barsOut() {
			p.bars = append(p.bars, k.scr)
		}
		p.collect(k)
	}
}

// collectStack appends to p.items the participants of stacking context bx
// in painting order, with the scrollbars that are painted among them
// (barorder.go).
func (p *painter) collectStack(bx *Box) {
	start, first := len(p.items), len(p.bars)
	p.collect(bx)
	p.sortItems(start, first)
}

// sortItems puts the participants of one stacking context, collected in
// tree order into p.items from start on, in painting order, with the bars of
// its containers, in p.bars from first on.
func (p *painter) sortItems(start, first int) {
	slices.SortStableFunc(p.items[start:], func(a, b paintItem) int { return cmp.Compare(a.z, b.z) })
	p.placeBars(start, first)
}

// paintStacked paints the stacking context bx (or the root) and every box
// of its stacking context. A stacking context with paint-phase deferred
// props is a layer (layer.go): its effects are pushed by the compositor,
// so that a change of them only composites again.
func (p *painter) paintStacked(bx *Box) {
	if deferredLayer(bx) {
		// The layer moves without being recorded again: everything in
		// it is recorded (openLayer turns the culling off).
		p.odep(bx)
		if _, kept := p.openLayer(layerDeferred, bx, p.space, nil, nil); kept {
			return
		}
		p.dep(bx)
		p.stackBody(bx)
		p.closeLayer()
		return
	}
	p.dep(bx)
	cull := p.cull
	pops := p.pushEffects(bx)
	if cs := bx.pcs; bx != p.t.rootBox && (!cs.Transform.IsIdentity() || !cs.Filter.IsEmpty() || !cs.BackdropFilter.IsEmpty()) {
		// The interest rects are untransformed, and filters pull in
		// what is around: no culling inside.
		p.cull = false
	}
	if d := p.printDecorOf(bx); d != nil && d.spill {
		// Each page filters its fragment of the box alone (print.go).
		b := p.b
		p.b = gfx.NewBuilder()
		p.stackBody(bx)
		d.body, p.b = p.b.Finish(), b
		b.Marker(d.id + markBody)
	} else {
		p.stackBody(bx)
	}
	p.popEffects(pops)
	p.cull = cull
}

// stackBody paints stacking context bx inside its effects: its
// decorations, its participants and in-flow content in stacking order,
// its scrollbars and its outline.
func (p *painter) stackBody(bx *Box) {
	p.paintSelf(bx)
	start := len(p.items)
	p.collectStack(bx)
	items := p.items[start:]
	i := 0
	for ; i < len(items) && items[i].z < 0; i++ {
		p.paintItem(bx, items[i]) // paintHoisted, but for the insets (insets.go)
	}
	p.paintBands(bx, nil)
	safe := p.openSafe(bx)
	p.paintInner(bx)
	p.paintOutlines(bx)
	p.paintOutline(bx)
	p.closeSafe(safe)
	for ; i < len(items); i++ {
		p.paintItem(bx, items[i])
	}
	p.items = p.items[:start]
	safe = p.openSafe(bx)
	p.paintScrollbars(bx)
	p.closeSafe(safe)
}

// paintHoisted paints participant it of the stacking context root, under
// the overflow clips of its ancestors on its containing-block chain. Each
// clip is pushed in the scroll space of its box, and the participant is
// painted in its own (layer.go: enter).
func (p *painter) paintHoisted(root *Box, it paintItem) {
	e := it.bx
	p.odep(e)
	group := it.piece > 0 && e.para.isGroup(int(it.piece-1))
	if p.cull && !group && (it.piece != 0 || !stacking(e)) && !p.cdep(e, e.space) {
		return // outside the recorded part of its layer
	}
	start := len(p.clips)
	piece := p.piece
	p.piece = it.piece
	p.pieceChain(root, e, true)
	clips := p.clips[start:]
	p.hoistChain(root, e, clips, len(clips)-1, false)
	p.piece = piece
	p.clips = p.clips[:start]
}

// pieceChain is clipChain for the part of e being painted: a positioned
// inline element is inside the overflow clip of its paragraph e, which may
// be the stacking context root itself.
func (p *painter) pieceChain(root, e *Box, note bool) {
	if p.piece > 0 {
		if e == p.within {
			return
		}
		if clipsOverflow(e.pcs) {
			p.clips = append(p.clips, e)
		}
		if e == root {
			return
		}
	}
	p.clipChain(root, e, note)
}

// pieceSpace returns the scroll space of the part of e being painted: that
// of e, or of its content for an inline element.
func (p *painter) pieceSpace(e *Box) *scroller {
	if p.piece > 0 {
		return contentSpace(e)
	}
	return e.space
}

// clipChain appends to p.clips the ancestors of hoisted box e, below its
// stacking context root, whose overflow clips e keeps, the innermost
// first. note: the list being recorded reads how every ancestor on the way
// is placed (its position decides the chain, record.go).
func (p *painter) clipChain(root, e *Box, note bool) {
	cb := containingBlock(e)
	for a := e.parent; a != nil; a = a.parent {
		if p.within != nil && (a == p.within || a == p.within.parent) {
			return
		}
		if note {
			p.odep(a)
		}
		if a == cb {
			if clipsOverflow(a.pcs) && (!bareBox(e) || barBox(a)) { // the clips of the others around a bare box cover the safe area (insets.go)
				p.clips = append(p.clips, a)
			}
			cb = containingBlock(a)
		}
		if a == root {
			break
		}
	}
}

// hoistChain paints hoisted box e of stacking context root under the clips
// clips[i], clips[i-1], ..., clips[0] (the outermost first), each pushed in
// the scroll space of its box, and e in its own. here: the list being
// recorded is the chunk of clips[i] (record.go). A chunk kept clean
// (enterKept) holds the rest: nothing more is painted. So a chunk reads how
// every box from e to the one that leads it is placed: any of them may
// start to clip.
func (p *painter) hoistChain(root, e *Box, clips []*Box, i int, here bool) {
	astart := len(p.acts)
	for ; i >= 0; i-- {
		c := clips[i]
		var act uint8
		if !here {
			switch p.enter(c.space, c, e, root) {
			case enterNew:
				act |= 1
				here = true
			case enterKept:
				p.unwind(astart)
				return
			}
		}
		if here {
			for a := e; a != c; a = a.parent {
				p.odep(a)
			}
		}
		here = false
		p.odep(c)
		switch p.openOverflowClip(c) {
		case clipPushed:
			act |= 2
		case clipBracket:
			act |= 4
		}
		p.acts = append(p.acts, act)
	}
	switch p.enter(p.pieceSpace(e), e, e, root) {
	case enterSame:
		if p.piece == 0 {
			p.odep(e) // this list paints it, or holds its group
			p.groupBody(e)
			break
		}
		p.pieceBody(e)
	case enterNew:
		p.pieceBody(e)
		p.leave()
	}
	p.unwind(astart)
}

// pieceBody paints the part p.piece of hoisted box e in the list being
// recorded. What it paints inside opens its own chunks.
func (p *painter) pieceBody(e *Box) {
	piece := p.piece
	p.piece = 0
	switch {
	case piece == 0:
		p.hoistBody(e)
	case piece == pieceOutline:
		p.outlineBody(e)
	case piece == pieceBars:
		p.barsLayer(e)
	case piece <= pieceBand:
		p.paintEdge(e)
	default:
		p.inlineBody(e, int(piece-1))
	}
	p.piece = piece
}

// unwind pops the clips and leaves the chunks of hoistChain from act
// astart on.
func (p *painter) unwind(astart int) {
	for k := len(p.acts) - 1; k >= astart; k-- {
		if p.acts[k]&2 != 0 {
			p.b.PopClip()
		}
		if p.acts[k]&4 != 0 {
			p.closeOverflowClip(clipBracket)
		}
		if p.acts[k]&1 != 0 {
			p.leave()
		}
	}
	p.acts = p.acts[:astart]
}

// groupBody paints box e, in flow or hoisted, in the list being
// recorded: in a group of its own when it is one (record.go, "Groups").
func (p *painter) groupBody(e *Box) {
	if !e.grp || e.space != p.space || deferredLayer(e) {
		p.hoistBody(e)
		return
	}
	if _, kept := p.openLayer(layerGroup, e, p.space, e, nil); kept {
		return
	}
	p.hoistBody(e)
	p.closeLayer()
}

// hoistBody paints hoisted box e in the list being recorded (and an
// in-flow box that is not a participant: paintFlow, a group's recording).
func (p *painter) hoistBody(e *Box) {
	switch d := p.printDecorOf(e); {
	case d == nil:
	case d.abs != nil:
		// Pages place it on its own (print.go).
		d.body = p.recordApart(func() { p.hoistBody(e) })
		p.b.Marker(d.id + markBody)
		return
	case d.item != nil:
		// So do the strips of its row, beside its own.
		b := p.b
		p.b = gfx.NewBuilder()
		p.boxBody(e)
		d.body, p.b = p.b.Finish(), b
		b.Marker(d.id + markBody)
		return
	}
	p.boxBody(e)
}

// boxBody is hoistBody without what pages draw apart.
func (p *painter) boxBody(e *Box) {
	if stacking(e) {
		p.paintStacked(e)
		return
	}
	p.dep(e)
	p.paintSelf(e)
	p.paintInner(e)
	root := outlineRoot(e)
	if root {
		p.paintOutlines(e)
	}
	p.paintScrollbars(e)
	if root || !e.oitem {
		p.paintOutline(e)
	}
}

// containingBlock returns the box whose padding box contains bx's layout
// (CSS containing block): the parent for in-flow boxes, the nearest
// positioned ancestor or ancestor that contains positioned descendants
// (containsPositioned), or the root, for absolute boxes, the nearest
// ancestor that contains positioned descendants (or the root) for fixed
// boxes. For one that a positioned inline element contains (inline.go), it is
// the box with the paragraph, or the paragraph when it is in an atomic inline.
// It agrees with layout (layout.Style.ContainingBlock and Fixed).
// It reads the paint style of bx and its ancestors (paintStyle), so paint
// and hit-testing see what was painted, and the scroll chain, which also
// takes boxes laid out but not painted yet (ADR-176), their computed
// style.
func containingBlock(bx *Box) *Box {
	cs := paintStyle(bx)
	if cs == nil {
		return bx.parent
	}
	switch cs.Position {
	case style.PositionAbsolute:
		c, a := bx, bx.parent
		if an := bx.anchor; an != nil && an.parent == a && bx.anchorCB >= 0 {
			return a
		}
		for a != nil && a.parent != nil && !containsPositioned(a) {
			if acs := paintStyle(a); acs != nil && acs.Position != style.PositionStatic {
				break
			}
			if a.mode == modeParagraph && c.anchorCB >= 0 {
				break
			}
			c, a = a, a.parent
		}
		return a
	case style.PositionFixed:
		a := bx.parent
		for a != nil && a.parent != nil && !containsPositioned(a) {
			a = a.parent
		}
		return a
	}
	return bx.parent
}

// containsPositioned reports whether bx is the containing block of its
// absolutely positioned and fixed descendants even when it is static:
// like Chromium, a transform, a filter or a backdrop filter makes it one.
// What decides is stable between restyles, so that layout (which reads it
// when the layout style is mapped) and paint agree: the target style of
// the classes and props (not the value of a running transition, which
// would flip it while it passes through the identity, without a relayout)
// and, like Chromium's running transform animations, a keyframe animation
// of the transform (animate-spin) while it is attached. A paint-phase
// TranslateFn alone does not count, nor does a transition back to no
// transform (Chromium counts the transform while it runs).
func containsPositioned(bx *Box) bool {
	cs := bx.cs
	if ba := bx.anim; ba != nil {
		if ba.target != nil {
			cs = ba.target
		}
		if k := ba.kf; k != nil && k.kfs != nil && k.kfs.AnimatesTransform() {
			return true
		}
	}
	return containsByStyle(cs)
}

// containsByStyle reports whether a box with computed style cs contains
// positioned descendants by its style alone.
func containsByStyle(cs *style.ComputedStyle) bool {
	return !cs.Transform.IsIdentity() || cs.WillChange || !cs.Filter.IsEmpty() || !cs.BackdropFilter.IsEmpty()
}

// paintFlow paints an in-flow box that is not a participant, atomically,
// unless it is outside the interest rect of the list being recorded.
func (p *painter) paintFlow(bx *Box) {
	p.odep(bx)
	if bx.ls.Display == layout.DisplayNone || participant(bx) || bx.hiddenAtom {
		return
	}
	if p.cull && !p.cdep(bx, p.space) {
		return
	}
	p.groupBody(bx)
}

// ---------------------------------------------------------------------
// Outlines.

// atomicFlow reports whether bx, painted in flow, paints atomically, as an
// inline block: a flex or grid item (CSS Flexbox 1 section 4.3, Grid 1
// section 6.2) or an atomic inline of a paragraph.
func atomicFlow(bx *Box) bool {
	return flexItem(bx) || bx.parent != nil && bx.parent.mode == modeParagraph
}

// outlineRoot reports whether bx paints the outlines of the boxes it
// paints in flow (its outline items) and its own: the root, a positioned
// box or stacking context, or a box that paints atomically.
func outlineRoot(bx *Box) bool {
	return bx.parent == nil || participant(bx) || atomicFlow(bx)
}

// paintOutlines paints the outlines of the outline items of outline root
// bx, after its in-flow content, in tree order with a box's descendants
// before it (Blink's descendant outline phase): each under the overflow
// clips of its ancestors below bx and bx's own, in its scroll space, as a
// hoisted box is painted (hoistChain), in chunks of their own.
func (p *painter) paintOutlines(bx *Box) {
	if !bx.outl {
		return
	}
	start := len(p.oitems)
	p.collectOutlines(bx)
	end := len(p.oitems)
	piece := p.piece
	p.piece = pieceOutline
	for _, e := range p.oitems[start:end] {
		c0 := len(p.clips)
		p.clipChain(bx, e, false)
		clips := p.clips[c0:]
		p.hoistChain(bx, e, clips, len(clips)-1, false)
		p.clips = p.clips[:c0]
	}
	p.piece = piece
	clear(p.oitems[start:end])
	p.oitems = p.oitems[:start]
}

// collectOutlines appends to p.oitems the outline items below bx, a box
// painted in flow by their outline root or the root itself: its children
// painted in flow that do not paint atomically, after the items below
// them. The list being recorded reads how each child is placed (whether it
// is an item, has items below, paints atomically, is a participant) and
// the children of those it looks into.
func (p *painter) collectOutlines(bx *Box) {
	for _, k := range bx.kids {
		p.odep(k)
		if k.ls.Display == layout.DisplayNone || k.hiddenAtom || participant(k) || atomicFlow(k) {
			continue
		}
		if k.outl {
			p.kdep(k)
			p.collectOutlines(k)
		}
		if k.oitem && hasOutline(k.pcs) || k.ioutl {
			// (A box whose outline appeared since it was placed paints it
			// itself, hoistBody: the flags change when it is placed.)
			p.oitems = append(p.oitems, k)
		}
	}
}

// outlineBody paints the outline of outline item e and those of its inline
// elements in the list being recorded.
func (p *painter) outlineBody(e *Box) {
	p.dep(e)
	if e.oitem {
		p.paintOutline(e)
	}
	if e.ioutl && e.para != nil && e.para.lay != nil {
		c := p.textRect(e)
		e.para.prepare(p.t, max(c.Width(), 0))
		p.paintInlineOutlines(e, c.Origin(), -1)
	}
}

// paintInner paints the content and the in-flow children of bx, clipped
// by its overflow clip. The content of a scroll container that can move
// is its content layer (layer.go): painted unscrolled in a list of its
// own, which the compositor moves by the scroll offset.
func (p *painter) paintInner(bx *Box) {
	clipped := p.openOverflowClip(bx)
	st := enterSame
	if s := bx.scr; s != nil && s.chunked {
		st = p.enter(s, bx, nil, nil)
	}
	switch st {
	case enterSame:
		p.innerBody(bx)
	case enterNew:
		p.dep(bx)
		p.innerBody(bx)
		p.leave()
	}
	p.closeOverflowClip(clipped)
}

// innerBody paints the content and the in-flow children of bx in the list
// being recorded.
func (p *painter) innerBody(bx *Box) {
	if bx.mode == modeParagraph && bx.para != nil && bx.para.lay != nil && bx.para.decorated() {
		// Line by line, with the atomic inlines (its children) and the
		// decorations of its inline elements (inline.go).
		c := p.textRect(bx)
		bx.para.prepare(p.t, max(c.Width(), 0))
		p.paintParagraph(bx, c.Origin(), -1)
	} else {
		if bx.pcs.Visibility == style.VisibilityVisible {
			p.paintContent(bx)
		}
		if bx.runs != nil && p.t.pr != nil && bx.upright() {
			for kids := range slices.Chunk(bx.kids, aggChunk) {
				p.recordRun(func() {
					for _, k := range kids {
						p.paintFlow(k)
					}
				})
			}
			return
		}
		if bx.runs == nil || !p.cull {
			for _, k := range bx.kids {
				p.paintFlow(k)
			}
			return
		}
		// A run of children whose inks all miss the interest rect is
		// culled whole (each would be), noted as a run (record.go: cdepRun).
		for c := range bx.runs.aggs {
			kids := bx.kids[c*aggChunk : min((c+1)*aggChunk, len(bx.kids))]
			if !p.cdepRun(bx, c, p.space) {
				continue
			}
			for _, k := range kids {
				p.paintFlow(k)
			}
		}
	}
}

// ---------------------------------------------------------------------
// Effects and clips.

// effect kinds pushed by pushEffects; pushedBracket: a bracket marker
// instead (print.go, printDecor).
const (
	pushedTransform = 1 << iota
	pushedClip
	pushedLayer
	pushedBracket
)

// pushEffects opens the transform, the clip path and the layer of a
// stacking context and applies its backdrop filter; popEffects closes
// them. The layer carries the opacity, the filters and the blend mode; a
// stacking context with blending descendants gets one to isolate them
// (cssfx.go).
func (p *painter) pushEffects(bx *Box) int {
	if bx == p.t.rootBox {
		return 0
	}
	if d := p.printDecorOf(bx); d != nil && d.fx {
		// Pushed where each page shows the box (print.go).
		p.b.BracketMarker(d.id + markFX)
		return pushedBracket
	}
	cs := bx.pcs
	pops := 0
	if !cs.Transform.IsIdentity() {
		p.b.PushTransform(cs.Transform.Matrix(p.rect(bx)))
		pops |= pushedTransform
	}
	if p.pushClipPath(bx) {
		pops |= pushedClip
	}
	if !cs.BackdropFilter.IsEmpty() && cs.Visibility == style.VisibilityVisible && cs.Opacity > 0 {
		// The filtered backdrop is part of the box: its opacity fades it
		// (ADR-084). It is drawn outside the layer, which would be its
		// backdrop root, so it is faded by itself, as Chromium does.
		if g := p.bgGeom(bx); !g.border.Rect.Empty() {
			g.border.Rect = g.border.Rect.Translate(0, p.dy)
			p.b.BackdropFilterOpacity(g.border, cs.Opacity, cs.BackdropFilter.List()...)
		}
	}
	if !cs.Mask.IsNone() {
		// The mask multiplies the group after its filters, before its
		// opacity and blending (CSS: filter, clip, mask, opacity).
		if m, ok := p.cssMask(bx); ok {
			p.b.PushMaskLayer(gfx.Mask{List: p.moved(m), Mode: gfx.MaskAlpha}, cs.Opacity, cs.MixBlendMode, cs.Filter.List()...)
			return pops | pushedLayer
		}
	}
	if cs.Opacity < 1 || !cs.Filter.IsEmpty() || cs.MixBlendMode != gfx.SrcOver || bx.blendDesc {
		p.b.PushLayer(cs.Opacity, cs.MixBlendMode, cs.Filter.List()...)
		pops |= pushedLayer
	}
	return pops
}

func (p *painter) popEffects(pops int) {
	if pops&pushedBracket != 0 {
		p.b.BracketMarker(printDecorMark + markClose)
		return
	}
	if pops&pushedLayer != 0 {
		p.b.PopLayer()
	}
	if pops&pushedClip != 0 {
		p.b.PopClip()
	}
	if pops&pushedTransform != 0 {
		p.b.PopTransform()
	}
}

// clipsOverflow reports whether a box with style cs clips its content.
func clipsOverflow(cs *style.ComputedStyle) bool {
	return cs.OverflowX.Clips() || cs.OverflowY.Clips()
}

// What openOverflowClip opened.
const (
	clipNone    = iota
	clipPushed  // the clip
	clipBracket // a bracket marker (print.go, printDecor)
)

// openOverflowClip opens the overflow clip of bx when it clips its
// overflow: pushed (pushOverflowClip), or, for a box around a row a page
// goes on in, a bracket marker, pushed where each page shows the box
// (print.go). It returns what closeOverflowClip closes.
func (p *painter) openOverflowClip(bx *Box) uint8 {
	switch {
	case !clipsOverflow(bx.pcs):
		return clipNone
	case bx != p.t.rootBox:
		if d := p.printDecorOf(bx); d != nil && d.oclip {
			p.b.BracketMarker(d.id + markClip)
			return clipBracket
		}
	}
	if p.pushOverflowClip(bx) {
		return clipPushed
	}
	return clipNone
}

// closeOverflowClip closes what openOverflowClip opened.
func (p *painter) closeOverflowClip(c uint8) {
	switch c {
	case clipPushed:
		p.b.PopClip()
	case clipBracket:
		p.b.BracketMarker(printDecorMark + markClose)
	}
}

// moved returns list l moved down by p.dy.
func (p *painter) moved(l *gfx.DisplayList) *gfx.DisplayList {
	if p.dy == 0 || l == nil {
		return l
	}
	b := p.t.lay.builder()
	b.PushTransform(gfx.Translate(0, p.dy))
	b.AppendList(l, nil)
	b.PopTransform()
	return p.finishMask(b)
}

// pushOverflowClip pushes the overflow clip of bx (overflowClip), moved
// down by p.dy. It reports whether it pushed one: the root's (the
// viewport's) is not pushed when it covers the whole window.
func (p *painter) pushOverflowClip(bx *Box) bool {
	c := p.overflowClip(bx)
	if bx == p.t.rootBox && c.IsRect() && c.Rect.ContainsRect(gfx.Rect{X1: p.t.viewport.W, Y1: p.t.viewport.H}) {
		// The viewport's clip is the window: nothing to cut.
		return false
	}
	c.Rect = c.Rect.Translate(0, p.dy)
	if c.IsRect() {
		p.b.PushClipRect(c.Rect)
	} else {
		p.b.PushClipRRect(c)
	}
	return true
}

// overflowClip returns the overflow clip of a box that clips: its padding
// box with the inner radii when both axes clip, a rectangle unbounded
// along the axis that does not otherwise. Hit-testing uses the same shape.
func (p *painter) overflowClip(bx *Box) gfx.RRect {
	cs := bx.pcs
	x, y := cs.OverflowX, cs.OverflowY
	// CSS: visible becomes auto, and clip hidden, when the other axis is
	// hidden, scroll or auto; only clip and visible combine per axis.
	scrolls := func(o style.Overflow) bool {
		return o == style.OverflowHidden || o == style.OverflowScroll || o == style.OverflowAuto
	}
	both := scrolls(x) || scrolls(y) || (x == style.OverflowClip && y == style.OverflowClip)
	g := p.geom(bx)
	l := bx.ld.Layout()
	gutters := l.ScrollbarSize.W > 0 || l.ScrollbarSize.H > 0
	if barBox(bx) && !gutters {
		g = p.barGeom(bx) // insets.go
	}
	pad := g.padding
	if gutters {
		// The classic scrollbar gutters are not part of the scrollport:
		// the content is clipped to the rounded padding box and the
		// scrollport rectangle, whose corners at a gutter are square.
		r, rd := pad.Rect, pad.Radii
		switch {
		case l.ScrollbarSize.W > 0 && bx.scr != nil && bx.scr.rtl:
			r.X0 = min(r.X0+p.snapWidth(l.ScrollbarSize.W), r.X1)
			rd[0], rd[3] = gfx.Point{}, gfx.Point{}
		case l.ScrollbarSize.W > 0:
			r.X1 = max(r.X1-p.snapWidth(l.ScrollbarSize.W), r.X0)
			rd[1], rd[2] = gfx.Point{}, gfx.Point{}
		}
		if l.ScrollbarSize.H > 0 {
			r.Y1 = max(r.Y1-p.snapWidth(l.ScrollbarSize.H), r.Y0)
			rd[2], rd[3] = gfx.Point{}, gfx.Point{}
		}
		pad = gfx.RRect{Rect: r, Radii: rd}.Normalize()
	}
	if both {
		return pad
	}
	const far = 1 << 24
	r := pad.Rect
	if x != style.OverflowClip {
		r.X0, r.X1 = -far, far
	}
	if y != style.OverflowClip {
		r.Y0, r.Y1 = -far, far
	}
	return gfx.RRect{Rect: r}
}

// ---------------------------------------------------------------------
// Geometry.

// boxGeom is the snapped geometry of a box.
type boxGeom struct {
	// border is the snapped border box with its radii (clamped as in CSS
	// Backgrounds 3 section 5.5); padding is the inner border edge, with
	// the inner radii.
	border, padding gfx.RRect
	// bw are the snapped border widths: top, right, bottom, left.
	bw [4]float32
}

// snap rounds a logical coordinate to the device pixel grid.
func (p *painter) snap(v float32) float32 {
	d := gfx.RoundDevice(float64(v) * p.scale)
	return float32(d / p.scale)
}

// snapRect snaps the edges of r.
func (p *painter) snapRect(r gfx.Rect) gfx.Rect {
	return gfx.Rect{X0: p.snap(r.X0), Y0: p.snap(r.Y0), X1: p.snap(r.X1), Y1: p.snap(r.Y1)}
}

// snapWidth snaps a line width (border, outline) like CSS: at least one
// device pixel is floored to whole device pixels, less becomes one.
func (p *painter) snapWidth(w float32) float32 { return snapLineWidth(w, p.scale) }

// snapLineWidth snaps a border, outline or column-rule width w (logical
// px) at display scale k "as a border width" (CSS Values 4, 4.3.1), which
// Blink does when it computes the style (StyleBuilderConverter's
// ConvertBorderWidth, at the effective zoom that includes the device
// scale factor): a width of at least one device pixel is floored to whole
// device pixels, a smaller non-zero one becomes one device pixel. At x1.5
// a 1px border is 1 device pixel, 0.667 px, in layout as in paint
// (ADR-273). A width a float32 hair below a whole number of device pixels
// (a width this function returned, multiplied back) counts as that number.
func snapLineWidth(w float32, k float64) float32 {
	if !(w > 0) {
		return 0
	}
	d := float64(w) * k
	if d < 1 {
		return float32(1 / k)
	}
	return float32(math.Floor(d+1.0/1024) / k)
}

// snapLineOffset snaps an outline-offset o (logical px) at display scale
// k: CSS UI 4 computes it "snapped as a border width", and Blink snaps
// its magnitude, keeping the sign (at x1.5 a 1px offset is 0.667 px, and
// -1px is -0.667 px).
func snapLineOffset(o float32, k float64) float32 {
	if o < 0 {
		return -snapLineWidth(-o, k)
	}
	return snapLineWidth(o, k)
}

// rect returns the unsnapped border box of bx where it is painted (u).
func (p *painter) rect(bx *Box) gfx.Rect { return bx.u }

// geom returns the snapped geometry of bx.
func (p *painter) geom(bx *Box) boxGeom {
	if la := bx.lanim; la != nil && la.active && la.scale != (gfx.Point{X: 1, Y: 1}) {
		// Scaled by a layout animation: the radii are corrected so that
		// they look as at rest (layoutanim.go).
		return p.geomScaled(bx.pcs, p.rect(bx), la.scale)
	}
	return p.geomOf(bx.pcs, p.rect(bx))
}

// geomOf returns the snapped geometry of a box with style cs whose
// unsnapped border box is r.
func (p *painter) geomOf(cs *style.ComputedStyle, r gfx.Rect) boxGeom {
	return p.geomScaled(cs, r, gfx.Point{X: 1, Y: 1})
}

// geomScaled is geomOf for a box drawn at scale k: the lengths of its
// radii are divided by k, per axis (percentages scale with the box).
func (p *painter) geomScaled(cs *style.ComputedStyle, r gfx.Rect, k gfx.Point) boxGeom {
	var g boxGeom
	r = p.snapRect(r)
	w, h := r.Width(), r.Height()
	rd := &cs.Radius
	res := func(l style.LP, basis, k float32) float32 {
		if k == 1 || !(k > 0) {
			return l.Resolve(basis)
		}
		return style.LP{Px: l.Px / k, Pct: l.Pct}.Resolve(basis)
	}
	g.border = gfx.RRect{Rect: r, Radii: [4]gfx.Point{
		{X: res(rd.TopLeft, w, k.X), Y: res(rd.TopLeft, h, k.Y)},
		{X: res(rd.TopRight, w, k.X), Y: res(rd.TopRight, h, k.Y)},
		{X: res(rd.BottomRight, w, k.X), Y: res(rd.BottomRight, h, k.Y)},
		{X: res(rd.BottomLeft, w, k.X), Y: res(rd.BottomLeft, h, k.Y)},
	}}.Normalize()
	g.bw = [4]float32{
		p.snapWidth(cs.Border.Top.Width), p.snapWidth(cs.Border.Right.Width),
		p.snapWidth(cs.Border.Bottom.Width), p.snapWidth(cs.Border.Left.Width),
	}
	g.padding = insetRRect(g.border, g.bw[0], g.bw[1], g.bw[2], g.bw[3])
	return g
}

// contentRRect returns the content box of bx (the padding box inset by the
// padding, snapped) with its radii.
func (p *painter) contentRRect(bx *Box, g *boxGeom) gfx.RRect {
	return p.contentRRectOf(g, bx.ld.Layout().Padding)
}

// contentRRectOf returns the content box of geometry g for padding widths
// pd.
func (p *painter) contentRRectOf(g *boxGeom, pd layout.Insets) gfx.RRect {
	r := g.padding.Rect
	c := p.snapRect(gfx.Rect{X0: r.X0 + pd.Left, Y0: r.Y0 + pd.Top, X1: r.X1 - pd.Right, Y1: r.Y1 - pd.Bottom})
	return insetRRect(g.padding, c.Y0-r.Y0, r.X1-c.X1, r.Y1-c.Y1, c.X0-r.X0)
}

// insetRRect returns rr shrunk by the given distance on each side, with
// each radius reduced by the widths of the sides it touches (CSS inner
// border radii). An inset larger than the rectangle collapses it.
func insetRRect(rr gfx.RRect, top, right, bottom, left float32) gfx.RRect {
	r := rr.Rect
	out := gfx.RRect{Rect: gfx.Rect{X0: r.X0 + left, Y0: r.Y0 + top, X1: r.X1 - right, Y1: r.Y1 - bottom}}
	if out.Rect.X1 < out.Rect.X0 {
		out.Rect.X1 = out.Rect.X0
	}
	if out.Rect.Y1 < out.Rect.Y0 {
		out.Rect.Y1 = out.Rect.Y0
	}
	rd := rr.Radii
	out.Radii = [4]gfx.Point{
		{X: fmath.Max32(rd[0].X-left, 0), Y: fmath.Max32(rd[0].Y-top, 0)},
		{X: fmath.Max32(rd[1].X-right, 0), Y: fmath.Max32(rd[1].Y-top, 0)},
		{X: fmath.Max32(rd[2].X-right, 0), Y: fmath.Max32(rd[2].Y-bottom, 0)},
		{X: fmath.Max32(rd[3].X-left, 0), Y: fmath.Max32(rd[3].Y-bottom, 0)},
	}
	return out.Normalize()
}

// ---------------------------------------------------------------------
// Content.

// paintContent paints the content of a leaf box in its content box.
func (p *painter) paintContent(bx *Box) {
	switch bx.mode {
	case modeParagraph:
		para := bx.para
		if para == nil || para.lay == nil {
			return
		}
		// A paragraph that scrolls its own text paints it unscrolled in
		// its content layer (paintInner).
		c := p.textRect(bx)
		para.prepare(p.t, max(c.Width(), 0))
		// The static selection (textsel.go): its highlight under the
		// text, the selected text again in the selection's color.
		hl := p.selHighlight(bx, false, -1)
		p.paintSelBg(hl, c.Origin(), -1)
		para.lay.PaintRecolored(p.b, c.Origin(), float32(p.scale), p.textPaints(bx))
		p.paintSelText(para.lay, hl, c.Origin(), -1, false, -1)
	case modeField:
		if bx.fld != nil {
			p.paintField(bx)
		}
	case modeImage:
		p.paintReplaced(bx) // media.go
		p.paintSelTint(bx)  // textsel.go
	}
}
