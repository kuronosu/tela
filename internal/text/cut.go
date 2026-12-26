package text

import (
	"math"
	"slices"
)

// This file breaks lines inside clusters: a soft hyphen, or a hyphenation
// point of hyphens: auto, that falls inside a ligature ("of-fice" where ffi is
// one glyph). As in Blink (ShapingLineBreaker), the two parts of the word are
// shaped again, each on its own, and take the place of its clusters until the
// next BreakLines, so what reads the lines sees only whole clusters.
//
// The min-content width does not cut: a point inside a cluster counts as one
// at its start, as in Blink's fast min-content, and so it does where text-wrap:
// balance and pretty choose among the points.

// cutData is a word cut by cutCluster: n clusters from at are in the place of
// old, and the glyphs of the layout were glyphs. start, c and r are the
// arguments that make it again.
type cutData struct {
	at, n       int32
	old         []cluster
	glyphs      int
	start, c, r int32
}

// cutsClusters reports whether lines may end inside clusters: not where a
// WrapStyle has preserved tabs or negative edges to bisect with.
func (l *Layout) cutsClusters() bool {
	return l.para.WrapStyle == TextWrapAuto || !l.scoreDisabled()
}

// insideCluster reports whether cluster c can be cut before rune r, inside it:
// where a grapheme cluster and a source character start, in the element of the
// cluster.
func (l *Layout) insideCluster(c, r int32) bool {
	return l.segs[r]&segGrapheme != 0 && l.text.src[r] > l.text.src[r-1] && l.text.style[r] == l.clusters[c].style
}

// softInside reports a soft wrap opportunity before rune r, inside cluster c:
// after a soft hyphen or a zero-width space, which a ligature goes across.
func (l *Layout) softInside(c, r int32) bool {
	if l.segs[r]&segSoft == 0 || !l.insideCluster(c, r) {
		return false
	}
	switch l.text.runes[r-1] {
	case softHyphen:
		return l.styles[l.text.style[r-1]].Hyphens != HyphensNone
	case 0x200B:
		return true
	}
	return false
}

// softBeforeInside returns the cluster before which the line that starts at
// start ends when cluster i does not fit, for the last opportunity inside the
// clusters after opp up to i (softInside), and whether it ends with a hyphen;
// 0 when there is none that fits.
func (l *Layout) softBeforeInside(start, i, opp int32, limit float32, minContent bool) (k int32, hy bool) {
	if !l.softIn || !l.cutsClusters() {
		return 0, false
	}
	for c := i; c >= max(start, opp); c-- {
		cl := l.clusters[c]
		if cl.flags&cfSoftInside == 0 {
			continue
		}
		for r := cl.r1 - 1; r > cl.r0; r-- {
			if l.softInside(c, r) {
				if k := l.endInside(start, c, r, limit, minContent); k > start {
					return k, l.text.runes[r-1] == softHyphen
				}
			}
		}
	}
	return 0, false
}

// softAfterInside is softBeforeInside for a line that overflows: the first
// opportunity inside cluster i.
func (l *Layout) softAfterInside(start, i int32, minContent bool) (k int32, hy bool) {
	cl := l.clusters[i]
	if cl.flags&cfSoftInside == 0 || !l.cutsClusters() {
		return 0, false
	}
	for r := cl.r0 + 1; r < cl.r1; r++ {
		if l.softInside(i, r) {
			return l.endInside(start, i, r, float32(math.Inf(1)), minContent), l.text.runes[r-1] == softHyphen
		}
	}
	return 0, false
}

// endInside ends the line that starts at start before rune r, inside cluster
// c: it cuts the cluster and returns the one that starts the next line, with
// its x in l.scanX, or cuts nothing and returns 0 when what is before r does
// not fit in limit. With minContent it returns c.
func (l *Layout) endInside(start, c, r int32, limit float32, minContent bool) int32 {
	if minContent {
		return c
	}
	a, k := l.cutCluster(start, c, r)
	x := l.scanX[a]
	for i := a; i < k; i++ {
		x += l.clusters[i].adv + l.extAt(i)
	}
	if x > limit {
		l.uncut(len(l.cuts) - 1)
		return 0
	}
	if n := len(l.clusters) + 1; len(l.scanX) < n {
		l.scanX = append(l.scanX, make([]float32, n-len(l.scanX))...)
	}
	l.scanX[k] = x
	return k
}

