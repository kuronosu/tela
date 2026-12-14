package gpu

import (
	"image"
	"math"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
)

// Coverage from edges: the paths whose coverage the quad shader computes
// (ADR-326).
//
// A canvas records its paths again on every frame it animates (the dots and
// links of a particle field, a chart's cursor): through the coverage atlas
// each would cost, every frame, a rasterization on the CPU, an upload and a
// picture kept for idleFrames frames that nothing draws again. A path whose
// polygon, once flattened, is monotone (see below) is drawn from its edges
// instead: the shader computes per pixel the area of the pixel inside the
// polygon, as the sum over its edges of the signed area of the pixel right
// of each (edgeArea in shaders/quad.frag), the rasterizer's accumulation
// (raster/fill.go) evaluated for one pixel. Nothing of such a shape is kept
// between frames and nothing is uploaded but its edges: a shape drawn again
// is flattened again, which costs about what finding its pictures does.
//
// The polygon is the one the rasterizer fills: the path (for a stroke, its
// outline from the rasterizer's cache) flattened by gfx.Flattener at the
// tolerance the rasterizer takes for the transform, its points in device
// space snapped to the 1/256 pixel grid. It is monotone along y when its
// edges go up in one run and down in another, with horizontal edges only
// between the two, and the two runs do not cross; or the same along x. A
// convex polygon is both, and so is a line stroked with any cap; the area
// under a chart's curve is monotone along x. Every horizontal (or vertical)
// line then crosses it at most twice, so its winding is 0 or the same ±1
// everywhere: the sum of the edges' areas is the area of the pixel inside
// it, under either fill rule and whatever a rasterizer does where contours
// overlap (they do not). The test is exact, in integers on the grid. The
// rasterizer truncates its intersections to the grid and the shader
// computes in float32: the two differ by a level or two at times
// (TestEdgeCoverage).
//
// A shape larger than a few cells is cut along a grid as the atlas path cuts
// one (pieces.go): the rectangles no edge comes near are plain fills or
// nothing, and each of the others reads only the edges that reach its
// pixels. An edge left of a piece covers each of its rows by the part of
// the row it spans, whatever its x, and one above or below it covers
// nothing either way: a run of such edges in the polygon's order telescopes
// into one vertical edge at the piece's left side, from where the run
// starts to where it ends. An edge right of the piece adds nothing. A piece
// reads the edges that cross it and one edge per run, however many edges
// the shape has.

// maxEdgeShape bounds the width and height of a shape drawn from its edges,
// in device pixels, and maxShapeEdges the number of its edges: a larger one
// goes through the atlas, which draws only what is seen of it.
const (
	maxEdgeShape  = 4096
	maxShapeEdges = 4096
)

// pieceEdges is the number of edges above which a small shape is cut into
// pieces anyway, so that no pixel sums too many.
const pieceEdges = 32

// edgeLimit bounds the coordinates of a polygon's points relative to the
// whole pixels of its translation, in pixels: beyond it the shape goes
// through the atlas. On the grid they stay below 2^23, so the products of
// the monotone test fit in an int64 and float32 holds every coordinate.
const edgeLimit = 1 << 15

// fixPt is a point on the rasterizer's grid: in units of 1/256 pixel,
// relative to the whole pixels of the shape's translation.
type fixPt struct{ x, y int64 }

// edgePiece is a part of a shape drawn from its edges: the pixels rel,
// relative to the whole pixels of its translation; full: all covered.
type edgePiece struct {
	rel  image.Rectangle
	full bool
}

// edgeScratch is what coverEdges works with.
type edgeScratch struct {
	flat gfx.Flattener
	emit func(gfx.Verb, gfx.Point)
	m    gfx.Affine
	// The points of the polygon being collected, and whether it is still
	// one subpath with finite points within edgeLimit.
	pts    []fixPt
	ok     bool
	moves  int
	closed bool
	// The edges of the polygon that are not horizontal, in its order, and
	// the pieces of the shape.
	edges  []fixPt // pairs: from, to
	pieces []edgePiece
	// Scratch of monotone: the steps along the axis, and the two runs.
	du         []int64
	runA, runB []fixPt
}

