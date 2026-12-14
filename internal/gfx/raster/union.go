package raster

import (
	"math"
	"sort"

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
// covers the union where it is not:
//
//   - simple decides, from the monotone chains of the row (the lines of a
//     subpath between two turns in y), that every pixel of the row is
//     exact: chains whose x ranges in the row do not overlap, whose
//     windings, in x order and for every part of the row where the same
//     chains are present, are 0 and one value of magnitude 1. Most rows of
//     most paths pass, and cost only that check.
//   - overlapRow sweeps the other rows: it cuts them into strips at every
//     end of a piece and at every crossing, where the pieces keep their x
//     order (a strip where every piece goes on into the next one of its
//     chain extends the one above), walks each strip's pieces with a
//     running winding, and
//     accumulates, into a second row, only the parts of pieces where the
//     rule's inside starts or ends: the union's boundary, whose integral is
//     the covered area. It also records the windings that reach each pixel,
//     so that only the pixels where the integral is not exact take the
//     union's value; the others keep theirs, bit for bit.
//   - cover takes the rows simple does not, and gives overlapRow's result
//     for less: where no pieces cross in the row (most of the rows of
//     strokes and of paths that turn back), overlapRow's strips are the
//     row's cut at the ends of its pieces, which cover walks without the
//     sweep's machinery, and it keeps the integral without computing the
//     union where every pixel's windings are exact. It sweeps the rows
//     where pieces cross.
//
// Every value is an integer: the result is the same on every architecture,
// and does not depend on the region (the windings and their boundaries are
// geometric; a curve culled to its chord (flattenCulled) changes neither
// inside the clip).

// sweepAll makes every row take overlapRow, for the tests that check that
// simple only skips rows whose pixels overlapRow leaves as they are.
var sweepAll bool

// chainSpan is a monotone chain within one row: its direction, the x range
// and the y range of its pieces in the row.
type chainSpan struct {
	dir, xmin, xmax, ys, ye int64
}

// unionRow holds the scratch of the rows with overlapping contours.
type unionRow struct {
	pieces []piece // the pieces of the current row
	sw     []sweep // their state in overlapRow

	slot       []int32 // by chain: its index in chains, or -1
	chains     []chainSpan
	chainOrder []int32 // chains in x order
	events     []int64

	order   []int32 // the pieces by their top
	bottoms []int64 // scratch of goesOn
	subs    []int32
	levels  []int64
	lx      []int64    // x of the pieces at the levels (atLevel), by piece
	strip   []int32    // the pieces in the current strip, in x order
	strip2  []int32    // the pieces of the strip above (cover)
	xs      [][2]int64 // x of the pieces at the top and bottom of a strip (cover)
	parts   []part     // the union's boundary (cover)
	acc     []int64    // the union's accumulation row
	marks   []mark
	cand    []mark  // the marks that can make a column's integral wrong
	colCats []uint8 // categoriesOf, for the columns from on
	from    int32
	cx0     int64
	w       int
	rule    gfx.FillRule
}

// sweep is the state of a piece in overlapRow: x at the top and the bottom
// of the current strip, and the run of strips where the piece bounds the
// union the same way (run: +1 entering it, -1 leaving it, 0 inside or
// outside); the x range of the piece, and of those it follows, in the span
// of strips being walked, and the one it follows (-1: none). Apart from the
// pieces, so that the rows that do not need it do not write it.
type sweep struct {
	xt, xbot int64
	mid      int64 // xt + xbot
	runFrom  int64
	run      int64
	lo, hi   int64
	pred     int32
}

// mark says that a part of the row with winding category cat reaches the
// columns [p0, p1) of the row (relative to cx0).
type mark struct {
	cat    int32
	p0, p1 int32
}

// simple reports whether the integral of every pixel of the row [top, bot)
// is its exact coverage (see the comment at the top).
func (u *unionRow) simple(top, bot int64) bool {
	ps := u.pieces
	if len(ps) <= 1 {
		return true
	}
	full := true
	for i := range ps {
		if ps[i].ya != top || ps[i].yb != bot {
			full = false
			break
		}
	}
	if full {
		// Every piece crosses the whole row: each is a chain of its own.
		if len(ps) == 2 {
			a, b := &ps[0], &ps[1]
			return a.e.dir != b.e.dir && (max(a.xa, a.xb) <= min(b.xa, b.xb) || max(b.xa, b.xb) <= min(a.xa, a.xb))
		}
		return u.simpleFull()
	}
	cs := u.chains[:0]
	for i := range u.pieces {
		p := &u.pieces[i]
		id := int(p.e.chain)
		if id >= len(u.slot) {
			n := len(u.slot)
			u.slot = append(u.slot, make([]int32, id+1-n)...)
			for j := n; j < len(u.slot); j++ {
				u.slot[j] = -1
			}
		}
		x0, x1 := min(p.xa, p.xb), max(p.xa, p.xb)
		if s := u.slot[id]; s >= 0 {
			c := &cs[s]
			c.xmin, c.xmax = min(c.xmin, x0), max(c.xmax, x1)
			c.ys, c.ye = min(c.ys, p.ya), max(c.ye, p.yb)
		} else {
			u.slot[id] = int32(len(cs))
			cs = append(cs, chainSpan{dir: int64(p.e.dir), xmin: x0, xmax: x1, ys: p.ya, ye: p.yb})
		}
	}
	for i := range u.pieces {
		u.slot[u.pieces[i].e.chain] = -1
	}
	u.chains = cs
	if len(cs) <= 1 {
		return true
	}
	// x order; chains whose ranges overlap may cross.
	ix := u.chainOrder[:0]
	for i := range cs {
		ix = append(ix, int32(i))
		for j := i; j > 0; j-- {
			a, b := &cs[ix[j]], &cs[ix[j-1]]
			if a.xmin > b.xmin || a.xmin == b.xmin && a.xmax >= b.xmax {
				break
			}
			ix[j], ix[j-1] = ix[j-1], ix[j]
		}
	}
	u.chainOrder = ix
	ev := u.events[:0]
	for i, k := range ix {
		c := &cs[k]
		if i > 0 && cs[ix[i-1]].xmax > c.xmin {
			return false
		}
		if c.ys > top {
			ev = append(ev, c.ys)
		}
		if c.ye < bot {
			ev = append(ev, c.ye)
		}
	}
	// The chains present stay the same between two ends of chains: check
	// the windings of each such part of the row.
	u.events = ev
	if ev := u.events; len(ev) <= 16 {
		for i := 1; i < len(ev); i++ {
			for j := i; j > 0 && ev[j] < ev[j-1]; j-- {
				ev[j], ev[j-1] = ev[j-1], ev[j]
			}
		}
	} else {
		sort.Sort((*int64Order)(&u.events))
	}
	ev = append(compact(u.events), bot)
	u.events = ev
	var sign int64
	y0 := top
	for _, y1 := range ev {
		if y1 == y0 {
			continue
		}
		var w int64
		for _, k := range ix {
			c := &cs[k]
			if c.ys > y0 || c.ye < y1 {
				continue
			}
			w += c.dir
			if w != 0 {
				if sign == 0 {
					sign = w
				}
				if w != sign {
					return false
				}
			}
		}
		y0 = y1
	}
	return true
}

// simpleFull is simple for a row whose pieces all cross it.
func (u *unionRow) simpleFull() bool {
	ps := u.pieces
	ix := u.chainOrder[:0]
	for i := range ps {
		ix = append(ix, int32(i))
		for j := i; j > 0; j-- {
			a, b := &ps[ix[j]], &ps[ix[j-1]]
			if min(a.xa, a.xb) >= min(b.xa, b.xb) {
				break
			}
			ix[j], ix[j-1] = ix[j-1], ix[j]
		}
	}
	u.chainOrder = ix
	var w, sign int64
	for i, k := range ix {
		p := &ps[k]
		if i > 0 {
			if q := &ps[ix[i-1]]; max(q.xa, q.xb) > min(p.xa, p.xb) {
				return false
			}
		}
		w += int64(p.e.dir)
		if w != 0 {
			if sign == 0 {
				sign = w
			}
			if w != sign {
				return false
			}
		}
	}
	return true
}

// cover writes the coverage of a row that simple did not let through to
// mask, as overlapRow does, and clears acc; it returns the range of mask
// that is not zero.
//
// It cuts the row at the ends of its pieces, as overlapRow does. If the
// pieces of every such strip keep their x order from its top to its bottom
// (x by xAt at the two heights, as overlapRow takes them, and no two pieces
// equal at both), overlapRow finds no crossing: its strips are these, or
// spans of them (a span's marks cover the columns of its strips' marks),
// its order in each is this one, so it records the same windings for each
// column, and the runs of the pieces on the union's boundary change only
// at the levels where it starts a new strip (the windings beside a piece
// change only where a piece that is not a continuation starts or ends), as
// they do here. Then the row takes the integral where every column is
// exact, or the union's coverage from those runs, without the sweep; the
// rows where pieces cross are swept (with the levels and x computed here).
func (u *unionRow) cover(acc []int64, mask []uint8, top, bot, cx0 int64, w int, rule gfx.FillRule) (lo, hi int) {
	u.cx0, u.w, u.rule = cx0, w, rule
	ps := u.pieces
	lv, ord := u.levelsOf(top, bot)
	if cap(u.xs) < len(ps) {
		u.xs = make([][2]int64, len(ps), 2*len(ps))
	}
	if cap(u.sw) < len(ps) {
		u.sw = make([]sweep, len(ps), 2*len(ps))
	}
	xs, sw := u.xs[:len(ps)], u.sw[:len(ps)]
	u.sw = sw
	u.marks = u.marks[:0]
	u.parts = u.parts[:0]
	s, above := u.strip[:0], u.strip2[:0]
	next := 0
	for li := 0; li+1 < len(lv); li++ {
		y0 := lv[li]
		s, above = above[:0], s
		for _, k := range above {
			if ps[k].yb > y0 {
				xs[k][0] = xs[k][1]
				xs[k][1] = u.atLevel(k, li+1)
				s = append(s, k)
			}
		}
		starts := next
		for ; next < len(ord) && ps[ord[next]].ya == y0; next++ {
			k := ord[next]
			xs[k] = [2]int64{ps[k].xa, u.atLevel(k, li+1)}
			sw[k].run, sw[k].runFrom = 0, y0
			s = append(s, k)
		}
		for i := 1; i < len(s); i++ {
			for j := i; j > 0; j-- {
				a, b := &xs[s[j]], &xs[s[j-1]]
				if a[0] > b[0] || a[0] == b[0] && a[1] >= b[1] {
					break
				}
				s[j], s[j-1] = s[j-1], s[j]
			}
		}
		for j := 1; j < len(s); j++ {
			p, q := &xs[s[j-1]], &xs[s[j]]
			if q[1] == p[1] && q[0] == p[0] {
				// Two pieces that coincide: overlapRow may go on with the
				// span above, in its order.
				u.strip, u.strip2 = s[:0], above[:0]
				return u.overlapRow(acc, mask, top, bot, cx0, w, rule)
			}
			if q[1] < p[1] {
				// A crossing: sweep from here, as overlapRow would (the
				// order changes, so it starts a new strip at y0).
				u.strip2 = s[:0]
				if cap(u.acc) < w+1 {
					u.acc = make([]int64, w+1)
				}
				u.acc = u.acc[:w+1]
				for _, r := range u.parts {
					accumulatePart(u.acc, &ps[r.k], r.y0, r.y1, r.sg, cx0, w)
				}
				for _, k := range above {
					sw[k].xbot = u.atLevel(k, li)
				}
				return u.sweepFrom(acc, mask, w, rule, li, above, starts)
			}
		}
		for _, k := range above {
			if q := &sw[k]; ps[k].yb <= y0 && q.run != 0 {
				u.parts = append(u.parts, part{k, q.run, q.runFrom, ps[k].yb})
			}
		}
		if len(s) == 0 {
			u.mark(catZero, 0, 0, false, false)
			continue
		}
		u.mark(catZero, 0, max(xs[s[0]][0], xs[s[0]][1]), false, true)
		var wn int64
		for j, k := range s {
			p := &xs[k]
			in0 := inside(wn, rule)
			wn += int64(ps[k].e.dir)
			var st int64
			if in1 := inside(wn, rule); in0 != in1 {
				st = -1
				if in1 {
					st = 1
				}
			}
			// The piece bounds the union the same way from runFrom on, as
			// overlapRow's runs (a change can only come at a level where
			// overlapRow starts a new strip).
			if q := &sw[k]; st != q.run {
				if q.run != 0 && y0 > q.runFrom {
					u.parts = append(u.parts, part{k, q.run, q.runFrom, y0})
				}
				q.run, q.runFrom = st, y0
			}
			lo := min(p[0], p[1])
			if j+1 == len(s) {
				u.mark(category(wn), lo, 0, true, false)
			} else {
				q := &xs[s[j+1]]
				u.mark(category(wn), lo, max(q[0], q[1]), true, true)
			}
		}
	}
	u.strip, u.strip2 = s[:0], above[:0]
	for _, k := range s {
		if q := &sw[k]; q.run != 0 {
			u.parts = append(u.parts, part{k, q.run, q.runFrom, ps[k].yb})
		}
	}
	if u.marksExact(rule) {
		return coverRow(acc, mask, w, rule)
	}
	if cap(u.acc) < w+1 {
		u.acc = make([]int64, w+1)
	}
	u.acc = u.acc[:w+1]
	for _, r := range u.parts {
		accumulatePart(u.acc, &ps[r.k], r.y0, r.y1, r.sg, cx0, w)
	}
	return u.finish(acc, mask, w, rule)
}

// part is a run of a piece on the union's boundary (cover): its part
// between the heights y0 and y1, with the sign sg.
type part struct {
	k      int32
	sg     int64
	y0, y1 int64
}

// marksExact reports whether the windings that u.marks record for every
// column are exact under rule: a column is not where it sees windings of
// both signs, or 0 and one of magnitude 2 or more (or, for EvenOdd, one of
// magnitude 3 or more anywhere).
func (u *unionRow) marksExact(rule gfx.FillRule) bool {
	all := 0
	for _, m := range u.marks {
		all |= 1 << m.cat
	}
	if exact[rule][all] {
		return true
	}
	const (
		pos  = 1<<catP1 | 1<<catP2 | 1<<catP3
		neg  = 1<<catN1 | 1<<catN2 | 1<<catN3
		high = 1<<catP2 | 1<<catN2 | 1<<catP3 | 1<<catN3
	)
	if rule == gfx.EvenOdd && all&(1<<catP3|1<<catN3) != 0 {
		return false
	}
	// The pairs of marks that make a column wrong: one of 0 and one of
	// magnitude 2 or more, one positive and one negative.
	zh := all&(1<<catZero) != 0 && all&high != 0
	pn := all&pos != 0 && all&neg != 0
	ms := u.marks
	for i := range ms {
		a := &ms[i]
		bit := 1 << a.cat
		if zh && bit&high != 0 {
			for j := range ms {
				if b := &ms[j]; b.cat == catZero && b.p0 < a.p1 && a.p0 < b.p1 {
					return false
				}
			}
		}
		if pn && bit&neg != 0 {
			for j := range ms {
				if b := &ms[j]; 1<<b.cat&pos != 0 && b.p0 < a.p1 && a.p0 < b.p1 {
					return false
				}
			}
		}
	}
	return true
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

// overlapRow writes the coverage of the row [top, bot) to mask, from acc
// (the integral) where it is exact and from the union's boundary elsewhere,
// and clears acc. It returns the range of mask that is not zero.
func (u *unionRow) overlapRow(acc []int64, mask []uint8, top, bot, cx0 int64, w int, rule gfx.FillRule) (lo, hi int) {
	u.cx0, u.w, u.rule = cx0, w, rule
	if cap(u.acc) < w+1 {
		u.acc = make([]int64, w+1)
	}
	u.acc = u.acc[:w+1]
	u.marks = u.marks[:0]
	// The pieces by their top (most start at the row's), and the heights
	// where one starts or ends.
	ps := u.pieces
	if cap(u.sw) < len(ps) {
		u.sw = make([]sweep, len(ps), 2*len(ps))
	}
	u.sw = u.sw[:len(ps)]
	u.levelsOf(top, bot)
	return u.sweepFrom(acc, mask, w, rule, 0, u.strip[:0], 0)
}

// sweepFrom is overlapRow from the level li on, where the pieces s are
// those of the strip above (with their x at the level in xbot, their runs
// open) and ord[next:] those that start there or below; the marks and the
// union's boundary above the level are already in u.marks and u.acc.
func (u *unionRow) sweepFrom(acc []int64, mask []uint8, w int, rule gfx.FillRule, li int, s []int32, next int) (lo, hi int) {
	ps, sw := u.pieces, u.sw
	lv, ord := u.levels, u.order
	// Strips: between two levels, or less where pieces cross. The strips
	// whose pieces only go on into the next ones of their chains, in the
	// same order, make one span, walked once.
	var span int64 // where the span not walked yet starts, if open
	open := false
	for ; li+1 < len(lv); li++ {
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
				if yb := ps[k].yb; yb <= L {
					u.endRun(k, yb)
				} else {
					sw[k].xt = sw[k].xbot // the bottom of the last strip
					s[n] = k
					n++
				}
			}
			s = s[:n]
			for ; next < len(ord) && ps[ord[next]].ya <= L; next++ {
				k := ord[next]
				sw[k].run, sw[k].runFrom, sw[k].xt = 0, L, ps[k].xa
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
						q.xbot = ps[k].at(L2)
					}
					q.mid = q.xt + q.xbot
				}
				for i := 1; i < len(s); i++ {
					for j := i; j > 0 && u.before(s[j], s[j-1]); j-- {
						s[j], s[j-1] = s[j-1], s[j]
					}
				}
				if L2-L <= 1 {
					break
				}
				c := crossing(sw, s, L, L2)
				if c >= L2 {
					break
				}
				L2 = c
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
		u.endRun(k, ps[k].yb)
	}
	u.strip = s[:0]

	return u.finish(acc, mask, w, rule)
}

