// Copyright 2018 the Resvg Authors
// Copyright 2022 the SVG Types Authors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Ported from usvg 0.51.0: the angles of markers at the vertices of a path
// (parser/marker.rs: calc_vertex_angles, start_tangent, end_tangent,
// calc_angle, get_subpath_start, get_prev_vertex) and the paths of a rect
// and an ellipse whose vertices they mark (parser/shapes.rs); from svgtypes
// 0.16.2, parsePaintOrder (paint_order.rs). See THIRD_PARTY.md.

package svg

import (
	"math"
	"strings"

	"github.com/kuronosu/tela/internal/gfx"
)

// Paint order (SVG 2, section 13.6, as svgtypes parses it).
const (
	orderFill uint8 = iota
	orderStroke
	orderMarkers
)

// parsePaintOrder parses paint-order. Like svgtypes it never fails: a
// value it cannot read is the default order (fill, stroke, markers).
var defaultOrder = [3]uint8{orderFill, orderStroke, orderMarkers}

func parsePaintOrder(s string) ([3]uint8, bool) {
	def := defaultOrder
	order := def
	f := strings.Fields(s)
	if len(f) > 3 {
		return def, true
	}
	for count, name := range f {
		var k uint8
		switch name {
		case "normal":
			return def, true
		case "fill":
			k = orderFill
		case "stroke":
			k = orderStroke
		case "markers":
			k = orderMarkers
		default:
			return def, true
		}
		i := -1
		for j := count; j < 3; j++ {
			if order[j] == k {
				i = j
			}
		}
		if i < 0 {
			return def, true
		}
		// Move k to position count, keeping the others in order.
		copy(order[count+1:i+1], order[count:i])
		order[count] = k
	}
	return order, true
}

// Markers (SVG 2, section 11.6, as usvg places them).
//
// A shape's markers are converted with the shape: for marker-start,
// marker-mid and marker-end (inherited properties; the marker shorthand
// only in CSS), the referenced marker's content is converted once, in the
// marker's place in the source tree, and instanced at each vertex of the
// shape's path, which usvg takes from its own geometry (markerGeometry):
// arcs split as kurbo splits them, a rect's corners and an ellipse's
// quarters as arcs. An instance is translated to the vertex, rotated by
// orient (auto: the bisector of the incoming and outgoing directions, as
// usvg's calc_vertex_angles; auto-start-reverse turns the start marker
// around), scaled by the stroke width (markerUnits) and the viewBox's
// scale, translated by -refX, -refY, and clipped to the marker's
// viewport unless overflow is visible. Markers draw after the shape's
// fill and stroke unless paint-order says otherwise, never inside a clip
// path, and not when the shape is hidden.

// markerSeg is a segment of usvg's marker path: quads became cubics.
type markerSeg struct {
	verb       gfx.Verb // MoveTo, LineTo, CubicTo or Close
	c1, c2, pt gfx.Point
}

// markerGeometry returns the path of the shape element e as usvg builds it
// for markers.
func (c *conv) markerGeometry(e *element, st *style, vp viewport, path gfx.Path) gfx.Path {
	l := func(name string, ax axis) float32 { return c.lengthAttr(e, name, ax, vp, st, 0) }
	arc := func(p *gfx.Path, cx, cy, rx, ry float32, t float64, end gfx.Point) {
		n := kurboArcs(float64(rx), float64(ry), math.Pi/2)
		ellipseArcN(p, float64(cx), float64(cy), float64(rx), float64(ry), 0, 1, t, math.Pi/2, end, n)
	}
	switch e.tag {
	case "path":
		d, _ := e.attr("d")
		return markerPathData(d)
	case "rect":
		r, rx, ry, ok := c.rectGeometry(e, st, vp)
		if !ok || rx <= 0 || ry <= 0 {
			return path
		}
		x, y, x1, y1 := r.X0, r.Y0, r.X1, r.Y1
		var p gfx.Path
		p.MoveTo(gfx.Pt(x+rx, y))
		p.LineTo(gfx.Pt(x1-rx, y))
		arc(&p, x1-rx, y+ry, rx, ry, -math.Pi/2, gfx.Pt(x1, y+ry))
		p.LineTo(gfx.Pt(x1, y1-ry))
		arc(&p, x1-rx, y1-ry, rx, ry, 0, gfx.Pt(x1-rx, y1))
		p.LineTo(gfx.Pt(x+rx, y1))
		arc(&p, x+rx, y1-ry, rx, ry, math.Pi/2, gfx.Pt(x, y1-ry))
		p.LineTo(gfx.Pt(x, y+ry))
		arc(&p, x+rx, y+ry, rx, ry, math.Pi, gfx.Pt(x+rx, y))
		p.Close()
		return p
	case "circle", "ellipse":
		r := path.Bounds()
		rx, ry := r.Width()/2, r.Height()/2
		cx, cy := l("cx", axisX), l("cy", axisY)
		var p gfx.Path
		p.MoveTo(gfx.Pt(cx+rx, cy))
		ends := [4]gfx.Point{{X: cx, Y: cy + ry}, {X: cx - rx, Y: cy}, {X: cx, Y: cy - ry}, {X: cx + rx, Y: cy}}
		for q, end := range ends {
			arc(&p, cx, cy, rx, ry, float64(q)*(math.Pi/2), end)
		}
		p.Close()
		return p
	}
	return path
}

