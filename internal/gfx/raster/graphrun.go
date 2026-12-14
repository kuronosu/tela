// Ported in part from filtra 0.1.1 (https://github.com/LaurenzV/filtra,
// crates filtra, filtra_core and filtra_kernels), resvg's filter engine.
// Copyright 2026 the filtra Authors. Licensed under Apache-2.0 OR MIT.
// See THIRD_PARTY.md.

package raster

import (
	"image"
	"math"
	"slices"

	"github.com/kuronosu/tela/internal/gfx"
)

// The evaluation of a filter graph, as filtra plans it: each primitive
// writes an image over its subregion clipped to the filter region (in
// pixels of filter space), pixels outside an image are transparent black,
// the source is the surface clipped to the region, and colors are
// converted between sRGB and linearRGB where a primitive needs the other
// space (each value at most once). Only the primitives the last one needs
// are evaluated; an image is released after its last read.

// fimg is an image of a graph evaluation.
type fimg struct {
	rect image.Rectangle // its pixels
	pix  []uint8         // premultiplied RGBA, 4*rect.Dx()*rect.Dy() bytes
	lin  bool            // linearRGB values
	conv []uint8         // the same pixels in the other space, or nil
	cell image.Rectangle // the subregion, not clipped to the region (feTile)
	uses int             // reads left
	own  bool            // pix is a buffer of the evaluation
}

// graphRun is the state of one graph's evaluation.
type graphRun struct {
	r      *Renderer
	gl     *graphLayer
	g      *gfx.FilterGraph
	region image.Rectangle
	sx, sy float64 // pixels per local unit
	res    []fimg  // results, then SourceGraphic and SourceAlpha
}

// runGraph evaluates g on the surface surf (pixels srect of filter space,
// the source) and writes the result over it, transparent outside its
// image.
func (r *Renderer) runGraph(g *gfx.FilterGraph, gl *graphLayer, surf []uint8, srect image.Rectangle) {
	n := len(g.Prims)
	e := graphRun{r: r, gl: gl, g: g, sx: float64(gl.f[0]), sy: float64(gl.f[3])}
	e.region = coveredPixels(&gl.f, g.Region).Intersect(srect)
	if n == 0 || e.region.Empty() {
		clear(surf)
		return
	}
	// The images and the needed primitives of a graph are stacked on
	// Renderer.gres and gneed: an feImage list can hold graph layers,
	// evaluated while this graph is.
	base, nbase := len(r.gres), len(r.gneed)
	r.gres = slices.Grow(r.gres, n+2)[:base+n+2]
	r.gneed = slices.Grow(r.gneed, n)[:nbase+n]
	e.res = r.gres[base : base+n+2 : base+n+2]
	need := r.gneed[nbase : nbase+n : nbase+n]
	clear(e.res)
	clear(need)
	defer func() {
		clear(e.res)
		clear(r.gres[base:cap(r.gres)])
		r.gres, r.gneed = r.gres[:base], r.gneed[:nbase]
	}()
	// The primitives the last one needs, and the reads of every image.
	need[n-1] = true
	for k := n - 1; k >= 0; k-- {
		if !need[k] {
			continue
		}
		for _, in := range g.Prims[k].In {
			e.res[e.slot(in)].uses++
			if in >= 0 {
				need[in] = true
			}
		}
	}
	e.res[n-1].uses++ // the final read
	src := &e.res[n]
	if src.uses > 0 || e.res[n+1].uses > 0 {
		src.rect, src.cell, src.uses = e.region, e.region, src.uses+e.res[n+1].uses
		src.pix = r.getBuf(4 * e.region.Dx() * e.region.Dy())
		src.own = true
		copyPlane(src.pix, e.region, surf, srect)
	}
	for k := range n {
		if need[k] {
			e.prim(k)
		}
	}
	out := e.read(SourceIndex(n-1), false)
	clear(surf)
	copyPlane(surf, srect, out, e.res[n-1].rect)
	e.release(n - 1)
	for k := range e.res {
		e.free(&e.res[k])
	}
}

// SourceIndex is a FilterInput as an int (for readability).
func SourceIndex(k int) gfx.FilterInput { return gfx.FilterInput(k) }

// slot returns the index in e.res of an input.
func (e *graphRun) slot(in gfx.FilterInput) int {
	switch in {
	case gfx.SourceGraphic:
		return len(e.g.Prims)
	case gfx.SourceAlpha:
		return len(e.g.Prims) + 1
	}
	return int(in)
}

