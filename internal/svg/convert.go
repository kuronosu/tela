package svg

import (
	"strings"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/text"
)

// Normalization: the source elements become an immutable render tree of
// nodes (groups and shapes) in which everything static is resolved once:
// styles, geometry, use instances, gradients for each shape's bounding
// box, clip paths and masks. What can change between draws (currentColor
// and the root overrides of Options) is kept as the root-dependency bits
// of style (fromRoot*) and resolved by the drawer.

type nodeKind uint8

const (
	kindGroup nodeKind = iota
	kindShape
	kindGlyphs // laid out text (textnode.go)
	kindImage  // an image element (image.go)
)

// node is a group or a shape of the render tree.
type node struct {
	kind nodeKind
	// t maps the node's local space to its parent's (hasT).
	t    gfx.Affine
	hasT bool
	// clipRect is a viewport clip in the local space (nested svg, symbol,
	// mask region).
	clipRect     gfx.Rect
	hasClipRect  bool
	opacity      float32
	clip         *clipRes
	mask         *maskRes
	filters      []*gfx.FilterGraph // filter property, in the local space
	children     []node             // groups
	sh           *shape             // shapes
	gl           *glyphNode         // glyphs
	img          *imageNode         // images
	deps         uint8              // root dependencies of the subtree (fromRoot* bits)
	box          gfx.Rect           // groups: bboxOf, once effects has set it (boxed)
	boxed        bool
	hasBox       bool
	layers       int32         // the layers nested in it, its own included (budget.go)
	filterLayers int           // those of its filters' feImage content
	ctxRoot      bool          // its content space is a context element's user space (context.go)
	blend        gfx.BlendMode // mix-blend-mode
	isolate      bool          // isolation: isolate
}

// shape is a filled and stroked path.
type shape struct {
	path         gfx.Path
	strokePath   *gfx.Path // the path to stroke when it differs (strokeLinear)
	bbox         gfx.Rect  // fill bounding box, in the shape's local space
	fill, stroke paintRes
	rule         gfx.FillRule
	stroke0      gfx.StrokeStyle // Width resolved; may be 0
	markers      *node           // the instances of its markers (marker.go)
	order        [3]uint8        // paint-order
	hidden       bool            // visibility: hidden
	fromRoot     uint8           // root-dependency bits of the style
	color        gfx.Color       // computed color, unless fromRootColor
}

// paintRes is a fill or stroke paint resolved for a shape.
type paintRes struct {
	kind  paintKind // paintURL: grad holds the gradient, or pat the pattern
	color gfx.Color // paintColor
	alpha float32   // fill-opacity or stroke-opacity
	grad  *gradRes
	pat   *patRes
	inCtx bool // grad or pat is in the context element's space (context.go)
}

// conv holds the state of one normalization.
type conv struct {
	ids              map[string]*element
	points           int
	err              error
	active           map[*element]bool // elements being instantiated or resolved (cycles)
	cycles           map[cutKey]uint8  // references that close filter cycles (filter.go)
	useDepth         int
	defaultRootColor gfx.Color
	rootVP           viewport
	rootRect         gfx.Rect // the root's viewBox, or its size
	atRoot           bool     // the next effects are the root's

	// Text (text.go): fonts lays it out (nil: text is not drawn); the
	// document has some; the use instances being converted, for the
	// ancestry of text content; the characters and glyphs so far.
	fonts     *text.Collection
	hasText   bool
	inst      []instFrame
	textChars int
	glyphs    int

	// ld loads the document's images (image.go).
	ld *loader
	// The budget (budget.go): what the tree takes to draw so far, and the
	// work of the conversion, shared with the documents it nests. m maps
	// the current user space to the document's, whose area is page.
	spent cost
	work  *int
	m     gfx.Affine
	page  float64
	// tilePages is the size in pages of the pattern tile being converted,
	// at most maxTilePages.
	tilePages float64
	// fontsGen is Options.FontsGen.
	fontsGen uint64
	// filterLayers is the deepest nesting of layers in the feImage content
	// of the filters being resolved.
	filterLayers int
	// pats are the patterns resolved so far (pattern.go).
	pats map[patKey]*patRes
	// cuts are the references that close cycles (refs.go); inst[instBase:]
	// are the use instances inside the content of the resource being
	// converted, which key them.
	cuts     *cutSet
	instBase int
	// useActive are the use targets being instantiated; a resource's
	// content starts a new set (resourceContent).
	useActive map[*element]bool
	// ctx is the context element of the content being converted
	// (context.go), and ctxReads how many paints depended on it.
	ctx      *ctxPaints
	ctxReads int
}