// point adds a point of the flattened polygon.
func (s *edgeScratch) point(v gfx.Verb, pt gfx.Point) {
	if !s.ok {
		return
	}
	switch v {
	case gfx.MoveTo:
		if s.moves++; s.moves > 1 {
			s.ok = false
			return
		}
	case gfx.LineTo:
		if s.closed || s.moves == 0 {
			// After a Close the path goes on from its start: another loop.
			s.ok = false
			return
		}
	case gfx.Close:
		s.closed = true
		return
	default:
		return
	}
	x, y := apply(&s.m, pt.X, pt.Y)
	if !(math.Abs(x) <= edgeLimit && math.Abs(y) <= edgeLimit) || len(s.pts) > maxShapeEdges { // also NaN
		s.ok = false
		return
	}
	// raster's fix: x*256 is exact.
	s.pts = append(s.pts, fixPt{int64(math.Floor(x*256 + 0.5)), int64(math.Floor(y*256 + 0.5))})
}

// flattenTolerance is the local-space tolerance at which the rasterizer
// flattens a path under m (raster's flattenTolerance): the device-space
// error stays within raster.FlattenTolerance. ok is false for a degenerate
// or infinite m.
func flattenTolerance(m *gfx.Affine) (float32, bool) {
	a, b, c, d := float64(m[0]), float64(m[1]), float64(m[2]), float64(m[3])
	norm := math.Sqrt(a*a + b*b + c*c + d*d)
	if !(norm > 0) || math.IsInf(norm, 0) {
		return 0, false
	}
	return float32(float64(raster.FlattenTolerance) / norm), true
}

// monotoneControl is a quick test of a path that may be monotone once
// flattened: one subpath (a Close only at its end) whose control points, in
// order and closed, change direction along x, or along y, at most twice. A
// Bézier curve changes direction no more often than its control polygon
// does, so a path that fails is not monotone either (but for rounding:
// steps shorter than 1e-4 of their length, such as those between a
// circle's control points at its extremes, which are not quite aligned, do
// not count). The exact test on the flattened polygon decides.
func monotoneControl(p gfx.Path) bool {
	verbs := p.Verbs()
	if len(verbs) < 2 || verbs[0] != gfx.MoveTo {
		return false
	}
	for i, v := range verbs[1:] {
		if v == gfx.MoveTo || (v == gfx.Close && i+2 != len(verbs)) {
			return false
		}
	}
	pts := p.Points()
	var cx, cy turnCount
	prev := pts[len(pts)-1] // closed
	for _, q := range pts {
		dx, dy := float64(q.X)-float64(prev.X), float64(q.Y)-float64(prev.Y)
		eps := 1e-4 * (math.Abs(dx) + math.Abs(dy))
		cx.add(dx, eps)
		cy.add(dy, eps)
		prev = q
	}
	return cx.close() <= 2 || cy.close() <= 2
}

// turnCount counts the changes of sign of a closed sequence of steps.
type turnCount struct {
	first, last int // the first and last signs that count
	changes     int
}

// add adds a step d; within eps of 0 it does not count.
func (t *turnCount) add(d, eps float64) {
	s := 0
	switch {
	case d > eps:
		s = 1
	case d < -eps:
		s = -1
	default:
		return
	}
	if t.first == 0 {
		t.first = s
	} else if s != t.last {
		t.changes++
	}
	t.last = s
}

// close returns the number of changes, from the last step to the first
// included.
func (t *turnCount) close() int {
	if t.last != t.first {
		return t.changes + 1
	}
	return t.changes
}

