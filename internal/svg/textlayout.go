// Copyright 2022 the Resvg Authors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Modeled on usvg 0.51's text/layout.rs (clusters, letter- and
// word-spacing, textLength, anchors, baselines, decorations, writing
// mode); shaping and fonts are package text's. See THIRD_PARTY.md.

package svg

import (
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/go-text/typesetting/language"
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/text"
)

// Text layout. Each chunk is shaped as one paragraph by package text
// (bidi, font matching and fallback, synthesized bold and oblique, OpenType
// features) on one line, and its clusters are then placed as usvg places
// them: letter- and word-spacing, textLength, text-anchor, dx/dy/rotate,
// the baselines, text on a path and vertical text. The glyphs keep their
// faces, so they are drawn as gfx glyph runs.
//
// The arithmetic is fusion-safe (ADR-041): products that feed sums are
// rounded explicitly, transforms are gfx.Affine products.

// tglyph is a glyph of a cluster: its id and its pen position in the
// cluster (px, y down).
type tglyph struct {
	id   gfx.GlyphID
	x, y float32
}

// tcluster is a glyph cluster (usvg's GlyphCluster).
type tcluster struct {
	byteIdx  int // in the chunk's text
	text     string
	span     int // index of its span in the chunk, or -1
	cp       int // code point index in the chunk
	r        rune
	face     *text.Face
	size     float32
	glyphs   []tglyph
	width    float32 // the widest glyph advance
	advance  float32
	lenSpace float32 // textLength spacing
	ascent   float32 // above the baseline, positive
	descent  float32 // below the baseline, negative
	relShift bool
	t        gfx.Affine
	pathT    gfx.Affine
	visible  bool
}

func (cl *tcluster) height() float32 { return cl.ascent - cl.descent }

// transform is usvg's GlyphCluster::transform: pathT, then t.
func (cl *tcluster) transform() gfx.Affine { return cl.t.Mul(cl.pathT) }

// placedRun is a run of glyphs of one face in coordinates m maps to user
// space.
type placedRun struct {
	m      gfx.Affine
	face   *text.Face
	size   float32
	glyphs []gfx.Glyph
	text   string // what the glyphs show; their Clusters index it
}

// placedSpan is a span laid out: its glyphs and decorations in user space.
type placedSpan struct {
	sp                               *tspan
	runs                             []placedRun
	underline, overline, lineThrough gfx.Path
}

// placedText is a text element laid out.
type placedText struct {
	spans   []placedSpan
	bbox    gfx.Rect
	hasBBox bool
}

func (p *placedText) addBBox(r gfx.Rect) {
	if r.Empty() || !r.IsFinite() {
		return
	}
	if !p.hasBBox {
		p.bbox, p.hasBBox = r, true
		return
	}
	p.bbox = p.bbox.Union(r)
}

func deg2rad(a float32) float32 { return float32(float64(a) * math.Pi / 180) }

// rotateAt is a rotation by deg degrees around (x, y).
func rotateAt(deg, x, y float32) gfx.Affine {
	return gfx.Translate(x, y).Mul(gfx.Rotate(deg2rad(deg))).Mul(gfx.Translate(-x, -y))
}

