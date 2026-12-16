// Copyright 2019 the Resvg Authors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// The collection of text content is modeled on usvg 0.51's
// parser/svgtree/text.rs (white space: trim_text, the trimming across
// nodes of trim_text_nodes) and parser/text.rs (chunks, spans, the
// position and rotate lists, decorations, baseline shifts and fonts).
// See THIRD_PARTY.md.

package svg

import (
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/text"
)

// Text (SVG 2, chapter 11, as resvg and usvg lay it out; ADR-321).
//
// A text element is collected into chunks of characters that share one
// start position (text chunks: a new one starts at every character with an
// absolute x or y, at the start of a textPath and after it), each made of
// spans of one style (the character data of one element). White space is
// processed as usvg does after xml:space (newlines and tabs become spaces;
// by default runs of spaces collapse, and the spaces at the edges of the
// text and between its pieces are trimmed the way Chromium trims them).
// tref is the text of the element it references; a is a tspan; other
// elements inside text are ignored with their content, and textPath counts
// only as a child of the text element.
//
// Positions are per Unicode code point: the x, y, dx and dy lists of text
// and tspan elements give values to their characters in order (a list
// longer than the characters stops at their end), and rotate lists repeat
// their last value. Text is laid out when the fonts are known (Doc.Draw
// with Options.Fonts; textlayout.go), so the parse of a document is font
// independent and only its draws shape text.

// Limits for hostile text: the text elements beyond them are not drawn.
const (
	maxTextChars  = 1 << 19 // code points over all text elements, a chunk counting as chunkChars more
	maxTextGlyphs = 1 << 20 // glyphs laid out over all text elements of a draw
	maxPathLength = 1 << 16 // segments of a textPath's path that are measured
	chunkChars    = 8       // what laying out a chunk costs, in characters
)

// chargeText charges n characters to the document's budget (budget.go);
// false when its text is over the limit.
func (c *conv) chargeText(n int) bool {
	c.textChars += n
	return c.textChars <= maxTextChars && c.addWork(charWork*n)
}

// xmlSpace is the value of xml:space.
type xmlSpace uint8

const (
	spaceDefault xmlSpace = iota
	spacePreserve
)

func spaceOf(e *element, def xmlSpace) xmlSpace {
	switch v, ok := e.attr("xml:space"); {
	case !ok:
		return def
	case v == "preserve":
		return spacePreserve
	}
	return spaceDefault
}

// telem is an element of a text element's content: text, tspan (also tref
// and a) or textPath.
type telem struct {
	e      *element
	tag    string // "text", "tspan" or "textPath"
	tref   bool
	st     style
	anc    ancestry // e, its parent, ... (for the text properties)
	items  []titem
	parent *telem
}

// titem is a child of a telem: character data (el nil) or an element.
type titem struct {
	el    *telem
	s     string
	depth int
}

// collectText builds the content tree of the text element e, with its
// computed style st and the ancestry of its parent.
func (c *conv) collectText(e *element, st *style, up ancestry) *telem {
	space := spaceDefault
	for _, a := range append(ancestry{e}, up...) {
		if _, ok := a.attr("xml:space"); ok {
			space = spaceOf(a, spaceDefault)
			break
		}
	}
	root := &telem{e: e, tag: "text", st: *st, anc: append(ancestry{e}, up...)}
	c.collectContent(root, space, 0)
	trimText(root, space)
	return root
}

