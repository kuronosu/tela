// Copyright 2022 the Resvg Authors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// The conversion of filters is ported from usvg 0.51's parser/filter.rs
// (regions, subregions, inputs and results, each primitive's attributes,
// the filter functions) and its cycle search (parser/svgtree). See
// THIRD_PARTY.md.

package svg

import (
	"math"
	"strings"

	"github.com/kuronosu/tela/internal/fmath"
	"github.com/kuronosu/tela/internal/gfx"
)

// Filters (ADR-322): the filter property, filter elements and their
// primitives, converted to gfx.FilterGraph for each element's bounding box
// as usvg converts them (resvg is the reference of the tests), and the
// CSS filter functions, each a graph of one primitive.

// Limits on filters: a longer filter property is invalid, and longer
// kernels and tables are dropped or cut. The filters of a document share
// the budget maxFilter (budget.go): one that does not fit is left out. The
// rasterizer bounds the cost of each graph itself.
const (
	maxFilterList = 64   // entries of one filter property
	maxKernelLen  = 4096 // feConvolveMatrix kernel and transfer table values
)

// filterItem is an entry of a filter property: url(#id) or a filter
// function.
type filterItem struct {
	fn       string    // "url" or the function's name
	id       string    // url: the referenced id
	amount   float64   // number functions; hue-rotate in degrees
	lens     [3]length // blur: the standard deviation; drop-shadow: dx, dy, std dev
	color    colorVal  // drop-shadow
	hasColor bool
}

// parseFilterList parses a filter property: none (nil), or a list of
// url(#id) and filter functions (svgtypes' grammar). A malformed list is
// invalid as a whole.
func parseFilterList(s string) ([]filterItem, bool) {
	s = strings.TrimSpace(s)
	if s == "none" {
		return nil, true
	}
	var out []filterItem
	i := 0
	for {
		i = skipSpace(s, i)
		if i == len(s) {
			break
		}
		if len(out) >= maxFilterList {
			return nil, false
		}
		j := i
		for j < len(s) && (s[j] == '-' || s[j] >= 'a' && s[j] <= 'z' || s[j] >= 'A' && s[j] <= 'Z') {
			j++
		}
		name := s[i:j]
		j = skipSpace(s, j)
		if j == len(s) || s[j] != '(' {
			return nil, false
		}
		end := strings.IndexByte(s[j:], ')')
		if name == "drop-shadow" {
			end = closeParen(s, j)
		}
		if end < 0 {
			return nil, false
		}
		if name != "drop-shadow" {
			end += j
		}
		args := strings.TrimSpace(s[j+1 : end])
		it, ok := parseFilterFunc(name, args)
		if !ok {
			return nil, false
		}
		out = append(out, it)
		i = end + 1
	}
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

// closeParen returns the index of the parenthesis that closes the one at
// s[open], or -1.
func closeParen(s string, open int) int {
	depth := 0
	for k := open; k < len(s); k++ {
		switch s[k] {
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				return k
			}
		}
	}
	return -1
}

// parseFilterFunc parses the arguments of a filter function.
func parseFilterFunc(name, args string) (filterItem, bool) {
	it := filterItem{fn: name}
	switch name {
	case "url":
		if n := len(args); n >= 2 && (args[0] == '"' || args[0] == '\'') && args[n-1] == args[0] {
			args = strings.TrimSpace(args[1 : n-1])
		}
		if len(args) < 2 || args[0] != '#' || strings.ContainsAny(args, " \t\n\r") {
			return it, false
		}
		it.id = args[1:]
		return it, true
	case "blur":
		if args == "" {
			return it, true
		}
		l, ok := parseLength(args)
		if !ok || l.v < 0 || l.u == uPercent {
			return it, false
		}
		it.lens[0] = l
		return it, true
	case "hue-rotate":
		if args == "" {
			return it, true
		}
		deg, ok := parseAngle(args)
		it.amount = deg
		return it, ok
	case "brightness", "contrast", "grayscale", "invert", "opacity", "saturate", "sepia":
		it.amount = 1
		if args == "" {
			return it, true
		}
		pct := strings.HasSuffix(args, "%")
		v, ok := parseNumber(strings.TrimSuffix(args, "%"))
		if !ok || v < 0 || math.Signbit(v) {
			return it, false
		}
		if pct {
			v /= 100
		}
		it.amount = v
		return it, true
	case "drop-shadow":
		return parseDropShadow(args)
	}
	return it, false
}

// parseAngle parses a hue-rotate angle in degrees: a number with deg,
// grad, rad or turn, or 0 without a unit.
func parseAngle(s string) (float64, bool) {
	for _, u := range []struct {
		suffix string
		deg    float64
	}{{"deg", 1}, {"grad", 0.9}, {"rad", 180 / math.Pi}, {"turn", 360}} {
		if n, ok := strings.CutSuffix(s, u.suffix); ok {
			v, ok := parseNumber(n)
			return float64(v * u.deg), ok
		}
	}
	v, ok := parseNumber(s)
	return 0, ok && v == 0
}

