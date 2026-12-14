package raster

import (
	"math"
	"slices"

	"github.com/kuronosu/tela/internal/gfx"
)

// Fixed-point geometry. Device coordinates are snapped to a grid of 1/256
// pixel (24.8 fixed point in int64) before coverage is computed, so that the
// accumulation is exact integer arithmetic.
const (
	fracBits = 8
	one      = 1 << fracBits // one device pixel in fixed point
	// coordLimit bounds device coordinates (in pixels): geometry is clipped
	// to [-coordLimit, coordLimit] before it is snapped. With 8 fractional
	// bits the fixed-point coordinates stay below 2^28 and every product in
	// the walk below fits in int64 (at most 2^29 * 2^29).
	coordLimit = 1 << 20
	// fullCov is the accumulated value of a fully covered pixel: the area
	// unit is 1/(2*one*one) square pixels.
	fullCov = 2 * one * one
)

// FlattenTolerance is the maximum distance, in device pixels, between a
// curve and the polyline that replaces it before rasterization.
var FlattenTolerance float32 = 0.1

// fix snaps a device coordinate, already clamped to ±coordLimit, to the
// fixed-point grid (round half up). v*one is exact.
func fix(v float64) int64 { return int64(math.Floor(v*one + 0.5)) }

// cov8 converts an area in units of 1/65536 square pixels (0..65536) to an
// 8-bit coverage, rounding to nearest.
func cov8(a int64) uint8 { return uint8((a*255 + 1<<15) >> 16) }

// edge is a line of the path being filled, in fixed point, oriented
// downward: y0 < y1. dir is +1 if the original line went down, -1 if it went
// up. chain numbers the monotone chains of the path: consecutive lines of a
// subpath that go the same way share it (union.go).
type edge struct {
	x0, y0, x1, y1 int64
	dir, chain     int32
}

// xAt returns the x coordinate of the edge at height y (y0 <= y <= y1),
// computed from the endpoints alone so that it does not depend on where the
// walk started. Division truncates toward zero, which keeps it monotonic.
func (e *edge) xAt(y int64) int64 {
	switch y {
	case e.y0:
		return e.x0
	case e.y1:
		return e.x1
	}
	return e.x0 + (y-e.y0)*(e.x1-e.x0)/(e.y1-e.y0)
}

// edgeKey is the top of edges[i], to sort the edges.
type edgeKey struct {
	y0 int64
	i  int32
}

// pathFiller collects the edges of one fill, then rasterizes them.
type pathFiller struct {
	edges  []edge
	sorted []edge // the other buffer of edges, for the sort
	keys   []edgeKey
	active []int32
	ax     []int64 // x of the active edges at the top of the row
	acc    []int64 // accumulation row: acc[i] belongs to column cx0+i
	mask   []uint8

	// Subpath state while adding a flattened path, in device space.
	start, last [2]float64
	open        bool

	// Chains while adding edges: the number of the last one, the direction
	// of the last edge (0 at the start of a subpath) and where the edges of
	// the current subpath start.
	chain    int32
	lastDir  int32
	subStart int

	u unionRow // the rows where contours overlap (union.go)
}

func (f *pathFiller) reset() {
	f.edges = f.edges[:0]
	f.open = false
	f.chain = 0
	f.lastDir = 0
	f.subStart = 0
}

// moveTo starts a new subpath, closing the previous one.
func (f *pathFiller) moveTo(x, y float64) {
	f.closePath()
	f.start = [2]float64{x, y}
	f.last = f.start
	f.open = true
}

func (f *pathFiller) lineTo(x, y float64) {
	f.addLine(f.last[0], f.last[1], x, y)
	f.last = [2]float64{x, y}
}

// closePath closes the current subpath with a line to its start (paths are
// filled as if every subpath were closed).
func (f *pathFiller) closePath() {
	if f.open && f.last != f.start {
		f.addLine(f.last[0], f.last[1], f.start[0], f.start[1])
	}
	f.last = f.start
	f.endChains()
}