// monotone reports whether the closed polygon pts, on the grid, is
// monotone along y (byX false) or along x (byX true): its edges go up (u,
// the coordinate along the axis, grows) in one run and down in another,
// with flat edges (along the other axis) only between the two runs, and
// the runs do not cross. It is exact: the coordinates stay below 2^23.
func (s *edgeScratch) monotone(pts []fixPt, byX bool) bool {
	n := len(pts)
	wrap := func(i int) int { // for i in [0, 2n)
		if i >= n {
			return i - n
		}
		return i
	}
	// The step of each edge along the axis, from point i to i+1.
	du := s.du[:0]
	for i, p := range pts {
		q := pts[wrap(i+1)]
		if byX {
			du = append(du, q.x-p.x)
		} else {
			du = append(du, q.y-p.y)
		}
	}
	s.du = du
	// The start of the run up: an edge up after the last edge down.
	start, down := -1, false
	for i := range 2 * n {
		switch d := du[wrap(i)]; {
		case d < 0:
			down = true
		case d > 0 && down:
			start = wrap(i)
		}
		if start >= 0 {
			break
		}
	}
	if start < 0 {
		return true // flat: no area
	}
	// Up, flat, down, flat, in this order around the polygon; top is the
	// last point of the run up, b1 the first of the run down and b0 its
	// last.
	phase, top, b1, b0 := 0, start, 0, 0
	for k := range n {
		i := start + k
		switch d := du[wrap(i)]; {
		case phase == 0 && d > 0:
			top = i + 1
		case phase <= 1 && d == 0:
			phase = 1
		case phase <= 2 && d < 0:
			if phase < 2 {
				b1 = i
			}
			phase, b0 = 2, i+1
		case phase >= 2 && d == 0:
			phase = 3
		default:
			return false
		}
	}
	if phase < 2 {
		return false
	}
	// The two runs as u grows: the run up from start to top, the run down
	// backwards from b0 to b1.
	a, b := s.runA[:0], s.runB[:0]
	for i := start; i <= top; i++ {
		a = append(a, s.uv(pts[i%n], byX))
	}
	for i := b0; i >= b1; i-- {
		b = append(b, s.uv(pts[i%n], byX))
	}
	s.runA, s.runB = a, b
	return runsApart(a, b)
}

// uv returns p as (u, v): along the axis, and across.
func (s *edgeScratch) uv(p fixPt, byX bool) fixPt {
	if byX {
		return p
	}
	return fixPt{p.y, p.x}
}

// runsApart reports whether the runs a and b of a monotone polygon, as
// (u, v) points from its lowest u to its highest, do not cross: at every
// point of either, the other is on the same side (or through it). Between
// two points of either, the distance along v between the runs is linear,
// so the points tell.
func runsApart(a, b []fixPt) bool {
	sign := int64(0)
	agree := func(d int64) bool {
		switch {
		case d == 0:
			return true
		case sign == 0:
			sign = d
			return true
		}
		return (d > 0) == (sign > 0)
	}
	// The sign of v of b minus v of a, at each point of a and then of b,
	// times a length along u.
	j := 0
	for _, p := range a {
		for j+2 < len(b) && b[j+1].x < p.x {
			j++
		}
		b0, b1 := b[j], b[j+1]
		if !agree((b0.y-p.y)*(b1.x-b0.x) + (p.x-b0.x)*(b1.y-b0.y)) {
			return false
		}
	}
	j = 0
	for _, p := range b {
		for j+2 < len(a) && a[j+1].x < p.x {
			j++
		}
		a0, a1 := a[j], a[j+1]
		if !agree((p.y-a0.y)*(a1.x-a0.x) - (p.x-a0.x)*(a1.y-a0.y)) {
			return false
		}
	}
	return true
}

// edgeArea64 is the shader's edgeArea in float64: the signed area of the
// unit pixel [0, 1]^2 right of the edge from a to b, in pixels relative to
// the pixel's corner.
func edgeArea64(ax, ay, bx, by float64) float64 {
	ya, yb := min(max(ay, 0), 1), min(max(by, 0), 1)
	if ya == yb {
		return 0
	}
	slope := (bx - ax) / (by - ay)
	xa, xb := ax+float64((ya-ay)*slope), ax+float64((yb-ay)*slope)
	return float64((yb - ya) * clampAvg64(1-xa, 1-xb))
}

// clampAvg64 is the shader's clampAvg: the average of clamp(u, 0, 1) while
// u goes linearly from a to b.
func clampAvg64(a, b float64) float64 {
	lo, hi := min(a, b), max(a, b)
	switch {
	case hi <= 0:
		return 0
	case lo >= 1:
		return 1
	case hi-lo < 1e-9:
		return min(max(0.5*(lo+hi), 0), 1)
	}
	gl, gh := 0.0, float64(0.5*hi*hi)
	if lo > 0 {
		gl = float64(0.5 * lo * lo)
	}
	if hi >= 1 {
		gh = hi - 0.5
	}
	return (gh - gl) / (hi - lo)
}

