package raster

import (
	"image"
	"math"

	"github.com/kuronosu/tela/internal/gfx"
)

// Clips and layers.
//
// The clip is the blitter's clip rectangle (device pixels that may be
// written: the region, intersected with the bounds of every active clip)
// plus an optional 8-bit coverage mask (blitter.cm). A clip push:
//
//   - for a rectangle whose device edges fall on whole pixels (under a
//     transform that keeps it axis-aligned), only shrinks the clip
//     rectangle: no mask;
//   - otherwise rasterizes the shape's coverage, with the same coverage
//     producers as fills (rect, rrect and path fast paths included), into a
//     new mask that covers only the clip rectangle ∩ the shape's device
//     bounds, multiplied by the enclosing mask (nested clips intersect). The
//     mask values depend only on the geometry and the absolute pixel
//     coordinates, so region renders stay bit-identical. A mask records a
//     rectangle where it is known to be 255 (the interior of a rectangle or
//     the central band of a rounded rectangle): nothing is stored there, and
//     drawing skips the multiplication, so that a rounded clip costs its
//     edges and not its area. A clip that such a rectangle covers whole
//     needs no mask.
//
// A layer (PushLayer) renders its content into an offscreen premultiplied
// buffer that covers the clip rectangle ∩ the layer's device bounds,
// starting transparent and with no clip mask: the clip that is active at
// PushLayer is applied once, at PopLayer, when the buffer is composited
// with the layer's opacity, mask and blend mode through the clip mask (see
// blend.go). Clipping the group as a whole, rather than each child, is what
// CSS does for opacity groups and keeps antialiased clip edges free of
// seams.
//
// A layer's mask (gfx.Mask) is rendered at PushLayer, before the content:
// its list is drawn, under the transform current at PushLayer, onto a
// transparent surface over the pixels the layer composites (when its list
// holds backdrop filters that spread, which read their surface, over the
// device bounds of the mask near the destination and within the reach of
// its filters of those pixels, see MaskSurface), with no clip, and
// converted to an 8-bit coverage (alpha, or luminance times alpha). The
// mask is not clipped by the region or by the clips around the layer, only
// cut to the pixels that are composited, so its values depend on the
// geometry and the absolute pixel coordinates only.

// pushClip intersects the clip with the shape of a PushClip* command. The
// state has already been saved.
func (r *Renderer) pushClip(c gfx.Command) {
	switch c := c.(type) {
	case gfx.PushClipRect:
		r.clipRect(c.Rect)
	case gfx.PushClipRRect:
		rr := c.RRect
		if rr.IsRect() {
			r.clipRect(rr.Rect)
			return
		}
		bounds, inner := r.rectBounds(rr.Rect), image.Rectangle{}
		if r.ctm.IsScaleTranslate() {
			inner = r.rrectInner(rr)
		}
		if r.beginMask(bounds, inner) {
			r.coverRRect(rr)
			r.endMask()
		}
	case gfx.PushClipPath:
		if r.beginMask(r.pathBounds(c.Path), image.Rectangle{}) {
			r.fillPath(c.Path, c.Rule)
			r.endMask()
		}
	}
}

// clipRect intersects the clip with a local-space rectangle.
func (r *Renderer) clipRect(rect gfx.Rect) {
	m := &r.ctm
	if !m.IsAxisAligned() {
		if r.beginMask(r.rectBounds(rect), image.Rectangle{}) {
			r.coverRect(rect)
			r.endMask()
		}
		return
	}
	x0, y0 := apply(m, gfx.Pt(rect.X0, rect.Y0))
	x1, y1 := apply(m, gfx.Pt(rect.X1, rect.Y1))
	X0, Y0 := Snap(clampLim(min(x0, x1))), Snap(clampLim(min(y0, y1)))
	X1, Y1 := Snap(clampLim(max(x0, x1))), Snap(clampLim(max(y0, y1)))
	// The pixels that the rectangle touches, and those it covers fully.
	outer := image.Rect(int(X0>>fracBits), int(Y0>>fracBits), int((X1+one-1)>>fracBits), int((Y1+one-1)>>fracBits))
	full := rectNoSwap(int((X0+one-1)>>fracBits), int((Y0+one-1)>>fracBits), int(X1>>fracBits), int(Y1>>fracBits))
	if X0 >= X1 || Y0 >= Y1 {
		outer = image.Rectangle{}
	}
	if outer == full { // pixel aligned: no mask needed
		r.narrow(outer)
		return
	}
	if r.beginMask(outer, full) {
		r.fillRectFixed(X0, Y0, X1, Y1)
		r.endMask()
	}
}

