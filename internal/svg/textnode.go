package svg

import (
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/text"
)

// The render tree of text: a glyph node holds the parts of a laid-out text
// element in paint order (per span: overline, underline, its glyphs, then
// line-through, as usvg's flatten), each with its own paints. Solid fills
// are glyph runs (real text for PDF, the rasterizers' glyph cache); strokes
// and gradient fills draw the glyph outlines as paths. Gradients with
// objectBoundingBox units take the box of the whole text element, as in
// usvg and Chromium.

// glyphNode is a laid-out text element.
type glyphNode struct {
	parts   []glyphPart
	bbox    gfx.Rect // the text's box (usvg's bounding_box), in its user space
	hasBBox bool
	deps    uint8 // root dependencies of every span's paints, laid out or not
}

// glyphPart is a decoration line (runs nil) or the glyphs of a span.
type glyphPart struct {
	runs     []placedRun
	path     gfx.Path // decorations; glyphs: the outlines, when a paint needs them
	fill     paintRes
	stroke   paintRes
	stroke0  gfx.StrokeStyle
	hidden   bool
	fromRoot uint8
	color    gfx.Color
	order    [3]uint8 // paint-order
}

// textNode converts a text element.
func (c *conv) textNode(e *element, st *style, vp viewport) (node, bool) {
	c.hasText = true
	anc := c.ancestry(e)
	d := c.describeText(e, st, anc[1:], vp)
	if d == nil || c.err != nil {
		return node{}, false // over the limits: not drawn
	}
	gl := &glyphNode{}
	// The dependencies come from the spans, so that they do not depend on
	// the fonts: a document's UsesCurrentColor is known at Parse.
	unit := gfx.Rect{X1: 1, Y1: 1}
	for _, sp := range d.spans {
		gl.deps |= c.styleDeps(sp.st, unit, vp)
		for _, ds := range [...]*decoStyle{sp.underline, sp.overline, sp.lineThrough} {
			if ds != nil {
				gl.deps |= c.styleDeps(ds.st, unit, vp)
			}
		}
	}
	if c.fonts != nil {
		pt := c.layoutText(d)
		if c.glyphs > maxTextGlyphs {
			return node{}, false
		}
		gl.bbox, gl.hasBBox = pt.bbox, pt.hasBBox
		box := pt.bbox
		for i := range pt.spans {
			c.addSpanParts(gl, &pt.spans[i], box, vp)
		}
		for i := range gl.parts {
			if !c.chargePart(&gl.parts[i]) {
				return node{}, false
			}
		}
	}
	return node{kind: kindGlyphs, gl: gl}, true
}

// chargePart charges a part to the document's budget: its path, or its
// glyphs at their size.
func (c *conv) chargePart(p *glyphPart) bool {
	if !p.path.IsEmpty() {
		return c.countPoints(p.path) && c.chargePath(p.path, &p.fill, &p.stroke, p.stroke0)
	}
	if p.fill.kind == paintNone {
		return c.err == nil
	}
	for _, r := range p.runs {
		var one float64
		c.under(r.m, func() { one = 0.15 * c.cover(r.size, r.size) })
		if !c.charge(cost{paint: (one + 0.0001) * float64(len(r.glyphs))}, 1, 1) {
			return false
		}
	}
	return c.err == nil
}

// styleDeps returns the root dependencies of the paints of st.
func (c *conv) styleDeps(st *style, bbox gfx.Rect, vp viewport) uint8 {
	f := c.paint(&st.fill, st.fillOpacity, bbox, nil, vp)
	s := c.paint(&st.stroke, st.strokeOpacity, bbox, nil, vp)
	return paintDeps(st.fromRoot, &f, &s)
}

// addSpanParts appends the parts of a laid-out span.
func (c *conv) addSpanParts(gl *glyphNode, ps *placedSpan, box gfx.Rect, vp viewport) {
	sp := ps.sp
	deco := func(p gfx.Path, ds *decoStyle) {
		if p.IsEmpty() || ds == nil {
			return
		}
		dp := c.part(ds.st, nil, p, box, !sp.visible, vp)
		dp.order = ds.order
		gl.parts = append(gl.parts, dp)
	}
	deco(ps.overline, sp.overline)
	deco(ps.underline, sp.underline)
	if len(ps.runs) > 0 {
		p := c.part(sp.st, ps.runs, gfx.Path{}, box, !sp.visible, vp)
		p.order = sp.order
		gl.parts = append(gl.parts, p)
	}
	deco(ps.lineThrough, sp.lineThrough)
}

// part builds a part with the paints of st.
func (c *conv) part(st *style, runs []placedRun, path gfx.Path, box gfx.Rect, hidden bool, vp viewport) glyphPart {
	p := glyphPart{runs: runs, path: path, hidden: hidden || st.hidden, fromRoot: st.fromRoot, color: st.color, order: defaultOrder}
	p.stroke0 = strokeStyle(st, vp)
	if runs != nil && (st.fill.kind == paintURL || (st.stroke.kind != paintNone && p.stroke0.Width > 0)) {
		p.path = outlines(runs)
	}
	var pathp *gfx.Path
	if !p.path.IsEmpty() {
		pathp = &p.path
	}
	p.fill = c.paint(&st.fill, st.fillOpacity, box, pathp, vp)
	p.stroke = c.paint(&st.stroke, st.strokeOpacity, box, pathp, vp)
	return p
}

