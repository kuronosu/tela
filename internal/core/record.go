package core

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/layout"
	"github.com/kuronosu/tela/internal/style"
	"github.com/kuronosu/tela/internal/text"
)

// Partial recording (ADR-204, ADR-274): a paint records again only the
// lists that can have changed, and the lists are small: groups split them
// at box boundaries.
//
// # Dependencies
//
// While a layer is recorded, the painter notes every box whose state the
// list reads, in four ways: what painting the box itself reads (its
// inputs, paintIn: its paint style, geometry, children, paragraph, image,
// field and the like; the layer that paints it notes it with dep), what
// the lists that place it read (paintOut: whether it is displayed, a
// participant of a stacking context and its z-index, whether it is a layer
// or a group of its own, its scroll space, its overflow clip; the lists
// that collect, clip around or cull it note it with odep), what a stacking
// context collecting its participants through a box it does not paint
// reads (colIn: its children and whether it has participants below; kdep),
// and, where the list culls, whether its ink met the interest rect (cdep).
// A box hoisted out of tree order is read in different ways by different
// layers: the list of its stacking context places it, its own chunk paints
// it, so a hover color on a card records the card's chunk and not the
// page's root.
//
// Each box keeps its inputs, placement and collected children as they
// were at its last place (rin, rout, rcol) and the epochs
// (layerState.epoch, advanced after every paint) at which they last
// changed. The paint phase compares them when it places a box (notePlaced,
// on frames that build, restyle or lay out, and for the boxes a frame that
// only repaints places again: a BgFn, a layout animation's corrected
// radii and shadows), and an animation step that changes a box's style
// does (noteStyle). A style of a new identity is compared by content
// (sameStyle, recordstyle.go), so a style that records the same changes
// nothing, whoever made it (an element built again with equal …Fn props),
// and one that records otherwise is always seen. Text recolored by a
// TextColorFn above it is stamped as changed where the color or its
// inheritance changes (stampText, colorfn.go). A layer is dirty when a box
// it noted changed after it was recorded, when a box it culled-tested
// would now be culled the other way (checked when an ink or an interest
// rect changed), when the interest rect of its scroll space moved and its
// list culls (but for a group, which follows the interest rect through its
// cull tests alone; a list that culls nothing, such as a deferred layer's
// or one inside a transformed subtree, does not depend on it), and always
// for a scrollbar layer (recorded on every paint) or a text field's layer
// that asked for it.
//
// # Groups
//
// A box whose painting (its decorations, content, in-flow descendants, the
// scrollbars and the outlines it paints, paint.go "Outlines"; a stacking
// context's participants too) weighs groupMin or more, counting the boxes
// it paints in its list and the participants its stacking context paints,
// outside the groups in it
// (Box.wt; a Texture and a Canvas weigh groupMin), is a group: a layer whose
// list holds only that painting, in the scroll space, interest rect and
// culling of the list around it, which holds its marker. A group stays one while it paints more than itself, so
// that a weight that moves around the threshold moves no lists. So a list
// is a few boxes and the markers of the groups in it: a hover records the
// hovered box's group, a hoisted box that mounts records its stacking
// context's list (its decorations, markers and small boxes) and the group
// it mounts in. Whether a box is a group is decided when it is placed, so a
// full recording makes the same groups as the partial ones it is checked
// against.
//
// A group whose box moves to another list (the box around it starts or
// stops being a group or a layer of its own, or it starts or stops being
// painted out of tree order) is adopted there with its list and the groups
// in it (adopt), when the list that held it is being recorded or cannot be
// kept; the layers that no list opened again are freed at the end of the
// paint (bury), so that a list recorded later in the paint can adopt them.
//
// # Recording
//
// recordDirty walks the layer tree from the root and records each dirty
// layer whose ancestors are clean again in place: the part of the painting
// code that filled its list runs with the painter state of its opening
// (scroll space, interest rect, culling). A layer opened while another is
// recorded (openLayer) takes the place of the old child layer with the
// same identity (kind, box, lead and hoisted box), or the group it adopts,
// and, when that one is clean, keeps its list: the marker is written and
// its content is not painted (a kept layer may hold dirty ones: the walk
// goes on inside it). The old children that nothing opened again are
// freed. A full recording (recordAll) remains for what the inputs do not
// cover: a new scale, viewport or canvas, and a recipe that cannot run in
// place (a structure change that the parent should have seen; it falls
// back rather than guess). A box that starts or stops being a layer of its
// own, or a scroll container whose content starts or stops moving, places
// the boxes again, and the lists that place them see it.
//
// TELA_CHECK_LAYERS=1 compares the frame composed after every partial
// recording with one composed from a full recording with the same interest
// rects, command for command, and panics on a difference (tests).

