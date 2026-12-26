package svg

import (
	"math"
	"sync"

	"github.com/kuronosu/tela/internal/gfx"
)

// Clip paths and masks (CSS Masking 1, as Chromium renders SVG).
//
// A clipPath is the union of its children's geometry (fill area under
// clip-rule; strokes, paints and opacity do not count), each in its own
// transform, mapped by the clipPath's transform and, for
// clipPathUnits="objectBoundingBox", by the bounding box of the clipped
// element. Like Blink, a clip path with one child becomes a path clip
// (PushClipPath); several children, or children with their own clip-path,
// become an alpha mask layer whose list fills each child in opaque white.
// A clip-path on the clipPath element intersects (parent).
//
// A mask is its content painted in the referencing element's user space
// (or its bounding box for maskContentUnits="objectBoundingBox"), clipped
// to the mask region (x, y, width, height in maskUnits, by default the
// bounding box grown by 10% on every side), used as luminance coverage,
// or alpha with mask-type: alpha (an ADR-074 mask layer).
//
// References to missing elements, or to elements of another kind, are
// ignored (the element is drawn without clip or mask), and so are
// references that would recurse. A clip path or mask that can show
// nothing (no children, an empty region, objectBoundingBox units on an
// element without width or height) hides the element.

// clipRes is a clip path resolved for one element.
type clipRes struct {
	isPath bool
	path   gfx.Path // isPath: in the element's local space
	rule   gfx.FillRule
	list   *gfx.DisplayList // otherwise: an alpha mask
	parent *clipRes         // the clipPath's own clip-path
}

// clipPiece is one child of a clipPath.
type clipPiece struct {
	path gfx.Path
	rule gfx.FillRule
	m    gfx.Affine
	clip *clipRes
}

// bboxTransform maps the unit square to b.
func bboxTransform(b gfx.Rect) gfx.Affine {
	return gfx.Affine{b.Width(), 0, 0, b.Height(), b.X0, b.Y0}
}

func validBBox(b gfx.Rect, ok bool) bool { return ok && b.Width() > 0 && b.Height() > 0 }

