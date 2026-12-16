package pdf

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/kuronosu/tela/internal/fmath"
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
)

// maxPeriods bounds the repetitions of a reflected or repeated gradient
// that a shading holds; beyond it the fill is rasterized.
const maxPeriods = 2000

// setPaint sets the fill (or stroke) color to a gradient or an image
// pattern, for a shape within the local bounds lb, inside a save the caller
// restores: a pattern, with a soft mask for the alpha of a gradient whose
// alpha varies. It reports false when PDF cannot paint it (the caller
// rasterizes the command).
func (p *painter) setPaint(paint gfx.Paint, lb gfx.Rect, stroke bool) bool {
	var pat int
	alpha := float32(1)
	switch q := paint.(type) {
	case gfx.Color:
		p.setColor(q, stroke)
		return true
	case gfx.ImagePattern:
		pat = p.imagePattern(q, lb)
		if pat == 0 {
			return true // nothing to paint; an empty pattern paints nothing
		}
	case gfx.ListPattern:
		pat = p.listPattern(q)
		if pat == 0 {
			return true
		}
	default:
		sh, ok := p.w.shading(paint, lb)
		if !ok {
			return false
		}
		if sh.solid != nil {
			p.setColor(*sh.solid, stroke)
			return true
		}
		m := p.def.Mul(p.ctm).Mul(sh.geom)
		switch {
		case sh.alphaForm:
			pat = p.w.maskedPattern(sh, m)
		case sh.alpha != 0:
			p.useGS(p.softMaskShading(sh, lb))
			fallthrough
		default:
			alpha = sh.uniform
			pat = p.w.shadingPattern(sh.color, m)
		}
	}
	name := p.res.use(resPattern, pat)
	if stroke {
		p.op("/Pattern CS /" + name + " SCN")
		p.st.strokeSet = false
	} else {
		p.op("/Pattern cs /" + name + " scn")
		p.st.fillSet = false
	}
	p.setAlpha(alpha, stroke)
	return true
}

// softMaskShading returns an ExtGState whose soft mask is the alpha of a
// gradient over lb (a luminosity group painting the alpha as gray).
func (p *painter) softMaskShading(sh shading, lb gfx.Rect) int {
	w := p.w
	form := w.o.alloc()
	var res resources
	var c []byte
	c = append(c, "q\n"...)
	c = appendCM(c, sh.geom)
	c = append(c, '/')
	c = append(c, res.use(resShading, sh.alpha)...)
	c = append(c, " sh\nQ\n"...)
	w.o.stream(form, formDict(lb, "DeviceGray", &res), c, false)
	return w.gstate(fmt.Sprintf("/SMask<</Type/Mask/S/Luminosity/G %d 0 R>>", form))
}

// maskedPattern returns a tiling pattern of one cell, the size of the
// shading's bounds, that paints a shading under the soft mask of its alpha
// form: a group masked as a whole, since poppler's Gouraud fills ignore
// the soft mask of the graphics state they are drawn with.
func (w *Writer) maskedPattern(sh shading, m gfx.Affine) int {
	bb := sh.bbox
	var gres resources
	group := w.o.alloc()
	gc := []byte("/" + gres.use(resShading, sh.color) + " sh\n")
	w.o.stream(group, formDict(bb, "DeviceRGB", &gres), gc, false)
	var mres resources
	mask := w.o.alloc()
	mc := []byte("/" + mres.use(resXObject, sh.alpha) + " Do\n")
	w.o.stream(mask, formDict(bb, "DeviceGray", &mres), mc, false)
	gs := w.gstate(fmt.Sprintf("/SMask<</Type/Mask/S/Luminosity/G %d 0 R>>", mask))
	var res resources
	c := []byte("/" + res.use(resGS, gs) + " gs /" + res.use(resXObject, group) + " Do\n")
	var d []byte
	d = append(d, "/Type/Pattern/PatternType 1/PaintType 1/TilingType 1/BBox["...)
	d = appendNums(d, f(bb.X0), f(bb.Y0), f(bb.X1), f(bb.Y1))
	d = append(d, "]/XStep "...)
	d = appendNum(d, 2*f(bb.Width()))
	d = append(d, "/YStep "...)
	d = appendNum(d, 2*f(bb.Height()))
	d = append(d, "/Matrix["...)
	d = appendNums(d, f(m[0]), f(m[1]), f(m[2]), f(m[3]), f(m[4]), f(m[5]))
	d = append(d, "]/Resources"...)
	d = res.appendDict(d)
	n := w.o.alloc()
	w.o.stream(n, d, c, false)
	return n
}

