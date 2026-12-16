package raster

import (
	"math/bits"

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
// The union of a row is defined by the sweep of all its pieces (sweep): the
// row is cut into strips at every end of a piece and at every crossing,
// where the pieces keep their x order (a strip where every piece goes on
// into the next one of its chain, in the same order, extends the one above),
// the pieces of each strip are walked with a running winding, and the parts
// of pieces where the rule's inside starts or ends, the union's boundary,
// are accumulated apart. The windings that reach each pixel say whether its
// integral is exact; if not, it takes the union's value (patch).
//
// Most of a row needs none of that, and the rest of this file finds out what
// does, with the same result bit for bit:
//
//   - split keeps the pieces of the row in x order and divides them into
//     groups that close: the winding is 0 on both sides of a group at every
//     height, and no two groups share a pixel column, so neither the
//     integral nor the union of one reaches another. Only the columns of
//     groups are composited. A row whose monotone chains (the lines of a
//     subpath between two turns in y) do not overlap in x, with no windings
//     but 0 and one value of magnitude 1, is done: most rows of most paths.
//   - In other rows, a group whose chains stay apart (strict) is exact too.
//   - In the rest of the groups, apart cuts the strips only at the ends of
//     the group's own pieces, and finds whether pieces cross. If not, these
//     strips give the windings and the boundary that the sweep would.
//   - Groups where pieces cross are swept, together, since each crossing
//     cuts the strips of all of them, and at the heights where pieces of
//     any group end (levels, breaks).
//
// The groups left out of a sweep can only differ from it by the rounding of
// x: at a height where the sweep would have cut them and apart did not, two
// lines that nearly touch may swap. keepOrder looks at those, and if some
// do, the whole row is swept (rare).
//
// Every value is an integer: the result is the same on every architecture,
// and does not depend on the region (the windings and their boundaries are
// geometric; a curve culled to its chord (flattenCulled) changes neither
// inside the clip).

// sweepAll makes every group of every row be swept, for the tests that
// compare the result with that of the groups left out.
var sweepAll bool

// group is a run of the pieces of a row, in x order, that closes: at every
// height of the row its winding is 0 on both sides of it, and no other piece
// of the row reaches the pixel columns it touches.
type group struct {
	i0, i1     int // its pieces
	xmin, xmax int32
	whole      bool // every piece crosses the whole row
	simple     bool // see split
	strict     bool // simple, and its chains do not even touch
	swept      bool // swept: its marks and parts are the sweep's
	m0, m1     int  // its marks, if not swept
	p0, p1     int  // its parts, if not swept
}

// block is a monotone chain within a group: its direction and the heights
// of its pieces in the row, and the x where they start.
type block struct {
	chain, dir int32
	ys, ye     int32
	h          int32 // the sum of the heights of its pieces
	x          int32
	xmax, i    int32 // only in chainsOf: i is its first edge
}

// columns is a range of pixel columns, relative to unionRow.cx0.
type columns struct{ c0, c1 int32 }

// heights is a set of heights strictly inside a row, as offsets from its top.
type heights [one / 64]uint64

func (h *heights) set(y int64) { h[y>>6&(one/64-1)] |= 1 << (y & 63) }

func (h *heights) has(y int64) bool { return h[y>>6&(one/64-1)]>>(y&63)&1 != 0 }

// after returns the first height of h above y (0 <= y < one), or one.
func (h *heights) after(y int64) int64 {
	y++
	for i := y >> 6; i < int64(len(h)); i++ {
		if b := h[i] >> (y & 63); b != 0 {
			return y + int64(bits.TrailingZeros64(b))
		}
		y = (i + 1) << 6
	}
	return one
}

// unionRow holds the pieces of a row and the scratch of its groups.
type unionRow struct {
	pieces []piece // the pieces of the current row, in x order
	groups []group
	spans  []columns // the columns the groups touch
	levels heights   // where a piece starts or ends

	// Scratch of split: the net direction of the pieces that start and end
	// at each height, and the last group that each chain was seen in.
	jumps  [one]int32
	seen   []uint64
	stamp  uint64
	blocks []block

	// The groups that are not simple (overlaps).
	sw     []sweep // the state of the pieces
	strip  []int32 // the pieces in the current strip, in x order
	marks  []mark
	parts  []part // the union's boundary
	near   []nearPair
	order  []int32 // the swept pieces, by their top
	lv     []int64 // the heights that cut the sweep's strips
	breaks heights // where goesOn fails because of a group not swept
	cuts   []int64 // where the sweep cut strips at crossings
	ats    []int64 // scratch of goesOn
	subs   []int32
	bad    []uint64 // scratch of patch

	top, bot, cx0 int64
	w             int
	rule          gfx.FillRule
}

// sweep is the state of a piece in a group that is not simple: x at the top
// and the bottom of the current strip, and the run of strips where the piece
// bounds the union the same way (run: +1 entering it, -1 leaving it, 0
// inside or outside). Only for the sweep: x at the level li (atLevel), the x
// range of the piece, and of those it follows, in the span of strips being
// walked, and the one it follows (-1: none).
type sweep struct {
	xt, xbot int64
	mid      int64 // xt + xbot
	runFrom  int64
	run      int64
	lo, hi   int64
	x        int64
	li       int32
	pred     int32
}

// mark says that a part of the row with winding category cat reaches the
// columns [p0, p1) of the row (relative to cx0).
type mark struct {
	cat    int32
	p0, p1 int32
}

// part is a run of a piece on the union's boundary: its part between the
// heights y0 and y1, with the sign sg.
type part struct {
	k      int32
	sg     int64
	y0, y1 int64
}

// nearPair says that the pieces p and q, neighbors between y0 and y1, p on
// the left, come closer than nearGap at one of the two heights.
type nearPair struct {
	p, q   int32
	y0, y1 int64
}

// nearGap is a distance, in fixed point, that two lines have to keep at two
// heights for their x rounded at any height between (xAt, off by less than
// 1 each) to stay apart: more than 2 of it are left for the lines, and more
// than 0 for x rounded again.
const nearGap = 4

// spanGap is the number of empty columns that split the coverage of a row
// into spans composited apart.
const spanGap = 4

// row writes the coverage of the row [top, bot), whose pieces are u.pieces
// and whose accumulation is acc, to mask, clearing acc, and returns the
// spans of mask it wrote; the rest of the row is not covered.
func (u *pathFiller) row(acc []int64, mask []uint8, top, bot, cx0 int64, w int, rule gfx.FillRule) []columns {
	u.top, u.bot, u.cx0, u.w, u.rule = top, bot, cx0, w, rule
	sortPieces(u.pieces)
	simple := u.split()
	spans := u.spans[:0]
	strict := true
	for i := range u.groups {
		g := &u.groups[i]
		c0, c1 := u.columnsOf(g)
		if c0 >= c1 {
			continue
		}
		strict = strict && g.strict
		if n := len(spans); n > 0 && c0-int(spans[n-1].c1) < spanGap {
			spans[n-1].c1 = int32(c1)
		} else {
			spans = append(spans, columns{int32(c0), int32(c1)})
		}
	}
	u.spans = spans
	for _, s := range spans {
		coverRow(acc[s.c0:s.c1], mask[s.c0:s.c1], rule)
		acc[s.c1] = 0 // the rest of the sum, which is 0 past a group
	}
	if !simple && !strict || sweepAll {
		u.overlaps(mask)
	}
	return spans
}

// columnsOf returns the columns of the row that g touches.
func (u *unionRow) columnsOf(g *group) (c0, c1 int) {
	return int(max(int64(g.xmin)>>fracBits-u.cx0, 0)), int(min((int64(g.xmax)+one-1)>>fracBits-u.cx0, int64(u.w)))
}

// sortPieces sorts the pieces of a row by xl, then xr, then edge. Those that
// go on from the row above are nearly in order.
func sortPieces(ps []piece) {
	for i := 1; i < len(ps); i++ {
		if !ps[i].less(&ps[i-1]) {
			continue
		}
		p := ps[i]
		j := i
		for ; j > 0 && p.less(&ps[j-1]); j-- {
			ps[j] = ps[j-1]
		}
		ps[j] = p
	}
}

func (p *piece) less(q *piece) bool {
	if p.xl != q.xl {
		return p.xl < q.xl
	}
	if p.xr != q.xr {
		return p.xr < q.xr
	}
	return p.i < q.i
}

// split divides the row into its groups and reports whether the integral of
// every pixel of the row is its exact coverage by their chains alone: the x
// ranges of the monotone chains of the row do not overlap, and the windings,
// for every part of the row where the same chains are present, are 0 and one
// value of magnitude 1.
func (u *pathFiller) split() bool {
	ps := u.pieces
	top, bot := int32(u.top), int32(u.bot)
	groups, bs := u.groups[:0], u.blocks[:0]
	all, strict := true, true
	sign := int32(0)
	for i := 0; i < len(ps); {
		// Two chains that start and end together, and close: most groups.
		i0, b0 := i, len(bs)
		var xm [2]int32
		for range 2 {
			if i == len(ps) {
				break
			}
			p := &ps[i]
			b := block{chain: p.chain, dir: p.dir, ys: p.ya, ye: p.yb, h: p.yb - p.ya, x: p.xl}
			m := p.xr
			for i++; i < len(ps) && ps[i].chain == b.chain; i++ {
				q := &ps[i]
				b.ys, b.ye, b.h, m = min(b.ys, q.ya), max(b.ye, q.yb), b.h+q.yb-q.ya, max(m, q.xr)
			}
			xm[len(bs)-b0] = m
			bs = append(bs, b)
		}
		if len(bs)-b0 == 2 {
			a, b := &bs[b0], &bs[b0+1]
			if a.dir != b.dir && a.ys == b.ys && a.ye == b.ye && a.h == a.ye-a.ys && b.h == a.h && xm[0] <= b.x && (i == len(ps) || gap(xm[1], ps[i].xl)) {
				g := group{i0: i0, i1: i, xmin: a.x, xmax: xm[1], whole: i-i0 == 2 && a.ys == top && a.ye == bot, simple: true, strict: xm[0] < b.x}
				strict = strict && g.strict
				if sign == 0 {
					sign = a.dir
				}
				all = all && sign == a.dir
				groups = append(groups, g)
				continue
			}
		}
		g, d := u.closeGroup(i0, &bs, b0)
		i = g.i1
		strict = strict && g.strict
		if sign == 0 {
			sign = d
		}
		all = all && g.simple && sign == d
		groups = append(groups, g)
	}
	u.groups, u.blocks = groups, bs
	if all && !strict {
		// A chain in two groups goes over what is between them. (It changes
		// nothing in strict groups.)
		u.stamp++
		for i := range bs {
			if u.sawChain(bs[i].chain) {
				return false
			}
		}
	}
	return all
}

// gap reports whether what starts at x1 is past the columns of what ends
// at x0.
func gap(x0, x1 int32) bool { return x1 > x0 && x1>>fracBits >= (x0+one-1)>>fracBits }

// sawChain records that the chain c was seen since the last change of
// u.stamp, and reports whether it had been.
func (u *unionRow) sawChain(c int32) bool {
	if int(c) >= len(u.seen) {
		u.seen = append(u.seen, make([]uint64, int(c)+1-len(u.seen))...)
	}
	was := u.seen[c] == u.stamp
	u.seen[c] = u.stamp
	return was
}

// closeGroup returns the group that starts at the piece i, its winding if it
// is simple, and puts its chains in bs from b0 on.
func (u *unionRow) closeGroup(i int, blocks *[]block, b0 int) (group, int32) {
	ps := u.pieces
	top, bot := int32(u.top), int32(u.bot)
	g := group{i0: i, xmin: ps[i].xl, whole: true, simple: true, strict: true}
	bs := (*blocks)[:b0]
	u.stamp++
	odd := false
	xm := ps[i].xl
	var atTop int32 // the winding right of the pieces at the row's top
	open := 0       // the heights where it changes
	for {
		p := &ps[i]
		if p.ya == top {
			atTop += p.dir
		} else {
			open += u.jump(p.ya-top, p.dir)
			g.whole = false
		}
		if p.yb != bot {
			open += u.jump(p.yb-top, -p.dir)
			g.whole = false
		}
		if n := len(bs); n > b0 && bs[n-1].chain == p.chain {
			b := &bs[n-1]
			b.ys, b.ye, b.h = min(b.ys, p.ya), max(b.ye, p.yb), b.h+p.yb-p.ya
		} else {
			if n > b0 && p.xl <= xm {
				g.strict = false
				g.simple = g.simple && p.xl == xm
			}
			odd = u.sawChain(p.chain) || odd
			bs = append(bs, block{chain: p.chain, dir: p.dir, ys: p.ya, ye: p.yb, h: p.yb - p.ya})
		}
		xm = max(xm, p.xr)
		if i++; i == len(ps) || atTop == 0 && open == 0 && gap(xm, ps[i].xl) {
			break
		}
	}
	g.i1, g.xmax = i, xm
	if atTop != 0 || open != 0 { // cannot happen: every subpath is closed
		u.jumps = [one]int32{}
		g.xmin, g.xmax = -coordLimit<<fracBits, coordLimit<<fracBits
		g.simple = false
	}
	if g.simple && odd {
		g.strict = false
		bs, g.simple = chainsOf(bs[:b0], ps[g.i0:g.i1])
	}
	*blocks = bs
	d := int32(0)
	if g.simple {
		d = u.oneWinding(bs[b0:])
	}
	g.simple = d != 0
	g.strict = g.strict && g.simple
	return g, d
}

// jump adds d to the change of the winding at the height y and returns how
// many more heights have one.
func (u *unionRow) jump(y, d int32) int {
	j := &u.jumps[y&(one-1)]
	was := *j
	*j += d
	switch {
	case was == 0:
		return 1
	case *j == 0:
		return -1
	}
	return 0
}

// chainsOf appends to bs the chains of the pieces of a group, in x order, and
// reports whether their x ranges do not overlap. closeGroup finds that out by
// itself unless the pieces of a chain are not together in x order.
func chainsOf(bs []block, ps []piece) ([]block, bool) {
	b0 := len(bs)
	for i := range ps {
		// Chains in the order of their first edges, to break ties.
		p := &ps[i]
		j := b0
		for j < len(bs) && bs[j].chain != p.chain {
			j++
		}
		if j == len(bs) {
			bs = append(bs, block{chain: p.chain, dir: p.dir, ys: p.ya, ye: p.yb, h: p.yb - p.ya, x: p.xl, xmax: p.xr, i: p.i})
			continue
		}
		b := &bs[j]
		b.ys, b.ye, b.h = min(b.ys, p.ya), max(b.ye, p.yb), b.h+p.yb-p.ya
		b.x, b.xmax, b.i = min(b.x, p.xl), max(b.xmax, p.xr), min(b.i, p.i)
	}
	less := func(a, b *block) bool {
		if a.x != b.x {
			return a.x < b.x
		}
		if a.xmax != b.xmax {
			return a.xmax < b.xmax
		}
		return a.i < b.i
	}
	for i := b0 + 1; i < len(bs); i++ {
		for j := i; j > b0 && less(&bs[j], &bs[j-1]); j-- {
			bs[j], bs[j-1] = bs[j-1], bs[j]
		}
	}
	for i := b0 + 1; i < len(bs); i++ {
		if bs[i-1].xmax > bs[i].x {
			return bs, false
		}
	}
	return bs, true
}

// oneWinding returns the winding other than 0 between the blocks bs, in x
// order, at every height of the row, or 0 if there are several.
func (u *unionRow) oneWinding(bs []block) int32 {
	var ends heights
	for i := range bs {
		b := &bs[i]
		if b.h != b.ye-b.ys {
			return 0 // a part of the chain is in another group
		}
		if int64(b.ys) > u.top {
			ends.set(int64(b.ys) - u.top)
		}
		if int64(b.ye) < u.bot {
			ends.set(int64(b.ye) - u.top)
		}
	}
	var sign int32
	for y0 := u.top; y0 < u.bot; {
		y1 := u.top + ends.after(y0-u.top)
		var w int32
		for i := range bs {
			b := &bs[i]
			if int64(b.ys) > y0 || int64(b.ye) < y1 {
				continue
			}
			w += b.dir
			if w != 0 {
				if sign == 0 {
					sign = w
				}
				if w != sign {
					return 0
				}
			}
		}
		y0 = y1
	}
	return sign
}

// overlaps gives the pixels of mask where the integral is not exact the
// coverage of the union, in a row with groups that are not strict.
func (u *pathFiller) overlaps(mask []uint8) {
	ps := u.pieces
	if cap(u.sw) < len(ps) {
		u.sw = make([]sweep, len(ps), 2*len(ps))
	}
	u.sw = u.sw[:len(ps)]
	u.marks, u.parts, u.near, u.cuts = u.marks[:0], u.parts[:0], u.near[:0], u.cuts[:0]
	u.levels, u.breaks = heights{}, heights{}
	for i := range ps {
		if y := int64(ps[i].ya); y > u.top {
			u.levels.set(y - u.top)
		}
		if y := int64(ps[i].yb); y < u.bot {
			u.levels.set(y - u.top)
		}
	}
	swept, strict := false, false
	for i := range u.groups {
		g := &u.groups[i]
		if g.strict && !sweepAll {
			strict = true
			continue
		}
		m, p, n := len(u.marks), len(u.parts), len(u.near)
		if sweepAll || !u.apart(g) {
			g.swept, swept = true, true
			u.marks, u.parts, u.near = u.marks[:m], u.parts[:p], u.near[:n]
			continue
		}
		g.m0, g.m1, g.p0, g.p1 = m, len(u.marks), p, len(u.parts)
	}
	m, p := len(u.marks), len(u.parts)
	if swept {
		if strict {
			u.findBreaks()
		}
		u.sweep()
	}
	if !u.keepOrder() {
		// Rare: sweep the whole row.
		for i := range u.groups {
			u.groups[i].swept = true
		}
		m, p = 0, 0
		u.marks, u.parts = u.marks[:0], u.parts[:0]
		u.breaks = heights{}
		u.sweep()
	}
	for i := range u.groups {
		g := &u.groups[i]
		if g.swept {
			u.patch(mask, g, u.marks[m:], u.parts[p:])
		} else if !g.simple {
			u.patch(mask, g, u.marks[g.m0:g.m1], u.parts[g.p0:g.p1])
		}
	}
}

// apart walks the strips of the group g, cut at the ends of its pieces, and
// records its windings and the parts of its pieces on the union's boundary.
// It reports false, with the records incomplete, if two pieces cross in a
// strip, or coincide.
func (u *pathFiller) apart(g *group) bool {
	ps, sw := u.pieces, u.sw
	top, bot := u.top, u.bot
	var lv heights
	if !g.whole {
		for i := g.i0; i < g.i1; i++ {
			if y := int64(ps[i].ya); y > top {
				lv.set(y - top)
			}
			if y := int64(ps[i].yb); y < bot {
				lv.set(y - top)
			}
		}
	}
	var breaks heights
	s := u.strip[:0]
	defer func() { u.strip = s[:0] }()
	for y0 := top; y0 < bot; {
		y1 := top + lv.after(y0-top)
		starts := u.subs[:0]
		for k := g.i0; k < g.i1; k++ {
			if p := &ps[k]; int64(p.ya) == y0 {
				q := &sw[k]
				q.xt, q.xbot, q.run, q.runFrom = int64(p.xa), u.at(p, y1), 0, y0
				starts = append(starts, int32(k))
			}
		}
		u.subs = starts
		// The pieces that go on, and in the place of those that end here the
		// next ones of their chains; moved is whether goesOn would fail.
		moved := false
		n := 0
		for _, k := range s {
			p := &ps[k]
			if int64(p.yb) > y0 {
				q := &sw[k]
				q.xt, q.xbot = q.xbot, u.at(p, y1)
				s[n] = k
				n++
				continue
			}
			u.endRun(k, y0)
			j := 0
			for j < len(starts) && (ps[starts[j]].chain != p.chain || ps[starts[j]].xa != p.xb) {
				j++
			}
			if j == len(starts) {
				moved = true
				continue
			}
			s[n] = starts[j]
			n++
			starts[j] = starts[len(starts)-1]
			starts = starts[:len(starts)-1]
		}
		moved = moved || len(starts) > 0
		s = append(s[:n], starts...)
		for i := 1; i < len(s); i++ {
			for j := i; j > 0; j-- {
				a, b := &sw[s[j]], &sw[s[j-1]]
				if a.xt > b.xt || a.xt == b.xt && a.xbot >= b.xbot {
					break
				}
				s[j], s[j-1] = s[j-1], s[j]
				moved = true
			}
		}
		if moved && y0 > top {
			breaks.set(y0 - top)
		}
		for j := 1; j < len(s); j++ {
			p, q := &sw[s[j-1]], &sw[s[j]]
			d0, d1 := q.xt-p.xt, q.xbot-p.xbot
			if d1 < 0 || d0 == 0 && d1 == 0 {
				return false
			}
			if (d0 < nearGap || d1 < nearGap) && len(u.groups) > 1 {
				u.near = append(u.near, nearPair{s[j-1], s[j], y0, y1})
			}
		}
		if len(s) == 0 {
			u.mark(catZero, 0, 0, false, false)
		} else {
			u.mark(catZero, 0, max(sw[s[0]].xt, sw[s[0]].xbot), false, true)
		}
		var w int64
		for j, k := range s {
			q := &sw[k]
			in0 := inside(w, u.rule)
			w += int64(ps[k].dir)
			var st int64
			if in1 := inside(w, u.rule); in0 != in1 {
				st = -1
				if in1 {
					st = 1
				}
			}
			if st != q.run {
				u.endRun(k, y0)
				q.run, q.runFrom = st, y0
			}
			lo := min(q.xt, q.xbot)
			if j+1 == len(s) {
				u.mark(category(w), lo, 0, true, false)
			} else {
				r := &sw[s[j+1]]
				u.mark(category(w), lo, max(r.xt, r.xbot), true, true)
			}
		}
		y0 = y1
	}
	for _, k := range s {
		u.endRun(k, bot)
	}
	for i, b := range breaks {
		u.breaks[i] |= b
	}
	return true
}

// keepOrder reports whether the pieces of u.near keep their order at every
// height where the sweep of the whole row would cut its strips.
func (u *pathFiller) keepOrder() bool {
	for i := range u.near {
		n := &u.near[i]
		p, q := &u.pieces[n.p], &u.pieces[n.q]
		for y := n.y0; ; {
			y = u.top + u.levels.after(y-u.top)
			if y >= n.y1 {
				break
			}
			if u.at(p, y) >= u.at(q, y) {
				return false
			}
		}
		for _, y := range u.cuts {
			if n.y0 < y && y < n.y1 && u.at(p, y) >= u.at(q, y) {
				return false
			}
		}
	}
	return true
}

// sweep walks the strips of all the groups marked swept, which begin and end
// where pieces of the row do (u.levels) and where pieces cross, and records
// their windings and the parts of their pieces on the union's boundary.
func (u *pathFiller) sweep() {
	ps, sw := u.pieces, u.sw
	lv := u.lv[:0]
	for y := int64(0); y < one; y = u.levels.after(y) {
		lv = append(lv, u.top+y)
	}
	lv = append(lv, u.bot)
	u.lv = lv
	s := u.strip[:0]
	// The pieces by their top (most start at the row's).
	ord := u.order[:0]
	for pass := range 2 {
		n := len(ord)
		for i := range u.groups {
			g := &u.groups[i]
			if !g.swept || g.whole && pass == 1 {
				continue
			}
			for k := g.i0; k < g.i1; k++ {
				if (int64(ps[k].ya) == u.top) == (pass == 0) {
					sw[k].li = -1
					ord = append(ord, int32(k))
				}
			}
		}
		if pass == 1 {
			for i := n + 1; i < len(ord); i++ {
				for j := i; j > n && ps[ord[j]].ya < ps[ord[j-1]].ya; j-- {
					ord[j], ord[j-1] = ord[j-1], ord[j]
				}
			}
		}
	}
	u.order = ord
	next := 0
	// Strips: between two levels, or less where pieces cross. The strips
	// whose pieces only go on into the next ones of their chains, in the
	// same order, make one span, walked once.
	var span int64 // where the span not walked yet starts, if open
	open := false
	for li := 0; li+1 < len(lv); li++ {
		L, target := lv[li], lv[li+1]
		for L < target {
			if open && u.goesOn(s, ord, &next, L, li+1) {
				L = target
				continue
			}
			if open {
				u.walk(s, span)
			}
			n := 0
			for _, k := range s {
				if yb := int64(ps[k].yb); yb <= L {
					u.endRun(k, yb)
				} else {
					sw[k].xt = sw[k].xbot // the bottom of the last strip
					s[n] = k
					n++
				}
			}
			s = s[:n]
			for ; next < len(ord) && int64(ps[ord[next]].ya) <= L; next++ {
				k := ord[next]
				sw[k].run, sw[k].runFrom, sw[k].xt = 0, L, int64(ps[k].xa)
				s = append(s, k)
			}
			// Cut the strip at the first crossing until its pieces keep
			// their order (a strip of 1/256 pixel is taken as it is).
			L2 := target
			for {
				for _, k := range s {
					q := &sw[k]
					if L2 == target {
						q.xbot = u.atLevel(k, li+1)
					} else {
						q.xbot = u.at(&ps[k], L2)
					}
					q.mid = q.xt + q.xbot
				}
				for i := 1; i < len(s); i++ {
					for j := i; j > 0 && u.before(s[j], s[j-1]); j-- {
						s[j], s[j-1] = s[j-1], s[j]
					}
				}
				c := crossing(sw, s, L, L2)
				if c >= L2 {
					break
				}
				L2 = c
				u.cuts = append(u.cuts, c)
			}
			for _, k := range s {
				q := &sw[k]
				q.lo, q.hi, q.pred = min(q.xt, q.xbot), max(q.xt, q.xbot), -1
			}
			span, open = L, true
			L = L2
		}
	}
	if open {
		u.walk(s, span)
	}
	for _, k := range s {
		u.endRun(k, int64(ps[k].yb))
	}
	u.strip = s[:0]
}

// findBreaks puts in u.breaks the heights where a piece of a strict group
// ends and no piece of its chain goes on from there, or starts and goes on
// from none. (apart does it for the groups it walks, where the order of the
// pieces may change too.)
func (u *unionRow) findBreaks() {
	for i := range u.groups {
		g := &u.groups[i]
		if !g.strict || g.whole {
			continue
		}
		ps := u.pieces[g.i0:g.i1]
		for i := range ps {
			p := &ps[i]
			up, down := int64(p.ya) == u.top, int64(p.yb) == u.bot
			for j := 0; j < len(ps) && !(up && down); j++ {
				if q := &ps[j]; q.chain == p.chain {
					up = up || q.yb == p.ya && q.xb == p.xa
					down = down || q.ya == p.yb && q.xa == p.xb
				}
			}
			if !up {
				u.breaks.set(int64(p.ya) - u.top)
			}
			if !down {
				u.breaks.set(int64(p.yb) - u.top)
			}
		}
	}
}

// atLevel returns the x of the piece k at the level li, computed once
// (goesOn and the strips both ask).
func (u *pathFiller) atLevel(k int32, li int) int64 {
	q := &u.sw[k]
	if int(q.li) != li {
		q.li, q.x = int32(li), u.at(&u.pieces[k], u.lv[li])
	}
	return q.x
}

// patch gives the columns of mask that the group g touches, and whose
// integral is not exact by the windings that marks records for them, the
// coverage of the union, whose boundary is parts.
func (u *pathFiller) patch(mask []uint8, g *group, marks []mark, parts []part) {
	all := 0
	for i := range marks {
		all |= 1 << marks[i].cat
	}
	c0, c1 := u.columnsOf(g)
	if c0 >= c1 || exact[u.rule][all] {
		return
	}
	// The columns that see windings of both signs, or 0 and one of
	// magnitude 2 or more (or, for EvenOdd, one of 3 or more at all), as
	// exact says, by words of 64.
	b0, b1 := c1, c0
	bad := u.bad[:0]
	for from := c0; from < c1; from += 64 {
		var in [numCats]uint64
		for i := range marks {
			m := &marks[i]
			lo, hi := max(int(m.p0)-from, 0), min(int(m.p1), c1)-from
			if lo < min(hi, 64) {
				in[m.cat] |= ^uint64(0) << lo & (^uint64(0) >> (64 - min(hi, 64)))
			}
		}
		three := in[catP3] | in[catN3]
		b := in[catZero]&(in[catP2]|in[catN2]|three) | (in[catP1]|in[catP2]|in[catP3])&(in[catN1]|in[catN2]|in[catN3])
		if u.rule == gfx.EvenOdd {
			b |= three
		}
		if b != 0 {
			b0 = min(b0, from+bits.TrailingZeros64(b))
			b1 = from + 64 - bits.LeadingZeros64(b)
		}
		bad = append(bad, b)
	}
	u.bad = bad
	if b0 >= b1 {
		return
	}
	n := b1 - b0
	acc := u.acc[:n+1] // clear again: coverRow took the row's integral
	for i := range parts {
		r := &parts[i]
		accumulatePart(acc, &u.pieces[r.k], r.y0, r.y1, r.sg, u.cx0+int64(b0), n)
	}
	var sum int64
	for i := range n {
		sum += acc[i]
		acc[i] = 0
		if c := b0 + i; bad[(c-c0)>>6]>>((c-c0)&63)&1 != 0 {
			mask[c] = coverage(sum, gfx.NonZero)
		}
	}
	acc[n] = 0
}

// Winding categories of the parts of a pixel: 0, 1, -1, 2, -2, 3 or more,
// -3 or less.
const (
	catZero = iota
	catP1
	catN1
	catP2
	catN2
	catP3
	catN3
	numCats
)

func category(w int64) int {
	switch {
	case w == 0:
		return catZero
	case w == 1:
		return catP1
	case w == -1:
		return catN1
	case w == 2:
		return catP2
	case w == -2:
		return catN2
	case w > 0:
		return catP3
	}
	return catN3
}

// exact[rule][set] says whether the integral of a pixel whose parts have the
// windings of the category set is its exact coverage under rule: NonZero
// with windings {0, 1}, {0, -1}, or all nonzero of one sign (covered);
// EvenOdd with two consecutive windings of one sign, |a - 2*round(a/2)|
// of whose integral a is the area of the odd one.
var exact = func() (t [2][1 << numCats]bool) {
	sets := func(cats ...int) (m int) {
		for _, c := range cats {
			m |= 1 << c
		}
		return m
	}
	within := func(s int, of ...int) bool {
		for _, m := range of {
			if s&^m == 0 {
				return true
			}
		}
		return false
	}
	z1, zn1 := sets(catZero, catP1), sets(catZero, catN1)
	for s := range 1 << numCats {
		t[gfx.NonZero][s] = within(s, z1, zn1, sets(catP1, catP2, catP3), sets(catN1, catN2, catN3))
		t[gfx.EvenOdd][s] = within(s, z1, zn1, sets(catP1, catP2), sets(catN1, catN2))
	}
	return t
}()

// before orders the pieces of a strip: by the x of their middle, then by
// their top, then by their geometry, so that the order does not depend on
// the order the pieces came in.
func (u *pathFiller) before(i, j int32) bool {
	p, q := &u.sw[i], &u.sw[j]
	if p.mid != q.mid {
		return p.mid < q.mid
	}
	if p.xt != q.xt {
		return p.xt < q.xt
	}
	a, b := &u.edges[u.pieces[i].i], &u.edges[u.pieces[j].i]
	switch {
	case a.x0 != b.x0:
		return a.x0 < b.x0
	case a.y0 != b.y0:
		return a.y0 < b.y0
	case a.x1 != b.x1:
		return a.x1 < b.x1
	case a.y1 != b.y1:
		return a.y1 < b.y1
	}
	return a.dir < b.dir
}

// crossing returns the first y in (L, L2) where two neighbors of the strip
// s (in order) cross, at least L+1, or L2 if they keep their order. The
// first crossing is between two pieces that are neighbors at L.
func crossing(sw []sweep, s []int32, L, L2 int64) int64 {
	if L2-L <= 1 {
		return L2
	}
	c := L2
	for i := 1; i < len(s); i++ {
		p, q := &sw[s[i-1]], &sw[s[i]]
		dt, db := p.xt-q.xt, p.xbot-q.xbot
		if !(dt > 0 && db < 0 || dt < 0 && db > 0) {
			continue
		}
		// p - q goes linearly from dt to db: zero at dt/(dt-db) of the strip.
		c = min(c, L+(L2-L)*dt/(dt-db))
	}
	return max(c, L+1)
}

// goesOn extends the span to the strip [L, L2] if, at L, every piece of
// the strip s that ends there goes on into the next piece of its chain, no
// other piece of the row starts there (u.breaks: of those not swept), and
// the pieces keep their order down to L2, the level li. The pieces that go
// on take the place of those they follow.
func (u *pathFiller) goesOn(s, ord []int32, next *int, L int64, li int) bool {
	if u.breaks.has(L - u.top) {
		return false
	}
	ps := u.pieces
	starts := 0
	for k := *next; k < len(ord) && int64(ps[ord[k]].ya) <= L; k++ {
		starts++
	}
	if starts > 0 {
		// The ends of chains at L.
		ends := 0
		for _, k := range s {
			if int64(ps[k].yb) <= L {
				ends++
			}
		}
		if ends != starts {
			return false
		}
	}
	at := u.ats[:0]
	sub := u.subs[:0]
	for _, k := range s {
		p := &ps[k]
		if int64(p.yb) > L {
			at = append(at, u.atLevel(k, li))
			sub = append(sub, k)
			continue
		}
		q := int32(-1)
		for j := *next; j < *next+starts; j++ {
			if c := &ps[ord[j]]; c.chain == p.chain && c.xa == p.xb {
				q = ord[j]
				break
			}
		}
		if q < 0 {
			u.ats, u.subs = at, sub
			return false
		}
		at = append(at, u.atLevel(q, li))
		sub = append(sub, q)
	}
	u.ats, u.subs = at, sub
	for i := 1; i < len(at); i++ {
		if at[i] < at[i-1] {
			return false
		}
	}
	sw := u.sw
	for i, k := range sub {
		q := &sw[k]
		if k != s[i] {
			p := &sw[s[i]]
			q.run, q.runFrom, q.pred = 0, L, s[i]
			q.lo, q.hi, q.xbot = p.lo, p.hi, p.xbot
			s[i] = k
		}
		q.xt, q.xbot = q.xbot, at[i]
		q.lo, q.hi = min(q.lo, q.xbot), max(q.hi, q.xbot)
	}
	*next += starts
	return true
}

// walk covers the span that starts at S with the pieces s, in x order: it
// records the windings that reach each pixel and moves the runs of the
// pieces (and of those they follow in the span) where the union's
// boundary changes.
func (u *pathFiller) walk(s []int32, S int64) {
	ps := u.pieces
	if len(s) == 0 {
		u.mark(catZero, 0, 0, false, false)
		return
	}
	sw := u.sw
	u.mark(catZero, 0, sw[s[0]].hi, false, true)
	var w int64
	for j, k := range s {
		in0 := inside(w, u.rule)
		w += int64(ps[k].dir)
		in1 := inside(w, u.rule)
		var st int64
		if in0 != in1 {
			st = -1
			if in1 {
				st = 1
			}
		}
		for x, now := k, true; ; now = false {
			q := &sw[x]
			if from := max(int64(ps[x].ya), S); st != q.run {
				u.endRun(x, from)
				q.run, q.runFrom = st, from
			}
			if !now {
				u.endRun(x, int64(ps[x].yb))
			}
			if q.pred < 0 {
				break
			}
			x = q.pred
		}
		if j+1 == len(s) {
			u.mark(category(w), sw[k].lo, 0, true, false)
		} else {
			u.mark(category(w), sw[k].lo, sw[s[j+1]].hi, true, true)
		}
	}
}

func inside(w int64, rule gfx.FillRule) bool {
	if rule == gfx.EvenOdd {
		return w&1 != 0
	}
	return w != 0
}

// mark records that a part of the row with winding category k reaches the
// pixels whose open column overlaps (lo, hi) (unbounded where hasLo or
// hasHi is false).
func (u *unionRow) mark(k int, lo, hi int64, hasLo, hasHi bool) {
	p0, p1 := int64(0), int64(u.w)
	if hasLo {
		p0 = max(p0, lo>>fracBits-u.cx0)
	}
	if hasHi {
		p1 = min(p1, (hi+one-1)>>fracBits-u.cx0)
	}
	if p0 < p1 {
		u.marks = append(u.marks, mark{int32(k), int32(p0), int32(p1)})
	}
}

// endRun records the run of piece k up to Y, if it bounds the union.
func (u *unionRow) endRun(k int32, Y int64) {
	if q := &u.sw[k]; q.run != 0 && Y > q.runFrom {
		u.parts = append(u.parts, part{k, q.run, q.runFrom, Y})
	}
}

// accumulatePart is accumulatePiece for the part of p between the heights
// Y0 and Y1 (p.ya <= Y0 < Y1 <= p.yb): the cells and their boundaries are
// those of the whole piece, and a cell cut by Y0 or Y1 takes the part of its
// line within them. The whole piece gives exactly what accumulatePiece does.
func accumulatePart(acc []int64, p *piece, Y0, Y1, sg, cx0 int64, w int) {
	if Y0 == int64(p.ya) && Y1 == int64(p.yb) {
		accumulatePiece(acc, p, sg, cx0, w)
		return
	}
	ya, yb, xa, xb := int64(p.ya), int64(p.yb), int64(p.xa), int64(p.xb)
	if xa == xb {
		q := *p
		q.ya, q.yb = int32(Y0), int32(Y1)
		accumulatePiece(acc, &q, sg, cx0, w)
		return
	}
	xl, yl, xr, yr := xa, ya, xb, yb
	if xl > xr {
		xl, yl, xr, yr = xr, yr, xl, yl
		sg = -sg
	}
	dx, dyl := xr-xl, yr-yl
	yAt := func(X int64) int64 { return yl + div((X-xl)*dyl, dx) }
	// clip returns the part of the walk from ys to ye within [Y0, Y1], in
	// the walk's order.
	clip := func(ys, ye int64) (a, b int64, ok bool) {
		a, b = max(min(ys, ye), Y0), min(max(ys, ye), Y1)
		if a >= b {
			return 0, 0, false
		}
		if ys > ye {
			a, b = b, a
		}
		return a, b, true
	}
	// xIn returns x (cell-relative) at height y of the cell's line from
	// (xs, ys) to (xe, ye).
	xIn := func(y, xs, ys, xe, ye int64) int64 {
		switch y {
		case ys:
			return xs
		case ye:
			return xe
		}
		return xs + div((y-ys)*(xe-xs), ye-ys)
	}

	cl := xl >> fracBits
	cr := (xr - 1) >> fracBits
	end := cx0 + int64(w)
	c := cl
	ys := yl
	if cl < cx0 {
		ye := yr
		if cr >= cx0 {
			ye = yAt(cx0 << fracBits)
		}
		if a, b, ok := clip(ys, ye); ok {
			acc[0] += (b - a) * sg * 2 * one
		}
		if cr < cx0 {
			return
		}
		ys = ye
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
		if a, b, ok := clip(ys, ye); ok {
			x0, x1 := xIn(a, xs, ys, xe, ye), xIn(b, xs, ys, xe, ye)
			dy := (b - a) * sg
			i := c - cx0
			sum := x0 + x1
			acc[i] += dy * (2*one - sum)
			acc[i+1] += dy * sum
		}
		ys = ye
	}
}
