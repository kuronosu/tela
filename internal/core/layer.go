package core

import (
	"image"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
	"github.com/kuronosu/tela/internal/platform"
)

// Layers, composition and damage (ARCHITECTURE section 13, "Layers and
// caching" and "Damage tracking").
//
// # Layers
//
// The paint phase records the tree into a tree of layers, each a display
// list of its own (Flutter's repaint boundaries). A list holds a
// gfx.Marker where a child layer goes, so a layer is composited exactly
// where it is in the painting order of paint.go, inside the clips,
// transforms and opacity groups of the boxes around it. The layers are:
//
//   - the root layer, which holds everything the other layers do not;
//   - a chunk: what is painted in the scroll space of a scroll container
//     whose content can move (scroller.chunked: it overflows, or its
//     offset is not zero): its content and in-flow descendants
//     (paintInner), and the hoisted participants that move with it
//     (paintHoisted). Every box is painted at its unscrolled position (u),
//     and the compositor moves a chunk by the scroll offsets between its
//     space and the space of the list that holds its marker, so a scroll
//     re-records nothing. A sticky box has a scroll space of its own too
//     (sticky.go), whose offset is its negated sticky offset: its chunk
//     always carries its translation and nothing in it is culled;
//   - a deferred layer: a stacking context with paint-phase deferred props
//     (TranslateFn, ScaleFn, OpacityFn: Box.deferPaint) other than the root. Its
//     list holds everything inside its effects; the compositor pushes its
//     transform, backdrop filter and opacity with the values of this
//     frame, so a change of them only composites again. A box that stops
//     or starts being a stacking context (its transform becomes the
//     identity) records everything again. This is also where an explicit
//     repaint boundary, the animated transforms and opacity of anim.go
//     and the flips of layout animations (layoutanim.go) belong: a box
//     whose paint-phase props change often. One with will-change-transform
//     is always such a layer, and shows pictures of itself while its
//     transform changes (picture.go);
//   - the scrollbars of a scroll container that has a chunk or classic
//     bars, recorded on every frame that paints (they follow the offsets,
//     the fades and the hover states). Their marker is in the list that
//     paints the container, or in that of its stacking context, or a chunk
//     there, when they are painted among its participants (barorder.go);
//   - the content of a text field (fieldpaint.go), recorded again on a
//     frame that only repaints when the field asked for it (its caret
//     blinked or moved, its selection or its value changed). Its lines
//     are culled by the interest rect of the list that holds its marker,
//     kept for those recordings;
//   - a group: the painting of one box (its decorations, content, in-flow
//     descendants, the scrollbars it paints and its outline, or a whole
//     stacking context painted in the list of its parent) recorded apart,
//     so that a change inside it records the group, not the list around it
//     (record.go, "Groups"). The compositor appends it where its marker is,
//     with nothing around it.
//
// The set is small on purpose: every layer costs a list and a marker.
//
// # Recording
//
// A paint records again only the layers whose lists can have changed
// (record.go, ADR-204): a frame that builds, restyles or lays out places
// the boxes whose place can have changed (place.go, ADR-280) and compares
// what each one's painting reads with its last place; a frame that only
// repaints (scrolling, Values read by paint-phase
// deferred props, scrollbar fades and hovers: Tree.markPaint, whose marks
// stop at these layers; the steps of color transitions) places again the
// boxes it marked (their on-screen geometry for hit-testing, the deferred
// props). The scrollbar layers are recorded on every paint. Everything is
// recorded again (a full recording) on the first paint and for a new
// scale, viewport or canvas; a frame that only repaints and finds a box
// that starts or stops being a layer, or a scroll container whose content
// starts or stops moving, places the boxes again first. A scroll container
// whose visible content leaves its interest rect gets a new one, and the
// chunks of its space that cull are recorded again (their groups follow
// their own cull tests).
//
// The interest rect of a chunk (Chromium's) is its scrollport in content
// coordinates grown by one scrollport along each axis that scrolls: a
// chunk records the in-flow boxes (and hoisted participants that are not
// stacking contexts) whose ink (Box.ink) meets it, so a 10,000-row list
// records a few screens, and scrolling records again only when the
// visible part leaves it. Nothing is skipped inside transformed or
// filtered stacking contexts and deferred layers.
//
// # Composition and damage
//
// The compositor appends the layers into one display list, the frame
// (gfx.Builder.AppendList: commands keep their values, their bounds are
// mapped and clipped, hidden ones are dropped), tagging every command with
// its layer instance. Rasterizing the frame fully gives the reference
// pixels; Tree.RasterizeFrame brings a framebuffer that holds the previous
// frame to the new one by rasterizing only the damage (damage.go): the
// device rectangles where the two frames can differ, found by matching
// their commands. A scroll container whose content moved by whole device
// pixels over a uniform backdrop has its pixels shifted instead, and only
// the exposed strips and what moves differently are rasterized.

