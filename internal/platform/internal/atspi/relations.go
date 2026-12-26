//go:build linux

package atspi

import (
	"cmp"
	"slices"

	"github.com/kuronosu/tela/internal/platform"
)

// Relations (Accessible.GetRelationSet): aria-controls, aria-labelledby (and
// the labels of a control), aria-describedby and aria-errormessage, each with
// its reverse on the node named (Core-AAM 1.2's relations; the pairs are
// Chromium's kIntListRelations).
//
// The node a relation names may not be exposed. A label or an error is
// often a container that only lays out its text, which view.go leaves out:
// the relation then goes to the texts exposed in its place, as the label
// an AT should not read twice is that text. One that is not in the tree, or
// whose text is part of a larger object, has no relation.
//
// Nothing in AT-SPI says that relations changed. Orca keeps them until
// object:attributes-changed (its default script clears its caches of the
// source), which is what the bridge sends (events.go).

// backref says that exposed node from names a node in a relation, whose
// reverse is kind.
type backref struct {
	kind uint32
	from platform.AccessID
}

func compareBackrefs(a, b backref) int {
	return cmp.Or(cmp.Compare(a.kind, b.kind), cmp.Compare(a.from, b.from))
}

// eachRelation calls f with each node that n names in a relation and the
// kind of its reverse.
func eachRelation(n *platform.AccessNode, f func(reverse uint32, to platform.AccessID)) {
	if n == nil {
		return
	}
	if n.Controls != 0 {
		f(relationControlledBy, n.Controls)
	}
	for _, id := range n.LabelledBy {
		f(relationLabelFor, id)
	}
	if by := describedBy(n); by != 0 {
		f(relationDescriptionFor, by)
	}
	if n.ErrorMessage != 0 {
		f(relationErrorFor, n.ErrorMessage)
	}
}

// relate changes the relations of exposed node id from those of was to
// those of is (nil: none).
func (b *viewBuilder) relate(id platform.AccessID, was, is *platform.AccessNode) {
	if was != nil && is != nil && was.Controls == is.Controls && was.DescribedBy == is.DescribedBy &&
		was.ErrorMessage == is.ErrorMessage && slices.Equal(was.LabelledBy, is.LabelledBy) {
		return
	}
	eachRelation(was, func(kind uint32, to platform.AccessID) { b.refer(to, backref{kind, id}, false) })
	eachRelation(is, func(kind uint32, to platform.AccessID) { b.refer(to, backref{kind, id}, true) })
}

// refer adds r to the relations that name node to, or removes it.
func (b *viewBuilder) refer(to platform.AccessID, r backref, on bool) {
	list, _ := b.refs.Get(uint64(to))
	i, found := slices.BinarySearchFunc(list, r, compareBackrefs)
	switch {
	case on && !found:
		list = slices.Insert(slices.Clone(list), i, r)
	case !on && found:
		list = slices.Delete(slices.Clone(list), i, i+1)
	default:
		return
	}
	if b.old != nil {
		b.related = append(b.related, to)
	}
	if len(list) == 0 {
		b.refs.Delete(uint64(to))
	} else {
		b.refs.Set(uint64(to), list)
	}
}

// relatives is one relation of a node: its kind and the exposed nodes.
type relatives struct {
	kind uint32
	ids  []platform.AccessID
}

// relationsOf returns the relations of exposed node x, only those with a
// node.
func (v *view) relationsOf(x *vnode) []relatives {
	var out []relatives
	add := func(kind uint32, id platform.AccessID) {
		if id == x.n.ID {
			return // an element that names itself among others
		}
		i := slices.IndexFunc(out, func(r relatives) bool { return r.kind == kind })
		if i < 0 {
			i = len(out)
			out = append(out, relatives{kind: kind})
		}
		if !slices.Contains(out[i].ids, id) {
			out[i].ids = append(out[i].ids, id)
		}
	}
	if c := x.n.Controls; c != 0 && v.get(c) != nil {
		add(relationControllerFor, c)
	}
	for _, id := range x.n.LabelledBy {
		v.eachExposed(id, func(id platform.AccessID) { add(relationLabelledBy, id) })
	}
	v.eachExposed(describedBy(x.n), func(id platform.AccessID) { add(relationDescribedBy, id) })
	v.eachExposed(x.n.ErrorMessage, func(id platform.AccessID) { add(relationErrorMessage, id) })
	v.eachReferrer(x.n.ID, func(r backref) { add(r.kind, r.from) })
	return out
}

// eachExposed calls f with the exposed nodes that stand for node id in a
// relation: itself, else the texts exposed in place of an ignored one.
func (v *view) eachExposed(id platform.AccessID, f func(platform.AccessID)) {
	if id == 0 {
		return
	}
	if v.get(id) != nil {
		f(id)
		return
	}
	n, ok := v.tree.Node(id)
	if !ok || !n.Ignored() {
		return
	}
	for _, c := range n.Children {
		if cn, ok := v.tree.Node(c); ok && (cn.Kind == platform.AccessText || cn.Ignored()) {
			v.eachExposed(c, f)
		}
	}
}

// eachReferrer calls f with the relations that name node id, the reverse of
// eachExposed: its own and, for a text or an ignored node, those of the
// ignored nodes around it. Controls names a node itself alone.
func (v *view) eachReferrer(id platform.AccessID, f func(backref)) {
	list, _ := v.refs.Get(uint64(id))
	for _, r := range list {
		f(r)
	}
	n, ok := v.tree.Node(id)
	if !ok || n.Kind != platform.AccessText && !n.Ignored() {
		return
	}
	for p, _ := v.tree.Parent(id); p != 0; p, _ = v.tree.Parent(p) {
		if pn, _ := v.tree.Node(p); !pn.Ignored() {
			return
		}
		list, _ := v.refs.Get(uint64(p))
		for _, r := range list {
			if r.kind != relationControlledBy {
				f(r)
			}
		}
	}
}

// relationsChanged returns the exposed nodes, of those in both views, whose
// relations differ from old to v, given what updateView says of them.
func (v *view) relationsChanged(old *view, ch viewChanges) []platform.AccessID {
	seen := map[platform.AccessID]bool{}
	var out []platform.AccessID
	check := func(id platform.AccessID) {
		if seen[id] {
			return
		}
		seen[id] = true
		o, x := old.get(id), v.get(id)
		if o == nil || x == nil {
			return
		}
		if !slices.EqualFunc(old.relationsOf(o), v.relationsOf(x), func(a, b relatives) bool {
			return a.kind == b.kind && slices.Equal(a.ids, b.ids)
		}) {
			out = append(out, id)
		}
	}
	for _, id := range ch.touched {
		check(id)
	}
	for _, id := range ch.related {
		for _, w := range [...]*view{old, v} {
			named := false
			w.eachReferrer(id, func(r backref) {
				named = true
				check(r.from)
			})
			if named {
				w.eachExposed(id, check)
			}
		}
	}
	return out
}
