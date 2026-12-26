package text

import (
	"math"
	"slices"
	"sync/atomic"

	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/harfbuzz"
	"github.com/go-text/typesetting/language"
	"github.com/kuronosu/tela/internal/gfx"
)

// Layout is a paragraph shaped once and broken into lines, possibly many
// times: NewLayout itemizes and shapes, BreakLines breaks, aligns and
// positions without shaping again (Parley's model). See the "Paragraph
// layout" section of the package documentation.
//
// A Layout is not safe for concurrent mutation: BreakLines and AlignTo
// must not run concurrently with any other method. The read-only methods
// (accessors, Paint, intrinsic widths after their first call) may run
// concurrently with each other.
type Layout struct {
	coll   *Collection
	src    string
	para   ParagraphStyle
	styles []TextStyle
	sinfo  []styleInfo
	decor  Decoration // the lines of every style
	text   procText
	segs   []uint8    // per boundary of text.runes: seg* flags (grapheme, line and word boundaries)
	base   uint8      // paragraph embedding level: 0 LTR, 1 RTL
	bidi   []BidiSpan // Paragraph.Bidi, while NewLayout shapes
	scale  float32    // display scale the line boxes are quantized for (Paragraph.Scale)
	// bidiInl are the inlines with a unicode-bidi, while NewLayout shapes
	// (nil when none has one).
	bidiInl *bidiInlines

	runs     []run
	clusters []cluster
	glyphs   []glyphData
	// boxes are Paragraph.Boxes followed by the placeholders of empty
	// inlines (inline.go); nboxes is the number of the caller's boxes.
	boxes   []InlineBox
	nboxes  int
	boxClus []int32 // cluster index of each box, -1 if the box has none
	anchors bool    // some box is an anchor (anchor.go)
	// ctxRunes is the text without its anchors while it is shaped, and
	// ctxIdx the index in it of each rune of the text (anchorContext).
	ctxRunes []rune
	ctxIdx   []int32
	// ioff are the offsets of the inlines (SetInlineOffset; nil when none
	// has one) and coff, derived from them, those of the clusters
	// (offset.go).
	ioff, coff []gfx.Point
	// ipos marks the positioned inlines (SetInlinePositioned; nil when
	// none is) and clayer, derived from it, is the paint layer of every
	// cluster.
	ipos   []bool
	clayer []int32
	// boxMin and boxMax are the min- and max-content widths of the boxes
	// (SetBox), for the intrinsic widths; nil until SetBox sets one.
	boxMin, boxMax []float32

	// Inlines (inline.go): their data, the innermost inline of each
	// cluster (-1: none), the start and end insets attached to each
	// cluster for line breaking (nil when no inline has any), and the
	// fragments of the lines.
	inlines []inlineData
	cin     []int32
	ext     []float32
	pull    []float32 // pullAt; nil without negative end edges
	pulls   bool      // an inline edge or a box has a negative width
	percent bool      // an inline has edges in percent (Inline.Percent)
	extOld  bool      // ext and pull are not those of the inlines' edges
	frags   []fragData
	istyle  int     // style index of Paragraph.Inlines[0]
	fseen   []int32 // scratch of buildFrags

	// Results of BreakLines.
	maxWidth   float32
	alignWidth float32
	lines      []lineData
	items      []itemData
	ellipses   []ellipsisData
	cadv       []float32 // per cluster: advance on its line
	cx         []float32 // per cluster: x of its left edge in layout coordinates
	cline      []int32   // per cluster: line index, -1 when hidden
	justUnits  []uint8   // per cluster: justification opportunities after it
	width      float32
	height     float32
	hiddenFrom int32 // first cluster dropped by LineClamp, or len(clusters)
	// geom is the Geometry of the lines, nil until asked for; geomShared
	// reports that some Geometry has the arrays lines, cx, cadv and cline
	// (geometry.go), which ownLines replaces before they change; clusShared,
	// that one has clusters, which replaceClusters does.
	geom       *Geometry
	geomShared bool
	clusShared bool

	levels []uint8 // scratch of buildItems: the levels of one line's items

	// Hyphenation (breaking.go): whether a style has a dictionary, the x of
	// each cluster on the line being broken, scratch hyphenation points as
	// clusters and as runes, a scratch word without its placeholders and the
	// rune of each of its runes, and the first and last rune of content plus
	// one (zero until computed).
	hyphenates bool

	scanX []float32
	hpts  []hyphenPoint
	hlocs []int32
	hword []rune
	hat   []int32
	cends [2]int32

	// cuts are the words broken inside a cluster (cut.go); softIn reports a
	// cluster with an opportunity inside.
	cuts   []cutData
	softIn bool

	// inkHits keeps the skip-ink intercepts of the glyphs (skipink.go),
	// made by the first paint that needs one.
	inkHits atomic.Pointer[glyphSlots[inkKept]]

	minContent, maxContent float32 // NaN until computed
}

