package raster

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"

	"github.com/kuronosu/tela/internal/fmath"
	"github.com/kuronosu/tela/internal/gfx"
)

// Gradients.
//
// A gradient shader maps the center of each device pixel back to the local
// space of the command (the inverse of the current transform), computes the
// gradient parameter t there and looks the color up in a ramp:
//
//   - linear: t is the projection of the point on Start→End, divided by the
//     squared length (CSS linear-gradient);
//   - radial: t = |(p - Center) / Radius|, the distance to the center
//     relative to an axis-aligned ellipse (CSS radial-gradient);
//   - conic: t = the angle of p - Center, measured from "up" (-Y) and
//     clockwise on screen, minus StartAngle, in turns, wrapped to [0, 1)
//     (CSS conic-gradient);
//   - focal (two-point conical): t is the largest root of
//     |p - c(t)| = r(t) with r(t) >= 0, where c(t) and r(t) interpolate
//     the focal and the end circle (the Canvas and COLRv1 definition). With
//     u = p - Focal, d = Center - Focal and dr = Radius - FocalRadius, the
//     equation is the quadratic a·t² - 2b·t + c = 0 with a = d·d - dr²,
//     b = u·d + FocalRadius·dr and c = u·u - FocalRadius²; a point without
//     a root with r(t) >= 0 is transparent (outside the cone).
//
// t below the first stop offset gives the first color, at or above the last
// offset the last color (pad). Under the reflect and repeat spread modes
// (linear, radial and focal gradients), t is first folded into [0, 1]:
// t - floor(t) repeats, and t - 2·floor(t/2), mirrored to 2 - u above 1,
// reflects; both are exact or correctly rounded operations. The map from device pixels to t is affine (an
// affine function feeding a distance or an angle for radial and conic), its
// coefficients are computed once per command in float64 with explicit
// rounding, and t is evaluated from the absolute pixel coordinates, never
// accumulated along a span, so region renders are bit-identical.
//
// # Ramps
//
// Between two consecutive stops with different offsets (a segment), colors
// are interpolated on premultiplied values in the gradient's color space
// (CSS Color 4, section 12.3; Oklab by default, ADR-023) and stored in a
// lookup table of 256 premultiplied RGBA8 entries, entry i holding the color
// at i/255 of the way through the segment. A pixel takes the entry nearest
// to its position, so the ramp error is at most half an entry: a 0-255
// channel change spread over a segment moves by about one 8-bit level per
// entry, which is the resolution of the output anyway; no dithering is
// applied. Stops at equal offsets form no segment, and the segment of a
// pixel is chosen by comparing t with the exact stop offsets, so hard stops
// stay perfectly sharp wherever they fall. The two ends of every segment
// are the stop colors exactly.
//
// Stop colors are extended sRGB (gfx.Color): they enter the interpolation
// unclipped and every ramp entry is clipped per channel, which is what
// Chromium does for out-of-gamut stops in both Oklab and sRGB.
//
// Ramps are computed with deterministic color arithmetic (fmath) and cached
// per Renderer (rampCache), keyed by the stops and the color space, so a
// warm Renderer does not rebuild or allocate them frame after frame.

// rampSize is the number of entries of a segment's lookup table.
const rampSize = 256

type gradKind uint8

const (
	gradLinear gradKind = iota
	gradRadial
	gradConic
	gradFocal
)

// gradShader shades linear, radial and conic gradients. With (X, Y) the
// device pixel center, p = a*X + b*Y + c and q likewise with the second set
// of coefficients:
//
//	linear: t = p
//	radial: t = sqrt(p² + q²)
//	conic:  t = atan2(p, -q) / 2π - start, wrapped to [0, 1)
//	focal:  the root t of the quadratic above, with u = (p, q)
type gradShader struct {
	kind       gradKind
	ramp       *ramp
	pa, pb, pc float64
	qa, qb, qc float64
	start      float64
	// focal: d = (dx, dy), dr, r0 = FocalRadius, r0dr = r0·dr, r0sq = r0²,
	// the quadratic's a, and whether every pixel has a root.
	dx, dy, dr     float64
	r0, r0dr, r0sq float64
	a              float64
	covers         bool
	spread         gfx.SpreadMode
}