// instFrame is a use instance being converted: its content inherits from
// the use element.
type instFrame struct{ target, use *element }

// ancestry returns e and its ancestors in the tree being converted: in a
// use instance, the parent of the referenced element is the use element.
func (c *conv) ancestry(e *element) ancestry {
	a := ancestryIn(e, c.inst)
	c.chargeAncestry(a)
	return a
}

// chargeAncestry charges a walk of a that reads its text properties.
func (c *conv) chargeAncestry(a ancestry) {
	for _, e := range a {
		c.addWork(8 + byteWork*declsOf(e).textSize)
	}
}

func ancestryIn(e *element, inst []instFrame) ancestry {
	var out ancestry
	k := len(inst) - 1
	for a := e; a != nil && len(out) <= maxDepth+maxRefChain*maxDepth; {
		out = append(out, a)
		if k >= 0 && a == inst[k].target {
			a = inst[k].use
			k--
			continue
		}
		a = a.parent
	}
	return out
}

// cutOf returns the cut references of e as it is being converted: in a
// use instance, those of its copy there (refs.go).
func (c *conv) cutOf(e *element) uint8 {
	if c.cuts == nil || len(c.cuts.m) == 0 {
		return 0
	}
	return c.cuts.m[cutKey{c.cuts.chainOf(e, c.inst[c.instBase:], false), e}]
}

// resourceContent runs f, which converts the content of a resource (or
// the resource itself), with the use instances around it out of the
// chains that key the cuts: a resource's content is not copied by the
// uses that draw it (refs.go). Its own use instances are copies of their
// own (usvg copies them): a target being instantiated around the resource
// may be used again inside it, so they start a new set of active targets;
// refCycles cut the cycles, and the resource stays active.
func (c *conv) resourceContent(f func()) {
	saved, savedUse := c.instBase, c.useActive
	c.instBase, c.useActive = len(c.inst), nil
	f()
	c.instBase, c.useActive = saved, savedUse
}

// instUse returns the use element of the innermost instance of inst that
// e belongs to, or nil.
func instUse(e *element, inst []instFrame) *element {
	if len(inst) == 0 {
		return nil
	}
	top := inst[len(inst)-1]
	for a := e; a != nil; a = a.parent {
		if a == top.target {
			return top.use
		}
	}
	return nil
}

func (c *conv) count() bool {
	if c.spent.nodes++; c.spent.nodes > maxNodes {
		c.err = ErrTooComplex
	}
	return c.err == nil
}

// countPoints charges the points of a path to the document's budget.
func (c *conv) countPoints(p gfx.Path) bool {
	if c.points += len(p.Points()); c.points > maxPoints {
		c.err = ErrTooComplex
	}
	return c.err == nil
}

// styleOf returns the computed style of e at its place in the source tree
// (the context of gradient stops, clip paths and masks).
func (c *conv) styleOf(e *element) *style {
	if e.styled != nil {
		return e.styled
	}
	var s style
	if e.parent == nil {
		init := initialStyle()
		s = cascade(declsOf(e), &init, true)
	} else {
		s = cascade(declsOf(e), c.styleOf(e.parent), false)
	}
	e.styled = &s
	return &s
}

// lookup returns the element with the given id, and charges its attributes:
// each reference to it reads them again.
func (c *conv) lookup(id string) *element {
	e := c.ids[id]
	if e != nil {
		c.addWork(e.size)
	}
	return e
}

