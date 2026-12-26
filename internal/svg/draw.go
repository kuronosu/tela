package svg

import (
	"math"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/text"
)

// PaintKind is the kind of a root paint override (Root.Fill, Root.Stroke).
type PaintKind uint8

const (
	// PaintUnset leaves the document's own paint. It is the zero value.
	PaintUnset PaintKind = iota
	// PaintNone paints nothing (fill-none, stroke-none).
	PaintNone
	// PaintColor paints Paint.Color (fill-red-500).
	PaintColor
	// PaintCurrentColor paints the element's currentColor (fill-current).
	PaintCurrentColor
)

// Paint is a root paint override.
type Paint struct {
	Kind  PaintKind
	Color gfx.Color
}

// Root holds declarations for the root svg element that come from author
// CSS on it (in Tela, classes on the element that shows the document):
// they beat the root's presentation attributes and style attribute, and
// are inherited by every element that does not set the property itself,
// as CSS would do. Zero values leave the document unchanged.
type Root struct {
	Fill, Stroke Paint
	// StrokeWidth, when HasStrokeWidth, is the stroke width in user units
	// (stroke-[1.5]).
	StrokeWidth    float32
	HasStrokeWidth bool
	// Color, when HasColor, is the root's color property, which
	// currentColor takes (text-red-500 on the element).
	Color    gfx.Color
	HasColor bool
}

// Options are the per-draw inputs of a document. Changing them does not
// need a new Parse. Options is comparable, so it can key a cache of
// recorded lists (Doc.Record).
type Options struct {
	// CurrentColor is the color the root inherits from its context (the
	// CSS color of the element that shows the document): currentColor
	// unless the root sets color itself or Root.HasColor is set. The zero
	// value is transparent: pass the context's color.
	CurrentColor gfx.Color
	// Root overrides inherited properties on the root element.
	Root Root
	// Fonts lays out the document's text (text, tspan, textPath, tref).
	// Without fonts, text is not drawn; documents without text ignore it.
	Fonts *text.Collection
	// FontsGen changes when the same styles may resolve to other fonts in
	// Fonts (fonts added, the desktop's families changed): the text is
	// laid out again.
	FontsGen uint64
}

// drawer emits a render tree into a Builder.
type drawer struct {
	b    *gfx.Builder
	opts *Options
	rc   gfx.Color // the root's color: currentColor where it is inherited
	// defaultRC is the root color the mask lists were recorded with.
	defaultRC gfx.Color
	// rel maps the current space into the user space of the nearest
	// context element (context.go).
	rel gfx.Affine
	// tiles are the tiles recorded with opts (patPaint).
	tiles map[*patRes]*gfx.Tile
}

// record draws n into a new list, with the root color rc. defaultRC is
// the root color the precomputed mask lists were recorded with.
func record(n *node, opts *Options, rc, defaultRC gfx.Color) *gfx.DisplayList {
	b := gfx.NewBuilder()
	dr := drawer{b: b, opts: opts, rc: rc, defaultRC: defaultRC, rel: gfx.Identity}
	dr.node(n)
	return b.Finish()
}

// listOptions returns the options that the lists of a conversion (masks,
// patterns, filters) are recorded with: an SVG image in them has its text.
func (c *conv) listOptions() *Options { return &Options{Fonts: c.fonts, FontsGen: c.fontsGen} }

// shapePaint is a paint after the overrides, ready to draw.
type shapePaint struct {
	kind  paintKind // paintNone, paintColor (color) or paintURL (grad or pat)
	color gfx.Color
	grad  *gradRes
	pat   *patRes
	inCtx bool // grad or pat is in the context element's space
}

// effective returns the paint p of a shape whose style has the
// root-dependency bits fromRoot and the color color, after the root
// override ov.
func (dr *drawer) effective(fromRoot uint8, color gfx.Color, p *paintRes, rootBit uint8, ov Paint) shapePaint {
	kind, col := p.kind, p.color
	if fromRoot&rootBit != 0 && ov.Kind != PaintUnset {
		switch ov.Kind {
		case PaintNone:
			kind = paintNone
		case PaintColor:
			kind, col = paintColor, ov.Color
		default:
			kind = paintCurrent
		}
	}
	switch kind {
	case paintColor:
		col.A *= p.alpha
		if !(col.A > 0) {
			return shapePaint{}
		}
		return shapePaint{kind: paintColor, color: col}
	case paintCurrent:
		col = color
		if fromRoot&fromRootColor != 0 {
			col = dr.rc
		}
		col.A *= p.alpha
		if !(col.A > 0) {
			return shapePaint{}
		}
		return shapePaint{kind: paintColor, color: col}
	case paintURL:
		if p.grad != nil || p.pat != nil {
			return shapePaint{kind: paintURL, grad: p.grad, pat: p.pat, inCtx: p.inCtx}
		}
	}
	return shapePaint{}
}