// layerKind is the kind of a layer.
type layerKind uint8

const (
	layerRoot     layerKind = iota // everything else
	layerChunk                     // a part of a scroll space
	layerDeferred                  // a stacking context with paint-phase deferred props
	layerBars                      // the scrollbars of a scroll container
	layerField                     // the content of a text field
	layerGroup                     // the painting of one box, recorded apart
)

var layerKindNames = [...]string{"root", "scroll", "deferred", "scrollbars", "field", "group"}

// layer is one recorded layer.
type layer struct {
	id   uint32
	kind layerKind
	// box is the box the layer belongs to: the root, the scroll container
	// of a chunk or of scrollbars, the deferred stacking context, the box
	// of a group.
	box *Box
	// space is the scroll space the list is painted in; parent the space
	// of the list that holds its marker.
	space, parent *scroller
	dl            *gfx.DisplayList
	// lead is the box whose painting opened a chunk (the scroll container
	// for its content, a hoisted box, a clipping ancestor of one).
	lead *Box
	// paint numbers the paint that recorded it (layerState.paints).
	paint uint64
	// interest is, for a text field's layer, the interest rect of the
	// list that holds its marker (unbounded where nothing is culled),
	// kept until it is recorded again.
	interest gfx.Rect

	// Partial recording (record.go). hoist is the hoisted box whose
	// painting opened a chunk (paintHoisted: its own chunk, or that of a
	// clipping ancestor), sc the stacking context that painted it and within
	// the paragraph of the inline group it is in (painter.within); nil for
	// other layers.
	hoist, sc, within *Box
	// piece is, for a chunk, the piece of its hoisted box that it paints:
	// for an outline item, sc is its outline root (paint.go, "Outlines"),
	// and hoist is the container for scrollbars out of place (barorder.go).
	piece boxPiece
	// upright reports a group of a printed tree that no transform applies
	// to: the pages it is not on skip it (print.go: appendPrinted).
	upright bool
	// kids are the layers whose markers its list holds, in order; pool
	// holds the old kids while it is recorded, pi the next one to look at.
	kids, pool []*layer
	pi         int
	// rint and cull are the interest rect and the culling of the list
	// (rint decides nothing for a list that does not cull);
	// in and out the boxes whose inputs and placement it read (dep,
	// odep), cul those it culled-tested (cdep); rec the epoch of its
	// recording; dirty marks it stale.
	rint    gfx.Rect
	cull    bool
	in, out []*Box
	cul     []cullDep
	// kin are the boxes whose children it read (kdep); oin, oout and
	// okin are in, out and kin of the previous recording while one runs
	// (record.go: dropOld).
	kin             []*Box
	oin, oout, okin []*Box
	rec             uint64
	dirty           bool
	// up is the layer whose list holds its marker (nil for the root);
	// pooled reports that it is in up's pool, up being recorded, and dead
	// that up's recording ended without it (layerState.dead).
	up           *layer
	pooled, dead bool
	// uses holds the decoded images its list draws (backgrounds and
	// masks: painter.hold), so that the cache keeps them while they are
	// shown (assets.go, "Releasing images"); ouses those of the previous
	// recording while one runs, so that an image drawn again stays alive
	// until it is looked up.
	uses, ouses []*imageAsset
}

// chunkID is what a chunk paints, and the space it is in. A list that is
// recorded again finds its old chunks by it (take), and the damage pairs by it
// those of two frames (damage.go: findUnits): the boxes hoisted from a clipping
// box are all led by it.
type chunkID struct {
	space       *scroller
	lead, hoist *Box
	piece       boxPiece
}

func (l *layer) chunkID() chunkID { return chunkID{l.space, l.lead, l.hoist, l.piece} }

// target is a list being recorded: its builder, its scroll space and
// interest rect, whether it skips boxes outside it, and its layer.
type target struct {
	b        *gfx.Builder
	space    *scroller
	interest gfx.Rect
	cull     bool
	layer    *layer
}

