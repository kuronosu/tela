package gpu

import (
	"image"
	"math"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
)

// Layers: PushLayer and PopLayer, with the meaning and the geometry of the
// rasterizer (raster/clip.go, filter.go, blend.go).
//
// A layer is an offscreen target of the pool, as large as the pixels it
// composites (the clip and the region inside its device bounds; grown by
// the filters' reach when it has filters). The pass being encoded ends at
// PushLayer and the layer's content is a pass of its own, encoded without
// the clip around the layer; at PopLayer the filters run (filter.go), the
// pass of the surface below goes on, over the pixels it left, and one
// instance composites the layer through the clip that was active at
// PushLayer:
//
//   - with gfx.SrcOver, a quad that paints the layer's pixels at its
//     opacity, times the coverage of its mask, blended by the device like
//     any other;
//   - with any other blend mode, a quad of PipelineBlend, which the device
//     does not blend: the pixels under the layer are first copied to a
//     target (a fragment cannot read the target it writes), and the shader
//     computes the W3C formula from the layer and the copy, on 8-bit
//     values with the rasterizer's integer arithmetic where it has one,
//     then interpolates between the copy and the result by the clip's
//     coverage. The Porter-Duff operators are such modes.
//
// An operator that clears the backdrop where its source is transparent
// (gfx.BlendMode.Unbounded) changes the whole clip at PushLayer, which the
// bounds of its command are. A layer that shows nothing under one (it is
// empty, or at opacity 0) has no target: its composite reads no source
// (popEmpty).
//
// A mask (gfx.Mask) is its display list encoded into a target of its own
// before the content, under the transform at PushLayer and no clip, whole
// (not culled): the composite reads it and takes its alpha or luminance.
// It is drawn on the GPU, not rasterized on the CPU into the atlas, because
// a mask is a list recorded again every frame, without an identity to find
// its picture by: on the CPU it would be rasterized and uploaded each
// frame, where the GPU draws it with the glyphs and gradients it already
// holds and a steady frame uploads nothing.
//
// Passes are executed in the order they are encoded, so everything a
// layer needs is drawn when its composite is, and its targets go back to
// the pool as soon as the composite is encoded.
//
// perf: each layer ends the pass of the surface below it and starts it
// again: two passes per layer. The content of the layers that read nothing
// below them could be drawn before the pass of their surface, which would
// then run without a break, at the cost of keeping their targets until it
// ends. A layer with only an opacity around one primitive could be folded
// into the instance.

// layerRec is an open layer.
type layerRec struct {
	// outer is the state at PushLayer, inside the layer's bounds: the
	// composite goes through its clips, into the surface it draws into.
	outer state
	// The pass of the surface below, which goes on at PopLayer, and what
	// its quads are cut to.
	pass passHead
	lim  image.Rectangle
	// comp holds the pixels composited, and surf those of the layer's
	// target, which is larger for a layer with filters.
	comp, surf image.Rectangle
	target     *poolTarget
	opacity    uint8
	blend      gfx.BlendMode
	// mask is the target of the layer's mask, whose first pixel is the
	// device pixel maskOrg, or nil.
	mask     *poolTarget
	maskOrg  image.Point
	maskMode gfx.MaskMode
	// nf is the number of filters the layer pushed onto Encoder.dfs.
	nf int
	// empty: the layer has no target. Nothing of it shows, and its operator
	// composites transparent pixels.
	empty bool
}

// pixelBounds returns the device pixels a device-space box can touch, with
// a margin of one pixel, clamped to ±coordLimit (raster's pixelBounds).
func pixelBounds(x0, y0, x1, y1 float64) image.Rectangle {
	if !(x0 <= x1 && y0 <= y1) { // also NaN
		return image.Rectangle{}
	}
	return image.Rect(
		int(math.Floor(clampLim(x0)))-1, int(math.Floor(clampLim(y0)))-1,
		int(math.Ceil(clampLim(x1)))+1, int(math.Ceil(clampLim(y1)))+1,
	)
}

// devBounds returns the device pixels a rectangle of the root space of the
// list being encoded can touch (raster's devBounds).
func (e *Encoder) devBounds(bb gfx.Rect) image.Rectangle {
	return boundsUnder(&e.root, bb)
}