// endChains ends the chains of the current subpath. Its first and last
// chains meet at its start, so they are one if they go the same way.
func (f *pathFiller) endChains() {
	if n := len(f.edges); n > f.subStart {
		first, last := &f.edges[f.subStart], f.edges[n-1].chain
		if last != first.chain && f.edges[n-1].dir == first.dir {
			for i := n - 1; i > f.subStart && f.edges[i].chain == last; i-- {
				f.edges[i].chain = first.chain
			}
		}
	}
	f.subStart = len(f.edges)
	f.lastDir = 0
}

// addLine clips the device-space line to the fixed box ±coordLimit and
// stores it. The clip does not depend on the region being rendered. Parts
// above or below the box are dropped (no row of the box sees them); parts
// left or right of it are replaced by vertical lines on the box boundary,
// which keeps the winding of everything inside.
func (f *pathFiller) addLine(x0, y0, x1, y1 float64) {
	const lim = coordLimit
	if x0 != x0 || y0 != y0 || x1 != x1 || y1 != y1 { // NaN: cannot happen with finite input
		return
	}
	if y0 == y1 { // horizontal: contributes nothing
		return
	}
	if (y0 <= -lim && y1 <= -lim) || (y0 >= lim && y1 >= lim) {
		return
	}
	if y0 < -lim || y1 < -lim || y0 > lim || y1 > lim {
		// Clip with the downward orientation; clipY restores the original.
		if y0 < y1 {
			f.clipY(x0, y0, x1, y1, false)
		} else {
			f.clipY(x1, y1, x0, y0, true)
		}
		return
	}
	f.splitX(x0, y0, x1, y1)
}

// clipY clips a downward line (y0 < y1) to the box vertically. reversed says
// the original line went up.
func (f *pathFiller) clipY(x0, y0, x1, y1 float64, reversed bool) {
	const lim = coordLimit
	dx, dy := x1-x0, y1-y0
	nx0, ny0, nx1, ny1 := x0, y0, x1, y1
	if y0 < -lim {
		t := (-lim - y0) / dy
		nx0, ny0 = x0+float64(t*dx), -lim
	}
	if y1 > lim {
		t := (lim - y0) / dy
		nx1, ny1 = x0+float64(t*dx), lim
	}
	if reversed {
		f.splitX(nx1, ny1, nx0, ny0)
	} else {
		f.splitX(nx0, ny0, nx1, ny1)
	}
}

// splitX splits the line at x = ±coordLimit and replaces the outside parts
// by vertical lines on the boundary.
func (f *pathFiller) splitX(x0, y0, x1, y1 float64) {
	const lim = coordLimit
	for _, b := range [2]float64{-lim, lim} {
		if (x0 < b) != (x1 < b) && x0 != b && x1 != b {
			t := (b - x0) / (x1 - x0)
			ym := y0 + float64(t*(y1-y0))
			f.splitX(x0, y0, b, ym)
			f.splitX(b, ym, x1, y1)
			return
		}
	}
	f.addFixed(clampLim(x0), y0, clampLim(x1), y1)
}

func clampLim(x float64) float64 { return min(max(x, -coordLimit), coordLimit) }

// addFixed snaps a line inside the box and stores it as an edge.
func (f *pathFiller) addFixed(x0, y0, x1, y1 float64) {
	e := edge{x0: fix(x0), y0: fix(y0), x1: fix(x1), y1: fix(y1), dir: 1}
	if e.y0 == e.y1 {
		return
	}
	if e.y0 > e.y1 {
		e.x0, e.y0, e.x1, e.y1 = e.x1, e.y1, e.x0, e.y0
		e.dir = -1
	}
	if e.dir != f.lastDir {
		f.chain++
		f.lastDir = e.dir
	}
	e.chain = f.chain
	f.edges = append(f.edges, e)
}