// pixelArea returns the area of the pixel whose corner is (px, py) inside
// the polygon of the edges, in pixels relative to the shape's origin.
func pixelArea(edges []fixPt, px, py int) float64 {
	a := 0.0
	for i := 0; i < len(edges); i += 2 {
		p, q := edges[i], edges[i+1]
		a += edgeArea64(float64(p.x)/256-float64(px), float64(p.y)/256-float64(py), float64(q.x)/256-float64(px), float64(q.y)/256-float64(py))
	}
	return math.Abs(a)
}

// coverEdges encodes a path filled, or stroked when style is not nil, from
// its edges when it is monotone once flattened, and reports whether it did
// (or found that nothing shows); otherwise the atlas draws it (cover). fm
// is the transform without the whole pixels org of its translation, as
// cover takes it apart.
func (e *Encoder) coverEdges(p gfx.Path, style *gfx.StrokeStyle, pe *paintEnc, st *state, org image.Point, fm *gfx.Affine) bool {
	r := e.res
	s := &r.edge
	if len(p.Points()) > maxShapeEdges {
		return false // more edges than worth summing per pixel
	}
	outline := p
	if style != nil {
		// A line is the only centerline whose outline is monotone: two
		// segments make a join, which overlaps itself inside, a closed one
		// a ring, dashes several pieces.
		v := p.Verbs()
		if len(style.Dashes) != 0 || len(v) != 2 || v[0] != gfx.MoveTo || v[1] != gfx.LineTo {
			return false
		}
		outline = r.masker.StrokeOutline(p, *style, *fm)
		if outline.IsEmpty() {
			return true // nothing is stroked
		}
	} else if !monotoneControl(p) {
		return false
	}
	tol, ok := flattenTolerance(fm)
	if !ok {
		return false
	}
	if s.emit == nil {
		s.emit = s.point
	}
	s.m, s.pts, s.ok, s.moves, s.closed = *fm, s.pts[:0], true, 0, false
	s.flat.Flatten(outline, tol, s.emit)
	if !s.ok {
		return false
	}
	// The polygon without repeated points, closed.
	pts := s.pts[:0]
	for _, q := range s.pts {
		if len(pts) == 0 || q != pts[len(pts)-1] {
			pts = append(pts, q)
		}
	}
	for len(pts) > 1 && pts[len(pts)-1] == pts[0] {
		pts = pts[:len(pts)-1]
	}
	s.pts = pts
	if len(pts) < 3 {
		return true // no area
	}
	if len(pts) > maxShapeEdges || !(s.monotone(pts, false) || s.monotone(pts, true)) {
		return false
	}
	// The edges that are not horizontal, and the pixels they span.
	s.edges = s.edges[:0]
	x0, y0 := int64(math.MaxInt64), int64(math.MaxInt64)
	x1, y1 := int64(math.MinInt64), int64(math.MinInt64)
	for i, a := range pts {
		b := pts[(i+1)%len(pts)]
		if a.y == b.y {
			continue
		}
		s.edges = append(s.edges, a, b)
		x0, x1 = min(x0, a.x, b.x), max(x1, a.x, b.x)
		y0, y1 = min(y0, a.y, b.y), max(y1, a.y, b.y)
	}
	if len(s.edges) == 0 {
		return true // no area
	}
	// The rasterizer's bounds: floor and ceiling on the grid.
	rel := image.Rect(int(x0>>8), int(y0>>8), int((x1+255)>>8), int((y1+255)>>8))
	if rel.Dx() > maxEdgeShape || rel.Dy() > maxEdgeShape {
		return false
	}
	vis := st.scissor.Sub(org).Intersect(rel)
	if vis.Empty() || !e.usePaint(pe) {
		return true
	}
	// A shape of a few edges whose bounding box is mostly empty, a line
	// stroked across, is one piece drawn in a parallelogram along it; the
	// others are cut into pieces.
	box, oriented := [4][2]float64{}, false
	if len(s.edges) <= 2*pieceEdges {
		box, oriented = s.orientedBox(org, rel)
	}
	if oriented {
		s.pieces = append(s.pieces[:0], edgePiece{rel: rel})
	} else {
		r.edgePieces(rel)
	}
	for _, pc := range s.pieces {
		if pc.rel.Overlaps(vis) {
			e.edgePiece(pc, pe, st, org, box, oriented)
		}
	}
	e.image = 0
	return true
}

