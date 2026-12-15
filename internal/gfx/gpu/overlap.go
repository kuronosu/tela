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
// 128 bits. The edges of every contour are met by a sweep along the
// longer side of the shape's box; where two meet, both are cut there. A
// contour is cut into chains between its cuts (or is one chain when
// nothing meets it); along a chain the windings on either side do not
// change, since no edge crosses it. A ray from one point of a chain, at a
// height halfway between two grid lines (where no vertex lies), gives the
// winding left of it, from the edges of its band of heights; the chain
// bounds the union when the rule is inside on one side and outside on the
// other, and is kept, turned the right way. Past a cut where the contour
// crosses other edges inside them and it, the windings beside it change by
// one for each, one way or the other by the side each is crossed to: the
// next chain takes them from this one, and a contour costs a ray at its
// first chain and one after each cut at the end of an edge or along one
// (a cog icon's 380 cuts, 2 rays). A chain too short to hold such a
// height (between crossings less than a grid step apart) casts its ray in
// float64, with a margin far above its error, or sends the shape to the
// atlas. The points where chains end are rationals rounded to float64: the
// boundary closes within 1e-9 pixel.
//
// Where edges lie along one line (a seam: a canvas ring drawn without a
// moveTo between its arcs, a polygon that turns back; a contour drawn
// twice; square caps of dashes that overlap along a side), each is cut at
// both ends of the part it shares with another, so that the chains on the
// line are the same for all of them. The ray of such a chain finds the
// others where it crosses the line: the winding left of the line is that
// left of all of them, the winding right of it that plus all their
// directions. The part bounds the union when one is inside and the other
// outside (a seam whose edges cancel never does), and is kept once, by the
// edge numbered first, turned the right way. Paths with too many crossings,
// whose boundary would cost more to find than their picture to rasterize,
// or thin and of many contours in a line (a dashed line along an axis,
// thinPixels), go through the atlas. A boundary found is kept with the
// shape for the frames after (edges.go).

// cutsPerEdge bounds the cuts of a shape: one whose edges meet more often,
// on average (a scribble that crosses itself everywhere, a hatch), goes
// through the atlas. A stroke wider than its tight curve, whose inner
// joins all cross, and square-capped dashes overlapping along a curve cut
// their edges 5 to 10 times each; found once and kept, their boundary
// costs a third of their first picture in the atlas, or less. A boundary
// of more than maxShapeEdges edges goes there too. (A closed shape as small
// as its stroke is wide needs no cuts: filledIn.)
const cutsPerEdge = 16

// unionSize bounds the width and height of the polygons, on the grid:
// with coordinates up to it the products of rayX fit in 64 bits.
const unionSize = (maxEdgeShape + 2) << 8

// The work of the analysis is the pairs of edges the sweep tests and the
// edges the rays test, a few nanoseconds each. It is bounded by what
// rasterizing the shape would cost, edges times rows and pixels plus a
// picture's upload, in about the same units: a shape whose boundary costs
// more than its picture goes through the atlas; and by maxUnionWork, a
// millisecond or so. With a ray for each contour, not for each chain,
// hardly any shape comes near it (none of those of TestEdgeCoverage and
// TestEdgeDots): the crossings that make the sweep long cost the rasterizer
// more.
const (
	workPerEdgeRow = 4
	workPerPicture = 1024
	maxUnionWork   = 1 << 19
)

// thinPixels, thinRows and thinEdges bound the shapes whose contours come
// one after the other along the longer side of their box, none reaching
// the next (the dashes of a straight line, inLine): one of thinEdges
// edges or more whose box holds fewer than thinPixels pixels per edge (a
// vertical dashed line one pixel wide, its dashes a period of 8 pixels or
// less), or is thinRows rows tall at most (a horizontal one), goes
// through the atlas before any analysis. The rasterizer accumulates such
// a shape, a row at a time, for about or down to half what the analysis,
// the pieces and the edges cost on the frame that first draws it, and
// frames that keep it sample a thin picture for a third of what summing
// its edges costs a UHD 630. Sparser, turned by a few degrees, or
// overlapping, the dashes cost the atlas more: their rows hold more cells
// of the picture, or the rasterizer sweeps them (two to ten times what the
// edges cost). A shape of fewer edges keeps them: the difference is less
// than what a picture costs the atlas (its upload, its room and its aging,
// ADR-326).
const (
	thinPixels = 4
	thinRows   = 4
	thinEdges  = 128
)