// children converts the rendered children of e.
func (c *conv) children(e *element, st *style, vp viewport) []node {
	var out []node
	for _, ch := range e.children {
		if c.err != nil {
			return nil
		}
		if n, ok := c.convert(ch, st, vp); ok {
			out = append(out, n)
		}
	}
	return out
}

// convert converts a rendered element (a container, a shape or use) with
// parent style parent. ok is false when it renders nothing.
func (c *conv) convert(e *element, parent *style, vp viewport) (node, bool) {
	// Charged before anything is drawn: a use of nothing costs as well.
	if c.err != nil || !c.addWork(elemWork+e.size) {
		return node{}, false
	}
	st := cascade(declsOf(e), parent, false)
	if st.displayNone || !conditionsPass(e) {
		// Conditional processing attributes hide any element but the
		// root (usvg; Chromium ignores them on the root).
		return node{}, false
	}
	if cut := c.cutOf(e); cut != 0 {
		// A reference that closes a cycle (refs.go).
		st.hasClipPath = st.hasClipPath && cut&cutClipPath == 0
		st.hasMask = st.hasMask && cut&cutMask == 0
	}
	if c.cycles[cutKey{e: e}]&cycleFilter != 0 {
		st.filter = nil
	}
	savedM := c.m
	defer func() { c.m = savedM }()
	if e.tag != "svg" { // viewportNode does it
		if t, ok := ownTransform(e, declsOf(e)); ok {
			c.m = c.m.Mul(t.t)
			c.addWork(16 * len(t.fns))
		}
	}
	var n node
	switch e.tag {
	case "g", "a":
		n = node{kind: kindGroup, children: c.children(e, &st, vp)}
		if len(n.children) == 0 && st.filter == nil {
			return node{}, false
		}
	case "switch":
		ch := c.switchChild(e)
		if ch == nil {
			return node{}, false
		}
		k, ok := c.convert(ch, &st, vp)
		if !ok {
			return node{}, false
		}
		n = node{kind: kindGroup, children: []node{k}}
	case "svg":
		var ok bool
		if n, ok = c.viewportNode(e, e, &st, vp, nil); !ok {
			return node{}, false
		}
	case "use":
		var ok bool
		if n, ok = c.use(e, &st, vp); !ok {
			return node{}, false
		}
	case "path", "rect", "circle", "ellipse", "line", "polyline", "polygon":
		var ok bool
		if n, ok = c.shapeNode(e, &st, vp); !ok {
			return node{}, false
		}
	case "text":
		var ok bool
		if n, ok = c.textNode(e, &st, vp); !ok {
			return node{}, false
		}
	case "image":
		var ok bool
		if n, ok = c.imageNode(e, &st, vp); !ok {
			return node{}, false
		}
	default:
		return node{}, false
	}
	if e.tag != "svg" && e.tag != "use" {
		if t, ok := elemTransform(e, vp, st.fonts(), func() (gfx.Rect, bool) { return bboxOf(&n) }); ok {
			n.t, n.hasT = t, true
		}
	}
	if !c.count() {
		return node{}, false
	}
	d := declsOf(e)
	n.blend, n.isolate = d.blend, d.isolate
	return c.effects(n, &st, vp)
}

// switchChild returns the child of a switch element that is rendered: its
// first direct child element whose conditional processing attributes
// pass (usvg's rules: requiredExtensions always fails, requiredFeatures
// passes only with SVG 1.1 feature strings of static SVG, and
// systemLanguage matches English: "en" or a tag that starts with
// "en-"). title, desc and metadata are not candidates. The chosen child
// may render nothing (an unsupported element): nothing is drawn then.
func (c *conv) switchChild(e *element) *element {
	for _, ch := range e.children {
		switch ch.tag {
		case "title", "desc", "metadata":
			continue
		}
		if c.addWork(ch.size); conditionsPass(ch) {
			return ch
		}
	}
	return nil
}

// svgFeatures are the SVG 1.1 feature strings usvg supports.
var svgFeatures = map[string]bool{}