// collectContent appends the content of t.e to t.
func (c *conv) collectContent(t *telem, space xmlSpace, depth int) {
	e := t.e
	ti := 0
	emit := func(upTo int) {
		for ; ti < len(e.texts) && e.texts[ti].before <= upTo; ti++ {
			if !c.chargeText(utf8.RuneCountInString(e.texts[ti].s)) {
				return
			}
			t.items = append(t.items, titem{s: trimSpaces(e.texts[ti].s, space), depth: depth})
		}
	}
	for i, ch := range e.children {
		emit(i)
		if !c.addWork(elemWork+ch.size) || c.textChars > maxTextChars {
			return
		}
		tag := ch.tag
		switch tag {
		case "a", "tspan", "tref":
		case "textPath":
			if t.tag != "text" {
				continue
			}
		default:
			continue
		}
		k := &telem{e: ch, tag: tag, parent: t, anc: append(ancestry{ch}, t.anc...)}
		if tag != "textPath" {
			k.tag = "tspan"
		}
		k.st = cascade(declsOf(ch), &t.st, false)
		sp := spaceOf(ch, space)
		if tag == "tref" {
			k.tref = true
			if href, ok := ch.href(); ok {
				if id, ok := parseIRI(href); ok {
					if target := c.lookup(id); target != nil && knownTree(target) {
						var b strings.Builder
						allText(target, &b, 0)
						if b.Len() > 0 && c.chargeText(utf8.RuneCountInString(b.String())) {
							k.items = append(k.items, titem{s: trimSpaces(b.String(), sp), depth: depth + 1})
						}
					}
				}
			}
		} else {
			c.collectContent(k, sp, depth+1)
		}
		t.items = append(t.items, titem{el: k, depth: depth})
	}
	emit(len(e.children))
}

// svgElements are the elements usvg knows; it drops the others with their
// content, so a tref cannot reference text inside them.
var svgElements = func() map[string]bool {
	m := map[string]bool{}
	for _, n := range strings.Fields(`a circle clipPath defs ellipse feBlend feColorMatrix
		feComponentTransfer feComposite feConvolveMatrix feDiffuseLighting feDisplacementMap
		feDistantLight feDropShadow feFlood feFuncA feFuncB feFuncG feFuncR feGaussianBlur
		feImage feMerge feMergeNode feMorphology feOffset fePointLight feSpecularLighting
		feSpotLight feTile feTurbulence filter g image line linearGradient marker mask path
		pattern polygon polyline radialGradient rect stop style svg switch symbol text
		textPath tref tspan use`) {
		m[n] = true
	}
	return m
}()

// knownTree reports whether e and its ancestors are all known elements.
func knownTree(e *element) bool {
	for ; e != nil; e = e.parent {
		if !svgElements[e.tag] {
			return false
		}
	}
	return true
}

// allText appends all the character data of e and its descendants to b.
func allText(e *element, b *strings.Builder, depth int) {
	if depth > maxDepth || b.Len() > maxTextData {
		return
	}
	ti := 0
	for i, ch := range e.children {
		for ; ti < len(e.texts) && e.texts[ti].before <= i; ti++ {
			b.WriteString(e.texts[ti].s)
		}
		allText(ch, b, depth+1)
	}
	for ; ti < len(e.texts); ti++ {
		b.WriteString(e.texts[ti].s)
	}
}

// trimSpaces turns newlines and tabs into spaces and, unless space is
// preserved, collapses runs of spaces (usvg's trim_text).
func trimSpaces(s string, space xmlSpace) string {
	var b strings.Builder
	b.Grow(len(s))
	prev := rune(0)
	for _, r := range s {
		if r == '\r' || r == '\n' || r == '\t' {
			r = ' '
		}
		if space == spaceDefault && r == ' ' && prev == ' ' {
			continue
		}
		prev = r
		b.WriteRune(r)
	}
	return b.String()
}

// tref is a text item with its owner, for trimText.
type tref struct {
	it    *titem
	owner *telem
}