// finish writes the coverage of the row to mask, from acc (the integral)
// where it is exact and from u.acc (the union's boundary) elsewhere, after
// u.marks, and clears both rows. It returns the range of mask that is not
// zero.
func (u *unionRow) finish(acc []int64, mask []uint8, w int, rule gfx.FillRule) (lo, hi int) {
	lo, hi = coverRow(acc, mask, w, rule)
	// Only the columns that a winding of 2 or more reaches, or both 1 and
	// -1, can be wrong; elsewhere the union's coverage is not needed.
	cand := u.cand[:0]
	var signs int
	for _, m := range u.marks {
		switch m.cat {
		case catZero:
		case catP1:
			signs |= 1
		case catN1:
			signs |= 2
		default:
			cand = append(cand, m)
		}
	}
	if signs == 3 {
		for _, m := range u.marks {
			if m.cat == catN1 {
				cand = append(cand, m)
			}
		}
	}
	u.cand = cand
	if len(cand) <= 16 {
		for i := 1; i < len(cand); i++ {
			for j := i; j > 0 && cand[j].p0 < cand[j-1].p0; j-- {
				cand[j], cand[j-1] = cand[j-1], cand[j]
			}
		}
	} else {
		sort.Sort((*markOrder)(&u.cand))
	}

	var un int64
	ex := &exact[rule]
	i := 0
	changed := false
	for ci := 0; ci < len(cand) && i < w; {
		for end := min(int(cand[ci].p0), w); i < end; i++ {
			un += u.acc[i]
			u.acc[i] = 0
		}
		// The candidates that overlap from here.
		end := int(cand[ci].p1)
		for ci++; ci < len(cand) && int(cand[ci].p0) <= end; ci++ {
			end = max(end, int(cand[ci].p1))
		}
		end = min(end, w)
		cats := u.colCats[:0] // the categories of the columns [i, end), once needed
		for ; i < end; i++ {
			un += u.acc[i]
			u.acc[i] = 0
			c := mask[i]
			cu := coverage(un, gfx.NonZero)
			if cu == c {
				continue
			}
			if len(cats) == 0 {
				cats = u.categoriesOf(i, end)
			}
			if !ex[cats[i-int(u.from)]] {
				mask[i] = cu
				changed = true
			}
		}
	}
	clear(u.acc[i:])
	if changed {
		lo, hi = 0, w
		for lo < hi && mask[lo] == 0 {
			lo++
		}
		for hi > lo && mask[hi-1] == 0 {
			hi--
		}
	}
	return lo, hi
}

