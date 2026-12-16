package raster

import (
	"math"
	"math/bits"
	"slices"

	"github.com/kuronosu/tela/internal/gfx"
)

// Overlapping contours.
//
// The accumulation of fill.go sums the signed areas of the lines of a row:
// the prefix sum of a pixel is the integral of the winding number over it,
// and the fill rule is applied to that integral. That is the exact covered
// area wherever a pixel sees only two windings, 0 and one other of
// magnitude 1 (or, for NonZero, only windings of one sign that are all
// nonzero, a covered pixel). Where contours of one path overlap within a
// pixel (the outlines of variable fonts, strokes, a line that comes back on
// itself), the pixel mixes windings 0 and 2, or 1 and -1, and the integral
// overstates or cancels the coverage: a pixel whose half is covered twice
// gets 1.
//
// Skia's analytic rasterizer (SkScan_AAAPath) walks the edges of a row in x
// order with a running winding and covers only the spans the rule says are
// inside, so it covers the union; vello_cpu applies the rule to the
// integral, as Tela did. Tela keeps the integral where it is exact and
// covers the union where it is not.
//
// The union is defined pixel by pixel (ADR-337), by what the accumulation
// uses too: the parts of the row's lines inside the pixel, cut at its sides
// at whole heights of the grid, and the winding along its left side, the sum
// of everything left of it (winding). Strips of the pixel where the parts
// keep their x order are walked with a running winding (cell); the windings
// seen say whether the integral is exact, and if not the pixel takes the
// area where the rule's inside is. Nothing else of the row has a say, so:
//
//   - the result does not depend on the region: a curve outside it that is
//     replaced by its chord (flattenCulled) leaves the winding along the
//     sides of the pixels inside as it was;
//   - the cost of a pixel is that of its own lines.
//
// Most rows need none of that. split keeps the pieces of a row in x order
// and divides them into groups that close: the winding is 0 on both sides
// of a group at every height, and no two groups share a pixel column. Only
// the columns of groups are composited. A group of two monotone chains (the
// lines of a subpath between two turns in y) that do not overlap in x is
// exact: most groups of most paths. The pixels of the others are looked at
// one by one (cells).
//
// Every value is an integer: the result is the same on every architecture.

// allCells makes the pixels of every group be looked at, for the test that
// compares the result with that of the groups left out.
var allCells bool

// group is a run of the pieces of a row, in x order, that closes: at every
// height of the row its winding is 0 on both sides of it, and no other piece
// of the row reaches the pixel columns it touches.
type group struct {
	i0, i1     int // its pieces
	xmin, xmax int32
	simple     bool // its integral is exact (split, closeGroup)
}

// columns is a range of pixel columns, relative to unionRow.cx0.
type columns struct{ c0, c1 int32 }

// heights is a set of heights strictly inside a row, as offsets from its top.
type heights [one / 64]uint64

func (h *heights) set(y int32) { h[y>>6&(one/64-1)] |= 1 << (y & 63) }

// after returns the first height of h above y (0 <= y < one), or one.
func (h *heights) after(y int32) int32 {
	y++
	for i := y >> 6; i < int32(len(h)); i++ {
		if b := h[i] >> (y & 63); b != 0 {
			return y + int32(bits.TrailingZeros64(b))
		}
		y = (i + 1) << 6
	}
	return one
}

// winding is the winding number along a vertical line through a row: at its
// top, and by how much it changes at each height below it.
type winding struct {
	top  int32
	jump [one]int32
	at   heights // where jump is not 0
	n    int     // how many they are
}

// add adds d to the winding between the heights y0 and y1.
func (w *winding) add(y0, y1, d int32) {
	if y0 == y1 {
		return
	}
	if y0 == 0 {
		w.top += d
	} else {
		w.change(y0, d)
	}
	if y1 < one {
		w.change(y1, -d)
	}
}

func (w *winding) change(y, d int32) {
	j := &w.jump[y&(one-1)]
	was := *j
	*j += d
	if was == 0 {
		w.n++
	} else if *j != 0 {
		return
	} else {
		w.n--
	}
	w.at[y>>6&(one/64-1)] ^= 1 << (y & 63)
}

