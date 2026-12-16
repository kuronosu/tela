package pdf

import (
	"fmt"
	"image"
	"math"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
)

// A painter writes one content stream (a page, a transparency group, a
// soft mask, a color glyph) from a range of a display list.
type painter struct {
	w  *Writer
	pg *pageInfo
	b  []byte // the content stream
	// res lists the resources the stream uses.
	res resources
	dl  *gfx.DisplayList
	// base maps the root space of dl to the page's root space (logical
	// pixels of the page's list); ctm maps the current local space to it.
	base, ctm gfx.Affine
	// def maps the page's root space to the default space of the stream,
	// which the matrices of patterns are relative to.
	def gfx.Affine
	// cull skips the commands that fall outside the page. It is off in
	// streams drawn more than once at different places (color glyphs).
	cull bool
	// glyphDepth counts the color glyphs drawn inside color glyphs.
	glyphDepth int
	// root is the PushLayer whose content the painter draws (-1: the whole
	// list), the backdrop root of its backdrop filters, and rootCTM the
	// transform at its start.
	root    int
	rootCTM gfx.Affine

	st    gstate
	stack []saved
}

// gstate is what the painter knows of the PDF graphics state, to avoid
// setting a value that is already set.
type gstate struct {
	fillSet, strokeSet bool
	fill, stroke       [3]float32
	ca, CA             float32 // -1: unknown
	lineSet            bool
	lw, ml             float32
	cap                gfx.LineCap
	join               gfx.LineJoin
	tr                 int // text rendering mode, -1 unknown
}

type saved struct {
	ctm gfx.Affine
	st  gstate
}

// newPainter returns a painter of dl whose root space maps to the page's
// root space by base, for a stream whose default space the page's root
// space maps to by def. The stream starts with the initial graphics state
// of a transparency group: alpha 1, normal blending, no soft mask.
func newPainter(w *Writer, pg *pageInfo, dl *gfx.DisplayList, base, def gfx.Affine) *painter {
	return &painter{
		w: w, pg: pg, dl: dl, base: base, ctm: base, def: def,
		root: -1, rootCTM: base,
		st: gstate{ca: 1, CA: 1, tr: 0},
	}
}

// sub returns a painter for a form XObject drawn at the current local
// space, over dl (whose root space is that local space).
func (p *painter) sub(dl *gfx.DisplayList) *painter {
	inv, _ := p.ctm.Invert()
	s := newPainter(p.w, p.pg, dl, p.ctm, inv)
	s.cull, s.glyphDepth = p.cull, p.glyphDepth
	return s
}

func (p *painter) op(s string) { p.b = append(p.b, s...); p.b = append(p.b, '\n') }

func (p *painter) nums(vs ...float64) {
	p.b = appendNums(p.b, vs...)
	p.b = append(p.b, ' ')
}

func appendCM(b []byte, m gfx.Affine) []byte {
	return append(appendMatrix(b, m), " cm\n"...)
}

// appendMatrix appends the six numbers of m.
func appendMatrix(b []byte, m gfx.Affine) []byte {
	return appendNums(b, f(m[0]), f(m[1]), f(m[2]), f(m[3]), f(m[4]), f(m[5]))
}

func f(v float32) float64 { return float64(v) }

func (p *painter) save() {
	p.stack = append(p.stack, saved{p.ctm, p.st})
	p.op("q")
}

func (p *painter) restore() {
	if len(p.stack) == 0 {
		return
	}
	s := p.stack[len(p.stack)-1]
	p.stack = p.stack[:len(p.stack)-1]
	p.ctm, p.st = s.ctm, s.st
	p.op("Q")
}

// concat applies m to the current transform.
func (p *painter) concat(m gfx.Affine) {
	p.b = appendCM(p.b, m)
	p.ctm = p.ctm.Mul(m)
}

// rootBounds returns the bounds of command i in the page's root space.
func (p *painter) rootBounds(i int) gfx.Rect { return p.base.TransformRect(p.dl.BoundsAt(i)) }