// categoriesOf returns the sets of the winding categories of the parts of
// the row that reach the columns [from, to), from u.marks; element i
// belongs to column from+i.
func (u *unionRow) categoriesOf(from, to int) []uint8 {
	cats := u.colCats[:0]
	for range to - from {
		cats = append(cats, 0)
	}
	for _, m := range u.marks {
		for c := max(int(m.p0), from); c < min(int(m.p1), to); c++ {
			cats[c-from] |= 1 << m.cat
		}
	}
	u.colCats, u.from = cats, int32(from)
	return cats
}

// levelsOf returns the heights of the row [top, bot) where a piece starts
// or ends, in order, with top and bot, and the pieces by their top (most
// start at the row's).
func (u *unionRow) levelsOf(top, bot int64) (lv []int64, ord []int32) {
	ps := u.pieces
	ord = u.order[:0]
	lv = append(u.levels[:0], top)
	for i := range ps {
		if ps[i].ya == top {
			ord = append(ord, int32(i))
		} else {
			lv = append(lv, ps[i].ya)
		}
		if ps[i].yb != bot {
			lv = append(lv, ps[i].yb)
		}
	}
	if n := len(ord); n < len(ps) {
		for i := range ps {
			if ps[i].ya != top {
				ord = append(ord, int32(i))
			}
		}
		for i := n + 1; i < len(ord); i++ {
			for j := i; j > n && ps[ord[j]].ya < ps[ord[j-1]].ya; j-- {
				ord[j], ord[j-1] = ord[j-1], ord[j]
			}
		}
	}
	u.order = ord
	for i := 2; i < len(lv); i++ {
		for j := i; j > 1 && lv[j] < lv[j-1]; j-- {
			lv[j], lv[j-1] = lv[j-1], lv[j]
		}
	}
	lv = append(compact(lv), bot)
	u.levels = lv
	n := len(ps) * len(lv)
	if cap(u.lx) < n {
		u.lx = make([]int64, n, 2*n)
	}
	u.lx = u.lx[:n]
	for i := range u.lx {
		u.lx[i] = unknownX
	}
	return lv, ord
}