// rasterize fills the collected edges under rule, restricted to the device
// pixels of b.clip, and composites through b.
func (f *pathFiller) rasterize(rule gfx.FillRule, b *blitter) {
	if len(f.edges) == 0 {
		return
	}
	minX, minY := int64(math.MaxInt64), int64(math.MaxInt64)
	maxX, maxY := int64(math.MinInt64), int64(math.MinInt64)
	for i := range f.edges {
		e := &f.edges[i]
		minX = min(minX, e.x0, e.x1)
		maxX = max(maxX, e.x0, e.x1)
		minY = min(minY, e.y0)
		maxY = max(maxY, e.y1)
	}
	// Pixel bounds of the path, intersected with the clip. Left of minX and
	// right of maxX the winding is 0 (every subpath is closed).
	cx0 := max(int(minX>>fracBits), b.clip.Min.X)
	cx1 := min(int((maxX+one-1)>>fracBits), b.clip.Max.X)
	ry0 := max(int(minY>>fracBits), b.clip.Min.Y)
	ry1 := min(int((maxY+one-1)>>fracBits), b.clip.Max.Y)
	if cx0 >= cx1 || ry0 >= ry1 {
		return
	}
	w := cx1 - cx0
	if cap(f.acc) < w+1 {
		f.acc = make([]int64, w+1)
	}
	acc := f.acc[:w+1]
	clear(acc)
	if cap(f.mask) < w {
		f.mask = make([]uint8, w)
	}
	mask := f.mask[:w]

	// Sort the edges by their top. Sorting keys and gathering moves less
	// than sorting the edges, and gives the same order (the same algorithm
	// sees the same comparisons), equal tops included.
	keys := f.keys[:0]
	for i := range f.edges {
		keys = append(keys, edgeKey{f.edges[i].y0, int32(i)})
	}
	slices.SortFunc(keys, func(a, b edgeKey) int {
		switch {
		case a.y0 < b.y0:
			return -1
		case a.y0 > b.y0:
			return 1
		}
		return 0
	})
	sorted := f.sorted[:0]
	for _, k := range keys {
		sorted = append(sorted, f.edges[k.i])
	}
	f.edges, f.sorted, f.keys = sorted, f.edges[:0], keys[:0]
	// The active edges, and their x at the top of the row: an edge that
	// goes on from the row above starts where its piece there ended.
	active, ax := f.active[:0], f.ax[:0]
	next := 0
	for y := ry0; y < ry1; y++ {
		top := int64(y) << fracBits
		bot := top + one
		for next < len(f.edges) && f.edges[next].y0 < bot {
			if e := &f.edges[next]; e.y1 > top {
				active = append(active, int32(next))
				ax = append(ax, e.xAt(max(e.y0, top)))
			}
			next++
		}
		n := 0
		u := &f.u
		u.pieces = u.pieces[:0]
		for i, ei := range active {
			// Every active edge has a piece in the row: y0 < bot, y1 > top.
			e := &f.edges[ei]
			ya, yb := max(e.y0, top), min(e.y1, bot)
			pc := piece{e: e, ya: ya, yb: yb, xa: ax[i], xb: e.xAt(yb)}
			accumulatePiece(acc, &pc, int64(e.dir), int64(cx0), w)
			u.pieces = append(u.pieces, pc)
			if e.y1 > bot {
				active[n], ax[n] = ei, pc.xb
				n++
			}
		}
		active, ax = active[:n], ax[:n]

		var lo, hi int
		switch {
		case sweepAll:
			lo, hi = u.overlapRow(acc, mask, top, bot, int64(cx0), w, rule)
		case u.simple(top, bot):
			lo, hi = coverRow(acc, mask, w, rule)
		default:
			lo, hi = u.cover(acc, mask, top, bot, int64(cx0), w, rule)
		}
		acc[w] = 0
		if lo < hi {
			b.mask(y, cx0+lo, mask[lo:hi])
		}
	}
	f.active, f.ax = active[:0], ax[:0]
}

// coverage converts an accumulated signed area (units of 1/fullCov square
// pixels) to an 8-bit coverage under the fill rule.
func coverage(s int64, rule gfx.FillRule) uint8 {
	if s < 0 {
		s = -s
	}
	if rule == gfx.EvenOdd {
		s &= 2*fullCov - 1
		if s > fullCov {
			s = 2*fullCov - s
		}
	} else if s >= fullCov {
		return 255
	}
	return uint8((s*255 + fullCov/2) >> (2*fracBits + 1))
}

