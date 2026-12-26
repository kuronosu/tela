// Package svg parses static SVG documents and draws them as gfx display
// list commands, for icons and SVG images (ADR-095).
//
// Parse decodes a document once (encoding/xml) and normalizes it into an
// immutable render tree: styles cascaded, lengths resolved, shapes turned
// into paths, use elements instantiated, gradients, clip paths and masks
// resolved for each element's bounding box. Draw then only walks the tree
// and records commands, so a document can be drawn many times, at any
// size and from any goroutine, cheaply. The per-draw inputs (Options:
// currentColor and author-CSS overrides on the root element, such as
// Tailwind's stroke-[1.5] or fill-current on an <svg>) do not need a new
// Parse.
//
// Text is the exception: it is laid out when the fonts are known, so Parse
// stays font independent. A document with text keeps its source tree, and
// Draw and Record with Options.Fonts convert it again with those fonts,
// once per font collection (the last few are cached), so later draws only
// walk the tree (text.go; ADR-321).
//
// # Scope
//
// Supported: the svg root (width, height, viewBox, preserveAspectRatio,
// overflow); nested svg; path (the full path grammar), rect, circle,
// ellipse, line, polyline, polygon; g and a; defs, use (x, y, href and
// xlink:href) and symbol; linearGradient and radialGradient (units,
// gradientTransform, href inheritance, pad/reflect/repeat, fx/fy/fr);
// clipPath and mask (mask-type, a mask's own mask, color-interpolation
// linearRGB in masks and gradients); the masks and the root's background of
// CSS, in layers of gradients, images and mask elements (csslayers.go);
// text, tspan, tref and textPath with every text property resvg supports
// (text.go);
// opacity, fill-opacity, stroke-opacity; fill, stroke and every stroke
// property (pathLength scales dashes); transform, also on the root and in
// CSS (3D functions too, flattened), after translate, rotate and scale,
// about transform-origin (transform.go); mix-blend-mode and isolation; calc(), min(), max()
// and clamp() in lengths, angles and numbers (calc.go);
// the geometry properties of CSS (cssgeom.go); display and visibility;
// presentation attributes, the style
// attribute and style sheets in style elements (type, class, id,
// attribute and universal selectors, :first-child, compounds,
// combinators, selector lists and specificity; css.go); inheritance;
// entities, with markup and of other entities; switch and conditional attributes (as usvg
// evaluates them); CSS units; CSS Color 4 colors
// without the newer color functions; filter, with every primitive resvg
// supports and the CSS filter functions (filter.go); image and feImage
// with PNG, JPEG, GIF, WebP and SVG from data: URLs, or from files
// through ParseOptions.Resolve (image.go); pattern (pattern.go); markers,
// paint-order, context-fill and context-stroke (marker.go, context.go,
// ADR-323).
//
// Ignored, like browsers ignore what they do not render: foreignObject,
// animation, scripts, files without a resolver, and unknown elements and
// attributes; also glyph-orientation-vertical, glyph-orientation-horizontal
// and text-rendering, which change nothing in Chromium 159 (ADR-332).
//
// Rendering follows Chromium where SVG leaves room (it is the pixel
// oracle of the tests): gradients interpolate unpremultiplied colors,
// invalid references to clip paths and masks are ignored, an
// objectBoundingBox gradient on a shape without width or height uses the
// paint's fallback, a document without viewBox but with a size is scaled
// to the box it is drawn into, whose background covers that box also where
// the viewBox does not reach, stroke-linejoin values Chromium does not
// support (miter-clip, arcs) are dropped, and images and pattern tiles are
// sampled bilinearly (ADR-329).
package svg

import (
	"sync"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/text"
)

// Doc is a parsed SVG document. It is immutable and safe for concurrent
// use.
type Doc struct {
	root node

	width, height float32 // intrinsic size; 0 when unknown
	viewBox       gfx.Rect
	hasViewBox    bool
	noRender      bool // a viewBox with a zero size, or display: none on the root
	aspect        aspect
	overflowVis   bool

	rootHasColor     bool
	rootColor        gfx.Color
	defaultRootColor gfx.Color

	rootPaints RootPaints

	// rootT is the root's transform (SVG 2) about its origin, in the
	// space of the document's Size, outside the viewBox mapping.
	rootT    gfx.Affine
	hasRootT bool

	// blends: an element has a mix-blend-mode; Draw isolates the
	// document, as browsers isolate an SVG image.
	blends bool

	// imagePixels counts the pixels its images decoded (image.go), those
	// of the documents it nests included.
	imagePixels int64

	// background is painted under all of the root; nil for none.
	background *layerSet

	// cost is what drawing the document takes (budget.go), without its
	// text: that is in the trees of src. That of the background is in both.
	cost, backgroundCost cost

	// src is the source of a document with text, converted again per font
	// collection (nil without text).
	src *textSource
}