// layerState is the layer tree of a Tree and the frames it composed.
type layerState struct {
	layers []*layer // by marker ID
	root   *layer
	// gen numbers the full recordings, paints the paints.
	gen, paints uint64
	// needFull asks the next paint for a full recording, needPlace for
	// placing the boxes first.
	needFull, needPlace bool
	// noCull records every box (tests: the culling must not change the
	// pixels; pages, print.go).
	noCull bool
	free   []*gfx.Builder
	// freeIDs are the ids of freed layers, dead the layers that the
	// lists recorded by the paint in progress did not open again, freed
	// at its end (record.go: bury).
	freeIDs []uint32
	dead    []*layer
	// boxSpare and culSpare are dependency slices of freed layers, for
	// the layers recorded next (record.go: recycle).
	boxSpare [][]*Box
	culSpare [][]cullDep
	// epoch advances after every paint: the boxes stamp their changed
	// inputs with it, and nchg counts the stamps since the last paint;
	// recull reports a changed ink or interest rect since then, for which
	// the culling of the lists is checked again (record.go). recScale,
	// recView and recTrans are the scale, viewport and canvas
	// transparency of the last recording.
	epoch    uint64
	nchg     int
	recull   bool
	recScale float32
	recView  gfx.Size
	recIn    platform.Insets
	recTrans bool

	// The composition in progress: the builder, the frame and the
	// current instance; marker is the method value of composeLayer.
	comp    *gfx.Builder
	compF   *frame
	compCur int32
	marker  func(gfx.Marker)

	// cur is the last composed frame, ras the last one rasterized into a
	// framebuffer of rasRect, and damage how it was rasterized.
	cur, ras *frame
	rasRect  image.Rectangle
	damage   Damage
	// rasGPU: ras was drawn by the GPU path (gpuframe.go, only with the
	// build tag telagpu), which keeps neither bdc nor snaps: the frame a
	// rasterizer draws after the other one is a full frame.
	rasGPU bool
	// dmg holds the buffers frameDamage reuses.
	dmg damageScratch
	// bdc caches the filtered backdrops of ras in the framebuffer
	// (ADR-200): frameDamage carries the filters whose input did not
	// change to the next frame.
	bdc raster.BackdropCache
	// snaps are the snapshots of ras that the next frame's rectangles may
	// start from, snapBuf the other slice of their double buffer, and
	// snapSpare a released snapshot buffer (damagebase.go).
	snaps, snapBuf []snapEntry
	snapSpare      []uint8
	// Pictures (picture.go): pics are the boxes whose picture is in use,
	// picVer numbers the tiles drawn, picWork asks for a frame that draws
	// more of them, picDmg is the scratch of their damage, flat is not 0
	// while the content of one is composed, and ref while the last frame is
	// composed again.
	pics    []*boxPicture
	picVer  uint64
	picWork bool
	picDmg  damageScratch
	flat    int
	ref     bool
	// recorded counts the layers recorded by the last paint.
	recorded int
}

// frame is a composed display list and the layer instances of its
// commands (gfx.DisplayList.Tag).
type frame struct {
	dl    *gfx.DisplayList
	inst  []instance
	scale float32
	// uses holds the decoded images painted while composing it (the masks
	// of deferred layers, whose effects the compositor pushes).
	uses []*imageAsset
	// pics are the pictures that the renderer draws for this frame and the
	// ones after it (picture.go).
	pics []*gfx.Image
}

// hold keeps decoded image a alive with the list being recorded (its
// layer), or with the frame being composed (assets.go, "Releasing
// images").
func (p *painter) hold(a *imageAsset) {
	if a == nil {
		return
	}
	var uses *[]*imageAsset
	switch {
	case p.layer != nil:
		uses = &p.layer.uses
	case p.t.lay.compF != nil:
		uses = &p.t.lay.compF.uses
	default:
		return
	}
	// The recent entries are enough to hold each image about once: a list
	// paints the images of a row, then of the next. (The image itself is
	// not marked: it is shared by trees that may paint in parallel.)
	u := *uses
	for i := len(u) - 1; i >= max(len(u)-8, 0); i-- {
		if u[i] == a {
			return
		}
	}
	*uses = append(u, a)
}

// instance is a layer as composed in a frame.
type instance struct {
	layer *layer
	// dl is the list of the layer composed in this frame.
	dl     *gfx.DisplayList
	parent int32
	// soff is the offset of a chunk's scroll space, and d its translation
	// in the list of its parent.
	soff, d gfx.Point
}