// groupMin is the weight of a box's painting (Box.wt) from which it is a
// group.
const groupMin = 3

// envCheckLayers turns on the check of partial recordings.
const envCheckLayers = "TELA_CHECK_LAYERS"

// checkLayers reports TELA_CHECK_LAYERS=1 (read once).
var checkLayers = os.Getenv(envCheckLayers) == "1"

// kidsRef identifies a children slice: kids are replaced, never changed in
// place (structure.go), and the pointer to the first slot keeps the old
// array alive, so that a new one cannot have its address.
type kidsRef struct {
	first **Box
	n     int
}

func kidsOf(kids []*Box) kidsRef {
	if len(kids) == 0 {
		return kidsRef{}
	}
	return kidsRef{&kids[0], len(kids)}
}

// paintIn is what painting a box itself reads. It is comparable (==).
type paintIn struct {
	// cs is the paint style; for a box with paint-phase deferred props, its
	// computed style, with the deferred colors in bg and fg and the
	// gradient of a BackgroundGradientFn in grad (compared by content:
	// paintIn.same) (the compositor applies its translation and opacity).
	cs     *style.ComputedStyle
	bg, fg gfx.Color
	grad   *style.Gradient
	u      gfx.Rect
	// The edges of the layout (the size is u's).
	border, padding layout.Insets
	bars            gfx.Size
	kids            kidsRef
	para            *paragraph
	lay             *text.Layout
	pver            uint64
	img             *gfx.Image
	asset           *imageAsset
	drawing         *gfx.DisplayList // a Canvas's: another one when it draws something else (canvas.go)
	tint            tintValue
	fld             *field
	// ink: a mask can clip to it. It grows with what the box's in-flow
	// descendants paint, which the same list paints.
	ink    gfx.Rect
	edge   *edgeBox
	lscale gfx.Point
	flags  uint16
	mode   boxMode
	// sel is 1 for an image that the static selection covers, 2 in a window
	// without the focus (its color is another).
	sel uint8
}

// paintIn flags.
const (
	inChunked  = 1 << iota // a scroll container whose content is a chunk
	inBlend                // isolates blending descendants
	inDeferred             // a deferred layer
	inAnimated             // a layout animation runs
	inAtomic               // paints atomically (atomicFlow)
	inOItem                // its outline is painted by its outline root (Box.oitem)
	inIOutl                // and its inline elements' (Box.ioutl)
	inOutl                 // has outline items below (Box.outl)
	inBarsOut              // its stacking context paints its scrollbars (barsOut)
)

// paintOut is what the lists that place a box read. It is comparable.
type paintOut struct {
	space *scroller
	clip  gfx.RRect // its overflow clip, when it clips
	z     int32
	pos   style.Position
	flags uint16
}

// paintOut flags.
const (
	outNone     = 1 << iota // display: none
	outHidden               // an atomic inline hidden by its paragraph
	outPart                 // a participant of a stacking context
	outStacking             // a stacking context
	outClips                // clips its content
	outContains             // contains positioned descendants
	outDeferred             // a deferred layer
	outGroup                // a group
	outAtomic               // paints atomically (atomicFlow)
	outOItem                // its outline is painted by its outline root (Box.oitem)
	outIOutl                // and its inline elements' (Box.ioutl)
	outOutl                 // has outline items below (Box.outl)
	outOutline              // paints an outline now (hasOutline)
	outInSpan               // a span contains it, or the absolute boxes in it (Box.anchorCB)
	outBarsOut              // its stacking context paints its scrollbars (barsOut)
)

// cullDep is a box that a culling list tested against the interest rect
// of scroll space space, and what it found (cdep); with run >= 0, the
// children of the box in that run of its sums (cdepRun).
type cullDep struct {
	box   *Box
	space *scroller
	run   int32
	vis   bool
}

// ink returns what the test of c reads: the ink of its box or of its run
// (empty for a run its box no longer has: its list records again as its
// children changed).
func (c *cullDep) ink() gfx.Rect {
	if c.run < 0 {
		return c.box.ink
	}
	if r := c.box.runs; r != nil && int(c.run) < len(r.aggs) {
		return r.aggs[c.run].cink
	}
	return gfx.Rect{}
}

// deferredLayer reports whether bx is painted in a deferred layer.
func deferredLayer(bx *Box) bool {
	return bx.layerSC && bx.deferPaint && bx != bx.tree.rootBox
}