func init() {
	for _, f := range []string{"SVGDOM-static", "SVG-static", "CoreAttribute", "Structure", "BasicStructure",
		"ContainerAttribute", "ConditionalProcessing", "Image", "Style", "Shape", "Text", "BasicText",
		"PaintAttribute", "BasicPaintAttribute", "OpacityAttribute", "GraphicsAttribute",
		"BasicGraphicsAttribute", "Marker", "Gradient", "Pattern", "Clip", "BasicClip", "Mask",
		"Filter", "BasicFilter", "XlinkAttribute"} {
		svgFeatures["http://www.w3.org/TR/SVG11/feature#"+f] = true
	}
}

// conditionsPass evaluates the conditional processing attributes of e
// (ported, with svgFeatures, from usvg 0.51.0's parser/switch.rs; Copyright
// 2018 the Resvg Authors, Apache-2.0 OR MIT).
func conditionsPass(e *element) bool {
	if _, ok := e.attr("requiredExtensions"); ok {
		return false
	}
	if v, ok := e.attr("requiredFeatures"); ok {
		for _, f := range strings.Split(v, " ") {
			if !svgFeatures[f] {
				return false
			}
		}
	}
	if v, ok := e.attr("systemLanguage"); ok {
		for _, lang := range strings.Split(v, ",") {
			lang = strings.TrimSpace(lang)
			if lang == "en" || strings.HasPrefix(lang, "en-") {
				return true
			}
		}
		return false
	}
	return true
}

// effects sets the opacity, clip path and mask of n from st. ok is false
// when the clip or the mask hides everything.
func (c *conv) effects(n node, st *style, vp viewport) (node, bool) {
	root := c.atRoot
	c.atRoot = false
	n.opacity = st.opacity
	bbox, hasBBox := bboxOf(&n)
	n.box, n.hasBox, n.boxed = bbox, hasBBox, true
	if st.hasClipPath || st.hasMask || st.filter != nil {
		if st.filter != nil {
			saved := c.filterLayers
			c.filterLayers = 0
			fs, show := c.filtersFor(st.filter, st, bbox, hasBBox, vp)
			n.filterLayers, c.filterLayers = c.filterLayers, saved
			if !show {
				return node{}, false
			}
			n.filters = fs
		}
		if st.hasClipPath {
			clip, show := c.clipFor(st.clipPath, bbox, hasBBox)
			if !show {
				return node{}, false
			}
			n.clip = clip
		}
		if st.hasMask {
			m, show := c.masksFor(st, &n, root, bbox, hasBBox, vp)
			if !show {
				return node{}, false
			}
			n.mask = m
		}
	}
	n.deps = depsOf(&n)
	// On a line of its own: it writes n.layers, and Go does not say whether
	// a return copies n before or after a call beside it.
	ok := c.chargeLayer(&n, bbox)
	return n, ok
}

// depsOf returns the root dependencies of n's subtree.
func depsOf(n *node) uint8 {
	var d uint8
	if n.kind == kindShape {
		sh := n.sh
		d = paintDeps(sh.fromRoot, &sh.fill, &sh.stroke)
		if sh.markers != nil {
			d |= sh.markers.deps
		}
	}
	if n.kind == kindGlyphs {
		d = n.gl.deps
	}
	for i := range n.children {
		d |= n.children[i].deps
	}
	if n.mask != nil {
		d |= n.mask.deps
	}
	return d
}

func usesColor(p *paintRes) bool { return p.kind == paintCurrent }

// paintDeps returns the root dependencies of a fill and a stroke whose
// style has the root-dependency bits fromRoot.
func paintDeps(fromRoot uint8, fill, stroke *paintRes) uint8 {
	d := fromRoot & (fromRootFill | fromRootStroke | fromRootStrokeWidth)
	if fromRoot&fromRootColor != 0 && (usesColor(fill) || usesColor(stroke)) {
		d |= fromRootColor
	}
	if (fill.grad != nil && fill.grad.tmpl != nil) || (stroke.grad != nil && stroke.grad.tmpl != nil) {
		d |= fromRootColor
	}
	if fill.pat != nil {
		d |= fill.pat.deps
	}
	if stroke.pat != nil {
		d |= stroke.pat.deps
	}
	return d
}