// bounds returns the lowest and the highest winding.
func (w *winding) bounds() (lo, hi int32) {
	lo, hi = w.top, w.top
	if w.n > 0 {
		v := w.top
		for y := w.at.after(0); y < one; y = w.at.after(y) {
			v += w.jump[y]
			lo, hi = min(lo, v), max(hi, v)
		}
	}
	return lo, hi
}

// reset makes the winding 0 everywhere.
func (w *winding) reset() {
	w.top = 0
	if w.n > 0 {
		for y := w.at.after(0); y < one; y = w.at.after(y) {
			w.jump[y] = 0
		}
		w.at, w.n = heights{}, 0
	}
}

// unionRow holds the pieces of a row and the scratch of its groups.
type unionRow struct {
	pieces []piece // the pieces of the current row, in x order
	rest   []piece // scratch of sort
	groups []group
	spans  []columns // the columns the groups touch
	left   winding   // left of the current piece or pixel
	walks  []walk
	lines  []line
	dense  []line // scratch of cell
	strip  []cross
	work   int // the lines that cell looked at, strip by strip (TestUnionWork)
}

// spanGap is the number of empty columns that split the coverage of a row
// into spans composited apart.
const spanGap = 4

// row writes the coverage of the row from top on, whose pieces are u.pieces
// and whose accumulation is acc, to mask, clearing acc, and returns the
// spans of mask it wrote; the rest of the row is not covered.
func (u *unionRow) row(acc []int64, mask []uint8, top, cx0 int64, w int, rule gfx.FillRule) []columns {
	u.sort()
	u.split(int32(top))
	spans := u.spans[:0]
	for i := range u.groups {
		g := &u.groups[i]
		c0, c1 := g.columns(cx0, w)
		if c0 >= c1 {
			continue
		}
		if n := len(spans); n > 0 && c0-spans[n-1].c1 < spanGap {
			spans[n-1].c1 = c1
		} else {
			spans = append(spans, columns{c0, c1})
		}
	}
	u.spans = spans
	for _, s := range spans {
		coverRow(acc[s.c0:s.c1], mask[s.c0:s.c1], rule)
		acc[s.c1] = 0 // the rest of the sum, which is 0 past a group
	}
	for i := range u.groups {
		if g := &u.groups[i]; !g.simple || allCells {
			if c0, c1 := g.columns(cx0, w); c0 < c1 {
				u.cells(mask[:c1], int(c0), u.pieces[g.i0:g.i1], int32(top), int32(cx0), rule)
			}
		}
	}
	return spans
}

// columns returns the columns that g touches of the w from cx0 on.
func (g *group) columns(cx0 int64, w int) (c0, c1 int32) {
	return int32(max(int64(g.xmin)>>fracBits-cx0, 0)), int32(min((int64(g.xmax)+one-1)>>fracBits-cx0, int64(w)))
}

// sort sorts the pieces of the row by xl, then xr, then edge. Those that go
// on from the row above come first and are nearly in order: the pieces are
// sorted by insertion until that has moved too many (the pieces that start
// in a row of a dense path), and the rest apart, then merged.
func (u *unionRow) sort() {
	ps := u.pieces
	moves := 4*len(ps) + 64
	for i := 1; i < len(ps); i++ {
		if ps[i].cmp(&ps[i-1]) >= 0 {
			continue
		}
		p := ps[i]
		j := i
		for ; j > 0 && p.cmp(&ps[j-1]) < 0; j-- {
			ps[j] = ps[j-1]
		}
		ps[j] = p
		if moves -= i - j; moves >= 0 {
			continue
		}
		rest := append(u.rest[:0], ps[i+1:]...)
		u.rest = rest
		slices.SortFunc(rest, func(a, b piece) int { return a.cmp(&b) })
		j = len(rest) - 1
		for k := len(ps) - 1; j >= 0; k-- {
			if i >= 0 && ps[i].cmp(&rest[j]) > 0 {
				ps[k] = ps[i]
				i--
			} else {
				ps[k] = rest[j]
				j--
			}
		}
		return
	}
}

func (p *piece) cmp(q *piece) int {
	if p.xl != q.xl {
		return int(p.xl) - int(q.xl)
	}
	if p.xr != q.xr {
		return int(p.xr) - int(q.xr)
	}
	return int(p.i) - int(q.i)
}