// styleBits are what placing a box reads of its styles, cached on the box
// for its paint and computed styles (Box.bits), which never change once they
// are the box's: the box's fields are at hand, the styles' are not.
type styleBits struct {
	pcs, cs *style.ComputedStyle
	flags   uint8
	z       int32
	pos     style.Position
}

// styleBits flags.
const (
	sbPositioned = 1 << iota // not static
	sbZ                      // a z-index is set
	sbStacks                 // a stacking context by its paint style alone (stacksByStyle)
	sbClips                  // clips its content
	sbContains               // contains positioned descendants by its computed style (containsByStyle)
)

// bits returns the style bits of placed box bx.
func (bx *Box) bits() *styleBits {
	sb := &bx.sb
	if sb.pcs != bx.pcs || sb.cs != bx.cs {
		*sb = bitsOf(bx.pcs, bx.cs)
	}
	return sb
}

// bitsOf returns the style bits of a box with paint style pcs and computed
// style cs.
func bitsOf(pcs, cs *style.ComputedStyle) styleBits {
	f := uint8(0)
	if pcs.Position != style.PositionStatic {
		f |= sbPositioned
	}
	if pcs.ZIndex.Explicit {
		f |= sbZ
	}
	if stacksByStyle(pcs) {
		f |= sbStacks
	}
	if clipsOverflow(pcs) {
		f |= sbClips
	}
	if containsByStyle(cs) {
		f |= sbContains
	}
	return styleBits{pcs: pcs, cs: cs, flags: f, z: pcs.ZIndex.Value, pos: pcs.Position}
}

// inputsIn returns the inputs of placed box bx.
func (p *painter) inputsIn(bx *Box) paintIn {
	l := bx.ld.Layout()
	in := paintIn{
		cs: bx.pcs, u: bx.u, border: l.Border, padding: l.Padding, bars: l.ScrollbarSize,
		kids: kidsOf(bx.kids), mode: bx.mode, img: bx.img, fld: bx.fld, ink: bx.ink, edge: bx.edge,
	}
	if bx.deferPaint {
		in.cs, in.bg, in.fg = bx.cs, bx.pcs.BackgroundColor, bx.pcs.Text.Color
		if pb := bx.pcs.Backgrounds; len(pb) > 0 && !sameSlice(pb, bx.cs.Backgrounds) {
			in.grad = pb[0].Gradient // BackgroundGradientFn's
		}
	}
	if la := bx.lanim; la != nil {
		// A layout animation corrects radii and shadows in the paint
		// style it makes each place.
		in.cs, in.lscale = bx.pcs, la.scale
		if la.active {
			in.flags |= inAnimated
		}
	}
	if pa := bx.para; pa != nil {
		in.para, in.lay, in.pver = pa, pa.lay, pa.ver
	}
	if m := bx.med; m != nil {
		in.asset = m.asset
		if m.cnv != nil {
			in.drawing = m.drawing
			in.fg = gfx.Color{} // it drew with the color already
		}
	}
	if bx.el != nil && bx.mode == modeImage {
		in.tint = bx.el.node.d.media.tintOf()
	}
	if bx.selTint {
		in.sel = 1
		if !p.t.foc.window {
			in.sel = 2
		}
	}
	if s := bx.scr; s != nil && s.chunked {
		in.flags |= inChunked
	}
	if bx.blendDesc {
		in.flags |= inBlend
	}
	if deferredLayer(bx) {
		in.flags |= inDeferred
	}
	if atomicFlow(bx) {
		in.flags |= inAtomic
	}
	if bx.oitem {
		in.flags |= inOItem
	}
	if bx.ioutl {
		in.flags |= inIOutl
	}
	if bx.outl {
		in.flags |= inOutl
	}
	if bx.barsOut() {
		in.flags |= inBarsOut
	}
	return in
}