// boundsUnder returns the device pixels a rectangle can touch under m,
// with pixelBounds' margin.
func boundsUnder(m *gfx.Affine, bb gfx.Rect) image.Rectangle {
	if m.IsScaleTranslate() {
		x0, y0 := apply(m, bb.X0, bb.Y0)
		x1, y1 := apply(m, bb.X1, bb.Y1)
		return pixelBounds(min(x0, x1), min(y0, y1), max(x0, x1), max(y0, y1))
	}
	x0, y0 := math.Inf(1), math.Inf(1)
	x1, y1 := math.Inf(-1), math.Inf(-1)
	for _, p := range [4][2]float32{{bb.X0, bb.Y0}, {bb.X1, bb.Y0}, {bb.X1, bb.Y1}, {bb.X0, bb.Y1}} {
		x, y := apply(m, p[0], p[1])
		x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
	}
	return pixelBounds(x0, y0, x1, y1)
}

// contentBounds returns the union of the root-space bounds of the commands
// directly inside the block that starts at index i of the list being
// encoded.
func (e *Encoder) contentBounds(i int) gfx.Rect {
	var u gfx.Rect
	end := e.dl.Match(i)
	for j := i + 1; j < end; j++ {
		u = u.Union(e.dl.BoundsAt(j))
		if m := e.dl.Match(j); m > j {
			j = m // its push has the union of the nested block
		}
	}
	return u
}

// growXY returns rect grown by dx on the left and right and by dy on the
// top and bottom, clamped to ±coordLimit. An empty rect stays empty.
func growXY(rect image.Rectangle, dx, dy int) image.Rectangle {
	if rect.Empty() {
		return image.Rectangle{}
	}
	lim := image.Rect(-coordLimit, -coordLimit, coordLimit, coordLimit)
	return image.Rect(rect.Min.X-dx, rect.Min.Y-dy, rect.Max.X+dx, rect.Max.Y+dy).Intersect(lim)
}

// pushLayer starts the layer of the PushLayer at index i of the list being
// encoded. Its state has been pushed.
func (e *Encoder) pushLayer(i int, c gfx.PushLayer) {
	st := e.top()
	op := raster.Unit8(float64(c.Opacity))
	if op == 0 && !c.Blend.Unbounded() {
		st.skip = true
		return
	}
	// The layer's bounds (its content, clipped by the clip at PushLayer; for
	// a layer with filters, grown by their reach first; that clip for an
	// unbounded operator, whatever the content) in device pixels.
	bb := e.devBounds(e.dl.BoundsAt(i))
	clips := st.bound // the clips around the layer, for a filter graph's cut
	// outer is the state the composite is drawn in: the clips around the
	// layer, inside its bounds.
	if !e.narrow(st, bb) {
		return
	}
	if op == 0 || (c.Blend.Unbounded() && len(c.Filters) == 0 && e.dl.Match(i) == i+1) {
		// Nothing of the layer shows, or it holds nothing, and its operator
		// clears the clip all the same: there is nothing to draw first.
		e.layers = append(e.layers, layerRec{outer: *st, pass: e.pass, lim: e.lim, comp: st.scissor, empty: true, blend: c.Blend})
		st.layer = len(e.layers) - 1
		st.skip = true
		return
	}
	if e.fades(i, &c, st, op) {
		// The layer's one rectangle is drawn in its place, faded: no
		// target, no pass.
		st.fade = op
		return
	}
	outer := *st
	comp := st.scissor // the pixels the layer composites onto
	surf, in, lim := comp, comp, st.bound
	nf := 0
	graph := len(c.Filters) > 0 && isGraph(c.Filters)
	if len(c.Filters) > 0 && !graph {
		// The content of a layer with filters is kept up to their reach
		// beyond the pixels composited, and beyond the clip (which cuts
		// the filtered result): the passes of a blur and of the filters
		// after it read it there. As far as the rasterizer keeps it: a
		// fixed distance beyond the target (raster.FilterSurface), however
		// many filters, and layers around it, add up their reach.
		first := len(e.dfs)
		e.prepareFilters(c.Filters, &st.ctm)
		nf = len(e.dfs) - first
		rx, ry := filtersReach(e.dfs[first:])
		lim = growXY(st.bound, rx, ry).Intersect(e.devBounds(e.contentBounds(i)))
		surf = raster.FilterSurface(comp, rx, ry, e.target)
		in = surf.Intersect(lim)
	}
	fail := func(what string) {
		e.unsupported(what)
		clear(e.dfs[len(e.dfs)-nf:])
		e.dfs = e.dfs[:len(e.dfs)-nf]
		e.top().skip = true
	}
	if tl := e.res.limits.MaxTextureSize; surf.Dx() > tl || surf.Dy() > tl {
		fail("PushLayer (a layer larger than the device's textures)")
		return
	}
	rec := layerRec{outer: outer, pass: e.pass, lim: e.lim, comp: comp, surf: surf, opacity: op, blend: c.Blend, nf: nf, maskMode: c.Mask.Mode}
	rec.pass.hasClear = false // done by the pass that ends here
	if c.Mask.List != nil {
		var ok bool
		if rec.mask, rec.maskOrg, ok = e.renderMask(c.Mask, comp, outer.bound); !ok {
			fail("PushLayer (a mask larger than the device's textures)")
			return
		}
		st = e.top() // the mask's list may have grown the stack
	}
	rec.target, _ = e.acquireTarget(surf.Size(), FormatRGBA8) // it fits: checked above
	// The content: a pass of its own, into a transparent surface, without
	// the clips around the layer.
	e.setTarget(rec.target.id, surf.Min, &Clear{Rect: surf})
	e.layers = append(e.layers, rec)
	st.layer = len(e.layers) - 1
	st.scissor, st.bound, st.clip, st.mask, st.surf = in, lim, -1, -1, surf
	st.exact = st.exact || showsClear(c.Filters)
	e.lim = lim
	if graph {
		e.drawGraph(i, clips, comp)
		st.skip = true
		return
	}
	if in.Empty() {
		// No content can show, but the filters still run at PopLayer (a
		// color matrix can make transparent pixels visible).
		st.skip = true
	}
}