// read returns the pixels of an input in the given space (linearRGB when
// lin), converting them once.
func (e *graphRun) read(in gfx.FilterInput, lin bool) []uint8 {
	im := e.input(in)
	if im.lin == lin {
		return im.pix
	}
	if im.conv == nil {
		im.conv = e.r.getBuf(len(im.pix))
		convertSpace(im.conv, im.pix, lin)
	}
	return im.conv
}

// input returns the image of an input, creating SourceAlpha on first use.
func (e *graphRun) input(in gfx.FilterInput) *fimg {
	im := &e.res[e.slot(in)]
	if in == gfx.SourceAlpha && im.pix == nil {
		src := &e.res[len(e.g.Prims)]
		im.rect, im.cell = src.rect, src.cell
		im.pix = e.r.getBuf(len(src.pix))
		im.own = true
		for i := 3; i < len(src.pix); i += 4 {
			im.pix[i] = src.pix[i]
		}
	}
	return im
}

// release counts a read of an input and frees its image after the last.
func (e *graphRun) release(k int) {
	im := &e.res[k]
	im.uses--
	if im.uses <= 0 {
		e.free(im)
	}
}

func (e *graphRun) free(im *fimg) {
	if im.own && im.pix != nil {
		e.r.putBuf(im.pix)
	}
	if im.conv != nil {
		e.r.putBuf(im.conv)
	}
	*im = fimg{}
}

// copyPlane copies the pixels of src (rectangle srect) inside drect into
// dst (rectangle drect); the other pixels of dst are left as they are.
func copyPlane(dst []uint8, drect image.Rectangle, src []uint8, srect image.Rectangle) {
	o := drect.Intersect(srect)
	if o.Empty() {
		return
	}
	n := 4 * o.Dx()
	for y := o.Min.Y; y < o.Max.Y; y++ {
		di := 4 * ((y-drect.Min.Y)*drect.Dx() + o.Min.X - drect.Min.X)
		si := 4 * ((y-srect.Min.Y)*srect.Dx() + o.Min.X - srect.Min.X)
		copy(dst[di:di+n], src[si:si+n])
	}
}

// view returns the pixels of src (rectangle srect) over rect, transparent
// outside srect: src itself when the rectangles are equal, otherwise a
// buffer to put back (owned).
func (e *graphRun) view(src []uint8, srect, rect image.Rectangle) (pix []uint8, owned bool) {
	if srect == rect {
		return src, false
	}
	pix = e.r.getBuf(4 * rect.Dx() * rect.Dy())
	copyPlane(pix, rect, src, srect)
	return pix, true
}

// inView returns input j of primitive p over rect in the given space.
func (e *graphRun) inView(p *gfx.FilterPrim, j int, rect image.Rectangle, lin bool) (pix []uint8, owned bool) {
	im := e.input(p.In[j])
	return e.view(e.read(p.In[j], lin), im.rect, rect)
}

func (e *graphRun) done(pix []uint8, owned bool) {
	if owned {
		e.r.putBuf(pix)
	}
}

// prim evaluates primitive k.
func (e *graphRun) prim(k int) {
	p := &e.g.Prims[k]
	sub := coveredPixels(&e.gl.f, p.Subregion)
	dst := sub.Intersect(e.region)
	lin := p.LinearRGB
	var first *fimg
	if len(p.In) > 0 {
		first = e.input(p.In[0])
	}
	// The space of the result: feOffset, feTile and feDisplacementMap move
	// pixels without changing them and keep their input's (Filter Effects
	// 1, §10); feFlood and feImage give sRGB.
	space := lin
	switch p.Op.(type) {
	case gfx.FeFlood, gfx.FeImage:
		space = false
	case gfx.FeOffset, gfx.FeTile, gfx.FeDisplacementMap:
		if first != nil {
			space = first.lin
		}
	}
	out := &e.res[k]
	uses := out.uses
	*out = fimg{rect: dst, cell: sub, lin: space, uses: uses, own: true}
	out.pix = e.r.getBuf(4 * dst.Dx() * dst.Dy())
	if !dst.Empty() {
		e.compute(p, out, space, lin)
	}
	for _, in := range p.In {
		e.release(e.slot(in))
	}
}

