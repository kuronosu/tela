package text

import (
	"slices"
	"sort"

	"github.com/kuronosu/tela/internal/gfx"
)

// Geometry is where the lines of a Layout put its text: a snapshot that no
// later change of the Layout (BreakLines, AlignTo, SetScale,
// SetInlineOffset) changes, so other goroutines may read it while the
// Layout goes on (the accessibility bridges, ADR-376). Taking one copies
// nothing: the Layout makes new arrays for its next lines.
type Geometry struct {
	text     procText
	src      string
	segs     []uint8
	clusters []cluster // not adv, which BreakLines writes
	runs     []run     // only level
	lines    []lineData
	cx, cadv []float32
	cline    []int32
	coff     []gfx.Point // nil when no inline has an offset
}

// Geometry returns the geometry of the lines as they are now. It is the
// same one until they change.
func (l *Layout) Geometry() *Geometry {
	if l.geom == nil {
		l.clusterOff(0) // makes coff
		g := &Geometry{text: l.text, src: l.src, segs: l.segs, clusters: l.clusters, runs: l.runs,
			lines: l.lines, cx: l.cx, cadv: l.cadv, cline: l.cline}
		if l.ioff != nil {
			g.coff = l.coff
		}
		l.geom, l.geomShared, l.clusShared = g, true, true
	}
	return l.geom
}

// ownLines makes the arrays of the lines the Layout's own before they
// change, when a Geometry has them: copies, or, with drop, none (all of
// them are made again).
func (l *Layout) ownLines(drop bool) {
	l.geom = nil
	if !l.geomShared {
		return
	}
	l.geomShared = false
	if drop {
		l.lines, l.cx, l.cadv, l.cline = nil, nil, nil, nil
		return
	}
	l.lines, l.cx, l.cadv, l.cline = slices.Clone(l.lines), slices.Clone(l.cx), slices.Clone(l.cadv), slices.Clone(l.cline)
}

// TextLine is the part of a range of the source text on one visual line.
type TextLine struct {
	// Start and End are source bytes. The lines of a range cover it in
	// order without gaps: white space that hangs, was collapsed or hides
	// in an ellipsis, and the newline, are at the end of their line, and
	// the text that line-clamp hides at the end of the last one.
	Start, End int
	// Continued reports that the visual line has content of the paragraph
	// before Start.
	Continued bool
	// Rect is the box around the visible characters, as high as the line
	// box, in the Layout's coordinates; without a width when there is none.
	Rect gfx.Rect

	c0, c1 int32 // clusters
}

// Lines returns the visual lines of the source bytes [off, end), at least
// one.
func (g *Geometry) Lines(off, end int) []TextLine {
	if len(g.lines) == 0 {
		return []TextLine{{Start: off, End: end}}
	}
	n := int32(len(g.clusters))
	c := int32(sort.Search(int(n), func(i int) bool { return int(g.text.src[g.clusters[i].r1]) > off }))
	var out []TextLine
	li := 0
	for ; c < n; c++ {
		s, e := g.clusterRange(c)
		if s >= end {
			break
		}
		s, e = max(s, off), min(e, end)
		if e <= s {
			continue // an inline box
		}
		at := li
		for li < len(g.lines)-1 && c >= g.lines[li].c1 {
			li++
		}
		if len(out) == 0 || li != at {
			ln := &g.lines[li]
			start := off
			if len(out) > 0 {
				start = s
				out[len(out)-1].End = s
			}
			out = append(out, TextLine{Start: start, End: end, Continued: c > ln.c0, c0: c})
		}
		out[len(out)-1].c1 = c + 1
	}
	// The empty line after the newline that ends the text.
	if last := &g.lines[len(g.lines)-1]; end == len(g.src) && last.c0 == last.c1 && (len(out) == 0 || li != len(g.lines)-1) {
		li = len(g.lines) - 1
		start := off
		if len(out) > 0 {
			start = end
		}
		out = append(out, TextLine{Start: start, End: end, c0: n, c1: n})
	} else if len(out) == 0 {
		// Nothing of the range has a cluster: a place at the end of the
		// line where it would be.
		for li < len(g.lines)-1 && c >= g.lines[li].c1 {
			li++
		}
		out = append(out, TextLine{Start: off, End: end, Continued: true, c0: c, c1: c})
	}
	// The lines are consecutive and li is the last one.
	for i := range out {
		g.placeLine(&out[i], li-len(out)+1+i)
	}
	return out
}