// markerSegs returns the segments of p for markers.
func markerSegs(p gfx.Path) []markerSeg {
	var out []markerSeg
	var prev, start gfx.Point
	for el := range p.Elements() {
		switch el.Verb {
		case gfx.MoveTo:
			out = append(out, markerSeg{verb: gfx.MoveTo, pt: el.Pts[0]})
			prev, start = el.Pts[0], el.Pts[0]
		case gfx.LineTo:
			out = append(out, markerSeg{verb: gfx.LineTo, pt: el.Pts[0]})
			prev = el.Pts[0]
		case gfx.QuadTo:
			q, e := el.Pts[0], el.Pts[1]
			third := func(a, b float32) float32 { return (a + b*2) / 3 }
			out = append(out, markerSeg{verb: gfx.CubicTo,
				c1: gfx.Pt(third(prev.X, q.X), third(prev.Y, q.Y)), c2: gfx.Pt(third(e.X, q.X), third(e.Y, q.Y)), pt: e})
			prev = e
		case gfx.CubicTo:
			out = append(out, markerSeg{verb: gfx.CubicTo, c1: el.Pts[0], c2: el.Pts[1], pt: el.Pts[2]})
			prev = el.Pts[2]
		case gfx.Close:
			out = append(out, markerSeg{verb: gfx.Close})
			prev = start
		}
	}
	return out
}

// samePoint compares within 4 units in the last place, as usvg.
func samePoint(a, b gfx.Point) bool { return ulpsEq(a.X, b.X) && ulpsEq(a.Y, b.Y) }

func ulpsEq(a, b float32) bool {
	if a == b {
		return true
	}
	ia, ib := int64(int32(math.Float32bits(a))), int64(int32(math.Float32bits(b)))
	if (ia < 0) != (ib < 0) {
		return false
	}
	d := ia - ib
	return d >= -4 && d <= 4
}

// subpathStart returns the point of the MoveTo before segment idx.
func subpathStart(segs []markerSeg, idx int) gfx.Point {
	for i := idx - 1; i >= 0; i-- {
		if segs[i].verb == gfx.MoveTo {
			return segs[i].pt
		}
	}
	return gfx.Point{}
}

func prevVertex(segs []markerSeg, idx int) gfx.Point {
	if s := segs[idx-1]; s.verb != gfx.Close {
		return s.pt
	}
	return subpathStart(segs, idx)
}

type tangent struct {
	a, b gfx.Point
	ok   bool
}

func startTangent(segs []markerSeg, idx int) tangent {
	var towards [3]gfx.Point
	switch s := segs[idx]; s.verb {
	case gfx.MoveTo:
		return tangent{}
	case gfx.LineTo:
		towards = [3]gfx.Point{s.pt, s.pt, s.pt}
	case gfx.CubicTo:
		towards = [3]gfx.Point{s.c1, s.c2, s.pt}
	case gfx.Close:
		p := subpathStart(segs, idx)
		towards = [3]gfx.Point{p, p, p}
	}
	from := prevVertex(segs, idx)
	for _, p := range towards {
		if !samePoint(from, p) {
			return tangent{from, p, true}
		}
	}
	return tangent{}
}

func endTangent(segs []markerSeg, idx int) tangent {
	var to gfx.Point
	var from [3]gfx.Point
	switch s := segs[idx]; s.verb {
	case gfx.MoveTo:
		return tangent{}
	case gfx.LineTo:
		to = s.pt
		p := prevVertex(segs, idx)
		from = [3]gfx.Point{p, p, p}
	case gfx.CubicTo:
		to = s.pt
		from = [3]gfx.Point{s.c2, s.c1, prevVertex(segs, idx)}
	case gfx.Close:
		to = subpathStart(segs, idx)
		p := prevVertex(segs, idx)
		from = [3]gfx.Point{p, p, p}
	}
	for _, p := range from {
		if !samePoint(p, to) {
			return tangent{p, to, true}
		}
	}
	return tangent{}
}

