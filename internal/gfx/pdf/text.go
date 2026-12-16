package pdf

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/gfx"
)

// maxGlyphNesting bounds color glyphs drawn inside color glyphs, as in
// package raster.
const maxGlyphNesting = 3

// glyphFormKey identifies the form XObject of a color glyph: the font, the
// glyph and the foreground it is drawn with (zero for a glyph that does not
// use it).
type glyphFormKey struct {
	font  uint64
	glyph gfx.GlyphID
	fg    gfx.Color
}

// glyphRun writes a DrawGlyphRun as text: outline glyphs are shown in the
// run's paint with a font built from their outlines; color glyphs are
// drawn as form XObjects of their display lists, under invisible text that
// keeps them selectable. One glyph of each cluster shows its characters
// (ToUnicode): every pair of a glyph and its characters is a CID of its
// own, so that no ActualText is needed, which viewers read differently in
// right-to-left text or not at all.
func (p *painter) glyphRun(i int, run gfx.DrawGlyphRun) {
	col, solid := run.Paint.(gfx.Color)
	hidden := solid && !(col.A > 0)
	if hidden && !(run.TextOnly && run.Text != "") {
		return // a transparent text color hides color glyphs too
	}
	fg := gfx.Transparent
	if solid {
		fg = col
	}
	fnt := p.w.fontFor(run.Font)
	texts, widths := p.w.clusterTexts(run)
	type glyph struct {
		f     *font
		cid   uint16
		color bool
		shows bool // characters
	}
	gs := make([]glyph, len(run.Glyphs))
	anyOutline, anyColor := false, false
	for k, g := range run.Glyphs {
		color := fnt.isColor(g.ID)
		_, outline := run.Font.GlyphOutline(g.ID)
		outline = outline && !color
		anyOutline = anyOutline || outline
		anyColor = anyColor || color
		f, cid := fnt.cidFor(run.Font, g.ID, texts[k], widths[k], color, run.Text == "")
		gs[k] = glyph{f, cid, color, texts[k] != "" || run.Text == ""}
	}
	if hidden { // text only
		anyOutline, anyColor = false, false
	}
	s := f(run.Size)
	if !(s > 0) {
		return
	}
	ox, oy := f(run.Origin.X), f(run.Origin.Y)
	visible := anyOutline && !fnt.restricted

	patterned := false
	if visible && !solid {
		lb, ok := p.localBounds(i)
		if !ok {
			return
		}
		p.save()
		patterned = true
		if !p.setPaint(run.Paint, lb, false) {
			p.restore()
			patterned, visible = false, false
			p.rasterCommand(i)
		}
	} else if visible {
		p.setColor(col, false)
	}

	// The text object: one line, set at the first glyph's baseline. The
	// glyphs are placed by TJ's adjustments from the pen (tracked as the
	// viewer moves it, so that rounding does not add up) and by the text
	// rise for offsets across the baseline (marks), not by new text
	// matrices, which text extraction reads as gaps or new lines.
	p.op("BT")
	var cur *font
	mode, open := -1, false
	//
	// The glyphs that show characters come first, each as wide as its
	// cluster, then those that show none (marks, the other glyphs of a
	// cluster) on a line of their own: text extraction reads a glyph placed
	// back over the previous one, as a mark is, and a gap where a glyph
	// without characters is, as the start of a new word.
	order := make([]int, 0, len(run.Glyphs))
	for k := range gs {
		if gs[k].shows {
			order = append(order, k)
		}
	}
	second := len(order)
	for k := range gs {
		if !gs[k].shows {
			order = append(order, k)
		}
	}
	var pen, rise, base float64
	for n, k := range order {
		g := run.Glyphs[k]
		if n == 0 || n == second {
			if open {
				p.op("] TJ")
				open = false
			}
			pen, base = ox+f(g.X), oy+f(g.Y)
			p.nums(s, 0, 0, -s, pen, base)
			p.op("Tm")
		}
		gl := gs[k]
		m := 3
		if visible && !gl.color {
			m = 0
		}
		x, y := ox+f(g.X), oy+f(g.Y)
		r := math.Round((base-y)/s*1e5) / 1e5
		if gl.f != cur || m != mode || r != rise || !open {
			if open {
				p.op("] TJ")
			}
			if gl.f != cur {
				p.op("/" + p.res.use(resFont, gl.f.ref(p.w)) + " 1 Tf")
				cur = gl.f
			}
			if m != mode {
				if m != p.st.tr {
					p.op(fmt.Sprintf("%d Tr", m))
					p.st.tr = m
				}
				mode = m
			}
			if r != rise {
				p.b = appendNum(p.b, r)
				p.op(" Ts")
				rise = r
			}
			p.b = append(p.b, '[')
			open = true
		}
		if d := math.Round(float64((x-pen)/s)*1e6) / 1e3; d != 0 {
			p.b = appendNum(p.b, -d)
			pen += float64(d / 1000 * s)
		}
		p.b = fmt.Appendf(p.b, "<%04X>", gl.cid)
		pen += float64(float64(gl.f.width(gl.cid)) / 1000 * s)
	}
	if open {
		p.op("] TJ")
	}
	if rise != 0 {
		p.op("0 Ts")
	}
	p.op("ET")
	if patterned {
		p.restore()
	}

	// Outline glyphs of a font that does not allow embedding: paths.
	if fnt.restricted && anyOutline {
		if solid {
			p.setColor(col, false)
		}
		for _, g := range run.Glyphs {
			path, ok := run.Font.GlyphOutline(g.ID)
			if !ok || fnt.isColor(g.ID) {
				continue
			}
			p.save()
			p.concat(gfx.Affine{run.Size, 0, 0, run.Size, run.Origin.X + g.X, run.Origin.Y + g.Y})
			if !solid {
				lb := path.ControlBounds()
				if !p.setPaint(run.Paint, lb, false) {
					p.restore()
					continue
				}
			}
			p.path(path)
			p.op("f")
			p.restore()
		}
	}

	// Color glyphs.
	if anyColor && p.glyphDepth < maxGlyphNesting {
		uses := true
		ff, isFF := run.Font.(gfx.ForegroundColorFont)
		for k, g := range run.Glyphs {
			if !gs[k].color {
				continue
			}
			if isFF {
				uses = ff.ColorGlyphUsesForeground(g.ID)
			}
			key := glyphFormKey{run.Font.FontKey(), g.ID, gfx.Color{}}
			if uses {
				key.fg = fg
			}
			m := gfx.Affine{run.Size, 0, 0, run.Size, run.Origin.X + g.X, run.Origin.Y + g.Y}
			p.save()
			p.concat(m)
			form := p.glyphForm(key, run.Font, fg)
			if form != 0 {
				a := float32(1)
				if solid {
					a = col.A
				}
				p.setAlpha(a, false)
				p.op("/" + p.res.use(resXObject, form) + " Do")
			}
			p.restore()
		}
	}
}

