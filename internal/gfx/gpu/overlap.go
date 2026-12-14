package gpu

import (
	"math"
	"math/bits"
	"slices"

	"github.com/kuronosu/tela/internal/gfx"
)

// The boundary of what a path covers, for the shapes that are not one
// monotone polygon (ADR-333): stars, rings, polylines and dashes stroked,
// glyphs drawn as paths.
//
// The shader sums, per pixel, the signed areas right of a shape's edges:
// the integral of the winding number over the pixel. Where contours cross
// or nest, a pixel sees more windings than 0 and one of magnitude 1, and
// the integral is not the area of the part inside the fill rule, which the
// rasterizer covers (the union, ADR-325). The edges given to the shader
// are therefore not the path's but those of the union's boundary: the
// parts of the path's edges with the inside of the rule on one side and
// the outside on the other, each oriented so that the inside is on the
// same hand. Their winding is 1 inside the union and 0 outside, so their
// integral over any pixel is the area of the pixel the union covers,
// under either rule.
//
// The polygons are those of edges.go, on the rasterizer's grid, and the
// analysis is exact: integers, with the rationals of crossings compared in
// 128 bits. The edges of every contour are met by a sweep along y; where
// two meet, both are cut there. A contour is cut into chains between its
// cuts (or is one chain when nothing meets it); along a chain the
// windings on either side do not change, since no edge crosses it. A ray
// from one point of a chain, at a height halfway between two grid lines
// (where no vertex lies), gives the winding left of it; the chain bounds
// the union when the rule is inside on one side and outside on the other,
// and is kept, turned the right way. A chain too short to hold such a
// height (between crossings less than a grid step apart) casts its ray in
// float64, with a margin far above its error, or sends the shape to the
// atlas. The points where chains end are rationals rounded to float64: the
// boundary closes within 1e-9 pixel.
//
// Where two edges lie along one line going opposite ways (a seam: a
// canvas ring drawn without a moveTo between its arcs, a polygon that
// turns back), the part they share bounds nothing and both are dropped.
// Paths with edges along one line the same way (a contour drawn twice), or
// with too many crossings, go through the atlas.

// maxUnionCuts bounds the cuts of a shape: one whose edges meet more often (a
// scribble that crosses itself everywhere) goes through the atlas.
const maxUnionCuts = 2048

// unionSize bounds the width and height of the polygons, on the grid:
// with coordinates up to it the products of rayX fit in 64 bits.
const unionSize = (maxEdgeShape + 2) << 8

// maxUnionWork bounds the pairs of edges the sweep of a shape tests, and
// the edges its rays test (chains times edges): a few milliseconds.
const maxUnionWork = 1 << 22

// uEdge is an edge of the polygons, on the grid relative to the corner of
// their box, so that the products of the analysis fit in 64 bits.
type uEdge struct {
	ax, ay, bx, by         int64
	xmin, xmax, ymin, ymax int64
	next, prev             int32 // the edges around it in its contour
}

// uCut is a point where an edge meets another: at t = n/d of the edge
// (0 <= n < d: a meeting at the end of an edge is a cut at the start of
// the next one), and the point, on the grid relative to the corner.
type uCut struct {
	edge int32
	n, d int64
	x, y float64
}

// uPoint is a point of a chain, and the edge from it to the next one.
type uPoint struct {
	x, y float64
	edge int32
}

// unionScratch is what union works with.
type unionScratch struct {
	edges  []uEdge
	order  []int32
	active []int32
	cuts   []uCut
	chain  []uPoint
}

// cross returns the cross product of (ax, ay) and (bx, by).
func cross(ax, ay, bx, by int64) int64 { return ax*by - ay*bx }

// tLess reports whether n1/d1 < n2/d2, for 0 <= n and 0 < d below 2^62.
func tLess(n1, d1, n2, d2 int64) bool {
	h1, l1 := bits.Mul64(uint64(n1), uint64(d2))
	h2, l2 := bits.Mul64(uint64(n2), uint64(d1))
	return h1 < h2 || h1 == h2 && l1 < l2
}