func (g *gradShader) opaque() bool { return g.ramp.opaque && (g.kind != gradFocal || g.covers) }

func (g *gradShader) shadeSpan(x, y int, dst []uint8) {
	Y := float64(y) + 0.5
	p0 := float64(g.pb*Y) + g.pc
	q0 := float64(g.qb*Y) + g.qc
	rp := g.ramp
	n := len(dst) / 4
	switch g.kind {
	case gradLinear:
		if g.spread == gfx.SpreadPad {
			g.linearSpan(x, p0, dst)
			return
		}
		for i := 0; i < n; i++ {
			X := float64(x+i) + 0.5
			putPixel(dst[4*i:], rp.at(spreadT(float64(g.pa*X)+p0, g.spread)))
		}
	case gradRadial:
		for i := 0; i < n; i++ {
			X := float64(x+i) + 0.5
			u := float64(g.pa*X) + p0
			v := float64(g.qa*X) + q0
			t := math.Sqrt(float64(u*u) + float64(v*v))
			if g.spread != gfx.SpreadPad {
				t = spreadT(t, g.spread)
			}
			putPixel(dst[4*i:], rp.at(t))
		}
	case gradConic:
		for i := 0; i < n; i++ {
			X := float64(x+i) + 0.5
			u := float64(g.pa*X) + p0
			v := float64(g.qa*X) + q0
			// The angle from up (-Y), clockwise on screen (y down).
			t := float64(fmath.Atan2(u, -v)*(1/(2*math.Pi))) - g.start
			t -= math.Floor(t)
			putPixel(dst[4*i:], rp.at(t))
		}
	case gradFocal:
		for i := 0; i < n; i++ {
			X := float64(x+i) + 0.5
			u := float64(g.pa*X) + p0
			v := float64(g.qa*X) + q0
			d := dst[4*i : 4*i+4 : 4*i+4]
			t, ok := g.focalT(u, v)
			if !ok {
				d[0], d[1], d[2], d[3] = 0, 0, 0, 0
				continue
			}
			if g.spread != gfx.SpreadPad {
				t = spreadT(t, g.spread)
			}
			putPixel(d, rp.at(t))
		}
	}
}

func putPixel(d []uint8, c *[4]uint8) {
	binary.LittleEndian.PutUint32(d, binary.LittleEndian.Uint32(c[:]))
}

// minGradRun is the length from which finding a run costs less than its
// pixels.
const minGradRun = 12

// linearSpan is shadeSpan for a padded linear gradient. Along a row t is
// monotonic, its rounding included, so that the entry of the ramp is too: a
// run of pixels with one entry is filled at once. Its end is guessed from
// the inverse of t and corrected by the entries on both sides of it, which
// makes it exact. Shorter runs than minGradRun take the entries one
// by one.
func (g *gradShader) linearSpan(x int, p0 float64, dst []uint8) {
	rp, pa := g.ramp, g.pa
	n := len(dst) / 4
	at := func(i int) float64 { return float64(pa*(float64(x+i)+0.5)) + p0 }
	if pa == 0 && n > 0 {
		fillColor(dst, *rp.at(p0))
		return
	}
	if !(rp.steps*math.Abs(pa) < 1.0/minGradRun) {
		for i := 0; i < n; i++ {
			X := float64(x+i) + 0.5
			putPixel(dst[4*i:], rp.at(float64(pa*X)+p0))
		}
		return
	}
	k := rp.place(at(0))
	for i := 0; i < n; {
		// The pixel after the one where t leaves the entry k.
		e := n
		if g := float64((rp.end(k, pa > 0)-p0)/pa) - float64(x) + 0.5; g < float64(n) {
			e = max(int(max(g, 0)), i+1)
		}
		for e > i+1 && rp.place(at(e-1)) != k {
			e--
		}
		next := k
		for e < n {
			if next = rp.place(at(e)); next != k {
				break
			}
			e++
		}
		fillColor(dst[4*i:4*e], *rp.entry(k))
		i, k = e, next
	}
}