// bisector is usvg's calc_angle, in degrees.
func bisector(in, out tangent) float32 {
	norm := func(r float64) float64 {
		v := math.Mod(r, 2*math.Pi)
		if v < 0 {
			v += 2 * math.Pi
		}
		return v
	}
	angle := func(t tangent) float64 {
		r := math.Atan2(float64(t.b.Y-t.a.Y), float64(t.b.X-t.a.X))
		if math.IsNaN(r) {
			return 0
		}
		return norm(r)
	}
	ia, oa := angle(in), angle(out)
	d := (oa - ia) / 2
	a := ia + d
	if math.Abs(d) > math.Pi/2 {
		a -= math.Pi
	}
	return float32(norm(a) * 180 / math.Pi)
}

// vertexAngles is usvg's calc_vertex_angles: the orientation of an auto
// marker at each segment's end.
func vertexAngles(segs []markerSeg) []float32 {
	n := len(segs)
	preceding := make([]tangent, n)
	var last tangent
	for i := range segs {
		if segs[i].verb == gfx.MoveTo {
			last = tangent{}
			continue
		}
		preceding[i] = last
		if t := endTangent(segs, i); t.ok {
			last = t
		}
	}
	following := make([]tangent, n)
	var next tangent
	for i := n - 1; i >= 0; i-- {
		if segs[i].verb == gfx.MoveTo {
			next = tangent{}
			continue
		}
		following[i] = next
		if t := startTangent(segs, i); t.ok {
			next = t
		}
	}
	or := func(ts ...tangent) tangent {
		for _, t := range ts {
			if t.ok {
				return t
			}
		}
		return tangent{}
	}
	startDir := func(i int) tangent { return or(startTangent(segs, i), preceding[i], following[i]) }
	endDir := func(i int) tangent { return or(endTangent(segs, i), following[i], preceding[i]) }
	angles := make([]float32, n)
	for start := 0; start < n; {
		end := start + 1
		for end < n && segs[end].verb != gfx.MoveTo {
			end++
		}
		closed := segs[end-1].verb == gfx.Close
		for i := start; i < end; i++ {
			pre, fol := -1, -1
			if closed && (segs[i].verb == gfx.MoveTo || segs[i].verb == gfx.Close) {
				pre, fol = end-1, start+1
			} else {
				if i > start {
					pre = i
				}
				if i+1 < end {
					fol = i + 1
				}
			}
			var in, out tangent
			if pre >= 0 {
				in = endDir(pre)
			}
			if fol >= 0 && fol < n {
				out = startDir(fol)
			}
			switch {
			case in.ok && out.ok:
				angles[i] = bisector(in, out)
			case in.ok:
				angles[i] = bisector(in, in)
			case out.ok:
				angles[i] = bisector(out, out)
			}
		}
		start = end
	}
	return angles
}

// parseOrient parses orient: auto (1), auto-start-reverse (2), or an
// angle in degrees (0; invalid: 0 degrees).
func parseOrient(s string) (kind int, deg float32) {
	s = strings.TrimSpace(s)
	switch s {
	case "auto":
		return 1, 0
	case "auto-start-reverse":
		return 2, 0
	}
	v, i, ok := scanNumber(s, 0)
	if !ok {
		return 0, 0
	}
	switch rest := s[i:]; rest {
	case "", "deg":
	case "grad":
		v = v * 180 / 200
	case "rad":
		v = v * 180 / math.Pi
	case "turn":
		v *= 360
	default:
		return 0, 0
	}
	return 0, float32(v)
}

// shapeMarkers converts the markers of the shape element e, whose path
// is sh.path, into a group of instances; nil when it has none.
func (c *conv) shapeMarkers(e *element, st *style, sh *shape, vp viewport, cut uint8) *node {
	if st.hidden {
		return nil
	}
	anc := c.ancestry(e)
	var refs [3]*element
	any := false
	for i, p := range markerProps {
		if cut&(cutMarkerStart<<i) == 0 {
			refs[i] = c.markerRef(anc, p)
			any = any || refs[i] != nil
		}
	}
	if !any {
		return nil
	}
	segs := markerSegs(c.markerGeometry(e, st, vp, sh.path))
	if len(segs) < 2 {
		return nil
	}
	sw := strokeStyle(st, vp).Width
	ctx := c.shapeContext(st, sh, cut)
	g := &node{kind: kindGroup, opacity: 1, ctxRoot: true}
	for k, m := range refs {
		if m == nil || c.active[m] {
			continue
		}
		c.markerInstances(m, k, segs, sw, ctx, vp, g)
		if c.err != nil {
			return nil
		}
	}
	if len(g.children) == 0 {
		return nil
	}
	g.deps = depsOf(g)
	c.chargeLayer(g, gfx.Rect{})
	return g
}