// trimText removes the spaces at the edges of the text and between its
// pieces as usvg does (its trim_text_nodes, which mimics Chromium).
func trimText(root *telem, space xmlSpace) {
	var nodes []tref
	var walk func(t *telem)
	walk = func(t *telem) {
		for i := range t.items {
			if t.items[i].el != nil {
				walk(t.items[i].el)
			} else {
				nodes = append(nodes, tref{&t.items[i], t})
			}
		}
	}
	walk(root)
	spaceAt := func(n tref) xmlSpace {
		sp := space
		// The xml:space of the element and its ancestors inside the text.
		var chain []*telem
		for t := n.owner; t != nil; t = t.parent {
			chain = append(chain, t)
		}
		for i := len(chain) - 1; i >= 0; i-- {
			sp = spaceOf(chain[i].e, sp)
		}
		return sp
	}
	first := func(s string) byte {
		if s == "" {
			return 0
		}
		return s[0]
	}
	last := func(s string) byte {
		if s == "" {
			return 0
		}
		return s[len(s)-1]
	}
	switch {
	case len(nodes) == 1:
		if space == spaceDefault {
			s := nodes[0].it.s
			switch {
			case s == " ":
				nodes[0].it.s = ""
			case len(s) >= 2:
				if s[0] == ' ' {
					s = s[1:]
				}
				if s != "" && s[len(s)-1] == ' ' {
					s = s[:len(s)-1]
				}
				nodes[0].it.s = s
			}
		}
	case len(nodes) > 1:
		var lastNonEmpty *tref
		n := len(nodes) - 1
		for i := 0; i < n; i++ {
			n1, n2 := nodes[i], nodes[i+1]
			if n1.it.s == "" && lastNonEmpty != nil {
				n1 = *lastNonEmpty
			}
			sp1, sp2 := spaceAt(n1), spaceAt(n2)
			c1, c2 := first(n1.it.s), last(n1.it.s)
			c3, c4 := first(n2.it.s), last(n2.it.s)
			if n1.it.depth < n2.it.depth {
				if c3 == ' ' && sp2 == spaceDefault {
					n2.it.s = n2.it.s[1:]
				}
			} else if c2 == ' ' && c2 == c3 {
				if sp1 == spaceDefault && sp2 == spaceDefault {
					n1.it.s = n1.it.s[:len(n1.it.s)-1]
				} else if sp1 == spacePreserve && sp2 == spaceDefault {
					n2.it.s = n2.it.s[1:]
				}
			}
			isFirst, isLast := i == 0, i == n-1
			if isFirst && c1 == ' ' && sp1 == spaceDefault && n1.it.s != "" {
				n1.it.s = n1.it.s[1:]
			} else if isLast && c4 == ' ' && n2.it.s != "" && sp2 == spaceDefault {
				n2.it.s = n2.it.s[:len(n2.it.s)-1]
			}
			if isLast && c2 == ' ' && n1.it.s != "" && n2.it.s == "" && strings.HasSuffix(n1.it.s, " ") {
				n1.it.s = n1.it.s[:len(n1.it.s)-1]
			}
			if strings.TrimSpace(n1.it.s) != "" {
				k := n1
				lastNonEmpty = &k
			}
		}
	}
}

// countChars returns the code points of t's content.
func countChars(t *telem) int {
	n := 0
	for _, it := range t.items {
		if it.el != nil {
			n += countChars(it.el)
		} else {
			n += utf8.RuneCountInString(it.s)
		}
	}
	return n
}

// charPos is the position of a character: absolute x, y and relative dx,
// dy, each when set.
type charPos struct {
	x, y, dx, dy float32
	hasX, hasY   bool
	rotate       float32
	hasRotate    bool
}

// positions returns the positions and rotations of the characters of root.
func (c *conv) positions(root *telem, total int, vp viewport) []charPos {
	list := make([]charPos, total)
	offset := 0
	var walk func(t *telem)
	walk = func(t *telem) {
		if t.tag != "textPath" {
			n := countChars(t)
			c.positionList(t, "x", axisX, vp, list[offset:offset+n], func(p *charPos, v float32) { p.x, p.hasX = v, true })
			c.positionList(t, "y", axisY, vp, list[offset:offset+n], func(p *charPos, v float32) { p.y, p.hasY = v, true })
			c.positionList(t, "dx", axisX, vp, list[offset:offset+n], func(p *charPos, v float32) { p.dx = v })
			c.positionList(t, "dy", axisY, vp, list[offset:offset+n], func(p *charPos, v float32) { p.dy = v })
		}
		for _, it := range t.items {
			if it.el != nil {
				walk(it.el)
			} else {
				offset += utf8.RuneCountInString(it.s)
			}
		}
	}
	walk(root)

	// Rotations: an element's list gives its characters their angles, the
	// last one repeated (also across elements, as usvg does).
	offset = 0
	var last float32
	var rot func(t *telem)
	rot = func(t *telem) {
		if v, ok := t.e.attr("rotate"); ok {
			if angles, ok := parseNumberList(v); ok && len(angles) > 0 {
				n := countChars(t)
				for i := 0; i < n; i++ {
					if i < len(angles) {
						last = angles[i]
					}
					list[offset+i].rotate, list[offset+i].hasRotate = last, true
				}
			}
		}
		for _, it := range t.items {
			if it.el != nil {
				rot(it.el)
			} else {
				offset += utf8.RuneCountInString(it.s)
			}
		}
	}
	rot(root)
	return list
}

