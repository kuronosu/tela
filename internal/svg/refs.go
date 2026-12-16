// Copyright 2021 the Resvg Authors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// The search of cycles is ported from usvg 0.51.0's parser/svgtree/parse.rs
// (CycleSearch, references, for_each_content_descendant, push_references).
// See THIRD_PARTY.md.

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
// a copy is keyed by the chain of uses that made the copy, from the
// resource whose content holds it (cutKey): every copy is cut separately,
// as usvg's copies are, also the copies under one use reached through
// different outer uses. The conversion keys its lookups the same way: the
// content of a marker, pattern or mask starts a new chain (conv.instBase).
// The chains are as many as the uses followed, which the copies budget
// bounds. Elements with display="none" are not followed (usvg does not
// draw them either).

// cutKey is an element of the document (chain 0), or its copy at the end
// of a chain of use instances (cutSet.chainOf).
type cutKey struct {
	chain int32
	e     *element
}

// chainLink is a use whose instance is inside the copy made by chain
// parent (0: in the document or a resource's content).
type chainLink struct {
	parent int32
	use    *element
}

// cutSet holds the cut references and the chains of use instances that
// key them. It is read only once refCycles has made it.
type cutSet struct {
	m      map[cutKey]uint8
	chains map[chainLink]int32
}

// chainOf returns the chain of the uses of inst (outermost first) when e
// is in the copy made by its innermost use, else 0. A chain refCycles did
// not meet holds no cut: -1, unless add interns it.
func (s *cutSet) chainOf(e *element, inst []instFrame, add bool) int32 {
	if instUse(e, inst) == nil {
		return 0
	}
	id := int32(0)
	for _, f := range inst {
		l := chainLink{id, f.use}
		n, ok := s.chains[l]
		if !ok {
			if !add {
				return -1
			}
			n = int32(len(s.chains) + 1)
			s.chains[l] = n
		}
		id = n
	}
	return id
}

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
// root, by element; nil when it has no pattern, marker or mask.
func (c *conv) refCycles(root *element) *cutSet {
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
	set := &cutSet{m: map[cutKey]uint8{}, chains: map[chainLink]int32{}}
	cuts := set.m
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
		k := cutKey{set.chainOf(n, inst, true), n}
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
		k := cutKey{set.chainOf(n, inst, true), n}
		st := c.styleOf(n)
		var anc ancestry
		if k.chain != 0 {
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
					out = append(out, ref{cutKey{0, n}, cutClipPath, t})
				}
			}
			contentDesc(n, nil, func(ch *element, inst []instFrame) {
				if d := declsOf(ch); d.has(pClipPath) && !d.inherits(pClipPath) {
					if t := link(d.clipPath, "clipPath"); t != nil {
						out = append(out, ref{cutKey{set.chainOf(ch, inst, true), ch}, cutClipPath, t})
					}
				}
			})
		case "mask":
			if d := declsOf(n); d.has(pMask) && !d.inherits(pMask) {
				if t := link(d.mask, "mask"); t != nil {
					out = append(out, ref{cutKey{0, n}, cutMask, t})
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
	return set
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