// parseDropShadow parses drop-shadow(<color>? <dx> <dy> <std-dev>?
// <color>?), lengths without percentages.
func parseDropShadow(args string) (filterItem, bool) {
	it := filterItem{fn: "drop-shadow"}
	var tokens []string
	for i := skipSpace(args, 0); i < len(args); i = skipSpace(args, i) {
		j := i
		depth := 0
		for j < len(args) && (depth > 0 || !isSpace(args[j])) {
			switch args[j] {
			case '(':
				depth++
			case ')':
				depth--
			}
			j++
		}
		tokens = append(tokens, args[i:j])
		i = j
	}
	color := func(t string) bool {
		c, ok := parseColor(t)
		if ok {
			it.color, it.hasColor = c, true
		}
		return ok
	}
	k := 0
	if k < len(tokens) && color(tokens[k]) {
		k++
	}
	n := 0
	for ; k < len(tokens) && n < 3; k++ {
		l, ok := parseLength(tokens[k])
		if !ok {
			break
		}
		if l.u == uPercent || (n == 2 && l.v < 0) {
			return it, false
		}
		it.lens[n] = l
		n++
	}
	if n < 2 {
		return it, false
	}
	if k < len(tokens) && !it.hasColor && color(tokens[k]) {
		k++
	}
	return it, k == len(tokens)
}

// filtersFor resolves the filter property of an element with bounding box
// bbox. A reference to a missing element or to one that is not a filter
// makes the whole property ignored (resvg's reference images); show is
// false when the element must not be drawn: its filters are all invalid
// (an empty region, objectBoundingBox units without a bounding box, no
// primitives) and nothing else is left (usvg).
func (c *conv) filtersFor(items []filterItem, st *style, bbox gfx.Rect, hasBBox bool, vp viewport) (gs []*gfx.FilterGraph, show bool) {
	for _, it := range items {
		if e := c.lookup(it.id); it.fn == "url" && (e == nil || e.tag != "filter") {
			return nil, true
		}
	}
	obb := validBBox(bbox, hasBBox)
	invalid := false
	for _, it := range items {
		if c.err != nil {
			return nil, false
		}
		if it.fn == "url" {
			e := c.lookup(it.id)
			if c.active[e] {
				continue // a cycle that filterCycles missed: the reference is ignored
			}
			g, ok := c.filterElement(e, bbox, obb, vp)
			if !ok {
				invalid = true
				continue
			}
			if c.chargeGraph(g) {
				gs = append(gs, g)
			}
			continue
		}
		if !obb {
			continue
		}
		g := c.filterFunc(&it, st, bbox, vp)
		if c.chargeGraph(g) {
			gs = append(gs, g)
		}
	}
	if len(gs) == 0 && invalid {
		return nil, false
	}
	return gs, true
}

// chargeGraph charges g to the document's budget; false when it does not
// fit, and then its element is drawn without it.
func (c *conv) chargeGraph(g *gfx.FilterGraph) bool {
	p := c.graphPages(g)
	if len(g.Prims) > maxGraphPrims || c.spent.filter+p > maxFilter {
		return false
	}
	c.spent.filter += p
	return true
}

// filterFunc converts a CSS filter function to a graph of one primitive
// whose region is the element's bounding box, outset (usvg).
func (c *conv) filterFunc(it *filterItem, st *style, bbox gfx.Rect, vp viewport) *gfx.FilterGraph {
	frac := [4]float32{-0.1, -0.1, 1.2, 1.2}
	var op gfx.FilterOp
	rgb := func(f gfx.TransferFunc) gfx.FilterOp {
		return gfx.FeComponentTransfer{Funcs: [4]gfx.TransferFunc{f, f, f, {}}}
	}
	a := it.amount
	switch it.fn {
	case "blur":
		frac = [4]float32{-0.5, -0.5, 2, 2}
		s := it.lens[0].resolve(axisX, vp, st.fonts())
		op = gfx.FeGaussianBlur{StdDevX: s, StdDevY: s}
	case "drop-shadow":
		frac = [4]float32{-0.5, -0.5, 2, 2}
		col := st.color
		if it.hasColor && !it.color.current {
			col = it.color.c
		}
		s := it.lens[2].resolve(axisX, vp, st.fonts())
		op = gfx.FeDropShadow{DX: it.lens[0].resolve(axisX, vp, st.fonts()), DY: it.lens[1].resolve(axisX, vp, st.fonts()),
			StdDevX: s, StdDevY: s, Color: col}
	case "brightness":
		op = rgb(gfx.TransferFunc{Kind: gfx.TransferLinear, Slope: float32(a)})
	case "contrast":
		op = rgb(gfx.TransferFunc{Kind: gfx.TransferLinear, Slope: float32(a), Intercept: float32(-float64(0.5*a) + 0.5)})
	case "grayscale":
		k := 1 - min(a, 1)
		op = gfx.FeColorMatrix{M: matrixOf(
			0.2126+float64(0.7874*k), 0.7152-float64(0.7152*k), 0.0722-float64(0.0722*k),
			0.2126-float64(0.2126*k), 0.7152+float64(0.2848*k), 0.0722-float64(0.0722*k),
			0.2126-float64(0.2126*k), 0.7152-float64(0.7152*k), 0.0722+float64(0.9278*k))}
	case "sepia":
		k := 1 - min(a, 1)
		op = gfx.FeColorMatrix{M: matrixOf(
			0.393+float64(0.607*k), 0.769-float64(0.769*k), 0.189-float64(0.189*k),
			0.349-float64(0.349*k), 0.686+float64(0.314*k), 0.168-float64(0.168*k),
			0.272-float64(0.272*k), 0.534-float64(0.534*k), 0.131+float64(0.869*k))}
	case "hue-rotate":
		op = gfx.FeColorMatrix{M: hueRotate(a)}
	case "saturate":
		op = gfx.FeColorMatrix{M: saturate(a)}
	case "invert":
		k := float32(min(a, 1))
		op = rgb(gfx.TransferFunc{Kind: gfx.TransferTable, Values: []float32{k, 1 - k}})
	case "opacity":
		op = gfx.FeComponentTransfer{Funcs: [4]gfx.TransferFunc{3: {Kind: gfx.TransferTable, Values: []float32{0, float32(min(a, 1))}}}}
	}
	region := gfx.RectXYWH(bbox.X0+frac[0]*bbox.Width(), bbox.Y0+frac[1]*bbox.Height(), frac[2]*bbox.Width(), frac[3]*bbox.Height())
	return &gfx.FilterGraph{Region: region, Prims: []gfx.FilterPrim{
		{Op: op, In: []gfx.FilterInput{gfx.SourceGraphic}, Subregion: region},
	}}
}

