package svg

import (
	"math"

	"github.com/kuronosu/tela/internal/gfx"
)

// The budget of a document. An SVG is untrusted input, and a few hundred
// bytes of nested use elements, markers or images can ask for any amount
// of work, so the conversion counts what drawing the document will take
// and stops when it is absurd. The counts are of what is drawn, not of
// the source: the content of a marker counts once per instance, an SVG
// image what its own document costs at each use, a mask once per element
// it masks.
//
// Painting and filtering are estimated in pages: 1 is a translucent solid
// fill of the whole document, about 3.5 ms for a million pixels on two
// cores. The factors were measured there too: a document at maxPaint takes
// some 4 s to render at that size, and one at maxFilter 7 s. Of 23,000 SVG
// files of a Linux desktop (icons, web and editor assets) the most
// expensive takes 260 pages of paint and 1100 of filters. A document beyond
// the limits is ErrTooComplex, except for filters, which normal exports
// stack (a shadow per layer): the elements whose filters do not fit any
// more are drawn without them. How often a path crosses itself is not
// estimated: the rasterizer bounds that work.
const (
	// maxPaint is in pages: 1000 full-page fills or 500 gradients, or 2
	// million points of strokes.
	maxPaint = 1000
	// maxFilter is in pages: about 40 drop shadows as Figma writes them (8
	// primitives) over the whole document, or 4000 over a hundredth of it
	// each.
	maxFilter = 2000
	// maxWork bounds the conversion itself, also of what ends up drawing
	// nothing and of the documents nested in SVG images: in bytes of
	// source, with elemWork for an element converted and charWork for a
	// character laid out; under a second.
	maxWork  = 1 << 28
	elemWork = 512
	charWork = 256
	// maxLayers bounds the groups with opacity, masks, blend modes and
	// filters nested in each other, which all keep their pixels at once.
	maxLayers = 64
	// maxGraphPrims is the primitives of one filter.
	maxGraphPrims = 1024
)

// cost is what drawing something takes.
type cost struct {
	nodes         int
	paint, filter float64 // pages
}

func (c cost) minus(o cost) cost {
	return cost{c.nodes - o.nodes, c.paint - o.paint, c.filter - o.filter}
}

// charge adds n times what k takes, drawn at paintScale times its size.
func (c *conv) charge(k cost, n int, paintScale float64) bool {
	f := float64(n)
	c.spent.nodes += int(min(float64(k.nodes)*f, maxNodes+1))
	c.spent.paint += k.paint * f * paintScale
	c.spent.filter += k.filter * f * paintScale
	if !(c.spent.nodes <= maxNodes && c.spent.paint <= maxPaint && c.spent.filter <= maxFilter) {
		c.err = ErrTooComplex
	}
	return c.err == nil
}

// addWork charges n bytes of work.
func (c *conv) addWork(n int) bool {
	if c.work == nil {
		c.work = new(int)
	}
	if *c.work += n; *c.work > maxWork {
		c.err = ErrTooComplex
	}
	return c.err == nil
}

// cover returns the pages that a rectangle of w by h in the current space
// covers: at most the whole document, or the tile of a pattern.
func (c *conv) cover(w, h float32) float64 { return c.pages(w, h, max(c.tilePages, 1)) }

// pages returns the area of a rectangle of w by h in the current space, in
// pages, at most most.
func (c *conv) pages(w, h float32, most float64) float64 {
	page := c.page
	if !(page > 0) {
		page = 1
	}
	a := float64(w) * float64(h) * math.Abs(float64(c.m[0])*float64(c.m[3])-float64(c.m[1])*float64(c.m[2])) / page
	if !(a < most) {
		return most
	}
	return max(a, 0)
}

// pageScale returns the pages that a unit of length of the current space
// is long.
func (c *conv) pageScale() float64 {
	page := c.page
	if !(page > 0) {
		page = 1
	}
	m := c.m
	return math.Hypot(math.Hypot(float64(m[0]), float64(m[1])), math.Hypot(float64(m[2]), float64(m[3]))) / math.Sqrt(page)
}

// under runs f with the current space inside t.
func (c *conv) under(t gfx.Affine, f func()) {
	saved := c.m
	c.m = c.m.Mul(t)
	f()
	c.m = saved
}

// paintUnits is how much a full-page fill with p takes.
func paintUnits(p *paintRes) float64 {
	switch {
	case p.kind == paintNone || p.kind == paintURL && p.grad == nil && p.pat == nil:
		return 0
	case p.pat != nil:
		return 4
	case p.grad != nil:
		return 2
	}
	return 1
}