// narrow intersects the clip rectangle with rect; an empty result makes
// everything up to the matching pop invisible.
func (r *Renderer) narrow(rect image.Rectangle) {
	b := &r.blit
	r.bound = r.bound.Intersect(rect)
	b.clip = b.clip.Intersect(rect)
	if b.clip.Empty() {
		b.clip = image.Rectangle{}
		r.skipping = true
	}
}

// beginMask narrows the clip rectangle to bounds (the device pixels the
// clip shape may cover) and prepares a new mask over it; the caller then
// rasterizes the shape's coverage and calls endMask. inner is a rectangle
// where the shape covers every pixel fully. It returns false if nothing is
// left, with everything clipped away, or if inner covers all that is left:
// the clip mask around the shape stays the active one.
func (r *Renderer) beginMask(bounds, inner image.Rectangle) bool {
	r.narrow(bounds)
	b := &r.blit
	if r.skipping || b.clip.In(inner) {
		return false
	}
	inner = inner.Intersect(b.clip)
	if b.cm.data != nil {
		inner = inner.Intersect(b.cm.inner)
	}
	b.a8, b.a8Stride, b.a8Origin = r.getMask(b.clip, inner), b.clip.Dx(), b.clip.Min
	r.stack[len(r.stack)-1].ownMask = b.a8
	b.toMask, b.a8Inner = true, inner
	return true
}

// getMask returns a buffer from getBuf for a mask over rect, zeroed outside
// inner, a rectangle in it.
func (r *Renderer) getMask(rect, inner image.Rectangle) []uint8 {
	w := rect.Dx()
	buf, dirty := r.takeBuf(w * rect.Dy())
	switch {
	case !dirty:
	case inner.Empty():
		clear(buf)
	default:
		a, z := inner.Min.X-rect.Min.X, inner.Max.X-rect.Min.X
		// From the end of a row of inner to the start of the next one.
		i := (inner.Min.Y-rect.Min.Y)*w + a
		clear(buf[:i])
		for range inner.Dy() - 1 {
			clear(buf[i+z-a : i+w])
			i += w
		}
		clear(buf[i+z-a:])
	}
	return buf
}

// endMask makes the mask rasterized since beginMask the active clip mask.
func (r *Renderer) endMask() {
	b := &r.blit
	b.cm = clipMask{data: b.a8, stride: b.a8Stride, rect: b.clip, inner: b.a8Inner}
	b.toMask, b.a8, b.a8Inner = false, nil, image.Rectangle{}
}

// rectNoSwap is image.Rect without the swapping of inverted coordinates: an
// inverted rectangle is empty (the zero Rectangle).
func rectNoSwap(x0, y0, x1, y1 int) image.Rectangle {
	if x0 >= x1 || y0 >= y1 {
		return image.Rectangle{}
	}
	return image.Rectangle{Min: image.Pt(x0, y0), Max: image.Pt(x1, y1)}
}

// pixelBounds returns the device pixels that a device-space box can touch,
// with a margin of one pixel for rounding, clamped to ±coordLimit.
func pixelBounds(x0, y0, x1, y1 float64) image.Rectangle {
	if !(x0 <= x1 && y0 <= y1) { // also NaN
		return image.Rectangle{}
	}
	return image.Rect(
		int(math.Floor(clampLim(x0)))-1, int(math.Floor(clampLim(y0)))-1,
		int(math.Ceil(clampLim(x1)))+1, int(math.Ceil(clampLim(y1)))+1,
	)
}

// affineBounds returns the device pixels that a rectangle can touch under
// m.
func affineBounds(m *gfx.Affine, rect gfx.Rect) image.Rectangle {
	x0, y0 := math.Inf(1), math.Inf(1)
	x1, y1 := math.Inf(-1), math.Inf(-1)
	for _, p := range [4]gfx.Point{{X: rect.X0, Y: rect.Y0}, {X: rect.X1, Y: rect.Y0}, {X: rect.X1, Y: rect.Y1}, {X: rect.X0, Y: rect.Y1}} {
		x, y := apply(m, p)
		x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
	}
	return pixelBounds(x0, y0, x1, y1)
}