// matrixOf returns a color matrix with the given RGB rows and alpha kept.
func matrixOf(m ...float64) [20]float32 {
	var out [20]float32
	for r := range 3 {
		for k := range 3 {
			out[r*5+k] = float32(m[r*3+k])
		}
	}
	out[18] = 1
	return out
}

func saturate(s float64) [20]float32 {
	return matrixOf(
		0.213+float64(0.787*s), 0.715-float64(0.715*s), 0.072-float64(0.072*s),
		0.213-float64(0.213*s), 0.715+float64(0.285*s), 0.072-float64(0.072*s),
		0.213-float64(0.213*s), 0.715-float64(0.715*s), 0.072+float64(0.928*s))
}

func hueRotate(deg float64) [20]float32 {
	sin, cos := fmath.Sincos(deg * (math.Pi / 180))
	a := func(k, c, s float64) float64 { return k + float64(cos*c) + float64(sin*s) }
	return matrixOf(
		a(0.213, 0.787, -0.213), a(0.715, -0.715, -0.715), a(0.072, -0.072, 0.928),
		a(0.213, -0.213, 0.143), a(0.715, 0.285, 0.140), a(0.072, -0.072, -0.283),
		a(0.213, -0.213, -0.787), a(0.715, -0.715, 0.715), a(0.072, 0.928, 0.072))
}

var identityMatrix = matrixOf(1, 0, 0, 0, 1, 0, 0, 0, 1)

// filterChain returns the filter e and the filters it links to with href,
// in order, without cycles. A link to another element ends the chain.
func (c *conv) filterChain(e *element) []*element {
	chain := []*element{e}
	for len(chain) < maxRefChain {
		href, ok := chain[len(chain)-1].href()
		if !ok {
			break
		}
		id, ok := parseIRI(href)
		if !ok {
			break
		}
		next := c.lookup(id)
		if next == nil || next.tag != "filter" {
			break
		}
		for _, g := range chain {
			if g == next {
				return chain
			}
		}
		chain = append(chain, next)
	}
	return chain
}

// filterElement converts the filter element e for an element with
// bounding box bbox (valid when obb). ok is false for an invalid filter:
// an empty region, objectBoundingBox units without a bounding box, or no
// primitives.
func (c *conv) filterElement(e *element, bbox gfx.Rect, obb bool, vp viewport) (*gfx.FilterGraph, bool) {
	chain := c.filterChain(e)
	attr := func(name string, valid func(string) bool) (string, bool) {
		for _, f := range chain {
			if v, ok := f.attr(name); ok && valid(v) {
				return v, true
			}
		}
		return "", false
	}
	isUnits := func(v string) bool { return v == "userSpaceOnUse" || v == "objectBoundingBox" }
	units, _ := attr("filterUnits", isUnits)
	pUnits, _ := attr("primitiveUnits", isUnits)
	filterOBB := units != "userSpaceOnUse"
	primOBB := pUnits == "objectBoundingBox"
	st := c.styleOf(e)
	isLength := func(v string) bool { _, ok := parseLength(v); return ok }
	coord := func(name string, ax axis, def float32) float32 {
		l := length{def, uPercent}
		if v, ok := attr(name, isLength); ok {
			l, _ = parseLength(v)
		}
		return unitLength(l, filterOBB, ax, vp, st)
	}
	r := gfx.RectXYWH(coord("x", axisX, -10), coord("y", axisY, -10), coord("width", axisX, 120), coord("height", axisY, 120))
	if !(r.Width() > 0 && r.Height() > 0) {
		return nil, false
	}
	if filterOBB {
		if !obb {
			return nil, false
		}
		r = gfx.RectXYWH(bbox.X0+float32(r.X0*bbox.Width()), bbox.Y0+float32(r.Y0*bbox.Height()),
			float32(r.Width()*bbox.Width()), float32(r.Height()*bbox.Height()))
	}
	var prims *element
	for _, f := range chain {
		if len(f.children) > 0 {
			prims = f
			break
		}
	}
	if prims == nil || (primOBB && !obb) {
		return nil, false
	}
	c.active[e] = true
	defer delete(c.active, e)
	g := &gfx.FilterGraph{Region: r}
	pc := primConv{c: c, g: g, obb: primOBB, bbox: bbox, vp: vp, scaleX: 1, scaleY: 1}
	if primOBB {
		pc.scaleX, pc.scaleY = bbox.Width(), bbox.Height()
	}
	for _, fe := range prims.children {
		if c.err != nil || !c.addWork(elemWork+treeSize(fe)) {
			return nil, false
		}
		if pc.prim(fe); len(g.Prims) > maxGraphPrims {
			break // chargeGraph leaves the filter out
		}
	}
	if len(g.Prims) == 0 {
		return nil, false
	}
	return g, true
}