// spreadT folds the gradient parameter t into [0, 1] for the reflect and
// repeat spread modes. NaN and infinities give NaN, which the ramp paints
// with its first color.
func spreadT(t float64, s gfx.SpreadMode) float64 {
	switch s {
	case gfx.SpreadRepeat:
		return t - math.Floor(t)
	case gfx.SpreadReflect:
		// 2·floor(t/2) is exact, so the subtraction is the only rounding.
		u := t - float64(2*math.Floor(t*0.5))
		if u > 1 {
			u = 2 - u
		}
		return u
	}
	return t
}

// focalT returns the gradient parameter of the local point Focal + (u, v):
// the largest t with |(u, v) - t·d| = r0 + t·dr and r0 + t·dr >= 0. ok is
// false when there is none (outside the cone of a two-point gradient whose
// circles are not nested).
func (g *gradShader) focalT(u, v float64) (t float64, ok bool) {
	b := float64(u*g.dx) + float64(v*g.dy) + g.r0dr
	c := float64(u*u) + float64(v*v) - g.r0sq
	if g.a == 0 {
		// |d| = |dr|: the quadratic is linear, -2b·t + c = 0.
		if b == 0 {
			return 0, false
		}
		t = c / float64(2*b)
		return t, float64(t*g.dr)+g.r0 >= 0
	}
	disc := float64(b*b) - float64(g.a*c)
	if disc < 0 || math.IsNaN(disc) {
		return 0, false
	}
	// The roots (b ± √disc)/a, computed without cancellation: q/a and c/q
	// with q = b + sign(b)·√disc (their product is c/a).
	q := b + math.Copysign(math.Sqrt(disc), b)
	var t1, t2 float64
	if q != 0 {
		t1, t2 = q/g.a, c/q
	}
	hi, lo := max(t1, t2), min(t1, t2)
	switch {
	case float64(hi*g.dr)+g.r0 >= 0:
		return hi, true
	case float64(lo*g.dr)+g.r0 >= 0:
		return lo, true
	}
	return 0, false
}

// inverse is the inverse of a device transform, in float64: a local point
// is (a*X + c*Y + e, b*X + d*Y + f).
type inverse struct{ a, b, c, d, e, f float64 }

// invert returns the inverse of m. The products of its float32 entries are
// exact in float64, so the result does not depend on fused multiply-adds.
func invert(m gfx.Affine) (inverse, bool) {
	m0, m1, m2, m3, m4, m5 := float64(m[0]), float64(m[1]), float64(m[2]), float64(m[3]), float64(m[4]), float64(m[5])
	det := m0*m3 - m1*m2
	if det == 0 || math.IsNaN(det) || math.IsInf(det, 0) {
		return inverse{}, false
	}
	inv := inverse{
		a: m3 / det, b: -m1 / det, c: -m2 / det, d: m0 / det,
		e: (m2*m5 - m3*m4) / det, f: (m1*m4 - m0*m5) / det,
	}
	for _, v := range [6]float64{inv.a, inv.b, inv.c, inv.d, inv.e, inv.f} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return inverse{}, false
		}
	}
	return inv, true
}

// compose returns the coefficients (a, b, c) of the device-space affine
// function a*X + b*Y + c equal to the local function kx*x + ky*y + k0.
func (inv *inverse) compose(kx, ky, k0 float64) (a, b, c float64) {
	a = float64(kx*inv.a) + float64(ky*inv.b)
	b = float64(kx*inv.c) + float64(ky*inv.d)
	c = float64(kx*inv.e) + float64(ky*inv.f) + k0
	return a, b, c
}