// positionList sets the values of the length list attribute name of t.e
// on the characters of dst. A list with an invalid value is ignored
// (usvg); values past the characters are unused.
func (c *conv) positionList(t *telem, name string, ax axis, vp viewport, dst []charPos, set func(*charPos, float32)) {
	v, ok := t.e.attr(name)
	if !ok {
		return
	}
	var vals []float32
	for i := skipSpace(v, 0); i < len(v); {
		l, j, ok := scanLength(v, i)
		if !ok {
			return
		}
		if len(vals) < len(dst) {
			vals = append(vals, l.resolve(ax, vp, t.st.fonts()))
		}
		i = skipSep(v, j)
	}
	for k, x := range vals {
		set(&dst[k], x)
	}
}

// Text properties of a span.

type anchor uint8

const (
	anchorStart anchor = iota
	anchorMiddle
	anchorEnd
)

// baseline is a dominant-baseline or alignment-baseline value.
type baseline uint8

const (
	baseAuto baseline = iota
	baseBaseline
	baseBeforeEdge
	baseTextBeforeEdge
	baseMiddle
	baseCentral
	baseAfterEdge
	baseTextAfterEdge
	baseIdeographic
	baseAlphabetic
	baseHanging
	baseMathematical
	baseNoChange
)

var baselineNames = map[string]baseline{
	"auto": baseAuto, "baseline": baseBaseline, "before-edge": baseBeforeEdge,
	"text-before-edge": baseTextBeforeEdge, "middle": baseMiddle, "central": baseCentral,
	"after-edge": baseAfterEdge, "text-after-edge": baseTextAfterEdge, "ideographic": baseIdeographic,
	"alphabetic": baseAlphabetic, "hanging": baseHanging, "mathematical": baseMathematical,
	"no-change": baseNoChange, "use-script": baseAuto, "reset-size": baseAuto,
}

// shiftKind is the kind of one baseline-shift value.
type shiftKind uint8

const (
	shiftLength shiftKind = iota
	shiftSub
	shiftSuper
)

type bshift struct {
	kind shiftKind
	v    float32
}

// fontSpec is the font of a span.
type fontSpec struct {
	families  []string
	weight    float32
	italic    bool
	oblique   bool
	stretch   float32
	smallCaps bool
	kerning   bool
	features  []featureSetting
	numeric   string // font-variant-numeric
	variation []variationSetting
	noOpsz    bool // font-optical-sizing: none
}

type featureSetting struct {
	tag   string
	value uint32
}

type variationSetting struct {
	tag   string
	value float32
}

// decoStyle is the paint of a text decoration: the fill and stroke of the
// element that declares it.
type decoStyle struct {
	st    *style
	order [3]uint8 // the paint-order of the element that declares it
}

// tspan is the style of the characters of one element (usvg's TextSpan).
type tspan struct {
	st            *style
	font          fontSpec
	size          float32
	anchor        anchor
	dominant      baseline
	alignment     baseline
	shifts        []bshift
	letterSpacing float32
	wordSpacing   float32
	textLength    float32
	hasTextLength bool
	spacingGlyphs bool // lengthAdjust="spacingAndGlyphs"
	underline     *decoStyle
	overline      *decoStyle
	lineThrough   *decoStyle
	visible       bool
	lang          string
	rtl           bool
	order         [3]uint8 // paint-order (fill and stroke; text has no markers)
	// adjust is font-size-adjust; size is the computed font size until
	// layout adjusts it to the used one (adjustSize, textfont.go).
	adjust   sizeAdjust
	computed float32
}

// spanRange is a span in a chunk: bytes [start, end) of its text.
type spanRange struct {
	start, end int
	sp         *tspan
}

// textPathFlow is the path a chunk is laid out along.
type textPathFlow struct {
	path        gfx.Path
	m           *measured
	startOffset float32
}