// treeSize is the size of the attributes of e and its descendants.
func treeSize(e *element) int {
	n := e.size
	for _, ch := range e.children {
		n += 64 + treeSize(ch)
	}
	return n
}

// unitLength converts a length of filter or primitive units: in
// objectBoundingBox units a fraction of the bounding box (percentages
// divided by 100), else user units (percentages of the viewport).
func unitLength(l length, obb bool, ax axis, vp viewport, st *style) float32 {
	if obb && l.u == uPercent {
		return l.v / 100
	}
	if obb {
		return l.resolve(ax, viewport{}, st.fonts())
	}
	return l.resolve(ax, vp, st.fonts())
}

// primConv converts the primitives of one filter.
type primConv struct {
	c              *conv
	g              *gfx.FilterGraph
	obb            bool // primitiveUnits="objectBoundingBox"
	bbox           gfx.Rect
	vp             viewport
	scaleX, scaleY float32 // user units per primitive unit
	results        []string
	hasResult      []bool
}

// input resolves an input attribute (usvg's resolve_input).
func (pc *primConv) input(fe *element, name string) gfx.FilterInput {
	prev := gfx.SourceGraphic
	if n := len(pc.g.Prims); n > 0 {
		prev = gfx.FilterInput(n - 1)
	}
	v, ok := fe.attr(name)
	if !ok {
		return prev
	}
	switch v {
	case "SourceGraphic", "BackgroundImage", "BackgroundAlpha", "FillPaint", "StrokePaint":
		return gfx.SourceGraphic
	case "SourceAlpha":
		return gfx.SourceAlpha
	}
	for k := len(pc.results) - 1; k >= 0; k-- {
		if pc.hasResult[k] && pc.results[k] == v {
			return gfx.FilterInput(k)
		}
	}
	return prev
}

func numAttr(e *element, name string, def float32) float32 {
	if v, ok := e.attr(name); ok {
		if f, ok := parseNumber(v); ok {
			return float32(f)
		}
	}
	return def
}

// numList parses a list attribute; ok is false when it is missing or
// malformed.
func numList(e *element, name string) ([]float32, bool) {
	v, ok := e.attr(name)
	if !ok {
		return nil, false
	}
	l, ok := parseNumberList(v)
	if !ok {
		return nil, false
	}
	return l, true
}

// numPair parses a number-optional-number attribute.
func numPair(e *element, name string, def float32) (float32, float32) {
	l, ok := numList(e, name)
	switch {
	case !ok:
	case len(l) == 1:
		return l[0], l[0]
	case len(l) == 2:
		return l[0], l[1]
	}
	return def, def
}

// color resolves a <color> property value of a primitive's style.
func (pc *primConv) color(v colorVal, st *style) gfx.Color {
	if v.current {
		return st.color
	}
	return v.c
}