// shaderFor returns the shader for paint under the current transform. The
// shaders are held by the Renderer, so selecting one does not allocate.
func (r *Renderer) shaderFor(p gfx.Paint) shader {
	switch p := p.(type) {
	case gfx.Color:
		return r.solidFor(p)
	case gfx.LinearGradient:
		inv, sh := r.gradientStart(p.Stops)
		if sh != nil {
			return sh
		}
		sx, sy := float64(p.Start.X), float64(p.Start.Y)
		dx, dy := float64(p.End.X)-sx, float64(p.End.Y)-sy
		l2 := float64(dx*dx) + float64(dy*dy)
		if !(l2 > 0) || math.IsInf(l2, 0) { // Start == End
			return r.solidFor(p.Stops[len(p.Stops)-1].Color)
		}
		g := r.gradient(gradLinear, p.Stops, p.Interp)
		g.spread = p.Spread
		kx, ky := dx/l2, dy/l2
		g.pa, g.pb, g.pc = inv.compose(kx, ky, -(float64(kx*sx) + float64(ky*sy)))
		return g
	case gfx.RadialGradient:
		inv, sh := r.gradientStart(p.Stops)
		if sh != nil {
			return sh
		}
		rx, ry := float64(p.Radius.X), float64(p.Radius.Y)
		if !(rx > 0 && ry > 0) {
			return r.solidFor(p.Stops[len(p.Stops)-1].Color)
		}
		g := r.gradient(gradRadial, p.Stops, p.Interp)
		g.spread = p.Spread
		g.pa, g.pb, g.pc = inv.compose(1/rx, 0, -float64(p.Center.X)/rx)
		g.qa, g.qb, g.qc = inv.compose(0, 1/ry, -float64(p.Center.Y)/ry)
		return g
	case gfx.ConicGradient:
		inv, sh := r.gradientStart(p.Stops)
		if sh != nil {
			return sh
		}
		g := r.gradient(gradConic, p.Stops, p.Interp)
		g.pa, g.pb, g.pc = inv.compose(1, 0, -float64(p.Center.X))
		g.qa, g.qb, g.qc = inv.compose(0, 1, -float64(p.Center.Y))
		g.start = float64(p.StartAngle) * (1 / (2 * math.Pi))
		return g
	case gfx.FocalGradient:
		inv, sh := r.gradientStart(p.Stops)
		if sh != nil {
			return sh
		}
		return r.focalShader(p, inv)
	case gfx.ImagePattern:
		return r.patternFor(p)
	case gfx.ListPattern:
		ip, ok := TileImage(p, r.ctm)
		if !ok {
			return r.solidFor(gfx.Transparent)
		}
		return r.patternFor(ip)
	case nil:
		panic("raster: nil paint in a display list")
	}
	panic(fmt.Sprintf("raster: %T paint is not implemented", p))
}

// focalShader sets up the shader of a two-point conical gradient (see the
// comment of gradShader). The Builder never stores equal circles; for them
// every pixel would be transparent.
func (r *Renderer) focalShader(p gfx.FocalGradient, inv inverse) shader {
	g := r.gradient(gradFocal, p.Stops, p.Interp)
	g.spread = p.Spread
	fx, fy := float64(p.Focal.X), float64(p.Focal.Y)
	g.pa, g.pb, g.pc = inv.compose(1, 0, -fx)
	g.qa, g.qb, g.qc = inv.compose(0, 1, -fy)
	r0 := max(float64(p.FocalRadius), 0)
	// Differences and squares of float32 values are exact in float64.
	g.dx, g.dy = float64(p.Center.X)-fx, float64(p.Center.Y)-fy
	g.dr = max(float64(p.Radius), 0) - r0
	g.r0, g.r0dr, g.r0sq = r0, float64(r0*g.dr), float64(r0*r0)
	dd := float64(g.dx*g.dx) + float64(g.dy*g.dy)
	drr := float64(g.dr * g.dr)
	g.a = dd - drr
	// When |d| < |dr| one circle contains the other and the circles of
	// large |t| contain every point: every pixel has a root. The margin
	// keeps rounding from claiming it at the boundary.
	g.covers = g.a < -1e-9*(dd+drr)
	return g
}

func (r *Renderer) solidFor(c gfx.Color) shader {
	r.solid = solidShader{premul8(c)}
	return &r.solid
}

// gradientStart handles the gradients that paint a single color: no stops
// (never stored by the Builder), one stop, or a transform that cannot be
// inverted (never stored either). Otherwise it returns the inverse of the
// current transform and a nil shader.
func (r *Renderer) gradientStart(stops []gfx.GradientStop) (inverse, shader) {
	switch len(stops) {
	case 0:
		return inverse{}, r.solidFor(gfx.Transparent)
	case 1:
		return inverse{}, r.solidFor(stops[0].Color)
	}
	inv, ok := invert(r.ctm)
	if !ok {
		return inv, r.solidFor(stops[len(stops)-1].Color)
	}
	return inv, nil
}

// gradient resets the Renderer's gradient shader with the ramp of stops.
func (r *Renderer) gradient(kind gradKind, stops []gfx.GradientStop, interp gfx.ColorSpace) *gradShader {
	g := &r.grad
	*g = gradShader{kind: kind, ramp: r.ramps.get(stops, interp)}
	return g
}