// builder returns an empty builder.
func (L *layerState) builder() *gfx.Builder {
	if n := len(L.free); n > 0 {
		b := L.free[n-1]
		L.free = L.free[:n-1]
		return b
	}
	return gfx.NewBuilder()
}

// newLayer adds a layer to the recording, with a free id when there is
// one.
func (L *layerState) newLayer(kind layerKind, box *Box, space, parent *scroller) *layer {
	l := &layer{kind: kind, box: box, space: space, parent: parent, paint: L.paints}
	if n := len(L.freeIDs); n > 0 {
		l.id = L.freeIDs[n-1]
		L.freeIDs = L.freeIDs[:n-1]
		L.layers[l.id] = l
		return l
	}
	l.id = uint32(len(L.layers))
	L.layers = append(L.layers, l)
	return l
}

// paintPhase paints the tree (ARCHITECTURE section 8, phase 6): places
// the boxes (all of them when full), records the layers that changed
// (record.go; all of them when nothing was recorded yet or something the
// boxes' inputs do not cover changed) and composes the frame.
func (t *Tree) paintPhase(full bool) *gfx.DisplayList {
	t.stats.Paints++
	L := &t.lay
	L.recorded = 0
	L.paints++
	t.la.paints++
	defer t.endLayoutPaint()
	// The boxes whose paint-phase reads changed (markPaint): their
	// deferred props only move their layer, or make it stale. The float
	// pass may mark more (floating.go): every mark ends with the paint.
	marked := t.paintQ
	defer func() {
		for _, b := range t.paintQ {
			b.needsPaint = false
		}
		clear(t.paintQ)
		t.paintQ = t.paintQ[:0]
		t.bgHere = nil
		// What changed until now is recorded: later changes are newer.
		L.epoch++
		L.nchg, L.recull = 0, false
	}()
	if t.rootBox == nil || t.rootBox.cs == nil {
		L.root, L.layers, L.freeIDs = nil, L.layers[:0], L.freeIDs[:0]
		return t.composite()
	}
	needPlace := L.needPlace
	place := full || L.root == nil || needPlace
	all := L.root == nil || L.needFull
	L.needFull, L.needPlace = false, false
	p := painter{t: t, scale: float64(t.scale), full: place}
	if !place {
		// The boxes marked for painting (deferred props, animations) are
		// placed again, also when the layers are recorded again anyway.
		p.update(marked)
		place = L.needPlace // stale layers, or an interest rect moves
		needPlace = place
		all = all || L.needFull
		L.needFull, L.needPlace = false, false
	}
	p.full = place
	if place {
		t.la.places++
		if !full {
			t.checkSel() // the place takes the marks of the boxes
		}
		// A frame that builds, restyles or lays out places the boxes whose
		// place can have changed (place.go); what needs every box placed
		// again (a box that starts or stops being a layer, a content that
		// starts or stops moving) places them all.
		partial := t.beginPlace(&p, marked, full && !needPlace)
		p.place(t.rootBox, nil)
		if partial {
			t.endPlace(&p)
			if checkLayout {
				t.checkPlace(&p)
			}
		}
	}
	// The floating elements follow their anchors (floating.go), before
	// anything is recorded.
	t.floatPhase(&p)
	if L.needFull || L.needPlace {
		// A Value published by the float pass changed what a box records.
		all = true
	}
	L.needFull, L.needPlace = false, false
	// What the inputs of the boxes do not cover: the scale (snapping), the
	// viewport, the insets and the canvas.
	all = all || t.scale != L.recScale || t.viewport != L.recView || t.insets.in != L.recIn || t.transCanvas != L.recTrans
	if t.cnv != nil {
		t.cnv.draw() // canvas.go
	}
	partial := !all && t.recordDirty(&p)
	if !partial {
		t.recordAll(&p)
	}
	if t.cnv != nil {
		t.cnv.drawLate()
	}
	L.recScale, L.recView, L.recIn, L.recTrans = t.scale, t.viewport, t.insets.in, t.transCanvas
	dl := t.composite()
	if partial && checkLayers {
		t.checkPartial(L.cur)
	}
	return dl
}