// paints returns the paints and the stroke style of a shape or a part of a
// text after the root overrides.
func (dr *drawer) paints(fromRoot uint8, color gfx.Color, f, s *paintRes, st gfx.StrokeStyle) (fill, stroke shapePaint, _ gfx.StrokeStyle) {
	r := &dr.opts.Root
	fill = dr.effective(fromRoot, color, f, fromRootFill, r.Fill)
	if fromRoot&fromRootStrokeWidth != 0 && r.HasStrokeWidth {
		st.Width = r.StrokeWidth
	}
	if st.Width > 0 {
		stroke = dr.effective(fromRoot, color, s, fromRootStroke, r.Stroke)
	}
	return fill, stroke, st
}

// changes reports whether the Options change content with the root
// dependencies deps from what was recorded with the default ones.
func (dr *drawer) changes(deps uint8) bool {
	r := &dr.opts.Root
	return (deps&fromRootFill != 0 && r.Fill.Kind != PaintUnset) ||
		(deps&fromRootStroke != 0 && r.Stroke.Kind != PaintUnset) ||
		(deps&fromRootStrokeWidth != 0 && r.HasStrokeWidth) ||
		(deps&fromRootColor != 0 && dr.rc != dr.defaultRC)
}

// gradPaint returns the paint of g, with its stops rebuilt when they use
// the root's currentColor.
func (dr *drawer) gradPaint(g *gradRes) gfx.Paint {
	if g.tmpl == nil || dr.rc == dr.defaultRC {
		return g.paint
	}
	stops := finishStops(g.tmpl, dr.rc, g.linear)
	switch p := g.paint.(type) {
	case gfx.LinearGradient:
		p.Stops = stops
		return p
	case gfx.RadialGradient:
		p.Stops = stops
		return p
	case gfx.FocalGradient:
		p.Stops = stops
		return p
	}
	return g.paint
}

func (dr *drawer) node(n *node) {
	b := dr.b
	var fill, stroke shapePaint
	var st gfx.StrokeStyle
	filtered := len(n.filters) > 0
	if n.kind == kindShape {
		sh := n.sh
		if sh.hidden && !filtered {
			return
		}
		fill, stroke, st = dr.paints(sh.fromRoot, sh.color, &sh.fill, &sh.stroke, sh.stroke0)
		if sh.hidden {
			fill, stroke = shapePaint{}, shapePaint{}
		}
		if fill.kind == paintNone && stroke.kind == paintNone && !filtered && (sh.markers == nil || sh.hidden) {
			return
		}
	}
	if n.kind == kindGlyphs && len(n.gl.parts) == 0 && !filtered {
		return
	}
	if n.kind == kindImage && n.img.hidden {
		return
	}
	// Order (CSS): transform, viewport clip, clip-path, then filters, mask
	// and opacity in one layer.
	if n.hasT {
		b.PushTransform(n.t)
	}
	savedRel := dr.rel
	if n.ctxRoot {
		dr.rel = gfx.Identity
	} else if n.hasT {
		dr.rel = dr.rel.Mul(n.t)
	}
	defer func() { dr.rel = savedRel }()
	if n.hasClipRect {
		b.PushClipRect(n.clipRect)
	}
	pushClip(b, n.clip)
	opacity := n.opacity
	layer := false
	var filters []gfx.Filter
	for _, g := range n.filters {
		filters = append(filters, g)
	}
	outerMasks := 0
	if n.mask != nil && !n.mask.ofRoot() {
		for m := n.mask.outer; m != nil; m = m.outer {
			b.PushMaskLayer(gfx.Mask{List: dr.maskList(m), Mode: m.mode}, 1, gfx.SrcOver)
			outerMasks++
		}
		b.PushMaskLayer(gfx.Mask{List: dr.maskList(n.mask), Mode: n.mask.mode}, opacity, n.blend, filters...)
		layer, opacity = true, 1
	} else if filtered || n.blend != gfx.SrcOver || n.isolate {
		// mix-blend-mode blends the element's group with what is below it
		// in the nearest isolated group; isolation: isolate makes one.
		b.PushLayer(opacity, n.blend, filters...)
		layer, opacity = true, 1
	} else if opacity < 1 {
		// A shape with one solid paint folds its opacity into the color
		// (the same pixels, without a layer); anything else is a group.
		fold := n.kind == kindShape && n.sh.markers == nil &&
			((fill.kind == paintColor && stroke.kind == paintNone) || (stroke.kind == paintColor && fill.kind == paintNone))
		if !fold {
			b.PushLayer(opacity, gfx.SrcOver)
			layer, opacity = true, 1
		}
	}
	switch n.kind {
	case kindShape:
		dr.shape(n.sh, fill, stroke, st, opacity)
	case kindGlyphs:
		dr.glyphs(n.gl, opacity)
	case kindImage:
		dr.image(n.img)
	default:
		for i := range n.children {
			dr.node(&n.children[i])
		}
	}
	if layer {
		b.PopLayer()
	}
	for range outerMasks {
		b.PopLayer()
	}
	popClip(b, n.clip)
	if n.hasClipRect {
		b.PopClip()
	}
	if n.hasT {
		b.PopTransform()
	}
}