// clipFor resolves clip-path: url(#id) for an element with bounding box
// bbox. show is false when the element must not be drawn.
func (c *conv) clipFor(id string, bbox gfx.Rect, hasBBox bool) (res *clipRes, show bool) {
	e := c.lookup(id)
	if e == nil || e.tag != "clipPath" || c.active[e] {
		return nil, true
	}
	c.active[e] = true
	defer delete(c.active, e)
	st := c.styleOf(e)
	m, _ := elemTransform(e, c.rootVP, st.fonts(), nil)
	if v, _ := e.attr("clipPathUnits"); v == "objectBoundingBox" {
		if !validBBox(bbox, hasBBox) {
			return nil, false
		}
		m = m.Mul(bboxTransform(bbox))
	}
	var pieces []clipPiece
	for _, ch := range e.children {
		if !c.addWork(elemWork + ch.size) {
			return nil, false
		}
		cst := c.styleOf(ch)
		if cst.displayNone || cst.hidden || !conditionsPass(ch) {
			continue
		}
		var path gfx.Path
		offset, usedT := gfx.Identity, gfx.Identity // of a use and its shape
		rule := cst.clipRule
		switch ch.tag {
		case "path", "rect", "circle", "ellipse", "line", "polyline", "polygon":
			path, _ = c.geometry(ch, cst, c.rootVP)
		case "text":
			path, rule = c.textOutline(ch, cst), gfx.NonZero
		case "use":
			// A use in a clipPath may reference a shape directly.
			href, _ := ch.href()
			tid, ok := parseIRI(href)
			target := c.lookup(tid)
			if !ok || target == nil || !isShapeTag(target.tag) {
				continue
			}
			tst := cascade(declsOf(target), cst, false)
			if tst.displayNone || tst.hidden {
				continue
			}
			x := c.lengthAttr(ch, "x", axisX, c.rootVP, cst, 0)
			y := c.lengthAttr(ch, "y", axisY, c.rootVP, cst, 0)
			offset = gfx.Translate(x, y)
			path, _ = c.geometry(target, &tst, c.rootVP)
			usedT, _ = elemTransform(target, c.rootVP, tst.fonts(), func() (gfx.Rect, bool) { return path.Bounds(), true })
			rule = tst.clipRule
		default:
			continue
		}
		if path.IsEmpty() || !path.IsFinite() {
			continue
		}
		if !c.countPoints(path) || !c.count() {
			return nil, false
		}
		t, _ := elemTransform(ch, c.rootVP, cst.fonts(), func() (gfx.Rect, bool) {
			return offset.Mul(usedT).TransformRect(path.Bounds()), true
		})
		t = t.Mul(offset).Mul(usedT)
		white := paintRes{kind: paintColor}
		c.under(m.Mul(t), func() { c.chargePath(path, &white, &paintRes{}, gfx.StrokeStyle{}) })
		p := clipPiece{path: path, rule: rule, m: m.Mul(t)}
		if cst.hasClipPath {
			cl, show := c.clipFor(cst.clipPath, path.Bounds(), true)
			if !show {
				continue
			}
			p.clip = cl
		}
		pieces = append(pieces, p)
	}
	if len(pieces) == 0 {
		return nil, false
	}
	res = &clipRes{}
	if st.hasClipPath {
		parent, show := c.clipFor(st.clipPath, bbox, hasBBox)
		if !show {
			return nil, false
		}
		res.parent = parent
	}
	if len(pieces) == 1 && pieces[0].clip == nil {
		p := pieces[0]
		res.isPath, res.path, res.rule = true, p.path, p.rule
		if p.m != gfx.Identity {
			res.path = p.path.Transform(p.m)
		}
		return res, true
	}
	b := gfx.NewBuilder()
	for _, p := range pieces {
		hasT := p.m != gfx.Identity
		if hasT {
			b.PushTransform(p.m)
		}
		pushClip(b, p.clip)
		b.FillPath(p.path, p.rule, gfx.White)
		popClip(b, p.clip)
		if hasT {
			b.PopTransform()
		}
	}
	res.list = b.Finish()
	if res.list.Len() == 0 {
		return nil, false
	}
	return res, true
}

// pushClip pushes the clip chain of cl (parents first).
func pushClip(b *gfx.Builder, cl *clipRes) {
	if cl == nil {
		return
	}
	pushClip(b, cl.parent)
	if cl.isPath {
		b.PushClipPath(cl.path, cl.rule)
	} else {
		b.PushMaskLayer(gfx.Mask{List: cl.list, Mode: gfx.MaskAlpha}, 1, gfx.SrcOver)
	}
}

// popClip closes what pushClip opened.
func popClip(b *gfx.Builder, cl *clipRes) {
	if cl == nil {
		return
	}
	if cl.isPath {
		b.PopClip()
	} else {
		b.PopLayer()
	}
	popClip(b, cl.parent)
}

// maskRes is a mask resolved for one element.
type maskRes struct {
	content node             // the region clip and content transform around the children
	list    *gfx.DisplayList // content recorded with the default Options
	mode    gfx.MaskMode
	deps    uint8    // root dependencies of the content
	outer   *maskRes // the mask element's own mask, which masks the element too (resvg)
	css     *cssMask // layers instead of content; without a list for the root
}