// showsClear reports whether the filters fs give a transparent pixel, or
// one of a level of alpha, a color: a color matrix whose alpha row adds a
// constant or reads the color (whole at any alpha, unpremultiplied). Under
// it a pixel that a shape's edges cover by a level where the rasterizer
// covers none (they differ by a level or two, ADR-326) would show, so the
// shapes there take the atlas (ADR-333). Filter graphs are the
// rasterizer's (drawGraph).
func showsClear(fs []gfx.Filter) bool {
	for _, f := range fs {
		if m, ok := f.(gfx.ColorMatrix); ok && (m.M[15] != 0 || m.M[16] != 0 || m.M[17] != 0 || m.M[19] != 0) {
			return true
		}
	}
	return false
}

// isGraph reports whether the filters of a layer are filter graphs (the
// Builder records no other filter with one).
func isGraph(fs []gfx.Filter) bool {
	_, ok := fs[0].(*gfx.FilterGraph)
	return ok
}

// graphStream is where the streams of the images of filter graphs start
// (gfx.Image.Stream): far above those core numbers from 1. The k-th graph
// layer of a frame that is not kept (graphcache.go) replaces the image of
// the k-th of the frame before.
const graphStream = 1 << 63

// drawGraph draws the filtered content of the layer of the PushLayer at
// index i, whose filters are graphs (gfx.FilterGraph, ADR-322), into its
// target: the rasterizer renders the layer alone, the result is drawn as
// an image over the pixels comp, and the layer's opacity, blend mode and
// mask apply at PopLayer as for any layer. The destination of that render
// is the pixels of the clips around the layer, so that the rasterizer cuts
// the filter regions there as a render of the whole list does. The image
// is kept for the frames after (graphcache.go): one that draws the same
// layer rasterizes and uploads nothing.
func (e *Encoder) drawGraph(i int, clips, comp image.Rectangle) {
	st := e.top()
	c := e.dl.At(i).(gfx.PushLayer)
	dst := clips.Intersect(e.target).Union(comp)
	cache := &e.res.graphs
	en := cache.find(e.dl, i, &c, &st.ctm, dst, comp)
	if en != nil {
		cache.hits++
	} else {
		// Every pixel the layer can composite, whatever the region: the
		// damage of later frames finds them.
		all := st.bound.Intersect(dst).Union(comp)
		img := e.renderGraph(i, dst, all)
		budget := graphCacheTargets * 4 * int64(e.target.Dx()) * int64(e.target.Dy())
		en = cache.store(e.res, e.dl, i, &c, &st.ctm, dst, all, budget, func(stream uint64) *gfx.Image {
			return gfx.NewStreamImage(all.Dx(), all.Dy(), copyRect(img, all), false, stream)
		})
		if en == nil {
			// Not kept: the pixels comp only, an image of the frame.
			e.graphs++
			en = &graphEntry{rect: comp, img: gfx.NewStreamImage(comp.Dx(), comp.Dy(), copyRect(img, comp), false, graphStream+uint64(e.graphs))}
		}
	}
	en.used = e.res.frame
	ctm := st.ctm
	st.ctm = gfx.Identity
	r := gfx.Rect{X0: float32(en.rect.Min.X), Y0: float32(en.rect.Min.Y), X1: float32(en.rect.Max.X), Y1: float32(en.rect.Max.Y)}
	e.drawImage(gfx.DrawImage{Image: en.img, Src: en.img.Bounds(), Dst: r, Sampling: gfx.SampleNearest})
	st.ctm = ctm
}