// markerInstances appends the instances of marker m for kind k (start,
// mid, end) to g.
func (c *conv) markerInstances(m *element, k int, segs []markerSeg, strokeWidth float32, ctx *ctxPaints, vp viewport, g *node) {
	scale := strokeWidth
	if v, _ := m.attr("markerUnits"); v == "userSpaceOnUse" {
		scale = 1
	} else if !(scale > 0) {
		return
	}
	mst := c.styleOf(m)
	l := func(name string, ax axis, def float32) float32 {
		return c.lengthAttr(m, name, ax, vp, mst, def)
	}
	refX, refY := l("refX", axisX, 0), l("refY", axisY, 0)
	w, h := l("markerWidth", axisX, 3), l("markerHeight", axisY, 3)
	if !(w > 0 && h > 0) {
		return
	}
	vbT := gfx.Identity
	if v, ok := m.attr("viewBox"); ok {
		if vb, ok := parseViewBox(v); ok && !vb.Empty() {
			a := defaultAspect
			if pa, ok := m.attr("preserveAspectRatio"); ok {
				if pa, ok := parseAspect(pa); ok {
					a = pa
				}
			}
			vbT = viewBoxTransform(vb, gfx.Rect{X1: w, Y1: h}, a)
		}
	}
	var clip gfx.Rect
	hasClip := !mst.overflowVisible
	if d := declsOf(m); d.has(pOverflow) && d.inherits(pOverflow) {
		// usvg takes inherit from the parent's own declaration, else
		// visible.
		hasClip = false
		if m.parent != nil {
			if pd := declsOf(m.parent); pd.has(pOverflow) && !pd.inherits(pOverflow) {
				hasClip = !pd.overflowVisible
			}
		}
	}
	if hasClip {
		inv, ok := vbT.Invert()
		if !ok {
			return
		}
		clip = inv.TransformRect(gfx.Rect{X1: w, Y1: h})
	}
	orient, deg := 0, float32(0)
	if v, ok := m.attr("orient"); ok {
		orient, deg = parseOrient(v)
	}
	var angles []float32
	if orient != 0 {
		angles = vertexAngles(segs)
	}
	// The content, once for every instance.
	saved := c.ctx
	c.ctx = ctx
	c.active[m] = true
	sx, sy := float32(math.Hypot(float64(vbT[0]), float64(vbT[1]))), float32(math.Hypot(float64(vbT[2]), float64(vbT[3])))
	before := c.spent
	var content []node
	c.addWork(m.size)
	c.under(gfx.Scale(float32(sx*scale), float32(sy*scale)), func() {
		c.resourceContent(func() { content = c.children(m, mst, vp) })
	})
	delete(c.active, m)
	c.ctx = saved
	if len(content) == 0 {
		return
	}
	// What one instance takes to draw: its nodes, the markers, masks and
	// images in it included.
	size := c.spent.minus(before)
	placed := 0
	place := func(p gfx.Point, idx int) {
		if c.err != nil {
			return
		}
		if placed++; placed > 1 && !c.charge(size, 1, 1) || !c.count() {
			return
		}
		a := deg
		switch {
		case orient == 2 && idx == 0:
			a = float32(math.Mod(float64(angles[idx])+180, 360))
		case orient != 0:
			a = angles[idx]
		}
		t := gfx.Translate(p.X, p.Y)
		if !ulpsEq(a, 0) {
			t = t.Mul(rotateDeg(a))
		}
		t = t.Mul(gfx.Scale(float32(sx*scale), float32(sy*scale))).Mul(gfx.Translate(-refX, -refY))
		inst := node{kind: kindGroup, opacity: 1, t: t, hasT: true, children: content, clipRect: clip, hasClipRect: hasClip}
		inst.deps = depsOf(&inst)
		c.chargeLayer(&inst, gfx.Rect{})
		g.children = append(g.children, inst)
	}
	switch k {
	case 0:
		if segs[0].verb == gfx.MoveTo {
			place(segs[0].pt, 0)
		}
	case 1:
		for i := 1; i < len(segs)-1; i++ {
			if segs[i].verb != gfx.Close {
				place(segs[i].pt, i)
			}
		}
	case 2:
		i := len(segs) - 1
		switch segs[i].verb {
		case gfx.LineTo, gfx.CubicTo:
			place(segs[i].pt, i)
		case gfx.Close:
			place(subpathStart(segs, i), i)
		}
	}
}

// paintOrder returns the paint-order of e.
func (c *conv) paintOrder(e *element) [3]uint8 {
	v, _, _ := c.ancestry(e).find(tPaintOrder)
	o, _ := parsePaintOrder(v)
	return o
}