// textSource is what the conversion of a document with text needs, and
// the trees converted with the last font collections.
type textSource struct {
	root   *element
	ids    map[string]*element
	cycles map[cutKey]uint8
	cuts   *cutSet
	st     style
	vp     viewport
	rect   gfx.Rect
	defRC  gfx.Color
	ld     *loader
	base   gfx.Affine // conv.m and page
	page   float64

	mu    sync.Mutex
	trees []fontTree // most recent first
}

// maxFontTrees is how many font collections a document keeps trees for.
const maxFontTrees = 4

type fontTree struct {
	fonts *text.Collection
	gen   uint64
	root  *node
	cost  cost
	ok    bool // false: the text did not fit the limits, the tree is Parse's
}

// RootPaints are the paints of the root element of a document, from its own
// declarations or the initial values: what the elements that set none paint
// with, which Options.Root overrides. A zero value is one that Options.Root
// cannot express (a paint server, a width in percent).
type RootPaints struct {
	Fill, Stroke   Paint
	StrokeWidth    float32
	HasStrokeWidth bool
}

// RootPaints returns the paints of the document's root element.
func (d *Doc) RootPaints() RootPaints { return d.rootPaints }

// rootPaint is the paint p of a root as a Paint. The currentColor of a root
// with a color of its own (hasColor) is not its context's.
func rootPaint(p *paintDecl, hasColor bool) Paint {
	switch {
	case p.kind == paintNone:
		return Paint{Kind: PaintNone}
	case p.kind == paintColor:
		return Paint{Kind: PaintColor, Color: p.color}
	case p.kind == paintCurrent && !hasColor:
		return Paint{Kind: PaintCurrentColor}
	}
	return Paint{}
}

// Parse decodes and normalizes an SVG document. It returns an error for
// malformed XML, a root element that is not svg, and documents beyond the
// limits on size and nesting (ErrTooComplex). Unsupported content is
// skipped, not reported.
func Parse(data []byte) (doc *Doc, err error) {
	return parse(data, &loader{budget: new(int64)})
}