// prim converts a filter primitive element, if it is one.
func (pc *primConv) prim(fe *element) {
	st := pc.c.styleOf(fe)
	in := func() []gfx.FilterInput { return []gfx.FilterInput{pc.input(fe, "in")} }
	in2 := func() []gfx.FilterInput { return []gfx.FilterInput{pc.input(fe, "in"), pc.input(fe, "in2")} }
	var op gfx.FilterOp
	var ins []gfx.FilterInput
	switch fe.tag {
	case "feBlend":
		op, ins = gfx.FeBlend{Mode: blendModeOf(fe)}, in2()
	case "feColorMatrix":
		op, ins = gfx.FeColorMatrix{M: colorMatrixOf(fe)}, in()
	case "feComponentTransfer":
		var t gfx.FeComponentTransfer
		for _, ch := range fe.children {
			k := strings.Index("feFuncRfeFuncGfeFuncBfeFuncA", ch.tag)
			if len(ch.tag) != 7 || k < 0 || k%7 != 0 {
				continue
			}
			if f, ok := transferOf(ch); ok {
				t.Funcs[k/7] = f
			}
		}
		op, ins = t, in()
	case "feComposite":
		cop := gfx.CompositeOver
		var k [4]float32
		v, _ := fe.attr("operator")
		switch v {
		case "in":
			cop = gfx.CompositeIn
		case "out":
			cop = gfx.CompositeOut
		case "atop":
			cop = gfx.CompositeAtop
		case "xor":
			cop = gfx.CompositeXor
		case "lighter":
			cop = gfx.CompositeLighter
		case "arithmetic":
			cop = gfx.CompositeArithmetic
			k = [4]float32{numAttr(fe, "k1", 0), numAttr(fe, "k2", 0), numAttr(fe, "k3", 0), numAttr(fe, "k4", 0)}
		}
		op, ins = gfx.FeComposite{Op: cop, K: k}, in2()
	case "feConvolveMatrix":
		op, ins = convolveOf(fe), in()
	case "feDisplacementMap":
		sel := func(name string) uint8 {
			switch v, _ := fe.attr(name); v {
			case "R":
				return 0
			case "G":
				return 1
			case "B":
				return 2
			}
			return 3
		}
		scale := float32(float64(numAttr(fe, "scale", 0)) * (float64(pc.scaleX) + float64(pc.scaleY)) / 2)
		op, ins = gfx.FeDisplacementMap{Scale: scale, XChannel: sel("xChannelSelector"), YChannel: sel("yChannelSelector")}, in2()
	case "feDropShadow":
		sx, sy := numPair(fe, "stdDeviation", 2)
		op = gfx.FeDropShadow{DX: numAttr(fe, "dx", 2) * pc.scaleX, DY: numAttr(fe, "dy", 2) * pc.scaleY,
			StdDevX: sx * pc.scaleX, StdDevY: sy * pc.scaleY, Color: pc.flood(st)}
		ins = in()
	case "feFlood":
		op = gfx.FeFlood{Color: pc.flood(st)}
	case "feGaussianBlur":
		sx, sy := numPair(fe, "stdDeviation", 0)
		op, ins = gfx.FeGaussianBlur{StdDevX: sx * pc.scaleX, StdDevY: sy * pc.scaleY}, in()
	case "feImage":
		op = gfx.FeFlood{} // resolved below, once the subregion is known
	case "feMerge":
		for _, ch := range fe.children {
			ins = append(ins, pc.input(ch, "in"))
		}
		op = gfx.FeMerge{}
	case "feMorphology":
		rx, ry := numPair(fe, "radius", 0)
		v, _ := fe.attr("operator")
		op, ins = gfx.FeMorphology{Dilate: v == "dilate", RX: rx * pc.scaleX, RY: ry * pc.scaleY}, in()
	case "feOffset":
		op, ins = gfx.FeOffset{DX: numAttr(fe, "dx", 0) * pc.scaleX, DY: numAttr(fe, "dy", 0) * pc.scaleY}, in()
	case "feTile":
		op, ins = gfx.FeTile{}, in()
	case "feTurbulence":
		fx, fy := numPair(fe, "baseFrequency", 0)
		oct := float64(numAttr(fe, "numOctaves", 1))
		oct = math.Copysign(math.Floor(math.Abs(oct)+0.5), oct)
		t, _ := fe.attr("type")
		s, _ := fe.attr("stitchTiles")
		op = gfx.FeTurbulence{BaseFreqX: fx, BaseFreqY: fy, Octaves: int(min(max(oct, -1), maxOctavesSVG)),
			Seed: numAttr(fe, "seed", 0), Stitch: s == "stitch", Fractal: t == "fractalNoise"}
	case "feDiffuseLighting", "feSpecularLighting":
		light, ok := lightOf(fe)
		ins = in()
		if !ok {
			// A missing light source gives transparent black; a zero
			// matrix keeps the input of the default subregion (usvg).
			op = gfx.FeColorMatrix{}
			break
		}
		l := gfx.FeLighting{Specular: fe.tag == "feSpecularLighting", SurfaceScale: numAttr(fe, "surfaceScale", 1),
			Color: pc.color(st.lightingColor, st), Light: light}
		if l.Specular {
			l.Constant, l.Exponent = numAttr(fe, "specularConstant", 1), numAttr(fe, "specularExponent", 1)
		} else {
			l.Constant = numAttr(fe, "diffuseConstant", 1)
		}
		op = l
	default:
		return
	}
	sub := pc.subregion(fe, ins)
	if fe.tag == "feImage" {
		op = pc.image(fe, sub)
	}
	r, has := fe.attr("result")
	pc.results, pc.hasResult = append(pc.results, r), append(pc.hasResult, has)
	pc.g.Prims = append(pc.g.Prims, gfx.FilterPrim{Op: op, In: ins, Subregion: sub, LinearRGB: !st.cifSRGB})
}

// maxOctavesSVG bounds numOctaves (the rasterizer caps it again).
const maxOctavesSVG = 64

// flood returns the flood color with flood-opacity of a primitive's
// style.
func (pc *primConv) flood(st *style) gfx.Color {
	col := pc.color(st.floodColor, st)
	col.A = float32(float64(col.A) * float64(st.floodOpacity))
	return col
}