// layoutText lays out d with the conversion's fonts.
func (c *conv) layoutText(d *textDesc) *placedText {
	out := &placedText{}
	for _, sp := range d.spans {
		c.adjustSize(sp)
	}
	var lastX, lastY float32
	for ci := range d.chunks {
		ch := &d.chunks[ci]
		x, y := lastX, lastY
		if ch.hasX {
			x = ch.x
		}
		if ch.hasY {
			y = ch.y
		}
		if ch.path != nil {
			x, y = 0, 0
		}
		clusters := c.shapeChunk(d, ch)
		if len(clusters) == 0 {
			continue
		}
		if d.vertical {
			applyWritingMode(clusters)
		}
		applyLetterSpacing(ch, clusters)
		applyWordSpacing(ch, clusters)
		applyLengthAdjust(ch, clusters)
		var curX, curY float32
		if ch.path == nil {
			curX, curY = positionsHorizontal(d, ch, clusters)
		} else {
			curX, curY = c.positionsOnPath(d, ch, clusters)
		}
		textT := gfx.Identity
		if d.vertical && ch.path == nil {
			textT = rotateAt(90, x, y)
		}
		bySpan := clustersBySpan(ch, clusters)
		for si := range ch.spans {
			sr := &ch.spans[si]
			sp := sr.sp
			face := c.primaryFace(sp)
			deco := decorationSpans(bySpan[si], clusters)
			spanT := textT.Mul(gfx.Translate(x, y))
			if ch.path == nil {
				spanT = spanT.Mul(gfx.Translate(0, baselineOf(sp, face, d.vertical)))
			}
			ps := placedSpan{sp: sp}
			if face != nil && len(deco) > 0 {
				m := face.Metrics().Scale(sp.size)
				thick := m.UnderlineThickness
				if sp.underline != nil {
					off := m.UnderlineOffset
					if d.vertical {
						off = float32(m.Ascent+m.Descent) / 2
					}
					ps.underline = decorationPath(off, thick, deco, spanT)
				}
				if sp.overline != nil {
					off := -m.Ascent
					if d.vertical {
						off = -float32(m.Ascent+m.Descent) / 2
					}
					ps.overline = decorationPath(off, thick, deco, spanT)
				}
				if sp.lineThrough != nil {
					off := m.StrikeoutOffset
					if d.vertical {
						off = 0
					}
					ps.lineThrough = decorationPath(off, thick, deco, spanT)
				}
				for _, p := range [...]*gfx.Path{&ps.underline, &ps.overline, &ps.lineThrough} {
					if !p.IsEmpty() {
						out.addBBox(p.Bounds())
					}
				}
			}
			c.placeGlyphs(&ps, bySpan[si], clusters, spanT)
			out.addBBox(spanBBox(bySpan[si], clusters, spanT))
			out.spans = append(out.spans, ps)
		}
		if d.vertical && ch.path == nil {
			curX, curY = curY, curX
		}
		lastX, lastY = x+curX, y+curY
	}
	return out
}

// clustersBySpan returns the indices of the clusters of each span of ch, in
// visual order.
func clustersBySpan(ch *chunk, clusters []tcluster) [][]int {
	out := make([][]int, len(ch.spans))
	for i := range clusters {
		if k := clusters[i].span; k >= 0 {
			out[k] = append(out[k], i)
		}
	}
	return out
}

// primaryFace is the face the span's font resolves to, whose metrics
// place its baseline and its decorations.
func (c *conv) primaryFace(sp *tspan) *text.Face {
	if c.fonts == nil {
		return nil
	}
	st := textStyleOf(sp)
	return c.fonts.StyleFace(&st)
}

// textStyleOf returns the text style of a span for package text.
func textStyleOf(sp *tspan) text.TextStyle {
	f := &sp.font
	st := text.TextStyle{Families: f.families, Size: sp.size, Weight: f.weight, Stretch: f.stretch, Language: sp.lang,
		NoOpticalSize: f.noOpsz}
	switch {
	case f.italic:
		st.Style = text.StyleItalic
	case f.oblique:
		st.Style = text.StyleOblique
	}
	if f.smallCaps {
		st.Features = append(st.Features, text.Feature{Tag: "smcp", Value: 1})
	}
	if !f.kerning {
		st.Features = append(st.Features, text.Feature{Tag: "kern", Value: 0})
	}
	st.Numeric, _ = numericVariant(f.numeric)
	for _, fs := range f.features {
		st.Features = append(st.Features, text.Feature{Tag: fs.tag, Value: fs.value})
	}
	for _, v := range f.variation {
		st.Variations = append(st.Variations, text.Variation{Tag: v.tag, Value: v.value})
	}
	return st
}

// numericVariant parses font-variant-numeric. A value that repeats a
// group (two figure styles, two spacings, two fraction styles, a keyword
// twice) is invalid.
func numericVariant(v string) (text.NumericVariant, bool) {
	var n text.NumericVariant
	var groups uint8
	for _, f := range splitFields(v) {
		var bit text.NumericVariant
		var group uint8
		switch f {
		case "normal":
			if v = strings.TrimSpace(v); v != "normal" {
				return 0, false
			}
			continue
		case "ordinal":
			bit, group = text.NumericOrdinal, 1
		case "slashed-zero":
			bit, group = text.NumericSlashedZero, 2
		case "lining-nums":
			bit, group = text.NumericLining, 4
		case "oldstyle-nums":
			bit, group = text.NumericOldstyle, 4
		case "proportional-nums":
			bit, group = text.NumericProportional, 8
		case "tabular-nums":
			bit, group = text.NumericTabular, 8
		case "diagonal-fractions":
			bit, group = text.NumericDiagonalFractions, 16
		case "stacked-fractions":
			bit, group = text.NumericStackedFractions, 16
		default:
			return 0, false
		}
		if groups&group != 0 {
			return 0, false
		}
		groups |= group
		n |= bit
	}
	return n, groups != 0 || strings.TrimSpace(v) == "normal"
}