// localBounds returns the bounds of command i in the current local space;
// ok is false when the local space is singular.
func (p *painter) localBounds(i int) (gfx.Rect, bool) {
	inv, ok := p.ctm.Invert()
	if !ok {
		return gfx.Rect{}, false
	}
	r := inv.TransformRect(p.rootBounds(i).Intersect(p.pg.area.Outset(1)))
	return r, !r.Empty()
}

// run paints the commands [from, to) of the list, which are properly
// nested.
func (p *painter) run(from, to int) {
	dl := p.dl
	for i := from; i < to; i++ {
		c := dl.At(i)
		if p.cull && !p.rootBounds(i).Intersects(p.pg.area) {
			if m := dl.Match(i); m > i {
				i = m
				continue
			}
			if dl.Match(i) < 0 {
				continue
			}
		}
		switch c := c.(type) {
		case gfx.FillRect:
			p.fill(i, c.Paint, gfx.NonZero, func() { p.rect(c.Rect) })
		case gfx.FillRRect:
			p.fill(i, c.Paint, gfx.NonZero, func() { p.rrect(c.RRect) })
		case gfx.FillPath:
			p.fill(i, c.Paint, c.Rule, func() { p.path(c.Path) })
		case gfx.StrokePath:
			p.strokePath(i, c)
		case gfx.DrawImage:
			p.drawImage(c)
		case gfx.DrawShadow:
			p.shadow(i, c)
		case gfx.DrawGlyphRun:
			p.glyphRun(i, c)
		case gfx.PushClipRect:
			p.save()
			p.rect(c.Rect)
			p.op("W n")
		case gfx.PushClipRRect:
			p.save()
			p.rrect(c.RRect)
			p.op("W n")
		case gfx.PushClipPath:
			p.save()
			p.path(c.Path)
			if c.Rule == gfx.EvenOdd {
				p.op("W* n")
			} else {
				p.op("W n")
			}
		case gfx.PopClip, gfx.PopTransform:
			p.restore()
		case gfx.PushTransform:
			if !c.Affine.IsFinite() || c.Affine.Det() == 0 || !p.ctm.Mul(c.Affine).IsFinite() || p.ctm.Mul(c.Affine).Det() == 0 {
				i = dl.Match(i) // nothing inside can be seen
				continue
			}
			p.save()
			p.concat(c.Affine)
		case gfx.PushLayer:
			j := dl.Match(i)
			p.layer(i, j)
			i = j
		case gfx.BackdropFilter:
			p.backdrop(i)
		}
	}
}

// rect appends a rectangle, its coordinates kept within reach of PDF
// readers.
func (p *painter) rect(r gfx.Rect) {
	x0, y0, x1, y1 := clampf(r.X0), clampf(r.Y0), clampf(r.X1), clampf(r.Y1)
	p.nums(x0, y0, x1-x0, y1-y0)
	p.op("re")
}

// clampf keeps a coordinate within reach of PDF readers.
func clampf(v float32) float64 { return min(max(float64(v), -1e7), 1e7) }

func (p *painter) rrect(rr gfx.RRect) {
	if rr.IsRect() {
		p.rect(rr.Rect)
		return
	}
	p.path(rr.Path())
}

// path appends the segments of a path; quadratic Béziers become cubics.
func (p *painter) path(path gfx.Path) {
	pts := path.Points()
	k := 0
	var cur, start gfx.Point
	for _, v := range path.Verbs() {
		switch v {
		case gfx.MoveTo:
			q := pts[k]
			p.nums(f(q.X), f(q.Y))
			p.op("m")
			cur, start = q, q
		case gfx.LineTo:
			q := pts[k]
			p.nums(f(q.X), f(q.Y))
			p.op("l")
			cur = q
		case gfx.QuadTo:
			c, q := pts[k], pts[k+1]
			// The products are rounded before they are added (ADR-041).
			c1x := f(cur.X) + float64(2.0/3*(f(c.X)-f(cur.X)))
			c1y := f(cur.Y) + float64(2.0/3*(f(c.Y)-f(cur.Y)))
			c2x := f(q.X) + float64(2.0/3*(f(c.X)-f(q.X)))
			c2y := f(q.Y) + float64(2.0/3*(f(c.Y)-f(q.Y)))
			p.nums(c1x, c1y, c2x, c2y, f(q.X), f(q.Y))
			p.op("c")
			cur = q
		case gfx.CubicTo:
			c1, c2, q := pts[k], pts[k+1], pts[k+2]
			p.nums(f(c1.X), f(c1.Y), f(c2.X), f(c2.Y), f(q.X), f(q.Y))
			p.op("c")
			cur = q
		case gfx.Close:
			p.op("h")
			cur = start
		}
		k += v.NumPoints()
	}
}