// renderGraph renders the layer of the PushLayer at index i, alone, with
// the rasterizer: onto a transparent image of the pixels dst (its
// destination), over the pixels region.
func (e *Encoder) renderGraph(i int, dst, region image.Rectangle) *image.RGBA {
	st := e.top()
	var b gfx.Builder
	b.PushTransform(st.ctm)
	b.Replay(e.dl, i, e.dl.Match(i)+1, func(k int, l gfx.PushLayer) gfx.PushLayer {
		if k == i {
			l.Opacity, l.Blend, l.Mask = 1, gfx.SrcOver, gfx.Mask{}
		}
		return l
	})
	b.PopTransform()
	n := 4 * dst.Dx() * dst.Dy()
	if cap(e.graphPix) < n {
		e.graphPix = make([]byte, n)
	}
	img := &image.RGBA{Pix: e.graphPix[:n], Stride: 4 * dst.Dx(), Rect: dst}
	raster.Render(img, b.Finish(), raster.Options{Region: region, GlyphCache: e.GlyphCache, Clear: &gfx.Transparent})
	return img
}

// copyRect returns a copy of the pixels rect of img.
func copyRect(img *image.RGBA, rect image.Rectangle) []byte {
	w, h := rect.Dx(), rect.Dy()
	pix := make([]byte, 4*w*h)
	for y := range h {
		copy(pix[4*w*y:4*w*(y+1)], img.Pix[img.PixOffset(rect.Min.X, rect.Min.Y+y):])
	}
	return pix
}

// fades reports whether the layer of the PushLayer c at index i, with the
// opacity op, is drawn without a target: it only fades (source-over, no
// filter, no mask) and holds one command, a rectangle filled with a color
// whose device edges fall on pixel boundaries. In its own target the
// rectangle's pixels would hold that color, exactly, and the composite
// would paint them at the layer's opacity times the clip's coverage: what
// the fill's instance computes when the opacity multiplies its coverage
// (FlagOpacity). A scrim that fades in is such a layer, over the whole
// window: three passes of its size less.
func (e *Encoder) fades(i int, c *gfx.PushLayer, st *state, op uint8) bool {
	if op == 255 || c.Blend != gfx.SrcOver || len(c.Filters) != 0 || c.Mask.List != nil || e.dl.Match(i) != i+2 {
		return false
	}
	fr, ok := e.dl.At(i + 1).(gfx.FillRect)
	if !ok || !st.ctm.IsAxisAligned() {
		return false
	}
	if _, ok := fr.Paint.(gfx.Color); !ok {
		return false
	}
	sh, _, ok := deviceShape(&st.ctm, gfx.RRect{Rect: fr.Rect})
	if !ok {
		return false
	}
	for _, v := range sh.rect {
		if v != math.Floor(v) {
			return false
		}
	}
	return true
}

