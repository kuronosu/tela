package svg

import (
	"github.com/kuronosu/tela/internal/gfx"
)

// Patterns (SVG 2, section 14.3, as usvg resolves them and resvg paints
// them).
//
// A pattern is resolved for each shape that uses it, like a gradient: its
// attributes follow the href chain (from the nearest pattern that has a
// valid value), its children are those of the first pattern of the chain
// that has any, and objectBoundingBox units take the shape's bounding box
// (the text element's for text). The tile is the rectangle x, y, width,
// height; its content (mapped by the viewBox, or by the bounding box for
// patternContentUnits="objectBoundingBox") is recorded once into a
// gfx.Tile and painted as a gfx.ListPattern, whose transform is
// patternTransform then the translation to x, y. A rasterizer renders the
// tile at device resolution (ADR-323). fill-opacity and stroke-opacity
// apply to the tile's content as a layer.
//
// The shapes of a drawing usually share a few patterns: they share their
// tiles too (patCache), each with its own t.
//
// A pattern that cannot be resolved (an href to an element that is not a
// pattern, no children, a width or height that is not positive, an
// objectBoundingBox pattern on a shape without width or height) gives the
// paint's fallback. A reference that closes a cycle paints nothing
// (refCycles).

// patRes is a pattern resolved for one shape and paint.
type patRes struct {
	content node       // the tile's content in tile space, in a layer for the paint's opacity
	w, h    float32    // the tile's size
	t       gfx.Affine // tile space to user space
	tile    *gfx.Tile  // content recorded with the default Options
	deps    uint8      // root dependencies of the content
	core    *patRes    // the first of those that share content and tile
}

// patKey is what the tile of a pattern depends on: the pattern, the size
// of the bounding box if it uses it, and where its content is converted;
// scale, the linear part of conv.m, is there for its cost.
type patKey struct {
	e      *element
	alpha  float32
	bw, bh float32
	vp     viewport
	scale  [4]float32
	depth  int
}

// patShares reports whether the content of chain converts the same for
// every shape with the same patKey, if it has no context paints: not in
// another resource, nor when the pattern is inside an element being
// instantiated.
func (c *conv) patShares(chain []*element) bool {
	if len(c.active) > 0 {
		return false
	}
	for _, p := range chain {
		for _, f := range c.inst {
			for a := p; a != nil; a = a.parent {
				if a == f.target {
					return false
				}
			}
		}
	}
	return true
}

// maxTilePages bounds the cost of a tile: the rasterizer draws it at a lower
// resolution beyond 8 million pixels.
const maxTilePages = 8

// patChain returns the pattern e and the elements it links to with href,
// in order, without cycles. ok is false when a link is not a pattern.
func (c *conv) patChain(e *element) (chain []*element, ok bool) {
	chain = []*element{e}
	for len(chain) < maxRefChain {
		href, has := chain[len(chain)-1].href()
		if !has {
			break
		}
		id, valid := parseIRI(href)
		if !valid {
			break
		}
		next := c.lookup(id)
		if next == nil {
			break
		}
		if next.tag != "pattern" {
			return nil, false
		}
		for _, p := range chain {
			if p == next {
				return chain, true
			}
		}
		chain = append(chain, next)
	}
	return chain, true
}

// patContent returns the pattern of chain whose children are the tile's.
func patContent(chain []*element) *element {
	for _, p := range chain {
		if len(p.children) > 0 {
			return p
		}
	}
	return nil
}

// patAttr returns the value of attribute name from the first element of
// chain where valid accepts it: an invalid value counts as missing.
func patAttr(chain []*element, name string, valid func(string) bool) (string, bool) {
	for _, p := range chain {
		if v, ok := p.attr(name); ok && valid(v) {
			return v, true
		}
	}
	return "", false
}

func validUnits(v string) bool { return v == "userSpaceOnUse" || v == "objectBoundingBox" }

