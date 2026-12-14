package svg

// Reference cycles through patterns and markers (usvg's CycleSearch).
//
// A pattern's content may paint with the pattern, a marker's content may
// draw the marker, directly or through other patterns, markers, masks and
// clip paths. usvg finds the references that close such cycles before it
// converts anything: it visits the resources in document order, depth
// first, and a reference to a resource being visited is cut (its user
// draws as if the property were not set). refCycles does the same, so the
// same reference of a cycle is the one cut. usvg copies the target of a
// use into it; refCycles follows a use into its target too, and a cut in
// a copy is keyed by the use (cutKey): the copies of one target under
// different uses are cut separately, as usvg's copies are (the copies
// under one use reached through different outer uses share their cuts).
// Elements with display="none" are not followed (usvg does not draw them
// either).

// cutKey is an element of the document, or its copy in the instance of a
// use (the innermost one).
type cutKey struct{ use, e *element }

const (
	cutFill uint8 = 1 << iota // the element's fill
	cutStroke
	cutMarkerStart
	cutMarkerMid
	cutMarkerEnd
	cutClipPath
	cutMask
)

var markerProps = [3]tprop{tMarkerStart, tMarkerMid, tMarkerEnd}

// isShapeTag reports the elements that take markers.
func isShapeTag(tag string) bool {
	switch tag {
	case "path", "rect", "circle", "ellipse", "line", "polyline", "polygon":
		return true
	}
	return false
}

// markerRef returns the marker that property p of e (inherited) refers
// to, or nil.
func (c *conv) markerRef(a ancestry, p tprop) *element {
	v, _, ok := a.find(p)
	if !ok || v == "none" {
		return nil
	}
	id, _, ok := scanFuncIRI(v)
	if !ok {
		return nil
	}
	if m := c.lookup(id); m != nil && m.tag == "marker" {
		return m
	}
	return nil
}