// chunk is a text chunk.
type chunk struct {
	x, y       float32
	hasX, hasY bool
	anchor     anchor
	spans      []spanRange
	path       *textPathFlow
	text       string
	buf        []byte // text while it is collected
	cp0        int    // the index of its first code point in the text
	laid0      int    // the index of its first character among the laid out ones
}

// spanAt returns the span that holds the byte i.
func (ch *chunk) spanAt(i int) *tspan {
	if k := ch.spanIndex(i); k >= 0 {
		return ch.spans[k].sp
	}
	return nil
}

// spanIndex returns the index of the span that holds the byte i, or -1.
// The spans follow each other.
func (ch *chunk) spanIndex(i int) int {
	k := sort.Search(len(ch.spans), func(k int) bool { return i < ch.spans[k].end })
	if k == len(ch.spans) || i < ch.spans[k].start {
		return -1
	}
	return k
}

// textDesc is a text element ready to be laid out.
type textDesc struct {
	chunks   []chunk
	pos      []charPos
	vertical bool
	spans    []*tspan
	// bidi are the elements inside the text with a unicode-bidi other
	// than normal, in tree order; root is the text element's own
	// unicode-bidi and direction (bidi.go).
	bidi []bidiRange
	root bidiRange
}

// describeText collects the text element e (with computed style st, in the
// ancestry up) into chunks.
func (c *conv) describeText(e *element, st *style, up ancestry, vp viewport) *textDesc {
	root := c.collectText(e, st, up)
	if c.textChars > maxTextChars || c.err != nil {
		return nil
	}
	total := countChars(root)
	d := &textDesc{pos: c.positions(root, total, vp)}
	if v, _, ok := root.anc.find(tWritingMode); ok {
		switch v {
		case "tb", "tb-rl", "vertical-rl", "vertical-lr":
			d.vertical = true
		}
	}
	d.root = bidiOf(root)
	var b collector
	b.d, b.c, b.vp = d, c, vp
	b.collect(root)
	for i := range d.chunks {
		ch := &d.chunks[i]
		ch.text, ch.buf = string(ch.buf), nil
	}
	if !c.chargeText(chunkChars * len(d.chunks)) {
		return nil
	}
	return d
}

// collector is the state of the chunk collection (usvg's IterState).
type collector struct {
	c     *conv
	d     *textDesc
	vp    viewport
	chars int
	split bool
	flow  *textPathFlow
	chunk int // bytes in the current chunk
	laid  int // characters laid out (in chunks)
}

func (b *collector) collect(t *telem) {
	for _, it := range t.items {
		if it.el != nil {
			k := it.el
			if k.tag == "textPath" {
				flow := b.c.textPath(k, b.vp)
				if flow == nil {
					b.chars += countChars(k)
					continue
				}
				b.flow, b.split = flow, true
			}
			bi := -1
			if r := bidiOf(k); r.span.UnicodeBidi != text.BidiNormal {
				bi = len(b.d.bidi)
				r.start = b.laid
				b.d.bidi = append(b.d.bidi, r)
			}
			b.collect(k)
			if bi >= 0 {
				b.d.bidi[bi].end = b.laid
			}
			b.flow = nil
			if k.tag == "textPath" {
				b.split = true
			}
			continue
		}
		n := utf8.RuneCountInString(it.s)
		if n == 0 {
			continue
		}
		if !displayed(t) || !(t.st.fontSize > 0) {
			b.chars += n
			continue
		}
		sp := b.c.spanStyle(t, b.vp)
		if sp.adjust.zero() {
			// font-size-adjust: 0 draws nothing, like font-size: 0.
			b.chars += n
			continue
		}
		b.d.spans = append(b.d.spans, sp)
		newSpan := true
		for _, r := range it.s {
			l := utf8.RuneLen(r)
			if l < 0 {
				l = 3 // U+FFFD for invalid input
			}
			p := &b.d.pos[b.chars]
			if p.hasX || p.hasY || b.split || len(b.d.chunks) == 0 {
				b.chunk = 0
				b.d.chunks = append(b.d.chunks, chunk{x: p.x, y: p.y, hasX: p.hasX, hasY: p.hasY,
					anchor: chunkAnchor(sp, b.d.vertical), spans: []spanRange{{0, l, sp}}, path: b.flow, cp0: b.chars, laid0: b.laid})
				ch := &b.d.chunks[len(b.d.chunks)-1]
				ch.buf = utf8.AppendRune(nil, r)
			} else {
				ch := &b.d.chunks[len(b.d.chunks)-1]
				ch.buf = utf8.AppendRune(ch.buf, r)
				if newSpan {
					ch.spans = append(ch.spans, spanRange{b.chunk, b.chunk + l, sp})
				} else {
					ch.spans[len(ch.spans)-1].end += l
				}
			}
			b.split, newSpan = false, false
			b.chars++
			b.laid++
			b.chunk += l
		}
	}
}

