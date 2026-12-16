package gpu

import (
	"image"
	"math"
	"slices"
	"unsafe"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
)

// Coverage from edges: the paths whose coverage the quad shader computes
// (ADR-326).
//
// A canvas records its paths again on every frame it animates (the dots and
// links of a particle field, a chart's cursor): through the coverage atlas
// each would cost, every frame, a rasterization on the CPU, an upload and a
// picture kept for idleFrames frames that nothing draws again. A path is
// drawn from its edges instead: the shader computes per pixel the area of
// the pixel inside the polygon, as the sum over its edges of the signed
// area of the pixel right of each (edgeArea in shaders/quad.frag), the
// rasterizer's accumulation (raster/fill.go) evaluated for one pixel.
// Nothing is uploaded but its edges, and nothing of a convex dot or a line
// is kept between frames: it is flattened again, which costs about what
// finding its pictures does. A shape that costs more to cut into pieces
// keeps them (coverEdges).
//
// The polygon is the one the rasterizer fills: the path (for a stroke, its
// outline from the rasterizer's cache) flattened by gfx.Flattener at the
// tolerance the rasterizer takes for the transform, its points in device
// space snapped to the 1/256 pixel grid. When it is one contour monotone
// along y (its edges go up in one run and down in another, with
// horizontal edges only between the two, and the two runs do not cross),
// or the same along x, its winding is 0 or the same ±1 everywhere: the sum
// of its edges' areas is the area of the pixel inside it, under either
// fill rule. A convex polygon is both, and so is a line stroked with any
// cap; the area under a chart's curve is monotone along x. The test is
// exact, in integers on the grid. Any other polygon (a star, a ring, a
// stroked polyline, dashes, a glyph whose contours overlap) is drawn from
// the boundary of what its fill rule covers, which overlap.go finds
// (ADR-333): its winding is 0 or 1, so that the sum of its edges' areas is
// again the area inside. The rasterizer truncates its intersections to the
// grid and the shader computes in float32: the two differ by a level or
// two at times (TestEdgeCoverage).
//
// A shape larger than a few cells is cut along a grid as the atlas path cuts
// one (pieces.go): the rectangles no edge comes near are plain fills or
// nothing, and each of the others reads only the edges that reach its
// pixels, and is cut in two, again and again, while that saves the pixels
// enough sums to pay for an instance more (cutPiece): what a piece costs is
// its pixels times its edges. An edge left of a piece covers each of its
// rows by the part of the row it spans, whatever its x, and one above or
// below it covers nothing either way: a run of such edges in the polygon's
// order telescopes into one vertical edge at the piece's left side, from
// where the run starts to where it ends, and the runs together into the
// winding of that side, a vertical edge for each span where it is not 0. An
// edge right of the piece adds nothing. A piece reads the edges that cross
// it and those of its left side, however many edges the shape has; it is
// drawn in the rows they reach and from the first column they reach (and to
// the last, when the winding right of them is 0), since a pixel no edge
// reaches has nothing: the side of a panel's border, a pixel or two thick,
// is drawn in those rows, not in the cell's sixteen. The pieces of a row
// that read only the same winding of their left side, a long side between
// its corners, are one.

// maxEdgeShape bounds the width and height of a shape drawn from its edges,
// in device pixels, and maxShapeEdges the number of its edges: a larger one
// goes through the atlas, which draws only what is seen of it.
const (
	maxEdgeShape  = 4096
	maxShapeEdges = 4096
)

// simpleEdges is the most edges of a simple shape: a monotone one is cut
// into pieces again every frame, not kept, and one mostly empty in its
// bounding box is a single piece.
const simpleEdges = 64

// edgePieceSize bounds the width and height of the pieces of a shape drawn
// from its edges that hold edges (edgePieces).
const edgePieceSize = 4 * coverCell

// maxEdgePieces bounds the pieces of a shape drawn from its edges: one cut
// into more goes through the atlas. They are more than the atlas's
// maxPieces, for which a large piece costs no more than its pixels: here
// every pixel of a piece sums its edges, so that a long line drawn in few
// pieces sums hundreds of them at millions of pixels. (The area under a
// chart of 300 points over 2700 x 1200 pixels, in six tiles of the atlas:
// 290 million sums, 49 ms a frame on the UHD 630. The line of one of 1,000
// points sums ten times that, and the driver resets a device that takes
// more than 640 ms.)
const maxEdgePieces = 8192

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
// even: no edge comes near it, so it is full or empty (edgePieces).
type edgePiece struct {
	rel        image.Rectangle
	full, even bool
}

// edgeLine is an edge given to the shader, on the grid relative to the
// whole pixels of the shape's translation (where contours cross, off the
// grid: overlap.go). brk: it does not start where the edge before it ends.
type edgeLine struct {
	ax, ay, bx, by float64
	brk            bool
}