func splitFields(s string) []string {
	var out []string
	start := -1
	for i := 0; i <= len(s); i++ {
		if i == len(s) || isSpace(s[i]) {
			if start >= 0 {
				out = append(out, s[start:i])
				start = -1
			}
		} else if start < 0 {
			start = i
		}
	}
	return out
}

// shapeChunk shapes the text of chunk ch of d and returns its clusters in
// visual order, each at the origin.
func (c *conv) shapeChunk(d *textDesc, ch *chunk) []tcluster {
	if c.fonts == nil || ch.text == "" {
		return nil
	}
	p := &text.Paragraph{Text: ch.text, Style: text.ParagraphStyle{WhiteSpace: text.WhiteSpacePre}}
	for i, sr := range ch.spans {
		st := textStyleOf(sr.sp)
		if i == 0 {
			p.Default = st
		}
		p.Spans = append(p.Spans, text.Span{Start: sr.start, End: sr.end, Style: st})
	}
	if ch.spans[0].sp.rtl {
		p.Style.Direction = text.DirectionRTL
	}
	p.Bidi, p.Style.Direction = chunkBidi(d, ch, p.Style.Direction)
	l := text.NewLayout(c.fonts, p)
	// The code point index of each byte.
	cps := make([]int32, len(ch.text))
	n := int32(-1)
	for i := range len(ch.text) {
		if utf8.RuneStart(ch.text[i]) {
			n++
		}
		cps[i] = n
	}
	out := make([]tcluster, 0, l.NumClusters())
	var runs []text.LineRun
	for li := 0; li < l.NumLines(); li++ {
		runs = l.LineRuns(li, runs[:0])
		for _, run := range runs {
			if run.Kind != text.RunText || run.ClusterStart < 0 {
				continue
			}
			add := func(i int) {
				k := l.Cluster(i)
				if k.Flags&text.ClusterNewline != 0 {
					return
				}
				cl := tcluster{byteIdx: k.TextStart, text: ch.text[k.TextStart:k.TextEnd], face: run.Face, size: run.Size, t: gfx.Identity, pathT: gfx.Identity, visible: true}
				cl.r, _ = utf8.DecodeRuneInString(ch.text[k.TextStart:])
				cl.cp = int(cps[k.TextStart])
				cl.span = ch.spanIndex(k.TextStart)
				if run.Face != nil {
					m := run.Face.Metrics()
					cl.ascent = float32(m.Ascent * run.Size)
					cl.descent = -float32(m.Descent * run.Size)
				}
				var pen float32
				for g := k.GlyphStart; g < k.GlyphEnd; g++ {
					gl := l.Glyph(g)
					if c.glyphs++; c.glyphs > maxTextGlyphs {
						break
					}
					cl.glyphs = append(cl.glyphs, tglyph{id: gl.ID, x: pen + gl.XOffset, y: gl.YOffset})
					pen += gl.Advance
					cl.width = max(cl.width, gl.Advance)
				}
				cl.advance = k.Advance
				if run.Face == nil {
					cl.advance = 0
				}
				out = append(out, cl)
			}
			if run.Level%2 == 1 {
				for i := run.ClusterEnd - 1; i >= run.ClusterStart; i-- {
					add(i)
				}
			} else {
				for i := run.ClusterStart; i < run.ClusterEnd; i++ {
					add(i)
				}
			}
		}
	}
	return out
}

// applyWritingMode turns the clusters for vertical text: upright
// characters (Unicode Vertical_Orientation U) stand up, the others are
// laid on their side and centered on the line.
func applyWritingMode(clusters []tcluster) {
	for i := range clusters {
		cl := &clusters[i]
		mid := float32(cl.ascent+cl.descent) / 2
		if upright(cl.r) {
			cl.pathT = gfx.Translate(0, mid).Mul(rotateAt(-90, cl.width/2, -mid))
			cl.ascent, cl.descent = cl.width/2, -cl.width/2
		} else {
			cl.t = cl.t.Mul(gfx.Translate(0, mid))
		}
	}
}