// setAlpha sets the constant alpha of fills (or strokes).
func (p *painter) setAlpha(a float32, stroke bool) {
	cur := &p.st.ca
	key := "ca"
	if stroke {
		cur, key = &p.st.CA, "CA"
	}
	if *cur == a {
		return
	}
	*cur = a
	var e []byte
	e = appendName(e, key)
	e = append(e, ' ')
	e = appendNum(e, f(a))
	p.useGS(p.w.gstate(string(e)))
}

func (p *painter) useGS(num int) {
	p.op("/" + p.res.use(resGS, num) + " gs")
}

// setColor sets a solid fill (or stroke) color and its alpha.
func (p *painter) setColor(c gfx.Color, stroke bool) {
	c = c.Clamp()
	rgb := [3]float32{c.R, c.G, c.B}
	if stroke {
		if !p.st.strokeSet || p.st.stroke != rgb {
			p.nums(f(c.R), f(c.G), f(c.B))
			p.op("RG")
			p.st.strokeSet, p.st.stroke = true, rgb
		}
	} else if !p.st.fillSet || p.st.fill != rgb {
		p.nums(f(c.R), f(c.G), f(c.B))
		p.op("rg")
		p.st.fillSet, p.st.fill = true, rgb
	}
	p.setAlpha(c.A, stroke)
}

// fill paints the shape emit appends with paint, for command i.
func (p *painter) fill(i int, paint gfx.Paint, rule gfx.FillRule, emit func()) {
	op := "f"
	if rule == gfx.EvenOdd {
		op = "f*"
	}
	if c, ok := paint.(gfx.Color); ok {
		p.setColor(c, false)
		emit()
		p.op(op)
		return
	}
	lb, ok := p.localBounds(i)
	if !ok {
		return
	}
	p.save()
	if !p.setPaint(paint, lb, false) {
		p.restore()
		p.rasterCommand(i)
		return
	}
	emit()
	p.op(op)
	p.restore()
}

// strokePath strokes with PDF's stroking where its result is Tela's (the
// SVG 2 stroke: joins, caps and miter limit mean the same), else fills the
// outline Tela's stroker gives: dashes (SVG joins the dash through the
// start of a closed subpath and draws zero-length dashes as dots) and
// segments of zero length (PDF viewers disagree on their joins and caps).
func (p *painter) strokePath(i int, c gfx.StrokePath) {
	st := c.Style
	if len(st.Dashes) > 0 || hasZeroSegment(c.Path) {
		s := p.ctm.MaxScale()
		if !(s > 0) {
			return
		}
		// 0.005 logical pixels: far below what a print shows.
		out := c.Path.Stroke(st, float32(0.005/float64(s)))
		if !out.IsEmpty() {
			p.fill(i, c.Paint, gfx.NonZero, func() { p.path(out) })
		}
		return
	}
	lb, ok := p.localBounds(i)
	if !ok {
		return
	}
	patterned := false
	if col, ok := c.Paint.(gfx.Color); ok {
		p.setColor(col, true)
	} else {
		p.save()
		patterned = true
		if !p.setPaint(c.Paint, lb, true) {
			p.restore()
			p.rasterCommand(i)
			return
		}
	}
	ml := st.MiterLimit
	if ml < 1 {
		ml = gfx.DefaultMiterLimit
	}
	if !p.st.lineSet || p.st.lw != st.Width {
		p.nums(f(st.Width))
		p.op("w")
	}
	if !p.st.lineSet || p.st.cap != st.Cap {
		p.op(fmt.Sprintf("%d J", st.Cap))
	}
	if !p.st.lineSet || p.st.join != st.Join {
		p.op(fmt.Sprintf("%d j", st.Join))
	}
	if !p.st.lineSet || p.st.ml != ml {
		p.nums(f(ml))
		p.op("M")
	}
	p.st.lineSet, p.st.lw, p.st.cap, p.st.join, p.st.ml = true, st.Width, st.Cap, st.Join, ml
	p.path(c.Path)
	p.op("S")
	if patterned {
		p.restore()
	}
}