// chunkAnchor is the anchor of a chunk that starts with span sp: with
// direction: rtl, start is the right end of horizontal text (SVG 2,
// section 11.10.1; Chromium; resvg ignores direction).
func chunkAnchor(sp *tspan, vertical bool) anchor {
	if !sp.rtl || vertical {
		return sp.anchor
	}
	switch sp.anchor {
	case anchorStart:
		return anchorEnd
	case anchorEnd:
		return anchorStart
	}
	return sp.anchor
}

// displayed reports whether the content of t is rendered: no element from
// it to the text element has display: none or fails its conditions.
func displayed(t *telem) bool {
	for ; t != nil; t = t.parent {
		if t.st.displayNone || (t.tag != "text" && !conditionsPass(t.e)) {
			return false
		}
	}
	return true
}

// spanStyle returns the style of the character data of t.
func (c *conv) spanStyle(t *telem, vp viewport) *tspan {
	a := t.anc
	st := t.st
	sp := &tspan{st: &st, size: st.fontSize, computed: st.fontSize, visible: !st.hidden}
	v, _, _ := a.find(tPaintOrder)
	sp.order, _ = parsePaintOrder(v)
	if v, _, ok := a.find(tTextAnchor); ok {
		switch v {
		case "middle":
			sp.anchor = anchorMiddle
		case "end":
			sp.anchor = anchorEnd
		}
	}
	if v, i, ok := a.find(tDominantBaseline); ok {
		sp.dominant = baselineNames[v]
		if sp.dominant == baseNoChange {
			sp.dominant = baseAuto
			if v, _, ok := a[i+1:].find(tDominantBaseline); ok && i+1 < len(a) {
				sp.dominant = baselineNames[v]
				if sp.dominant == baseNoChange {
					sp.dominant = baseAuto
				}
			}
		}
	}
	if v, _, ok := a.find(tAlignmentBaseline); ok {
		sp.alignment = baselineNames[v]
	}
	// baseline-shift: the values of t and its ancestors inside the text.
	for k := t; k != nil && k.tag != "text"; k = k.parent {
		v, ok := k.anc.own(tBaselineShift)
		if !ok {
			continue
		}
		switch v {
		case "sub":
			sp.shifts = append(sp.shifts, bshift{kind: shiftSub})
		case "super":
			sp.shifts = append(sp.shifts, bshift{kind: shiftSuper})
		case "baseline":
		default:
			l, ok := parseLength(v)
			if !ok {
				continue
			}
			if l.u == uPercent {
				sp.shifts = append(sp.shifts, bshift{v: float32(float64(k.st.fontSize) * float64(l.v) / 100)})
			} else {
				sp.shifts = append(sp.shifts, bshift{v: l.resolve(axisX, vp, k.st.fonts())})
			}
		}
	}
	sp.letterSpacing = c.spacing(a, tLetterSpacing, &st, vp)
	sp.wordSpacing = c.spacing(a, tWordSpacing, &st, vp)
	if v, ok := t.e.attr("textLength"); ok {
		if l, ok := parseLength(v); ok {
			if w := l.resolve(axisX, vp, st.fonts()); w >= 0 {
				sp.textLength, sp.hasTextLength = w, true
			}
		}
	}
	if v, ok := t.e.attr("lengthAdjust"); ok {
		sp.spacingGlyphs = v == "spacingAndGlyphs"
	} else if t.parent != nil {
		if v, ok := t.parent.e.attr("lengthAdjust"); ok {
			sp.spacingGlyphs = v == "spacingAndGlyphs"
		}
	}
	sp.underline = c.decoration(t, "underline")
	sp.overline = c.decoration(t, "overline")
	sp.lineThrough = c.decoration(t, "line-through")
	sp.font = c.fontOf(t)
	if v, _, ok := a.find(tFontSizeAdjust); ok {
		sp.adjust, _ = parseSizeAdjust(v)
	}
	if v, _, ok := a.find(tDirection); ok && v == "rtl" {
		sp.rtl = true
	}
	for _, e := range a {
		if v, ok := e.attr("xml:lang"); ok {
			sp.lang = v
			break
		}
		if v, ok := e.attr("lang"); ok {
			sp.lang = v
			break
		}
	}
	return sp
}

