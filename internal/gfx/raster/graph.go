package raster

import (
	"image"
	"math"

	"github.com/kuronosu/tela/internal/gfx"
)

// Filter graphs (gfx.FilterGraph, SVG filter elements; ADR-322).
//
// A layer whose filters are graphs is rendered in filter space: the local
// space of the PushLayer scaled to device pixels, without the rotation and
// skew of the current transform (resvg's and Chromium's choice: the
// primitives are defined on axis-aligned pixel grids). Under a transform
// that is a positive scale and a translation, filter space is device
// space. Otherwise the layer's content is rendered into a surface in
// filter space, the graphs run there, and the result is drawn back into
// device space with the rest of the transform, sampled bilinearly
// (resample), before the mask, the opacity and the blend apply as for any
// layer.
//
// The surface covers the union of the graphs' regions in filter space,
// whatever the region being rendered: any pixel of a filter region can
// move to any other (feOffset, feTile, feDisplacementMap), so a graph is
// always evaluated whole, which keeps the pixels of a region those of a
// full render. The regions are first cut to the area around the clips
// (graphCut), then the resolution is lowered, the same way along both
// axes, when the surface, the memory of the planes a graph keeps at once
// or its work would exceed graphPixels, graphMemory or graphWork: hostile
// regions, kernels and octave counts cost bounded memory and time.

const (
	// graphPixels bounds the pixels of a graph surface (a 4K frame).
	graphPixels = 1 << 23
	// graphMemory bounds the bytes of the planes a graph holds at once.
	graphMemory = 1 << 28
	// graphWork bounds the work of a graph, in pixel operations
	// (graphCost).
	graphWork = 1 << 29
	// graphCutMargin is how far beyond the clips, in multiples of their
	// size, a filter region is kept (resvg keeps twice the canvas on
	// every side).
	graphCutMargin = 2
	// maxOctaves caps feTurbulence's octaves: later ones change the result
	// by less than 2^-24 (filtra).
	maxOctaves = 24
	// maxKernel caps the weights of a feConvolveMatrix kernel; a larger
	// one makes the primitive a copy of its input.
	maxKernel = 1 << 12
)

// graphLayer is a graph layer being rendered (Renderer.gls).
type graphLayer struct {
	graphs []*gfx.FilterGraph
	f      gfx.Affine // local -> filter space: a positive scale and a translation
	fdev   gfx.Affine // device -> filter space (remap)
	remap  bool       // filter space is not device space
	root   gfx.Affine // the Renderer's root before the layer
	surf   image.Rectangle
}

// isGraphLayer reports whether the filters of a layer are graphs (the
// Builder keeps graphs alone).
func isGraphLayer(fs []gfx.Filter) bool {
	_, ok := fs[0].(*gfx.FilterGraph)
	return ok
}

// hasGraphLayer reports whether a layer of dl that shows in the region clip
// of a render at scale s has filter graphs, or the list of its mask has
// (gfx.DisplayList.HasGraphs). Every band of a parallel render would
// evaluate such a layer whole (its pixels do not depend on the band), so
// Render draws the list on one goroutine, whose pool splits the blurs and
// the per-pixel primitives instead: the graph is evaluated once per render.
// One the region does not reach is evaluated by no band: a filtered icon
// elsewhere in a window does not take a list off its bands.
func hasGraphLayer(dl *gfx.DisplayList, s float32, clip image.Rectangle) bool {
	found := false
	if dl.HasGraphs() {
		dl.Visit(rootClip(gfx.Scale(s, s), clip), func(_ int, c gfx.Command) {
			if l, ok := c.(gfx.PushLayer); ok && !found {
				_, found = gfx.GraphBounds(l.Filters)
				found = found || l.Mask.List != nil && l.Mask.List.HasGraphs()
			}
		})
	}
	return found
}