// compute writes the result of p over out.rect (not empty) in the space
// space; lin is the primitive's color-interpolation-filters.
func (e *graphRun) compute(p *gfx.FilterPrim, out *fimg, space, lin bool) {
	dst := out.rect
	nin := len(p.In)
	arity := func(n int) bool { return nin == n }
	switch op := p.Op.(type) {
	case gfx.FeFlood:
		if arity(0) {
			fillColor(out.pix, premul8(op.Color.Clamp()))
		}
	case gfx.FeImage:
		if arity(0) && op.List != nil {
			e.r.renderGraphImage(op.List, &e.gl.f, out.pix, dst)
		}
	case gfx.FeOffset:
		if arity(1) {
			im := e.input(p.In[0])
			offsetPlane(out.pix, dst, e.read(p.In[0], space), im.rect, roundAway(float64(op.DX)*e.sx), roundAway(float64(op.DY)*e.sy))
		}
	case gfx.FeTile:
		if arity(1) {
			im := e.input(p.In[0])
			tilePlane(out.pix, dst, e.read(p.In[0], space), im.rect, im.cell)
		}
	case gfx.FeMerge:
		for j := range p.In {
			in, owned := e.inView(p, j, dst, space)
			if j == 0 {
				copy(out.pix, in)
			} else {
				mergeOver(out.pix, in)
			}
			e.done(in, owned)
		}
	case gfx.FeComposite:
		if arity(2) {
			s, so := e.inView(p, 0, dst, space)
			b, bo := e.inView(p, 1, dst, space)
			compositePlane(out.pix, s, b, op)
			e.done(s, so)
			e.done(b, bo)
		}
	case gfx.FeBlend:
		if arity(2) {
			s, so := e.inView(p, 0, dst, space)
			b, bo := e.inView(p, 1, dst, space)
			blendPlane(out.pix, s, b, op.Mode)
			e.done(s, so)
			e.done(b, bo)
		}
	case gfx.FeColorMatrix:
		if arity(1) {
			in, owned := e.inView(p, 0, dst, space)
			var m [20]float64
			for i, v := range op.M {
				m[i] = float64(v)
			}
			matrixPlane(out.pix, in, &m)
			e.done(in, owned)
		}
	case gfx.FeComponentTransfer:
		if arity(1) {
			in, owned := e.inView(p, 0, dst, space)
			transferPlane(out.pix, in, &op)
			e.done(in, owned)
		}
	case gfx.FeGaussianBlur:
		if arity(1) {
			e.blur(p, out, space, float64(op.StdDevX), float64(op.StdDevY))
		}
	case gfx.FeDropShadow:
		if arity(1) {
			e.dropShadow(p, out, space, &op)
		}
	case gfx.FeMorphology:
		if arity(1) {
			e.morphology(p, out, space, &op)
		}
	case gfx.FeConvolveMatrix:
		if arity(1) {
			in, owned := e.inView(p, 0, dst, space)
			if !convolvePlane(out.pix, in, dst, &op) {
				copy(out.pix, in)
			}
			e.done(in, owned)
		}
	case gfx.FeDisplacementMap:
		if arity(2) {
			// The map is read in the primitive's space, the moved pixels
			// in their own.
			im := e.input(p.In[0])
			src := e.read(p.In[0], space)
			m, mo := e.inView(p, 1, dst, lin)
			displacePlane(out.pix, dst, src, im.rect, m, float64(op.Scale)*e.sx, float64(op.Scale)*e.sy, op.XChannel, op.YChannel)
			e.done(m, mo)
		}
	case gfx.FeLighting:
		if arity(1) {
			// Lighting reads only alpha, which no color space changes.
			im := e.input(p.In[0])
			in, owned := e.view(im.pix, im.rect, dst)
			e.lighting(out.pix, dst, in, &op, space)
			e.done(in, owned)
		}
	case gfx.FeTurbulence:
		if arity(0) {
			e.turbulence(out.pix, dst, out.cell, &op)
		}
	}
}

// renderGraphImage renders the list of a feImage, whose root space is the
// layer's local space, mapped by f into pix (rectangle rect of filter
// space, transparent).
func (r *Renderer) renderGraphImage(dl *gfx.DisplayList, f *gfx.Affine, pix []uint8, rect image.Rectangle) {
	b := &r.blit
	surf, stride, origin := b.pix, b.stride, b.origin
	list, root := r.dl, r.root
	r.save()
	b.pix, b.stride, b.origin = pix, 4*rect.Dx(), rect.Min
	b.clip, b.cm = rect, clipMask{}
	r.region, r.bound, r.surfBounds = rect, rect, rect
	r.skipping = false
	r.ctm = *f
	// As for a mask list: the barriers of a phased render, Options.From
	// and Snap name commands of the main list.
	r.dl, r.root = dl, *f
	ph, from, snapped := r.ph, r.from, r.snapped
	r.ph, r.from, r.snapped = nil, 0, true
	for i := range dl.Len() {
		r.visit(i, dl.At(i))
	}
	r.ph, r.from, r.snapped = ph, from, snapped
	r.dl, r.root = list, root
	r.restore()
	b.pix, b.stride, b.origin = surf, stride, origin
}