// formDict returns the dictionary entries of a form XObject over bbox, a
// transparency group in the color space cs when cs is not empty.
func formDict(bbox gfx.Rect, cs string, res *resources) []byte {
	var d []byte
	d = append(d, "/Type/XObject/Subtype/Form/BBox["...)
	d = appendNums(d, clampf(bbox.X0, 1e7), clampf(bbox.Y0, 1e7), clampf(bbox.X1, 1e7), clampf(bbox.Y1, 1e7))
	d = append(d, ']')
	if cs != "" {
		d = append(d, "/Group<</Type/Group/S/Transparency/I true/CS/"...)
		d = append(d, cs...)
		d = append(d, ">>"...)
	}
	d = append(d, "/Resources"...)
	return res.appendDict(d)
}

// shadingPattern returns a shading pattern of the shading object sh whose
// matrix (shading space to the stream's default space) is m; one object
// per distinct pair.
func (w *Writer) shadingPattern(sh int, m gfx.Affine) int {
	var e []byte
	e = fmt.Appendf(e, "/Type/Pattern/PatternType 2/Shading %d 0 R/Matrix[", sh)
	e = appendNums(e, f(m[0]), f(m[1]), f(m[2]), f(m[3]), f(m[4]), f(m[5]))
	e = append(e, ']')
	return w.gstate(string(e)) // the same dedup, for any dictionary
}

// shading is a gradient as PDF shadings: color and alpha (0 when the alpha
// does not vary) shading objects in a shading space that geom maps to the
// local space, the uniform alpha, or the solid color a degenerate gradient
// paints. alphaForm tells that alpha is a form XObject that draws the
// alpha as gray, not a shading.
type shading struct {
	color, alpha int
	alphaForm    bool
	bbox         gfx.Rect // with alphaForm, the shapes' bounds
	uniform      float32
	geom         gfx.Affine
	solid        *gfx.Color
}