// union finds the boundary of the part of the polygons of s (s.pts, its
// contours from s.cont) inside rule, into s.edges. It reports false when
// the shape is for the atlas (see the top of the file).
func (s *edgeScratch) union(rule gfx.FillRule) bool {
	u := &s.u
	// The corner of the polygons' box, which is at most unionSize wide
	// and high.
	ox, oy := int64(math.MaxInt64), int64(math.MaxInt64)
	x1, y1 := int64(math.MinInt64), int64(math.MinInt64)
	for _, p := range s.pts {
		ox, oy = min(ox, p.x), min(oy, p.y)
		x1, y1 = max(x1, p.x), max(y1, p.y)
	}
	if x1-ox > unionSize || y1-oy > unionSize {
		return false
	}
	// The edges, every contour closed.
	u.edges = u.edges[:0]
	for c := 0; c+1 < len(s.cont); c++ {
		c0, c1 := int(s.cont[c]), int(s.cont[c+1])
		for i := c0; i < c1; i++ {
			a, b := s.pts[i], s.pts[c0]
			if i+1 < c1 {
				b = s.pts[i+1]
			}
			e := uEdge{ax: a.x - ox, ay: a.y - oy, bx: b.x - ox, by: b.y - oy, next: int32(i + 1), prev: int32(i - 1)}
			if i+1 == c1 {
				e.next = int32(c0)
			}
			if i == c0 {
				e.prev = int32(c1 - 1)
			}
			e.xmin, e.xmax = min(e.ax, e.bx), max(e.ax, e.bx)
			e.ymin, e.ymax = min(e.ay, e.by), max(e.ay, e.by)
			u.edges = append(u.edges, e)
		}
	}
	E := u.edges
	// Where edges meet: a sweep along y, each edge tested with those
	// whose y range reaches its top and whose x range overlaps its own.
	u.order = u.order[:0]
	for i := range E {
		u.order = append(u.order, int32(i))
	}
	slices.SortFunc(u.order, func(i, j int32) int {
		switch a, b := &E[i], &E[j]; {
		case a.ymin != b.ymin:
			return cmpInt(a.ymin, b.ymin)
		case a.xmin != b.xmin:
			return cmpInt(a.xmin, b.xmin)
		}
		return cmpInt(int64(i), int64(j))
	})
	u.cuts, u.active = u.cuts[:0], u.active[:0]
	work := 0
	for _, i := range u.order {
		e := &E[i]
		k := 0
		for _, j := range u.active {
			if E[j].ymax >= e.ymin {
				u.active[k] = j
				k++
			}
		}
		u.active = u.active[:k]
		if work += k; work > maxUnionWork {
			return false
		}
		for _, j := range u.active {
			if f := &E[j]; f.xmax >= e.xmin && f.xmin <= e.xmax && !u.meet(i, j) {
				return false
			}
		}
		if len(u.cuts) > maxUnionCuts {
			return false
		}
		u.active = append(u.active, i)
	}
	// The cuts in the order of the contours.
	slices.SortFunc(u.cuts, func(a, b uCut) int {
		switch {
		case a.edge != b.edge:
			return cmpInt(int64(a.edge), int64(b.edge))
		case tLess(a.n, a.d, b.n, b.d):
			return -1
		case tLess(b.n, b.d, a.n, a.d):
			return 1
		}
		return 0
	})
	// Once each: three edges may meet at one point.
	u.cuts = slices.CompactFunc(u.cuts, func(a, b uCut) bool {
		return a.edge == b.edge && !tLess(a.n, a.d, b.n, b.d) && !tLess(b.n, b.d, a.n, a.d)
	})
	chains := len(u.cuts) + len(s.cont)
	if chains*len(E) > maxUnionWork {
		return false
	}
	// Each contour's chains, between consecutive cuts.
	s.edges = s.edges[:0]
	k := 0
	for c := 0; c+1 < len(s.cont); c++ {
		c0, c1 := s.cont[c], s.cont[c+1]
		first := k
		for k < len(u.cuts) && u.cuts[k].edge < c1 {
			k++
		}
		cuts := u.cuts[first:k]
		if len(cuts) == 0 {
			// The whole contour, from its first point back to it.
			ch := u.chain[:0]
			for i := c0; i < c1; i++ {
				ch = append(ch, uPoint{float64(E[i].ax), float64(E[i].ay), i})
			}
			ch = append(ch, uPoint{float64(E[c0].ax), float64(E[c0].ay), -1})
			u.chain = ch
			if !s.keepChain(rule) {
				return false
			}
			continue
		}
		for j := range cuts {
			// With one cut, the whole contour from it back to it.
			u.chain = u.walk(u.chain[:0], &cuts[j], &cuts[(j+1)%len(cuts)])
			if !s.keepChain(rule) {
				return false
			}
		}
	}
	// Back to the frame of s.pts.
	fx, fy := float64(ox), float64(oy)
	for i := range s.edges {
		l := &s.edges[i]
		l.ax, l.ay, l.bx, l.by = l.ax+fx, l.ay+fy, l.bx+fx, l.by+fy
	}
	return true
}