// edgeScratch is what coverEdges works with.
type edgeScratch struct {
	flat gfx.Flattener
	emit func(gfx.Verb, gfx.Point)
	m    gfx.Affine
	// The points of the polygons being collected, the contours from
	// cont[i] to cont[i+1] (the last one open while collecting), and
	// whether every point so far is finite and within edgeLimit.
	pts    []fixPt
	cont   []int32
	ok     bool
	closed bool
	// The edges the shader reads that are not horizontal, in the order of
	// their contours, and the pieces of the shape.
	edges  []edgeLine
	pieces []edgePiece
	// steps is the scratch of pieceLines, rowsAt of joinRows, and split of
	// cutPiece: the edges of the pieces being cut in two.
	split  []edgeLine
	steps  []yStep
	rowsAt []int32
	// Scratch of monotone: the steps along the axis, and the two runs.
	du         []int64
	runA, runB []fixPt
	// u is the scratch of union (overlap.go).
	u unionScratch
	// key is the atlas's key of the shape being encoded, when keyed,
	// kept the shape of that key when looked (keptShape), and shape the
	// cut of a shape not kept.
	key           coverKey
	keyed, looked bool
	kept          *coverShape
	shape         edgeShape
	// outline is the outline of the stroke being encoded, when stroked:
	// computed by coverEdges.
	outline gfx.Path
	stroked bool
}