// hasZeroSegment reports whether a drawing segment of the path (not a
// closing line) has zero length.
func hasZeroSegment(path gfx.Path) bool {
	for s := range path.Segments() {
		n := 0
		switch s.Verb {
		case gfx.LineTo:
			n = 1
		case gfx.QuadTo:
			n = 2
		case gfx.CubicTo:
			n = 3
		default:
			continue
		}
		zero := true
		for k := 1; k <= n; k++ {
			zero = zero && s.P[k] == s.P[0]
		}
		if zero {
			return true
		}
	}
	return false
}

// shadow paints a DrawShadow: a sharp shadow (no blur) as vector shapes,
// a blurred one rasterized.
func (p *painter) shadow(i int, c gfx.DrawShadow) {
	if c.Blur > 0 {
		p.rasterCommand(i)
		return
	}
	shape, ok := raster.ShadowShape(c)
	big := c.RRect.Rect.Union(shape.Rect).Outset(1)
	p.save()
	if !c.Inset {
		if !ok {
			p.restore()
			return
		}
		// Outside the box only.
		p.rect(big)
		p.rrect(c.RRect)
		p.op("W* n")
		p.setColor(c.Color, false)
		p.rrect(shape)
		p.op("f")
	} else {
		p.rrect(c.RRect)
		p.op("W n")
		p.setColor(c.Color, false)
		if !ok {
			p.rrect(c.RRect)
			p.op("f")
		} else {
			p.rect(big)
			p.rrect(shape)
			p.op("f*")
		}
	}
	p.restore()
}

// drawImage draws a DrawImage: the part of the image Src selects (whole
// pixels, clipped to Src when it is not) mapped onto Dst.
func (p *painter) drawImage(c gfx.DrawImage) {
	img := c.Image
	src := c.Src.Intersect(img.Bounds())
	if src.Empty() || c.Src.Empty() || c.Dst.Empty() {
		return
	}
	sx := float64(c.Dst.X1-c.Dst.X0) / float64(c.Src.X1-c.Src.X0)
	sy := float64(c.Dst.Y1-c.Dst.Y0) / float64(c.Src.Y1-c.Src.Y0)
	mx := func(u float64) float64 { return f(c.Dst.X0) + float64((u-f(c.Src.X0))*sx) }
	my := func(v float64) float64 { return f(c.Dst.Y0) + float64((v-f(c.Src.Y0))*sy) }
	crop := image.Rect(int(math.Floor(f(src.X0))), int(math.Floor(f(src.Y0))), int(math.Ceil(f(src.X1))), int(math.Ceil(f(src.Y1))))
	xo := p.w.image(img, crop, c.Sampling)
	if xo == 0 {
		return
	}
	p.save()
	exact := float32(crop.Min.X) == src.X0 && float32(crop.Min.Y) == src.Y0 && float32(crop.Max.X) == src.X1 && float32(crop.Max.Y) == src.Y1
	if !exact {
		x0, x1 := mx(f(src.X0)), mx(f(src.X1))
		y0, y1 := my(f(src.Y0)), my(f(src.Y1))
		p.nums(min(x0, x1), min(y0, y1), math.Abs(x1-x0), math.Abs(y1-y0))
		p.op("re W n")
	}
	x0, x1 := mx(float64(crop.Min.X)), mx(float64(crop.Max.X))
	y0, y1 := my(float64(crop.Min.Y)), my(float64(crop.Max.Y))
	// The unit square of an image has its first row at the top (y = 1).
	p.nums(x1-x0, 0, 0, y0-y1, x0, y1)
	p.op("cm")
	p.setAlpha(1, false)
	p.op("/" + p.res.use(resXObject, xo) + " Do")
	p.restore()
}