// viewportNode converts a nested svg element, or the symbol (or svg)
// referenced by a use element (src is then the use, e the target): a
// viewport at x, y of size width x height, clipped unless overflow is
// visible, whose content is mapped from the viewBox.
func (c *conv) viewportNode(src, e *element, st *style, vp viewport, use *element) (node, bool) {
	x := c.lengthAttr(src, "x", axisX, vp, st, 0)
	y := c.lengthAttr(src, "y", axisY, vp, st, 0)
	w := c.lengthAttrPct(src, "width", axisX, vp, st)
	h := c.lengthAttrPct(src, "height", axisY, vp, st)
	if e.tag == "symbol" {
		// The symbol's x and y place it in the use's space (its x and y
		// belong to the use node); its width and height apply where the
		// use sets none (usvg).
		x = c.lengthAttr(e, "x", axisX, vp, st, 0)
		y = c.lengthAttr(e, "y", axisY, vp, st, 0)
		if _, ok := src.attr("width"); !ok {
			w = c.lengthAttrPct(e, "width", axisX, vp, st)
		}
		if _, ok := src.attr("height"); !ok {
			h = c.lengthAttrPct(e, "height", axisY, vp, st)
		}
	}
	if use != nil && e.tag == "svg" {
		// The use's width and height override the svg's.
		if _, ok := use.attr("width"); ok {
			w = c.lengthAttrPct(use, "width", axisX, vp, st)
		}
		if _, ok := use.attr("height"); ok {
			h = c.lengthAttrPct(use, "height", axisY, vp, st)
		}
	}
	if !(w > 0 && h > 0) {
		return node{}, false
	}
	inner := viewport{w, h}
	content := node{kind: kindGroup, opacity: 1}
	if v, ok := e.attr("viewBox"); ok {
		if vb, ok := parseViewBox(v); ok {
			if vb.Empty() {
				return node{}, false // a zero-size viewBox disables rendering
			}
			content.t, content.hasT = viewBoxTransform(vb, gfx.Rect{X1: w, Y1: h}, aspectOf(e)), true
			inner = viewport{vb.Width(), vb.Height()}
		}
	}
	savedM := c.m
	if e.tag == "svg" {
		if t, ok := ownTransform(e, declsOf(e)); ok {
			c.m = c.m.Mul(t.t)
		}
	}
	if content.hasT {
		c.m = c.m.Mul(content.t)
	}
	content.children = c.children(e, st, inner)
	c.m = savedM
	if len(content.children) == 0 || !c.count() {
		return node{}, false
	}
	content.deps = depsOf(&content)
	n := node{kind: kindGroup, children: []node{content}}
	if x != 0 || y != 0 {
		n.t, n.hasT = gfx.Translate(x, y), true
	}
	if e.tag == "svg" {
		// A nested svg's transform (SVG 2) maps its viewport.
		if t, ok := elemTransform(e, vp, st.fonts(), nil); ok {
			n.t, n.hasT = t.Mul(gfx.Translate(x, y)), true
		}
	}
	if !st.overflowVisible {
		n.clipRect, n.hasClipRect = gfx.Rect{X1: w, Y1: h}, true
	}
	return n, true
}