// pattern resolves the pattern element e for a shape with bounding box
// bbox. ok is false when the paint's fallback applies.
func (c *conv) pattern(e *element, bbox gfx.Rect, alpha float32, vp viewport) (paintRes, bool) {
	chain, ok := c.patChain(e)
	if !ok {
		return paintRes{}, false
	}
	content := patContent(chain)
	if content == nil {
		return paintRes{}, false
	}
	if c.active[content] {
		// A cycle that refCycles did not cut (a use instance, text).
		return paintRes{kind: paintNone, alpha: alpha}, true
	}
	bboxUnits := true
	if v, ok := patAttr(chain, "patternUnits", validUnits); ok {
		bboxUnits = v == "objectBoundingBox"
	}
	bboxContent := false
	if v, ok := patAttr(chain, "patternContentUnits", validUnits); ok {
		bboxContent = v == "objectBoundingBox"
	}
	var vb gfx.Rect
	hasVB := false
	if v, ok := patAttr(chain, "viewBox", func(v string) bool { r, ok := parseViewBox(v); return ok && !r.Empty() }); ok {
		vb, _ = parseViewBox(v)
		hasVB = true
	}
	a := defaultAspect
	if v, ok := patAttr(chain, "preserveAspectRatio", func(v string) bool { _, ok := parseAspect(v); return ok }); ok {
		a, _ = parseAspect(v)
	}
	pt := gfx.Identity
	if t, ok := c.paintTransform(chain, "patternTransform", vp); ok {
		// A transform that scales an axis to nothing is the identity
		// (usvg).
		if t.IsFinite() && t.Det() != 0 {
			pt = t
		}
	}
	fontSize := c.styleOf(e).fonts()
	num := func(name string, ax axis) float32 {
		v, ok := patAttr(chain, name, func(v string) bool { _, ok := parseLength(v); return ok })
		if !ok {
			return 0
		}
		l, _ := parseLength(v)
		if bboxUnits && l.u == uPercent {
			return l.v / 100
		}
		return l.resolve(ax, vp, fontSize)
	}
	x, y, w, h := num("x", axisX), num("y", axisY), num("width", axisX), num("height", axisY)
	if !(w > 0 && h > 0) {
		return paintRes{}, false
	}
	needBBox := bboxUnits || (bboxContent && !hasVB)
	if needBBox && !validBBox(bbox, true) {
		return paintRes{}, false
	}
	if bboxUnits {
		bw, bh := bbox.Width(), bbox.Height()
		x, y = bbox.X0+float32(x*bw), bbox.Y0+float32(y*bh)
		w, h = float32(w*bw), float32(h*bh)
		if !(w > 0 && h > 0) {
			return paintRes{}, false
		}
	}
	for _, p := range chain {
		c.addWork(p.size)
	}
	t := pt.Mul(gfx.Translate(x, y))
	shares := c.patShares(chain)
	key := patKey{e: e, alpha: alpha, vp: vp, scale: [4]float32(c.m[:4]), depth: c.useDepth}
	if needBBox {
		key.bw, key.bh = bbox.Width(), bbox.Height()
	}
	if r := c.pats[key]; r != nil && shares {
		res := *r
		res.t = t
		return paintRes{kind: paintURL, pat: &res, alpha: alpha}, c.err == nil
	}
	ctxReads := c.ctxReads
	inner := node{kind: kindGroup, opacity: 1}
	switch {
	case hasVB:
		inner.t, inner.hasT = viewBoxTransform(vb, gfx.Rect{X1: w, Y1: h}, a), true
	case bboxContent:
		inner.t, inner.hasT = gfx.Scale(bbox.Width(), bbox.Height()), true
	}
	c.active[content] = true
	contentT := pt
	if inner.hasT {
		contentT = pt.Mul(inner.t)
	}
	savedTile := c.tilePages
	c.under(pt, func() { c.tilePages = c.pages(w, h, maxTilePages) })
	c.charge(cost{paint: 0.5 * c.tilePages}, 1, 1) // the tile's own pixels
	c.under(contentT, func() {
		c.resourceContent(func() { inner.children = c.children(content, c.styleOf(content), vp) })
	})
	delete(c.active, content)
	if len(inner.children) == 0 {
		c.tilePages = savedTile
		return paintRes{}, false
	}
	inner.deps = depsOf(&inner)
	c.under(pt, func() { c.chargeLayer(&inner, gfx.Rect{X1: w, Y1: h}) })
	res := &patRes{content: inner, w: w, h: h, t: t, deps: inner.deps}
	if alpha < 1 {
		res.content = node{kind: kindGroup, opacity: alpha, children: []node{inner}, deps: inner.deps}
		c.under(pt, func() { c.chargeLayer(&res.content, gfx.Rect{X1: w, Y1: h}) })
	}
	c.tilePages = savedTile
	if c.err != nil {
		return paintRes{}, false
	}
	res.tile = gfx.NewTile(record(&res.content, &Options{}, c.defaultRootColor, c.defaultRootColor), w, h)
	if res.tile.List().Len() == 0 {
		return paintRes{kind: paintNone, alpha: alpha}, true
	}
	res.core = res
	if shares && c.ctxReads == ctxReads {
		if c.pats == nil {
			c.pats = map[patKey]*patRes{}
		}
		c.pats[key] = res
	}
	return paintRes{kind: paintURL, pat: res, alpha: alpha}, true
}

// patPaint returns the paint of p, recording its content again when it
// depends on root properties that these Options change.
func (dr *drawer) patPaint(p *patRes) gfx.Paint {
	tile := p.tile
	r := &dr.opts.Root
	if (p.deps&fromRootFill != 0 && r.Fill.Kind != PaintUnset) ||
		(p.deps&fromRootStroke != 0 && r.Stroke.Kind != PaintUnset) ||
		(p.deps&fromRootStrokeWidth != 0 && r.HasStrokeWidth) ||
		(p.deps&fromRootColor != 0 && dr.rc != dr.defaultRC) {
		if tile = dr.tiles[p.core]; tile == nil {
			tile = gfx.NewTile(record(&p.content, dr.opts, dr.rc, dr.defaultRC), p.w, p.h)
			if dr.tiles == nil {
				dr.tiles = map[*patRes]*gfx.Tile{}
			}
			dr.tiles[p.core] = tile
		}
	}
	return gfx.ListPattern{Tile: tile, Transform: p.t}
}