// spacing resolves letter-spacing or word-spacing ("normal" is 0).
func (c *conv) spacing(a ancestry, p tprop, st *style, vp viewport) float32 {
	v, i, ok := a.find(p)
	if !ok {
		return 0
	}
	l, ok := parseLength(v)
	if !ok {
		return 0
	}
	f := st.fonts()
	if i > 0 {
		// em refers to the font size of the element that declares it.
		if es := c.styleOfAncestor(a, i); es != nil {
			f = es.fonts()
		}
	}
	return l.resolve(axisX, vp, f)
}

// styleOfAncestor returns the computed style of a[i] in the source tree.
func (c *conv) styleOfAncestor(a ancestry, i int) *style {
	if i < 0 || i >= len(a) {
		return nil
	}
	return c.styleOf(a[i])
}

// decoration returns the paint of the text decoration kind of t's
// characters, or nil: a decoration declared on any ancestor applies, with
// the fill and stroke of the nearest element inside the text that
// declares it, else of the text element (usvg's resolve_decoration).
func (c *conv) decoration(t *telem, kind string) *decoStyle {
	has := func(e *element) bool {
		v, ok := declsOf(e).text(tTextDecoration)
		if !ok {
			return false
		}
		for _, f := range strings.Fields(v) {
			if f == kind {
				return true
			}
		}
		return false
	}
	found := false
	for _, e := range t.anc {
		if has(e) {
			found = true
			break
		}
	}
	if !found {
		return nil
	}
	for k := t; k != nil; k = k.parent {
		if has(k.e) || k.tag == "text" {
			st := k.st
			ds := &decoStyle{st: &st}
			v, _, _ := k.anc.find(tPaintOrder)
			ds.order, _ = parsePaintOrder(v)
			return ds
		}
	}
	return nil
}

// fontOf resolves the font of t's characters.
func (c *conv) fontOf(t *telem) fontSpec {
	a := t.anc
	f := fontSpec{weight: 400, stretch: 100, kerning: true}
	if v, _, ok := a.find(tFontFamily); ok {
		f.families = parseFamilies(v)
	}
	// The serif default when no family matches (usvg's and the browsers').
	f.families = append(f.families, "serif")
	if v, _, ok := a.find(tFontStyle); ok {
		f.italic = v == "italic"
		f.oblique = strings.HasPrefix(v, "oblique")
	}
	// Weights are relative to the parent's: walk from the root down.
	for i := len(a) - 1; i >= 0; i-- {
		if v, ok := declsOf(a[i]).text(tFontWeight); ok && v != "inherit" {
			if w, ok := fontWeightValue(v, f.weight); ok {
				f.weight = w
			}
		}
	}
	if v, _, ok := a.find(tFontStretch); ok {
		if s, ok := fontStretchValue(v); ok {
			f.stretch = s
		}
	}
	if v, _, ok := a.find(tFontVariant); ok && v == "small-caps" {
		f.smallCaps = true
	}
	if v, _, ok := a.find(tFontVariantCaps); ok {
		f.smallCaps = v == "small-caps"
	}
	if v, _, ok := a.find(tKerning); ok {
		if l, ok := parseLength(v); ok && l.v == 0 {
			f.kerning = false
		}
	}
	if v, _, ok := a.find(tFontKerning); ok && v == "none" {
		f.kerning = false
	}
	if v, _, ok := a.find(tFontVariantNumeric); ok {
		f.numeric = v
	}
	if v, _, ok := a.find(tFontFeatureSettings); ok {
		f.features, _ = parseFeatureSettings(v)
	}
	if v, _, ok := a.find(tFontVariationSettings); ok {
		f.variation = parseVariationSettings(v)
	}
	if v, _, ok := a.find(tFontOpticalSizing); ok {
		f.noOpsz = v == "none"
	}
	return f
}