// ramp is the color lookup of one gradient; see the package comment above.
type ramp struct {
	stops  []gfx.GradientStop // cache key (a private copy)
	interp gfx.ColorSpace

	lo, hi      float64  // first and last stop offsets
	first, last [4]uint8 // pad colors
	segs        []rampSeg
	opaque      bool
	steps       float64 // entries per unit of t, at most
}

// rampSeg is the part of a ramp between two stops with offsets o0 < o1. The
// entry for t is round((t - o0) * 255 / (o1 - o0)), computed as
// t*scale + bias.
type rampSeg struct {
	o0          float64
	scale, bias float64
	lut         [rampSize][4]uint8
}

// place returns the entry of the ramp at t: i of the segment k is
// k*rampSize + i, the pad before the first is -1 and the one after the last
// len(segs)*rampSize. It does not decrease with t.
func (rp *ramp) place(t float64) int {
	if !(t >= rp.lo) { // also NaN
		return -1
	}
	segs := rp.segs
	if t >= rp.hi {
		return len(segs) * rampSize
	}
	k := 0
	if len(segs) > linearSegs {
		k = rp.search(t)
	}
	for k+1 < len(segs) && t >= segs[k+1].o0 {
		k++
	}
	s := &segs[k]
	i := int(float64(t*s.scale) + s.bias)
	return k*rampSize + min(max(i, 0), rampSize-1)
}

// linearSegs is how many segments are looked at one by one.
const linearSegs = 16

// search returns the segment of t, one of many: a repeated conic gradient has
// thousands.
func (rp *ramp) search(t float64) int {
	return max(sort.Search(len(rp.segs), func(i int) bool { return rp.segs[i].o0 > t })-1, 0)
}

// entry returns the premultiplied color of a place.
func (rp *ramp) entry(p int) *[4]uint8 {
	switch {
	case p < 0:
		return &rp.first
	case p >= len(rp.segs)*rampSize:
		return &rp.last
	}
	return &rp.segs[p/rampSize].lut[p%rampSize]
}

// at returns the premultiplied color at t: entry(place(t)).
func (rp *ramp) at(t float64) *[4]uint8 {
	if !(t >= rp.lo) { // also NaN
		return &rp.first
	}
	if t >= rp.hi {
		return &rp.last
	}
	segs := rp.segs
	k := 0
	if len(segs) > linearSegs {
		k = rp.search(t)
	}
	for k+1 < len(segs) && t >= segs[k+1].o0 {
		k++
	}
	s := &segs[k]
	i := int(float64(t*s.scale) + s.bias)
	return &s.lut[min(max(i, 0), rampSize-1)]
}

// end returns about where t leaves the place p as it grows, or as it
// decreases.
func (rp *ramp) end(p int, grows bool) float64 {
	n := len(rp.segs)
	switch {
	case p < 0:
		if grows {
			return rp.lo
		}
		return math.Inf(-1)
	case p >= n*rampSize:
		if grows {
			return math.Inf(1)
		}
		return rp.hi
	}
	k, i := p/rampSize, p%rampSize
	s := &rp.segs[k]
	switch {
	case !grows:
		return max(s.o0, (float64(i)-s.bias)/s.scale)
	case k+1 < n:
		return min(rp.segs[k+1].o0, (float64(i+1)-s.bias)/s.scale)
	}
	return min(rp.hi, (float64(i+1)-s.bias)/s.scale)
}

func (rp *ramp) matches(stops []gfx.GradientStop, interp gfx.ColorSpace) bool {
	if rp.interp != interp || len(rp.stops) != len(stops) {
		return false
	}
	for i := range stops {
		if rp.stops[i] != stops[i] {
			return false
		}
	}
	return true
}