// uEdge is an edge of the polygons, on the grid relative to the corner of
// their box, so that the products of the analysis fit in 64 bits.
type uEdge struct {
	ax, ay, bx, by         int64
	xmin, xmax, ymin, ymax int64
	// The range of the edge along the axis of the sweep, and along the
	// other.
	lo, hi, olo, ohi int64
	next, prev       int32 // the edges around it in its contour
}

// uCut is a point where an edge meets another: at t = n/d of the edge
// (0 <= n < d: a meeting at the end of an edge is a cut at the start of
// the next one), and the point, on the grid relative to the corner. step is
// the change of the windings beside the edge there, when plain: the edge
// and those it meets at the point all cross inside them.
type uCut struct {
	edge  int32
	step  int32
	plain bool
	n, d  int64
	x, y  float64
}

// uPoint is a point of a chain, and the edge from it to the next one.
type uPoint struct {
	x, y float64
	edge int32
}

// unionScratch is what union works with: the edges of band b of heights
// (1<<band grid units tall) bands[at[b]:at[b+1]], and the work done so
// far, which may not exceed budget.
type unionScratch struct {
	edges  []uEdge
	order  []int32
	active []int32
	cuts   []uCut
	chain  []uPoint
	band   uint
	at     []int32
	bands  []int32
	work   int
	budget int
	// The rays at the height rowY2/2 so far (rowY2 0: none), and once they
	// are rowRays, the edges that cross that height in order (rayRow).
	rowY2   int64
	rowRays int
	row     []rowCross
}

// rowCross is an edge j that crosses the height of a row of rays at x =
// n/d, and the directions of the edges of the row before it, summed.
type rowCross struct {
	n, d   int64
	j      int32
	before int64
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
	w, h := int((x1-ox)>>8)+1, int((y1-oy)>>8)+1
	u.budget = min(workPerEdgeRow*len(s.pts)*h+w*h+workPerPicture, maxUnionWork)
	// The edges, every contour closed. The sweep goes along the longer
	// side of the box: along the other, a wide shape of many edges (a
	// dashed line) would keep them all active.
	byX := x1-ox > y1-oy
	if len(s.pts) >= thinEdges && (w*h < thinPixels*len(s.pts) || h <= thinRows) && s.inLine(byX) {
		return false // thin, its contours one after the other: cheaper rasterized
	}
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
			e.lo, e.hi, e.olo, e.ohi = e.ymin, e.ymax, e.xmin, e.xmax
			if byX {
				e.lo, e.hi, e.olo, e.ohi = e.xmin, e.xmax, e.ymin, e.ymax
			}
			u.edges = append(u.edges, e)
		}
	}
	E := u.edges
	maxCuts := cutsPerEdge*len(E) + 64
	// Where edges meet: a sweep, each edge tested with those whose range
	// along it reaches its start and whose range along the other axis
	// overlaps its own.
	u.order = u.order[:0]
	for i := range E {
		u.order = append(u.order, int32(i))
	}
	slices.SortFunc(u.order, func(i, j int32) int {
		switch a, b := &E[i], &E[j]; {
		case a.lo != b.lo:
			return cmpInt(a.lo, b.lo)
		case a.olo != b.olo:
			return cmpInt(a.olo, b.olo)
		}
		return cmpInt(int64(i), int64(j))
	})
	u.cuts, u.active, u.work = u.cuts[:0], u.active[:0], 0
	for _, i := range u.order {
		e := &E[i]
		k := 0
		for _, j := range u.active {
			if E[j].hi >= e.lo {
				u.active[k] = j
				k++
			}
		}
		u.active = u.active[:k]
		if u.work += k; u.work > u.budget {
			return false
		}
		for _, j := range u.active {
			if f := &E[j]; f.ohi >= e.olo && f.olo <= e.ohi {
				u.meet(i, j)
			}
		}
		if len(u.cuts) > maxCuts {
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
	// Once each, the steps summed: three edges may meet at one point.
	k := 0
	for i := range u.cuts {
		b := &u.cuts[i]
		if k > 0 {
			if a := &u.cuts[k-1]; a.edge == b.edge && !tLess(a.n, a.d, b.n, b.d) && !tLess(b.n, b.d, a.n, a.d) {
				a.step, a.plain = a.step+b.step, a.plain && b.plain
				continue
			}
		}
		u.cuts[k] = *b
		k++
	}
	u.cuts = u.cuts[:k]
	u.bandEdges(y1 - oy)
	u.rowY2 = 0
	// Each contour's chains, between consecutive cuts.
	s.edges = s.edges[:0]
	k = 0
	for c := 0; c+1 < len(s.cont); c++ {
		c0, c1 := s.cont[c], s.cont[c+1]
		var sd sides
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
			if !s.keepChain(rule, &sd) {
				return false
			}
			continue
		}
		var start sides
		for j := range cuts {
			sd.cross(&cuts[j])
			// With one cut, the whole contour from it back to it.
			u.chain = u.walk(u.chain[:0], &cuts[j], &cuts[(j+1)%len(cuts)])
			if !s.keepChain(rule, &sd) {
				return false
			}
			if j == 0 {
				start = sd
			}
		}
		// Once around, the windings are those it started with.
		if sd.cross(&cuts[0]); sd.known && start.known && sd.w != start.w {
			return false
		}
	}
	if len(s.edges) > maxShapeEdges {
		return false
	}
	// Back to the frame of s.pts.
	fx, fy := float64(ox), float64(oy)
	for i := range s.edges {
		l := &s.edges[i]
		l.ax, l.ay, l.bx, l.by = l.ax+fx, l.ay+fy, l.bx+fx, l.by+fy
	}
	return true
}