// maskFor resolves mask: url(#id) for an element with bounding box bbox.
// show is false when the element must not be drawn.
func (c *conv) maskFor(id string, bbox gfx.Rect, hasBBox bool, vp viewport) (res *maskRes, show bool) {
	e := c.lookup(id)
	if e == nil || e.tag != "mask" || c.active[e] {
		return nil, true
	}
	c.active[e] = true
	defer delete(c.active, e)
	st := c.styleOf(e)
	region := func(name string, ax axis, def float32) float32 {
		v, ok := e.attr(name)
		l, valid := parseLength(v)
		if !ok || !valid {
			l = length{v: def, u: uPercent}
		}
		return l.resolve(ax, vp, st.fonts())
	}
	var r gfx.Rect
	if v, _ := e.attr("maskUnits"); v == "userSpaceOnUse" {
		x, y := region("x", axisX, -10), region("y", axisY, -10)
		r = gfx.RectXYWH(x, y, region("width", axisX, 120), region("height", axisY, 120))
	} else {
		if !validBBox(bbox, hasBBox) {
			return nil, false
		}
		frac := func(name string, def float32) float32 {
			v, ok := e.attr(name)
			l, valid := parseLength(v)
			if !ok || !valid {
				return def / 100
			}
			return l.fraction(st.fonts())
		}
		x, y, w, h := frac("x", -10), frac("y", -10), frac("width", 120), frac("height", 120)
		r = gfx.RectXYWH(bbox.X0+float32(x*bbox.Width()), bbox.Y0+float32(y*bbox.Height()),
			float32(w*bbox.Width()), float32(h*bbox.Height()))
	}
	if r.Empty() {
		return nil, false
	}
	inner := node{kind: kindGroup, opacity: 1}
	if v, _ := e.attr("maskContentUnits"); v == "objectBoundingBox" {
		if !validBBox(bbox, hasBBox) {
			return nil, false
		}
		inner.t, inner.hasT = bboxTransform(bbox), true
	}
	it := gfx.Identity
	if inner.hasT {
		it = inner.t
	}
	c.under(it, func() {
		c.resourceContent(func() { inner.children = c.children(e, st, vp) })
	})
	if len(inner.children) == 0 {
		return nil, false
	}
	inner.deps = depsOf(&inner)
	c.chargeLayer(&inner, gfx.Rect{})
	res = &maskRes{
		content: node{kind: kindGroup, clipRect: r, hasClipRect: true, opacity: 1, children: []node{inner}, deps: inner.deps},
		mode:    gfx.MaskLuminance,
		deps:    inner.deps,
	}
	if st.maskTypeAlpha {
		res.mode = gfx.MaskAlpha
	} else if st.ciLinear {
		// color-interpolation: linearRGB on a luminance mask: the content's
		// colors are taken to linearRGB before their luminance (resvg).
		res.content = node{kind: kindGroup, opacity: 1, filters: []*gfx.FilterGraph{linearRGBGraph(r)}, children: []node{res.content}, deps: inner.deps}
	}
	res.content.layers = inner.layers
	if c.err != nil {
		return nil, false
	}
	res.list = record(&res.content, &Options{}, c.defaultRootColor, c.defaultRootColor)
	if res.list.Len() == 0 {
		return nil, false
	}
	cut := uint8(0)
	c.resourceContent(func() { cut = c.cutOf(e) })
	if st.hasMask && cut&cutMask == 0 {
		// A mask on the mask element masks the element as well (resvg
		// applies it to the masked content); one that cannot show
		// anything hides the element.
		outer, show := c.masksFor(st, nil, false, bbox, hasBBox, vp)
		if !show {
			return nil, false
		}
		res.outer = outer
		if outer != nil {
			res.deps |= outer.deps
		}
	}
	return res, true
}

// cssMask is a mask of layers of images (csslayers.go).
type cssMask struct {
	set    *layerSet
	layers []maskLayer // the lowest first
	root   bool        // of the root: its boxes are where the document is drawn
}

// maskLayer is a layer that masks. Unlike in Chromium, an operator applies
// everywhere, not only inside the clip of its layer: as the specification says
// and as the classes of an element do (core.composeMask).
type maskLayer struct {
	i            int
	op           gfx.BlendMode // with the layers below
	el           *maskRes      // a mask element; an empty one hides
	img          bool          // an image or a gradient
	luminance    bool          // img: its luminance is the coverage, not its alpha
	origin, clip gfx.Rect
}