// parse is Parse with the loader of the document's images (image.go).
func parse(data []byte, ld *loader) (doc *Doc, err error) {
	root, err := decode(data)
	if err != nil {
		return nil, err
	}
	if ld.work == nil {
		ld.work = new(int)
	}
	c := &conv{ids: map[string]*element{}, active: map[*element]bool{}, ld: ld, work: ld.work, m: gfx.Identity}
	if ld.depth > 0 && !c.addWork(elemWork/2*countElements(root)) {
		return nil, c.err
	}
	indexIDs(root, c.ids)
	c.cycles = filterCycles(root, c.lookup)

	d := &Doc{aspect: aspectOf(root)}
	init := initialStyle()
	st := cascade(declsOf(root), &init, true)
	root.styled = &st
	rd := declsOf(root)
	if rd.has(pColor) && !rd.inherits(pColor) && !rd.color.current {
		d.rootHasColor, d.rootColor = true, rd.color.c
	}
	d.defaultRootColor = gfx.Black
	if d.rootHasColor {
		d.defaultRootColor = d.rootColor
	}
	c.defaultRootColor = d.defaultRootColor
	d.rootPaints = RootPaints{Fill: rootPaint(&st.fill, d.rootHasColor), Stroke: rootPaint(&st.stroke, d.rootHasColor)}
	if w := st.strokeWidth; w.isAbsolute() {
		d.rootPaints.StrokeWidth, d.rootPaints.HasStrokeWidth = w.resolve(axisX, viewport{}, st.fonts()), true
	}
	d.overflowVis = st.overflowVisible

	if v, ok := root.attr("width"); ok {
		if l, ok := parseLength(v); ok && l.isAbsolute() && l.v > 0 {
			d.width = l.resolve(axisX, viewport{}, st.fonts())
		}
	}
	if v, ok := root.attr("height"); ok {
		if l, ok := parseLength(v); ok && l.isAbsolute() && l.v > 0 {
			d.height = l.resolve(axisY, viewport{}, st.fonts())
		}
	}
	if v, ok := root.attr("viewBox"); ok {
		if vb, ok := parseViewBox(v); ok {
			d.viewBox, d.hasViewBox = vb, true
			d.noRender = vb.Empty()
		}
	}
	// Percentages resolve against the viewBox, else the intrinsic size,
	// else the default object size (300 x 150).
	vp := viewport{300, 150}
	switch {
	case d.hasViewBox && !d.noRender:
		vp = viewport{d.viewBox.Width(), d.viewBox.Height()}
	default:
		if d.width > 0 {
			vp.w = d.width
		}
		if d.height > 0 {
			vp.h = d.height
		}
	}
	d.blends = usesBlend(root)
	c.rootVP = vp
	c.rootRect = gfx.Rect{X1: vp.w, Y1: vp.h}
	if d.hasViewBox {
		c.rootRect = d.viewBox
	}
	if ct, ok := ownTransform(root, rd); ok && (ct.fns != nil || ct.t != gfx.Identity) {
		// usvg: the root's origin is resolved against its size, and is
		// 50% 50% by default (CSS's initial value; other elements have
		// no layout box, so theirs is 0 0).
		sz := d.Size()
		svp := viewport{sz.W, sz.H}
		f := st.fonts()
		o := [3]length{{v: 50, u: uPercent}, {v: 50, u: uPercent}}
		if rd.hasOrigin {
			o = rd.origin
		}
		d.rootT = ct.about(originIn(o, svp, f), svp, f)
		d.hasRootT = d.rootT != gfx.Identity
	}
	c.m, c.page = gfx.Identity, float64(c.rootRect.Width())*float64(c.rootRect.Height())
	if d.hasRootT {
		c.m = d.rootT
	}
	c.cuts = c.refCycles(root)
	if st.displayNone {
		d.noRender = true
	}
	if !d.noRender {
		n, ok := c.convertRoot(root, &st, vp)
		drawn := c.spent
		d.background = c.background(root, &st)
		d.backgroundCost = c.spent.minus(drawn)
		if c.err != nil {
			return nil, c.err
		}
		d.cost = c.spent
		if ok {
			d.root = n
		} else if !c.hasText && d.background == nil {
			d.noRender = true
		}
		d.imagePixels = *ld.budget
		if c.hasText {
			d.src = &textSource{root: root, ids: c.ids, cycles: c.cycles, cuts: c.cuts, st: st, vp: vp, rect: c.rootRect, defRC: d.defaultRootColor, ld: ld, base: c.m, page: c.page}
		}
	}
	return d, nil
}

// convertRoot converts the children of the root element.
func (c *conv) convertRoot(root *element, st *style, vp viewport) (node, bool) {
	if c.cycles[cutKey{e: root}]&cycleFilter != 0 {
		rs := *st
		rs.filter = nil
		st = &rs
	}
	n := node{kind: kindGroup, children: c.children(root, st, vp)}
	if c.err != nil {
		return node{}, false
	}
	c.atRoot = true
	n, ok := c.effects(n, st, vp)
	return n, ok && c.err == nil && (len(n.children) > 0 || n.filters != nil)
}

// countElements returns the elements of the tree of e.
func countElements(e *element) int {
	n := 1
	for _, ch := range e.children {
		n += countElements(ch)
	}
	return n
}

// tree returns the render tree to draw with the fonts of opts: Parse's, or
// for a document with text the tree converted with those fonts.
func (d *Doc) tree(opts *Options) *node {
	n, _ := d.treeWith(opts.Fonts, opts.FontsGen, nil)
	return n
}

// drawTree is tree for drawing with opts, whose fonts it drops when the
// text does not fit the limits: the SVG images draw theirs neither.
func (d *Doc) drawTree(opts *Options) *node {
	n := d.tree(opts)
	if n == &d.root {
		opts.Fonts = nil
	}
	return n
}

// costWith returns what drawing the document with fonts takes, and how deep
// it nests layers. Laying out its text is charged to work.
func (d *Doc) costWith(fonts *text.Collection, gen uint64, work *int) (cost, int32) {
	n, k := d.treeWith(fonts, gen, work)
	return k, n.layers
}