// recordAll records every layer.
func (t *Tree) recordAll(p *painter) {
	L := &t.lay
	L.gen++
	for _, l := range L.layers {
		if l != nil {
			L.recycle(l)
			l.kids, l.pool, l.up = nil, nil, nil
		}
	}
	clear(L.layers)
	clear(L.dead)
	L.layers, L.freeIDs, L.dead, L.recorded = L.layers[:0], L.freeIDs[:0], L.dead[:0], 0
	root := L.newLayer(layerRoot, t.rootBox, nil, nil)
	L.root = root
	p.b, p.layer = L.builder(), root
	p.space, p.cull = nil, !L.noCull
	p.interest = p.interestOf(nil)
	p.targets = p.targets[:0]
	root.begin(L, p.interest, p.cull)
	p.b.FillRect(gfx.Rect{X1: t.viewport.W, Y1: t.viewport.H}, t.CanvasColor())
	p.paintStacked(t.rootBox)
	p.endLayer(root)
	p.b, p.layer = nil, nil
}

// openLayer starts recording a child layer of the list being recorded: a
// marker there, and a new list painted in scroll space space, opened by
// the painting of lead (chunks) for hoisted box hoist (paintHoisted). When
// the list being recorded had a clean child layer with that identity
// (record.go), that layer is kept: its marker is written, nothing else, and
// openLayer reports true (the caller paints none of its content and does
// not close it).
func (p *painter) openLayer(kind layerKind, box *Box, space *scroller, lead, hoist *Box) (*layer, bool) {
	L := &p.t.lay
	up := p.layer
	interest := p.interest
	if space != p.space {
		interest = p.interestOf(space)
	}
	cull := p.cull && kind != layerDeferred // everything in a deferred layer is recorded
	var piece boxPiece
	if kind == layerChunk && hoist != nil {
		piece = p.piece
	}
	var l *layer
	if up != nil && len(up.pool) > 0 {
		l = up.take(kind, box, space, lead, hoist, piece)
	}
	if l == nil && kind == layerGroup {
		l = p.adopt(box, space)
	}
	if l != nil && !l.dirty && kind != layerBars && l.cull == cull && (!cull || kind == layerGroup || l.rint == interest) &&
		(kind != layerField || !box.fld.paintDirty) {
		l.parent, l.up = p.space, up
		up.kids = append(up.kids, l)
		p.b.Marker(l.id)
		return l, true
	}
	if l == nil {
		l = L.newLayer(kind, box, space, p.space)
		if kind == layerGroup && !p.ref {
			box.glayer = l
		}
	}
	l.parent, l.lead, l.hoist, l.up, l.piece = p.space, lead, hoist, up, piece
	l.upright = p.t.pr != nil && kind == layerGroup && box.parent.upright()
	if up != nil {
		up.kids = append(up.kids, l)
	}
	p.b.Marker(l.id)
	p.targets = append(p.targets, target{p.b, p.space, p.interest, p.cull, p.layer})
	p.b, p.layer = L.builder(), l
	if space != p.space {
		p.space, p.interest = space, interest
		if space != nil {
			space.recGen = L.gen
		}
	}
	p.cull = cull
	l.begin(L, interest, cull)
	return l, false
}

// closeLayer ends the layer started by the matching openLayer.
func (p *painter) closeLayer() {
	p.endLayer(p.layer)
	n := len(p.targets) - 1
	tg := p.targets[n]
	p.targets[n] = target{}
	p.targets = p.targets[:n]
	p.b, p.space, p.interest, p.cull, p.layer = tg.b, tg.space, tg.interest, tg.cull, tg.layer
}

// What enter did.
const (
	enterSame = iota // the list being recorded is in that space
	enterNew         // a chunk is being recorded: leave closes it
	enterKept        // a clean chunk was kept: nothing to paint
)

// enter makes what follows, the painting of box lead (for hoisted box
// hoist of stacking context sc, or nil), paint in scroll space s: when it
// is not the space of the list being recorded, it opens a chunk of s.
func (p *painter) enter(s *scroller, lead, hoist, sc *Box) int {
	if s == p.space {
		return enterSame
	}
	var box *Box
	if s != nil {
		box = s.box
	}
	l, kept := p.openLayer(layerChunk, box, s, lead, hoist)
	l.sc, l.within = sc, p.within
	if kept {
		return enterKept
	}
	return enterNew
}

// leave closes the chunk opened by enter.
func (p *painter) leave() { p.closeLayer() }

// interestOf returns the interest rect of scroll space s: the viewport
// for the window, the scroller's otherwise.
func (p *painter) interestOf(s *scroller) gfx.Rect {
	if s == nil {
		return gfx.Rect{X1: p.t.viewport.W, Y1: p.t.viewport.H}
	}
	return s.interest
}