// newRamp builds the ramp of normalized stops (gfx.NormalizeStops; at least
// two).
func newRamp(stops []gfx.GradientStop, interp gfx.ColorSpace) *ramp {
	n := len(stops)
	rp := &ramp{
		stops:  append([]gfx.GradientStop(nil), stops...),
		interp: interp,
		lo:     float64(stops[0].Offset),
		hi:     float64(stops[n-1].Offset),
		first:  premul8(stops[0].Color),
		last:   premul8(stops[n-1].Color),
		opaque: true,
	}
	for _, s := range stops {
		rp.opaque = rp.opaque && s.Color.Clamp().A >= 1
	}
	nseg := 0
	for k := 0; k+1 < n; k++ {
		if stops[k].Offset < stops[k+1].Offset {
			nseg++
		}
	}
	rp.segs = make([]rampSeg, 0, nseg)
	for k := 0; k+1 < n; k++ {
		s0, s1 := stops[k], stops[k+1]
		if !(s0.Offset < s1.Offset) {
			continue
		}
		o0, o1 := float64(s0.Offset), float64(s1.Offset)
		scale := (rampSize - 1) / (o1 - o0)
		rp.steps = max(rp.steps, scale)
		rp.segs = append(rp.segs, rampSeg{o0: o0, scale: scale, bias: 0.5 - float64(o0*scale)})
		seg := &rp.segs[len(rp.segs)-1]
		a, b := newInterpColor(s0.Color, interp), newInterpColor(s1.Color, interp)
		seg.lut[0] = premul8(s0.Color)
		seg.lut[rampSize-1] = premul8(s1.Color)
		for i := 1; i < rampSize-1; i++ {
			seg.lut[i] = mixColor(&a, &b, float64(i)/(rampSize-1), interp)
		}
	}
	return rp
}

// rampCache keeps the ramps of the last gradients a Renderer has drawn.
type rampCache struct {
	entries [32]*ramp
	next    int
	segs    int // of the entries
}

// maxRampSegs bounds the segments that a rampCache keeps, of 1 KB each (the
// last ramp may have more).
const maxRampSegs = 1 << 14

func (c *rampCache) drop(i int) {
	if e := c.entries[i]; e != nil {
		c.segs -= len(e.segs)
		c.entries[i] = nil
	}
}

func (c *rampCache) get(stops []gfx.GradientStop, interp gfx.ColorSpace) *ramp {
	for _, e := range c.entries {
		if e != nil && e.matches(stops, interp) {
			return e
		}
	}
	e := newRamp(stops, interp)
	n := len(c.entries)
	c.drop(c.next)
	c.entries[c.next] = e
	c.next = (c.next + 1) % n
	c.segs += len(e.segs)
	for i := 0; i < n-1 && c.segs > maxRampSegs; i++ { // the oldest first
		c.drop((c.next + i) % n)
	}
	return e
}

// interpColor is a stop color in the interpolation space, premultiplied:
// v holds the three color components times alpha.
type interpColor struct {
	v [3]float64
	a float64
}

// The color components are not clamped: stop colors are extended sRGB
// (gfx.ColorSpace) and only the interpolated pixels are clipped, in
// mixColor. Alpha is clamped to [0, 1].
func newInterpColor(c gfx.Color, space gfx.ColorSpace) interpColor {
	r, g, b, a := float64(c.R), float64(c.G), float64(c.B), clamp01(float64(c.A))
	if space == gfx.InterpOklab {
		r, g, b = linearToOklab(srgbToLinear(r), srgbToLinear(g), srgbToLinear(b))
	}
	return interpColor{v: [3]float64{float64(r * a), float64(g * a), float64(b * a)}, a: a}
}

// mixColor returns the premultiplied RGBA8 color at u in [0, 1] between a
// and b, interpolated on premultiplied components (CSS Color 4, section
// 12.3) and converted back to sRGB, clipped per channel to [0, 1] (for
// premultiplied components, to [0, alpha]).
func mixColor(a, b *interpColor, u float64, space gfx.ColorSpace) [4]uint8 {
	lerp := func(x, y float64) float64 { return x + float64((y-x)*u) }
	alpha := lerp(a.a, b.a)
	if !(alpha > 0) {
		return [4]uint8{}
	}
	v0, v1, v2 := lerp(a.v[0], b.v[0]), lerp(a.v[1], b.v[1]), lerp(a.v[2], b.v[2])
	a8 := unit8(alpha)
	var r, g, bl float64
	if space == gfx.InterpOklab {
		lr, lg, lb := oklabToLinear(v0/alpha, v1/alpha, v2/alpha)
		r, g, bl = linearToSRGB(lr), linearToSRGB(lg), linearToSRGB(lb)
		r, g, bl = float64(clamp01(r)*alpha), float64(clamp01(g)*alpha), float64(clamp01(bl)*alpha)
	} else {
		// unit8 clips negative components to 0.
		r, g, bl = min(v0, alpha), min(v1, alpha), min(v2, alpha)
	}
	// Premultiplied channels never exceed alpha, even after rounding.
	return [4]uint8{min(unit8(r), a8), min(unit8(g), a8), min(unit8(bl), a8), a8}
}