// styleInfo is the resolved form of a TextStyle.
type styleInfo struct {
	face  *Face   // first available font, for the span box and decorations
	size  float32 // font size in px
	paint gfx.Paint
	// Span box (CSS Inline 3): quantized ascent and descent of face, the
	// resolved line height and the box above and below the baseline.
	ascent, descent, lineHeight float32
	over, under                 float32
	normal                      bool // line-height: normal
	xHeight                     float32
	// Decoration geometry in px, y down from the baseline (top edges).
	underline, underlineThick float32
	strike, strikeThick       float32
	overline                  float32
	decoPaint                 gfx.Paint

	features []harfbuzz.Feature
	lang     language.Language
	ellipsis *ellipsisData // built on first use
	hyphen   *ellipsisData // the hyphen of a hyphenated line, built on first use
	// hyph is the dictionary hyphens: auto breaks words with: the
	// collection's for the style's language, nil for none.
	hyph *Hyphenator
}

type runKind uint8

const (
	runText runKind = iota
	runBox
	runTab
	runNewline
)

// run is a shaping item: text of one face, direction, script and shaping
// style, or a special item (inline box, tab, forced break).
type run struct {
	kind  runKind
	level uint8
	// isolate is one more than the lowest level of the isolate controls
	// before the run (dropControls), or 0.
	isolate uint8
	face    *Face
	size    float32
	r0, r1  int32 // processed runes
	c0, c1  int32 // clusters
	box     int32 // inline box index for runBox
	script  language.Script
	// lang is the language of the run's style (TextStyle.Language), the
	// one shaping used; hyphenation and other language rules read it.
	lang language.Language
	// Quantized metrics of face at size, for line-height: normal.
	ascent, descent, gap float32
}

type clusterFlag uint16

const (
	cfSoftBefore clusterFlag = 1 << iota // soft wrap opportunity before the cluster
	cfMustBefore                         // forced line break before the cluster
	cfSpace                              // U+0020 (or a collapsed space, tab or newline)
	cfOtherSpace                         // another space separator that hangs (U+3000...)
	cfWordSep                            // word separator: word-spacing and justification
	cfTab                                // a preserved tab
	cfNewline                            // a preserved newline or other forced break character
	cfBox                                // an inline box
	cfCJK                                // CJK character: inter-character justification
	cfBidiWS                             // white space for rule L1 of UAX #9
	cfLetter                             // letter or digit, for word-break
	cfInvisible                          // controls and format characters: no letter-spacing
	cfCursive                            // a letter of a cursive script: no letter-spacing
	cfTag                                // with cfBox: the placeholder of an empty inline (inline.go)
	cfSoftInside                         // may have a soft wrap opportunity inside (cut.go)
)

// cluster is the unit of line breaking, positioning, hit-testing and
// truncation: one or more grapheme clusters that shaping cannot split
// (ligatures), always on grapheme and source character boundaries.
type cluster struct {
	r0, r1 int32 // processed runes
	g0, g1 int32 // glyphs, in visual order
	run    int32
	style  uint16
	flags  clusterFlag
	graph  uint16  // grapheme clusters it contains
	adv    float32 // advance in px with letter- and word-spacing; tabs: set by BreakLines
}