// subregion resolves the subregion of a primitive with inputs ins
// (filtra's subregions: missing attributes come from the union of the
// inputs' subregions, or the filter region for primitives without
// inputs, with a standard input, and for feTile).
func (pc *primConv) subregion(fe *element, ins []gfx.FilterInput) gfx.Rect {
	def := pc.g.Region
	useRegion := fe.tag == "feTile" || len(ins) == 0
	var u gfx.Rect
	has := false
	for _, in := range ins {
		if in < 0 {
			useRegion = true
			continue
		}
		s := pc.g.Prims[in].Subregion
		if !has {
			u, has = s, true
		} else {
			u = gfx.Rect{X0: min(u.X0, s.X0), Y0: min(u.Y0, s.Y0), X1: max(u.X1, s.X1), Y1: max(u.Y1, s.Y1)}
		}
	}
	if has && !useRegion {
		def = u
	}
	st := pc.c.styleOf(fe)
	val := func(name string, ax axis) (float32, bool) {
		v, ok := fe.attr(name)
		if !ok {
			return 0, false
		}
		l, ok := parseLength(v)
		if !ok {
			return 0, false
		}
		return unitLength(l, pc.obb, ax, pc.vp, st), true
	}
	x, y, w, h := def.X0, def.Y0, def.Width(), def.Height()
	b := pc.bbox
	if v, ok := val("x", axisX); ok {
		x = v
		if pc.obb {
			x = b.X0 + float32(v*b.Width())
		}
	}
	if v, ok := val("y", axisY); ok {
		y = v
		if pc.obb {
			y = b.Y0 + float32(v*b.Height())
		}
	}
	if v, ok := val("width", axisX); ok {
		w = v
		if pc.obb {
			w = float32(v * b.Width())
		}
	}
	if v, ok := val("height", axisY); ok {
		h = v
		if pc.obb {
			h = float32(v * b.Height())
		}
	}
	return gfx.Rect{X0: x, Y0: y, X1: x + w, Y1: y + h}
}

// image converts feImage: a reference to an element draws it with its
// origin at the subregion's top-left corner (usvg); anything else, an
// image file included, gives transparent black (images are not
// supported: this is where they would be decoded).
func (pc *primConv) image(fe *element, sub gfx.Rect) gfx.FilterOp {
	href, _ := fe.href()
	id, ok := parseIRI(href)
	if !ok {
		return pc.imageFile(fe, href, sub)
	}
	target := pc.c.lookup(id)
	if target == nil || pc.c.active[target] || pc.c.cycles[fe]&cycleHref != 0 {
		return gfx.FeFlood{}
	}
	c := pc.c
	c.active[target] = true
	defer delete(c.active, target)
	var parent *style
	if target.parent != nil {
		parent = c.styleOf(target.parent)
	} else {
		init := initialStyle()
		parent = &init
	}
	var n node
	c.under(gfx.Identity, func() { n, ok = c.convert(target, parent, c.rootVP) })
	c.filterLayers = max(c.filterLayers, int(n.layers))
	if !ok || c.err != nil {
		return gfx.FeFlood{}
	}
	wrap := node{kind: kindGroup, opacity: 1, children: []node{n}, deps: n.deps}
	if sub.X0 != 0 || sub.Y0 != 0 {
		wrap.t, wrap.hasT = gfx.Translate(sub.X0, sub.Y0), true
	}
	list := record(&wrap, &Options{}, c.defaultRootColor, c.defaultRootColor)
	if list.Len() == 0 {
		return gfx.FeFlood{}
	}
	return gfx.FeImage{List: list}
}

// imageFile is feImage of an image file or a data: URL (image.go): the
// image fitted into the subregion with preserveAspectRatio, placed at its
// top-left corner (usvg's convert_image_inner).
func (pc *primConv) imageFile(fe *element, href string, sub gfx.Rect) gfx.FilterOp {
	d := pc.c.ld.load(href)
	if d == nil || !(d.w > 0 && d.h > 0) || sub.Empty() {
		return gfx.FeFlood{}
	}
	a := defaultAspect
	if v, ok := fe.attr("preserveAspectRatio"); ok {
		if pa, ok := parseAspect(v); ok {
			a = pa
		}
	}
	in, ok := fitImage(d, gfx.Rect{X1: sub.Width(), Y1: sub.Height()}, a)
	if !ok {
		return gfx.FeFlood{}
	}
	in.sampling = pc.c.imageSampling(fe)
	if !pc.c.chargeImage(in) {
		return gfx.FeFlood{}
	}
	pc.c.filterLayers = max(pc.c.filterLayers, in.layers)
	n := node{kind: kindImage, img: in, opacity: 1}
	if sub.X0 != 0 || sub.Y0 != 0 {
		n = node{kind: kindGroup, opacity: 1, children: []node{n}, t: gfx.Translate(sub.X0, sub.Y0), hasT: true}
	}
	list := record(&n, &Options{}, pc.c.defaultRootColor, pc.c.defaultRootColor)
	if list.Len() == 0 {
		return gfx.FeFlood{}
	}
	return gfx.FeImage{List: list}
}