// shading builds the shadings of a gradient painted over the local
// bounds lb. ok is false when it needs more than maxPeriods repetitions
// or is a reflected or repeated focal gradient whose circles form a cone.
func (w *Writer) shading(paint gfx.Paint, lb gfx.Rect) (sh shading, ok bool) {
	sh.geom = gfx.Identity
	var stops []gfx.GradientStop
	var interp gfx.ColorSpace
	var spread gfx.SpreadMode
	switch g := paint.(type) {
	case gfx.LinearGradient:
		stops, interp, spread = g.Stops, g.Interp, g.Spread
	case gfx.RadialGradient:
		stops, interp, spread = g.Stops, g.Interp, g.Spread
	case gfx.FocalGradient:
		stops, interp, spread = g.Stops, g.Interp, g.Spread
	case gfx.ConicGradient:
		stops, interp = g.Stops, g.Interp
	default:
		return sh, false
	}
	if len(stops) == 0 {
		return sh, false
	}
	if len(stops) == 1 {
		c := stops[0].Color
		sh.solid = &c
		return sh, true
	}
	rp := raster.GradientRamp(stops, interp)
	last := unpremul8(rp.Last)
	if _, conic := paint.(gfx.ConicGradient); conic {
		return w.conic(paint.(gfx.ConicGradient), rp, lb)
	}

	// The range of the gradient parameter over lb, for spreads. A padded
	// gradient reaches a little past its ends, where the colors before the
	// first stop and from the last on apply (not always the stop colors:
	// hard stops at 0 or 1), since a shading extends with its function's
	// values at the ends of its domain.
	var t0, t1 float64 = -padReach, 1 + padReach
	var coords []float64
	stype := 2
	switch g := paint.(type) {
	case gfx.LinearGradient:
		if g.Start == g.End {
			sh.solid = &last
			return sh, true
		}
		dx, dy := f(g.End.X)-f(g.Start.X), f(g.End.Y)-f(g.Start.Y)
		if spread != gfx.SpreadPad {
			l2 := float64(dx*dx) + float64(dy*dy)
			t0, t1 = math.Inf(1), math.Inf(-1)
			for _, c := range corners(lb) {
				t := (float64((c.X-f(g.Start.X))*dx) + float64((c.Y-f(g.Start.Y))*dy)) / l2
				t0, t1 = min(t0, t), max(t1, t)
			}
			t0, t1 = math.Floor(t0), math.Ceil(t1)
		}
		coords = []float64{
			f(g.Start.X) + float64(t0*dx), f(g.Start.Y) + float64(t0*dy),
			f(g.Start.X) + float64(t1*dx), f(g.Start.Y) + float64(t1*dy),
		}
	case gfx.RadialGradient:
		if !(g.Radius.X > 0 && g.Radius.Y > 0) {
			sh.solid = &last
			return sh, true
		}
		stype = 3
		sh.geom = gfx.Affine{g.Radius.X, 0, 0, g.Radius.Y, g.Center.X, g.Center.Y}
		if spread != gfx.SpreadPad {
			inv, _ := sh.geom.Invert()
			t1 = 0
			for _, c := range corners(lb) {
				q := inv.Apply(gfx.Pt(float32(c.X), float32(c.Y)))
				t1 = max(t1, math.Sqrt(float64(f(q.X)*f(q.X))+float64(f(q.Y)*f(q.Y))))
			}
			t1 = math.Ceil(t1)
		}
		t0 = 0
		coords = []float64{0, 0, t0, 0, 0, t1}
	case gfx.FocalGradient:
		stype = 3
		t0 = 0
		fx, fy, fr := f(g.Focal.X), f(g.Focal.Y), f(g.FocalRadius)
		dx, dy, dr := f(g.Center.X)-fx, f(g.Center.Y)-fy, f(g.Radius)-fr
		if spread != gfx.SpreadPad {
			a := float64(dx*dx) + float64(dy*dy) - float64(dr*dr)
			if !(a < 0 && dr > 0) {
				return sh, false // a cone: not worth the exact range
			}
			t0, t1 = -fr/dr, 0
			for _, c := range corners(lb) {
				t1 = max(t1, focalT(c.X-fx, c.Y-fy, dx, dy, fr, dr, a))
			}
			t1 = math.Ceil(t1)
		}
		coords = []float64{
			fx + float64(t0*dx), fy + float64(t0*dy), max(0, fr+float64(t0*dr)),
			fx + float64(t1*dx), fy + float64(t1*dy), max(0, fr+float64(t1*dr)),
		}
	}
	if !(t1-t0 <= maxPeriods) {
		return sh, false
	}
	d0, d1 := 0.0, 1.0
	if spread == gfx.SpreadPad {
		d0, d1 = t0, t1
	}
	colorFn, alphaFn, uniform := w.rampFunctions(stops, interp, rp, d0, d1)
	if spread != gfx.SpreadPad {
		k0 := math.Floor(t0)
		colorFn = w.periodic(colorFn, k0, t1, spread)
		if alphaFn != 0 {
			alphaFn = w.periodic(alphaFn, k0, t1, spread)
		}
	}
	dict := func(cs string, fn int) []byte {
		var d []byte
		d = fmt.Appendf(d, "<</ShadingType %d/ColorSpace/%s/Coords[", stype, cs)
		d = appendNums(d, coords...)
		d = append(d, "]/Domain["...)
		d = appendNums(d, t0, t1)
		d = fmt.Appendf(d, "]/Function %d 0 R/Extend[true true]>>", fn)
		return d
	}
	sh.color = w.o.alloc()
	w.o.obj(sh.color, dict("DeviceRGB", colorFn))
	if alphaFn != 0 {
		sh.alpha = w.o.alloc()
		w.o.obj(sh.alpha, dict("DeviceGray", alphaFn))
	}
	sh.uniform = uniform
	return sh, true
}