// glyphForm returns the form XObject of a color glyph, drawn at the
// current local space (its em space), made at its first use.
func (p *painter) glyphForm(key glyphFormKey, fnt gfx.Font, fg gfx.Color) int {
	if n, ok := p.w.glyphFms[key]; ok {
		return n
	}
	dl := fnt.ColorGlyph(key.glyph, fg)
	n := 0
	if dl != nil && dl.Len() > 0 {
		sp := p.sub(dl)
		sp.cull = false
		sp.glyphDepth = p.glyphDepth + 1
		sp.st.tr = -1
		sp.run(0, dl.Len())
		n = p.w.o.alloc()
		p.w.o.stream(n, formDict(dl.Bounds(), "DeviceRGB", &sp.res), sp.b)
	}
	p.w.glyphFms[key] = n
	return n
}

// clusterTexts returns the characters each glyph of the run shows, and the
// width, in em, that it shows them at. The glyphs of a cluster that advance
// share its characters, in their order from left to right. Where they
// cannot (right-to-left text, fewer characters than glyphs), the first
// shows them all, as wide as the cluster. Marks show none, unless a cluster
// has nothing else: shapers put them anywhere in a cluster. Glyphs without
// a cluster show nothing. The results are the Writer's until its next run.
func (w *Writer) clusterTexts(run gfx.DrawGlyphRun) (out []string, widths []float32) {
	out, widths = w.texts[:0], w.widths[:0]
	for _, g := range run.Glyphs {
		out, widths = append(out, ""), append(widths, advanceOf(run.Font, g.ID))
	}
	w.texts, w.widths = out, widths
	// The glyphs by cluster, in their order: cluster<<32 | index.
	n := int32(len(run.Text))
	cs := w.clusters[:0]
	for k, g := range run.Glyphs {
		if g.Cluster >= 0 && g.Cluster < n {
			cs = append(cs, uint64(g.Cluster)<<32|uint64(k))
		}
	}
	w.clusters = cs
	slices.Sort(cs)
	for len(cs) > 0 {
		// The cluster's glyphs, and its text, which ends where the next
		// larger cluster starts.
		c, end, next := cs[0]>>32, n, 1
		for next < len(cs) && cs[next]>>32 == c {
			next++
		}
		gs := cs[:next]
		if cs = cs[next:]; len(cs) > 0 {
			end = int32(cs[0] >> 32)
		}
		// The glyphs that show it: those that advance, or else the first.
		first := int(uint32(gs[0]))
		owners := gs[:0]
		for _, g := range gs {
			if k := uint32(g); widths[k] > 0 {
				owners = append(owners, uint64(k))
			}
		}
		if len(owners) > 0 {
			first = int(owners[0])
		}
		s := normalizeText(run.Text[c:end])
		if len(owners) > 1 {
			if rs := []rune(s); len(rs) >= len(owners) && !strings.ContainsFunc(s, rightToLeft) {
				for j, k := range owners {
					out[k] = string(rs[j*len(rs)/len(owners) : (j+1)*len(rs)/len(owners)])
				}
				continue
			}
			for _, k := range owners[1:] {
				widths[first] += widths[k]
			}
		}
		out[first] = s
	}
	return out, widths
}

// rightToLeft reports the characters of the blocks of right-to-left
// scripts.
func rightToLeft(r rune) bool {
	return r >= 0x590 && r < 0x900 || r >= 0xFB1D && r < 0xFE00 || r >= 0xFE70 && r < 0xFF00 ||
		r >= 0x10800 && r < 0x11000 || r >= 0x1E800 && r < 0x1F000
}

// normalizeText makes the text of a cluster what a reader of the page
// sees: valid UTF-8, a run of white space (collapsed by layout) as one
// space, no control characters.
func normalizeText(s string) string {
	if strings.TrimFunc(s, unicode.IsSpace) == "" {
		if s == "" {
			return ""
		}
		return " "
	}
	if utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if unicode.IsControl(r) {
			r = ' '
		}
		b.WriteRune(r)
	}
	return b.String()
}
