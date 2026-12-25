package text

import (
	"math"
	"sync"

	"github.com/kuronosu/tela/internal/gfx"
)

// Paint draws the visible lines with origin as the top-left corner of the
// layout box: one DrawGlyphRun per run of glyphs with the same font, size
// and paint, underlines and overlines below the text and line-throughs
// above it (CSS Text Decoration 3, painting order), as rectangles merged
// across adjacent clusters of equal decoration. Inline boxes are not
// painted: their positions come from BoxRect. Neither are inlines: their
// fragments come from InlineFragments.
func (l *Layout) Paint(b *gfx.Builder, origin gfx.Point) { l.PaintScaled(b, origin, 0) }

// PaintScaled is Paint for a display at the given scale (device pixels
// per logical pixel; 0 for none): underlines are then snapped to device
// pixels as Blink draws them (see paintDecorations).
func (l *Layout) PaintScaled(b *gfx.Builder, origin gfx.Point, scale float32) {
	l.PaintWith(b, origin, scale, nil)
}

// PaintWith is PaintScaled with every glyph run and decoration painted
// with paint instead of its style's (nil keeps the styles' paints): the
// selected text of a text field, drawn again in the selection's color
// under a clip. Color glyphs (emoji) keep their own colors.
func (l *Layout) PaintWith(b *gfx.Builder, origin gfx.Point, scale float32, paint gfx.Paint) {
	l.PaintLinesWith(b, origin, 0, len(l.lines), scale, paint)
}

// PaintLinesWith is PaintWith for lines i0 to i1 (exclusive), clamped to
// the layout's: the lines of a text field that its visible area can meet.
func (l *Layout) PaintLinesWith(b *gfx.Builder, origin gfx.Point, i0, i1 int, scale float32, paint gfx.Paint) {
	var gs []gfx.Glyph
	o := paintOver{all: paint}
	for li := max(i0, 0); li < min(i1, len(l.lines)); li++ {
		l.paintDecorations(b, origin, li, DecorationUnderline|DecorationOverline, scale, o)
		gs = l.paintGlyphs(b, origin, li, gs, o)
		l.paintDecorations(b, origin, li, DecorationLineThrough, scale, o)
	}
}

// paintOver replaces paints while painting: all replaces every paint
// (PaintWith); styles[s], when set, replaces the paint of the text of
// style s and of its decorations that have the text's paint
// (PaintLineRecolored).
type paintOver struct {
	all    gfx.Paint
	styles []gfx.Paint
	// layered limits painting to the clusters of paint layer layer
	// (PaintLineLayer).
	layered bool
	layer   int32
}

// glyph returns the paint of the glyphs of style s.
func (o paintOver) glyph(l *Layout, s int) gfx.Paint {
	if o.all != nil {
		return o.all
	}
	if s < len(o.styles) && o.styles[s] != nil {
		return o.styles[s]
	}
	return l.sinfo[s].paint
}

// deco returns the paint of the decorations of style s: the text's, when
// they have no color of their own (currentColor).
func (o paintOver) deco(l *Layout, s int) gfx.Paint {
	if o.all != nil {
		return o.all
	}
	si := &l.sinfo[s]
	if s < len(o.styles) && o.styles[s] != nil && samePaint(si.decoPaint, si.paint) {
		return o.styles[s]
	}
	return si.decoPaint
}

// PaintLine draws line i as PaintScaled does, for callers that paint
// something between lines (the backgrounds of inline boxes, which CSS
// paints line by line: a later line's backgrounds cover an earlier line's
// text).
func (l *Layout) PaintLine(b *gfx.Builder, origin gfx.Point, i int, scale float32) {
	l.PaintLineWith(b, origin, i, scale, nil)
}

// PaintLineWith is PaintLine with every glyph run and decoration painted
// with paint, as in PaintWith (nil keeps the styles' paints).
func (l *Layout) PaintLineWith(b *gfx.Builder, origin gfx.Point, i int, scale float32, paint gfx.Paint) {
	if i < 0 || i >= len(l.lines) {
		return
	}
	o := paintOver{all: paint}
	l.paintDecorations(b, origin, i, DecorationUnderline|DecorationOverline, scale, o)
	l.paintGlyphs(b, origin, i, nil, o)
	l.paintDecorations(b, origin, i, DecorationLineThrough, scale, o)
}

// PaintRecolored is PaintScaled with the paints of some text styles
// replaced, as PaintLineRecolored does for one line; nil paints is
// PaintScaled.
func (l *Layout) PaintRecolored(b *gfx.Builder, origin gfx.Point, scale float32, paints []gfx.Paint) {
	var gs []gfx.Glyph
	o := paintOver{styles: paints}
	for li := range l.lines {
		l.paintDecorations(b, origin, li, DecorationUnderline|DecorationOverline, scale, o)
		gs = l.paintGlyphs(b, origin, li, gs, o)
		l.paintDecorations(b, origin, li, DecorationLineThrough, scale, o)
	}
}