// rectBounds returns the device pixels that a local-space rectangle can
// touch under the current transform.
func (r *Renderer) rectBounds(rect gfx.Rect) image.Rectangle {
	return affineBounds(&r.ctm, rect)
}

// pathBounds returns the device pixels that a local-space path can touch
// under the current transform (from its control points).
func (r *Renderer) pathBounds(p gfx.Path) image.Rectangle {
	m := &r.ctm
	x0, y0 := math.Inf(1), math.Inf(1)
	x1, y1 := math.Inf(-1), math.Inf(-1)
	for _, pt := range p.Points() {
		x, y := apply(m, pt)
		x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
	}
	return pixelBounds(x0, y0, x1, y1)
}

// rrectInner returns pixels that a rounded rectangle covers fully under the
// current scale/translate transform: the larger of its horizontal band
// (full width, between the corners' vertical extents) and its vertical band,
// shrunk by one pixel for rounding. It may be empty.
func (r *Renderer) rrectInner(rr gfx.RRect) image.Rectangle {
	m := &r.ctm
	x0, y0 := apply(m, gfx.Pt(rr.Rect.X0, rr.Rect.Y0))
	x1, y1 := apply(m, gfx.Pt(rr.Rect.X1, rr.Rect.Y1))
	x0, x1 = min(x0, x1), max(x0, x1)
	y0, y1 = min(y0, y1), max(y0, y1)
	var rx, ry float64
	for _, p := range rr.Radii {
		rx = max(rx, float64(p.X)*math.Abs(float64(m[0])))
		ry = max(ry, float64(p.Y)*math.Abs(float64(m[3])))
	}
	in := func(x0, y0, x1, y1 float64) image.Rectangle {
		if !(x0 < x1 && y0 < y1) || x0 < -coordLimit || y0 < -coordLimit || x1 > coordLimit || y1 > coordLimit {
			return image.Rectangle{}
		}
		return rectNoSwap(int(math.Ceil(x0))+1, int(math.Ceil(y0))+1, int(math.Floor(x1))-1, int(math.Floor(y1))-1)
	}
	h := in(x0, y0+ry, x1, y1-ry)
	v := in(x0+rx, y0, x1-rx, y1)
	if h.Empty() || (!v.Empty() && v.Dx()*v.Dy() > h.Dx()*h.Dy()) {
		return v
	}
	return h
}

// pushLayer starts an offscreen layer for the PushLayer at index i of the
// list. The state has already been saved.
func (r *Renderer) pushLayer(i int, c gfx.PushLayer) {
	op := unit8(float64(c.Opacity))
	if op == 0 {
		if !c.Blend.Unbounded() {
			r.narrow(image.Rectangle{})
			return
		}
		// The operator still clears the clip, with a transparent source:
		// neither content, filters nor mask matter.
		c.Filters, c.Mask = nil, gfx.Mask{}
	}
	if gfx.IsGraph(c.Filters) {
		r.pushGraphLayer(i, c, op)
		return
	}
	if len(c.Filters) > 0 {
		r.pushFilterLayer(i, c, op)
		return
	}
	// The layer's root-space bounds (its content, clipped by the clip at
	// PushLayer; that clip for an unbounded operator) in device pixels.
	r.narrow(r.devBounds(r.dl.BoundsAt(i)))
	if r.skipping || r.fadeRect(i, &c, op) {
		return
	}
	b := &r.blit
	rect := b.clip
	mask := r.renderMask(c.Mask, rect)
	buf := r.getBuf(4 * rect.Dx() * rect.Dy())
	st := &r.stack[len(r.stack)-1]
	st.layer, st.pix, st.stride, st.origin, st.surf, st.opacity = true, b.pix, b.stride, b.origin, buf, op
	st.comp, st.surfRect, st.blend, st.mask = rect, rect, c.Blend, mask
	// The saved clip is the one before narrow: the layer is composited
	// within the narrowed rectangle, which lies inside it.
	b.pix, b.stride, b.origin, b.cm = buf, 4*rect.Dx(), rect.Min, clipMask{}
	r.surfBounds = rect
	r.skipping = op == 0
}