// use converts a use element: an instance of the referenced element in
// the use's context, translated by x, y. References to missing elements,
// to an ancestor, or cycles render nothing (as in browsers).
func (c *conv) use(e *element, st *style, vp viewport) (node, bool) {
	href, _ := e.href()
	id, ok := parseIRI(href)
	if !ok {
		return node{}, false
	}
	target := c.lookup(id)
	if target == nil || c.useActive[target] || c.useDepth >= maxRefChain {
		return node{}, false
	}
	for a := e; a != nil; a = a.parent {
		if a == target {
			return node{}, false
		}
	}
	if c.useActive == nil {
		c.useActive = map[*element]bool{}
	}
	c.useActive[target] = true
	c.useDepth++
	c.inst = append(c.inst, instFrame{target, e})
	defer func() {
		delete(c.useActive, target)
		c.useDepth--
		c.inst = c.inst[:len(c.inst)-1]
	}()
	// The use is the context element of its instance (context.go).
	savedCtx := c.ctx
	ctx := &ctxPaints{fill: c.ctxDecl(st.fill, st.color, false), stroke: c.ctxDecl(st.stroke, st.color, false), pending: true}
	c.ctx = ctx
	defer func() { c.ctx = savedCtx }()
	inst, ok := c.useInstance(e, target, st, vp)
	if !ok {
		return node{}, false
	}
	if ctx.wantBBox {
		// A context paint needs the instance's box: convert it again.
		ctx.bbox, ctx.hasBBox = bboxOf(&node{kind: kindGroup, children: []node{inst}})
		ctx.pending = false
		if inst, ok = c.useInstance(e, target, st, vp); !ok {
			return node{}, false
		}
	}
	n := node{kind: kindGroup, children: []node{inst}, ctxRoot: true}
	x := c.lengthAttr(e, "x", axisX, vp, st, 0)
	y := c.lengthAttr(e, "y", axisY, vp, st, 0)
	t, _ := elemTransform(e, vp, st.fonts(), func() (gfx.Rect, bool) {
		b, ok := bboxOf(&n)
		return b.Translate(x, y), ok
	})
	if x != 0 || y != 0 {
		t = t.Mul(gfx.Translate(x, y))
	}
	if t != gfx.Identity {
		n.t, n.hasT = t, true
	}
	return n, true
}

// useInstance converts the element target that the use element e
// instantiates.
func (c *conv) useInstance(e, target *element, st *style, vp viewport) (node, bool) {
	var inst node
	var ok bool
	switch target.tag {
	case "symbol", "svg":
		tst := cascade(declsOf(target), st, false)
		if tst.displayNone {
			return node{}, false
		}
		src := target
		if target.tag == "symbol" {
			src = e
		}
		inst, ok = c.viewportNode(src, target, &tst, vp, e)
		if !ok {
			return node{}, false
		}
		if inst, ok = c.effects(inst, &tst, vp); !ok {
			return node{}, false
		}
	default:
		inst, ok = c.convert(target, st, vp)
		if !ok {
			return node{}, false
		}
	}
	return inst, true
}

// lengthAttr resolves a length attribute, or returns def when it is
// missing or invalid.
func (c *conv) lengthAttr(e *element, name string, ax axis, vp viewport, st *style, def float32) float32 {
	if v, ok := optLength(e, name, ax, vp, st); ok {
		return v
	}
	return def
}

// optLength resolves an optional length attribute: ok is false when it is
// missing or invalid (auto).
func optLength(e *element, name string, ax axis, vp viewport, st *style) (float32, bool) {
	l, ok := attrLength(e, name)
	if !ok {
		return 0, false
	}
	return l.resolve(ax, vp, st.fonts()), true
}

// attrLength parses a length attribute, or returns the geometry property
// that CSS sets in its place.
func attrLength(e *element, name string) (length, bool) {
	if g, p := cssGeom(e, name); g != nil {
		return g.l[p], g.auto&(1<<p) == 0
	}
	v, ok := e.attr(name)
	if !ok {
		return length{}, false
	}
	return parseLength(v)
}

// lengthAttrPct is lengthAttr with 100% as the default (width and height
// of viewports).
func (c *conv) lengthAttrPct(e *element, name string, ax axis, vp viewport, st *style) float32 {
	def := vp.w
	if ax == axisY {
		def = vp.h
	}
	return c.lengthAttr(e, name, ax, vp, st, def)
}