// placeScroller records the interest rect of scroll container bx when the
// boxes are placed, and on a frame that only repaints finds a chunk that
// must be recorded again.
func (p *painter) placeScroller(bx *Box, s *scroller) {
	vis := paddingRect(bx.u, bx.ld.Layout()).Translate(s.soff.X, s.soff.Y)
	L := &p.t.lay
	if p.full {
		s.chunkedRec = s.chunked
		// An interest rect that still holds the visible part is kept, so
		// that the chunks of the space need not be recorded again
		// (record.go); a reference recording takes the current one.
		if s.chunked && (p.ref || s.recGen != L.gen || !s.interest.ContainsRect(vis)) {
			p.newInterest(s, vis)
		}
		return
	}
	switch {
	case s.chunked != s.chunkedRec:
		L.needPlace = true // its content starts or stops moving: the spaces change
	case s.chunked && s.recGen == L.gen && !vis.Empty() && !s.interest.ContainsRect(vis):
		// The visible part left it: the chunks of the space are recorded
		// again around the new one (record.go).
		p.newInterest(s, vis)
	}
}

// newInterest sets the interest rect of scroll space s for its visible
// part vis: grown by one scrollport along each axis that scrolls.
func (p *painter) newInterest(s *scroller, vis gfx.Rect) {
	var mx, my float32
	if s.max.X > 0 {
		mx = vis.Width()
	}
	if s.max.Y > 0 {
		my = vis.Height()
	}
	in := vis.InsetEdges(-mx, -my, -mx, -my)
	if in != s.interest && !p.ref {
		p.t.lay.recull = true // what the lists culled against it
	}
	s.interest = in
}

// shiftOf returns how far scroll space s moves its content: the offsets
// of s and of the spaces it is in.
func shiftOf(s *scroller) gfx.Point {
	var d gfx.Point
	for ; s != nil; s = s.outer() {
		d = d.Add(s.soff)
	}
	return d
}

// composite composes the recorded layers into the frame.
func (t *Tree) composite() *gfx.DisplayList {
	L := &t.lay
	if L.comp == nil {
		L.comp = gfx.NewBuilder()
		L.marker = t.composeLayer
	}
	f := &frame{scale: t.scale}
	if L.cur != nil {
		// About as many instances as the last frame: no regrowth.
		f.inst = make([]instance, 0, len(L.cur.inst))
	}
	if L.root != nil && L.root.dl != nil {
		f.inst = append(f.inst, instance{layer: L.root, dl: L.root.dl, parent: -1})
		L.compF, L.compCur = f, 0
		L.comp.SetTag(0)
		L.comp.AppendList(L.root.dl, L.marker)
		L.compF = nil
	}
	f.dl = L.comp.Finish()
	L.cur = f
	if !L.ref {
		t.endPictures()
	}
	return f.dl
}

// composeLayer appends the layer of marker m where it stands.
func (t *Tree) composeLayer(m gfx.Marker) {
	L := &t.lay
	if m.ID&printDecorMark != 0 {
		t.composeDecor(m.ID) // the decorations of a box on pages (print.go)
		return
	}
	if int(m.ID) >= len(L.layers) {
		return
	}
	l := L.layers[m.ID]
	if l == nil || l.dl == nil {
		return
	}
	f := L.compF
	in := instance{layer: l, dl: l.dl, parent: L.compCur}
	if l.kind == layerChunk {
		if l.space != nil {
			in.soff = l.space.soff
		}
		in.d = shiftOf(l.parent).Sub(shiftOf(l.space))
	}
	idx := int32(len(f.inst))
	f.inst = append(f.inst, in)
	b := L.comp
	prevTag, prevCur := b.SetTag(uint32(idx)), L.compCur
	L.compCur = idx
	switch l.kind {
	case layerChunk:
		if t.pr != nil {
			// A page shows its part of the document, and the bands of
			// the table headers and footers it repeats (print.go).
			if parts := t.printSlices(l); parts != nil {
				for i := range parts {
					sl := &parts[i]
					dl := l.dl
					if sl.list != nil {
						dl = sl.list // the fragments below the page's part
					}
					t.pr.cur = sl
					b.PushClipRect(sl.clip)
					b.PushTransform(gfx.Translate(in.d.X, in.d.Y+sl.dy))
					t.appendPrinted(dl)
					b.PopTransform()
					b.PopClip()
				}
				t.pr.cur = nil
				break
			}
		}
		// A sticky or floating space's chunk always has its translation,
		// so that the damage sees it move when its offset starts or stops
		// (a pushed block bounds its content, damage.go).
		moved := in.d != (gfx.Point{}) || l.space != nil && l.space.own()
		if moved {
			b.PushTransform(gfx.Translate(in.d.X, in.d.Y))
		}
		b.AppendList(l.dl, L.marker)
		if moved {
			b.PopTransform()
		}
	case layerDeferred:
		if t.composePicture(l) {
			break
		}
		p := painter{t: t, b: b, scale: float64(t.scale)}
		pops := p.pushEffects(l.box)
		b.AppendList(l.dl, L.marker)
		p.popEffects(pops)
	default:
		if l.upright {
			t.appendPrinted(l.dl)
			break
		}
		b.AppendList(l.dl, L.marker)
	}
	b.SetTag(prevTag)
	L.compCur = prevCur
}