// coveredPixels returns the pixels of filter space that a local rectangle
// covers under f (a positive scale and a translation), or an empty
// rectangle.
func coveredPixels(f *gfx.Affine, r gfx.Rect) image.Rectangle {
	if !(r.X1 > r.X0 && r.Y1 > r.Y0) {
		return image.Rectangle{}
	}
	x0, y0 := apply(f, gfx.Pt(r.X0, r.Y0))
	x1, y1 := apply(f, gfx.Pt(r.X1, r.Y1))
	lim := float64(coordLimit)
	if !(x0 < x1 && y0 < y1) || x1 < -lim || y1 < -lim || x0 > lim || y0 > lim {
		return image.Rectangle{}
	}
	return image.Rect(int(math.Floor(max(x0, -lim))), int(math.Floor(max(y0, -lim))),
		int(math.Ceil(min(x1, lim))), int(math.Ceil(min(y1, lim))))
}

// graphRegions returns the union of the graphs' regions in filter space.
func graphRegions(gs []*gfx.FilterGraph, f *gfx.Affine) image.Rectangle {
	var u image.Rectangle
	for _, g := range gs {
		u = u.Union(coveredPixels(f, g.Region))
	}
	return u
}

// graphCost returns an upper bound of the work of the graphs per pixel of
// their surface, the most planes they hold at once, and their largest blur
// standard deviation in local units along x and y.
func graphCost(gs []*gfx.FilterGraph) (work, planes int, sdx, sdy float64) {
	planes = 3
	for _, g := range gs {
		live := 0
		last := make([]int, len(g.Prims))
		for k := range g.Prims {
			for _, in := range g.Prims[k].In {
				if in >= 0 {
					last[in] = k
				}
			}
		}
		for k := range g.Prims {
			p := &g.Prims[k]
			c := 2
			switch op := p.Op.(type) {
			case gfx.FeTurbulence:
				c = 8 * min(max(op.Octaves, 1), maxOctaves)
			case gfx.FeConvolveMatrix:
				c = 2 + 2*min(min(max(op.OrderX, 0), maxKernel)*min(max(op.OrderY, 0), maxKernel), maxKernel)
			case gfx.FeGaussianBlur:
				c = 16
				sdx, sdy = max(sdx, float64(op.StdDevX)), max(sdy, float64(op.StdDevY))
			case gfx.FeDropShadow:
				c = 16
				sdx, sdy = max(sdx, float64(op.StdDevX)), max(sdy, float64(op.StdDevY))
			case gfx.FeLighting, gfx.FeMorphology:
				c = 16
			case gfx.FeMerge:
				c = 2 + len(p.In)
			}
			work += c + 2*len(p.In) // conversions and views of the inputs
			live++
			for _, in := range p.In {
				if in >= 0 && last[in] == k {
					live--
				}
			}
			planes = max(planes, live+4)
		}
	}
	return work + 2, planes, sdx, sdy
}

// pushGraphLayer starts a layer whose filters are graphs; see the comment
// at the top of this file. The state has been saved; op is the layer's
// 8-bit opacity.
func (r *Renderer) pushGraphLayer(i int, c gfx.PushLayer, op uint8) {
	b := &r.blit
	bbDev := r.devBounds(r.dl.BoundsAt(i))
	comp := b.clip.Intersect(bbDev) // the pixels the layer composites onto
	if comp.Empty() {
		r.narrow(image.Rectangle{})
		return
	}
	// The cut: the clips around the layer, within the destination (resvg
	// cuts filter regions to its canvas, grown by twice its size), or
	// inside a layer of filter graphs within its surface: r.bound and the
	// current transform are then in its filter space, which a rotation or
	// a lowered resolution makes other than device space.
	lim := r.bound
	if base := r.filterBase(); !base.Empty() {
		lim = lim.Intersect(base)
	}
	gl, surf := r.graphSpace(c.Filters, lim)
	if surf.Empty() {
		r.narrow(image.Rectangle{})
		return
	}
	mask := r.renderMask(c.Mask, comp)
	st := &r.stack[len(r.stack)-1] // after the mask: rendering it may grow the stack
	buf := r.getBuf(4 * surf.Dx() * surf.Dy())
	st.layer, st.pix, st.stride, st.origin, st.surf, st.opacity = true, b.pix, b.stride, b.origin, buf, op
	st.comp, st.surfRect, st.blend, st.mask = comp, surf, c.Blend, mask
	gl.surf = surf
	r.gls = append(r.gls, gl)
	st.graph = len(r.gls)
	b.pix, b.stride, b.origin, b.cm = buf, 4*surf.Dx(), surf.Min, clipMask{}
	b.clip, r.region, r.bound, r.surfBounds = surf, surf, surf, surf
	if gl.remap {
		r.ctm = gl.f
		r.root = gl.fdev.Mul(r.root)
	}
}

