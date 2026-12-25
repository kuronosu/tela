//go:build linux

package atspi

import (
	"maps"

	"github.com/kuronosu/tela/internal/platform"
)

// attributesChanged returns the exposed nodes, of those in both views, whose
// attributes or relations differ from old to v, given what updateView says of
// them. libatspi keeps the attributes of an object until the app says that
// they changed. A node's attributes change without it in the update when they
// come from its live region or from its table.
func (v *view) attributesChanged(old *view, ch viewChanges) []platform.AccessID {
	seen := map[platform.AccessID]bool{}
	var out []platform.AccessID
	asked := old.asked()
	check := func(id platform.AccessID) {
		o, x := old.get(id), v.get(id)
		if o == nil || x == nil || seen[id] {
			return
		}
		// Whoever read the place of a row or a cell asked for its table.
		var ot, xt *tableInfo
		table := old.tableOf(o.n)
		if ot = asked[table]; ot != nil || table == 0 {
			xt = v.table(v.tableOf(x.n))
		}
		if !maps.Equal(old.attributesIn(o.n, ot), v.attributesIn(x.n, xt)) {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, id := range ch.touched {
		o, x := old.get(id), v.get(id)
		if o == nil || x == nil || o.n == x.n {
			continue
		}
		check(id)
		if o.n.Live != x.n.Live || (o.n.States^x.n.States)&(platform.AccessAtomic|platform.AccessBusy) != 0 {
			v.eachBelow(x, func(y *vnode) {
				if y.n.LiveRoot == id {
					check(y.n.ID)
				}
			})
		}
	}
	if v.tables != old.tables {
		// moved checks what is at another place of t than of o, or not in o.
		none := &tableInfo{AccessTable: &platform.AccessTable{}}
		moved := func(t, o *tableInfo) {
			if t == nil {
				t = none
			}
			if o == nil {
				o = none
			}
			for i, r := range t.Rows {
				if j, ok := o.index[r.ID]; !ok || i != j || r != o.Rows[j] {
					check(r.ID)
				}
			}
			for _, c := range t.Cells {
				if oc, _ := o.Cell(c.ID); oc != c {
					check(c.ID)
				}
			}
		}
		for id, o := range asked {
			t := v.table(id)
			check(id)
			moved(t, o)
			moved(o, t)
		}
		for _, id := range ch.touched { // the new tables, with rows of before
			if x := v.get(id); x != nil && isTable(x.n) && (old.get(id) == nil || !isTable(old.get(id).n)) {
				moved(v.table(id), nil)
			}
		}
	}
	for _, id := range v.relationsChanged(old, ch) {
		if !seen[id] {
			out = append(out, id)
		}
	}
	return out
}

// eachBelow calls f with the exposed nodes below x, in order.
func (v *view) eachBelow(x *vnode, f func(*vnode)) {
	for _, id := range x.children {
		if c := v.get(id); c != nil {
			f(c)
			v.eachBelow(c, f)
		}
	}
}