// split divides the row into its groups.
func (u *unionRow) split(top int32) {
	ps := u.pieces
	groups := u.groups[:0]
	for i := 0; i < len(ps); {
		// Two chains that start and end together, one beside the other, and
		// close: most groups.
		i0 := i
		var cs [2]struct{ dir, ya, yb, h, xl, xr int32 }
		n := 0
		for ; n < 2 && i < len(ps); n++ {
			p := &ps[i]
			c := &cs[n]
			c.dir, c.ya, c.yb, c.h, c.xl, c.xr = p.dir, p.ya, p.yb, p.yb-p.ya, p.xl, p.xr
			for i++; i < len(ps) && ps[i].chain == p.chain; i++ {
				q := &ps[i]
				c.ya, c.yb, c.h, c.xr = min(c.ya, q.ya), max(c.yb, q.yb), c.h+q.yb-q.ya, max(c.xr, q.xr)
			}
		}
		if a, b := &cs[0], &cs[1]; n == 2 && a.dir != b.dir && a.ya == b.ya && a.yb == b.yb &&
			a.h == a.yb-a.ya && b.h == a.h && a.xr <= b.xl && (i == len(ps) || gap(b.xr, ps[i].xl)) {
			groups = append(groups, group{i0: i0, i1: i, xmin: a.xl, xmax: b.xr, simple: true})
			continue
		}
		g := u.closeGroup(i0, top)
		i = g.i1
		groups = append(groups, g)
	}
	u.groups = groups
}

// gap reports whether what starts at x1 is past the columns of what ends
// at x0.
func gap(x0, x1 int32) bool { return x1 > x0 && x1>>fracBits >= (x0+one-1)>>fracBits }

// closeGroup returns the group that starts at the piece i. It is simple if
// its chains are one beside the other: each starts right of those before,
// where the winding is then u.left, and that is never other than 0 and 1, or
// 0 and -1.
func (u *unionRow) closeGroup(i int, top int32) group {
	ps := u.pieces
	g := group{i0: i, xmin: ps[i].xl, xmax: ps[i].xl, simple: true}
	w := &u.left
	chain := ps[i].chain
	lo, hi := int32(0), int32(0)
	for {
		p := &ps[i]
		if g.simple && p.chain != chain {
			chain = p.chain
			l, h := w.bounds()
			lo, hi = min(lo, l), max(hi, h)
			g.simple = p.xl >= g.xmax && exactBetween(lo, hi, gfx.NonZero)
		}
		w.add(p.ya-top, p.yb-top, p.dir)
		g.xmax = max(g.xmax, p.xr)
		if i++; i == len(ps) || w.n == 0 && w.top == 0 && gap(g.xmax, ps[i].xl) {
			break
		}
	}
	g.i1 = i
	if w.n != 0 || w.top != 0 { // only a path with a NaN: every subpath is closed
		w.reset()
		g.xmin, g.xmax, g.simple = -coordLimit<<fracBits, coordLimit<<fracBits, false
	}
	return g
}

// walk is a piece on its way through the columns of a row, from left to
// right: its height, from the row's top, at the left side of the current
// column, or where it starts in it.
type walk struct {
	xl, xr int32
	yl, yr int32
	dir    int32
	y      int32
}

// atX returns the height of the piece at the side X of a column (xl < X < xr),
// as accumulatePiece does.
func (k *walk) atX(X int32) int32 {
	return k.yl + int32(div(int64(X-k.xl)*int64(k.yr-k.yl), int64(k.xr-k.xl)))
}

// line is the part of a piece inside a pixel: from (xa, ya) down to (xb, yb),
// relative to the pixel's corner, y in fixed point and x 256 times finer.
type line struct {
	xa, xb, ya, yb int32
	dir            int32
}

// at returns x at the height y (ya <= y <= yb).
func (l *line) at(y int32) int32 {
	switch y {
	case l.ya:
		return l.xa
	case l.yb:
		return l.xb
	}
	return l.xa + (y-l.ya)*(l.xb-l.xa)/(l.yb-l.ya)
}