// treeWith is tree and the cost of its result; the work of a conversion is
// charged to work, if any.
func (d *Doc) treeWith(fonts *text.Collection, gen uint64, work *int) (*node, cost) {
	s := d.src
	if s == nil || fonts == nil {
		return &d.root, d.cost
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, t := range s.trees {
		if t.fonts == fonts && t.gen == gen {
			if i > 0 {
				copy(s.trees[1:i+1], s.trees[:i])
				s.trees[0] = t
			}
			if !t.ok {
				return &d.root, d.cost
			}
			return t.root, t.cost
		}
	}
	c := &conv{ids: s.ids, cycles: s.cycles, cuts: s.cuts, active: map[*element]bool{}, defaultRootColor: s.defRC, rootVP: s.vp, rootRect: s.rect, fonts: fonts, fontsGen: gen, ld: s.ld, work: work, m: s.base, page: s.page, spent: d.backgroundCost}
	st := s.st
	n, ok := c.convertRoot(s.root, &st, s.vp)
	t := fontTree{fonts: fonts, gen: gen, root: &n, cost: c.spent, ok: c.err == nil}
	if !ok && t.ok {
		t.root = &node{kind: kindGroup}
	}
	if len(s.trees) >= maxFontTrees {
		s.trees = s.trees[:maxFontTrees-1]
	}
	s.trees = append([]fontTree{t}, s.trees...)
	if !t.ok {
		return &d.root, d.cost
	}
	return t.root, t.cost
}

// usesBlend reports whether an element of e's tree has a mix-blend-mode.
func usesBlend(e *element) bool {
	if declsOf(e).blend != gfx.SrcOver {
		return true
	}
	for _, ch := range e.children {
		if usesBlend(ch) {
			return true
		}
	}
	return false
}

// indexIDs maps ids to elements; the first element with an id wins, like
// getElementById.
func indexIDs(e *element, ids map[string]*element) {
	if id, ok := e.attr("id"); ok && id != "" {
		if _, dup := ids[id]; !dup {
			ids[id] = e
		}
	}
	for _, ch := range e.children {
		indexIDs(ch, ids)
	}
}

// Intrinsic returns the document's intrinsic width and height in px (0
// when the root's width or height is missing, a percentage or invalid)
// and its intrinsic aspect ratio width/height (from the viewBox, else
// from both sizes; 0 when unknown).
func (d *Doc) Intrinsic() (width, height, ratio float32) {
	if d.hasViewBox && d.viewBox.Width() > 0 && d.viewBox.Height() > 0 {
		ratio = d.viewBox.Width() / d.viewBox.Height()
	} else if d.width > 0 && d.height > 0 {
		ratio = d.width / d.height
	}
	return d.width, d.height, ratio
}

// Size returns the size to draw the document at when nothing else sets
// it: its width and height; a missing one from the other and the ratio;
// both missing, the viewBox's size; and the default object size 300 x 150
// (CSS) for what is still unknown.
func (d *Doc) Size() gfx.Size {
	w, h, ratio := d.Intrinsic()
	switch {
	case w > 0 && h > 0:
	case w > 0 && ratio > 0:
		h = w / ratio
	case h > 0 && ratio > 0:
		w = h * ratio
	case w == 0 && h == 0 && d.hasViewBox && d.viewBox.Width() > 0 && d.viewBox.Height() > 0:
		w, h = d.viewBox.Width(), d.viewBox.Height()
	}
	if !(w > 0) {
		w = 300
	}
	if !(h > 0) {
		h = 150
	}
	return gfx.Size{W: w, H: h}
}

// ImageBytes returns the memory the document's decoded raster images take
// (4 bytes a pixel), those of the SVG images it shows included.
func (d *Doc) ImageBytes() int { return 4 * int(d.imagePixels) }

// ViewBox returns the root's viewBox and whether it has a valid one.
func (d *Doc) ViewBox() (gfx.Rect, bool) { return d.viewBox, d.hasViewBox }

// Clips reports whether the document is clipped to the box it is drawn
// into: the root's overflow is not visible (the default; browsers always
// clip an SVG shown by <img>).
func (d *Doc) Clips() bool { return !d.overflowVis }

// UsesCurrentColor reports whether the drawing depends on the root's
// color (Options.CurrentColor or Root.Color) without overrides: some paint
// is currentColor where the color is inherited from the root.
func (d *Doc) UsesCurrentColor() bool {
	return (d.root.deps|d.background.rootDeps())&fromRootColor != 0
}

// Transform returns the transform from the document's user space to dst
// (logical px): the viewBox mapped by preserveAspectRatio; without a
// viewBox, the intrinsic size is treated as one (Chromium scales such
// documents too), and without either the user space is px at dst's
// origin.
func (d *Doc) Transform(dst gfx.Rect) gfx.Affine {
	if d.hasRootT {
		// The root's transform applies in the space of its size, between
		// the viewBox mapping and the placement into dst.
		sz := d.Size()
		s := gfx.Rect{X1: sz.W, Y1: sz.H}
		inner := gfx.Identity
		if d.hasViewBox && !d.viewBox.Empty() {
			inner = viewBoxTransform(d.viewBox, s, d.aspect)
		}
		return viewBoxTransform(s, dst, d.aspect).Mul(d.rootT).Mul(inner)
	}
	switch {
	case d.hasViewBox && !d.viewBox.Empty():
		return viewBoxTransform(d.viewBox, dst, d.aspect)
	case d.width > 0 && d.height > 0:
		return viewBoxTransform(gfx.Rect{X1: d.width, Y1: d.height}, dst, d.aspect)
	}
	return gfx.Translate(dst.X0, dst.Y0)
}

// rootColor returns the color currentColor takes where it is inherited
// from the root.
func (d *Doc) rootColorFor(opts *Options) gfx.Color {
	switch {
	case opts.Root.HasColor:
		return opts.Root.Color
	case d.rootHasColor:
		return d.rootColor
	}
	return opts.CurrentColor
}

// drawer returns a drawer of the document into b.
func (d *Doc) drawer(b *gfx.Builder, opts *Options) *drawer {
	return &drawer{b: b, opts: opts, rc: d.rootColorFor(opts), defaultRC: d.defaultRootColor, rel: gfx.Identity}
}

// Draw records the document into b, fitted into dst (logical px) by
// Transform and clipped to dst unless the root's overflow is visible.
func (d *Doc) Draw(b *gfx.Builder, dst gfx.Rect, opts Options) {
	d.place(b, dst, opts, func(dr *drawer, root *node) { dr.node(root) })
}

// place calls draw, which draws the tree root in the user space of the
// document into b, in the transform, the clip and the layers that fit it into
// dst, over the background.
func (d *Doc) place(b *gfx.Builder, dst gfx.Rect, opts Options, draw func(dr *drawer, root *node)) {
	if d.noRender || dst.Empty() || !dst.IsFinite() {
		return
	}
	root := d.drawTree(&opts)
	dr := d.drawer(b, &opts)
	clip := !d.overflowVis
	if clip {
		b.PushClipRect(dst)
	}
	if d.blends {
		b.PushLayer(1, gfx.SrcOver)
	}
	if d.background != nil {
		dr.drawBackground(d.background, dst)
	}
	t := d.Transform(dst)
	masked := root.mask != nil && root.mask.ofRoot()
	if masked {
		b.PushMaskLayer(gfx.Mask{List: dr.cssMaskList(root.mask.css, dst, t), Mode: gfx.MaskAlpha}, 1, gfx.SrcOver)
	}
	b.PushTransform(t)
	draw(dr, root)
	b.PopTransform()
	if masked {
		b.PopLayer()
	}
	if d.blends {
		b.PopLayer()
	}
	if clip {
		b.PopClip()
	}
}

// Record returns the document drawn in its user space (no viewport
// transform or clip), for callers that cache a list per Options and place
// it with DrawRecorded. The list is nil when nothing is drawn, and lacks what
// depends on the size it is drawn at (the background, a mask of the root).
func (d *Doc) Record(opts Options) *gfx.DisplayList {
	if d.noRender {
		return nil
	}
	return record(d.drawTree(&opts), &opts, d.rootColorFor(&opts), d.defaultRootColor)
}

// DrawRecorded places a list from Record, with the same opts, into b like Draw
// does.
func (d *Doc) DrawRecorded(b *gfx.Builder, dst gfx.Rect, list *gfx.DisplayList, opts Options) {
	if list != nil {
		d.place(b, dst, opts, func(*drawer, *node) { b.AppendList(list, nil) })
	}
}