// PaintLineRecolored is PaintLine with the paints of some text styles
// replaced: when paints[s] is not nil, the glyphs of style s and its
// decorations that have the text's paint (a decoration without a color
// of its own) are painted with it. Styles are numbered as the paragraph
// gives them: 0 is Paragraph.Default, 1 to n its Spans in order, then the
// styles of its Inlines. Color glyphs (emoji) keep their own colors.
// Recoloring changes no geometry: the lines, their ink and the
// decorations stay where they are.
func (l *Layout) PaintLineRecolored(b *gfx.Builder, origin gfx.Point, i int, scale float32, paints []gfx.Paint) {
	if i < 0 || i >= len(l.lines) {
		return
	}
	o := paintOver{styles: paints}
	l.paintDecorations(b, origin, i, DecorationUnderline|DecorationOverline, scale, o)
	l.paintGlyphs(b, origin, i, nil, o)
	l.paintDecorations(b, origin, i, DecorationLineThrough, scale, o)
}

// SetInvisible replaces the Invisible of style s, numbered as in SetPaint.
func (l *Layout) SetInvisible(s int, invisible bool) {
	if s >= 0 && s < len(l.styles) {
		l.styles[s].Invisible = invisible
	}
}

// SetPaint replaces the paint of style s and that of its decorations (nil:
// the text's, currentColor), the styles numbered as in
// PaintLineRecolored: 0 is Paragraph.Default, 1 to n its Spans, then its
// Inlines. Paints only color what is painted: the shaping, the lines and
// every geometry stay as they are, exactly as NewLayout lays out the
// paragraph with the new paints. An s out of range does nothing.
func (l *Layout) SetPaint(s int, paint, decoration gfx.Paint) {
	if s < 0 || s >= len(l.styles) {
		return
	}
	st := &l.styles[s]
	st.Paint, st.Decoration.Paint = paint, decoration
	si := &l.sinfo[s]
	si.paint = st.paint()
	si.decoPaint = decoration
	if si.decoPaint == nil {
		si.decoPaint = si.paint
	}
}

// decorationThickness returns the thickness of a decoration line of style s in
// device pixels for a display scale, as Blink computes it: the style's, or a
// tenth of the font size, at least 1 (logical).
func decorationThickness(s *TextStyle, size, scale float32) float64 {
	if t := s.Decoration.Thickness; t > 0 && finite32(t) {
		return float64(t) * float64(scale)
	}
	return max(float64(scale), float64(size)*float64(scale)/10)
}

// snappedUnderline returns the top (relative to the baseline at y, in
// absolute logical px) and the thickness of an underline of style s for a
// display scale, as Blink computes them in device pixels: the thickness
// is the style's, or a tenth of the font size (at least 1), floored to
// whole device pixels (at least 1), and the line starts max(1,
// ceil(thickness/2)) device pixels below the baseline, or the offset of
// the style, rounded, when it has one. The baseline is rounded to the
// device grid, halves up as the glyphs' (gfx.RoundDevice;
// text-underline-position: auto).
func snappedUnderline(s *TextStyle, size, y, scale float32) (top, thick float32) {
	td := decorationThickness(s, size, scale)
	gap := max(1, math.Ceil(td/2))
	if o := s.Decoration.Offset; s.Decoration.OffsetSet && finite32(o) {
		gap = math.Round(float64(o) * float64(scale))
	}
	th := max(1, math.Floor(td))
	base := gfx.RoundDevice(float64(y) * float64(scale))
	return float32((base+gap)/float64(scale)) - y, float32(th / float64(scale))
}

// snappedOverline returns the top (relative to the baseline at y, in
// absolute logical px) and the thickness of an overline of style s, whose
// font has the quantized ascent asc, for a display scale, as Blink draws
// it (measured in Chromium 155, TestChromiumSkipInk): the underline's
// thickness (snappedUnderline), the line ending at the top of the ascent,
// in device pixels.
func snappedOverline(s *TextStyle, size, asc, y, scale float32) (top, thick float32) {
	th := max(1, math.Floor(decorationThickness(s, size, scale)))
	base := gfx.RoundDevice(float64(y) * float64(scale))
	bottom := base - math.Round(float64(asc)*float64(scale))
	return float32((bottom-th)/float64(scale)) - y, float32(th / float64(scale))
}