// inputsOut returns what the lists that place placed box bx read: its
// participation and z-index (participant, zIndex), stacking (stacking),
// containment (containsPositioned) and overflow clip, from its style bits.
func (p *painter) inputsOut(bx *Box) paintOut {
	sb := bx.bits()
	out := paintOut{space: bx.space, pos: sb.pos}
	f := uint16(0)
	if bx.ls.Display == layout.DisplayNone {
		f |= outNone
	}
	if bx.hiddenAtom {
		f |= outHidden
	}
	zApplies := sb.flags&sbZ != 0 && (sb.flags&sbPositioned != 0 || flexItem(bx))
	st := zApplies || sb.flags&sbStacks != 0 || stacksByState(bx)
	if st {
		f |= outStacking
	}
	if sb.flags&sbPositioned != 0 || st {
		f |= outPart
		if zApplies {
			out.z = sb.z
		}
	}
	if sb.flags&sbClips != 0 {
		f |= outClips
		out.clip = p.overflowClip(bx)
	}
	if bx.anim != nil && containsPositioned(bx) || bx.anim == nil && sb.flags&sbContains != 0 {
		f |= outContains
	}
	if deferredLayer(bx) {
		f |= outDeferred
	}
	if bx.grp {
		f |= outGroup
	}
	if atomicFlow(bx) {
		f |= outAtomic
	}
	if bx.oitem {
		f |= outOItem
	}
	if bx.ioutl {
		f |= outIOutl
	}
	if bx.outl {
		f |= outOutl
	}
	if hasOutline(bx.pcs) {
		f |= outOutline
	}
	if bx.anchorCB >= 0 {
		f |= outInSpan
	}
	if bx.barsOut() {
		f |= outBarsOut
	}
	out.flags = f
	return out
}

// notePlaced compares the inputs and the placement of bx, just placed, with
// those of its last place, and stamps what changed; it reports whether it
// stamped anything. Only what some list reads is compared (Box.rinN,
// routN): most boxes of a long list are culled with an ancestor and read
// by none. A style of a new identity that records the same (sameStyle)
// takes the place of the old one without a stamp.
func (p *painter) notePlaced(bx *Box) bool {
	if p.ref {
		return false
	}
	L := &p.t.lay
	stamped := false
	if bx.rinN > 0 {
		if in := p.inputsIn(bx); in != bx.rin {
			if !in.same(&bx.rin) {
				bx.rinAt = L.epoch
				L.nchg++
				stamped = true
			}
			bx.rin = in
		}
	}
	if bx.routN > 0 {
		if out := p.inputsOut(bx); out != bx.rout {
			bx.rout, bx.routAt = out, L.epoch
			L.nchg++
			stamped = true
		}
	}
	if bx.rcolN > 0 {
		if c := colOf(bx); c != bx.rcol {
			bx.rcol, bx.rcolAt = c, L.epoch
			L.nchg++
			stamped = true
		}
	}
	return stamped
}

// noneOut is the placement of a box that is not displayed.
var noneOut = paintOut{flags: outNone}

// noteNone notes that bx, a child being placed, is not displayed.
func (p *painter) noteNone(bx *Box) {
	if p.ref || bx.routN == 0 || bx.rout == noneOut {
		return
	}
	L := &p.t.lay
	bx.rout, bx.routAt = noneOut, L.epoch
	L.nchg++
}

// noteStyle is notePlaced for placed box bx, whose used style changed from
// old on a frame that does not place the boxes (an animation step,
// anim.go): what its lists read is compared with what they read last (a
// radius transition also changes the overflow clip that the lists of
// hoisted descendants push), and what changed is stamped. It reports
// whether it stamped anything. An inline element is painted by its
// paragraph: a style that records otherwise changes its paragraph box.
func (t *Tree) noteStyle(bx *Box, old *style.ComputedStyle) bool {
	if pb := bx.inPara; pb != nil {
		if sameStyle(old, bx.cs, false) {
			return false
		}
		if pb.para != nil {
			pb.para.ver++
		}
		t.markPlace(pb)
		bx = pb
	}
	if bx.pcs == nil {
		return false
	}
	p := painter{t: t, scale: float64(t.scale)}
	return p.notePlaced(bx)
}

// dep notes that the list being recorded reads the inputs of bx. A box
// that no list read has its inputs noted now, as they are recorded.
// Reference recordings note nothing.
func (p *painter) dep(bx *Box) {
	l := p.layer
	if l == nil || p.ref {
		return
	}
	if l.in == nil {
		l.in = p.t.lay.spareBoxes()
	}
	l.in = append(l.in, bx)
	if bx.rinN == 0 && bx.pcs != nil {
		bx.rin = p.inputsIn(bx)
	}
	bx.rinN++
}

// odep notes that the list being recorded reads how bx is placed.
func (p *painter) odep(bx *Box) {
	l := p.layer
	if l == nil || p.ref {
		return
	}
	if l.out == nil {
		l.out = p.t.lay.spareBoxes()
	}
	l.out = append(l.out, bx)
	if bx.routN == 0 {
		if bx.pcs == nil || bx.ls.Display == layout.DisplayNone {
			bx.rout = noneOut
		} else {
			bx.rout = p.inputsOut(bx)
		}
	}
	bx.routN++
}