// focalT returns the largest t whose circle passes through the point u
// (relative to the focal center) with a radius of 0 or more, for a focal
// circle inside the end circle (a < 0).
func focalT(ux, uy, dx, dy, fr, dr, a float64) float64 {
	b := float64(ux*dx) + float64(uy*dy) + float64(fr*dr)
	c := float64(ux*ux) + float64(uy*uy) - float64(fr*fr)
	disc := float64(b*b) - float64(a*c)
	if disc < 0 {
		return 0
	}
	s := math.Sqrt(disc)
	return max((b+s)/a, (b-s)/a)
}

type pt64 struct{ X, Y float64 }

func corners(r gfx.Rect) [4]pt64 {
	return [4]pt64{{f(r.X0), f(r.Y0)}, {f(r.X1), f(r.Y0)}, {f(r.X0), f(r.Y1)}, {f(r.X1), f(r.Y1)}}
}

// unpremul8 returns the color of premultiplied 8-bit components.
func unpremul8(c [4]uint8) gfx.Color {
	if c[3] == 0 {
		return gfx.Color{}
	}
	a := float32(c[3])
	return gfx.Color{R: float32(c[0]) / a, G: float32(c[1]) / a, B: float32(c[2]) / a, A: a / 255}
}

// rampFunctions writes the functions of a ramp over [0, 1]: its colors,
// unpremultiplied, and its alpha (0 when it does not vary; uniform is then
// the alpha). Each segment between two stops is a sampled function of the
// ramp's own table (a straight line for sRGB interpolation between opaque
// in-gamut stops of equal alpha), and the parts before the first stop and
// after the last are constants.
func (w *Writer) rampFunctions(stops []gfx.GradientStop, interp gfx.ColorSpace, rp raster.Ramp, d0, d1 float64) (color, alpha int, uniform float32) {
	type piece struct {
		lo, hi float64
		k      int // the segment, or -1 for a constant
		c      [4]uint8
	}
	var pieces []piece
	add := func(pc piece) {
		if pc.hi > pc.lo {
			pieces = append(pieces, pc)
		}
	}
	if len(rp.Segments) == 0 {
		add(piece{d0, rp.Lo, -1, rp.First})
		add(piece{rp.Lo, d1, -1, rp.Last})
	} else {
		add(piece{d0, rp.Lo, -1, rp.First})
		for k, s := range rp.Segments {
			hi := rp.Hi
			if k+1 < len(rp.Segments) {
				hi = rp.Segments[k+1].Offset
			}
			add(piece{s.Offset, hi, k, [4]uint8{}})
		}
		add(piece{rp.Hi, d1, -1, rp.Last})
	}
	if len(pieces) == 0 {
		pieces = append(pieces, piece{d0, d1, -1, rp.Last})
	}
	// The stops of each segment: consecutive stops at different offsets.
	var segStops [][2]gfx.GradientStop
	for k := 0; k+1 < len(stops); k++ {
		if stops[k].Offset < stops[k+1].Offset {
			segStops = append(segStops, [2]gfx.GradientStop{stops[k], stops[k+1]})
		}
	}
	// Does the alpha vary?
	a0 := rp.First[3]
	varies := rp.Last[3] != a0
	for _, s := range rp.Segments {
		for _, c := range s.Colors {
			varies = varies || c[3] != a0
		}
	}
	uniform = float32(a0) / 255
	if varies {
		uniform = 1
	}
	constFn := func(vals ...float64) []byte {
		var d []byte
		d = append(d, "<</FunctionType 2/Domain[0 1]/N 1/C0["...)
		d = appendNums(d, vals...)
		d = append(d, "]/C1["...)
		d = appendNums(d, vals...)
		return append(d, "]>>"...)
	}
	lineFn := func(c0, c1 []float64) []byte {
		var d []byte
		d = append(d, "<</FunctionType 2/Domain[0 1]/N 1/C0["...)
		d = appendNums(d, c0...)
		d = append(d, "]/C1["...)
		d = appendNums(d, c1...)
		return append(d, "]>>"...)
	}
	colorOf := func(pc piece) []byte {
		if pc.k < 0 {
			c := unpremul8(pc.c)
			return constFn(f(c.R), f(c.G), f(c.B))
		}
		if pc.k < len(segStops) && interp == gfx.InterpSRGB {
			s0, s1 := segStops[pc.k][0].Color, segStops[pc.k][1].Color
			if s0.A == s1.A && s0.Clamp() == s0 && s1.Clamp() == s1 {
				return lineFn([]float64{f(s0.R), f(s0.G), f(s0.B)}, []float64{f(s1.R), f(s1.G), f(s1.B)})
			}
		}
		lut := rp.Segments[pc.k].Colors
		data := make([]byte, 0, 6*len(lut))
		for e := range lut {
			c := lut[e]
			if c[3] == 0 { // no color: borrow the nearest one that has one
				for d := 1; d < len(lut); d++ {
					if e-d >= 0 && lut[e-d][3] > 0 {
						c = lut[e-d]
						break
					}
					if e+d < len(lut) && lut[e+d][3] > 0 {
						c = lut[e+d]
						break
					}
				}
			}
			for ch := 0; ch < 3; ch++ {
				v := uint16(0)
				if c[3] > 0 {
					v = uint16(min(65535, (uint32(c[ch])*65535+uint32(c[3])/2)/uint32(c[3])))
				}
				data = binary.BigEndian.AppendUint16(data, v)
			}
		}
		n := w.o.alloc()
		w.o.stream(n, fmt.Appendf(nil, "/FunctionType 0/Domain[0 1]/Range[0 1 0 1 0 1]/Size[%d]/BitsPerSample 16/Encode[0 %d]", len(lut), len(lut)-1), data, false)
		return fmt.Appendf(nil, "%d 0 R", n)
	}
	alphaOf := func(pc piece) []byte {
		if pc.k < 0 {
			return constFn(float64(pc.c[3]) / 255)
		}
		lut := rp.Segments[pc.k].Colors
		// Alpha interpolates linearly in every interpolation space.
		return lineFn([]float64{float64(lut[0][3]) / 255}, []float64{float64(lut[len(lut)-1][3]) / 255})
	}
	stitch := func(fn func(piece) []byte) int {
		n := w.o.alloc()
		var d []byte
		d = append(d, "<</FunctionType 3/Domain["...)
		d = appendNums(d, d0, d1)
		d = append(d, "]/Functions["...)
		for _, pc := range pieces {
			d = append(d, fn(pc)...)
			d = append(d, ' ')
		}
		d = append(d, "]/Bounds["...)
		for k := 1; k < len(pieces); k++ {
			if k > 1 {
				d = append(d, ' ')
			}
			d = appendNum(d, pieces[k].lo)
		}
		d = append(d, "]/Encode["...)
		for k := range pieces {
			if k > 0 {
				d = append(d, ' ')
			}
			d = append(d, "0 1"...)
		}
		d = append(d, "]>>"...)
		w.o.obj(n, d)
		return n
	}
	color = stitch(colorOf)
	if varies {
		alpha = stitch(alphaOf)
	}
	return color, alpha, uniform
}

