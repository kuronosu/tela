// Copyright 2006 The Android Open Source Project
// Copyright 2020 Yevhenii Reizner
// SPDX-License-Identifier: BSD-3-Clause
//
// Ported from tiny-skia-path 0.11.4 (stroker.rs: check_cubic_linear,
// cubic_in_line, check_quad_linear, quad_in_line, pt_to_line;
// path_geometry.rs: find_cubic_max_curvature, formulate_f1_dot_f2,
// solve_cubic_poly, find_quad_max_curvature), a port of Skia's
// SkStroke.cpp and SkGeometry.cpp.

package svg

import (
	"math"

	"github.com/kuronosu/tela/internal/fmath"
	"github.com/kuronosu/tela/internal/gfx"
)

// Curves stroked as lines (Skia's stroker, which Chromium and resvg use):
// a quadratic or cubic whose control points lie within a hair of the line
// through its outermost points is stroked as straight lines through its
// points of maximum curvature. Its ends then take the direction of those
// lines, not the curve's own tangent there (a control point 0.1 from the
// end point of a 160 long curve turns the end; Skia's joins and caps
// ignore it). strokeLinear returns the path to stroke: p itself when it
// has no such curve. The arithmetic is float32 like tiny-skia's, with
// explicit rounding of products (ADR-041).
func strokeLinear(p gfx.Path) (gfx.Path, bool) {
	found := false
	for s := range p.Segments() {
		if s.Verb == gfx.QuadTo && quadInLine([3]gfx.Point{s.P[0], s.P[1], s.P[2]}) ||
			s.Verb == gfx.CubicTo && cubicInLine([4]gfx.Point{s.P[0], s.P[1], s.P[2], s.P[3]}) {
			found = true
			break
		}
	}
	if !found {
		return p, false
	}
	var out gfx.Path
	for s := range p.Segments() {
		switch s.Verb {
		case gfx.MoveTo:
			out.MoveTo(s.P[0])
		case gfx.LineTo:
			out.LineTo(s.P[1])
		case gfx.QuadTo:
			q := [3]gfx.Point{s.P[0], s.P[1], s.P[2]}
			if !quadInLine(q) {
				out.QuadTo(s.P[1], s.P[2])
				continue
			}
			if t := quadMaxCurvature(q); t > 0 && t < 1 {
				out.LineTo(evalQuad(q, t))
			}
			out.LineTo(s.P[2])
		case gfx.CubicTo:
			c := [4]gfx.Point{s.P[0], s.P[1], s.P[2], s.P[3]}
			if !cubicInLine(c) {
				out.CubicTo(s.P[1], s.P[2], s.P[3])
				continue
			}
			var ts [3]float32
			for _, t := range cubicMaxCurvature(c, ts[:0]) {
				if t <= 0 || t >= 1 {
					continue
				}
				if r := evalCubic(c, t); r != c[0] && r != c[3] {
					out.LineTo(r)
				}
			}
			out.LineTo(s.P[3])
		case gfx.Close:
			out.Close()
		}
	}
	return out, true
}

func mul32(a, b float32) float32 { return float32(a * b) }

// ptToLine returns the squared distance from pt to the segment a b.
func ptToLine(pt, a, b gfx.Point) float32 {
	dx, dy := b.X-a.X, b.Y-a.Y
	ax, ay := pt.X-a.X, pt.Y-a.Y
	numer := mul32(dx, ax) + mul32(dy, ay)
	denom := mul32(dx, dx) + mul32(dy, dy)
	t := numer / denom
	if t >= 0 && t <= 1 {
		hx := mul32(a.X, 1-t) + mul32(b.X, t)
		hy := mul32(a.Y, 1-t) + mul32(b.Y, t)
		ex, ey := hx-pt.X, hy-pt.Y
		return mul32(ex, ex) + mul32(ey, ey)
	}
	return mul32(ax, ax) + mul32(ay, ay)
}

func absMax(d gfx.Point) float32 {
	return max(float32(math.Abs(float64(d.X))), float32(math.Abs(float64(d.Y))))
}

func sub(a, b gfx.Point) gfx.Point { return gfx.Pt(a.X-b.X, a.Y-b.Y) }

// degenerate reports a vector that cannot be normalized.
func degenerate(v gfx.Point) bool {
	l := math.Sqrt(float64(mul32(v.X, v.X) + mul32(v.Y, v.Y)))
	return !(l > 0) || math.IsInf(l, 0)
}