type glyphData struct {
	id          gfx.GlyphID
	adv, dx, dy float32 // px; dy grows downward
}

// BreakReason tells why a line ends.
type BreakReason uint8

const (
	// BreakNone ends the last line of the paragraph.
	BreakNone BreakReason = iota
	// BreakSoft is a wrap at a soft wrap opportunity.
	BreakSoft
	// BreakForced is a preserved newline or another forced break.
	BreakForced
	// BreakEmergency is a wrap inside a word (overflow-wrap).
	BreakEmergency
)

type lineData struct {
	c0, c1 int32 // logical cluster range, trailing white space included
	trail  int32 // first cluster of the trailing white space that hangs or is removed
	i0, i1 int32 // items, in visual order
	reason BreakReason

	top, height, baseline float32
	ascent, descent       float32 // above and below the baseline
	x                     float32 // left edge of the first visual item
	width                 float32 // advance without hanging white space
	hang                  float32 // advance of hanging white space
	justify               float32 // extra advance per justification opportunity
	ellipsis              int32   // index into ellipses, -1 if none
	f0, f1                int32   // inline fragments (Layout.frags)
	// hyphen is the style of the hyphen that ends the line (a break after
	// a soft hyphen or at a hyphenation point), -1 if none; it is drawn
	// after the line's last cluster, at hyx, hyw wide (included in width).
	hyphen   int32
	hyx, hyw float32
	// endc is the cluster whose advance on the line is its own plus enda
	// (unkernEnd), -1 if none.
	endc int32
	enda float32
}

type itemKind uint8

const (
	itemText itemKind = iota
	itemBox
	itemEllipsis
	itemIsolate // the controls between two isolates, while the line is reordered
)

// itemData is a piece of a line at one bidi level: the visible clusters
// of one run, an inline box, or an ellipsis.
type itemData struct {
	kind   itemKind
	level  uint8
	run    int32 // run, or ellipsis index for itemEllipsis
	c0, c1 int32 // logical cluster range
	x, w   float32
}

type ellipsisData struct {
	face   *Face
	size   float32
	style  uint16
	glyphs []glyphData
	width  float32
}

// NewLayout lays out p with the fonts of c: text-transform and white-space
// processing, bidi, script and font itemization, shaping, and line breaking
// without a width limit (call BreakLines to wrap). p is not retained.
//
// Shaping uses each Face's go-text face, which is not safe for concurrent
// use; NewLayout serializes its shaping internally, so it may be called from
// any goroutine.
//
// A collection with no font at all (or a nil one) is not an error: the
// text lays out with no glyphs and no width, its lines with the metrics of
// noFontMetrics, so the boxes around it keep a stable height, and it draws
// nothing (the collection reports it, SetNoFontHandler).
func NewLayout(c *Collection, p *Paragraph) *Layout {
	p.validate()
	if c == nil {
		c = emptyCollection
	}
	l := &Layout{
		coll:       c,
		src:        p.Text,
		para:       p.Style,
		scale:      normScale(p.Scale),
		minContent: float32(math.NaN()),
		maxContent: float32(math.NaN()),
	}
	l.styles = make([]TextStyle, len(p.Spans)+1, len(p.Spans)+1+len(p.Inlines))
	l.styles[0] = p.Default
	for i, s := range p.Spans {
		l.styles[i+1] = s.Style
	}
	l.istyle = len(l.styles)
	for _, in := range p.Inlines {
		l.styles = append(l.styles, in.Style)
	}
	l.boxes = slices.Clone(p.Boxes)
	l.nboxes = len(p.Boxes)
	l.bidi = p.Bidi
	for i := range l.boxes {
		if b := &l.boxes[i]; b.Anchor {
			b.Width, b.Height, b.Descent, b.Align = 0, 0, 0, BoxBaseline
			l.anchors = true
		}
	}
	order := make([]int, len(l.boxes))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return l.boxes[a].At - l.boxes[b].At })
	var tags []int32
	l.text, tags = prepareText(p, l.styles, order)
	for _, e := range tags {
		l.boxes = append(l.boxes, InlineBox{ID: -1, At: p.Inlines[e].End})
	}
	l.bidiInl = inlineBidi(p, &l.text, tags)
	l.resolveStyles()
	l.shape()
	l.bidi, l.bidiInl = nil, nil
	l.setupInlines(p, tags)
	l.glueAnchors()
	l.BreakLines(float32(math.Inf(1)))
	return l
}