// filledIn finds the boundary of the stroke of the path p whose outline the
// polygons of s are, into s.edges, when it is the outer one of two
// contours: p is closed, and style at least as wide as the shorter side of
// its box, so that every point p encloses is within half a width of it,
// along that side, and the stroke leaves no hole; the outer contour is
// convex, so that p is too, and the stroke fills it up to p; and it holds
// the inner contour. It is the dot of an icon, a circle smaller than its
// stroke: each join of the inner contour goes through the center line and
// crosses all the others, tens of crossings an edge, which the analysis
// would find only to drop them.
func (s *edgeScratch) filledIn(p gfx.Path, style *gfx.StrokeStyle, fm *gfx.Affine) bool {
	if len(s.cont) != 3 || len(style.Dashes) > 0 || len(s.pts) > maxConvexPoints {
		return false
	}
	// One subpath, closed: an open one has one contour, and two open ones
	// may have two.
	verbs := p.Verbs()
	if len(verbs) == 0 || verbs[len(verbs)-1] != gfx.Close || slices.Contains(verbs[1:], gfx.MoveTo) || slices.Index(verbs, gfx.Close) != len(verbs)-1 {
		return false
	}
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, q := range p.Points() {
		x0, x1 = min(x0, float64(q.X)), max(x1, float64(q.X))
		y0, y1 = min(y0, float64(q.Y)), max(y1, float64(q.Y))
	}
	// A hole narrower than a step of the grid is none: the sides of a
	// circle as wide as its stroke are a float32 rounding apart.
	if !((min(x1-x0, y1-y0)-float64(style.Width))*float64(fm.MaxScale()) <= 1.0/256) {
		return false
	}
	a, b := s.pts[:s.cont[1]], s.pts[s.cont[1]:]
	if !s.convexHolds(a, b) {
		if a, b = b, a; !s.convexHolds(a, b) {
			return false
		}
	}
	s.edges = s.edges[:0]
	for i, q := range a {
		if r := a[(i+1)%len(a)]; q.y != r.y {
			s.edges = append(s.edges, edgeLine{float64(q.x), float64(q.y), float64(r.x), float64(r.y), i == 0})
		}
	}
	return true
}

// maxConvexPoints bounds the points of the outlines filledIn looks at,
// whose test multiplies those of the two contours.
const maxConvexPoints = 512

// convexHolds reports whether the polygon a is convex and holds every point
// of b, exactly, on the grid.
func (s *edgeScratch) convexHolds(a, b []fixPt) bool {
	// Every turn the same way, and once around (monotone): the products
	// are below 2^48.
	var way int64
	for i, p := range a {
		q, r := a[(i+1)%len(a)], a[(i+2)%len(a)]
		switch c := cross(q.x-p.x, q.y-p.y, r.x-q.x, r.y-q.y); {
		case c == 0:
		case way == 0:
			way = c
		case (c > 0) != (way > 0):
			return false
		}
	}
	if way == 0 || !s.monotone(a, false) {
		return false
	}
	for i, p := range a {
		q := a[(i+1)%len(a)]
		dx, dy := q.x-p.x, q.y-p.y
		for _, r := range b {
			if c := cross(dx, dy, r.x-p.x, r.y-p.y); c != 0 && (c > 0) != (way > 0) {
				return false
			}
		}
	}
	return true
}