// snappedLineThrough returns the top (relative to the baseline at y, in
// absolute logical px) and the thickness of a line-through of style s, whose
// font has the quantized ascent asc, for a display scale, as Blink draws it
// (headless Chromium 159, TestLineThroughSnapped): the underline's thickness
// (snappedUnderline), around a third of the ascent above the baseline, on whole
// device pixels.
func snappedLineThrough(s *TextStyle, size, asc, y, scale float32) (top, thick float32) {
	td := decorationThickness(s, size, scale)
	base := gfx.RoundDevice(float64(y) * float64(scale))
	at := gfx.RoundDevice(base - math.Round(float64(asc)*float64(scale))/3 - td/2)
	return float32(at/float64(scale)) - y, float32(max(1, math.Floor(td)) / float64(scale))
}

// samePaint reports whether two paints are certainly equal (solid colors
// are compared, gradients only by style).
func samePaint(a, b gfx.Paint) bool {
	ca, ok1 := a.(gfx.Color)
	cb, ok2 := b.(gfx.Color)
	return ok1 && ok2 && ca == cb
}

// glyphBufs holds the glyph buffers of paintGlyphs between paints: the
// Builder copies the glyphs of a run, so the buffer is scratch.
var glyphBufs = sync.Pool{New: func() any { return new([]gfx.Glyph) }}

// paintGlyphs draws the glyph runs of line li, collecting each run's
// glyphs in gs, and returns gs for the next line. With a nil gs it uses a
// pooled buffer, and returns nil.
func (l *Layout) paintGlyphs(b *gfx.Builder, origin gfx.Point, li int, gs []gfx.Glyph, over paintOver) []gfx.Glyph {
	if gs == nil {
		bp := glyphBufs.Get().(*[]gfx.Glyph)
		buf := (*bp)[:0]
		if buf == nil {
			buf = make([]gfx.Glyph, 0, 64)
		}
		*bp = l.paintGlyphs(b, origin, li, buf, over)[:0]
		glyphBufs.Put(bp)
		return nil
	}
	ln := &l.lines[li]
	by := origin.Y + ln.baseline
	var (
		face  *Face
		size  float32
		style = -1
		x0    float32
		// lo and hi are the source range of the run's clusters, its Text
		// (lo > hi while it has none): the glyphs' Clusters are source
		// offsets until flush makes them relative to lo.
		lo, hi = int32(len(l.src)), int32(0)
	)
	flush := func() {
		if face != nil && len(gs) > 0 {
			p := over.glyph(l, style)
			var text string
			if lo < hi {
				text = l.src[lo:hi]
				for i := range gs {
					if gs[i].Cluster >= 0 {
						gs[i].Cluster -= lo
					}
				}
			}
			b.DrawGlyphRun(gfx.DrawGlyphRun{Font: face, Size: size, Origin: gfx.Pt(origin.X+x0, by), Glyphs: gs, Paint: p, Text: text})
		}
		gs = gs[:0]
		lo, hi = int32(len(l.src)), 0
	}
	start := func(f *Face, sz float32, s int, x float32) {
		if f == face && sz == size && (s == style || samePaint(over.glyph(l, s), over.glyph(l, style))) {
			return
		}
		flush()
		face, size, style, x0 = f, sz, s, x
	}
	// The hyphen of a hyphenated line, in the style of the cluster it
	// follows.
	hc := l.hyphenCluster(ln)
	hyphen := func() {
		h := l.sinfo[ln.hyphen].hyphen
		if h == nil || h.face == nil || over.skips(l, hc) {
			return
		}
		// It moves and paints with its cluster's inline element.
		dx, dy := l.clusterOff(hc)
		start(h.face, h.size, int(ln.hyphen), ln.hyx+dx)
		for _, g := range h.glyphs {
			gs = append(gs, gfx.Glyph{ID: g.id, X: ln.hyx + dx - x0, Y: dy, Cluster: -1})
		}
	}
	for k := ln.i0; k < ln.i1; k++ {
		it := &l.items[k]
		switch it.kind {
		case itemEllipsis:
			e := &l.ellipses[it.run]
			if e.face == nil || l.styles[e.style].Invisible {
				continue
			}
			x := ln.x + it.x
			start(e.face, e.size, int(e.style), x)
			ls := l.styles[e.style].LetterSpacing
			for _, g := range e.glyphs {
				gs = append(gs, gfx.Glyph{ID: g.id, X: x - x0, Cluster: -1})
				x += g.adv + ls
			}
		case itemText:
			r := &l.runs[it.run]
			if r.kind != runText {
				continue
			}
			visit := func(c int32) {
				cl := &l.clusters[c]
				if c == hc && it.level%2 == 1 {
					hyphen()
				}
				if l.styles[cl.style].Invisible {
					flush() // its source is not in the Text of a run
				}
				if cl.g0 != cl.g1 && !over.skips(l, c) {
					dx, dy := l.clusterOff(c)
					x := l.cx[c] + dx
					start(r.face, r.size, int(cl.style), x)
					s0, s1 := l.text.src[cl.r0], l.text.src[cl.r1]
					lo, hi = min(lo, s0), max(hi, s1)
					for g := cl.g0; g < cl.g1; g++ {
						gd := &l.glyphs[g]
						gs = append(gs, gfx.Glyph{ID: gd.id, X: x + gd.dx - x0, Y: gd.dy + dy, Cluster: s0})
						x += gd.adv
					}
				}
				if c == hc && it.level%2 == 0 {
					hyphen()
				}
			}
			if it.level%2 == 0 {
				for c := it.c0; c < it.c1; c++ {
					visit(c)
				}
			} else {
				for c := it.c1 - 1; c >= it.c0; c-- {
					visit(c)
				}
			}
		}
	}
	flush()
	return gs
}