// masksFor resolves the mask of st for the element drawn by n (nil for the
// mask of a mask) with bounding box bbox. show is false when the element must
// not be drawn.
//
// The layers without an image (none, a missing reference) change nothing,
// except that with nothing below an intersection is empty; and if there is none
// with an image in a list of several, the element is hidden (Chromium).
func (c *conv) masksFor(st *style, n *node, root bool, bbox gfx.Rect, hasBBox bool, vp viewport) (res *maskRes, show bool) {
	l := st.mask
	count := len(l[lImage])
	element := func(i int) (*maskRes, bool) {
		id, _ := l.maskID(i)
		m, show := c.maskFor(id, bbox, hasBBox, vp)
		if m != nil {
			switch l.at(lMode, i) {
			case "alpha":
				m.mode = gfx.MaskAlpha
			case "luminance":
				m.mode = gfx.MaskLuminance
			}
		}
		return m, show
	}
	if _, ok := l.maskID(0); ok && count == 1 {
		return element(0)
	}
	m := &cssMask{set: c.newLayerSet(l, st), root: root}
	res = &maskRes{css: m, mode: gfx.MaskAlpha, deps: m.set.deps}
	stroke := bbox
	if n != nil && !root {
		stroke, _ = c.strokeBox(n)
	}
	box := func(name string) gfx.Rect {
		switch name {
		case "view-box":
			return gfx.Rect{X1: vp.w, Y1: vp.h}
		case "stroke-box":
			return stroke
		}
		return bbox
	}
	for i := count - 1; i >= 0; i-- {
		ml := maskLayer{i: i, op: maskComposites[l.at(lComposite, i)]}
		if i == count-1 {
			ml.op = gfx.SrcOver
		}
		if _, ok := l.maskID(i); ok {
			el, show := element(i)
			if el == nil && show {
				continue
			}
			if ml.el = el; el == nil {
				ml.el = &maskRes{}
			}
			res.deps |= ml.el.deps
			res.content.layers = max(res.content.layers, ml.el.content.layers+1)
		} else if m.set.has(i) {
			ml.img, ml.luminance = true, l.at(lMode, i) == "luminance"
			ml.origin, ml.clip = c.rootRect, c.rootRect // (of the root: for its cost)
			if !root {
				if ml.origin = box(l.at(lOrigin, i)); ml.origin.Empty() {
					return nil, true // nothing to position it in: no mask
				}
				switch name := l.at(lClip, i); name {
				case "", "border-box":
					ml.clip = stroke
				case "no-clip": // also what its markers and filters draw around it
					ml.clip = stroke.Outset(stroke.Width() + stroke.Height())
				default:
					ml.clip = box(name)
				}
			}
			m.set.charge(c, i, ml.origin, ml.clip)
		} else {
			continue
		}
		c.charge(cost{paint: 3 * c.cover(ml.clip.Width(), ml.clip.Height())}, 1)
		m.layers = append(m.layers, ml)
	}
	if len(m.layers) == 0 {
		return nil, count == 1
	}
	res.content.layers += 2
	if !m.root {
		res.list = (&drawer{opts: &Options{}, rc: c.defaultRootColor, defaultRC: c.defaultRootColor}).cssMaskList(m, gfx.Rect{}, gfx.Identity)
		if res.list.Len() == 0 {
			return nil, false
		}
	}
	return res, c.err == nil
}

// ofRoot reports a mask that Doc.place draws.
func (m *maskRes) ofRoot() bool { return m.css != nil && m.css.root }

// strokeBox returns the bounding box of what n draws with its strokes, in its
// own space: without dashes and markers, and hidden shapes too.
func (c *conv) strokeBox(n *node) (r gfx.Rect, ok bool) {
	c.addWork(elemWork)
	switch n.kind {
	case kindShape:
		sh := n.sh
		r = sh.bbox
		if st := sh.stroke0; sh.stroke.kind != paintNone && st.Width > 0 {
			path := sh.path
			if sh.strokePath != nil {
				path = *sh.strokePath
			}
			if !c.addWork(256 * len(path.Points())) {
				return r, true
			}
			st.Dashes = nil
			if s := path.Stroke(st, st.Width/50); !s.IsEmpty() {
				r = r.Union(s.Bounds())
			}
		}
		return r, true
	case kindImage:
		return n.img.bbox, true
	case kindGlyphs:
		var w float32
		for i := range n.gl.parts {
			if p := &n.gl.parts[i]; p.stroke.kind != paintNone {
				w = max(w, p.stroke0.Width)
			}
		}
		return n.gl.bbox.Outset(w / 2), n.gl.hasBBox
	}
	for i := range n.children {
		ch := &n.children[i]
		b, has := c.strokeBox(ch)
		if !has || c.err != nil {
			continue
		}
		if ch.hasT {
			b = ch.t.TransformRect(b)
		}
		if ok {
			b = b.Union(r)
		}
		r, ok = b, true
	}
	return r, ok
}