// quadInLine reports whether the inside point of q is close to the line
// through its outermost points (a quad whose control point is degenerate
// counts as a line too).
func quadInLine(q [3]gfx.Point) bool {
	if degenerate(sub(q[1], q[0])) || degenerate(sub(q[2], q[1])) {
		return true
	}
	ptMax := float32(-1)
	o1, o2 := 0, 0
	for i := 0; i < 2; i++ {
		for j := i + 1; j < 3; j++ {
			if m := absMax(sub(q[j], q[i])); ptMax < m {
				o1, o2, ptMax = i, j, m
			}
		}
	}
	mid := o1 ^ o2 ^ 3
	return ptToLine(q[mid], q[o1], q[o2]) <= mul32(mul32(ptMax, ptMax), 0.000005)
}

// cubicInLine reports whether both inside points of c are close to the
// line through its outermost points (or two of its three vectors are
// degenerate).
func cubicInLine(c [4]gfx.Point) bool {
	n := 0
	for i := 0; i < 3; i++ {
		if degenerate(sub(c[i+1], c[i])) {
			n++
		}
	}
	if n >= 2 {
		return true
	}
	ptMax := float32(-1)
	o1, o2 := 0, 0
	for i := 0; i < 3; i++ {
		for j := i + 1; j < 4; j++ {
			if m := absMax(sub(c[j], c[i])); ptMax < m {
				o1, o2, ptMax = i, j, m
			}
		}
	}
	mid1 := (1 + (2 >> o2)) >> o1
	mid2 := o1 ^ o2 ^ mid1
	slop := mul32(mul32(ptMax, ptMax), 0.00001)
	return ptToLine(c[mid1], c[o1], c[o2]) <= slop && ptToLine(c[mid2], c[o1], c[o2]) <= slop
}

func quadMaxCurvature(q [3]gfx.Point) float32 {
	ax, ay := q[1].X-q[0].X, q[1].Y-q[0].Y
	bx, by := q[0].X-q[1].X-q[1].X+q[2].X, q[0].Y-q[1].Y-q[1].Y+q[2].Y
	numer := -(mul32(ax, bx) + mul32(ay, by))
	denom := mul32(bx, bx) + mul32(by, by)
	if numer <= 0 {
		return 0
	}
	if numer >= denom {
		return 1
	}
	return numer / denom
}

func evalQuad(q [3]gfx.Point, t float32) gfx.Point {
	f := func(a, b, c float32) float32 {
		// (a - 2b + c) t² + 2(b - a) t + a
		A := a - 2*b + c
		B := 2 * (b - a)
		return mul32(mul32(A, t)+B, t) + a
	}
	return gfx.Pt(f(q[0].X, q[1].X, q[2].X), f(q[0].Y, q[1].Y, q[2].Y))
}

func evalCubic(c [4]gfx.Point, t float32) gfx.Point {
	f := func(p0, p1, p2, p3 float32) float32 {
		// ((A t + B) t + C) t + D with A = p3 + 3(p1 - p2) - p0,
		// B = 3(p2 - 2 p1 + p0), C = 3(p1 - p0), D = p0
		A := p3 + mul32(3, p1-p2) - p0
		B := mul32(3, p2-2*p1+p0)
		C := mul32(3, p1-p0)
		return mul32(mul32(mul32(A, t)+B, t)+C, t) + p0
	}
	return gfx.Pt(f(c[0].X, c[1].X, c[2].X, c[3].X), f(c[0].Y, c[1].Y, c[2].Y, c[3].Y))
}

// f1DotF2 returns the coefficients, in one coordinate, of the dot product
// of the first and second derivatives of the cubic.
func f1DotF2(p0, p1, p2, p3 float32) [4]float32 {
	a := p1 - p0
	b := p2 - 2*p1 + p0
	c := p3 + mul32(3, p1-p2) - p0
	return [4]float32{mul32(c, c), mul32(3*b, c), mul32(2*b, b) + mul32(c, a), mul32(a, b)}
}