// graphSpace returns the filter space of a graph layer under the current
// transform and its surface: the graphs' regions within lim (device
// pixels, or inside a layer of filter graphs the pixels of its filter
// space; region independent) grown by graphCutMargin times its size.
func (r *Renderer) graphSpace(fs []gfx.Filter, lim image.Rectangle) (gl graphLayer, surf image.Rectangle) {
	gs := make([]*gfx.FilterGraph, len(fs))
	for k, f := range fs {
		gs[k] = f.(*gfx.FilterGraph)
	}
	gl.graphs, gl.root = gs, r.root
	m := r.ctm
	a, b, c, d := float64(m[0]), float64(m[1]), float64(m[2]), float64(m[3])
	// The squares of float32 values are exact in float64.
	sx, sy := math.Sqrt(a*a+b*b), math.Sqrt(c*c+d*d)
	if !(sx > 0 && sy > 0) {
		return gl, image.Rectangle{}
	}
	gl.f = m
	if !(m[1] == 0 && m[2] == 0 && m[0] > 0 && m[3] > 0) {
		// m = R·S with S a scale by (sx, sy) and R the rest, whose
		// columns are m's normalized: filter space is R⁻¹·m.
		rest := gfx.Affine{float32(a / sx), float32(b / sx), float32(c / sy), float32(d / sy), 0, 0}
		inv, ok := rest.Invert()
		if !ok {
			return gl, image.Rectangle{}
		}
		f := inv.Mul(m)
		gl.f = gfx.Affine{float32(sx), 0, 0, float32(sy), f[4], f[5]}
		gl.remap = true
	}
	scale := 1.0
	var cut image.Rectangle
	for try := 0; try < 8; try++ {
		f := gl.f
		if scale != 1 {
			f = gfx.Scale(float32(scale), float32(scale)).Mul(gl.f)
		}
		fdev := gfx.Identity
		if gl.remap || scale != 1 {
			inv, ok := m.Invert()
			if !ok {
				return gl, image.Rectangle{}
			}
			fdev = f.Mul(inv)
		}
		surf = graphRegions(gs, &f)
		cut = lim
		if gl.remap || scale != 1 {
			cut = affineBounds(&fdev, gfx.Rect{X0: float32(lim.Min.X), Y0: float32(lim.Min.Y), X1: float32(lim.Max.X), Y1: float32(lim.Max.Y)})
		}
		surf = surf.Intersect(growXY(cut, graphCutMargin*cut.Dx(), graphCutMargin*cut.Dy()))
		if surf.Empty() {
			return gl, surf
		}
		// The resolution policy: device resolution, lowered so that the
		// surface, the planes held at once and the work fit their limits.
		px := float64(surf.Dx()) * float64(surf.Dy())
		work, planes, sdx, sdy := graphCost(gs)
		k := min(graphPixels/px, graphMemory/(4*float64(planes)*px), graphWork/(float64(work)*px))
		// A blur beyond maxSigma device pixels runs at a resolution where
		// it is maxSigma: it is smooth, and its planes stay bounded.
		if sd := max(sdx*float64(f[0]), sdy*float64(f[3])); sd > maxSigma {
			k = min(k, (maxSigma/sd)*(maxSigma/sd))
		}
		if k >= 1 {
			gl.f, gl.fdev = f, fdev
			gl.remap = gl.remap || scale != 1
			return gl, surf
		}
		// k scales the area; a little less, for the rounding of the
		// surface's edges.
		scale *= 0.95 * math.Sqrt(k)
	}
	return gl, image.Rectangle{}
}