// boxMargin is how far beyond a shape the parallelogram an instance is
// drawn in reaches, in pixels: the center of a pixel that touches the shape
// is less than √2/2 from it.
const boxMargin = 0.75

// orientedBox returns the corners, in the order of the strip quad.vert
// draws, of a rectangle along the shape's longest edge that holds the
// center of every pixel the shape touches, and whether it is enough
// smaller than rel (whose pixels the shape spans) to be worth it: a line
// stroked across, whose bounding box is mostly empty.
func (s *edgeScratch) orientedBox(org image.Point, rel image.Rectangle) (box [4][2]float64, ok bool) {
	var dx, dy, best float64
	for i, a := range s.pts {
		b := s.pts[(i+1)%len(s.pts)]
		ex, ey := float64(b.x-a.x), float64(b.y-a.y)
		if l := float64(ex*ex) + float64(ey*ey); l > best { // fusion-safe (ADR-041)
			dx, dy, best = ex, ey, l
		}
	}
	if best == 0 {
		return box, false
	}
	l := math.Sqrt(best)
	dx, dy = dx/l, dy/l
	s0, t0 := math.Inf(1), math.Inf(1)
	s1, t1 := math.Inf(-1), math.Inf(-1)
	for _, p := range s.pts {
		x, y := float64(p.x)/256, float64(p.y)/256
		u, v := float64(x*dx)+float64(y*dy), float64(y*dx)-float64(x*dy)
		s0, s1 = min(s0, u), max(s1, u)
		t0, t1 = min(t0, v), max(t1, v)
	}
	s0, s1, t0, t1 = s0-boxMargin, s1+boxMargin, t0-boxMargin, t1+boxMargin
	if (s1-s0)*(t1-t0) > 0.75*float64(rel.Dx()*rel.Dy()) {
		return box, false
	}
	// The point at (u, v) is u*d + v*n, n = (-dy, dx).
	at := func(u, v float64) [2]float64 {
		return [2]float64{float64(org.X) + float64(u*dx) - float64(v*dy), float64(org.Y) + float64(u*dy) + float64(v*dx)}
	}
	return [4][2]float64{at(s0, t0), at(s1, t0), at(s0, t1), at(s1, t1)}, true
}

// edgePiece encodes a piece of the shape of r.edge: in the parallelogram
// box if oriented (orientedBox), otherwise in its rectangle.
func (e *Encoder) edgePiece(pc edgePiece, pe *paintEnc, st *state, org image.Point, box [4][2]float64, oriented bool) {
	s := &e.res.edge
	f := &e.frame
	dev := pc.rel.Add(org)
	var in instance
	quad := e.begin(&in, dev)
	if quad.Empty() {
		return
	}
	flags := pe.put(&in, quad)
	if pc.full {
		e.src = coverSrc{rect: dev, full: true}
		e.emit(&in, FlagCoverAtlas|flags, st, quad, &e.src)
		return
	}
	// The edges that reach the piece, relative to the instance's origin
	// (whole pixels and multiples of 1/256 below 2^15: exact in float32).
	first := len(f.Edges) / EdgeSize
	left, right := int64(pc.rel.Min.X)<<8, int64(pc.rel.Max.X)<<8
	top, bottom := int64(pc.rel.Min.Y)<<8, int64(pc.rel.Max.Y)<<8
	ox, oy := float64(org.X-quad.Min.X), float64(org.Y-quad.Min.Y)
	add := func(ax, ay, bx, by int64) {
		f.Edges = append(f.Edges,
			float32(float64(ax)/256+ox), float32(float64(ay)/256+oy),
			float32(float64(bx)/256+ox), float32(float64(by)/256+oy))
	}
	// A run of edges left of the piece, or above or below it, from y0 to
	// y1: one vertical edge at its left side, if it spans its rows.
	run, ry0, ry1 := false, int64(0), int64(0)
	flush := func() {
		if run && ry0 != ry1 && max(ry0, ry1) > top && min(ry0, ry1) < bottom {
			add(left, ry0, left, ry1)
		}
		run = false
	}
	for i := 0; i < len(s.edges); i += 2 {
		a, b := s.edges[i], s.edges[i+1]
		if max(a.x, b.x) <= left || max(a.y, b.y) <= top || min(a.y, b.y) >= bottom {
			if !run {
				run, ry0 = true, a.y
			}
			ry1 = b.y
			continue
		}
		flush()
		if min(a.x, b.x) >= right {
			continue // right of every pixel: nothing
		}
		add(a.x, a.y, b.x, b.y)
	}
	flush()
	n := len(f.Edges)/EdgeSize - first
	if n == 0 {
		return // nothing is covered
	}
	if !oriented {
		x0, y0, x1, y1 := float64(quad.Min.X), float64(quad.Min.Y), float64(quad.Max.X), float64(quad.Max.Y)
		box = [4][2]float64{{x0, y0}, {x1, y0}, {x0, y1}, {x1, y1}}
	}
	in.floats(SlotShape, box[0][0], box[0][1], box[1][0], box[1][1])
	in.floats(SlotShape+1, box[2][0], box[2][1], box[3][0], box[3][1])
	e.src = coverSrc{rect: dev, edges: true, first: first, count: n}
	e.emit(&in, FlagCoverEdges|flags, st, quad, &e.src)
}