// shape draws the fill, the stroke and the markers of sh in its paint
// order; opacity multiplies solid paints (the caller folded the node's
// opacity into them).
func (dr *drawer) shape(sh *shape, fill, stroke shapePaint, st gfx.StrokeStyle, opacity float32) {
	var ok bool
	if fill.inCtx {
		if fill, ok = inContext(fill, dr.rel, &sh.path); !ok {
			fill = shapePaint{}
		}
	}
	if stroke.inCtx {
		if stroke, ok = inContext(stroke, dr.rel, &sh.path); !ok {
			stroke = shapePaint{}
		}
	}
	for _, o := range sh.order {
		switch o {
		case orderFill:
			dr.fill(sh, fill, opacity)
		case orderStroke:
			dr.stroke(sh, stroke, st, opacity)
		case orderMarkers:
			if sh.markers != nil && !sh.hidden {
				dr.node(sh.markers)
			}
		}
	}
}

// fill draws the fill of sh.
func (dr *drawer) fill(sh *shape, fill shapePaint, opacity float32) {
	b := dr.b
	switch fill.kind {
	case paintColor:
		b.FillPath(sh.path, sh.rule, fill.color.MulAlpha(opacity))
	case paintURL:
		g := fill.grad
		if fill.pat != nil {
			b.FillPath(sh.path, sh.rule, dr.patPaint(fill.pat))
		} else if g.hasSpace {
			b.PushTransform(g.space)
			b.FillPath(g.fillPath, sh.rule, dr.gradPaint(g))
			b.PopTransform()
		} else {
			b.FillPath(sh.path, sh.rule, dr.gradPaint(g))
		}
	}
}

// stroke draws the stroke of sh.
func (dr *drawer) stroke(sh *shape, stroke shapePaint, st gfx.StrokeStyle, opacity float32) {
	b := dr.b
	path := sh.path
	if sh.strokePath != nil {
		path = *sh.strokePath
	}
	switch stroke.kind {
	case paintColor:
		b.StrokePath(path, st, stroke.color.MulAlpha(opacity))
	case paintURL:
		g := stroke.grad
		if stroke.pat != nil {
			b.StrokePath(path, st, dr.patPaint(stroke.pat))
			return
		}
		if !g.hasSpace {
			b.StrokePath(path, st, dr.gradPaint(g))
			return
		}
		// The gradient lives in a space the stroke must not be distorted
		// by: paint it over the stroke's bounds, masked by the stroke.
		mb := gfx.NewBuilder()
		mb.StrokePath(path, st, gfx.White)
		mask := mb.Finish()
		inv, ok := g.space.Invert()
		if !ok || mask.Len() == 0 {
			return
		}
		k := float32(math.Max(float64(st.MiterLimit), math.Sqrt2))
		local := path.ControlBounds().Outset(st.Width / 2 * k)
		b.PushMaskLayer(gfx.Mask{List: mask, Mode: gfx.MaskAlpha}, 1, gfx.SrcOver)
		b.PushTransform(g.space)
		b.FillRect(inv.TransformRect(local), dr.gradPaint(g))
		b.PopTransform()
		b.PopLayer()
	}
}

// maskList returns the recorded list of m, recording it again when the
// content depends on root properties that these Options change.
func (dr *drawer) maskList(m *maskRes) *gfx.DisplayList {
	if dr.changes(m.deps) {
		if m.css != nil {
			return dr.cssMaskList(m.css, gfx.Rect{}, gfx.Identity)
		}
		return record(&m.content, dr.opts, dr.rc, dr.defaultRC)
	}
	return m.list
}
