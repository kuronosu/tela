package text

import (
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"unicode"

	"github.com/go-text/typesetting/bidi"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/harfbuzz"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/segmenter"
	"github.com/kuronosu/tela/internal/gfx"
)

// Shaping runs go-text's HarfBuzz port, whose faces and buffers are not safe
// for concurrent use: shapeMu serializes every use of them.
var (
	shapeMu  sync.Mutex
	shapeBuf *harfbuzz.Buffer // guarded by shapeMu
)

// shapeCalls counts HarfBuzz shaping calls, for tests that check that
// BreakLines never shapes.
var shapeCalls atomic.Int64

// hbFont returns the HarfBuzz font of f, created on first use. HarfBuzz
// works in font units (the scale is left at units per em), so positions
// are integers that layout scales to the font size. shapeMu must be held.
func (f *Face) hbFont() *harfbuzz.Font {
	if f.base != nil {
		return f.base.hbFont()
	}
	if f.hb == nil {
		f.hb = harfbuzz.NewFont(f.ShapingFace())
	}
	return f.hb
}

// hbFontFor returns the HarfBuzz font of f for a run of script: hbFont,
// except for a Hebrew run at a variable instance of a typeface whose
// go-text font has no gvar and whose GPOS has no Hebrew script. HarfBuzz
// then positions marks from glyph extents (its Hebrew shaper disables such
// a GPOS), which need the outlines: the run is shaped with the typeface's
// full go-text font (gotextglyf.go). shapeMu must be held.
func (f *Face) hbFontFor(script language.Script) *harfbuzz.Font {
	if f.base != nil {
		return f.base.hbFontFor(script)
	}
	tf := f.tf
	if script != language.Hebrew || f.coords == nil || !tf.goTextNoGvar || tf.ft.GPOS.FindScript(tagHebr) >= 0 {
		return f.hbFont()
	}
	if f.hbFull == nil {
		ft := tf.goTextFullFont()
		if ft == nil {
			return f.hbFont()
		}
		face := font.NewFace(ft)
		face.SetCoords(f.coords)
		f.hbFull = harfbuzz.NewFont(face)
	}
	return f.hbFull
}

// advanceUnits returns the advance of g in font units, the fusion-safe
// value of Face.Advance (an integer: variable advances are rounded).
func (f *Face) advanceUnits(g gfx.GlyphID) int32 {
	return int32(math.Round(float64(f.entry(g).advance) * f.upem))
}

// textSegments holds the UAX #14 and UAX #29 boundaries of the processed
// text: bit 0 a grapheme boundary before rune i, bit 1 a soft line break
// opportunity (as in Blink, asciiBreaks), bit 2 a mandatory break, bits 3 and 4 the start and the end
// of a word (a UAX #29 word segment that starts with a letter or a digit)
// before rune i.
const (
	segGrapheme = 1 << iota
	segSoft
	segMandatory
	segWordStart
	segWordEnd
)

func segmentText(runes []rune) []uint8 {
	out := make([]uint8, len(runes)+1)
	if len(runes) == 0 {
		return out
	}
	if printableASCII(runes) {
		segmentASCII(runes, out)
		return out
	}
	segmentUnicode(runes, out)
	return out
}

// segmentUnicode is segmentText for any text: out is all zeros.
func segmentUnicode(runes []rune, out []uint8) {
	var seg segmenter.Segmenter
	seg.Init(runes)
	git := seg.GraphemeIterator()
	for git.Next() {
		out[git.Grapheme().Offset] |= segGrapheme
	}
	out[len(runes)] |= segGrapheme
	lit := seg.LineIterator()
	for lit.Next() {
		ln := lit.Line()
		end := ln.Offset + len(ln.Text)
		if ln.IsMandatoryBreak {
			out[end] |= segMandatory
		} else {
			out[end] |= segSoft
		}
	}
	asciiBreaks(runes, out)
	markWords(&seg, runes, out)
}

// isForcedBreakChar reports the characters laid out as forced breaks (with
// no glyph): preserved newlines and the other mandatory breaks of UAX #14.
func isForcedBreakChar(r rune) bool {
	switch r {
	case '\n', '\r', 0x0B, 0x0C, 0x85, 0x2028, 0x2029:
		return true
	}
	return false
}