// coverRow writes the coverage of the prefix sums of acc[:w] to mask,
// clearing acc as it goes, and returns the range of mask that is not zero.
// The coverage changes only where acc is not zero: most of a row is not.
// (A function of its own, so that its loop keeps its variables in
// registers.)
func coverRow(acc []int64, mask []uint8, w int, rule gfx.FillRule) (lo, hi int) {
	acc, mask = acc[:w], mask[:w]
	var s int64
	var c uint8
	lo = w
	for i := range acc {
		if a := acc[i]; a != 0 {
			s += a
			acc[i] = 0
			c = coverage(s, rule)
		}
		mask[i] = c
		if c != 0 {
			if lo == w {
				lo = i
			}
			hi = i + 1
		}
	}
	return lo, hi
}

// piece is the part of an edge within one pixel row: from (xa, ya) to
// (xb, yb), ya < yb, both on the edge (xAt).
type piece struct {
	e              *edge
	ya, yb, xa, xb int64
}

// at returns x on the piece at height y (ya <= y <= yb).
func (p *piece) at(y int64) int64 {
	switch y {
	case p.ya:
		return p.xa
	case p.yb:
		return p.xb
	}
	return p.e.xAt(y)
}

// accumulatePiece adds the contribution of the piece p, with sign sg, to
// acc, whose element i belongs to pixel column cx0+i; w columns are kept and
// acc has w+1 elements.
//
// For a part of the piece inside one cell, from (xs, ys) to (xe, ye) with x
// relative to the cell's left side, the cell gets dy*(2*one - xs - xe) (twice
// the area to the right of the part, times one) and the next cell gets the
// rest, dy*(xs + xe), so that every cell to the right sees the full
// dy*2*one. Parts left of cx0 add their whole dy*2*one to acc[0]; parts
// right of the kept columns are dropped.
func accumulatePiece(acc []int64, p *piece, sg, cx0 int64, w int) {
	ya, yb, xa, xb := p.ya, p.yb, p.xa, p.xb
	if xa == xb {
		c := xa >> fracBits
		i := c - cx0
		dy := (yb - ya) * sg
		switch {
		case i < 0:
			acc[0] += dy * 2 * one
		case i < int64(w):
			xs := 2 * (xa - c<<fracBits)
			acc[i] += dy * (2*one - xs)
			acc[i+1] += dy * xs
		}
		return
	}
	// Walk left to right; if the piece goes right to left, swap the ends and
	// negate the sign (every part's dy changes sign).
	xl, yl, xr, yr := xa, ya, xb, yb
	if xl > xr {
		xl, yl, xr, yr = xr, yr, xl, yl
		sg = -sg
	}
	dx, dyl := xr-xl, yr-yl
	// yAt returns y at the vertical cell boundary X (xl < X < xr), in closed
	// form, so that the split at cx0 matches a full walk exactly.
	yAt := func(X int64) int64 { return yl + (X-xl)*dyl/dx }

	cl := xl >> fracBits
	cr := (xr - 1) >> fracBits // last cell with a part of positive width
	end := cx0 + int64(w)      // first column not kept
	c := cl
	ys := yl
	if cl < cx0 {
		if cr < cx0 {
			acc[0] += dyl * sg * 2 * one
			return
		}
		ys = yAt(cx0 << fracBits)
		acc[0] += (ys - yl) * sg * 2 * one
		c = cx0
	}
	for ; c <= cr && c < end; c++ {
		X0 := c << fracBits
		xs := max(xl, X0) - X0
		xe := min(xr, X0+one) - X0
		var ye int64
		if c == cr {
			ye = yr
		} else {
			ye = yAt(X0 + one)
		}
		dy := (ye - ys) * sg
		i := c - cx0
		sum := xs + xe
		acc[i] += dy * (2*one - sum)
		acc[i+1] += dy * sum
		ys = ye
	}
}