// ---------------------------------------------------------------------
// Rasterizing frames.

// Damage describes how RasterizeFrame brought a framebuffer to a frame.
type Damage struct {
	// Full reports a full rasterization.
	Full bool
	// Shifts moved pixels, before the rectangles were rasterized: the
	// pixels of each Rect took the values of the pixels DX, DY before
	// them.
	Shifts []Shift
	// Rects are the device rectangles rasterized after the shifts.
	Rects []image.Rectangle
	// plans are the bases of Rects, and snapAt the position of the
	// snapshot a full frame takes (damagebase.go).
	plans  []basePlan
	snapAt int
}

// Shift is a block of pixels moved by a scroll: every pixel (x, y) of
// Rect took the value of pixel (x-DX, y-DY), which lies in Rect too.
type Shift struct {
	Rect   image.Rectangle
	DX, DY int
}

// Changed returns the rectangles whose pixels changed (the platform
// damage): the shifted blocks and the rasterized rectangles; nil when
// nothing changed or the frame is full.
func (d *Damage) Changed() []image.Rectangle {
	if d.Full {
		return nil
	}
	out := make([]image.Rectangle, 0, len(d.Shifts)+len(d.Rects))
	for _, s := range d.Shifts {
		out = append(out, s.Rect)
	}
	return append(out, d.Rects...)
}

// Empty reports that the frame changed no pixel.
func (d *Damage) Empty() bool { return !d.Full && len(d.Shifts) == 0 && len(d.Rects) == 0 }

// rasterizeApp brings fb to the last frame of Frame, at the tree's
// scale: fb holds the frame this method rasterized last (its pixels
// outside the damage are kept), unless full is set, the scale or the size
// of fb changed, or nothing was rasterized yet, in which case the frame is
// rasterized fully. The result is bit-identical to a full rasterization of
// the frame (Rasterize). It returns what it did, which LastDamage reports
// too. RasterizeFrame (debug.go) adds the debug overlays.
func (t *Tree) rasterizeApp(fb *image.RGBA, r *raster.Renderer, full bool) Damage {
	L := &t.lay
	f := L.cur
	if f == nil {
		return Damage{}
	}
	for _, img := range f.pics {
		img.Pix()
	}
	var d Damage
	switch {
	case full || L.ras == nil || L.rasGPU || L.ras.scale != f.scale || L.rasRect != fb.Rect:
		L.bdc.Reset()
		t.renderFull(fb, r, f, 0)
		d.Full = true
	case L.ras != f:
		L.dmg.bdc, L.dmg.snaps, L.dmg.canvas = &L.bdc, L.snaps, t.clearColor()
		d = frameDamage(L.ras, f, fb.Rect, &L.dmg)
		L.dmg.bdc, L.dmg.snaps = nil, nil
		if d.Full {
			t.renderFull(fb, r, f, d.snapAt)
			break
		}
		for _, s := range d.Shifts {
			shiftPixels(fb, s)
		}
		t.renderRects(fb, r, f, d)
	}
	L.ras, L.rasRect, L.damage, L.rasGPU = f, fb.Rect, d, false
	return d
}

// LastDamage returns what the last RasterizeFrame did (debug overlays:
// paint-flash).
func (t *Tree) LastDamage() Damage { return t.lay.damage }

// LastFrame returns the display list of the last paint (nil before the
// first).
func (t *Tree) LastFrame() *gfx.DisplayList {
	if t.lay.cur == nil {
		return nil
	}
	return t.lay.cur.dl
}