// shape runs bidi, script itemization, font fallback and HarfBuzz over the
// processed text and builds the runs, clusters and glyphs.
func (l *Layout) shape() {
	pt := &l.text
	n := len(pt.runes)
	// The bidi input: the text, with the control codes of the bidi spans
	// and of the inlines with a unicode-bidi (bidiInput) when there are
	// some.
	in, idx := pt.runes, []int32(nil)
	if len(l.bidi) > 0 || l.bidiInl != nil {
		in, idx = bidiInput(pt, l.bidi, l.bidiInl)
	}
	switch l.para.Direction {
	case DirectionRTL:
		l.base = 1
	case DirectionAuto:
		l.base = firstStrongDirection(in)
	}
	var bp bidi.Paragraph
	levels := bidiLevels(&bp, in, l.base, make([]uint8, 0, len(in)))
	var isolate []uint8
	if idx != nil {
		levels, isolate = dropControls(in, levels, idx, n)
	}
	scripts := make([]language.Script, n)
	resolveScripts(pt.runes, scripts)
	segs := segmentText(pt.runes)
	if l.hasPlaceholders() {
		l.tagBreaks(segs)
	}
	l.segs = segs

	if l.anchors {
		l.anchorContext()
		defer func() { l.ctxRunes, l.ctxIdx = nil, nil }()
	}
	shapeMu.Lock()
	defer shapeMu.Unlock()

	var fruns []Run
	// The font candidates of each style index, resolved by its first item:
	// a text of many lines has many items of one style.
	cands := make([]*candidates, len(l.styles))
	candOf := func(i int) *candidates {
		si := pt.style[i]
		if cands[si] == nil {
			cands[si] = l.coll.candidates(l.styles[si].query(), l.sinfo[si].size)
		}
		return cands[si]
	}
	scope := &paraScope{runes: pt.runes, scripts: scripts, cands: func(i int) *candidates {
		if pt.box[i] >= 0 {
			return nil
		}
		return candOf(i)
	}}
	for i := 0; i < n; {
		r := pt.runes[i]
		si := &l.sinfo[pt.style[i]]
		switch {
		case pt.box[i] >= 0:
			b := l.boxes[pt.box[i]]
			f := cfBox
			if l.isPlaceholder(pt.box[i]) {
				f |= cfTag
			}
			l.special(runBox, i, levels[i], si, b.Width, f)
			l.runs[len(l.runs)-1].box = pt.box[i]
			i++
			continue
		case r == '\t' && !l.para.WhiteSpace.collapses():
			l.special(runTab, i, levels[i], si, 0, cfTab|cfBidiWS)
			i++
			continue
		case isForcedBreakChar(r):
			l.special(runNewline, i, levels[i], si, 0, cfNewline|cfBidiWS)
			i++
			continue
		}
		// A text item: same level, script and shaping style.
		j := i + 1
		for j < n && pt.box[j] < 0 && levels[j] == levels[i] && scripts[j] == scripts[i] && (pt.split == nil || !pt.split[j]) &&
			(isolate == nil || isolate[j] == 0) &&
			!(pt.runes[j] == '\t' && !l.para.WhiteSpace.collapses()) && !isForcedBreakChar(pt.runes[j]) &&
			(pt.style[j] == pt.style[i] || l.styles[pt.style[j]].shapesLike(&l.styles[pt.style[i]])) {
			j++
		}
		cs := candOf(i)
		fruns = cs.itemize(pt.runes, i, j, segs, scripts[i], scope, fruns[:0])
		for _, fr := range fruns {
			if fr.waiting {
				l.emptyRun(int32(fr.Start), int32(fr.End), levels[i], si, segs, true)
				continue
			}
			l.shapeRun(fr.Face, int32(fr.Start), int32(fr.End), levels[i], scripts[i], si, segs)
		}
		i = j
	}
	if isolate != nil {
		for i := range l.runs {
			l.runs[i].isolate = isolate[l.runs[i].r0]
		}
	}
	l.boxClus = make([]int32, len(l.boxes))
	for i := range l.boxClus {
		l.boxClus[i] = -1
	}
	for ci := range l.clusters {
		c := &l.clusters[ci]
		if c.flags&cfBox != 0 {
			l.boxClus[l.runs[c.run].box] = int32(ci)
		}
	}
	l.setBreaks(segs)
}

// special appends a run of one cluster without glyphs (inline box, tab or
// forced break) at rune i.
func (l *Layout) special(kind runKind, i int, level uint8, si *styleInfo, adv float32, flags clusterFlag) {
	ri := int32(len(l.runs))
	ci := int32(len(l.clusters))
	g := int32(len(l.glyphs))
	rn := run{kind: kind, level: level, face: si.face, size: si.size, r0: int32(i), r1: int32(i + 1), c0: ci, c1: ci + 1, box: -1, lang: si.lang}
	l.runs = append(l.runs, rn)
	l.clusters = append(l.clusters, cluster{
		r0: int32(i), r1: int32(i + 1), g0: g, g1: g, run: ri,
		style: l.text.style[i], flags: flags, graph: 1, adv: adv,
	})
	l.runMetrics(&l.runs[ri])
}