// edgePieces cuts the shape of r.edge, whose pixels are rel, into its
// pieces (see the top of the file and pieces.go).
func (r *resources) edgePieces(rel image.Rectangle) {
	s := &r.edge
	s.pieces = s.pieces[:0]
	tile := r.atlas[AtlasCoverage].tile // the largest piece, as in the atlas
	whole := func() {
		s.pieces = s.pieces[:0]
		for y := rel.Min.Y; y < rel.Max.Y; y += tile {
			for x := rel.Min.X; x < rel.Max.X; x += tile {
				s.pieces = append(s.pieces, edgePiece{rel: image.Rect(x, y, x+tile, y+tile).Intersect(rel)})
			}
		}
	}
	if (rel.Dx() <= 4*coverCell && rel.Dy() <= 4*coverCell && len(s.edges) <= 2*pieceEdges) || tile < coverCell {
		whole()
		return
	}
	g := pieceGrid{org: rel.Min, w: (rel.Dx() + coverCell - 1) / coverCell, h: (rel.Dy() + coverCell - 1) / coverCell, runs: &r.runs}
	if n := g.w * g.h; cap(r.cells) < n {
		r.cells = make([]uint8, n)
	} else {
		r.cells = r.cells[:n]
		clear(r.cells)
	}
	g.marked = r.cells
	// Every edge bounds the inside, the horizontal ones too.
	for i, a := range s.pts {
		b := s.pts[(i+1)%len(s.pts)]
		g.line(float64(a.x)/256, float64(a.y)/256, float64(b.x)/256, float64(b.y)/256, pieceDepth)
	}
	// The rectangles no edge touches are inside or outside: one pixel
	// tells. One that is neither is drawn from its edges like the rest.
	r.rectBuf = g.rects(0, rel, 0, r.rectBuf[:0])
	for _, u := range r.rectBuf {
		switch a := pixelArea(s.edges, u.Min.X, u.Min.Y); {
		case a < 1e-6:
		case a > 1-1e-6:
			s.pieces = append(s.pieces, edgePiece{rel: u, full: true})
		default:
			for cy := (u.Min.Y - g.org.Y) / coverCell; g.org.Y+cy*coverCell < u.Max.Y; cy++ {
				for cx := (u.Min.X - g.org.X) / coverCell; g.org.X+cx*coverCell < u.Max.X; cx++ {
					g.marked[cy*g.w+cx] = cellEdge | cellUneven
				}
			}
		}
	}
	for class := uint8(1); class <= 2; class++ {
		r.rectBuf = g.rects(class, rel, tile, r.rectBuf[:0])
		for _, u := range r.rectBuf {
			s.pieces = append(s.pieces, edgePiece{rel: u})
		}
	}
	if len(s.pieces) > maxPieces {
		whole()
	}
}