// upright reports whether r is upright in vertical text.
func upright(r rune) bool {
	lo, hi := 0, len(uprightRanges)
	for lo < hi {
		m := (lo + hi) / 2
		switch {
		case r < uprightRanges[m][0]:
			hi = m
		case r > uprightRanges[m][1]:
			lo = m + 1
		default:
			return true
		}
	}
	return false
}

// noSpacing are the scripts letter-spacing does not apply to (cursive
// scripts, CSS Text 3 section 8.2, from HarfBuzz's list as usvg has it).
var noSpacing = map[language.Script]bool{
	language.Arabic: true, language.Syriac: true, language.Nko: true, language.Manichaean: true,
	language.Psalter_Pahlavi: true, language.Mandaic: true, language.Mongolian: true, language.Phags_Pa: true,
	language.Devanagari: true, language.Bengali: true, language.Gurmukhi: true, language.Modi: true,
	language.Sharada: true, language.Syloti_Nagri: true, language.Tirhuta: true, language.Ogham: true,
}

func applyLetterSpacing(ch *chunk, clusters []tcluster) {
	any := false
	for _, s := range ch.spans {
		any = any || s.sp.letterSpacing != 0
	}
	if !any {
		return
	}
	for i := range clusters {
		cl := &clusters[i]
		if noSpacing[language.LookupScript(cl.r)] {
			continue
		}
		sp := ch.spanAt(cl.byteIdx)
		if sp == nil {
			continue
		}
		// Not after the last cluster: it would change the text's extent.
		if i != len(clusters)-1 {
			cl.advance += sp.letterSpacing
		}
		if !(cl.advance > 0) || math.IsInf(float64(cl.advance), 0) {
			cl.width, cl.advance, cl.glyphs = 0, 0, nil
		}
	}
}

// wordSeparator reports the word separators of CSS Text 3 (section 7.1).
func wordSeparator(r rune) bool {
	switch r {
	case 0x20, 0xA0, 0x1361, 0x10100, 0x10101, 0x1039F, 0x1091F:
		return true
	}
	return false
}

func applyWordSpacing(ch *chunk, clusters []tcluster) {
	any := false
	for _, s := range ch.spans {
		any = any || s.sp.wordSpacing != 0
	}
	if !any {
		return
	}
	for i := range clusters {
		cl := &clusters[i]
		if wordSeparator(cl.r) {
			if sp := ch.spanAt(cl.byteIdx); sp != nil {
				cl.advance += sp.wordSpacing
			}
		}
	}
}

// applyLengthAdjust applies textLength and lengthAdjust to the clusters of
// each span that has one.
func applyLengthAdjust(ch *chunk, clusters []tcluster) {
	var bySpan [][]int
	for si, sr := range ch.spans {
		sp := sr.sp
		if !sp.hasTextLength {
			continue
		}
		if bySpan == nil {
			bySpan = clustersBySpan(ch, clusters)
		}
		idx := bySpan[si]
		var width float32
		for _, i := range idx {
			width += clusters[i].width
		}
		if len(idx) == 0 {
			continue
		}
		if !sp.spacingGlyphs {
			var f float32
			if len(idx) > 1 {
				f = float32(sp.textLength-width) / float32(len(idx)-1)
			}
			for _, i := range idx {
				clusters[i].advance = clusters[i].width + f
				clusters[i].lenSpace = f
			}
			continue
		}
		f := sp.textLength / width
		if !(f >= 0.001) || math.IsInf(float64(f), 0) {
			continue
		}
		for _, i := range idx {
			clusters[i].t = clusters[i].t.Mul(gfx.Scale(f, 1))
			if ch.path != nil {
				clusters[i].advance = float32(clusters[i].advance * f)
				clusters[i].width = float32(clusters[i].width * f)
			}
		}
	}
}

// anchorOffset is usvg's process_anchor.
func anchorOffset(a anchor, width float32) float32 {
	switch a {
	case anchorMiddle:
		return -width / 2
	case anchorEnd:
		return -width
	}
	return 0
}