// padReach is how far past its ends a padded gradient's shading reaches,
// in units of the gradient parameter.
const padReach = 1.0 / 1024

// periodic returns a function over [k0, k1] that repeats fn (over [0, 1])
// on every unit interval, mirrored on the odd ones for SpreadReflect.
func (w *Writer) periodic(fn int, k0, k1 float64, spread gfx.SpreadMode) int {
	n := w.o.alloc()
	var d []byte
	d = append(d, "<</FunctionType 3/Domain["...)
	d = appendNums(d, k0, k1)
	d = append(d, "]/Functions["...)
	periods := int(k1 - k0)
	if periods < 1 {
		periods, k1 = 1, k0+1
		d = d[:0]
		d = append(d, "<</FunctionType 3/Domain["...)
		d = appendNums(d, k0, k1)
		d = append(d, "]/Functions["...)
	}
	for k := range periods {
		if k > 0 {
			d = append(d, ' ')
		}
		d = appendRef(d, fn)
	}
	d = append(d, "]/Bounds["...)
	for k := 1; k < periods; k++ {
		if k > 1 {
			d = append(d, ' ')
		}
		d = appendNum(d, k0+float64(k))
	}
	d = append(d, "]/Encode["...)
	for k := range periods {
		if k > 0 {
			d = append(d, ' ')
		}
		odd := int64(k0+float64(k))%2 != 0
		if spread == gfx.SpreadReflect && odd {
			d = append(d, "1 0"...)
		} else {
			d = append(d, "0 1"...)
		}
	}
	d = append(d, "]>>"...)
	w.o.obj(n, d)
	return n
}