// unknownX marks the entries of unionRow.lx not computed yet: no x is that
// small.
const unknownX = math.MinInt64

// atLevel returns the x of piece k at the level li of the row (levelsOf),
// computed once (cover and overlapRow both ask).
func (u *unionRow) atLevel(k int32, li int) int64 {
	i := int(k)*len(u.levels) + li
	if x := u.lx[i]; x != unknownX {
		return x
	}
	x := u.pieces[k].at(u.levels[li])
	u.lx[i] = x
	return x
}

// before orders the pieces of a strip: by the x of their middle, then by
// their top, then by their geometry, so that the order does not depend on
// the order the pieces came in.
func (u *unionRow) before(i, j int32) bool {
	p, q := &u.sw[i], &u.sw[j]
	if p.mid != q.mid {
		return p.mid < q.mid
	}
	if p.xt != q.xt {
		return p.xt < q.xt
	}
	a, b := u.pieces[i].e, u.pieces[j].e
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
// other piece starts there, and the pieces keep their order down to L2, the
// level li. The pieces that go on take the place of those they follow.
func (u *unionRow) goesOn(s, ord []int32, next *int, L int64, li int) bool {
	ps := u.pieces
	starts := 0
	for k := *next; k < len(ord) && ps[ord[k]].ya <= L; k++ {
		starts++
	}
	if starts > 0 {
		// The ends of chains at L.
		ends := 0
		for _, k := range s {
			if ps[k].yb <= L {
				ends++
			}
		}
		if ends != starts {
			return false
		}
	}
	at := u.bottoms[:0]
	sub := u.subs[:0]
	for _, k := range s {
		p := &ps[k]
		if p.yb > L {
			at = append(at, u.atLevel(k, li))
			sub = append(sub, k)
			continue
		}
		q := int32(-1)
		for j := *next; j < *next+starts; j++ {
			if c := &ps[ord[j]]; c.e.chain == p.e.chain && c.xa == p.xb {
				q = ord[j]
				break
			}
		}
		if q < 0 {
			u.bottoms, u.subs = at, sub
			return false
		}
		at = append(at, u.atLevel(q, li))
		sub = append(sub, q)
	}
	u.bottoms, u.subs = at, sub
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
func (u *unionRow) walk(s []int32, S int64) {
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
		w += int64(ps[k].e.dir)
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
			if from := max(ps[x].ya, S); st != q.run {
				u.endRun(x, from)
				q.run, q.runFrom = st, from
			}
			if !now {
				u.endRun(x, ps[x].yb)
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

// int64Order and markOrder sort with package sort, whose code every binary
// has: the generic sorts of package slices would add 11 KB to each. Through
// a pointer to a field of unionRow, they do not allocate.
type (
	int64Order []int64
	markOrder  []mark
)

func (o *int64Order) Len() int           { return len(*o) }
func (o *int64Order) Less(i, j int) bool { return (*o)[i] < (*o)[j] }
func (o *int64Order) Swap(i, j int)      { (*o)[i], (*o)[j] = (*o)[j], (*o)[i] }
func (o *markOrder) Len() int            { return len(*o) }
func (o *markOrder) Less(i, j int) bool  { return (*o)[i].p0 < (*o)[j].p0 }
func (o *markOrder) Swap(i, j int)       { (*o)[i], (*o)[j] = (*o)[j], (*o)[i] }

// compact removes the repeats of a sorted list.
func compact(s []int64) []int64 {
	n := min(len(s), 1)
	for i := 1; i < len(s); i++ {
		if s[i] != s[n-1] {
			s[n] = s[i]
			n++
		}
	}
	return s[:n]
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

// endRun accumulates the run of piece k up to Y, if it bounds the union.
func (u *unionRow) endRun(k int32, Y int64) {
	if q := &u.sw[k]; q.run != 0 && Y > q.runFrom {
		accumulatePart(u.acc, &u.pieces[k], q.runFrom, Y, q.run, u.cx0, u.w)
	}
}

// accumulatePart is accumulatePiece for the part of p between the heights
// Y0 and Y1 (p.ya <= Y0 < Y1 <= p.yb): the cells and their boundaries are
// those of the whole piece, and a cell cut by Y0 or Y1 takes the part of its
// line within them. The whole piece gives exactly what accumulatePiece does.
func accumulatePart(acc []int64, p *piece, Y0, Y1, sg, cx0 int64, w int) {
	if Y0 == p.ya && Y1 == p.yb {
		accumulatePiece(acc, p, sg, cx0, w)
		return
	}
	ya, yb, xa, xb := p.ya, p.yb, p.xa, p.xb
	if xa == xb {
		q := *p
		q.ya, q.yb = Y0, Y1
		accumulatePiece(acc, &q, sg, cx0, w)
		return
	}
	xl, yl, xr, yr := xa, ya, xb, yb
	if xl > xr {
		xl, yl, xr, yr = xr, yr, xl, yl
		sg = -sg
	}
	dx, dyl := xr-xl, yr-yl
	yAt := func(X int64) int64 { return yl + (X-xl)*dyl/dx }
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
		return xs + (y-ys)*(xe-xs)/(ye-ys)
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