// runMetrics sets the quantized metrics of run r at the layout's scale
// (for line-height: normal): its face's for a text run, its style's
// first available font's for a special run (the line gap only with
// line-height: normal).
func (l *Layout) runMetrics(r *run) {
	if r.kind == runText {
		f := r.face
		if f == nil {
			f = l.sinfo[l.clusters[r.c0].style].face // text whose font is still to come (emptyRun)
		}
		m := faceMetrics(f)
		r.ascent, r.descent, r.gap = l.qround(m.Ascent, r.size), l.qround(m.Descent, r.size), l.qround(m.LineGap, r.size)
		return
	}
	si := &l.sinfo[l.clusters[r.c0].style]
	r.ascent, r.descent, r.gap = si.ascent, si.descent, 0
	if si.normal && si.face != nil {
		r.gap = l.qround(si.face.Metrics().LineGap, si.size)
	}
}

// shapeRun shapes the runes [r0, r1) with face f and appends the run, its
// clusters and its glyphs. shapeMu must be held.
func (l *Layout) shapeRun(f *Face, r0, r1 int32, level uint8, script language.Script, si *styleInfo, segs []uint8) {
	if f == nil {
		l.emptyRun(r0, r1, level, si, segs, false)
		return
	}
	pt := &l.text
	// The context around the run: the text, without the anchors when
	// there are some (anchorContext).
	ctx, off := pt.runes, int(r0)
	if l.ctxIdx != nil {
		ctx, off = l.ctxRunes, int(l.ctxIdx[r0])
	}
	shaped := shapeCached(f, ctx, off, int(r1-r0), level%2 == 1, script, si)

	m := f.Metrics()
	ri := int32(len(l.runs))
	rn := run{kind: runText, level: level, face: f, size: si.size, r0: r0, r1: r1, box: -1, lang: si.lang,
		ascent: l.qround(m.Ascent, si.size), descent: l.qround(m.Descent, si.size), gap: l.qround(m.LineGap, si.size)}

	// Glyphs, scaled from font units to px.
	scale := float64(si.size) / f.upem
	g0 := int32(len(l.glyphs))
	l.glyphs = slices.Grow(l.glyphs, len(shaped))
	l.clusters = slices.Grow(l.clusters, int(r1-r0))
	for k := range shaped {
		g := &shaped[k]
		l.glyphs = append(l.glyphs, glyphData{
			id:  g.id,
			adv: float32(float64(g.adv) * scale),
			dx:  float32(float64(g.dx) * scale),
			dy:  -float32(float64(g.dy) * scale),
		})
	}

	// Cluster boundaries: HarfBuzz cluster starts that are also grapheme
	// boundaries and source character boundaries.
	cnt := int(r1 - r0)
	starts := make([]bool, cnt+1)
	starts[0], starts[cnt] = true, true
	for k := range shaped {
		if c := int(shaped[k].cluster); c >= 0 && c < cnt {
			starts[c] = true
		}
	}
	for p := 1; p < cnt; p++ {
		q := int(r0) + p
		if starts[p] && (segs[q]&segGrapheme == 0 || pt.src[q] <= pt.src[q-1]) {
			starts[p] = false
		}
	}
	atomOf := make([]int32, cnt)
	c0 := int32(len(l.clusters))
	for p := 0; p < cnt; {
		q := p + 1
		for q < cnt && !starts[q] {
			q++
		}
		a := int32(len(l.clusters)) - c0
		for k := p; k < q; k++ {
			atomOf[k] = a
		}
		graph := uint16(1)
		for k := p + 1; k < q; k++ {
			if segs[int(r0)+k]&segGrapheme != 0 && pt.src[int(r0)+k] > pt.src[int(r0)+k-1] {
				graph++
			}
		}
		l.clusters = append(l.clusters, cluster{r0: r0 + int32(p), r1: r0 + int32(q), g0: -1, g1: -1, run: ri,
			style: pt.style[int(r0)+p], graph: graph})
		p = q
	}
	for k := range shaped {
		c := min(max(int(shaped[k].cluster), 0), cnt-1)
		cl := &l.clusters[c0+atomOf[c]]
		gi := g0 + int32(k)
		if cl.g0 < 0 {
			cl.g0, cl.g1 = gi, gi+1
		} else {
			cl.g0, cl.g1 = min(cl.g0, gi), max(cl.g1, gi+1)
		}
	}
	for ci := c0; ci < int32(len(l.clusters)); ci++ {
		cl := &l.clusters[ci]
		if cl.g0 < 0 {
			cl.g0, cl.g1 = g0, g0
		}
		var adv float32
		for g := cl.g0; g < cl.g1; g++ {
			adv += l.glyphs[g].adv
		}
		cl.flags = clusterFlags(pt.runes[cl.r0:cl.r1])
		if cl.flags&cfInvisible != 0 {
			// Controls and lone format characters draw nothing and take no
			// space (HarfBuzz hides default ignorables but not C0 and C1
			// controls; Blink treats those as zero-width spaces).
			cl.g1 = cl.g0
			adv = 0
		}
		st := &l.styles[cl.style]
		if cl.flags&(cfInvisible|cfCursive) == 0 {
			adv += st.LetterSpacing
		}
		if cl.flags&cfWordSep != 0 {
			adv += st.WordSpacing
		}
		cl.adv = adv
	}
	rn.c0, rn.c1 = c0, int32(len(l.clusters))
	l.runs = append(l.runs, rn)
}