// fadeRect draws the layer of the PushLayer c at index i, with the opacity
// op, without a surface, and reports whether it did: a layer that only fades
// (source-over, no mask; pushLayer took the filters) one rectangle filled
// with a color, whose device edges fall on pixel boundaries. On the layer's
// surface its pixels would be that color, exactly, and compositing them is
// the blend of a fill with the coverage op, clip masks included. A scrim
// that fades in is such a layer, over the whole window (gpu.Encoder.fades).
func (r *Renderer) fadeRect(i int, c *gfx.PushLayer, op uint8) bool {
	if op == 0 || c.Blend != gfx.SrcOver || c.Mask.List != nil || r.dl.Match(i) != i+2 || !r.ctm.IsAxisAligned() {
		return false
	}
	f, ok := r.dl.At(i + 1).(gfx.FillRect)
	if !ok {
		return false
	}
	color, ok := f.Paint.(gfx.Color)
	if !ok {
		return false
	}
	x0, y0 := apply(&r.ctm, gfx.Pt(f.Rect.X0, f.Rect.Y0))
	x1, y1 := apply(&r.ctm, gfx.Pt(f.Rect.X1, f.Rect.Y1))
	var e [4]int64 // coverRect's edges
	for k, v := range [4]float64{min(x0, x1), min(y0, y1), max(x0, x1), max(y0, y1)} {
		if e[k] = Snap(clampLim(v)); e[k]&(one-1) != 0 {
			return false
		}
	}
	b := &r.blit
	b.setShader(r.solidFor(color))
	rect := image.Rect(int(e[0]>>fracBits), int(e[1]>>fracBits), int(e[2]>>fracBits), int(e[3]>>fracBits)).Intersect(b.clip)
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		b.run(y, rect.Min.X, rect.Dx(), op)
	}
	r.skipping = true // the rectangle, until the pop
	return true
}

// renderMask renders the mask m of a layer that composites the device
// pixels comp (not empty) and returns its 8-bit coverage over comp (stride
// comp.Dx()), or nil when the layer has no mask. The blitter still targets
// the surface below the layer, which is left untouched.
func (r *Renderer) renderMask(m gfx.Mask, comp image.Rectangle) []uint8 {
	if m.List == nil {
		return nil
	}
	lim := image.Rect(-coordLimit, -coordLimit, coordLimit, coordLimit)
	rect := comp
	if m.List.BackdropReach() > 0 {
		// Its backdrop filters read their shapes on the mask's surface:
		// see MaskSurface.
		saved := r.root
		r.root = r.ctm
		all := r.devBounds(m.List.Bounds()).Intersect(lim)
		r.root = saved
		// Cut around the destination, or inside a layer of filter graphs
		// around its surface: comp and r.ctm are in its filter space,
		// which a rotation or a lowered resolution makes other than
		// device space.
		rect, _ = MaskSurface(m.List, r.ctm, all, comp, r.filterBase())
	}
	b := &r.blit
	pix := r.getBuf(4 * rect.Dx() * rect.Dy())
	surf, stride, origin := b.pix, b.stride, b.origin
	dl, root := r.dl, r.root
	r.save()
	b.pix, b.stride, b.origin = pix, 4*rect.Dx(), rect.Min
	b.clip, b.cm = rect, clipMask{}
	r.region, r.bound, r.surfBounds = rect, lim, rect
	r.skipping = false
	// The root space of the mask list is the current local space. The
	// barriers of a phased render (r.ph) are command indices of the main
	// list: the mask list's commands must not pass them (its backdrop
	// filters read the mask's own surface, never the destination).
	// Options.From and Snap name commands of the main list too: the mask
	// list is drawn whole, and takes no snapshot.
	r.dl, r.root = m.List, r.ctm
	ph, from, snapped := r.ph, r.from, r.snapped
	r.ph, r.from, r.snapped = nil, 0, true
	for i := range m.List.Len() {
		r.visit(i, m.List.At(i))
	}
	r.ph, r.from, r.snapped = ph, from, snapped
	r.dl, r.root = dl, root
	r.restore()
	b.pix, b.stride, b.origin = surf, stride, origin

	cov := r.getBuf(comp.Dx() * comp.Dy())
	w := comp.Dx()
	for y := comp.Min.Y; y < comp.Max.Y; y++ {
		i := (y-rect.Min.Y)*4*rect.Dx() + 4*(comp.Min.X-rect.Min.X)
		maskCoverage(cov[(y-comp.Min.Y)*w:(y-comp.Min.Y+1)*w], pix[i:i+4*w], w, m.Mode)
	}
	r.putBuf(pix)
	return cov
}