// popLayer ends the layer the state on top of the stack opened: its
// filters run, and it is composited into the surface below.
func (e *Encoder) popLayer() {
	k := e.top().layer
	rec := e.layers[k]
	e.layers[k] = layerRec{}
	e.layers = e.layers[:k]
	if rec.empty {
		e.popEmpty(&rec)
		return
	}

	// What is composited: the layer's target, or the result of its filters.
	src := targetPlane(rec.target, rec.surf)
	if rec.nf > 0 {
		fs := e.dfs[len(e.dfs)-rec.nf:]
		out := e.runFilters(src, fs, rec.comp)
		if out.from != src.from {
			e.releaseTarget(src.t)
			src = out
		}
		clear(fs)
		e.dfs = e.dfs[:len(e.dfs)-rec.nf]
	}
	if src.from == 0 {
		// A step did not fit the device's textures (reported): the layer
		// is left out.
		e.releaseTarget(rec.mask)
		e.setTarget(rec.pass.target, rec.pass.origin, nil)
		e.lim = rec.lim
		return
	}
	e.composite(&rec, src)
	// Every pass that draws into these targets again comes after the one
	// being encoded.
	e.releaseTarget(src.t)
	e.releaseTarget(rec.mask)
}

// popEmpty composites a layer that shows nothing with its operator, which
// clears the pixels of the clip by its coverage. Those of a clip that falls
// on pixel boundaries are replaced: an instance of the pass that goes on, with
// no copy of what is under it.
//
// perf: so could be the insides of any other clip.
func (e *Encoder) popEmpty(rec *layerRec) {
	st := &rec.outer
	if st.clip >= 0 || st.mask >= 0 || e.noPlain {
		e.composite(rec, plane{})
		return
	}
	var in instance
	quad := e.begin(&in, st.bound) // a solid fill of no color
	e.pipeline = PipelineOpaque
	e.emitIn(&in, FlagFull, st, quad, quad, nil)
	e.pipeline = PipelineQuad
}

// composite composites the picture src (none: transparent pixels) into the
// surface below the layer rec, whose pass goes on.
func (e *Encoder) composite(rec *layerRec, src plane) {
	st := rec.outer
	st.scissor = st.scissor.Intersect(rec.comp)
	below := Source(rec.pass.target)
	if rec.pass.target == 0 {
		below = SourceDest
	}
	// A blend mode reads the pixels under the layer from a copy.
	//
	// perf: gfx.Copy reads them only under the edges of its clip, and the
	// content of an unbounded operator is drawn and composited over the whole
	// clip, where its target could hold the pixels it can touch.
	var back *poolTarget
	if rec.blend != gfx.SrcOver {
		var ok bool
		if back, ok = e.acquireTarget(st.scissor.Size(), FormatRGBA8); !ok {
			// An empty layer: the target of any other is no smaller.
			e.unsupported("PushLayer (a layer larger than the device's textures)")
			return
		}
		e.setTarget(back.id, st.scissor.Min, nil)
		e.copyPixels(st.scissor, below, rec.outer.surf, rec.pass.origin)
	}
	// The pass of the surface below goes on.
	e.setTarget(rec.pass.target, rec.pass.origin, nil)
	e.lim = rec.lim

	// One quad over the layer's bounds (which do not depend on the region;
	// the scissor keeps the pixels composited), through the clips at
	// PushLayer.
	var in instance
	b := st.bound
	quad := e.begin(&in, b)
	ox, oy := float64(quad.Min.X), float64(quad.Min.Y)
	sh := shape{rect: [4]float64{float64(b.Min.X), float64(b.Min.Y), float64(b.Max.X), float64(b.Max.Y)}}
	sh.put(&in, SlotShape, ox, oy)
	lp := layerPaint{src: src, opacity: rec.opacity, blend: rec.blend, inside: b}
	if rec.mask != nil {
		lp.mask, lp.maskOrg, lp.maskKind = rec.mask, rec.maskOrg, LayerMaskAlpha
		if rec.maskMode == gfx.MaskLuminance {
			lp.maskKind = LayerMaskLuminance
		}
	}
	if back != nil {
		lp.back, lp.backOrg = back, st.scissor.Min
	}
	e.emitLayer(&in, 0, &st, quad, &lp)
	e.releaseTarget(back)
}