// colIn is what a stacking context collecting its participants reads of a
// box it does not paint (collect): whether it has participants below, and
// its children. It is comparable.
type colIn struct {
	kids kidsRef
	part bool
	// ver counts the changes of the children a box with many collects
	// through (kidRuns.ver, paint.go: aggChunks), and zver those of a
	// paragraph's positioned inline elements (Box.ilay).
	ver, zver uint32
}

func colOf(bx *Box) colIn {
	c := colIn{kids: kidsOf(bx.kids), part: bx.hasPart}
	if r := bx.runs; r != nil {
		c.ver = r.ver
	}
	if bx.ilay {
		c.zver = bx.para.zver
	}
	return c
}

// kdep notes that the list being recorded collects participants through
// bx (colIn).
func (p *painter) kdep(bx *Box) {
	l := p.layer
	if l == nil || p.ref {
		return
	}
	if l.kin == nil {
		l.kin = p.t.lay.spareBoxes()
	}
	l.kin = append(l.kin, bx)
	if bx.rcolN == 0 {
		bx.rcol = colOf(bx)
	}
	bx.rcolN++
}

// cdep notes that the list being recorded culls bx when its ink misses the
// interest rect of scroll space s, and reports whether it meets it.
func (p *painter) cdep(bx *Box, s *scroller) bool {
	vis := bx.ink.Intersects(p.interestOf(s))
	if l := p.layer; l != nil && !p.ref {
		if l.cul == nil {
			l.cul = p.t.lay.spareCuls()
		}
		l.cul = append(l.cul, cullDep{bx, s, -1, vis})
	}
	return vis
}

// cdepRun is cdep for the children of bx in run c of its sums (Box.runs):
// it reports whether the inks of those painted in flow meet the interest
// rect, and a list that culls a run whose inks miss it notes the run, not
// each child.
func (p *painter) cdepRun(bx *Box, c int, s *scroller) bool {
	vis := bx.runs.aggs[c].cink.Intersects(p.interestOf(s))
	if l := p.layer; l != nil && !p.ref && !vis {
		if l.cul == nil {
			l.cul = p.t.lay.spareCuls()
		}
		l.cul = append(l.cul, cullDep{bx, s, int32(c), vis})
	}
	return vis
}

// drop forgets what layer l read (it is freed), and what it read before
// its last recording.
func (l *layer) drop() {
	l.dropOld()
	l.in, l.oin = l.oin, l.in
	l.out, l.oout = l.oout, l.out
	l.kin, l.okin = l.okin, l.kin
	l.dropOld()
	clear(l.cul)
	l.cul = l.cul[:0]
}

// dropOld forgets what layer l read before the recording that ends (its
// old lists, kept until then so that the boxes it reads again keep their
// noted inputs).
func (l *layer) dropOld() {
	for _, b := range l.oin {
		b.rinN--
	}
	for _, b := range l.oout {
		b.routN--
	}
	for _, b := range l.okin {
		b.rcolN--
	}
	clear(l.oin)
	clear(l.oout)
	clear(l.okin)
	l.oin, l.oout, l.okin = l.oin[:0], l.oout[:0], l.okin[:0]
}

// stale reports whether layer l must be recorded again.
func (L *layerState) stale(l *layer, p *painter) bool {
	switch l.kind {
	case layerBars:
		return true
	case layerField:
		if f := l.box.fld; f == nil || f.paintDirty {
			return true
		}
	}
	if l.cull && l.kind != layerGroup && l.rint != p.interestOf(l.space) {
		// A group's list follows the interest rect through its cull
		// tests alone (below), so that a chunk recorded around a new one
		// keeps its groups.
		return true
	}
	if L.nchg > 0 {
		for _, b := range l.in {
			if b.rinAt > l.rec {
				return true
			}
		}
		for _, b := range l.out {
			if b.routAt > l.rec {
				return true
			}
		}
		for _, b := range l.kin {
			if b.rcolAt > l.rec {
				return true
			}
		}
	}
	if L.recull {
		for i := range l.cul {
			if c := &l.cul[i]; c.ink().Intersects(p.interestOf(c.space)) != c.vis {
				return true
			}
		}
	}
	return false
}

// recordDirty records again the layers that changed (see the top of this
// file). It reports false, having changed nothing, when a dirty layer
// cannot be recorded in place: the caller records everything.
func (t *Tree) recordDirty(p *painter) bool {
	L := &t.lay
	if L.root == nil {
		return false
	}
	for _, l := range L.layers {
		if l != nil {
			l.dirty = L.stale(l, p)
		}
	}
	// A dirty layer under clean ancestors is recorded in place; the
	// layers it opens again are recorded with it (the dirty ones) or kept,
	// and a kept one may hold dirty layers: the walk goes on below.
	ok := true
	var walk func(l *layer)
	walk = func(l *layer) {
		if l.dirty {
			start := len(p.clips)
			at, can := p.canRecord(l)
			if can {
				p.recordLayer(l, p.clips[start:], at)
			}
			p.clips = p.clips[:start]
			if !can {
				ok = false
				return
			}
		}
		for i := 0; ok && i < len(l.kids); i++ {
			if k := l.kids[i]; k != nil { // nil: a group another list took (adopt)
				walk(k)
			}
		}
	}
	walk(L.root)
	p.b, p.layer = nil, nil
	L.bury()
	return ok
}