// cssMaskList records the coverage of m, as alpha. That of the root is for the
// document drawn in dst with the transform t.
func (dr *drawer) cssMaskList(m *cssMask, dst gfx.Rect, t gfx.Affine) *gfx.DisplayList {
	b := gfx.NewBuilder()
	sub := *dr
	sub.b, sub.rel = b, gfx.Identity
	// A group, which the operators need to be drawn whole.
	b.PushLayer(1, gfx.SrcOver)
	for i := range m.layers {
		l := &m.layers[i]
		if l.op != gfx.SrcOver {
			b.PushLayer(1, l.op)
		}
		switch {
		case l.img:
			if m.root {
				l = &maskLayer{i: l.i, luminance: l.luminance, origin: dst, clip: dst}
			}
			if !l.luminance {
				sub.layer(m.set, l.i, l.origin, l.clip)
				break
			}
			sub.b = gfx.NewBuilder()
			sub.layer(m.set, l.i, l.origin, l.clip)
			list := sub.b.Finish()
			sub.b = b
			b.PushMaskLayer(gfx.Mask{List: list, Mode: gfx.MaskLuminance}, 1, gfx.SrcOver)
			b.FillRect(l.clip, gfx.White)
			b.PopLayer()
		case l.el.list != nil:
			b.PushTransform(t)
			list := dr.maskList(l.el)
			n := sub.pushMasks(l.el)
			b.FillRect(list.Bounds(), gfx.White)
			for range n {
				b.PopLayer()
			}
			b.PopTransform()
		}
		if l.op != gfx.SrcOver {
			b.PopLayer()
		}
	}
	b.PopLayer()
	return b.Finish()
}

// pushMasks pushes a layer masked by m and those of the masks on it, and
// returns how many.
func (dr *drawer) pushMasks(m *maskRes) int {
	n := 0
	for ; m != nil; m = m.outer {
		dr.b.PushMaskLayer(gfx.Mask{List: dr.maskList(m), Mode: m.mode}, 1, gfx.SrcOver)
		n++
	}
	return n
}

// linearRGBGraph returns a filter graph over region r that turns sRGB
// colors into linearRGB ones: a component transfer whose table holds the
// conversion of every 8-bit value (resvg's SRGB_TO_LINEAR_RGB_TABLE,
// rounded to 8 bits likewise; resvg 0.51.0's mask.rs, Copyright 2019 the
// Resvg Authors, Apache-2.0 OR MIT).
func linearRGBGraph(r gfx.Rect) *gfx.FilterGraph {
	linearRGBOnce.Do(func() {
		linearRGBTable = make([]float32, 256)
		for i := range linearRGBTable {
			v := gfx.SRGBToLinear64(float64(i) / 255)
			linearRGBTable[i] = float32(math.Floor(float64(v*255)+0.5)) / 255
		}
	})
	f := gfx.TransferFunc{Kind: gfx.TransferTable, Values: linearRGBTable}
	return &gfx.FilterGraph{Region: r, Prims: []gfx.FilterPrim{{
		Op:        gfx.FeComponentTransfer{Funcs: [4]gfx.TransferFunc{f, f, f, {}}},
		In:        []gfx.FilterInput{gfx.SourceGraphic},
		Subregion: r,
	}}}
}

var (
	linearRGBOnce  sync.Once
	linearRGBTable []float32
)