// cells gives the pixels of mask from the column c on whose integral is not
// exact, and which the pieces ps of one group reach, the coverage of the
// union.
func (u *unionRow) cells(mask []uint8, c int, ps []piece, top, cx0 int32, rule gfx.FillRule) {
	w := &u.left
	walks := u.walks[:0]
	next := 0
	for ; c < len(mask); c++ {
		X := (cx0 + int32(c)) << fracBits
		for ; next < len(ps) && ps[next].xl < X+one; next++ {
			p := &ps[next]
			k := walk{xl: p.xl, xr: p.xr, yl: p.ya - top, yr: p.yb - top, dir: p.dir}
			if p.xa > p.xb {
				k.yl, k.yr = k.yr, k.yl
			}
			k.y = k.yl
			if k.xl < X { // only in the first column
				k.y = k.yr
				if k.xr > X {
					k.y = k.atX(X)
				}
				w.add(min(k.yl, k.y), max(k.yl, k.y), k.dir)
				if k.xr <= X {
					continue
				}
			}
			walks = append(walks, k)
		}
		if len(walks) == 0 {
			// Nothing up to the next piece: one value.
			end := len(mask)
			if next < len(ps) {
				end = min(end, int(ps[next].xl>>fracBits-cx0))
			}
			if w.n > 0 {
				if a, ok := u.cell(nil, rule); !ok {
					for i := range mask[c:end] {
						mask[c+i] = a
					}
				}
			}
			c = end - 1
			continue
		}
		lines := u.lines[:0]
		n := 0
		for i := range walks {
			k := &walks[i]
			y, end := k.yr, k.xr
			if k.xr > X+one {
				y, end = k.atX(X+one), X+one
			}
			if y != k.y {
				l := line{xa: (max(k.xl, X) - X) << fracBits, xb: (end - X) << fracBits, ya: k.y, yb: y, dir: k.dir}
				if y < k.y {
					l.xa, l.xb, l.ya, l.yb = l.xb, l.xa, l.yb, l.ya
				}
				lines = append(lines, l)
			}
			if k.xr > X+one {
				k.y = y
				walks[n] = *k
				n++
			}
		}
		walks, u.lines = walks[:n], lines
		if a, ok := u.cell(lines, rule); !ok {
			mask[c] = a
		}
		for i := range lines {
			w.add(lines[i].ya, lines[i].yb, lines[i].dir)
		}
	}
	w.reset()
	u.walks = walks[:0]
}

// cross is a line across a strip of a pixel: x at the strip's top and
// bottom, and their sum.
type cross struct {
	xt, xb, mid int32
	dir         int32
	l           int32 // its index
}

// The bounds on the work of a pixel, which depend on its own lines alone, as
// all of it does. With more than fewLines lines, its heights are rounded to
// multiples of coarse, a 64th of a pixel: it is cut into 64 strips at most,
// not 256, so that the cost of a line does not grow with their number. Past
// maxLines lines it keeps its integral, as a path without overlaps does.
//
// The stroked line of a chart with k points per pixel column puts 7*k lines
// at most in a pixel, 118 for 20,000 points over 1200 pixels (TestUnionWork
// has some): the union is kept up to twice as many. 2000 random lines across
// 1000 x 1000 pixels put 21 in one. What passes the limit is a thousand lines
// in a band of a few pixels, or through one point.
const (
	fewLines = 32
	coarse   = 4
	maxLines = 256
)