// canRecord reports whether layer l can be recorded in place: the boxes
// its recipe paints still open it where it is. For a chunk opened by a
// clipping ancestor of a hoisted box, it appends the hoisted box's clip
// chain to p.clips (the caller truncates it) and returns the index of the
// lead in what it appended, which recordLayer paints from.
func (p *painter) canRecord(l *layer) (at int, ok bool) {
	t := p.t
	placed := func(b *Box) bool { return b != nil && b.pcs != nil && t.inTree(b) }
	switch l.kind {
	case layerRoot:
		return -1, l.box == t.rootBox
	case layerDeferred:
		return -1, placed(l.box) && deferredLayer(l.box) && l.box.space == l.space
	case layerBars:
		return -1, placed(l.box) && l.box.scr != nil
	case layerField:
		return -1, placed(l.box) && l.box.fld != nil && l.box.mode == modeField
	case layerGroup:
		return -1, t.reopens(l)
	case layerChunk:
		if l.hoist == nil {
			b := l.lead
			return -1, placed(b) && b.scr != nil && b.scr.chunked && b.scr == l.space
		}
		if l.piece <= pieceBand {
			return -1, placed(l.lead) && l.lead.edge != nil && l.lead.space == l.space
		}
		e := l.hoist
		if !placed(e) || !placed(l.sc) {
			return -1, false
		}
		switch {
		case l.piece > 0:
			ok = e.ilay && slices.Contains(e.para.posInl, int(l.piece-1))
		case l.piece == pieceOutline:
			ok = !participant(e) // painted in flow (paint.go, "Outlines")
		case l.piece == pieceBars:
			ok = e.barsOut()
		default:
			ok = participant(e)
		}
		if !ok {
			return -1, false
		}
		p.piece, p.within = l.piece, l.within
		defer func() { p.piece, p.within = 0, nil }()
		if l.lead == e && l.piece <= 0 {
			return -1, e.space == l.space
		}
		start := len(p.clips)
		p.pieceChain(l.sc, e, false)
		for i, c := range p.clips[start:] {
			if c == l.lead && c.space == l.space {
				return i, true
			}
		}
		// (An inline element's paragraph leads the chunk of its clip,
		// above, and that of its content.)
		return -1, l.lead == e && p.pieceSpace(e) == l.space
	}
	return -1, false
}

// recordLayer records layer l again in place, with the painter state of
// its opening. clips and at are what canRecord found for a chunk opened
// by a clipping ancestor of a hoisted box: the hoisted box's clip chain
// and the index of the lead in it.
func (p *painter) recordLayer(l *layer, clips []*Box, at int) {
	L := &p.t.lay
	p.b, p.layer = L.builder(), l
	p.space, p.interest, p.cull = l.space, p.interestOf(l.space), l.cull
	p.targets = p.targets[:0]
	l.begin(L, p.interest, l.cull)
	switch l.kind {
	case layerRoot:
		t := p.t
		p.b.FillRect(gfx.Rect{X1: t.viewport.W, Y1: t.viewport.H}, t.CanvasColor())
		p.paintStacked(t.rootBox)
	case layerDeferred:
		p.dep(l.box)
		p.stackBody(l.box)
	case layerBars:
		p.dep(l.box)
		p.drawBars(l.box)
	case layerField:
		p.dep(l.box)
		l.interest = unbounded
		if l.cull {
			l.interest = p.interest
		}
		p.drawField(l.box, l.interest)
	case layerGroup:
		p.hoistBody(l.box)
	case layerChunk:
		if l.hoist == nil {
			p.dep(l.lead)
			p.innerBody(l.lead)
			break
		}
		p.piece, p.within = l.piece, l.within
		if at < 0 {
			p.pieceBody(l.hoist)
		} else {
			p.hoistChain(l.sc, l.hoist, clips, at, true)
		}
		p.piece, p.within = 0, nil
	}
	p.endLayer(l)
}

