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
// keeps them selectable. Glyphs show the characters of their clusters
// (ToUnicode); where a font's glyph already maps to other characters, the
// run is marked with its ActualText too.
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
	texts := clusterTexts(run)
	type glyph struct {
		f     *font
		cid   uint16
		color bool
	}
	gs := make([]glyph, len(run.Glyphs))
	conflict, anyOutline, anyColor := false, false, false
	for k, g := range run.Glyphs {
		color := run.Font.ColorGlyph(g.ID, fg) != nil
		_, outline := run.Font.GlyphOutline(g.ID)
		outline = outline && !color
		anyOutline = anyOutline || outline
		anyColor = anyColor || color
		f, cid := fnt.cidFor(run.Font, g.ID, color)
		gs[k] = glyph{f, cid, color}
		if texts[k] != "" && !f.setText(cid, texts[k]) {
			conflict = true
		}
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

	if conflict {
		var t []byte
		t = append(t, "/Span<</ActualText"...)
		t = appendText(t, normalizeText(run.Text))
		t = append(t, ">>BDC"...)
		p.op(string(t))
	}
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
	// The glyphs that show characters come first, then those that show
	// none (marks, the other glyphs of a cluster) on a line of their own:
	// text extraction reads a glyph placed back over the previous one, as
	// a mark is, as the start of a new word.
	order := make([]int, 0, len(run.Glyphs))
	for k := range run.Glyphs {
		if texts[k] != "" || run.Text == "" {
			order = append(order, k)
		}
	}
	second := len(order)
	for k := range run.Glyphs {
		if texts[k] == "" && run.Text != "" {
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
			if !ok || run.Font.ColorGlyph(g.ID, fg) != nil {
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
	if conflict {
		p.op("EMC")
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
		p.w.o.stream(n, formDict(dl.Bounds(), "DeviceRGB", &sp.res), sp.b, false)
	}
	p.w.glyphFms[key] = n
	return n
}

// clusterTexts returns the characters each glyph of the run shows: the
// text of its cluster for one glyph of the cluster, the first that
// advances (not a mark: shapers put marks anywhere in a cluster), nothing
// for the others and for glyphs without a cluster.
func clusterTexts(run gfx.DrawGlyphRun) []string {
	out := make([]string, len(run.Glyphs))
	if run.Text == "" {
		return out
	}
	n := int32(len(run.Text))
	owner := map[int32]int{} // cluster -> the glyph that shows its text
	for k, g := range run.Glyphs {
		c := g.Cluster
		if c < 0 || c >= n {
			continue
		}
		if o, ok := owner[c]; !ok || advanceOf(run.Font, run.Glyphs[o].ID) == 0 && advanceOf(run.Font, g.ID) > 0 {
			owner[c] = k
		}
	}
	// A cluster's text ends where the next larger cluster starts.
	starts := make([]int32, 0, len(owner))
	for c := range owner {
		starts = append(starts, c)
	}
	slices.Sort(starts)
	for i, c := range starts {
		end := n
		if i+1 < len(starts) {
			end = starts[i+1]
		}
		out[owner[c]] = normalizeText(run.Text[c:end])
	}
	return out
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