// emptyRun appends the run of the runes [r0, r1) when the collection has
// no font at all: one cluster per grapheme cluster (on source character
// boundaries, as shapeRun merges them), no glyphs, no advance (no letter-
// or word-spacing either: the text takes no space), and the metrics of
// noFontMetrics. While the font of the run is still to come (waiting,
// remote.go) the clusters take about the space it will give them, with the
// metrics of the style's font when that is here.
func (l *Layout) emptyRun(r0, r1 int32, level uint8, si *styleInfo, segs []uint8, waiting bool) {
	pt := &l.text
	ri := int32(len(l.runs))
	g := int32(len(l.glyphs))
	rn := run{kind: runText, level: level, size: si.size, r0: r0, r1: r1, box: -1, lang: si.lang}
	c0 := int32(len(l.clusters))
	for p := r0; p < r1; {
		q := p + 1
		for q < r1 && (segs[q]&segGrapheme == 0 || pt.src[q] <= pt.src[q-1]) {
			q++
		}
		graph := uint16(1)
		for k := p + 1; k < q; k++ {
			if segs[k]&segGrapheme != 0 && pt.src[k] > pt.src[k-1] {
				graph++
			}
		}
		cl := cluster{r0: p, r1: q, g0: g, g1: g, run: ri, style: pt.style[p], graph: graph}
		cl.flags = clusterFlags(pt.runes[p:q])
		if waiting && cl.flags&cfInvisible == 0 {
			cl.adv = waitingAdvance(pt.runes[p:q])*si.size + l.styles[cl.style].LetterSpacing
		}
		l.clusters = append(l.clusters, cl)
		p = q
	}
	rn.c0, rn.c1 = c0, int32(len(l.clusters))
	l.runs = append(l.runs, rn)
	l.runMetrics(&l.runs[ri])
}

// clusterFlags classifies the runes of a cluster.
func clusterFlags(rs []rune) clusterFlag {
	if r := rs[0]; len(rs) == 1 && r >= ' ' && r <= '~' {
		switch {
		case r == ' ':
			return cfSpace | cfWordSep | cfBidiWS
		case asciiAlnum(r):
			return cfLetter
		}
		return 0
	}
	return clusterFlagsOf(rs)
}

// clusterFlagsOf is clusterFlags from the properties of any runes.
func clusterFlagsOf(rs []rune) clusterFlag {
	var f clusterFlag
	r := rs[0]
	if len(rs) == 1 {
		switch {
		case r == ' ':
			f |= cfSpace | cfWordSep
		case r == 0xA0 || r == 0x1361 || r == 0x10100 || r == 0x10101 || r == 0x1039F || r == 0x1091F:
			f |= cfWordSep
		case r == 0x2007 || r == 0x202F:
			// no-break spaces: neither hang nor separate words
		case unicode.Is(unicode.Zs, r):
			f |= cfOtherSpace
		}
	}
	ws, inv := true, true
	for _, c := range rs {
		if !bidiWhitespace(c) {
			ws = false
		}
		if !(unicode.Is(unicode.Cf, c) || unicode.Is(unicode.Cc, c)) {
			inv = false
		}
	}
	if ws {
		f |= cfBidiWS
	}
	if inv {
		f |= cfInvisible
	}
	switch sc := language.LookupScript(r); {
	case sc == language.Han || sc == language.Hiragana || sc == language.Katakana || sc == language.Bopomofo,
		r >= 0xFF01 && r <= 0xFF60, r >= 0x3001 && r <= 0x303F:
		if !unicode.Is(unicode.Zs, r) {
			f |= cfCJK
		}
	}
	if unicode.IsLetter(r) || unicode.IsNumber(r) {
		f |= cfLetter
	}
	if cursiveScript(language.LookupScript(r)) {
		f |= cfCursive
	}
	return f
}

// cursiveScript reports the scripts whose letters join, which take no
// letter-spacing (CSS Text 3, section 8.2.1; Chromium does the same).
func cursiveScript(s language.Script) bool {
	switch s {
	case language.Arabic, language.Syriac, language.Mongolian, language.Nko, language.Phags_Pa,
		language.Mandaic, language.Manichaean, language.Psalter_Pahlavi, language.Sogdian,
		language.Old_Uyghur, language.Hanifi_Rohingya, language.Chorasmian, language.Adlam:
		return true
	}
	return false
}
