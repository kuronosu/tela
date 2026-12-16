// Copyright 2022 the Resvg Authors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// positionsOnPath is modeled on usvg 0.51's text/layout.rs
// (resolve_clusters_positions_path); the path measure is Tela's. See
// THIRD_PARTY.md.

package svg

import (
	"math"
	"sort"

	"github.com/kuronosu/tela/internal/fmath"
	"github.com/kuronosu/tela/internal/gfx"
)

// Text on a path: arc lengths of a gfx path and the point and direction at
// a distance along it. Lines are measured exactly; curves (as cubics) by
// Gauss-Legendre quadrature of their speed over pieces of their parameter,
// which is exact to far below a pixel at any size a path is drawn. The
// arithmetic is fusion-safe (ADR-041).

// pathSeg is one segment of a measured path: a cubic (p0..p3), or a line
// when line is set.
type pathSeg struct {
	p      [4][2]float64
	line   bool
	start  float64   // the length of the path before it
	length float64   // its length
	cum    []float64 // curves: the length at the end of each piece
}

// measured is a path ready to be walked along.
type measured struct {
	segs  []pathSeg
	total float64
}

// gauss5 are the nodes and weights of 5-point Gauss-Legendre quadrature on
// [-1, 1].
var gauss5 = [5][2]float64{
	{0, 0.5688888888888889},
	{-0.5384693101056831, 0.47862867049936647},
	{0.5384693101056831, 0.47862867049936647},
	{-0.906179845938664, 0.23692688505618908},
	{0.906179845938664, 0.23692688505618908},
}

// deriv returns the derivative of the cubic s at t.
func (s *pathSeg) deriv(t float64) (float64, float64) {
	u := 1 - t
	a, b, c := float64(3*u*u), float64(6*u*t), float64(3*t*t)
	dx := float64(a*(s.p[1][0]-s.p[0][0])) + float64(b*(s.p[2][0]-s.p[1][0])) + float64(c*(s.p[3][0]-s.p[2][0]))
	dy := float64(a*(s.p[1][1]-s.p[0][1])) + float64(b*(s.p[2][1]-s.p[1][1])) + float64(c*(s.p[3][1]-s.p[2][1]))
	return dx, dy
}

// eval returns the point of the cubic s at t.
func (s *pathSeg) eval(t float64) (float64, float64) {
	u := 1 - t
	a, b, c, d := float64(u*u)*u, float64(float64(3*u)*u)*t, float64(float64(3*u)*t)*t, float64(t*t)*t
	x := float64(a*s.p[0][0]) + float64(b*s.p[1][0]) + float64(c*s.p[2][0]) + float64(d*s.p[3][0])
	y := float64(a*s.p[0][1]) + float64(b*s.p[1][1]) + float64(c*s.p[2][1]) + float64(d*s.p[3][1])
	return x, y
}

// arc returns the length of the cubic s between t0 and t1.
func (s *pathSeg) arc(t0, t1 float64) float64 {
	h := (t1 - t0) / 2
	m := (t0 + t1) / 2
	var sum float64
	for _, g := range gauss5 {
		dx, dy := s.deriv(m + float64(h*g[0]))
		sum += float64(g[1] * math.Sqrt(float64(dx*dx)+float64(dy*dy)))
	}
	return float64(sum * h)
}

// measure returns p's segments with their lengths; closes are lines to the
// start of their subpath. Paths of more than maxPathLength segments are
// measured up to there.
func measure(p gfx.Path) *measured {
	m := &measured{}
	var start, cur [2]float64
	pt := func(q gfx.Point) [2]float64 { return [2]float64{float64(q.X), float64(q.Y)} }
	add := func(s pathSeg) {
		if len(m.segs) >= maxPathLength {
			return
		}
		s.start = m.total
		if s.line {
			s.length = math.Hypot(s.p[3][0]-s.p[0][0], s.p[3][1]-s.p[0][1])
		} else {
			poly := 0.0
			for i := 0; i < 3; i++ {
				poly += math.Hypot(s.p[i+1][0]-s.p[i][0], s.p[i+1][1]-s.p[i][1])
			}
			n := int(min(max(math.Ceil(poly/4), 8), 256))
			if !(poly < math.Inf(1)) {
				n = 8
			}
			s.cum = make([]float64, n)
			var acc float64
			for k := 0; k < n; k++ {
				acc += s.arc(float64(k)/float64(n), float64(k+1)/float64(n))
				s.cum[k] = acc
			}
			s.length = acc
		}
		m.total += s.length
		m.segs = append(m.segs, s)
	}
	for el := range p.Elements() {
		switch el.Verb {
		case gfx.MoveTo:
			start = pt(el.Pts[0])
			cur = start
		case gfx.LineTo:
			q := pt(el.Pts[0])
			add(pathSeg{p: [4][2]float64{cur, cur, q, q}, line: true})
			cur = q
		case gfx.QuadTo:
			c, q := pt(el.Pts[0]), pt(el.Pts[1])
			// The cubic of a quadratic.
			c1 := [2]float64{cur[0] + float64(2*(c[0]-cur[0]))/3, cur[1] + float64(2*(c[1]-cur[1]))/3}
			c2 := [2]float64{q[0] + float64(2*(c[0]-q[0]))/3, q[1] + float64(2*(c[1]-q[1]))/3}
			add(pathSeg{p: [4][2]float64{cur, c1, c2, q}})
			cur = q
		case gfx.CubicTo:
			q := pt(el.Pts[2])
			add(pathSeg{p: [4][2]float64{cur, pt(el.Pts[0]), pt(el.Pts[1]), q}})
			cur = q
		case gfx.Close:
			add(pathSeg{p: [4][2]float64{cur, cur, start, start}, line: true})
			cur = start
		}
	}
	return m
}