// shapeNode converts a basic shape or a path.
func (c *conv) shapeNode(e *element, st *style, vp viewport) (node, bool) {
	path, ok := c.geometry(e, st, vp)
	if !ok || path.IsEmpty() || !path.IsFinite() || !c.countPoints(path) {
		return node{}, false
	}
	sh := &shape{
		path:     path,
		bbox:     path.Bounds(),
		rule:     st.fillRule,
		hidden:   st.hidden,
		fromRoot: st.fromRoot,
		color:    st.color,
	}
	cut := c.cutOf(e)
	if cut&cutFill == 0 {
		sh.fill = c.paint(&st.fill, st.fillOpacity, sh.bbox, &sh.path, vp)
	}
	if cut&cutStroke == 0 {
		sh.stroke = c.paint(&st.stroke, st.strokeOpacity, sh.bbox, &sh.path, vp)
	}
	sh.stroke0 = strokeStyle(st, vp)
	if v, ok := e.attr("pathLength"); ok && len(sh.stroke0.Dashes) > 0 && c.addWork(measureWork*len(path.Points())) {
		// The author's length of the path scales the dashes (SVG 2); zero
		// draws the stroke without dashes, as Chromium does.
		if n, ok := parseNumber(v); ok && n >= 0 {
			if n == 0 {
				sh.stroke0.Dashes, sh.stroke0.DashOffset = nil, 0
			} else if l := pathLength(path); l > 0 {
				k := float64(l) / n
				ds := make([]float32, len(sh.stroke0.Dashes))
				for i, d := range sh.stroke0.Dashes {
					ds[i] = float32(float64(d) * k)
				}
				sh.stroke0.Dashes = ds
				sh.stroke0.DashOffset = float32(float64(sh.stroke0.DashOffset) * k)
			}
		}
	}
	if sp, ok := strokeLinear(path); ok {
		sh.strokePath = &sp
	}
	if !sh.hidden && !c.chargePath(path, &sh.fill, &sh.stroke, sh.stroke0) {
		return node{}, false
	}
	anc := c.ancestry(e)
	sh.order = anc.paintOrder()
	sh.markers = c.shapeMarkers(e, anc, st, sh, vp, cut)
	return node{kind: kindShape, sh: sh}, true
}

// geometry returns the path of a shape element in user units.
func (c *conv) geometry(e *element, st *style, vp viewport) (gfx.Path, bool) {
	l := func(name string, ax axis) float32 { return c.lengthAttr(e, name, ax, vp, st, 0) }
	switch e.tag {
	case "path", "polyline", "polygon":
		// Parsed once per element: use instances share the path.
		if e.path == nil {
			var p gfx.Path
			if e.tag == "path" {
				d := pathData(e)
				if !c.addWork(byteWork * len(d)) { // a rule may give it to every element
					return gfx.Path{}, false
				}
				p = parsePathData(d)
			} else {
				pts, _ := e.attr("points")
				p = pointsPath(pts, e.tag == "polygon")
			}
			e.path = &p
		}
		return *e.path, true
	case "rect":
		r, rx, ry, ok := c.rectGeometry(e, st, vp)
		if !ok {
			return gfx.Path{}, false
		}
		return rectPath(r.X0, r.Y0, r.Width(), r.Height(), rx, ry), true
	case "circle":
		r := l("r", axisDiag)
		if !(r > 0) {
			return gfx.Path{}, false
		}
		return ellipsePath(l("cx", axisX), l("cy", axisY), r, r), true
	case "ellipse":
		rx, okx := autoLength(e, "rx", axisX, vp, st)
		ry, oky := autoLength(e, "ry", axisY, vp, st)
		switch {
		case !okx && !oky:
			return gfx.Path{}, false
		case !okx:
			rx = ry
		case !oky:
			ry = rx
		}
		if !(rx > 0 && ry > 0) {
			return gfx.Path{}, false
		}
		return ellipsePath(l("cx", axisX), l("cy", axisY), rx, ry), true
	case "line":
		var p gfx.Path
		p.MoveTo(gfx.Pt(l("x1", axisX), l("y1", axisY)))
		p.LineTo(gfx.Pt(l("x2", axisX), l("y2", axisY)))
		return p, true
	}
	return gfx.Path{}, false
}