// Color space conversions with the CSS Color 4 matrices (the ones of
// gfx/color.go), evaluated with explicit rounding and fmath so that they are
// the same on every architecture.
var (
	srgbToXYZ = [3][3]float64{
		{0.41239079926595934, 0.357584339383878, 0.1804807884018343},
		{0.21263900587151027, 0.715168678767756, 0.07219231536073371},
		{0.01933081871559182, 0.11919477979462598, 0.9505321522496607},
	}
	xyzToSRGB = [3][3]float64{
		{3.2409699419045226, -1.537383177570094, -0.4986107602930034},
		{-0.9692436362808796, 1.8759675015077202, 0.04155505740717559},
		{0.05563007969699366, -0.20397695888897652, 1.0569715142428786},
	}
	xyzToLMS = [3][3]float64{
		{0.8190224379967030, 0.3619062600528904, -0.1288737815209879},
		{0.0329836539323885, 0.9292868615863434, 0.0361446663506424},
		{0.0481771893596242, 0.2642395317527308, 0.6335478284694309},
	}
	lmsToXYZ = [3][3]float64{
		{1.2268798758459243, -0.5578149944602171, 0.2813910456659647},
		{-0.0405757452148008, 1.1122868032803170, -0.0717110580655164},
		{-0.0763729366746601, -0.4214933324022432, 1.5869240198367816},
	}
	lmsToOklab = [3][3]float64{
		{0.2104542683093140, 0.7936177747023054, -0.0040720430116193},
		{1.9779985324311684, -2.4285922420485799, 0.4505937096174110},
		{0.0259040424655478, 0.7827717124575296, -0.8086757549230774},
	}
	oklabToLMS = [3][3]float64{
		{1.0000000000000000, 0.3963377773761749, 0.2158037573099136},
		{1.0000000000000000, -0.1055613458156586, -0.0638541728258133},
		{1.0000000000000000, -0.0894841775298119, -1.2914855480194092},
	}
	linToLMS = matMul(xyzToLMS, srgbToXYZ)
	lmsToLin = matMul(xyzToSRGB, lmsToXYZ)
)

func matMul(a, b [3][3]float64) (m [3][3]float64) {
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			m[i][j] = float64(a[i][0]*b[0][j]) + float64(a[i][1]*b[1][j]) + float64(a[i][2]*b[2][j])
		}
	}
	return m
}

func matVec(m *[3][3]float64, x, y, z float64) (float64, float64, float64) {
	return float64(m[0][0]*x) + float64(m[0][1]*y) + float64(m[0][2]*z),
		float64(m[1][0]*x) + float64(m[1][1]*y) + float64(m[1][2]*z),
		float64(m[2][0]*x) + float64(m[2][1]*y) + float64(m[2][2]*z)
}

func linearToOklab(r, g, b float64) (float64, float64, float64) {
	l, m, s := matVec(&linToLMS, r, g, b)
	return matVec(&lmsToOklab, fmath.Cbrt(l), fmath.Cbrt(m), fmath.Cbrt(s))
}

func oklabToLinear(l, a, b float64) (float64, float64, float64) {
	l_, m_, s_ := matVec(&oklabToLMS, l, a, b)
	return matVec(&lmsToLin, l_*l_*l_, m_*m_*m_, s_*s_*s_)
}

// srgbToLinear and linearToSRGB are the transfer functions of sRGB,
// symmetrical around zero (CSS Color 4); values outside [0, 1] give values
// outside [0, 1] (clipped by the caller).
func srgbToLinear(v float64) float64 { return gfx.SRGBToLinear64(v) }
func linearToSRGB(v float64) float64 { return gfx.LinearToSRGB64(v) }