// cubicMaxCurvature appends the t in [0, 1] where the curvature of c is
// at a maximum, in increasing order.
func cubicMaxCurvature(c [4]gfx.Point, ts []float32) []float32 {
	x := f1DotF2(c[0].X, c[1].X, c[2].X, c[3].X)
	y := f1DotF2(c[0].Y, c[1].Y, c[2].Y, c[3].Y)
	for i := range x {
		x[i] += y[i]
	}
	return solveCubicPoly(x, ts)
}

const nearlyZero = 1.0 / (1 << 12)

func clamp01(v float32) float32 { return min(max(v, 0), 1) }

// solveCubicPoly appends the roots in [0, 1] of k[0]t³ + k[1]t² + k[2]t +
// k[3], distinct and in increasing order.
func solveCubicPoly(k [4]float32, ts []float32) []float32 {
	if math.Abs(float64(k[0])) <= nearlyZero {
		return unitQuadRoots(k[1], k[2], k[3], ts)
	}
	inva := 1 / k[0]
	a, b, c := mul32(k[1], inva), mul32(k[2], inva), mul32(k[3], inva)
	q := (mul32(a, a) - mul32(b, 3)) / 9
	r := (mul32(mul32(2*a, a), a) - mul32(mul32(9*a, b), 1) + mul32(27, c)) / 54
	q3 := mul32(mul32(q, q), q)
	r2q3 := mul32(r, r) - q3
	adiv3 := a / 3
	if r2q3 < 0 {
		x := float64(min(max(r/float32(math.Sqrt(float64(q3))), -1), 1))
		theta := float32(fmath.Atan2(math.Sqrt(1-float64(x*x)), x)) // acos
		neg2rootq := -2 * float32(math.Sqrt(float64(q)))
		cos := func(v float32) float32 { _, c := fmath.Sincos(float64(v)); return float32(c) }
		t := [3]float32{
			clamp01(mul32(neg2rootq, cos(theta/3)) - adiv3),
			clamp01(mul32(neg2rootq, cos((theta+2*math.Pi)/3)) - adiv3),
			clamp01(mul32(neg2rootq, cos((theta-2*math.Pi)/3)) - adiv3),
		}
		// Sort and drop duplicates.
		if t[0] > t[1] {
			t[0], t[1] = t[1], t[0]
		}
		if t[1] > t[2] {
			t[1], t[2] = t[2], t[1]
		}
		if t[0] > t[1] {
			t[0], t[1] = t[1], t[0]
		}
		n := 3
		if t[1] == t[2] {
			n = 2
		}
		if t[0] == t[1] {
			n = 1
		}
		return append(ts, t[:n]...)
	}
	A := float32(math.Abs(float64(r))) + float32(math.Sqrt(float64(r2q3)))
	A = float32(fmath.Cbrt(float64(A)))
	if r > 0 {
		A = -A
	}
	if A != 0 {
		A += q / A
	}
	return append(ts, clamp01(A-adiv3))
}

// unitQuadRoots appends the roots in (0, 1) of a t² + b t + c.
func unitQuadRoots(a, b, c float32, ts []float32) []float32 {
	if a == 0 {
		if r, ok := validUnitDivide(-c, b); ok {
			ts = append(ts, r)
		}
		return ts
	}
	dr := float64(mul32(b, b)) - float64(mul32(mul32(4, a), c))
	if dr < 0 {
		return ts
	}
	d := float32(math.Sqrt(dr))
	if math.IsNaN(float64(d)) || math.IsInf(float64(d), 0) {
		return ts
	}
	var q float32
	if b < 0 {
		q = -(b - d) / 2
	} else {
		q = -(b + d) / 2
	}
	n := len(ts)
	if r, ok := validUnitDivide(q, a); ok {
		ts = append(ts, r)
	}
	if r, ok := validUnitDivide(c, q); ok {
		ts = append(ts, r)
	}
	if len(ts)-n == 2 {
		if ts[n] > ts[n+1] {
			ts[n], ts[n+1] = ts[n+1], ts[n]
		} else if ts[n] == ts[n+1] {
			ts = ts[:n+1]
		}
	}
	return ts
}

// validUnitDivide returns numer/denom when it lies in (0, 1).
func validUnitDivide(numer, denom float32) (float32, bool) {
	if numer < 0 {
		numer, denom = -numer, -denom
	}
	if denom == 0 || numer == 0 || numer >= denom {
		return 0, false
	}
	r := numer / denom
	if math.IsNaN(float64(r)) || r == 0 {
		return 0, false
	}
	return r, true
}