// parseFeatureSettings parses font-feature-settings: normal, or a list of
// quoted four-letter tags with an optional value (on, off or an integer).
func parseFeatureSettings(v string) ([]featureSetting, bool) {
	if v == "normal" {
		return nil, true
	}
	var out []featureSetting
	for _, part := range splitList(v) {
		part = strings.TrimSpace(part)
		if len(part) < 6 || (part[0] != '"' && part[0] != '\'') || part[5] != part[0] {
			return nil, false
		}
		f := featureSetting{tag: part[1:5], value: 1}
		switch rest := strings.TrimSpace(part[6:]); rest {
		case "", "on":
		case "off":
			f.value = 0
		default:
			n, ok := parseNumber(rest)
			if !ok || n < 0 || n != float64(int64(n)) {
				return nil, false
			}
			f.value = uint32(min(n, 1<<16))
		}
		for _, r := range f.tag {
			if r < 0x20 || r > 0x7e {
				return nil, false
			}
		}
		out = append(out, f)
	}
	return out, len(out) > 0
}

// parseVariationSettings parses font-variation-settings: normal, or a list
// of quoted four-letter tags with a number; invalid entries are skipped
// (usvg).
func parseVariationSettings(v string) []variationSetting {
	if v == "normal" {
		return nil
	}
	var out []variationSetting
	for _, part := range splitList(v) {
		part = strings.TrimSpace(part)
		if len(part) < 6 || (part[0] != '"' && part[0] != '\'') || part[5] != part[0] {
			continue
		}
		n, ok := parseNumber(strings.TrimSpace(part[6:]))
		if !ok {
			continue
		}
		out = append(out, variationSetting{tag: part[1:5], value: float32(n)})
	}
	return out
}

// textPath resolves the path of a textPath element: its path attribute
// (SVG 2), else the shape its href references, in that element's user
// space (its transform applied). nil when there is none.
func (c *conv) textPath(t *telem, vp viewport) *textPathFlow {
	e := t.e
	var path gfx.Path
	var authorLen float64
	hasAuthor := false
	if d, ok := e.attr("path"); ok {
		path = parsePathData(d)
	}
	if path.IsEmpty() {
		href, ok := e.href()
		if !ok {
			return nil
		}
		id, ok := parseIRI(href)
		target := c.lookup(id)
		if !ok || target == nil {
			return nil
		}
		switch target.tag {
		case "path", "rect", "circle", "ellipse", "line", "polyline", "polygon":
		default:
			return nil
		}
		p, ok := c.geometry(target, c.styleOf(target), vp)
		if !ok || p.IsEmpty() {
			return nil
		}
		if m, ok := c.elemTransform(target, vp, c.styleOf(target).fonts(), func() (gfx.Rect, bool) { return p.Bounds(), true }); ok {
			p = p.Transform(m)
		}
		path = p
		if v, ok := target.attr("pathLength"); ok {
			if n, ok := parseNumber(v); ok && n >= 0 {
				authorLen, hasAuthor = n, true
			}
		}
	}
	if path.IsEmpty() || !path.IsFinite() || !c.countPoints(path) || !c.addWork(measureWork*len(path.Points())) {
		return nil
	}
	// side (SVG 2) is ignored, as Chromium and resvg do.
	flow := &textPathFlow{path: path, m: measure(path)}
	length := flow.m.total
	if v, ok := e.attr("startOffset"); ok {
		if l, ok := parseLength(v); ok {
			switch {
			case l.u == uPercent:
				flow.startOffset = float32(float64(float32(length)) * float64(l.v) / 100)
			default:
				off := float64(l.resolve(axisX, vp, t.st.fonts()))
				switch {
				case hasAuthor && authorLen > 0:
					flow.startOffset = float32(off * float64(float32(length)) / authorLen)
				case hasAuthor && off != 0:
					flow.startOffset = 3.4e38
					if off < 0 {
						flow.startOffset = -3.4e38
					}
				default:
					flow.startOffset = float32(off)
				}
			}
		}
	}
	return flow
}