// paintDecorations draws the decoration lines in mask of line li; at a
// display scale (not 0), they are snapped to its device pixels.
// Underlines and overlines skip the glyphs' ink (skipink.go).
func (l *Layout) paintDecorations(b *gfx.Builder, origin gfx.Point, li int, mask Decoration, scale float32, over paintOver) {
	if l.decor&mask == 0 {
		return
	}
	ln := &l.lines[li]
	by := origin.Y + ln.baseline
	hc := l.hyphenCluster(ln)
	type seg struct {
		x0, x1, y, h float32
		paint        gfx.Paint
		style        uint16
		gaps         []span32 // skip-ink gaps, relative to origin.X
	}
	var cur [3]seg // underline, overline, line-through
	var open [3]bool
	var spare [2][]span32 // the gap buffers, reused by the segments
	emit := func(k int) {
		if open[k] && cur[k].x1 > cur[k].x0 && cur[k].h > 0 {
			s := cur[k]
			if len(s.gaps) > 0 {
				fillSkipping(b, origin, s.x0, s.x1, by+s.y, by+s.y+s.h, s.gaps, scale, s.paint)
			} else {
				b.FillRect(gfx.Rect{X0: origin.X + s.x0, Y0: by + s.y, X1: origin.X + s.x1, Y1: by + s.y + s.h}, s.paint)
			}
		}
		if k < 2 {
			spare[k] = cur[k].gaps[:0]
		}
		open[k] = false
	}
	for k := ln.i0; k < ln.i1; k++ {
		it := &l.items[k]
		if it.kind != itemText {
			continue
		}
		visit := func(c int32) {
			cl := &l.clusters[c]
			st := &l.styles[cl.style]
			lines := st.Decoration.Lines & mask
			if c >= ln.trail || cl.flags&cfNewline != 0 || over.skips(l, c) {
				lines = 0
			}
			si := &l.sinfo[cl.style]
			dp := over.deco(l, int(cl.style))
			dx, dy := l.clusterOff(c)
			x0, x1 := l.cx[c]+dx, l.cx[c]+dx+l.cadv[c]
			if c == hc {
				// The line goes under the hyphen too, as in Chromium.
				x0, x1 = min(x0, ln.hyx+dx), max(x1, ln.hyx+dx+ln.hyw)
			}
			for kind := range 3 {
				bit := Decoration(1 << kind)
				if lines&bit == 0 {
					emit(kind)
					continue
				}
				var y, h float32
				switch bit {
				case DecorationUnderline:
					y, h = si.underline, si.underlineThick
					if scale > 0 {
						y, h = snappedUnderline(st, si.size, by+dy, scale)
					}
				case DecorationOverline:
					y, h = si.overline, si.underlineThick
					if scale > 0 {
						y, h = snappedOverline(st, si.size, si.ascent, by+dy, scale)
					}
				default:
					y, h = si.strike, si.strikeThick
					if scale > 0 {
						y, h = snappedLineThrough(st, si.size, si.ascent, by+dy, scale)
					}
				}
				y += dy
				s := &cur[kind]
				if open[kind] && s.y == y && s.h == h && (s.style == cl.style || samePaint(s.paint, dp)) &&
					absf(s.x1-x0) < 0.01 {
					s.x1 = x1
				} else {
					emit(kind)
					var gaps []span32
					if kind < 2 {
						gaps = spare[kind]
					}
					cur[kind] = seg{x0, x1, y, h, dp, cl.style, gaps}
					open[kind] = true
				}
				if kind < 2 { // skip-ink: not line-throughs
					s.gaps = l.inkGaps(s.gaps, c, y, scale)
				}
			}
		}
		if it.level%2 == 0 {
			for c := it.c0; c < it.c1; c++ {
				visit(c)
			}
		} else {
			for c := it.c1 - 1; c >= it.c0; c-- {
				visit(c)
			}
		}
	}
	for k := range 3 {
		emit(k)
	}
}

func absf(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