// cell returns the coverage of a pixel by what rule says is inside, where
// lines are the parts of lines in it and u.left is the winding along its
// left side. ok reports that its windings make its integral exact: the
// coverage is that, and not a. The order of lines, which it may change, does
// not matter.
func (u *unionRow) cell(lines []line, rule gfx.FillRule) (a uint8, ok bool) {
	w := &u.left
	lo, hi := w.bounds()
	for i := range lines {
		if d := lines[i].dir; d < 0 {
			lo += d
		} else {
			hi += d
		}
	}
	if len(lines) > maxLines || exactBetween(lo, hi, rule) {
		return 0, true
	}

	grain := int32(1)
	if len(lines) > fewLines {
		grain = coarse
		u.dense = append(u.dense[:0], lines...)
		lines = u.dense
	}
	snap := func(y int32) int32 { return (y + grain/2) &^ (grain - 1) }
	var levels heights // where strips end: where lines do and cross, and the winding changes
	if w.n > 0 {
		for y := w.at.after(0); y < one; y = w.at.after(y) {
			levels.set(snap(y) & (one - 1)) // the strips start at 0, set or not
		}
	}
	sorted := true
	for i := range lines {
		l := &lines[i]
		l.ya, l.yb = snap(l.ya), snap(l.yb)
		levels.set(l.ya & (one - 1))
		levels.set(l.yb & (one - 1))
		sorted = sorted && (i == 0 || lines[i-1].ya <= l.ya)
	}
	if !sorted {
		slices.SortFunc(lines, func(a, b line) int { return int(a.ya - b.ya) })
	}

	s := u.strip[:0] // the lines of the strip, in x order
	next := 0
	lo, hi = math.MaxInt32, math.MinInt32 // the windings seen
	var area int32                        // of the inside, 2*one*one*one the pixel's
	v, j := w.top, w.at.after(0)
	for y0 := int32(0); y0 < one; {
		y1 := levels.after(y0)
		n := 0
		for i := range s {
			if c := s[i]; lines[c.l].yb > y0 {
				c.xt = c.xb
				s[n] = c
				n++
			}
		}
		s = s[:n]
		for ; next < len(lines) && lines[next].ya <= y0; next++ {
			if l := &lines[next]; l.yb > y0 {
				s = append(s, cross{xt: l.xa, dir: l.dir, l: int32(next)})
			}
		}
		for {
			u.work += len(s) + 1
			for i := range s {
				c := &s[i]
				c.xb = lines[c.l].at(y1)
				c.mid = c.xt + c.xb
			}
			for i := 1; i < len(s); i++ {
				for k := i; k > 0 && (s[k].mid < s[k-1].mid || s[k].mid == s[k-1].mid && s[k].xt < s[k-1].xt); k-- {
					s[k], s[k-1] = s[k-1], s[k]
				}
			}
			// Cut where lines cross; those that do nearer to the strip's
			// top than grain have the order below it.
			crossed := false
			for i := 1; i < len(s); i++ {
				dt, db := s[i-1].xt-s[i].xt, s[i-1].xb-s[i].xb
				if dt > 0 && db < 0 || dt < 0 && db > 0 {
					if t := (y1 - y0) * dt / (dt - db) &^ (grain - 1); t > 0 {
						levels.set(y0 + t)
						crossed = true
					}
				}
			}
			if !crossed {
				break
			}
			y1 = levels.after(y0)
		}
		for ; j < one && snap(j) <= y0; j = w.at.after(j) {
			v += w.jump[j]
		}
		wind, at, length := v, int32(0), int32(0)
		for i := range s {
			if x := s[i].mid; x > at {
				lo, hi = min(lo, wind), max(hi, wind)
				if inside(wind, rule) {
					length += x - at
				}
				at = x
			}
			wind += s[i].dir
		}
		if at < 2*one*one {
			lo, hi = min(lo, wind), max(hi, wind)
			if inside(wind, rule) {
				length += 2*one*one - at
			}
		}
		area += length * (y1 - y0)
		y0 = y1
	}
	u.strip = s
	return coverage(int64(area+one/2)>>fracBits, gfx.NonZero), exactBetween(lo, hi, rule)
}

func inside(w int32, rule gfx.FillRule) bool {
	if rule == gfx.EvenOdd {
		return w&1 != 0
	}
	return w != 0
}

// exactBetween reports whether the integral of a pixel whose parts have
// windings from lo to hi is its exact coverage under rule: NonZero with 0
// and 1, 0 and -1, or all nonzero of one sign (covered); EvenOdd with two
// consecutive windings, |a - 2*round(a/2)| of whose integral a is the area
// of the odd one.
func exactBetween(lo, hi int32, rule gfx.FillRule) bool {
	if lo >= 0 && hi <= 1 || lo >= -1 && hi <= 0 {
		return true
	}
	if rule == gfx.EvenOdd {
		return lo >= 1 && hi <= 2 || lo >= -2 && hi <= -1
	}
	return lo >= 1 || hi <= -1
}