// resolveStyles fills l.sinfo.
func (l *Layout) resolveStyles() {
	l.sinfo = make([]styleInfo, len(l.styles))
	for i := range l.styles {
		st := &l.styles[i]
		si := &l.sinfo[i]
		l.decor |= st.Decoration.Lines
		si.size = st.size()
		si.face = l.coll.Face(st.query(), si.size)
		si.paint = st.paint()
		si.decoPaint = st.Decoration.Paint
		if si.decoPaint == nil {
			si.decoPaint = si.paint
		}
		m := faceMetrics(si.face)
		l.resolveMetrics(i)
		if st.Decoration.FromFont {
			st.Decoration.Thickness = float32(m.UnderlineThickness * si.size)
		}
		si.underline = float32(m.UnderlineOffset * si.size)
		si.underlineThick = float32(m.UnderlineThickness * si.size)
		si.strike = float32(m.StrikeoutOffset * si.size)
		si.strikeThick = float32(m.StrikeoutThickness * si.size)
		if t := st.Decoration.Thickness; t > 0 && finite32(t) {
			si.strike += (si.strikeThick - t) / 2 // keep the strikeout centered
			si.underlineThick, si.strikeThick = t, t
		}
		if o := st.Decoration.Offset; st.Decoration.OffsetSet && finite32(o) {
			si.underline = o
		}
		si.features = styleFeatures(st)
		if st.Language != "" {
			si.lang = language.NewLanguage(st.Language)
			if st.Hyphens == HyphensAuto {
				si.hyph = l.coll.hyphenator(st.Language)
				l.hyphenates = l.hyphenates || si.hyph != nil
			}
		}
	}
}

// resolveMetrics sets the vertical metrics of style i at the layout's
// scale: the quantized ascent and descent of its first available font, its
// line height (line-height: normal is the quantized ascent, descent and
// line gap) and its box above and below the baseline.
func (l *Layout) resolveMetrics(i int) {
	st := &l.styles[i]
	si := &l.sinfo[i]
	m := faceMetrics(si.face)
	si.ascent, si.descent = l.qround(m.Ascent, si.size), l.qround(m.Descent, si.size)
	gap := l.qround(m.LineGap, si.size)
	normal := l.lineSum(si.ascent, si.descent, gap)
	si.normal = false
	switch st.LineHeight.Kind {
	case LineHeightScale:
		si.lineHeight = float32(st.LineHeight.Value * si.size)
	case LineHeightPx:
		si.lineHeight = st.LineHeight.Value
	default:
		si.lineHeight = normal
		si.normal = true
	}
	if !finite32(si.lineHeight) || si.lineHeight < 0 {
		si.lineHeight = normal
	}
	si.over, si.under = l.halfLeading(si.ascent, si.descent, si.lineHeight)
	// The x-height is not rounded: Chromium places vertical-align:
	// middle boxes with the exact value.
	si.xHeight = float32(m.XHeight * si.size)
	if si.xHeight <= 0 {
		si.xHeight = float32(si.ascent * 0.56)
	}
	si.overline = -si.ascent
}

// normScale returns the display scale s, or 1 when s is not a positive
// finite number.
func normScale(s float32) float32 {
	if !(s > 0) || math.IsInf(float64(s), 0) {
		return 1
	}
	return s
}