// shiftPixels moves the pixels of fb as s says.
func shiftPixels(fb *image.RGBA, s Shift) {
	r := s.Rect
	n := 4 * r.Dx()
	row := func(y int) {
		d := fb.PixOffset(r.Min.X, y)
		src := fb.PixOffset(r.Min.X-s.DX, y-s.DY)
		copy(fb.Pix[d:d+n], fb.Pix[src:src+n])
	}
	if s.DY > 0 {
		for y := r.Max.Y - 1; y >= r.Min.Y; y-- {
			row(y)
		}
		return
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row(y)
	}
}

// ReferenceFrame composes the current state of the tree from scratch, as
// a fresh tree would: every layer recorded again, with interest rects
// around the current offsets (noCull: without skipping anything), into a
// display list that a full rasterization turns into the reference pixels
// of the last frame. It leaves the layers and frames of the tree as they
// were (tests check RasterizeFrame against it).
func (t *Tree) ReferenceFrame(noCull bool) *gfx.DisplayList {
	if t.rootBox == nil || t.rootBox.cs == nil {
		return t.lay.cur.dl
	}
	type saved struct {
		interest gfx.Rect
		recGen   uint64
		geo      [2]barGeom
	}
	keep := make([]saved, len(t.scr.list))
	for i, s := range t.scr.list {
		if s != nil {
			keep[i] = saved{s.interest, s.recGen, s.geo}
		}
	}
	lay, stats, moved := t.lay, t.stats, t.scr.moved
	t.lay = layerState{noCull: noCull, gen: lay.gen + 1, ref: true}
	p := painter{t: t, scale: float64(t.scale), full: true, ref: true}
	p.place(t.rootBox, nil)
	t.recordAll(&p)
	dl := t.composite()
	t.lay, t.stats, t.scr.moved = lay, stats, moved
	for i, s := range t.scr.list {
		if s != nil {
			s.interest, s.recGen, s.geo = keep[i].interest, keep[i].recGen, keep[i].geo
		}
	}
	return dl
}

// LayerInfo describes a recorded layer (debug overlays: layers).
type LayerInfo struct {
	// Kind is "root", "scroll", "deferred", "scrollbars", "field" or
	// "group".
	Kind string
	// Element is the element of the layer's box (nil for anonymous
	// boxes).
	Element *Element
	// Commands is the length of its list, and Recorded reports that the
	// last paint recorded it.
	Commands int
	Recorded bool
	// Groups is, for a layer that is not a group, how many commands the
	// groups inside it (those under it with no other kind of layer
	// between) add to its list where their markers are: their lengths
	// less the markers. GroupsRecorded reports that the last paint
	// recorded one of them.
	Groups         int
	GroupsRecorded bool
	// Bounds is where it was composed in the last frame (logical pixels,
	// window coordinates), the union of its commands.
	Bounds gfx.Rect
}

// Layers returns the layers of the last paint, in painting order (a
// layer before its children).
func (t *Tree) Layers() []LayerInfo {
	L := &t.lay
	var order []*layer
	var host []int // the layer whose list a group is part of, or -1
	var walk func(l *layer, h int)
	walk = func(l *layer, h int) {
		i := len(order)
		order = append(order, l)
		if l.kind != layerGroup {
			h = -1
		}
		host = append(host, h)
		if h < 0 {
			h = i
		}
		for _, k := range l.kids {
			if k != nil {
				walk(k, h)
			}
		}
	}
	if L.root != nil {
		walk(L.root, -1)
	}
	at := make(map[*layer]int, len(order))
	out := make([]LayerInfo, len(order))
	for i, l := range order {
		at[l] = i
		out[i].Kind = layerKindNames[l.kind]
		if l.box != nil {
			out[i].Element = l.box.el
		}
		if l.dl != nil {
			out[i].Commands = l.dl.Len()
		}
		out[i].Recorded = l.paint == L.paints
		if h := host[i]; h >= 0 {
			out[h].Groups += out[i].Commands - 1
			out[h].GroupsRecorded = out[h].GroupsRecorded || out[i].Recorded
		}
	}
	if f := L.cur; f != nil {
		for i := range f.dl.Len() {
			// The commands of an instance of layer l, or of a layer
			// inside it.
			for k := int32(f.dl.Tag(i)); k >= 0; k = f.inst[k].parent {
				if j, ok := at[f.inst[k].layer]; ok {
					out[j].Bounds = out[j].Bounds.Union(f.dl.BoundsAt(i))
				}
			}
		}
	}
	return out
}