// begin starts a recording of l: its list, dependencies and children are
// recorded anew, the old children waiting to be opened again (pool).
func (l *layer) begin(L *layerState, interest gfx.Rect, cull bool) {
	l.pool, l.kids, l.pi = l.kids, nil, 0
	for _, k := range l.pool {
		if k != nil {
			k.pooled = true
		}
	}
	l.dropOld() // empty: the last recording ended (endLayer)
	l.in, l.oin = l.oin, l.in
	l.out, l.oout = l.oout, l.out
	l.kin, l.okin = l.okin, l.kin
	clear(l.cul)
	l.cul = l.cul[:0]
	l.uses, l.ouses = l.ouses[:0], l.uses
	l.rint, l.cull = interest, cull
	l.rec, l.paint, l.dirty = L.epoch, L.paints, false
	L.recorded++
}

// endLayer finishes the recording of l: its list, and the old children
// that were not opened again are freed.
func (p *painter) endLayer(l *layer) {
	L := &p.t.lay
	l.dl = p.b.Finish()
	L.free = append(L.free, p.b)
	l.dropOld()
	clear(l.ouses) // the images it drew before and does not draw now may go
	l.ouses = l.ouses[:0]
	for _, k := range l.pool {
		if k != nil {
			// Freed at the end of the paint (bury), unless another list
			// adopts it or a group inside it.
			k.pooled, k.dead = false, true
			L.dead = append(L.dead, k)
		}
	}
	clear(l.pool)
	l.pool = nil
}

// bury frees the layers that the lists recorded by a paint did not open
// again, but for the groups other lists adopted.
func (L *layerState) bury() {
	for _, k := range L.dead {
		if k != nil && k.dead {
			L.freeLayer(k)
		}
	}
	clear(L.dead)
	L.dead = L.dead[:0]
}

// take returns the old child of l with the given identity, removing it
// from the pool, or nil.
func (l *layer) take(kind layerKind, box *Box, space *scroller, lead, hoist *Box, piece boxPiece) *layer {
	n, id := len(l.pool), chunkID{space, lead, hoist, piece}
	for i := range n {
		j := l.pi + i
		if j >= n {
			j -= n
		}
		k := l.pool[j]
		if k != nil && k.kind == kind && k.box == box && k.chunkID() == id {
			l.pool[j] = nil
			l.pi = j + 1
			k.pooled = false
			return k
		}
	}
	return nil
}

// adopt returns the group of box bx in scroll space space that another
// list holds and will not keep, taking it from there, or nil: a group
// whose box moves to another list (its holder's box stops or starts being
// a group, or a layer of its own, or it starts or stops being painted out
// of tree order) keeps its list and its groups. The holder of a group in
// the pool of a list being recorded may not take it again (it is taken
// from the pool); otherwise the group is taken only from a holder that
// cannot be kept (doomed), so that no kept list holds a marker of a layer
// composed elsewhere.
func (p *painter) adopt(bx *Box, space *scroller) *layer {
	L := &p.t.lay
	g := bx.glayer
	if g == nil || p.ref || int(g.id) >= len(L.layers) || L.layers[g.id] != g || g.box != bx || g.space != space || g.up == nil {
		return nil
	}
	if g.dead {
		// Not opened again by the list that held it.
		if i := slices.Index(L.dead, g); i >= 0 {
			L.dead[i] = nil
		}
		g.dead = false
		return g
	}
	o := g.up
	from := &o.kids
	if g.pooled {
		from = &o.pool
	} else if !p.t.doomed(o) {
		return nil
	}
	i := slices.Index(*from, g)
	if i < 0 {
		return nil
	}
	(*from)[i] = nil
	g.pooled = false
	return g
}

// doomed reports whether layer o is freed by this paint without being
// kept: one that its list did not open again (bury), a group whose box no
// longer opens it (reopens), or a layer of another kind inside a doomed
// one. (A group that could be opened again may be kept, or adopted with
// its children.)
func (t *Tree) doomed(o *layer) bool {
	for ; o != nil; o = o.up {
		if o.dead {
			return true
		}
		if o.kind == layerGroup {
			return !t.reopens(o)
		}
		if o.pooled {
			return false // its holder, being recorded, may take it again
		}
	}
	return false
}

// reopens reports whether group l is still the group of its box where it
// was opened: the box is placed and a group, in the same scroll space, and
// not a layer of its own.
func (t *Tree) reopens(l *layer) bool {
	b := l.box
	return b != nil && b.pcs != nil && t.inTree(b) && b.grp && b.space == l.space && !deferredLayer(b)
}