// refCycles returns the cut references of the document whose root is
// root, by element; nil when it has no pattern or marker.
func (c *conv) refCycles(root *element) map[cutKey]uint8 {
	has := false
	var find func(*element)
	find = func(e *element) {
		has = has || e.tag == "pattern" || e.tag == "marker" || e.tag == "mask"
		for _, ch := range e.children {
			if !has {
				find(ch)
			}
		}
	}
	if find(root); !has {
		return nil
	}
	type ref struct {
		user   cutKey
		bit    uint8
		target *element
	}
	cuts := map[cutKey]uint8{}
	const inProgress, done = 1, 2
	state := map[*element]uint8{}
	// content returns the pattern of e's href chain whose children are
	// used (usvg's with_content).
	content := func(e *element) *element {
		if e.tag != "pattern" {
			return e
		}
		chain, ok := c.patChain(e)
		if !ok {
			return e
		}
		if p := patContent(chain); p != nil {
			return p
		}
		return e
	}
	isResource := func(e *element) bool {
		switch e.tag {
		case "clipPath", "mask", "pattern", "marker", "filter":
			return true
		}
		return false
	}
	link := func(id, tag string) *element {
		if t := c.lookup(id); t != nil && t.tag == tag {
			return t
		}
		return nil
	}
	ownLinks := func(n *element, inst []instFrame, out []ref) []ref {
		d := declsOf(n)
		k := cutKey{instUse(n, inst), n}
		if d.has(pClipPath) && !d.inherits(pClipPath) {
			if t := link(d.clipPath, "clipPath"); t != nil {
				out = append(out, ref{k, cutClipPath, t})
			}
		}
		if d.has(pMask) && !d.inherits(pMask) {
			if t := link(d.mask, "mask"); t != nil {
				out = append(out, ref{k, cutMask, t})
			}
		}
		return out
	}
	pushRefs := func(n *element, inst []instFrame, out []ref) []ref {
		out = ownLinks(n, inst, out)
		k := cutKey{instUse(n, inst), n}
		st := c.styleOf(n)
		var anc ancestry
		if k.use != nil {
			// Paint is inherited from the use (styleOf follows the
			// original parents).
			anc = ancestryIn(n, inst)
			s := *c.styleOf(anc[len(anc)-1])
			for i := len(anc) - 2; i >= 0; i-- {
				s = cascade(declsOf(anc[i]), &s, false)
			}
			st = &s
		}
		for i, pd := range [2]*paintDecl{&st.fill, &st.stroke} {
			if pd.kind == paintURL {
				if t := link(pd.id, "pattern"); t != nil {
					out = append(out, ref{k, cutFill << i, t})
				}
			}
		}
		if isShapeTag(n.tag) {
			if anc == nil {
				anc = ancestryIn(n, inst)
			}
			inClip := false
			for _, a := range anc[1:] {
				inClip = inClip || a.tag == "clipPath"
			}
			if !inClip {
				for i, p := range markerProps {
					if t := c.markerRef(anc, p); t != nil {
						out = append(out, ref{k, cutMarkerStart << i, t})
					}
				}
			}
		}
		return out
	}
	// contentDesc calls f for the drawn descendants of n, following a use
	// into a copy of its target as usvg does (inst are the uses being
	// followed, innermost last).
	// copies bounds the elements visited in use copies, like the render
	// nodes of the conversion (a document past it fails to convert).
	copies := maxNodes
	var contentDesc func(n *element, inst []instFrame, f func(*element, []instFrame))
	contentDesc = func(n *element, inst []instFrame, f func(*element, []instFrame)) {
		if len(inst) > 0 {
			if copies -= len(n.children); copies < 0 {
				return
			}
		}
		for _, ch := range n.children {
			if isResource(ch) || ch.tag == "defs" || (ch.tag == "symbol" && n.tag != "use") || declsOf(ch).displayNone {
				continue
			}
			f(ch, inst)
			contentDesc(ch, inst, f)
			if ch.tag == "use" && len(inst) < maxRefChain {
				t := c.useTarget(ch, inst)
				if t == nil || isResource(t) || t.tag == "defs" || declsOf(t).displayNone {
					continue
				}
				in := append(inst[:len(inst):len(inst)], instFrame{t, ch})
				f(t, in)
				contentDesc(t, in, f)
			}
		}
	}
	refsOf := func(n *element) []ref {
		var out []ref
		switch n.tag {
		case "clipPath":
			if d := declsOf(n); d.has(pClipPath) && !d.inherits(pClipPath) {
				if t := link(d.clipPath, "clipPath"); t != nil {
					out = append(out, ref{cutKey{nil, n}, cutClipPath, t})
				}
			}
			contentDesc(n, nil, func(ch *element, inst []instFrame) {
				if d := declsOf(ch); d.has(pClipPath) && !d.inherits(pClipPath) {
					if t := link(d.clipPath, "clipPath"); t != nil {
						out = append(out, ref{cutKey{instUse(ch, inst), ch}, cutClipPath, t})
					}
				}
			})
		case "mask":
			if d := declsOf(n); d.has(pMask) && !d.inherits(pMask) {
				if t := link(d.mask, "mask"); t != nil {
					out = append(out, ref{cutKey{nil, n}, cutMask, t})
				}
			}
			contentDesc(n, nil, func(ch *element, inst []instFrame) { out = pushRefs(ch, inst, out) })
		case "pattern", "marker":
			contentDesc(n, nil, func(ch *element, inst []instFrame) { out = pushRefs(ch, inst, out) })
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
				cuts[r.user] |= r.bit
			case done:
			default:
				state[t] = inProgress
				stack = append(stack, frame{t, refsOf(t)})
			}
		}
	}
	var walk func(*element)
	walk = func(e *element) {
		switch e.tag {
		case "clipPath", "mask", "pattern", "marker":
			visit(e)
		}
		for _, ch := range e.children {
			walk(ch)
		}
	}
	walk(root)
	return cuts
}

// useTarget returns the element a use refers to when it draws an instance
// of it: not one of its ancestors (in the tree of instances inst), nor a
// use whose target is being instantiated (usvg's recursion checks).
func (c *conv) useTarget(u *element, inst []instFrame) *element {
	href, _ := u.href()
	id, ok := parseIRI(href)
	if !ok {
		return nil
	}
	t := c.lookup(id)
	if t == nil {
		return nil
	}
	for _, a := range ancestryIn(u, inst) {
		if a == t {
			return nil
		}
	}
	for _, f := range inst {
		if f.target == t {
			return nil
		}
	}
	return t
}