// chargePath charges the fill and the stroke of a path: the area they
// cover, the length of their edges and their points.
func (c *conv) chargePath(path gfx.Path, fill, stroke *paintRes, s gfx.StrokeStyle) bool {
	fu, su := paintUnits(fill), paintUnits(stroke)
	if !(s.Width > 0) {
		su = 0
	}
	if fu == 0 && su == 0 {
		return c.err == nil
	}
	pts := path.Points()
	var length, edges float64 // in user units; in pages, what is outside the document cut
	scale := c.pageScale()
	for i := 1; i < len(pts); i++ {
		l := math.Hypot(float64(pts[i].X)-float64(pts[i-1].X), float64(pts[i].Y)-float64(pts[i-1].Y))
		length += l
		edges += min(l*scale, 2)
	}
	n := float64(len(pts))
	var k cost
	if fu > 0 {
		b := path.ControlBounds()
		k.paint += fu*c.cover(b.Width(), b.Height()) + 0.005*edges + 0.0002*n
	}
	if su > 0 {
		if period := sumOf(s.Dashes); period > 0 {
			// A dash is a piece of two lines and two caps; gfx ignores
			// the dashes of a path with more than 65,536.
			if d := length / period * float64(len(s.Dashes)); d <= 1<<16 {
				n += 2 * d
			}
		}
		w := float64(s.Width)
		k.paint += su*c.cover(float32(min(length+w, math.MaxFloat32)), s.Width) + 0.02*edges + 0.0005*n
	}
	return c.charge(k, 1, 1)
}

func sumOf(v []float32) float64 {
	var s float64
	for _, x := range v {
		s += float64(x)
	}
	return s
}

// graphPages estimates a filter graph, in pages: the work of its
// primitives over its region. A rasterizer cuts the region to the
// neighborhood of what it draws and lowers the resolution of the most
// expensive graphs (raster's graphCut and graphWork), hence the bounds.
func (c *conv) graphPages(g *gfx.FilterGraph) float64 {
	var u, fixed float64
	for i := range g.Prims {
		p := &g.Prims[i]
		values := len(p.In)
		k := 5.0
		switch op := p.Op.(type) {
		case gfx.FeFlood, gfx.FeOffset, gfx.FeTile, gfx.FeImage:
			k = 2
		case gfx.FeMerge:
			k = 2 + float64(len(p.In))
		case gfx.FeDisplacementMap:
			k = 6
		case gfx.FeMorphology:
			k = 12
		case gfx.FeGaussianBlur:
			k = 18
		case gfx.FeDropShadow, gfx.FeLighting:
			k = 25
		case gfx.FeTurbulence:
			k = 5.5 * float64(min(max(op.Octaves, 1), 24))
		case gfx.FeConvolveMatrix:
			k = 10 + 2*float64(len(op.Kernel))
			values += len(op.Kernel)
		case gfx.FeComponentTransfer:
			for _, f := range op.Funcs {
				values += len(f.Values)
			}
		}
		u += k
		fixed += 0.01 + float64(values)/8192 // the planes of a small graph, and the memory of its lists
	}
	return min(u*c.pages(g.Region.Width(), g.Region.Height(), 25), 600) + fixed
}

// chargeLayer charges the layer of n for its opacity, blend mode, mask or
// filter, and checks how deep it nests them.
func (c *conv) chargeLayer(n *node, bbox gfx.Rect) bool {
	n.layers = 0
	deeper := func(k int) { n.layers = max(n.layers, int32(min(k, maxLayers+1))) }
	for i := range n.children {
		deeper(int(n.children[i].layers))
	}
	if sh := n.sh; sh != nil {
		if sh.markers != nil {
			deeper(int(sh.markers.layers))
		}
		deeper(max(patLayers(&sh.fill), patLayers(&sh.stroke)))
	}
	if n.gl != nil {
		for i := range n.gl.parts {
			p := &n.gl.parts[i]
			deeper(max(patLayers(&p.fill), patLayers(&p.stroke)))
		}
	}
	if n.img != nil {
		deeper(n.img.layers)
	}
	var u float64
	own := 0
	if n.opacity < 1 || n.blend != gfx.SrcOver || n.isolate || len(n.filters) > 0 {
		own, u = 1, 1.5
	}
	for cl := n.clip; cl != nil; cl = cl.parent {
		if !cl.isPath {
			own, u = own+1, u+1.5
		}
	}
	if len(n.filters) > 0 {
		own += 3 // a graph holds several planes
		deeper(n.filterLayers)
	}
	for m := n.mask; m != nil; m = m.outer {
		own, u = own+1, u+2
		deeper(int(m.content.layers))
		if len(m.content.filters) > 0 { // linearRGBGraph
			own, u = own+3, u+5
		}
	}
	if own > 0 {
		if n.layers += int32(own); n.layers > maxLayers {
			c.err = ErrTooComplex
			return false
		}
		return c.charge(cost{paint: u * c.cover(bbox.Width(), bbox.Height())}, 1, 1)
	}
	return c.err == nil
}

func patLayers(p *paintRes) int {
	if p.pat == nil {
		return 0
	}
	return int(p.pat.content.layers) + 1
}
