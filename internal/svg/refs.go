package svg

// Reference cycles through patterns and markers (usvg's CycleSearch).
//
// A pattern's content may paint with the pattern, a marker's content may
// draw the marker, directly or through other patterns, markers, masks and
// clip paths. usvg finds the references that close such cycles before it
// converts anything: it visits the resources in document order, depth
// first, and a reference to a resource being visited is cut (its user
// draws as if the property were not set). refCycles does the same, so the
// same reference of a cycle is the one cut. What the search cannot see (a
// use instance, which shares its elements with the original) is stopped
// at conversion by conv.active: an element of a use instance is the
// original element, while usvg copies it, so a cycle through a use may be
// cut one step later than usvg cuts it. Elements with display="none" are
// not followed (usvg does not draw them either).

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
func (c *conv) refCycles(root *element) map[*element]uint8 {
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
		user   *element
		bit    uint8
		target *element
	}
	cuts := map[*element]uint8{}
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
	ownLinks := func(n *element, out []ref) []ref {
		d := declsOf(n)
		if d.has(pClipPath) && !d.inherits(pClipPath) {
			if t := link(d.clipPath, "clipPath"); t != nil {
				out = append(out, ref{n, cutClipPath, t})
			}
		}
		if d.has(pMask) && !d.inherits(pMask) {
			if t := link(d.mask, "mask"); t != nil {
				out = append(out, ref{n, cutMask, t})
			}
		}
		return out
	}
	pushRefs := func(n *element, out []ref) []ref {
		out = ownLinks(n, out)
		st := c.styleOf(n)
		for i, pd := range [2]*paintDecl{&st.fill, &st.stroke} {
			if pd.kind == paintURL {
				if t := link(pd.id, "pattern"); t != nil {
					out = append(out, ref{n, cutFill << i, t})
				}
			}
		}
		if isShapeTag(n.tag) {
			inClip := false
			for a := n.parent; a != nil; a = a.parent {
				inClip = inClip || a.tag == "clipPath"
			}
			if !inClip {
				anc := c.ancestry(n)
				for i, p := range markerProps {
					if t := c.markerRef(anc, p); t != nil {
						out = append(out, ref{n, cutMarkerStart << i, t})
					}
				}
			}
		}
		return out
	}
	var contentDesc func(n *element, f func(*element))
	contentDesc = func(n *element, f func(*element)) {
		for _, ch := range n.children {
			if isResource(ch) || ch.tag == "defs" || (ch.tag == "symbol" && n.tag != "use") || declsOf(ch).displayNone {
				continue
			}
			f(ch)
			contentDesc(ch, f)
		}
	}
	refsOf := func(n *element) []ref {
		var out []ref
		switch n.tag {
		case "clipPath":
			if d := declsOf(n); d.has(pClipPath) && !d.inherits(pClipPath) {
				if t := link(d.clipPath, "clipPath"); t != nil {
					out = append(out, ref{n, cutClipPath, t})
				}
			}
			contentDesc(n, func(ch *element) {
				if d := declsOf(ch); d.has(pClipPath) && !d.inherits(pClipPath) {
					if t := link(d.clipPath, "clipPath"); t != nil {
						out = append(out, ref{ch, cutClipPath, t})
					}
				}
			})
		case "mask":
			if d := declsOf(n); d.has(pMask) && !d.inherits(pMask) {
				if t := link(d.mask, "mask"); t != nil {
					out = append(out, ref{n, cutMask, t})
				}
			}
			contentDesc(n, func(ch *element) { out = pushRefs(ch, out) })
		case "pattern", "marker":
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