// renderMask encodes the mask m of a layer that composites the device
// pixels comp into a target of its own and returns it, with the device
// pixel its first pixel is. lim holds the pixels the layer can composite
// in any region. ok is false when the mask does not fit a texture.
func (e *Encoder) renderMask(m gfx.Mask, comp, lim image.Rectangle) (t *poolTarget, org image.Point, ok bool) {
	ctm := e.top().ctm
	rect := comp
	if m.List.BackdropReach() > 0 {
		// Its backdrop filters read their shapes on the mask's surface:
		// the rasterizer's (raster.MaskSurface), drawn where it can change
		// the pixels composited, so that the target follows them, not
		// the list's bounds.
		box := image.Rect(-coordLimit, -coordLimit, coordLimit, coordLimit)
		all := boundsUnder(&ctm, m.List.Bounds()).Intersect(box)
		var logical image.Rectangle
		rect, logical = raster.MaskSurface(m.List, ctm, all, comp, e.target)
		lim = logical.Union(lim)
	}
	if t, ok = e.acquireTarget(rect.Size(), FormatRGBA8); !ok {
		return nil, org, false
	}
	e.setTarget(t.id, rect.Min, &Clear{Rect: rect})
	dl, root, saved := e.dl, e.root, e.lim
	depth := len(e.stack)
	e.stack = append(e.stack, state{ctm: ctm, scissor: rect, bound: lim, clip: -1, mask: -1, surf: rect, layer: -1})
	// The root space of the mask's list is the space the layer is pushed
	// in.
	e.dl, e.root, e.lim = m.List, ctm, lim
	for i := range m.List.Len() {
		e.visit(i, m.List.At(i))
	}
	e.dl, e.root, e.lim = dl, root, saved
	e.stack = e.stack[:depth]
	return t, rect.Min, true
}

// layerPaint is the paint of an instance that paints the pixels of a
// target (FlagLayer): a layer, or a filtered backdrop.
type layerPaint struct {
	src     plane
	opacity uint8
	blend   gfx.BlendMode
	// fade: the opacity scales the colors, as for a backdrop filter; else
	// it is coverage.
	fade bool
	// The mask of a layer (a LayerMask constant, and the device pixel of
	// its target's first pixel), and the copy of the backdrop a blend
	// mode reads.
	mask     *poolTarget
	maskOrg  image.Point
	maskKind uint32
	back     *poolTarget
	backOrg  image.Point
	// inside holds pixels the instance's shape covers entirely (emitShape).
	inside image.Rectangle
	// opaque: every pixel of src is opaque.
	opaque bool
}

// emitLayer finishes an instance that paints the pixels of a target and
// emits it: in holds its shape, flags the shape's.
func (e *Encoder) emitLayer(in *instance, flags uint32, st *state, quad image.Rectangle, lp *layerPaint) {
	head := uint32(lp.opacity) | uint32(lp.blend)<<8 | lp.maskKind<<16
	if lp.fade {
		head |= 1 << 24
	}
	in[SlotHead][1] = head
	in[SlotTex][0], in[SlotTex][1] = uint32(int32(-lp.src.org.X)), uint32(int32(-lp.src.org.Y))
	// Whole numbers, which float32 holds exactly.
	in.floats(SlotPaint+1, float64(-lp.maskOrg.X), float64(-lp.maskOrg.Y), float64(-lp.backOrg.X), float64(-lp.backOrg.Y))
	e.sources = [3]Source{lp.src.from}
	if lp.mask != nil {
		e.sources[1] = Source(lp.mask.id)
	}
	if lp.back != nil {
		e.sources[2] = Source(lp.back.id)
		e.pipeline = PipelineBlend
	}
	e.srcOpaque = lp.opaque
	e.emitShape(in, flags|FlagLayer, st, quad, lp.inside, false)
	e.sources, e.pipeline, e.srcOpaque = [3]Source{}, PipelineQuad, false
}