// outlines returns the outlines of the glyphs of runs in user space.
func outlines(runs []placedRun) gfx.Path {
	var out gfx.Path
	for _, r := range runs {
		for _, g := range r.glyphs {
			o, ok := r.face.GlyphOutline(g.ID)
			if !ok {
				continue
			}
			m := r.m.Mul(gfx.Translate(g.X, g.Y)).Mul(gfx.Scale(r.size, r.size))
			appendPath(&out, o.Transform(m))
		}
	}
	return out
}

// appendPath appends the subpaths of src to dst.
func appendPath(dst *gfx.Path, src gfx.Path) {
	for el := range src.Elements() {
		switch el.Verb {
		case gfx.MoveTo:
			dst.MoveTo(el.Pts[0])
		case gfx.LineTo:
			dst.LineTo(el.Pts[0])
		case gfx.QuadTo:
			dst.QuadTo(el.Pts[0], el.Pts[1])
		case gfx.CubicTo:
			dst.CubicTo(el.Pts[0], el.Pts[1], el.Pts[2])
		case gfx.Close:
			dst.Close()
		}
	}
}

// textOutline lays out the text element e for a clip path: the outlines
// of its glyphs and decorations in its user space.
func (c *conv) textOutline(e *element, st *style) gfx.Path {
	if c.fonts == nil {
		c.hasText = true
		return gfx.Path{}
	}
	c.hasText = true
	d := c.describeText(e, st, c.ancestry(e)[1:], c.rootVP)
	if d == nil {
		return gfx.Path{}
	}
	pt := c.layoutText(d)
	var out gfx.Path
	for _, ps := range pt.spans {
		if !ps.sp.visible {
			continue
		}
		if ps.sp.overline != nil {
			appendPath(&out, ps.overline)
		}
		if ps.sp.underline != nil {
			appendPath(&out, ps.underline)
		}
		appendPath(&out, outlines(ps.runs))
		if ps.sp.lineThrough != nil {
			appendPath(&out, ps.lineThrough)
		}
	}
	return out
}

// glyphs draws a glyph node.
func (dr *drawer) glyphs(gl *glyphNode, opacity float32) {
	for i := range gl.parts {
		p := &gl.parts[i]
		if p.hidden {
			continue
		}
		fill := dr.effective(p.fromRoot, p.color, &p.fill, fromRootFill, dr.opts.Root.Fill)
		stroke := dr.effective(p.fromRoot, p.color, &p.stroke, fromRootStroke, dr.opts.Root.Stroke)
		st := p.stroke0
		if p.fromRoot&fromRootStrokeWidth != 0 && dr.opts.Root.HasStrokeWidth {
			st.Width = dr.opts.Root.StrokeWidth
		}
		if !(st.Width > 0) {
			stroke = shapePaint{}
		}
		if fill.kind == paintNone && stroke.kind == paintNone {
			continue
		}
		if p.runs != nil && fill.kind == paintColor && stroke.kind == paintNone {
			// A stroked glyph fills its outline too: glyph runs may be
			// snapped to the device grid, and the stroke must sit on the
			// fill.
			dr.glyphRuns(p.runs, fill.color.MulAlpha(opacity), false)
			continue
		}
		path := p.path
		if path.IsEmpty() && p.runs != nil {
			path = outlines(p.runs)
		}
		if path.IsEmpty() {
			continue
		}
		sh := shape{path: path, bbox: gl.bbox, rule: gfx.NonZero, order: p.order}
		if fill.kind == paintURL && fill.grad != nil && fill.grad.hasSpace {
			g := *fill.grad
			if inv, ok := g.space.Invert(); ok {
				g.fillPath = path.Transform(inv)
			}
			fill.grad = &g
		}
		dr.shape(&sh, fill, stroke, st, opacity)
		dr.glyphRuns(p.runs, gfx.Transparent, true) // the characters, for PDFs
	}
}

// glyphRuns draws runs with a solid color; textOnly when their outlines
// are drawn and they give the text.
func (dr *drawer) glyphRuns(runs []placedRun, col gfx.Color, textOnly bool) {
	b := dr.b
	for _, r := range runs {
		identity := r.m == gfx.Identity
		if !identity {
			b.PushTransform(r.m)
		}
		b.DrawGlyphRun(gfx.DrawGlyphRun{Font: r.face, Size: r.size, Glyphs: r.glyphs, Paint: col, Text: r.text, TextOnly: textOnly})
		if !identity {
			b.PopTransform()
		}
	}
}

var _ gfx.Font = (*text.Face)(nil)