// conicWedges is the number of wedges of a conic gradient's mesh on a full
// turn (stops add their own edges): a wedge spans half a degree.
const conicWedges = 720

// conic builds a conic gradient as a free-form triangle mesh (shading type
// 4): wedges around the center, each with the ramp's colors at its edges,
// reaching beyond the corners of lb.
func (w *Writer) conic(g gfx.ConicGradient, rp raster.Ramp, lb gfx.Rect) (sh shading, ok bool) {
	sh.geom = gfx.Identity
	cx, cy := f(g.Center.X), f(g.Center.Y)
	R := 1.0
	for _, c := range corners(lb) {
		dx, dy := c.X-cx, c.Y-cy
		R = max(R, math.Sqrt(float64(dx*dx)+float64(dy*dy)))
	}
	R = float64(R*1.01) + 1
	// Edges: every 1/conicWedges of a turn, and every stop offset.
	edges := make([]float64, 0, conicWedges+2*len(rp.Segments)+4)
	stopsAt := []float64{rp.Lo, rp.Hi}
	for _, s := range rp.Segments {
		stopsAt = append(stopsAt, s.Offset)
	}
	for i := 0; i <= conicWedges; i++ {
		edges = append(edges, float64(i)/conicWedges)
	}
	for _, s := range stopsAt {
		if s > 0 && s < 1 {
			edges = append(edges, s)
		}
	}
	sortFloats(edges)
	at := func(t float64) [4]uint8 { return rampAt(&rp, t) }
	varies := false
	for _, e := range edges {
		varies = varies || at(e)[3] != rp.First[3]
	}
	varies = varies || rp.Last[3] != rp.First[3]
	uniform := float32(rp.First[3]) / 255
	if varies {
		uniform = 1
	}
	x0, x1, y0, y1 := cx-R, cx+R, cy-R, cy+R
	enc := func(v, lo, hi float64) uint32 {
		u := (v - lo) / (hi - lo)
		return uint32(math.Round(min(max(u, 0), 1) * 4294967295))
	}
	// The color where the alpha is 0 is the nearest one that has a color
	// (the alpha hides it but anti-aliased edges and seams show it).
	colorAt := func(t float64) [4]uint8 {
		c := at(t)
		for k := 1; c[3] == 0 && k <= 1024; k++ {
			d := float64(k) / 1024
			if c1 := at(t - d); t-d >= 0 && c1[3] > 0 {
				return c1
			}
			if c1 := at(t + d); t+d <= 1 && c1[3] > 0 {
				return c1
			}
		}
		return c
	}
	mesh := func() []byte {
		var data []byte
		vertex := func(x, y float64, t float64) {
			c := colorAt(t)
			data = append(data, 0)
			data = binary.BigEndian.AppendUint32(data, enc(x, x0, x1))
			data = binary.BigEndian.AppendUint32(data, enc(y, y0, y1))
			u := unpremul8(c)
			for _, v := range [3]float32{u.R, u.G, u.B} {
				data = binary.BigEndian.AppendUint16(data, uint16(math.Round(f(min(max(v, 0), 1))*65535)))
			}
		}
		const eps = 1e-9
		for i := 0; i+1 < len(edges); i++ {
			a, b := edges[i], edges[i+1]
			if !(b > a) {
				continue
			}
			pa := conicPoint(cx, cy, R, f(g.StartAngle), a)
			pb := conicPoint(cx, cy, R, f(g.StartAngle), b)
			vertex(cx, cy, (a+b)/2)
			vertex(pa.X, pa.Y, a+eps)
			vertex(pb.X, pb.Y, b-eps)
		}
		return data
	}
	dict := func(cs string, comps int) []byte {
		var d []byte
		d = fmt.Appendf(d, "/ShadingType 4/ColorSpace/%s/BitsPerCoordinate 32/BitsPerComponent 16/BitsPerFlag 8/Decode[", cs)
		d = appendNums(d, x0, x1, y0, y1)
		for range comps {
			d = append(d, " 0 1"...)
		}
		return append(d, ']')
	}
	sh.color = w.o.alloc()
	w.o.stream(sh.color, dict("DeviceRGB", 3), mesh(), false)
	if varies {
		// The alpha is drawn as wedges of flat gray, each overlapping the
		// next by half its angle so that no seam shows between them: the
		// same mesh in gray, in a luminosity soft mask, comes out wrong in
		// poppler (its Gouraud fill in a soft mask leaves most of the mask
		// opaque), and a step of half a degree changes the alpha by less
		// than 1/255 of a full turn's ramp.
		var c []byte
		last := -1
		for i := 0; i+1 < len(edges); i++ {
			a, b := edges[i], edges[i+1]
			if !(b > a) {
				continue
			}
			alpha := int(at((a + b) / 2)[3])
			if alpha != last {
				c = appendNum(c, float64(alpha)/255)
				c = append(c, " g\n"...)
				last = alpha
			}
			end := b
			if i+2 < len(edges) {
				end = b + (b-a)/2
			}
			p0 := conicPoint(cx, cy, R, f(g.StartAngle), a)
			p1 := conicPoint(cx, cy, R, f(g.StartAngle), end)
			c = appendNums(c, cx, cy)
			c = append(c, " m "...)
			c = appendNums(c, p0.X, p0.Y)
			c = append(c, " l "...)
			c = appendNums(c, p1.X, p1.Y)
			c = append(c, " l f\n"...)
		}
		sh.alpha = w.o.alloc()
		sh.alphaForm = true
		sh.bbox = gfx.Rect{X0: float32(x0), Y0: float32(y0), X1: float32(x1), Y1: float32(y1)}
		var res resources
		w.o.stream(sh.alpha, formDict(sh.bbox, "", &res), c, false)
	}
	sh.uniform = uniform
	return sh, true
}