// Scale returns the display scale the line boxes are quantized for
// (Paragraph.Scale, SetScale).
func (l *Layout) Scale() float32 { return l.scale }

// SetScale quantizes the line boxes for display scale s (see
// Paragraph.Scale; zero, negative and non-finite values mean 1): the
// metrics of the styles and runs and the lines' heights and baselines
// are computed again, without shaping or breaking the lines again.
func (l *Layout) SetScale(s float32) {
	s = normScale(s)
	if s == l.scale {
		return
	}
	l.scale = s
	l.ownLines(false)
	for i := range l.sinfo {
		l.resolveMetrics(i)
	}
	for i := range l.runs {
		l.runMetrics(&l.runs[i])
	}
	l.placeLines()
}

// qround returns a font metric (em units) of a font of size px in logical
// px, rounded to whole device pixels at the layout's scale: Blink scales
// the font by the device scale factor and rounds its ascent, descent and
// line gap to whole pixels (SkScalarRoundToScalar), and so does Parley at
// scale 1. The product is Skia's, in single precision: 1.02 em of 75 px is
// 76.5, which rounds up.
func (l *Layout) qround(em, size float32) float32 {
	px := float32(size * l.scale)
	d := math.Round(float64(float32(em * px)))
	return float32(d / float64(l.scale))
}

// lineSum returns the line height of line-height: normal from quantized
// metrics (logical px): their sum in whole device pixels, as Blink's line
// spacing.
func (l *Layout) lineSum(ascent, descent, gap float32) float32 {
	k := float64(l.scale)
	d := l.dev(ascent) + l.dev(descent) + l.dev(gap)
	return float32(d / k)
}

// dev returns a quantized metric (logical px, a whole number of device
// pixels) in whole device pixels.
func (l *Layout) dev(v float32) float64 {
	return math.Round(float64(v) * float64(l.scale))
}

// halfLeading splits the leading of a box (CSS 2.1, section 10.8.1) as
// Blink does in device pixels (FontHeight::AddLeading): the line height
// in LayoutUnits (1/64 device px, rounded to the nearest), the leading
// halved in LayoutUnits (truncated toward zero) and rounded down to whole
// device pixels; the part above the baseline is the quantized ascent plus
// that half-leading, the part below is the rest of the line height.
func (l *Layout) halfLeading(ascent, descent, lineHeight float32) (over, under float32) {
	// Whole LayoutUnits are exact in float64 (no int64 overflow for any
	// finite input).
	k := float64(l.scale)
	a, d := l.dev(ascent), l.dev(descent)
	lu := math.Round(float64(lineHeight) * k * 64)
	half := math.Trunc((lu - float64((a+d)*64)) / 2)
	o := a + math.Floor(half/64)
	over = float32(o / k)
	return over, lineHeight - over
}

func finite32(v float32) bool { return v == v && !math.IsInf(float64(v), 0) }

// optionalLigatures are the features that letter-spacing disables, as in
// Chromium (CSS Text 3, section 8.2: no optional ligatures when spacing is
// added between characters).
var optionalLigatures = []string{"liga", "clig", "dlig", "hlig", "calt"}

func styleFeatures(st *TextStyle) []harfbuzz.Feature {
	var fs []harfbuzz.Feature
	add := func(tag string, v uint32) {
		if len(tag) != 4 {
			return
		}
		t := ot.MustNewTag(tag)
		for i := range fs {
			if fs[i].Tag == t {
				fs[i].Value = v
				return
			}
		}
		fs = append(fs, harfbuzz.Feature{Tag: t, Value: v, Start: harfbuzz.FeatureGlobalStart, End: harfbuzz.FeatureGlobalEnd})
	}
	if st.LetterSpacing != 0 {
		for _, t := range optionalLigatures {
			add(t, 0)
		}
	}
	for i, t := range numericTags {
		if st.Numeric&(1<<i) != 0 {
			add(t, 1)
		}
	}
	for _, f := range st.Features {
		add(f.Tag, f.Value)
	}
	return fs
}