// point adds a point of the flattened polygons.
func (s *edgeScratch) point(v gfx.Verb, pt gfx.Point) {
	if !s.ok {
		return
	}
	switch v {
	case gfx.MoveTo:
		s.cont, s.closed = append(s.cont, int32(len(s.pts))), false
	case gfx.LineTo:
		if len(s.cont) == 0 {
			s.ok = false
			return
		}
		if s.closed {
			// After a Close the path goes on from its start: another
			// loop from there.
			s.cont, s.closed = append(s.cont, int32(len(s.pts))), false
			s.pts = append(s.pts, s.pts[s.cont[len(s.cont)-2]])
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

// clean drops from the contours of s the points that repeat the one
// before them (and the last points that repeat the first), and the
// contours left with fewer than three points, which cover nothing. It
// ends s.cont with len(s.pts).
func (s *edgeScratch) clean() {
	out, n := s.pts[:0], len(s.cont)
	s.cont = append(s.cont, int32(len(s.pts)))
	k := 0
	for c := range n {
		c0, c1 := int(s.cont[c]), int(s.cont[c+1])
		start := len(out)
		for _, q := range s.pts[c0:c1] {
			if len(out) == start || q != out[len(out)-1] {
				out = append(out, q)
			}
		}
		for len(out) > start+1 && out[len(out)-1] == out[start] {
			out = out[:len(out)-1]
		}
		if len(out)-start < 3 {
			out = out[:start]
			continue
		}
		s.cont[k] = int32(start)
		k++
	}
	s.pts = out
	s.cont = append(s.cont[:k], int32(len(out)))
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
func pixelArea(edges []edgeLine, px, py int) float64 {
	a := 0.0
	top, bottom := float64(py)*256, float64(py+1)*256
	for i := range edges {
		l := &edges[i]
		if (l.ay <= top && l.by <= top) || (l.ay >= bottom && l.by >= bottom) {
			continue // not in the pixel's row
		}
		a += edgeArea64(l.ax/256-float64(px), l.ay/256-float64(py), l.bx/256-float64(px), l.by/256-float64(py))
	}
	return math.Abs(a)
}

// edgeShape is a shape drawn from its edges, cut into pieces, with the
// edges each piece reads, in units of the grid relative to the whole pixels
// of the shape's translation: what drawing it costs once its edges are
// known. A shape drawn from the boundary of its union keeps it, in the
// atlas's table of shapes, for the frames that draw it again (ADR-333):
// finding it costs what finding its pictures does, and it gives the same
// instances as computing it again.
type edgeShape struct {
	rel image.Rectangle // its pixels
	// box is the parallelogram of a shape drawn as one piece along its
	// longest edge (oriented, orientedBox).
	box      [4][2]float64
	oriented bool
	pieces   []edgePiece
	spans    [][2]int32 // the edges of pieces[i]: lines[spans[i][0]:spans[i][1]]
	lines    []edgeLine
}

// maxEdgeBytes bounds the memory of the edgeShapes kept, outlines included.
// A smooth line of 1,000 points across a window of 2880 x 1800 pixels takes
// 0.9 MiB: the pages of charts that stay keep all theirs, and a canvas that
// draws a new line every frame holds this much at most, not the 60 lines of
// idleFrames, 53 MiB for one and 530 for ten.
const maxEdgeBytes = 16 << 20

// bytes returns the memory of what es keeps.
func (es *edgeShape) bytes() int64 {
	return int64(len(es.pieces))*int64(unsafe.Sizeof(edgePiece{})) +
		int64(len(es.spans))*int64(unsafe.Sizeof([2]int32{})) +
		int64(len(es.lines))*int64(unsafe.Sizeof(edgeLine{}))
}

// pathBytes returns the memory of p.
func pathBytes(p gfx.Path) int64 {
	return int64(len(p.Points()))*int64(unsafe.Sizeof(gfx.Point{})) + int64(len(p.Verbs()))*int64(unsafe.Sizeof(gfx.MoveTo))
}

// edgeBytes returns what sh counts for in resources.edgeBytes.
func (sh *coverShape) edgeBytes() int64 {
	if sh.edge == nil {
		return 0
	}
	return sh.edge.bytes() + pathBytes(sh.path)
}

// roomForEdges reports whether n bytes more of edges fit in maxEdgeBytes,
// after dropping, once a frame, the shapes that neither this frame nor the
// one before it drew. A shape there is no room for is cut again by every
// frame that draws it, into the same pieces.
func (r *resources) roomForEdges(n int64) bool {
	if r.edgeBytes+n > maxEdgeBytes && r.swept != r.frame {
		r.swept = r.frame
		r.dropShapes()
	}
	return r.edgeBytes+n <= maxEdgeBytes
}

// dropShapes drops the shapes that neither this frame nor the one before it
// drew.
func (r *resources) dropShapes() {
	for k, sh := range r.shapes {
		if sh.used+1 < r.frame {
			r.dropShape(k, sh)
		}
	}
}

// dropShape drops sh, the shape of the key k.
func (r *resources) dropShape(k coverKey, sh *coverShape) {
	r.edgeBytes -= sh.edgeBytes()
	delete(r.shapes, k)
}

// keptShape returns the atlas's shape of the path p, filled with rule or
// stroked with style under fm, if it has one, and keeps its key in the
// scratch for cover. A path no shape was made of is not numbered: a shape
// drawn from its edges in a new place every frame keeps nothing.
func (e *Encoder) keptShape(p gfx.Path, rule gfx.FillRule, style *gfx.StrokeStyle, fm *gfx.Affine) *coverShape {
	r := e.res
	s := &r.edge
	if !s.looked {
		s.looked, s.kept = true, nil
		if id, ok := r.knownPath(p); ok {
			s.key, s.keyed = r.shapeKeyOf(id, rule, style, fm), true
			if sh := r.shapes[s.key]; sh != nil {
				sh.used, s.kept = r.frame, sh
			}
		}
	}
	return s.kept
}

// coverEdges encodes a path filled with rule, or stroked when style is not
// nil, from its edges, and reports whether it did (or found that nothing
// shows); otherwise the atlas draws it (cover). fm is the transform without
// the whole pixels org of its translation, as cover takes it apart.
func (e *Encoder) coverEdges(p gfx.Path, rule gfx.FillRule, style *gfx.StrokeStyle, pe *paintEnc, st *state, org image.Point, fm *gfx.Affine) bool {
	r := e.res
	s := &r.edge
	if len(p.Points()) > maxShapeEdges {
		return false // more edges than worth summing per pixel
	}
	// A path that cannot be one monotone polygon once flattened, or is one
	// of many edges, and a stroke, whose outline is two contours unless it
	// is open, is drawn from what its shape keeps; or from the atlas, if
	// the shape is there.
	fill := rule
	if style != nil || len(p.Points()) > simpleEdges || !monotoneControl(p) {
		if sh := e.keptShape(p, fill, style, fm); sh != nil && sh.atlas {
			return false
		} else if sh != nil && sh.edge != nil {
			e.drawEdges(sh.edge, pe, st, org)
			return true
		}
	}
	outline := p
	if style != nil {
		outline = r.masker.StrokeOutline(p, *style, *fm)
		if outline.IsEmpty() {
			return true // nothing is stroked
		}
		// For cover, if the atlas draws it: the rasterizer's cache keeps
		// an outline from its second computation on, not its first.
		s.outline, s.stroked = outline, true
		rule = gfx.NonZero
	}
	tol, ok := flattenTolerance(fm)
	if !ok {
		return false
	}
	if s.emit == nil {
		s.emit = s.point
	}
	s.m, s.pts, s.cont, s.ok, s.closed = *fm, s.pts[:0], s.cont[:0], true, false
	s.flat.Flatten(outline, tol, s.emit)
	if !s.ok {
		return false
	}
	s.clean()
	if len(s.pts) == 0 {
		return true // no area
	}
	if len(s.pts) > maxShapeEdges {
		return false
	}
	// The pixels the edges that are not horizontal span: the rasterizer's
	// bounds, floor and ceiling on the grid.
	x0, y0 := int64(math.MaxInt64), int64(math.MaxInt64)
	x1, y1 := int64(math.MinInt64), int64(math.MinInt64)
	for c := 0; c+1 < len(s.cont); c++ {
		pts := s.pts[s.cont[c]:s.cont[c+1]]
		for i, a := range pts {
			b := pts[(i+1)%len(pts)]
			if a.y != b.y {
				x0, x1 = min(x0, a.x, b.x), max(x1, a.x, b.x)
				y0, y1 = min(y0, a.y, b.y), max(y1, a.y, b.y)
			}
		}
	}
	if x0 > x1 {
		return true // no area
	}
	rel := image.Rect(int(x0>>8), int(y0>>8), int((x1+255)>>8), int((y1+255)>>8))
	if rel.Dx() > maxEdgeShape || rel.Dy() > maxEdgeShape {
		return false
	}
	// The edges the shader reads: the polygon's own when it is one
	// monotone polygon, whose winding is 0 or ±1 everywhere; otherwise the
	// boundary of what the rule covers (overlap.go). The shape keeps them
	// cut into pieces, but for a monotone polygon of few edges, cut again
	// every frame: a canvas draws thousands, new ones each time, and
	// cutting one costs about what finding it again does. The smooth line
	// of a chart, a thousand edges, costs thirty times that.
	s.edges = s.edges[:0]
	mono := len(s.cont) == 2 && (s.monotone(s.pts, false) || s.monotone(s.pts, true))
	if mono {
		for i, a := range s.pts {
			b := s.pts[(i+1)%len(s.pts)]
			if a.y != b.y {
				s.edges = append(s.edges, edgeLine{float64(a.x), float64(a.y), float64(b.x), float64(b.y), i == 0})
			}
		}
		if vis := st.scissor.Sub(org).Intersect(rel); len(s.edges) == 0 || vis.Empty() {
			return true
		} else if len(s.edges) <= simpleEdges {
			if !r.cutEdges(&s.shape, rel, vis) {
				return false
			}
			e.drawEdges(&s.shape, pe, st, org)
			return true
		}
	}
	// A shape given to the atlas, by union (overlap.go) or for its many
	// pieces, is drawn there from now on.
	sh := e.keptShape(p, fill, style, fm)
	switch {
	case sh != nil && sh.atlas:
		return false
	case sh == nil || sh.edge == nil:
		if !mono && !(style != nil && s.filledIn(p, style, fm)) && !s.union(rule) {
			return false
		}
		es := &s.shape
		if !r.cutEdges(es, rel, image.Rectangle{}) {
			return false
		}
		if !r.roomForEdges(es.bytes() + pathBytes(outline)) {
			e.drawEdges(es, pe, st, org)
			return true
		}
		if !s.keyed {
			s.key, s.keyed = r.shapeKey(p, fill, style, fm), true
		}
		sh = r.coverShapeOf(s.key, outline, fm)
		sh.used = r.frame
		sh.edge = &edgeShape{
			rel: es.rel, box: es.box, oriented: es.oriented,
			pieces: slices.Clone(es.pieces), spans: slices.Clone(es.spans), lines: slices.Clone(es.lines),
		}
		r.edgeBytes += sh.edgeBytes()
	}
	e.drawEdges(sh.edge, pe, st, org)
	return true
}

// cutEdges cuts the shape of r.edge (its edges s.edges, its pixels rel)
// into the pieces of es, and finds the edges of those that overlap vis, or
// of all when vis is empty. A shape of a few edges whose bounding box is
// mostly empty, a line stroked across, is one piece drawn in a
// parallelogram along it (orientedBox). It reports false for a shape of more
// than maxEdgePieces pieces. The pieces, but for those outside vis left out,
// depend on the shape only.
func (r *resources) cutEdges(es *edgeShape, rel, vis image.Rectangle) bool {
	s := &r.edge
	es.rel, es.oriented = rel, false
	es.pieces, es.spans, es.lines = es.pieces[:0], es.spans[:0], es.lines[:0]
	if len(s.edges) > 0 && len(s.edges) <= simpleEdges {
		es.box, es.oriented = s.orientedBox(rel)
	}
	if es.oriented {
		es.lines, _, _ = s.pieceLines(s.edges, rel, false, es.lines, false)
		es.add(edgePiece{rel: rel}, 0)
		return true
	}
	if len(s.edges) == 0 {
		return true
	}
	if !r.edgePieces(rel) {
		return false
	}
	s.split = s.split[:0]
	s.cutPieces(es, s.pieces, s.edges, false, vis)
	s.joinRows(es)
	// Not for a part of the pieces: what draws a shape depends on no region.
	return !vis.Empty() || len(es.pieces) <= maxEdgePieces
}

// fewPieces and fewEdges are the pieces and edges cutPieces does not divide
// further.
const (
	fewPieces = 2
	fewEdges  = 16
)

// cutPieces adds the pieces of a shape to es, those that overlap vis or all
// when it is empty, each with the edges it reads of from (beyond is
// pieceLines'). It divides them in two, by the middle of the pixels they
// span, and gives each half the edges that reach its own: a piece looks at
// the few around it, not at all those of a long curve.
func (s *edgeScratch) cutPieces(es *edgeShape, pieces []edgePiece, from []edgeLine, beyond bool, vis image.Rectangle) {
	var all image.Rectangle
	for i := range pieces {
		all = all.Union(pieces[i].rel)
	}
	if !vis.Empty() && !all.Overlaps(vis) {
		return
	}
	if len(pieces) > fewPieces && len(from) > fewEdges {
		// Twice the middle, and twice the center of each piece.
		mid, k := all.Min.Add(all.Max), 0
		for i, pc := range pieces {
			if c := pc.rel.Min.Add(pc.rel.Max); (all.Dx() >= all.Dy() && c.X < mid.X) || (all.Dx() < all.Dy() && c.Y < mid.Y) {
				pieces[i], pieces[k] = pieces[k], pc
				k++
			}
		}
		if k > 0 && k < len(pieces) {
			for _, half := range [2][]edgePiece{pieces[:k], pieces[k:]} {
				var rel image.Rectangle
				for i := range half {
					rel = rel.Union(half[i].rel)
				}
				at := len(s.split)
				var past bool
				s.split, _, past = s.pieceLines(from, rel, beyond, s.split, true)
				s.cutPieces(es, half, s.split[at:], past, vis)
				s.split = s.split[:at]
			}
			return
		}
	}
	for _, pc := range pieces {
		if !vis.Empty() && !pc.rel.Overlaps(vis) {
			continue
		}
		if pc.even {
			// One pixel tells. A piece that is neither is drawn from its
			// edges like the rest.
			a := pixelArea(from, pc.rel.Min.X, pc.rel.Min.Y)
			if a < 1e-6 {
				continue
			}
			if a > 1-1e-6 {
				es.add(edgePiece{rel: pc.rel, full: true}, len(es.lines))
				continue
			}
		}
		s.cutPiece(es, pc.rel, from, beyond)
	}
}

// add appends to es the piece pc, whose edges are its lines from first on.
func (es *edgeShape) add(pc edgePiece, first int) {
	es.pieces = append(es.pieces, pc)
	es.spans = append(es.spans, [2]int32{int32(first), int32(len(es.lines))})
}

// splitSums is the edges summed, over all the pixels of a piece, that an
// instance more must save: one costs the devices about 50 ns and its
// encoding as much, what the UHD 630 takes for 370 sums and the RTX 3060 Ti
// for 6,000.
const splitSums = 4096

// minSplit is the least width or height of a piece that is cut in two.
const minSplit = 8

// cutPiece adds to es what the edges from, the shape's or those of a piece
// that holds rel, cover of the pixels rel: one piece, or the halves of rel,
// cut the same way, when together they sum fewer edges: where the line of a
// chart crosses a piece from corner to corner, most of its pixels sum all
// the edges of the piece and are near none. beyond is pieceLines'. It
// returns the cost of what it added: the edges summed, and splitSums for
// each piece.
func (s *edgeScratch) cutPiece(es *edgeShape, rel image.Rectangle, from []edgeLine, beyond bool) int {
	first, pieces := len(es.lines), len(es.pieces)
	es.lines, rel, beyond = s.pieceLines(from, rel, beyond, es.lines, true)
	n := len(es.lines) - first
	if n == 0 {
		return 0
	}
	w, h := rel.Dx(), rel.Dy()
	cost := n*w*h + splitSums
	// Two halves cost two instances at least.
	if cost <= 3*splitSums || max(w, h) < minSplit || pieces >= maxEdgePieces {
		es.add(edgePiece{rel: rel}, first)
		return cost
	}
	// The halves take their edges from this piece's, kept aside.
	at := len(s.split)
	s.split = append(s.split, es.lines[first:]...)
	es.lines = es.lines[:first]
	a, b := rel, rel
	if w >= h {
		a.Max.X = rel.Min.X + w/2
		b.Min.X = a.Max.X
	} else {
		a.Max.Y = rel.Min.Y + h/2
		b.Min.Y = a.Max.Y
	}
	halves := s.cutPiece(es, a, s.split[at:at+n], beyond)
	halves += s.cutPiece(es, b, s.split[at:at+n], beyond)
	if halves >= cost {
		es.pieces, es.spans = es.pieces[:pieces], es.spans[:pieces]
		es.lines = append(es.lines[:first], s.split[at:at+n]...)
		es.add(edgePiece{rel: rel}, first)
	} else {
		cost = halves
	}
	s.split = s.split[:at]
	return cost
}

// joinRows joins the pieces of es in a row that read nothing but the
// winding of their left side, the same in each (the long side of a
// panel's border, between its corners), into the first of them: the
// edges at its left side are left of the others' pixels too, and an edge
// left of a pixel adds the part of its row it spans, whatever its x
// (quad.frag's edgeArea), so that each pixel sums the same terms. One
// instance draws the side where there were one per edgePieceSize pixels.
func (s *edgeScratch) joinRows(es *edgeShape) {
	at := s.rowsAt[:0]
	for i := range es.pieces {
		if es.sideOnly(i) {
			at = append(at, int32(i))
		}
	}
	s.rowsAt = at
	if len(at) < 2 {
		return
	}
	slices.SortFunc(at, func(i, j int32) int {
		a, b := es.pieces[i].rel, es.pieces[j].rel
		switch {
		case a.Min.Y != b.Min.Y:
			return a.Min.Y - b.Min.Y
		case a.Max.Y != b.Max.Y:
			return a.Max.Y - b.Max.Y
		}
		return a.Min.X - b.Min.X
	})
	joined := false
	for k, head := 1, at[0]; k < len(at); k++ {
		h, i := &es.pieces[head], &es.pieces[at[k]]
		if i.rel.Min.Y == h.rel.Min.Y && i.rel.Max.Y == h.rel.Max.Y && i.rel.Min.X == h.rel.Max.X && es.sameSide(head, at[k]) {
			h.rel.Max.X = i.rel.Max.X
			i.rel = image.Rectangle{}
			joined = true
			continue
		}
		head = at[k]
	}
	if !joined {
		return
	}
	// Without the pieces joined, and their edges.
	n, lines := 0, es.lines[:0]
	for i, pc := range es.pieces {
		if pc.rel.Empty() && !pc.full {
			continue
		}
		sp := es.spans[i]
		first := int32(len(lines))
		lines = append(lines, es.lines[sp[0]:sp[1]]...)
		es.pieces[n], es.spans[n] = pc, [2]int32{first, int32(len(lines))}
		n++
	}
	es.pieces, es.spans, es.lines = es.pieces[:n], es.spans[:n], lines
}

// sideOnly reports whether the piece i of es reads edges, all at its left
// side (the winding there).
func (es *edgeShape) sideOnly(i int) bool {
	sp, x := es.spans[i], float64(es.pieces[i].rel.Min.X)*256
	if es.pieces[i].full || sp[0] == sp[1] {
		return false
	}
	for _, l := range es.lines[sp[0]:sp[1]] {
		if l.ax != x || l.bx != x {
			return false
		}
	}
	return true
}

// sameSide reports whether the pieces i and j of es (sideOnly) read the
// same edges but for their x.
func (es *edgeShape) sameSide(i, j int32) bool {
	a, b := es.lines[es.spans[i][0]:es.spans[i][1]], es.lines[es.spans[j][0]:es.spans[j][1]]
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if a[k].ay != b[k].ay || a[k].by != b[k].by {
			return false
		}
	}
	return true
}

// drawEdges encodes the pieces of es that show, the whole pixels org of
// its translation away.
func (e *Encoder) drawEdges(es *edgeShape, pe *paintEnc, st *state, org image.Point) {
	vis := st.scissor.Sub(org).Intersect(es.rel)
	if len(es.pieces) == 0 || vis.Empty() || !e.usePaint(pe) {
		return
	}
	for i, pc := range es.pieces {
		if pc.rel.Overlaps(vis) {
			e.edgePiece(pc, es.lines[es.spans[i][0]:es.spans[i][1]], pe, st, org, &es.box, es.oriented)
		}
	}
	e.image = 0
}

// boxMargin is how far beyond a shape the parallelogram an instance is
// drawn in reaches, in pixels: the center of a pixel that touches the shape
// is less than √2/2 from it.
const boxMargin = 0.75

// maxBoxSums is the most edges summed, over all its pixels, by a shape drawn
// as one piece along its longest edge: 128 times what an instance more must
// save (splitSums). A line has few pixels, 3,000 px of one 40 px wide half a
// million sums; a panel turned by 30 degrees leaves as much of its bounding
// box empty, and summed its 32 edges at each of its three million pixels,
// where cutting it leaves half a million sums along its sides.
const maxBoxSums = 128 * splitSums

// orientedBox returns the corners, in the order of the strip quad.vert
// draws and relative to the whole pixels of the shape's translation, of a
// rectangle along the shape's longest edge that holds the center of every
// pixel the shape touches, and whether it is enough smaller than rel
// (whose pixels the shape spans) to be worth it, and its pixels sum few
// edges: a line stroked across, whose bounding box is mostly empty.
func (s *edgeScratch) orientedBox(rel image.Rectangle) (box [4][2]float64, ok bool) {
	var dx, dy, best float64
	for c := 0; c+1 < len(s.cont); c++ {
		pts := s.pts[s.cont[c]:s.cont[c+1]]
		for i, a := range pts {
			b := pts[(i+1)%len(pts)]
			ex, ey := float64(b.x-a.x), float64(b.y-a.y)
			if l := float64(ex*ex) + float64(ey*ey); l > best { // fusion-safe (ADR-041)
				dx, dy, best = ex, ey, l
			}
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
	if area := (s1 - s0) * (t1 - t0); area > 0.75*float64(rel.Dx()*rel.Dy()) || area*float64(len(s.edges)) > maxBoxSums {
		return box, false
	}
	// The point at (u, v) is u*d + v*n, n = (-dy, dx).
	at := func(u, v float64) [2]float64 {
		return [2]float64{float64(u*dx) - float64(v*dy), float64(u*dy) + float64(v*dx)}
	}
	return [4][2]float64{at(s0, t0), at(s1, t0), at(s0, t1), at(s1, t1)}, true
}

// pieceLines appends to lines the edges the piece of the pixels rel of the
// shape whose edges are from (or of a larger piece, whose edges from are)
// reads, in units of the grid: those that reach it, and for the runs of
// edges left of it, or above or below it, vertical edges at its left side
// (see the top of the file). With trim, the runs are summed into the
// winding they give that side, and it returns the pixels of rel the edges
// may cover; otherwise each run is one edge, and it returns rel.
//
// beyond: an edge of the shape that crosses the rows of rel, right of it,
// may be missing from from; and what pieceLines returns last is that of the
// edges it appended.
func (s *edgeScratch) pieceLines(from []edgeLine, rel image.Rectangle, beyond bool, lines []edgeLine, trim bool) ([]edgeLine, image.Rectangle, bool) {
	left, right := float64(rel.Min.X)*256, float64(rel.Max.X)*256
	top, bottom := float64(rel.Min.Y)*256, float64(rel.Max.Y)*256
	first := len(lines)
	s.steps = s.steps[:0]
	run, ry0, ry1 := false, 0.0, 0.0
	gap := true // the edge before was not appended
	for i := range from {
		l := &from[i]
		if l.brk && run {
			lines, run = s.endRun(lines, trim, left, ry0, ry1, top, bottom), false
		}
		if max(l.ax, l.bx) <= left || max(l.ay, l.by) <= top || min(l.ay, l.by) >= bottom {
			if !run {
				run, ry0 = true, l.ay
			}
			ry1, gap = l.by, true
			continue
		}
		if run {
			lines, run = s.endRun(lines, trim, left, ry0, ry1, top, bottom), false
		}
		if min(l.ax, l.bx) >= right {
			beyond, gap = true, true
			continue // right of every pixel: nothing
		}
		lines = append(lines, edgeLine{l.ax, l.ay, l.bx, l.by, l.brk || gap})
		gap = false
	}
	if run {
		lines = s.endRun(lines, trim, left, ry0, ry1, top, bottom)
	}
	// The runs, summed: the left side's winding, one vertical edge for
	// each unit of it over each span where it holds, however many runs meet
	// inside the span: joinRows compares the edges of neighbors.
	real, steps := len(lines), s.steps
	if len(steps) > 2 {
		slices.SortFunc(steps, cmpStep)
	}
	w, since := 0, 0.0
	for k := 0; k < len(steps); {
		y, was := steps[k].y, w
		for ; k < len(steps) && steps[k].y == y; k++ {
			w += int(steps[k].d)
		}
		if w == was {
			continue
		}
		a, b := since, y
		if was < 0 {
			a, b = b, a
		}
		for range max(was, -was) {
			lines = append(lines, edgeLine{left, a, left, b, true})
		}
		since = y
	}
	switch {
	case len(lines) == first:
		return lines, image.Rectangle{}, beyond
	case !trim:
		return lines, rel, beyond
	}
	// The pixels the edges may cover. A pixel sums the edges left of it
	// and those that cross it: in a row no edge reaches, or left of every
	// edge, it has nothing; right of every edge it has the winding there,
	// in every row.
	x0, x1, y0, y1 := right, left, bottom, top
	for i := first; i < len(lines); i++ {
		lx0, lx1, ly0, ly1 := minMax(lines[i].ax, lines[i].bx, lines[i].ay, lines[i].by)
		if lx0 < x0 {
			x0 = lx0
		}
		if lx1 > x1 {
			x1 = lx1
		}
		if ly0 < y0 {
			y0 = ly0
		}
		if ly1 > y1 {
			y1 = ly1
		}
	}
	y0, y1 = max(y0, top), min(y1, bottom)
	reach := image.Rect(int(math.Floor(x0/256)), int(math.Floor(y0/256)), rel.Max.X, int(math.Ceil(y1/256)))
	if xr := int(math.Ceil(x1 / 256)); real == len(lines) && xr < reach.Max.X {
		// Right of every edge, with no winding at the left side: the
		// edges' windings cancel at every height (the shape's winding far
		// right is 0) unless an edge right of the piece crosses its rows.
		// Those make it worth a look when there are pixels to save.
		if !beyond || (reach.Max.X-xr)*reach.Dy() >= coverCell*coverCell && s.cancel(lines[first:], top, bottom) {
			reach.Max.X = xr
		}
	}
	return lines, reach.Intersect(rel), beyond
}

// endRun ends a run of edges from y0 to y1 left of, above or below a
// piece: with sum, as a change of the winding of its left side (s.steps);
// otherwise as one vertical edge there, if it spans the piece's rows.
func (s *edgeScratch) endRun(lines []edgeLine, sum bool, left, y0, y1, top, bottom float64) []edgeLine {
	if sum {
		s.steps = addStep(s.steps, y0, y1, top, bottom)
	} else if y0 != y1 && max(y0, y1) > top && min(y0, y1) < bottom {
		lines = append(lines, edgeLine{left, y0, left, y1, true})
	}
	return lines
}

// cancel reports whether the windings of lines cancel at every height
// from top to bottom.
func (s *edgeScratch) cancel(lines []edgeLine, top, bottom float64) bool {
	steps := s.steps[:0]
	for _, l := range lines {
		steps = addStep(steps, l.ay, l.by, top, bottom)
	}
	s.steps = steps
	return zeroWinding(steps)
}

// minMax returns the smaller and larger of ax and bx, then of ay and by.
func minMax(ax, bx, ay, by float64) (x0, x1, y0, y1 float64) {
	x0, x1, y0, y1 = ax, bx, ay, by
	if bx < ax {
		x0, x1 = bx, ax
	}
	if by < ay {
		y0, y1 = by, ay
	}
	return
}

// yStep is a change of the winding at the height y (on the grid) by d.
type yStep struct {
	y float64
	d int32
}

// addStep appends the steps of an edge from the height y0 to y1 within
// top and bottom: the winding grows by one from y0 to y1 when the edge
// goes down (its area to its right is positive, see quad.frag).
func addStep(steps []yStep, y0, y1, top, bottom float64) []yStep {
	d := int32(1)
	if y1 < y0 {
		y0, y1, d = y1, y0, -1
	}
	if y0, y1 = max(y0, top), min(y1, bottom); y0 < y1 {
		steps = append(steps, yStep{y0, d}, yStep{y1, -d})
	}
	return steps
}

// zeroWinding reports whether the steps, sorted here, leave the winding 0
// at every height.
func zeroWinding(steps []yStep) bool {
	slices.SortFunc(steps, cmpStep)
	w := 0
	for k := 0; k < len(steps); {
		for y := steps[k].y; k < len(steps) && steps[k].y == y; k++ {
			w += int(steps[k].d)
		}
		if w != 0 {
			return false
		}
	}
	return true
}

func cmpStep(a, b yStep) int {
	switch {
	case a.y < b.y:
		return -1
	case a.y > b.y:
		return 1
	}
	return 0
}

// edgePiece encodes a piece of a shape drawn from its edges, which reads
// lines: in the parallelogram box (relative to org) if oriented, otherwise
// in its rectangle.
func (e *Encoder) edgePiece(pc edgePiece, lines []edgeLine, pe *paintEnc, st *state, org image.Point, box *[4][2]float64, oriented bool) {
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
	if len(lines) == 0 {
		return // nothing is covered
	}
	// The edges relative to the instance's origin (whole pixels and
	// multiples of 1/256 below 2^15, exact in float32, but where contours
	// cross).
	first := len(f.Edges) / EdgeSize
	ox, oy := float64(org.X-quad.Min.X), float64(org.Y-quad.Min.Y)
	for _, l := range lines {
		f.Edges = append(f.Edges, float32(l.ax/256+ox), float32(l.ay/256+oy), float32(l.bx/256+ox), float32(l.by/256+oy))
	}
	var b [4][2]float64
	if oriented {
		for k := range b {
			b[k] = [2]float64{float64(org.X) + box[k][0], float64(org.Y) + box[k][1]}
		}
	} else {
		x0, y0, x1, y1 := float64(quad.Min.X), float64(quad.Min.Y), float64(quad.Max.X), float64(quad.Max.Y)
		b = [4][2]float64{{x0, y0}, {x1, y0}, {x0, y1}, {x1, y1}}
	}
	in.floats(SlotShape, b[0][0], b[0][1], b[1][0], b[1][1])
	in.floats(SlotShape+1, b[2][0], b[2][1], b[3][0], b[3][1])
	e.src = coverSrc{rect: dev, edges: true, first: first, count: len(lines)}
	e.emit(&in, FlagCoverEdges|flags, st, quad, &e.src)
}

// edgePieces cuts the shape of r.edge, whose pixels are rel, into the
// pieces cutPiece starts from (see the top of the file and pieces.go). It
// reports false when they are more than maxEdgePieces.
func (r *resources) edgePieces(rel image.Rectangle) bool {
	s := &r.edge
	s.pieces = s.pieces[:0]
	if rel.Dx() <= edgePieceSize && rel.Dy() <= edgePieceSize {
		s.pieces = append(s.pieces, edgePiece{rel: rel})
		return true
	}
	g := pieceGrid{org: rel.Min, w: (rel.Dx() + coverCell - 1) / coverCell, h: (rel.Dy() + coverCell - 1) / coverCell, runs: &r.runs}
	if n := g.w * g.h; cap(r.cells) < n {
		r.cells = make([]uint8, n)
	} else {
		r.cells = r.cells[:n]
		clear(r.cells)
	}
	g.marked = r.cells
	// Every edge of the polygons bounds the inside, the horizontal ones
	// too, and those of the union's boundary lie on them.
	for c := 0; c+1 < len(s.cont); c++ {
		pts := s.pts[s.cont[c]:s.cont[c+1]]
		for i, a := range pts {
			b := pts[(i+1)%len(pts)]
			g.line(float64(a.x)/256, float64(a.y)/256, float64(b.x)/256, float64(b.y)/256, pieceDepth)
		}
	}
	// The pieces along the edges are smaller than the atlas's: every
	// pixel of a piece sums the edges that reach it, those of a shape's
	// corner too in a piece that spans a whole side. Where nothing but
	// vertical edges cross the cells from top to bottom, the sides of a
	// panel's border, a piece is as long as they are: its pixels sum the
	// same few.
	for class, limit := range [3]int{0, maxEdgeShape, edgePieceSize} {
		r.rectBuf = g.rects(uint8(class), rel, limit, r.rectBuf[:0])
		for _, u := range r.rectBuf {
			s.pieces = append(s.pieces, edgePiece{rel: u, even: class == 0})
		}
	}
	return len(s.pieces) <= maxEdgePieces
}