// endGraphLayer runs the graphs of the layer whose state st is being
// restored, on its surface, and leaves in st the pixels to composite over
// st.comp: the surface, or the result drawn back into device space.
func (r *Renderer) endGraphLayer(st *savedState) {
	// A copy: an feImage list can open graph layers, which grow r.gls.
	gl := r.gls[st.graph-1]
	for _, g := range gl.graphs {
		r.runGraph(g, &gl, st.surf, st.surfRect)
	}
	if gl.remap {
		comp := st.comp
		dev := r.getBuf(4 * comp.Dx() * comp.Dy())
		resample(dev, comp, st.surf, st.surfRect, &gl.fdev)
		r.putBuf(st.surf)
		st.surf, st.surfRect = dev, comp
		r.root = gl.root
	} else if !st.comp.In(st.surfRect) {
		// The composited pixels outside the filter regions are
		// transparent.
		dev := r.getBuf(4 * st.comp.Dx() * st.comp.Dy())
		copyPlane(dev, st.comp, st.surf, st.surfRect)
		r.putBuf(st.surf)
		st.surf, st.surfRect = dev, st.comp
	}
	r.gls[st.graph-1] = graphLayer{}
	r.gls = r.gls[:st.graph-1]
	st.graph = 0
}

// resample draws the premultiplied picture src (filter space, pixels srect)
// into dst (device pixels drect, transparent), each device pixel center
// mapped by fdev and sampled bilinearly, with transparent pixels around the
// picture. The weights are 16-bit fixed point, so the result is the same on
// every architecture.
func resample(dst []uint8, drect image.Rectangle, src []uint8, srect image.Rectangle, fdev *gfx.Affine) {
	w, sw, sh := drect.Dx(), srect.Dx(), srect.Dy()
	at := func(x, y int) (p [4]uint64) {
		if x < 0 || y < 0 || x >= sw || y >= sh {
			return
		}
		o := 4 * (y*sw + x)
		return [4]uint64{uint64(src[o]), uint64(src[o+1]), uint64(src[o+2]), uint64(src[o+3])}
	}
	for y := drect.Min.Y; y < drect.Max.Y; y++ {
		row := dst[4*(y-drect.Min.Y)*w:]
		for x := drect.Min.X; x < drect.Max.X; x++ {
			fx, fy := apply(fdev, gfx.Pt(float32(x)+0.5, float32(y)+0.5))
			fx -= float64(srect.Min.X) + 0.5
			fy -= float64(srect.Min.Y) + 0.5
			if !(fx > -1 && fy > -1 && fx < float64(sw) && fy < float64(sh)) {
				continue
			}
			x0, y0 := math.Floor(fx), math.Floor(fy)
			wx := uint64(math.Floor(float64((fx-x0)*65536) + 0.5))
			wy := uint64(math.Floor(float64((fy-y0)*65536) + 0.5))
			ix, iy := int(x0), int(y0)
			p00, p10, p01, p11 := at(ix, iy), at(ix+1, iy), at(ix, iy+1), at(ix+1, iy+1)
			o := row[4*(x-drect.Min.X) : 4*(x-drect.Min.X)+4 : 4*(x-drect.Min.X)+4]
			for ch := range 4 {
				top := p00[ch]*(65536-wx) + p10[ch]*wx
				bot := p01[ch]*(65536-wx) + p11[ch]*wx
				v := (top*(65536-wy) + bot*wy + 1<<31) >> 32
				o[ch] = uint8(v)
			}
		}
	}
}