// inLine reports whether the contours of s, two or more, come one after
// the other along x (byX) or y, none reaching the next: the dashes of a
// straight line.
func (s *edgeScratch) inLine(byX bool) bool {
	if len(s.cont) < 3 {
		return false
	}
	var prevLo, prevHi int64
	way := 0 // 1 forward, -1 back
	for c := 0; c+1 < len(s.cont); c++ {
		lo, hi := int64(math.MaxInt64), int64(math.MinInt64)
		for _, p := range s.pts[s.cont[c]:s.cont[c+1]] {
			v := p.y
			if byX {
				v = p.x
			}
			lo, hi = min(lo, v), max(hi, v)
		}
		if c > 0 {
			next := 0
			switch {
			case lo > prevHi:
				next = 1
			case hi < prevLo:
				next = -1
			}
			if next == 0 || way != 0 && next != way {
				return false
			}
			way = next
		}
		prevLo, prevHi = lo, hi
	}
	return true
}

// bandEdges indexes the edges, h high at most, by bands of heights for
// the rays: each edge is listed in the bands its y range reaches. A band
// is about as tall as the edges are on average (a power of two no taller,
// so that an edge's bands are shifts, not divisions, which would cost a
// fifth of the analysis of a dashed line), so that a ray tests the few
// edges near its height and the edges listed are two to three times as
// many as the edges.
func (u *unionScratch) bandEdges(h int64) {
	E := u.edges
	var sum int64
	for i := range E {
		sum += E[i].ymax - E[i].ymin
	}
	u.band = uint(bits.Len64(uint64(max(1, sum/int64(len(E)), h/1024+1)))) - 1
	nb := int(h>>u.band) + 1
	u.at = slices.Grow(u.at[:0], nb+1)[:nb+1]
	clear(u.at)
	for i := range E {
		for b := E[i].ymin >> u.band; b <= E[i].ymax>>u.band; b++ {
			u.at[b+1]++
		}
	}
	for b := 1; b <= nb; b++ {
		u.at[b] += u.at[b-1]
	}
	u.bands = slices.Grow(u.bands[:0], int(u.at[nb]))[:u.at[nb]]
	next := append(u.active[:0], u.at[:nb]...) // the sweep is done with it
	for i := range E {
		for b := E[i].ymin >> u.band; b <= E[i].ymax>>u.band; b++ {
			u.bands[next[b]] = int32(i)
			next[b]++
		}
	}
	u.active = next
}