// relativeShifts returns the accumulated dx and dy of each cluster: dx and
// dy move a character and all those after it in logical order, while the
// clusters are in visual order.
func relativeShifts(d *textDesc, ch *chunk, clusters []tcluster) (shifts [][2]float32, first, last int) {
	order := make([]int, len(clusters))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return clusters[a].byteIdx - clusters[b].byteIdx })
	shifts = make([][2]float32, len(clusters))
	var sx, sy float32
	for _, i := range order {
		if cp := ch.cp0 + clusters[i].cp; cp < len(d.pos) {
			sx += d.pos[cp].dx
			sy += d.pos[cp].dy
		}
		shifts[i] = [2]float32{sx, sy}
	}
	return shifts, order[0], order[len(order)-1]
}

// positionsHorizontal places the clusters of a chunk on a line (usvg's
// resolve_clusters_positions_horizontal) and returns where the next chunk
// starts, from the chunk's position.
func positionsHorizontal(d *textDesc, ch *chunk, clusters []tcluster) (float32, float32) {
	shifts, first, last := relativeShifts(d, ch, clusters)
	if d.vertical {
		for i := range shifts {
			shifts[i] = [2]float32{shifts[i][1], -shifts[i][0]}
		}
	}
	for i := 1; i < len(clusters); i++ {
		if shifts[i] != shifts[i-1] {
			clusters[i].relShift = true
		}
	}
	left, right := float32(math.Inf(1)), float32(math.Inf(-1))
	var adv float32
	for i := range clusters {
		start := adv + shifts[i][0]
		end := float32(start+clusters[i].advance) - clusters[i].lenSpace
		left, right = min(left, start, end), max(right, start, end)
		adv += clusters[i].advance
	}
	x := float32(shifts[first][0]-left) + anchorOffset(ch.anchor, right-left)
	for i := range clusters {
		cl := &clusters[i]
		cl.t = cl.t.Mul(gfx.Translate(x+shifts[i][0], shifts[i][1]))
		if cp := ch.cp0 + cl.cp; cp < len(d.pos) && d.pos[cp].hasRotate {
			if a := d.pos[cp].rotate; a != 0 {
				cl.t = cl.t.Mul(gfx.Rotate(deg2rad(a)))
				cl.relShift = true
			}
		}
		x += cl.advance
	}
	return x + shifts[last][0], shifts[last][1]
}

// baselineOf returns how far a span's baseline is below the line's:
// baseline-shift, then dominant-baseline or alignment-baseline, with the
// hard-coded positions Chromium uses (usvg's resolve_baseline).
func baselineOf(sp *tspan, face *text.Face, vertical bool) float32 {
	if face == nil {
		return 0
	}
	m := face.Metrics().Scale(sp.size)
	var shift float32
	for i := len(sp.shifts) - 1; i >= 0; i-- {
		switch b := sp.shifts[i]; b.kind {
		case shiftSub, shiftSuper:
			sub, super, ok := face.ScriptOffsets()
			if !ok {
				sub, super = 0.2, 1/3.0
			}
			if b.kind == shiftSub {
				shift -= float32(sub * sp.size)
			} else {
				shift += float32(super * sp.size)
			}
		default:
			shift += b.v
		}
	}
	shift = -shift
	if !vertical {
		a := sp.alignment
		if a == baseAuto || a == baseBaseline {
			a = sp.dominant
		}
		shift += alignmentShift(a, &m)
	}
	return shift
}

// alignmentShift is usvg's alignment_baseline_shift: the baseline's
// distance below the alphabetic one, from the font's ascent, descent and
// x-height (m is scaled to the font size).
func alignmentShift(a baseline, m *text.Metrics) float32 {
	asc, desc := m.Ascent, -m.Descent
	switch a {
	case baseBeforeEdge, baseTextBeforeEdge:
		return asc
	case baseMiddle:
		return m.XHeight / 2
	case baseCentral:
		return asc - float32(asc-desc)/2
	case baseAfterEdge, baseTextAfterEdge, baseIdeographic:
		return desc
	case baseHanging:
		return float32(asc * 0.8)
	case baseMathematical:
		return asc / 2
	}
	return 0
}

// decoSpan is a piece of a decoration line: its width and the transform of
// its first cluster.
type decoSpan struct {
	width float32
	t     gfx.Affine
}

// decorationSpans splits the clusters idx of a span where a relative shift
// or a cluster of another span breaks the line (usvg's
// collect_decoration_spans).
func decorationSpans(idx []int, clusters []tcluster) []decoSpan {
	var out []decoSpan
	for k, i := range idx {
		cl := &clusters[i]
		if k == 0 || cl.relShift || idx[k-1] != i-1 {
			out = append(out, decoSpan{t: cl.t})
		}
		out[len(out)-1].width += cl.advance
	}
	return out
}