func cmpInt(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// meet cuts the edges i and j where they meet, if they do. It reports
// false when they overlap along a line the same way, which doubles the
// winding there.
func (u *unionScratch) meet(i, j int32) bool {
	E := u.edges
	e, f := &E[i], &E[j]
	rx, ry := e.bx-e.ax, e.by-e.ay
	sx, sy := f.bx-f.ax, f.by-f.ay
	qx, qy := f.ax-e.ax, f.ay-e.ay
	den := cross(rx, ry, sx, sy)
	follows := e.next == j || f.next == i
	if den == 0 && cross(qx, qy, rx, ry) == 0 {
		return u.collinear(i, j, follows)
	}
	if den == 0 || follows {
		return true // parallel, or meeting at their common point only
	}
	tn, un := cross(qx, qy, sx, sy), cross(qx, qy, rx, ry)
	if den < 0 {
		den, tn, un = -den, -tn, -un
	}
	if tn < 0 || tn > den || un < 0 || un > den {
		return true
	}
	u.cutAt(i, tn, den, j, un, den)
	return true
}

// collinear cuts the edges i and j, which lie on one line, where they
// touch, or at both ends of the part they share when they go opposite
// ways: a seam (a canvas ring drawn without a moveTo between its arcs, a
// polygon that turns back), whose two sides have the same winding, so
// that keepChain drops it. follows: j follows i in its contour, or i j.
func (u *unionScratch) collinear(i, j int32, follows bool) bool {
	E := u.edges
	e, f := &E[i], &E[j]
	rx, ry := e.bx-e.ax, e.by-e.ay
	sx, sy := f.bx-f.ax, f.by-f.ay
	// Along e, in units of 1/rr of it.
	rr := rx*rx + ry*ry
	tc, td := (f.ax-e.ax)*rx+(f.ay-e.ay)*ry, (f.bx-e.ax)*rx+(f.by-e.ay)*ry
	lo, hi := min(tc, td), max(tc, td)
	switch {
	case hi < 0 || lo > rr:
		return true
	case hi == 0 || lo == rr:
		// One point: their common one, or one where they touch.
		if !follows {
			if hi == 0 {
				u.cutAt(i, 0, 1, j, b2i(td == 0), 1)
			} else {
				u.cutAt(i, 1, 1, j, b2i(td == rr), 1)
			}
		}
		return true
	case rx*sx+ry*sy > 0:
		return false
	}
	// The ends of the part they share, which are ends of e or f, on the
	// grid.
	ss := sx*sx + sy*sy
	for _, p := range [2]int64{max(lo, 0), min(hi, rr)} {
		var x, y int64
		switch p {
		case 0:
			x, y = e.ax, e.ay
		case rr:
			x, y = e.bx, e.by
		case tc:
			x, y = f.ax, f.ay
		default:
			x, y = f.bx, f.by
		}
		u.cut(i, p, rr, float64(x), float64(y))
		u.cut(j, (x-f.ax)*sx+(y-f.ay)*sy, ss, float64(x), float64(y))
	}
	return true
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// cut cuts the edge k at t = n/d, at the point (x, y). A cut at the end of
// an edge is one at the start of the next.
func (u *unionScratch) cut(k int32, n, d int64, x, y float64) {
	if n == d {
		k, n, d = u.edges[k].next, 0, 1
	}
	u.cuts = append(u.cuts, uCut{edge: k, n: n, d: d, x: x, y: y})
}

// cutAt cuts the edge i at ti = n/d and the edge j at tj = m/q, where both
// are at one point: the one on i.
func (u *unionScratch) cutAt(i int32, n, d int64, j int32, m, q int64) {
	e, f := &u.edges[i], &u.edges[j]
	var x, y float64
	switch {
	case n == 0:
		x, y = float64(e.ax), float64(e.ay)
	case n == d:
		x, y = float64(e.bx), float64(e.by)
	case m == 0:
		x, y = float64(f.ax), float64(f.ay)
	case m == q:
		x, y = float64(f.bx), float64(f.by)
	default:
		// n*(b - a) is below 2^62, and exact; the quotient is rounded
		// once.
		x = float64(e.ax) + float64(n*(e.bx-e.ax))/float64(d)
		y = float64(e.ay) + float64(n*(e.by-e.ay))/float64(d)
	}
	u.cut(i, n, d, x, y)
	u.cut(j, m, q, x, y)
}

// walk appends the points of the chain from the cut a to the cut b (the
// whole contour when they are the same) to ch.
func (u *unionScratch) walk(ch []uPoint, a, b *uCut) []uPoint {
	E := u.edges
	i := a.edge
	ch = append(ch, uPoint{a.x, a.y, i})
	if b.edge == i && tLess(a.n, a.d, b.n, b.d) {
		return append(ch, uPoint{b.x, b.y, -1})
	}
	for {
		i = E[i].next
		if i == b.edge {
			break
		}
		ch = append(ch, uPoint{float64(E[i].ax), float64(E[i].ay), i})
	}
	if b.n == 0 {
		return append(ch, uPoint{b.x, b.y, -1})
	}
	ch = append(ch, uPoint{float64(E[i].ax), float64(E[i].ay), i})
	return append(ch, uPoint{b.x, b.y, -1})
}

// rayEps is how far from the ends of a part of a chain, in grid units, the
// height of its ray must be, and floatEps how far apart two x a ray
// compares in float64 must be: far more than the error of a cut's point
// or of such an x (a few units in the last place of 2^21, below 1e-9).
const (
	rayEps   = 1e-6
	floatEps = 1e-6
)

// keepChain decides whether the chain u.chain bounds the union under rule
// and adds its edges to s.edges if it does, turned so that the inside is
// on the same hand for all. It reports false when no point of the chain
// can be tested.
func (s *edgeScratch) keepChain(rule gfx.FillRule) bool {
	u := &s.u
	ch := u.chain
	// A part of the chain on an edge that is not horizontal, with a
	// height halfway between two grid lines strictly inside it, where no
	// vertex lies: the ray there is exact. Failing that (a chain between
	// crossings closer than a grid step), the middle of its tallest part,
	// in float64.
	ei, tall := int32(-1), -1
	var y2 int64 // twice the height: odd
	var best float64
	for k := 0; k+1 < len(ch) && ei < 0; k++ {
		p, q := &ch[k], &ch[k+1]
		if e := &u.edges[p.edge]; e.ay == e.by {
			continue
		}
		lo, hi := min(p.y, q.y), max(p.y, q.y)
		c := math.Floor(lo) + 0.5
		if c <= lo+rayEps {
			c++
		}
		switch {
		case c < hi-rayEps:
			ei, y2 = p.edge, int64(2*c)
		case hi-lo > best:
			tall, best = k, hi-lo
		}
	}
	var r ray
	switch {
	case ei >= 0:
		r = u.rayExact(ei, y2)
	case tall >= 0 && best > 4*rayEps:
		p, q := &ch[tall], &ch[tall+1]
		ei = p.edge
		r = u.rayFloat(ei, 0.5*(p.y+q.y))
	case tall >= 0:
		return false
	default:
		return true // only horizontal edges: they add no area
	}
	dir := edgeDir(&u.edges[ei])
	switch {
	case !r.ok:
		return false
	case r.seams > 0:
		// On a seam: the shared part bounds nothing when its edges cancel;
		// doubled edges go to the atlas.
		return r.seam+dir == 0
	}
	w := r.w
	if inside(w, rule) == inside(w+dir, rule) {
		return true // the same on both sides: not on the boundary
	}
	// Inside right of the chain, its edges must go down there (the
	// winding of the edges then grows from 0 to 1 left to right).
	want := int64(-1)
	if inside(w+dir, rule) {
		want = 1
	}
	brk := true
	add := func(p, q *uPoint) {
		if p.y != q.y {
			s.edges = append(s.edges, edgeLine{p.x, p.y, q.x, q.y, brk})
			brk = false
		}
	}
	if want == dir {
		for k := 0; k+1 < len(ch); k++ {
			add(&ch[k], &ch[k+1])
		}
	} else {
		for k := len(ch) - 1; k > 0; k-- {
			add(&ch[k], &ch[k-1])
		}
	}
	return true
}

// ray is what a ray from a point of a chain on the edge e finds: w, the
// winding left of the point (the directions of the edges that cross the
// ray's height left of it); seams, the edges on e's line that cross it at
// the point, and seam the sum of their directions; ok false when one that
// is not on e's line crosses it there (the sweep would have cut both), or
// the arithmetic does not decide.
type ray struct {
	w, seam int64
	seams   int
	ok      bool
}

// rayExact is the ray from the edge ei at the height y2/2 (y2 odd, inside
// the edge), where no vertex lies, in integers.
func (u *unionScratch) rayExact(ei int32, y2 int64) ray {
	E := u.edges
	e := &E[ei]
	ne, de := rayX(e, y2)
	r := ray{ok: true}
	for j := range E {
		f := &E[j]
		if int32(j) == ei || !(2*f.ymin < y2 && y2 < 2*f.ymax) {
			continue
		}
		nf, df := rayX(f, y2)
		switch l, rr := nf*de, ne*df; {
		case l == rr:
			if cross(e.bx-e.ax, e.by-e.ay, f.bx-f.ax, f.by-f.ay) != 0 {
				return ray{}
			}
			r.seam += edgeDir(f)
			r.seams++
		case l < rr:
			r.w += edgeDir(f)
		}
	}
	return r
}

// rayFloat is rayExact at a height y of float64 inside the edge ei: the
// edges count from their top to just above their bottom, and two x are
// told apart only with a margin above their error.
func (u *unionScratch) rayFloat(ei int32, y float64) ray {
	E := u.edges
	e := &E[ei]
	xAt := func(f *uEdge) float64 {
		return float64(f.ax) + float64(y-float64(f.ay))*float64(f.bx-f.ax)/float64(f.by-f.ay)
	}
	xe := xAt(e)
	r := ray{ok: true}
	for j := range E {
		f := &E[j]
		if int32(j) == ei || f.ymin == f.ymax || !(float64(f.ymin) <= y && y < float64(f.ymax)) {
			continue
		}
		switch d := xAt(f) - xe; {
		case math.Abs(d) < floatEps:
			if cross(e.bx-e.ax, e.by-e.ay, f.bx-f.ax, f.by-f.ay) != 0 {
				return ray{}
			}
			r.seam += edgeDir(f)
			r.seams++
		case d < 0:
			r.w += edgeDir(f)
		}
	}
	return r
}

// rayX returns the x of the edge e at the height y2/2 (y2 odd, within its
// y range) as n/d, d > 0: about 2^42 and 2^20 at most for coordinates up
// to unionSize, so that two compare exactly in 64 bits.
func rayX(e *uEdge, y2 int64) (n, d int64) {
	d = e.by - e.ay
	n = 2*e.ax*d + (y2-2*e.ay)*(e.bx-e.ax)
	if d < 0 {
		n, d = -n, -d
	}
	return n, d
}

// edgeDir is the rasterizer's direction of an edge that is not
// horizontal: 1 down, -1 up.
func edgeDir(e *uEdge) int64 {
	if e.by > e.ay {
		return 1
	}
	return -1
}

// inside reports whether the winding w is inside under rule.
func inside(w int64, rule gfx.FillRule) bool {
	if rule == gfx.EvenOdd {
		return w&1 != 0
	}
	return w != 0
}