// freeLayer frees layer l and the layers inside it.
func (L *layerState) freeLayer(l *layer) {
	for _, k := range l.kids {
		if k != nil {
			L.freeLayer(k)
		}
	}
	for _, k := range l.pool {
		if k != nil {
			L.freeLayer(k)
		}
	}
	if int(l.id) < len(L.layers) && L.layers[l.id] == l {
		L.layers[l.id] = nil
		L.freeIDs = append(L.freeIDs, l.id)
	}
	if l.box != nil && l.box.glayer == l {
		l.box.glayer = nil
	}
	L.recycle(l)
	l.kids, l.pool, l.dl, l.up = nil, nil, nil, nil
	l.uses, l.ouses = nil, nil
}

// spareMax bounds the dependency slices kept for reuse.
const spareMax = 4096

// recycle forgets what layer l read (it is freed) and keeps its dependency
// slices for the layers recorded next (spareBoxes, spareCuls): a full
// recording reuses those of the layers it replaces.
func (L *layerState) recycle(l *layer) {
	l.drop()
	for _, s := range [...][]*Box{l.in, l.out, l.kin, l.oin, l.oout, l.okin} {
		if cap(s) > 0 && len(L.boxSpare) < spareMax {
			L.boxSpare = append(L.boxSpare, s[:0])
		}
	}
	if cap(l.cul) > 0 && len(L.culSpare) < spareMax {
		L.culSpare = append(L.culSpare, l.cul[:0])
	}
	l.in, l.out, l.kin, l.oin, l.oout, l.okin, l.cul = nil, nil, nil, nil, nil, nil, nil
}

// spareBoxes returns an empty dependency slice, with room when a freed
// layer left one.
func (L *layerState) spareBoxes() []*Box {
	n := len(L.boxSpare)
	if n == 0 {
		return make([]*Box, 0, 4)
	}
	s := L.boxSpare[n-1]
	L.boxSpare[n-1] = nil
	L.boxSpare = L.boxSpare[:n-1]
	return s
}

// spareCuls is spareBoxes for the cull tests.
func (L *layerState) spareCuls() []cullDep {
	n := len(L.culSpare)
	if n == 0 {
		return make([]cullDep, 0, 4)
	}
	s := L.culSpare[n-1]
	L.culSpare[n-1] = nil
	L.culSpare = L.culSpare[:n-1]
	return s
}

// checkPartial compares the frame f composed after a partial recording
// with a full recording of the same boxes and interest rects
// (TELA_CHECK_LAYERS=1).
func (t *Tree) checkPartial(f *frame) {
	type saved struct{ recGen uint64 }
	keep := make([]saved, len(t.scr.list))
	for i, s := range t.scr.list {
		if s != nil {
			keep[i] = saved{s.recGen}
		}
	}
	lay := t.lay
	t.lay = layerState{noCull: lay.noCull, gen: lay.gen + 1, ref: true}
	p := painter{t: t, scale: float64(t.scale), ref: true}
	t.recordAll(&p)
	g := t.composite()
	t.lay = lay
	for i, s := range t.scr.list {
		if s != nil {
			s.recGen = keep[i].recGen
		}
	}
	a, b := f.dl, g
	n := min(a.Len(), b.Len())
	for i := range n {
		if !gfx.Equal(a.At(i), b.At(i)) || a.BoundsAt(i) != b.BoundsAt(i) {
			panic(fmt.Sprintf("tela: %s: a partial recording differs from a full one at command %d of %d/%d (layer %s):\npartial: %s\nfull:    %s",
				envCheckLayers, i, a.Len(), b.Len(), t.layerOfCommand(f, i), cmdLine(a, i), cmdLine(b, i)))
		}
	}
	if a.Len() != b.Len() {
		panic(fmt.Sprintf("tela: %s: a partial recording has %d commands, a full one %d", envCheckLayers, a.Len(), b.Len()))
	}
}

// layerOfCommand describes the layer of command i of frame f.
func (t *Tree) layerOfCommand(f *frame, i int) string {
	in := f.inst[f.dl.Tag(i)]
	l := in.layer
	name := func(b *Box) string {
		if b == nil || b.el == nil {
			return "-"
		}
		return t.describe(b.el)
	}
	return fmt.Sprintf("%s box %s lead %s hoist %s recorded at paint %d of %d", layerKindNames[l.kind], name(l.box), name(l.lead), name(l.hoist), l.paint, t.lay.paints)
}

// cmdLine returns the line of command i in the dump of dl (one line per
// command).
func cmdLine(dl *gfx.DisplayList, i int) string {
	if lines := strings.Split(dl.String(), "\n"); i < len(lines) {
		return strings.TrimSpace(lines[i])
	}
	return "?"
}