// rectGeometry resolves the rectangle and the corner radii of a rect
// element (clamped to half the size); ok is false when it has no area.
func (c *conv) rectGeometry(e *element, st *style, vp viewport) (r gfx.Rect, rx, ry float32, ok bool) {
	l := func(name string, ax axis) float32 { return c.lengthAttr(e, name, ax, vp, st, 0) }
	w, h := l("width", axisX), l("height", axisY)
	if !(w > 0 && h > 0) {
		return gfx.Rect{}, 0, 0, false
	}
	rx, okx := autoLength(e, "rx", axisX, vp, st)
	ry, oky := autoLength(e, "ry", axisY, vp, st)
	switch {
	case !okx && !oky:
		rx, ry = 0, 0
	case !okx:
		rx = ry
	case !oky:
		ry = rx
	}
	return gfx.RectXYWH(l("x", axisX), l("y", axisY), w, h), min(rx, w/2), min(ry, h/2), true
}

// autoLength resolves rx or ry: ok is false for auto (missing, invalid or
// negative).
func autoLength(e *element, name string, ax axis, vp viewport, st *style) (float32, bool) {
	l, ok := attrLength(e, name)
	if !ok || l.negative() {
		return 0, false
	}
	return l.clampLow(ax, vp, st.fonts()), true
}

// strokeStyle resolves the stroke properties of st.
func strokeStyle(st *style, vp viewport) gfx.StrokeStyle {
	s := gfx.StrokeStyle{
		Width:      st.strokeWidth.clampLow(axisDiag, vp, st.fonts()),
		MiterLimit: st.miterlimit,
		Join:       st.linejoin,
		Cap:        st.linecap,
	}
	if len(st.dashes) > 0 {
		ds := make([]float32, len(st.dashes))
		var sum float32
		for i, l := range st.dashes {
			ds[i] = l.clampLow(axisDiag, vp, st.fonts())
			sum += ds[i]
		}
		if sum > 0 {
			s.Dashes = ds
			s.DashOffset = st.dashOffset.resolve(axisDiag, vp, st.fonts())
		}
	}
	return s
}

// paint resolves a declared paint for a shape of bounding box bbox and
// path (nil for text, whose gradients are never drawn inside their space).
func (c *conv) paint(pd *paintDecl, alpha float32, bbox gfx.Rect, path *gfx.Path, vp viewport) paintRes {
	switch pd.kind {
	case paintNone:
		return paintRes{kind: paintNone, alpha: alpha}
	case paintColor:
		return paintRes{kind: paintColor, color: pd.color, alpha: alpha}
	case paintCurrent:
		return paintRes{kind: paintCurrent, alpha: alpha}
	case paintContextFill, paintContextStroke:
		return c.contextPaint(pd.kind, alpha, vp)
	case paintURL:
		if g := c.lookup(pd.id); g != nil && (g.tag == "linearGradient" || g.tag == "radialGradient") {
			if r, ok := c.gradient(g, bbox, path, alpha, vp); ok {
				return r
			}
		} else if g != nil && g.tag == "pattern" {
			if r, ok := c.pattern(g, bbox, alpha, vp); ok {
				return r
			}
		}
		if pd.hasFB {
			return paintRes{kind: pd.fallback, color: pd.fbColor, alpha: alpha}
		}
	}
	// none keeps its opacity: a root override may replace it.
	return paintRes{kind: paintNone, alpha: alpha}
}

// bboxOf returns the fill bounding box of n in its local space (before
// n.t). ok is false when n has no geometry. A child's box is mapped by
// its transform as a rectangle, level by level, as Chromium and usvg
// compute the bounding box of a group (a rotated child grows it).
func bboxOf(n *node) (gfx.Rect, bool) {
	if n.boxed {
		return n.box, n.hasBox
	}
	switch n.kind {
	case kindShape:
		return n.sh.bbox, true
	case kindImage:
		return n.img.bbox, true
	case kindGlyphs:
		return n.gl.bbox, n.gl.hasBBox
	}
	var r gfx.Rect
	ok := false
	for i := range n.children {
		ch := &n.children[i]
		cr, cok := bboxOf(ch)
		if !cok {
			continue
		}
		if ch.hasT {
			cr = ch.t.TransformRect(cr)
		}
		if !ok {
			r, ok = cr, true
			continue
		}
		r = gfx.Rect{X0: min(r.X0, cr.X0), Y0: min(r.Y0, cr.Y0), X1: max(r.X1, cr.X1), Y1: max(r.Y1, cr.Y1)}
	}
	return r, ok
}
