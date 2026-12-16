package svg

import "github.com/kuronosu/tela/internal/gfx"

// Context paints (SVG 2, section 13.3: context-fill and context-stroke,
// as usvg resolves them).
//
// The context element is the shape whose markers are being drawn, or the
// nearest use element. Its fill and stroke are kept (ctxPaints) while its
// marker content or use instance is converted; a context paint there is
// resolved from them with the opacity of the element that uses it, and
// objectBoundingBox units take the context element's box (for a use, the
// box of its instance, which is converted again when a paint needs it).
// A gradient or pattern so resolved lives in the context element's user
// space: the node that starts that space is a context root, and the
// drawer maps such paints from it into the space of the shape it paints
// (contextPaint). Outside any context element, a context paint is none.

// ctxPaints is the fill and stroke of a context element.
type ctxPaints struct {
	fill, stroke paintDecl // never context paints; currentColor became a color
	bbox         gfx.Rect
	hasBBox      bool
	// A use's box is known after its instance is converted: pending until
	// then, and wantBBox records that a paint needed it.
	pending, wantBBox bool
}

// ctxDecl resolves a declared paint for a context element of computed
// color col: currentColor becomes the color and a context paint takes
// the enclosing context's.
func (c *conv) ctxDecl(d paintDecl, col gfx.Color, cut bool) paintDecl {
	if cut {
		return paintDecl{kind: paintNone}
	}
	switch d.kind {
	case paintCurrent:
		return paintDecl{kind: paintColor, color: col}
	case paintContextFill, paintContextStroke:
		c.ctxReads++
		if c.ctx == nil {
			return paintDecl{kind: paintNone}
		}
		if d.kind == paintContextFill {
			return c.ctx.fill
		}
		return c.ctx.stroke
	}
	return d
}

// shapeContext returns the context of the markers of a shape.
func (c *conv) shapeContext(st *style, sh *shape, cut uint8) *ctxPaints {
	return &ctxPaints{
		fill:    c.ctxDecl(st.fill, st.color, cut&cutFill != 0),
		stroke:  c.ctxDecl(st.stroke, st.color, cut&cutStroke != 0),
		bbox:    sh.bbox,
		hasBBox: true,
	}
}

// contextPaint resolves context-fill or context-stroke.
func (c *conv) contextPaint(kind paintKind, alpha float32, vp viewport) paintRes {
	c.ctxReads++
	if c.ctx == nil {
		return paintRes{kind: paintNone, alpha: alpha}
	}
	d := c.ctx.fill
	if kind == paintContextStroke {
		d = c.ctx.stroke
	}
	if d.kind == paintURL && c.ctx.pending {
		c.ctx.wantBBox = true
		return paintRes{kind: paintNone, alpha: alpha}
	}
	bbox := c.ctx.bbox
	if !c.ctx.hasBBox {
		bbox = gfx.Rect{}
	}
	saved := c.ctx
	c.ctx = nil // the declaration holds no context paint
	r := c.paint(&d, alpha, bbox, nil, vp)
	c.ctx = saved
	r.inCtx = r.grad != nil || r.pat != nil
	return r
}

// inContext maps a gradient or pattern paint p of the context element's
// user space into the current space, which rel maps into that space; ok
// is false when rel is singular.
func inContext(p shapePaint, rel gfx.Affine, path *gfx.Path) (shapePaint, bool) {
	inv, ok := rel.Invert()
	if !ok {
		return shapePaint{}, false
	}
	if p.pat != nil {
		q := *p.pat
		q.t = inv.Mul(q.t)
		p.pat = &q
		return p, true
	}
	g := *p.grad
	space := inv
	if g.hasSpace {
		space = inv.Mul(g.space)
	}
	si, ok := space.Invert()
	if !ok {
		return shapePaint{}, false
	}
	g.space, g.hasSpace = space, true
	g.fillPath = path.Transform(si)
	p.grad = &g
	return p, true
}