// measureWork is the work of measuring a point of a path (budget.go).
const measureWork = 1024

// pathLength returns the length of p.
func pathLength(p gfx.Path) float32 { return float32(measure(p).total) }

// at returns the point at distance off along the path and the direction
// of the path there, in degrees; ok is false outside the path.
func (m *measured) at(off float64) (x, y, angle float32, ok bool) {
	if !(off >= 0) || off > m.total || len(m.segs) == 0 {
		return 0, 0, 0, false
	}
	i := sort.Search(len(m.segs), func(i int) bool { return m.segs[i].start+m.segs[i].length >= off })
	if i == len(m.segs) {
		i = len(m.segs) - 1
	}
	s := &m.segs[i]
	d := min(max(off-s.start, 0), s.length)
	var px, py, dx, dy float64
	if s.line {
		t := 0.0
		if s.length > 0 {
			t = d / s.length
		}
		px = s.p[0][0] + float64(t*(s.p[3][0]-s.p[0][0]))
		py = s.p[0][1] + float64(t*(s.p[3][1]-s.p[0][1]))
		dx, dy = s.p[3][0]-s.p[0][0], s.p[3][1]-s.p[0][1]
	} else {
		n := len(s.cum)
		k := sort.SearchFloat64s(s.cum, d)
		if k >= n {
			k = n - 1
		}
		t0, t1 := float64(k)/float64(n), float64(k+1)/float64(n)
		base := 0.0
		if k > 0 {
			base = s.cum[k-1]
		}
		// Bisection for the parameter whose arc length is d.
		lo, hi := t0, t1
		for it := 0; it < 40; it++ {
			mid := (lo + hi) / 2
			if base+s.arc(t0, mid) < d {
				lo = mid
			} else {
				hi = mid
			}
		}
		t := (lo + hi) / 2
		px, py = s.eval(t)
		dx, dy = s.deriv(t)
		if dx == 0 && dy == 0 {
			dx, dy = s.p[3][0]-s.p[0][0], s.p[3][1]-s.p[0][1]
		}
	}
	angle = float32(fmath.Atan2(dy, dx) * 180 / math.Pi)
	return float32(px), float32(py), angle, true
}

// positionsOnPath places the clusters of a chunk along its path (usvg's
// resolve_clusters_positions_path) and returns where the next chunk starts.
func (c *conv) positionsOnPath(d *textDesc, ch *chunk, clusters []tcluster) (float32, float32) {
	shifts, _, _ := relativeShifts(d, ch, clusters)
	m := ch.path.m
	var chunkOff float32
	if !d.vertical {
		chunkOff = ch.x
	} else {
		chunkOff = ch.y
	}
	var length float32
	for i := range clusters {
		length += clusters[i].advance
	}
	start := float32(chunkOff+ch.path.startOffset) + anchorOffset(ch.anchor, length)
	var lastX, lastY float32
	adv := start
	// The baseline of each span, once.
	baselines := map[*tspan]float32{}
	baseline := func(sp *tspan) float32 {
		b, ok := baselines[sp]
		if !ok {
			b = baselineOf(sp, c.primaryFace(sp), d.vertical)
			baselines[sp] = b
		}
		return b
	}
	for i := range clusters {
		cl := &clusters[i]
		half := cl.width / 2
		off := float64(adv+shifts[i][0]) + float64(half)
		adv += cl.advance
		x, y, angle, ok := m.at(off)
		if !ok {
			cl.visible = false
			continue
		}
		cl.relShift = true
		orig := cl.t
		cl.t = gfx.Translate(x-half, y).Mul(gfx.RotateAbout(deg2rad(angle), gfx.Pt(half, 0)))
		var shift float32
		if sp := ch.spanAt(cl.byteIdx); sp != nil {
			shift = -baseline(sp)
		}
		if dy := shifts[i][1]; dy != 0 || shift != 0 {
			cl.t = cl.t.Mul(gfx.Translate(0, dy-shift))
		}
		if cp := ch.cp0 + cl.cp; cp < len(d.pos) && d.pos[cp].hasRotate && d.pos[cp].rotate != 0 {
			cl.t = cl.t.Mul(gfx.Rotate(deg2rad(d.pos[cp].rotate)))
		}
		cl.t = cl.t.Mul(orig)
		lastX, lastY = x+cl.advance, y
	}
	return lastX, lastY
}