// decorationPath returns the rectangles of a decoration line at dy below
// the baseline, thick high, in user space.
func decorationPath(dy, thick float32, spans []decoSpan, spanT gfx.Affine) gfx.Path {
	var p gfx.Path
	for _, s := range spans {
		if !(s.width > 0) || !(thick > 0) {
			continue
		}
		m := spanT.Mul(s.t).Mul(gfx.Translate(0, dy))
		r := gfx.Rect{X0: 0, Y0: -thick / 2, X1: s.width, Y1: thick / 2}
		p.MoveTo(m.Apply(gfx.Pt(r.X0, r.Y0)))
		p.LineTo(m.Apply(gfx.Pt(r.X1, r.Y0)))
		p.LineTo(m.Apply(gfx.Pt(r.X1, r.Y1)))
		p.LineTo(m.Apply(gfx.Pt(r.X0, r.Y1)))
		p.Close()
	}
	return p
}

// spanBBox is the box resvg gives the text of a span: the font's ascent
// to descent over the advance of each visible cluster of the span (usvg
// 0.51 took every cluster of the chunk; the test suite's newer references,
// such as baseline-shift/object-bounding-box, take the span's).
func spanBBox(idx []int, clusters []tcluster, spanT gfx.Affine) gfx.Rect {
	var r gfx.Rect
	ok := false
	for _, i := range idx {
		cl := &clusters[i]
		if !cl.visible {
			continue
		}
		adv := cl.advance
		if !(adv > 0) {
			adv = 1
		}
		h := cl.height()
		if !(h > 0) {
			continue
		}
		b := spanT.Mul(cl.transform()).TransformRect(gfx.Rect{X0: 0, Y0: -cl.ascent, X1: adv, Y1: float32(-cl.ascent + h)})
		if !ok {
			r, ok = b, true
		} else {
			r = r.Union(b)
		}
	}
	return r
}

// placeGlyphs adds the glyphs of the clusters idx of a span to ps: one run
// per face for the clusters that are only moved, one per cluster for those
// turned, scaled or on a path.
func (c *conv) placeGlyphs(ps *placedSpan, idx []int, clusters []tcluster, spanT gfx.Affine) {
	var cur *placedRun
	var runIdx []int // the clusters of cur
	done := func() {
		if cur != nil {
			cur.setText(runIdx, clusters)
		}
		cur, runIdx = nil, runIdx[:0]
	}
	defer done()
	for _, i := range idx {
		cl := &clusters[i]
		if !cl.visible || cl.face == nil || len(cl.glyphs) == 0 {
			continue
		}
		m := spanT.Mul(cl.transform())
		if m.IsTranslate() {
			if cur == nil || cur.face != cl.face || cur.size != cl.size || !cur.m.IsIdentity() {
				done()
				ps.runs = append(ps.runs, placedRun{m: gfx.Identity, face: cl.face, size: cl.size})
				cur = &ps.runs[len(ps.runs)-1]
			}
			for _, g := range cl.glyphs {
				cur.glyphs = append(cur.glyphs, gfx.Glyph{ID: g.id, X: m[4] + g.x, Y: m[5] + g.y, Cluster: int32(cl.byteIdx)})
			}
			runIdx = append(runIdx, i)
			continue
		}
		done()
		run := placedRun{m: m, face: cl.face, size: cl.size, text: cl.text}
		for _, g := range cl.glyphs {
			run.glyphs = append(run.glyphs, gfx.Glyph{ID: g.id, X: g.x, Y: g.y})
		}
		ps.runs = append(ps.runs, run)
	}
}

// setText gives the run the text of its clusters idx, in logical order,
// and makes its glyphs' Clusters, offsets in the chunk, offsets in it.
func (r *placedRun) setText(idx []int, clusters []tcluster) {
	slices.SortFunc(idx, func(a, b int) int { return clusters[a].byteIdx - clusters[b].byteIdx })
	var b strings.Builder
	at := make(map[int32]int32, len(idx))
	for _, i := range idx {
		at[int32(clusters[i].byteIdx)] = int32(b.Len())
		b.WriteString(clusters[i].text)
	}
	r.text = b.String()
	for i := range r.glyphs {
		r.glyphs[i].Cluster = at[r.glyphs[i].Cluster]
	}
}