// blur writes p's input blurred with the local standard deviations sx, sy.
func (e *graphRun) blur(p *gfx.FilterPrim, out *fimg, space bool, sdx, sdy float64) {
	im := e.input(p.In[0])
	e.blurInto(out.pix, out.rect, e.read(p.In[0], space), im.rect, max(sdx, 0)*e.sx, max(sdy, 0)*e.sy)
}

// blurInto writes src (rectangle srect) blurred with the device standard
// deviations dx, dy over dst (rectangle rect).
func (e *graphRun) blurInto(dst []uint8, rect image.Rectangle, src []uint8, srect image.Rectangle, dx, dy float64) {
	r := e.r
	var kx, ky gaussKernel
	kx, r.gkw = graphKernel(dx, r.gkw[:0])
	ky, r.gkw = graphKernel(dy, r.gkw)
	// The plane: the pixels within the kernel's support of the output and
	// of the input (the others stay transparent through every pass).
	g := growXY(rect, kx.support(), ky.support()).Intersect(growXY(srect, kx.support(), ky.support()))
	if g.Empty() {
		return
	}
	buf := r.getBuf(4 * g.Dx() * g.Dy())
	copyPlane(buf, g, src, srect)
	r.blurS.blurPlaneOut(buf, 4*g.Dx(), g.Dx(), g.Dy(), 4, g.Min.X, g.Min.Y, rect.Sub(g.Min), &kx, &ky)
	copyPlane(dst, rect, buf, g)
	r.putBuf(buf)
}

// dropShadow is feDropShadow: the input over its alpha blurred, tinted and
// offset (filtra's steps).
func (e *graphRun) dropShadow(p *gfx.FilterPrim, out *fimg, space bool, op *gfx.FeDropShadow) {
	r := e.r
	im := e.input(p.In[0])
	src := e.read(p.In[0], space)
	dx, dy := roundAway(float64(op.DX)*e.sx), roundAway(float64(op.DY)*e.sy)
	srect := out.rect.Sub(image.Pt(dx, dy)).Intersect(e.region)
	shadow := r.getBuf(4 * srect.Dx() * srect.Dy())
	if !srect.Empty() {
		e.blurInto(shadow, srect, src, im.rect, max(float64(op.StdDevX), 0)*e.sx, max(float64(op.StdDevY), 0)*e.sy)
		c := op.Color.Clamp()
		rgb := [3]float64{float64(c.R), float64(c.G), float64(c.B)}
		if space {
			for i := range rgb {
				rgb[i] = srgbToLinear(rgb[i])
			}
		}
		m := [20]float64{
			0, 0, 0, 0, rgb[0],
			0, 0, 0, 0, rgb[1],
			0, 0, 0, 0, rgb[2],
			0, 0, 0, float64(c.A), 0,
		}
		matrixPlane(shadow, shadow, &m)
	}
	offsetPlane(out.pix, out.rect, shadow, srect, dx, dy)
	r.putBuf(shadow)
	in, owned := e.view(src, im.rect, out.rect)
	mergeOver(out.pix, in)
	e.done(in, owned)
}

// graphKernel returns the kernel of a blur of standard deviation s in a
// graph: Gaussian taps below graphTapSigma, whose shape is closer to the
// Gaussian than three boxes (filtra, the reference, decimates a true
// Gaussian), and newKernel's kernels above.
func graphKernel(s float64, w []int64) (gaussKernel, []int64) {
	if s >= sigmaMin && s < graphTapSigma {
		start := len(w)
		t := int(math.Ceil(float64(3 * s)))
		if w2, ok := appendTaps(w, s, 0, -t, t); ok {
			return gaussKernel{lo: -t, w: w2[start:], left: t, right: t}, w2
		}
	}
	return newKernel(s, 0, w)
}

// graphTapSigma is the standard deviation from which graph blurs use
// newKernel's box and downsampled kernels.
const graphTapSigma = 20