// blendModeOf returns the mode of feBlend; plus-lighter and unknown modes
// are normal (usvg).
func blendModeOf(fe *element) gfx.BlendMode {
	v, _ := fe.attr("mode")
	modes := map[string]gfx.BlendMode{
		"multiply": gfx.Multiply, "screen": gfx.Screen, "overlay": gfx.Overlay, "darken": gfx.Darken,
		"lighten": gfx.Lighten, "color-dodge": gfx.ColorDodge, "color-burn": gfx.ColorBurn,
		"hard-light": gfx.HardLight, "soft-light": gfx.SoftLight, "difference": gfx.Difference,
		"exclusion": gfx.Exclusion, "hue": gfx.Hue, "saturation": gfx.Saturation, "color": gfx.ColorBlend,
		"luminosity": gfx.Luminosity,
	}
	return modes[v]
}

// colorMatrixOf returns the matrix of feColorMatrix (identity when the
// values do not fit the type).
func colorMatrixOf(fe *element) [20]float32 {
	t, _ := fe.attr("type")
	vals, ok := numList(fe, "values")
	switch t {
	case "saturate":
		if ok {
			if len(vals) > 0 {
				return saturate(float64(vals[0]))
			}
			return saturate(1)
		}
	case "hueRotate":
		if ok {
			if len(vals) > 0 {
				return hueRotate(float64(vals[0]))
			}
			return hueRotate(0)
		}
	case "luminanceToAlpha":
		var m [20]float32
		m[15], m[16], m[17] = 0.2126, 0.7152, 0.0722
		return m
	default:
		if ok && len(vals) == 20 {
			return [20]float32(vals)
		}
	}
	return identityMatrix
}

// transferOf converts a feFunc element; ok is false without a valid type.
func transferOf(e *element) (gfx.TransferFunc, bool) {
	t, _ := e.attr("type")
	table := func() []float32 {
		l, _ := numList(e, "tableValues")
		if len(l) > maxKernelLen {
			l = l[:maxKernelLen]
		}
		return l
	}
	switch t {
	case "identity":
		return gfx.TransferFunc{}, true
	case "table":
		return gfx.TransferFunc{Kind: gfx.TransferTable, Values: table()}, true
	case "discrete":
		return gfx.TransferFunc{Kind: gfx.TransferDiscrete, Values: table()}, true
	case "linear":
		return gfx.TransferFunc{Kind: gfx.TransferLinear, Slope: numAttr(e, "slope", 1), Intercept: numAttr(e, "intercept", 0)}, true
	case "gamma":
		return gfx.TransferFunc{Kind: gfx.TransferGamma, Amplitude: numAttr(e, "amplitude", 1),
			Exponent: numAttr(e, "exponent", 1), Offset: numAttr(e, "offset", 0)}, true
	}
	return gfx.TransferFunc{}, false
}

// convolveOf converts feConvolveMatrix.
func convolveOf(fe *element) gfx.FeConvolveMatrix {
	op := gfx.FeConvolveMatrix{OrderX: 3, OrderY: 3, TargetX: -1, TargetY: -1}
	if l, ok := numList(fe, "order"); ok && (len(l) == 1 || len(l) == 2) {
		x, y := l[0], l[len(l)-1]
		if x >= 1 && y >= 1 && x <= maxKernelLen && y <= maxKernelLen {
			op.OrderX, op.OrderY = int(x), int(y)
		}
	}
	if l, ok := numList(fe, "kernelMatrix"); ok && len(l) <= maxKernelLen {
		op.Kernel = l // a kernel too large stays empty: the primitive is a copy
	}
	op.Divisor = numAttr(fe, "divisor", 0)
	op.Bias = numAttr(fe, "bias", 0)
	if v, ok := fe.attr("targetX"); ok {
		if f, ok := parseNumber(v); ok {
			op.TargetX = int(min(max(f, -1), maxKernelLen))
		}
	}
	if v, ok := fe.attr("targetY"); ok {
		if f, ok := parseNumber(v); ok {
			op.TargetY = int(min(max(f, -1), maxKernelLen))
		}
	}
	switch v, _ := fe.attr("edgeMode"); v {
	case "none":
		op.Edge = gfx.EdgeNone
	case "wrap":
		op.Edge = gfx.EdgeWrap
	case "mirror":
		op.Edge = gfx.EdgeMirror
	}
	v, _ := fe.attr("preserveAlpha")
	op.PreserveAlpha = v == "true"
	return op
}

// lightOf returns the light source of a lighting primitive: its first
// feDistantLight, fePointLight or feSpotLight child.
func lightOf(fe *element) (gfx.LightSource, bool) {
	for _, ch := range fe.children {
		n := func(name string) float32 { return numAttr(ch, name, 0) }
		switch ch.tag {
		case "feDistantLight":
			return gfx.LightSource{Kind: gfx.LightDistant, Azimuth: n("azimuth"), Elevation: n("elevation")}, true
		case "fePointLight":
			return gfx.LightSource{Kind: gfx.LightPoint, X: n("x"), Y: n("y"), Z: n("z")}, true
		case "feSpotLight":
			l := gfx.LightSource{Kind: gfx.LightSpot, X: n("x"), Y: n("y"), Z: n("z"),
				PointsAtX: n("pointsAtX"), PointsAtY: n("pointsAtY"), PointsAtZ: n("pointsAtZ"),
				SpecularExponent: numAttr(ch, "specularExponent", 1)}
			if v, ok := ch.attr("limitingConeAngle"); ok {
				if f, ok := parseNumber(v); ok {
					l.LimitingConeAngle, l.HasCone = float32(f), true
				}
			}
			return l, true
		}
	}
	return gfx.LightSource{}, false
}