const (
	// filterSupportMax bounds the device support of one blur or drop
	// shadow: newKernel caps its standard deviation at maxSigma and its
	// offset at maxOffset, and keeps the kernel within 3 sigma plus the
	// offset.
	filterSupportMax = 3*maxSigma + maxOffset + 1
	// maskCut is how far beyond the destination the surface of a mask
	// with backdrop filters extends at most. Its pixels are those of a
	// surface over all of the mask's bounds as long as the reach of its
	// filters (maskReach, of nested masks' lists included) stays within
	// it: any single filter, however large. Hostile lists, whose filters
	// add up to more, cost at most the destination grown by maskCut.
	maskCut = filterSupportMax
)

// MaskSurface returns the device pixels that the surface of a mask must
// cover when its list dl, drawn under m (the layer's local space to device
// space), holds backdrop filters that spread pixels, which read their
// shapes on that surface: for a layer that composites comp inside the
// destination dest, with all the device bounds of the list (inside a
// layer of filter graphs, m, all, comp and dest are in its filter space,
// dest its surface: filterBase). The mask's
// surface is all of its bounds within maskCut of the destination, logical
// (it does not depend on comp, so the pixels do not depend on the region
// rendered), but only its pixels within the reach of the list's filters
// of comp (maskReach) can change a pixel of comp: rect, the pixels to
// render, is logical cut there too, so that its size follows the pixels
// masked, not the list's bounds (as filter graphs are cut, ADR-322). Both
// hold comp.
func MaskSurface(dl *gfx.DisplayList, m gfx.Affine, all, comp, dest image.Rectangle) (rect, logical image.Rectangle) {
	logical = all.Intersect(growXY(dest, maskCut, maskCut)).Union(comp)
	gx, gy := maskReach(dl, &m)
	return logical.Intersect(growXY(comp, gx, gy)).Union(comp), logical
}

// maskReach returns how far, along device x and y, a pixel of the surface
// of the mask list dl drawn under m (local to device) can change another
// one: the sum, over its layers with blurs or drop shadows and its backdrop
// filters that spread pixels, of their device reach, each bounded by
// filterSupportMax per filter.
//
// The pixels of a mask over comp are those of its logical surface
// (MaskSurface) when the surface rendered covers comp grown by this reach.
// What a smaller surface changes starts outside it: pixels it does not
// paint, a backdrop filter's shape mirrored at its edge instead of further
// out, a filter layer's surface (which extends beyond the surface by the
// layer's reach) that ends sooner. Each blur, drop shadow or backdrop
// filter carries a change at most its reach closer to comp, so changes
// starting beyond the sum of the reaches never reach it. Layers of filter
// graphs do not count: their surfaces do not depend on the surface around
// them (graph.go), only their composited pixels do, which are exact. Nor
// do nested masks: their pixels over what their layers composite are
// exact by the same rule.
func maskReach(dl *gfx.DisplayList, m *gfx.Affine) (int, int) {
	// A root-space vector of length l moves by at most l·nx along device
	// x and l·ny along y.
	nx := math.Abs(float64(m[0])) + math.Abs(float64(m[2]))
	ny := math.Abs(float64(m[1])) + math.Abs(float64(m[3]))
	var gx, gy int
	add := func(reach float32, filters int) {
		// Two pixels of margin for the rounding of the root-space reach
		// and of the kernels' supports.
		dev := func(n float64) int {
			d := float64(reach) * n
			capped := filters * filterSupportMax
			if !(d < float64(capped)) { // also NaN
				return capped
			}
			return min(int(math.Ceil(d))+2, capped)
		}
		gx += dev(nx)
		gy += dev(ny)
	}
	for i := range dl.Len() {
		if c, ok := dl.At(i).(gfx.PushLayer); ok && len(c.Filters) > 0 && !gfx.IsGraph(c.Filters) {
			if reach := dl.LayerReach(i); reach > 0 {
				add(reach, len(c.Filters))
			}
		}
	}
	for k := range dl.NumBackdrops() {
		i, _, reach, _ := dl.Backdrop(k)
		if reach > 0 {
			add(reach, len(dl.At(i).(gfx.BackdropFilter).Filters))
		}
	}
	return min(gx, 2*coordLimit), min(gy, 2*coordLimit)
}