// placeLine sets the box of t, on line li.
func (g *Geometry) placeLine(t *TextLine, li int) {
	ln := &g.lines[li]
	any := false
	for c := t.c0; c < t.c1; c++ {
		if g.cline[c] < 0 || g.clusters[c].flags&cfBox != 0 {
			continue
		}
		r := g.clusterRect(c)
		if any {
			r = gfx.Rect{X0: min(r.X0, t.Rect.X0), Y0: min(r.Y0, t.Rect.Y0), X1: max(r.X1, t.Rect.X1), Y1: max(r.Y1, t.Rect.Y1)}
		}
		t.Rect, any = r, true
	}
	if !any {
		x := ln.x
		if t.c0 > ln.c0 {
			x += ln.width
		}
		t.Rect = gfx.Rect{X0: x, Y0: ln.top, X1: x, Y1: ln.top + ln.height}
	}
}

// clusterRange is Layout.clusterRange.
func (g *Geometry) clusterRange(c int32) (start, end int) {
	cl := &g.clusters[c]
	start = int(g.text.src[cl.r0])
	if cl.flags&cfBox != 0 {
		return start, start
	}
	return start, int(g.text.src[cl.r1])
}

// clusterRect returns the box of the visible cluster c.
func (g *Geometry) clusterRect(c int32) gfx.Rect {
	ln := &g.lines[g.cline[c]]
	r := gfx.Rect{X0: g.cx[c], Y0: ln.top, X1: g.cx[c] + g.cadv[c], Y1: ln.top + ln.height}
	if g.coff != nil {
		r = r.Translate(g.coff[c].X, g.coff[c].Y)
	}
	return r
}

// TextChar is a grapheme cluster of the source text and its box.
type TextChar struct {
	Start, End int // source bytes
	Rect       gfx.Rect
}

// Chars appends the characters of line t (of Lines) to dst, in logical
// order: they cover its text without gaps. Those of a ligature share its
// width evenly; a hidden one has a box without a width at the end of the
// visible text before it.
func (g *Geometry) Chars(t TextLine, dst []TextChar) []TextChar {
	edge := t.Rect
	edge.X1 = edge.X0
	first := len(dst)
	for c := t.c0; c < t.c1; c++ {
		cl := &g.clusters[c]
		if cl.flags&cfBox != 0 {
			continue
		}
		s, e := g.clusterRange(c)
		r, rtl := edge, g.runs[cl.run].level%2 == 1
		if g.cline[c] >= 0 {
			r = g.clusterRect(c)
		}
		n := int32(max(cl.graph, 1))
		w := (r.X1 - r.X0) / float32(n)
		for j := range n {
			s1 := e
			if j+1 < n {
				s1 = graphemeOffset(&g.text, g.segs, cl, j+1)
			}
			q := r
			if n > 1 {
				k := j
				if rtl {
					k = n - 1 - j
				}
				q.X0 = r.X0 + float32(float32(k)*w)
				q.X1 = q.X0 + w
			}
			a, b := max(s, t.Start), min(s1, t.End)
			if len(dst) == first {
				a = t.Start
			}
			if b > a {
				dst = append(dst, TextChar{a, b, q})
			}
			s = s1
		}
		edge = r
		if !rtl {
			edge.X0 = r.X1
		}
		edge.X1 = edge.X0
	}
	if len(dst) > first {
		dst[len(dst)-1].End = t.End
	} else if t.End > t.Start {
		dst = append(dst, TextChar{t.Start, t.End, edge})
	}
	return dst
}