// Reference cycles through filters (usvg's CycleSearch): an element whose
// filter leads, through feImage, back to a filter being visited has its
// filter property ignored, and a feImage whose element leads back to one
// draws nothing. The search visits the resources in document order, like
// usvg, so the same reference of a cycle is the one cut.
const (
	cycleFilter uint8 = 1 << iota // the element's filter property
	cycleHref                     // the feImage's href
)

// filterCycles returns the references that close cycles.
func filterCycles(root *element, lookup func(string) *element) map[*element]uint8 {
	type ref struct {
		user   *element
		bit    uint8
		target *element
	}
	cycles := map[*element]uint8{}
	const inProgress, done = 1, 2
	state := map[*element]uint8{}
	// content returns the filter of e's href chain that has primitives.
	content := func(e *element) *element {
		if e.tag != "filter" {
			return e
		}
		seen := map[*element]bool{}
		for f := e; f != nil && f.tag == "filter" && !seen[f]; {
			if len(f.children) > 0 {
				return f
			}
			seen[f] = true
			href, ok := f.href()
			if !ok {
				break
			}
			id, ok := parseIRI(href)
			if !ok {
				break
			}
			f = lookup(id)
		}
		return e
	}
	pushRefs := func(n *element, out []ref) []ref {
		for _, it := range declsOf(n).filter {
			if it.fn != "url" {
				continue
			}
			if t := lookup(it.id); t != nil && t.tag == "filter" {
				out = append(out, ref{n, cycleFilter, t})
			}
		}
		if d := declsOf(n); d.has(pMask) && !d.inherits(pMask) {
			if t := lookup(d.mask); t != nil && t.tag == "mask" {
				out = append(out, ref{n, 0, t})
			}
		}
		return out
	}
	var contentDesc func(n *element, f func(*element))
	contentDesc = func(n *element, f func(*element)) {
		for _, ch := range n.children {
			switch ch.tag {
			case "clipPath", "mask", "pattern", "filter", "marker", "defs":
				continue
			case "symbol":
				if n.tag != "use" {
					continue
				}
			}
			f(ch)
			contentDesc(ch, f)
		}
	}
	graphic := map[string]bool{"circle": true, "ellipse": true, "image": true, "line": true, "path": true,
		"polygon": true, "polyline": true, "rect": true, "text": true, "use": true, "g": true, "switch": true, "svg": true}
	refsOf := func(n *element) []ref {
		var out []ref
		switch n.tag {
		case "clipPath":
		case "mask", "pattern", "marker":
			if d := declsOf(n); n.tag == "mask" && d.has(pMask) && !d.inherits(pMask) {
				if t := lookup(d.mask); t != nil && t.tag == "mask" {
					out = append(out, ref{n, 0, t})
				}
			}
			contentDesc(n, func(ch *element) { out = pushRefs(ch, out) })
		case "filter":
			var walk func(*element)
			walk = func(e *element) {
				for _, ch := range e.children {
					if ch.tag == "feImage" {
						if href, ok := ch.href(); ok {
							if id, ok := parseIRI(href); ok {
								if t := lookup(id); t != nil && graphic[t.tag] {
									out = append(out, ref{ch, cycleHref, t})
								}
							}
						}
					}
					walk(ch)
				}
			}
			walk(n)
		default:
			out = pushRefs(n, out)
			contentDesc(n, func(ch *element) { out = pushRefs(ch, out) })
		}
		return out
	}
	type frame struct {
		n    *element
		refs []ref
	}
	visit := func(start *element) {
		start = content(start)
		if state[start] != 0 {
			return
		}
		state[start] = inProgress
		stack := []frame{{start, refsOf(start)}}
		for len(stack) > 0 {
			top := &stack[len(stack)-1]
			if len(top.refs) == 0 {
				state[top.n] = done
				stack = stack[:len(stack)-1]
				continue
			}
			r := top.refs[0]
			top.refs = top.refs[1:]
			t := content(r.target)
			switch state[t] {
			case inProgress:
				cycles[r.user] |= r.bit
			case done:
			default:
				state[t] = inProgress
				stack = append(stack, frame{t, refsOf(t)})
			}
		}
	}
	hasImage := false
	var find func(*element)
	find = func(e *element) {
		hasImage = hasImage || e.tag == "feImage"
		for _, ch := range e.children {
			find(ch)
		}
	}
	if find(root); !hasImage {
		return nil
	}
	var walk func(*element)
	walk = func(e *element) {
		switch e.tag {
		case "clipPath", "mask", "pattern", "filter", "marker":
			visit(e)
		}
		for _, ch := range e.children {
			walk(ch)
		}
	}
	walk(root)
	return cycles
}