// cutCluster cuts cluster c before rune r (insideCluster): the clusters of its
// word that are in one element and run, from the start of its line on, are
// replaced by those of the text before r and of the text from r on, each
// shaped apart. It returns the first of them and the one that starts at r.
func (l *Layout) cutCluster(start, c, r int32) (a, k int32) {
	cl := l.clusters
	joined := func(i int32) bool { // with the cluster before it
		return cl[i].run == cl[i-1].run && cl[i].style == cl[i-1].style && cl[i].flags&cfSoftBefore == 0 &&
			(l.cin == nil || l.cin[i] == l.cin[i-1])
	}
	a, b := c, c+1
	for a > start && joined(a) {
		a--
	}
	for int(b) < len(cl) && joined(b) {
		b++
	}
	cut := cutData{at: a, old: slices.Clone(cl[a:b]), glyphs: len(l.glyphs), start: start, c: c, r: r}

	// shapeRun appends a run, its clusters and its glyphs; the glyphs stay.
	n, nr := len(l.clusters), len(l.runs)
	rn := l.runs[cl[c].run]
	if l.anchors {
		l.anchorContext()
	}
	shapeMu.Lock()
	for _, p := range [2][2]int32{{cl[a].r0, r}, {r, cl[b-1].r1}} {
		k = int32(len(l.clusters)-n) + a
		l.shapeRun(rn.face, p[0], p[1], rn.level, rn.script, &l.sinfo[cl[a].style], l.segs)
	}
	shapeMu.Unlock()
	l.ctxRunes, l.ctxIdx = nil, nil
	ins := slices.Clone(l.clusters[n:])
	l.clusters, l.runs = l.clusters[:n], l.runs[:nr]
	for i := range ins {
		ins[i].run = cl[c].run
		if r0 := ins[i].r0; i > 0 && l.softInside(c, r0) {
			ins[i].flags |= cfSoftBefore
		}
	}
	ins[0].flags |= cl[a].flags & (cfSoftBefore | cfMustBefore)
	cut.n = int32(len(ins))
	l.cuts = append(l.cuts, cut)
	l.replaceClusters(a, int32(len(cut.old)), ins)
	return a, k
}

// uncut puts back the words cut after the first n.
func (l *Layout) uncut(n int) {
	for len(l.cuts) > n {
		c := &l.cuts[len(l.cuts)-1]
		l.replaceClusters(c.at, c.n, c.old)
		l.glyphs = l.glyphs[:c.glyphs]
		l.cuts = l.cuts[:len(l.cuts)-1]
	}
}

// lineEnd is the end of a line: before rune r of the text, for reason, with a
// hyphen when hy is set.
type lineEnd struct {
	r      int32
	reason BreakReason
	hy     bool
}

// lineEnds returns the ends of the lines.
func (l *Layout) lineEnds() []lineEnd {
	ends := make([]lineEnd, len(l.lines))
	for i := range l.lines {
		ln := &l.lines[i]
		ends[i] = lineEnd{l.startRune(ln.c1), ln.reason, ln.hyphen >= 0}
	}
	return ends
}

// startRune returns the rune where cluster i starts, the end of the text after
// the last one.
func (l *Layout) startRune(i int32) int32 {
	if int(i) == len(l.clusters) {
		return int32(len(l.text.runes))
	}
	return l.clusters[i].r0
}

// setLines breaks the lines at ends.
func (l *Layout) setLines(ends []lineEnd) {
	l.uncut(0)
	l.lines = l.lines[:0]
	c := int32(0)
	for _, e := range ends {
		start := c
		for int(c) < len(l.clusters) && l.clusters[c].r1 <= e.r {
			c++
		}
		if l.startRune(c) < e.r {
			_, c = l.cutCluster(start, c, e.r)
		}
		l.lines = append(l.lines, l.newLine(start, c, e.reason, e.hy))
	}
}

// uncutWhile runs f with the words whole.
func (l *Layout) uncutWhile(f func()) {
	cuts := slices.Clone(l.cuts)
	l.uncut(0)
	f()
	for _, c := range cuts {
		l.cutCluster(c.start, c.c, c.r)
	}
}

// replaceClusters replaces the n clusters from at, of one run and element, by
// ins. What BreakLines computes for each cluster is not kept.
func (l *Layout) replaceClusters(at, n int32, ins []cluster) {
	end, d := at+n, int32(len(ins))-n
	if l.clusShared {
		l.clusters, l.clusShared = slices.Clone(l.clusters), false
	}
	l.clusters = splice(l.clusters, at, end, ins)
	for i := ins[0].run; int(i) < len(l.runs); i++ {
		r := &l.runs[i]
		if r.c0 >= end {
			r.c0 += d
		}
		r.c1 += d
	}
	for i, c := range l.boxClus {
		if c >= end {
			l.boxClus[i] = c + d
		}
	}
	for i := range l.inlines {
		in := &l.inlines[i]
		if in.c0 >= end {
			in.c0 += d
		}
		if in.c1 >= end {
			in.c1 += d
		}
	}
	if l.cin != nil {
		l.cin = splice(l.cin, at, end, slices.Repeat(l.cin[at:at+1], len(ins)))
		l.coff, l.clayer = nil, nil
	}
	if l.ext != nil {
		l.ext, l.pull, l.extOld = slices.Grow(l.ext[:0], len(l.clusters))[:len(l.clusters)], nil, true
		l.attachEdges()
	}
	l.inkHits.Store(nil) // by glyph
}

// splice is slices.Replace(s, at, end, ins...) without its size: 8 KB of every
// app.
func splice[T any](s []T, at, end int32, ins []T) []T {
	n := len(s)
	s = append(s, ins...) // room, more than needed
	copy(s[int(at)+len(ins):], s[end:n])
	copy(s[at:], ins)
	return s[:n+len(ins)-int(end-at)]
}