// bandOf returns the edges whose y range may hold the height y, on the
// grid: those of its band.
func (u *unionScratch) bandOf(y float64) []int32 {
	b := min(max(int(y/float64(int64(1)<<u.band)), 0), len(u.at)-2)
	return u.bands[u.at[b]:u.at[b+1]]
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

// meet cuts the edges i and j where they meet, if they do.
func (u *unionScratch) meet(i, j int32) {
	E := u.edges
	e, f := &E[i], &E[j]
	rx, ry := e.bx-e.ax, e.by-e.ay
	sx, sy := f.bx-f.ax, f.by-f.ay
	qx, qy := f.ax-e.ax, f.ay-e.ay
	den := cross(rx, ry, sx, sy)
	follows := e.next == j || f.next == i
	if den == 0 && cross(qx, qy, rx, ry) == 0 {
		u.collinear(i, j, follows)
		return
	}
	if den == 0 || follows {
		return // parallel, or meeting at their common point only
	}
	tn, un, way := cross(qx, qy, sx, sy), cross(qx, qy, rx, ry), den
	if den < 0 {
		den, tn, un = -den, -tn, -un
	}
	if tn < 0 || tn > den || un < 0 || un > den {
		return
	}
	n := len(u.cuts)
	u.cutAt(i, tn, den, j, un, den)
	if tn > 0 && tn < den && un > 0 && un < den {
		// Each crosses the other inside both.
		step := int32(1)
		if way < 0 {
			step = -1
		}
		u.cuts[n].step, u.cuts[n].plain = step, true
		u.cuts[n+1].step, u.cuts[n+1].plain = -step, true
	}
}

// collinear cuts the edges i and j, which lie on one line, where they
// touch, or at both ends of the part they share, whichever way each goes
// (see the top of the file): keepChain finds the windings beside it from
// both. follows: j follows i in its contour, or i j.
func (u *unionScratch) collinear(i, j int32, follows bool) {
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
		return
	case hi == 0 || lo == rr:
		// One point: their common one, or one where they touch.
		if !follows {
			if hi == 0 {
				u.cutAt(i, 0, 1, j, b2i(td == 0), 1)
			} else {
				u.cutAt(i, 1, 1, j, b2i(td == rr), 1)
			}
		}
		return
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

// sides are the windings beside a chain, if known, whatever way its edges
// go: an edge has one more on one side (right of it when it goes down,
// left when it goes up) than on the other, where it is w. With seams other
// edges along its line (the chain is then a part of one edge), it has along
// more: the sum of 1 for those that go its way and -1 for the others; low
// is the lowest of their numbers.
type sides struct {
	known bool
	w     int64
	along int64
	seams int
	low   int32
}

// cross takes the sides of a chain to the next one of its contour, past the
// cut c between them: known still when the cut is plain. Edges along the
// line end only at cuts that are not.
func (sd *sides) cross(c *uCut) {
	sd.w += int64(c.step)
	sd.known = sd.known && c.plain
}

// keepChain decides whether the chain u.chain bounds the union under rule
// and adds its edges to s.edges if it does, turned so that the inside is
// on the same hand for all. Its sides are sd when known, otherwise found by
// a ray, and left in sd. It reports false when no point of the chain can be
// tested.
func (s *edgeScratch) keepChain(rule gfx.FillRule, sd *sides) bool {
	u := &s.u
	ch := u.chain
	if !sd.known {
		if ok, flat := u.castRay(sd); !ok || flat {
			return ok
		}
	}
	lo, hi := inside(sd.w, rule), inside(sd.w+1+sd.along, rule)
	switch {
	case lo == hi:
		return true // the same on both sides: not on the boundary
	case sd.seams > 0 && sd.low < ch[0].edge:
		return true // kept by the edge along the line numbered first
	}
	// Inside right of the chain, its edges must go down there (the
	// winding of the edges then grows from 0 to 1 left to right): as they
	// go when it is inside where they have one more.
	brk := true
	add := func(p, q *uPoint) {
		if p.y != q.y {
			s.edges = append(s.edges, edgeLine{p.x, p.y, q.x, q.y, brk})
			brk = false
		}
	}
	if hi {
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

// castRay finds the windings beside the chain u.chain by a ray, into sd. ok
// is false when no point of the chain can be tested; flat is true, and sd
// left unknown, when all its edges are horizontal: they add no area.
func (u *unionScratch) castRay(sd *sides) (ok, flat bool) {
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
	case u.work > u.budget:
		return false, false
	case ei >= 0:
		r = u.rayExact(ei, y2)
	case tall >= 0 && best > 4*rayEps:
		p, q := &ch[tall], &ch[tall+1]
		ei = p.edge
		r = u.rayFloat(ei, 0.5*(p.y+q.y))
	case tall >= 0:
		return false, false
	default:
		return true, true
	}
	if !r.ok {
		return false, false
	}
	// r.w is the winding left of the edge: where it has one less when it
	// goes down.
	dir := edgeDir(&u.edges[ei])
	*sd = sides{known: true, w: r.w, along: r.seam * dir, seams: r.seams, low: r.low}
	if dir < 0 {
		sd.w = r.w + dir + r.seam
	}
	return true, false
}

// ray is what a ray from a point of a chain on the edge e finds: w, the
// winding left of the point (the directions of the edges that cross the
// ray's height left of it); seams, the other edges on e's line that cross
// it at the point, seam the sum of their directions and low the lowest of
// their numbers; ok false when one that is not on e's line crosses it
// there (the sweep would have cut both), or the arithmetic does not
// decide.
type ray struct {
	w, seam int64
	seams   int
	low     int32
	ok      bool
}

// along adds the edge j, on the line of the ray's edge, to r.
func (r *ray) along(j int32, f *uEdge) {
	if r.seams == 0 || j < r.low {
		r.low = j
	}
	r.seam += edgeDir(f)
	r.seams++
}

// rowRays is the number of rays at one height after which the edges that
// cross it are sorted, once, for the rays after (rayRow): the dashes of a
// horizontal line all cast theirs at one height, where a scan per ray
// would test every dash for every dash.
const rowRays = 4

// rayExact is the ray from the edge ei at the height y2/2 (y2 odd, inside
// the edge), where no vertex lies, in integers.
func (u *unionScratch) rayExact(ei int32, y2 int64) ray {
	if y2 != u.rowY2 {
		u.rowY2, u.rowRays, u.row = y2, 0, u.row[:0]
	}
	if u.rowRays++; u.rowRays > rowRays {
		return u.rayRow(ei, y2)
	}
	E := u.edges
	e := &E[ei]
	ne, de := rayX(e, y2)
	r := ray{ok: true}
	band := u.bandOf(0.5 * float64(y2))
	u.work += len(band)
	for _, j := range band {
		f := &E[j]
		if j == ei || !(2*f.ymin < y2 && y2 < 2*f.ymax) {
			continue
		}
		nf, df := rayX(f, y2)
		switch l, rr := nf*de, ne*df; {
		case l == rr:
			if cross(e.bx-e.ax, e.by-e.ay, f.bx-f.ax, f.by-f.ay) != 0 {
				return ray{}
			}
			r.along(j, f)
		case l < rr:
			r.w += edgeDir(f)
		}
	}
	return r
}

// rayRow is rayExact from the edges that cross the height y2/2 in the
// order of their x there, which its first call sorts: the windings before
// each are summed, and the ray of ei finds those at its x by a binary
// search. The same answer as the scan's, in about log n.
func (u *unionScratch) rayRow(ei int32, y2 int64) ray {
	E := u.edges
	if len(u.row) == 0 {
		band := u.bandOf(0.5 * float64(y2))
		for _, j := range band {
			if f := &E[j]; 2*f.ymin < y2 && y2 < 2*f.ymax {
				n, d := rayX(f, y2)
				u.row = append(u.row, rowCross{n: n, d: d, j: j})
			}
		}
		// The products are below 2^62 (rayX).
		slices.SortFunc(u.row, func(a, b rowCross) int { return cmpInt(a.n*b.d, b.n*a.d) })
		var w int64
		for k := range u.row {
			u.row[k].before = w
			w += edgeDir(&E[u.row[k].j])
		}
		u.work += len(band) + len(u.row)*bits.Len(uint(len(u.row)))
	}
	e := &E[ei]
	ne, de := rayX(e, y2)
	row := u.row
	u.work += bits.Len(uint(len(row)))
	// The first edge at the x of ei or right of it: ei crosses the height,
	// so there is one.
	k, _ := slices.BinarySearchFunc(row, ei, func(c rowCross, _ int32) int { return cmpInt(c.n*de, ne*c.d) })
	r := ray{w: row[k].before, ok: true}
	for ; k < len(row) && row[k].n*de == ne*row[k].d; k++ {
		j := row[k].j
		if j == ei {
			continue
		}
		f := &E[j]
		if cross(e.bx-e.ax, e.by-e.ay, f.bx-f.ax, f.by-f.ay) != 0 {
			return ray{}
		}
		r.along(j, f)
	}
	return r
}

// rayFloat is rayExact at a height y of float64 inside the edge ei: the
// edges count from their top to just above their bottom, and two x are
// told apart only with a margin above their error; or, for an edge
// parallel to ei, exactly.
func (u *unionScratch) rayFloat(ei int32, y float64) ray {
	E := u.edges
	e := &E[ei]
	xAt := func(f *uEdge) float64 {
		return float64(f.ax) + float64(y-float64(f.ay))*float64(f.bx-f.ax)/float64(f.by-f.ay)
	}
	xe := xAt(e)
	rx, ry := e.bx-e.ax, e.by-e.ay
	r := ray{ok: true}
	band := u.bandOf(y)
	u.work += len(band)
	for _, j := range band {
		f := &E[j]
		if j == ei || f.ymin == f.ymax || !(float64(f.ymin) <= y && y < float64(f.ymax)) {
			continue
		}
		d := xAt(f) - xe
		if math.Abs(d) < floatEps {
			if cross(rx, ry, f.bx-f.ax, f.by-f.ay) != 0 {
				return ray{}
			}
			// Parallel: on e's line, or on a line beside it, which side
			// told by the sign of x_f - x_e = cross(f.a - e.a, e) / ry.
			c := cross(f.ax-e.ax, f.ay-e.ay, rx, ry)
			if c == 0 {
				r.along(j, f)
				continue
			}
			d = float64(c) * float64(ry)
		}
		if d < 0 {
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