// conicPoint returns the point at distance r from the center in the
// direction of offset t of a conic gradient: CSS's angles, 0 up and
// clockwise on screen.
func conicPoint(cx, cy, r, start, t float64) pt64 {
	a := start + float64(t*2*math.Pi)
	s, c := fmath.Sincos(a)
	return pt64{cx + float64(r*s), cy - float64(r*c)}
}

// rampAt is the color of the ramp at t (raster.Ramp's rule).
func rampAt(rp *raster.Ramp, t float64) [4]uint8 {
	if !(t >= rp.Lo) {
		return rp.First
	}
	if t >= rp.Hi {
		return rp.Last
	}
	k := 0
	for k+1 < len(rp.Segments) && t >= rp.Segments[k+1].Offset {
		k++
	}
	s := &rp.Segments[k]
	i := int(float64(t*s.Scale) + s.Bias)
	return s.Colors[min(max(i, 0), raster.RampSize-1)]
}

func sortFloats(v []float64) {
	for i := 1; i < len(v); i++ {
		for j := i; j > 0 && v[j] < v[j-1]; j-- {
			v[j], v[j-1] = v[j-1], v[j]
		}
	}
}

// listPattern returns a tiling pattern whose cell is the tile of a list
// pattern, written as vector content (0 when it paints nothing). The cell's
// stream is drawn at every tile, so it is not culled; what it rasterizes
// (filters) is placed where the first tile falls, as in color glyphs.
func (p *painter) listPattern(lp gfx.ListPattern) int {
	t := lp.Tile
	w, h := t.Size()
	base := p.ctm.Mul(lp.Transform)
	inv, ok := base.Invert()
	if !ok || t.List() == nil {
		return 0
	}
	key := tileKey{t, base, p.def, p.glyphDepth}
	if n := p.pg.tiles[key]; n != 0 {
		return n
	}
	sp := newPainter(p.w, p.pg, t.List(), base, inv)
	sp.glyphDepth = p.glyphDepth
	sp.st.tr = -1
	sp.run(0, t.List().Len())
	m := p.def.Mul(base)
	var d []byte
	d = append(d, "/Type/Pattern/PatternType 1/PaintType 1/TilingType 1/BBox[0 0 "...)
	d = appendNums(d, f(w), f(h))
	d = append(d, "]/XStep "...)
	d = appendNum(d, f(w))
	d = append(d, "/YStep "...)
	d = appendNum(d, f(h))
	d = append(d, "/Matrix["...)
	d = appendNums(d, f(m[0]), f(m[1]), f(m[2]), f(m[3]), f(m[4]), f(m[5]))
	d = append(d, "]/Resources"...)
	d = sp.res.appendDict(d)
	n := p.w.o.alloc()
	p.w.o.stream(n, d, sp.b, false)
	if p.pg.tiles == nil {
		p.pg.tiles = map[tileKey]int{}
	}
	p.pg.tiles[key] = n
	return n
}

// imagePattern returns a tiling pattern of an image pattern for a shape
// within the local bounds lb, 0 when it paints nothing. Along an axis that
// does not repeat, the step puts the other tiles beyond lb.
func (p *painter) imagePattern(ip gfx.ImagePattern, lb gfx.Rect) int {
	img := ip.Image
	iw, ih := img.Width(), img.Height()
	if iw == 0 || ih == 0 {
		return 0
	}
	inv, ok := ip.Transform.Invert()
	if !ok {
		return 0
	}
	xo := p.w.image(img, img.Bounds().RoundOut(), ip.Sampling)
	if xo == 0 {
		return 0
	}
	pb := inv.TransformRect(lb)
	w, h := float64(iw), float64(ih)
	xs, ys := w, h
	if !ip.Repeat.X() {
		xs = max(f(pb.X1), w-f(pb.X0), w) + w + 1
	}
	if !ip.Repeat.Y() {
		ys = max(f(pb.Y1), h-f(pb.Y0), h) + h + 1
	}
	m := p.def.Mul(p.ctm).Mul(ip.Transform)
	var res resources
	name := res.use(resXObject, xo)
	var c []byte
	c = fmt.Appendf(c, "q %d 0 0 %d 0 %d cm /%s Do Q\n", iw, -ih, ih, name)
	var d []byte
	d = append(d, "/Type/Pattern/PatternType 1/PaintType 1/TilingType 1/BBox[0 0 "...)
	d = appendNums(d, w, h)
	d = append(d, "]/XStep "...)
	d = appendNum(d, xs)
	d = append(d, "/YStep "...)
	d = appendNum(d, ys)
	d = append(d, "/Matrix["...)
	d = appendNums(d, f(m[0]), f(m[1]), f(m[2]), f(m[3]), f(m[4]), f(m[5]))
	d = append(d, "]/Resources"...)
	d = res.appendDict(d)
	n := p.w.o.alloc()
	p.w.o.stream(n, d, c, false)
	return n
}
