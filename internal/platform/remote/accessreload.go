package remote

import (
	"slices"

	"github.com/kuronosu/tela/internal/platform"
)

// The accessibility tree of a real window across reloads (ADR-387).
//
// The host keeps the tree that the real window's bridge has. The first
// update of a build that takes the window over has its whole tree: the host
// finds its nodes in the old one (match), gives those it finds the IDs they
// have there, and sends the bridge what differs. So a screen reader stays
// where it was, and hears of a reload what changed.

// accessHost is the accessibility tree of a real window as its bridge has it.
// UI thread.
type accessHost struct {
	tree *platform.AccessTree
	// owner is the child window that the tree is of (nil before one sent
	// it). It may not be the window's active one yet.
	owner *childWin
	// real has the IDs in the tree of the owner's nodes that were found in
	// the tree of an earlier build, child the reverse. The others have the
	// owner's serial (accessShift).
	real, child map[platform.AccessID]platform.AccessID
	// held are the actions that wait for the tree of the active child.
	held []heldAction
}

// heldAction is an action with the node it is for, of the tree of owner.
type heldAction struct {
	e     platform.AccessActionEvent
	node  *platform.AccessNode
	owner *childWin
}

// hold returns e with its node; ok is false when the tree does not have it.
func (a *accessHost) hold(e platform.AccessActionEvent) (it heldAction, ok bool) {
	n, ok := a.tree.Node(e.Node)
	return heldAction{e: e, node: n, owner: a.owner}, ok
}

// toReal returns the ID in the tree of node id of the owner.
func (a *accessHost) toReal(id platform.AccessID) platform.AccessID {
	if r, ok := a.real[id]; ok {
		return r
	}
	return platform.AccessID(a.owner.c.serial<<accessShift) | id
}

// toChild returns the owner's ID of node id of the tree; ok is false for a
// node of another build.
func (a *accessHost) toChild(id platform.AccessID) (_ platform.AccessID, ok bool) {
	if c, ok := a.child[id]; ok {
		return c, true
	}
	return id & (1<<accessShift - 1), uint64(id)>>accessShift == a.owner.c.serial
}

// updateAccess gives the real window rw the update u of its active child
// window cw.
func (h *Host) updateAccess(rw *realWin, cw *childWin, u platform.AccessUpdate) {
	a := &rw.acc
	swap := a.owner != cw
	if swap {
		if a.tree != nil && len(u.Nodes) == 1 && u.Nodes[0].Bounds == (platform.Rect{}) {
			return // the root of a window without a frame: its content follows
		}
		cw.accessSynced = true
		a.owner, a.real, a.child = cw, nil, nil
	}
	if old := a.tree; swap && old != nil {
		fresh := u.Clone()
		a.match(&u)
		mapAccess(&u, a.toReal)
		u.Nodes = slices.DeleteFunc(u.Nodes, func(n platform.AccessNode) bool {
			o, ok := old.Node(n.ID)
			return ok && o.Equal(&n)
		})
		if t, _, err := old.Apply(&u); err == nil {
			a.tree = t
		} else { // no node keeps its ID
			a.tree, a.real, a.child, u = nil, nil, nil, fresh
			mapAccess(&u, a.toReal)
			a.tree, _, _ = a.tree.Apply(&u)
		}
	} else {
		mapAccess(&u, a.toReal)
		// A tree that cannot take an update stays as it is, as the bridge's.
		a.tree, _, _ = a.tree.Apply(&u)
	}
	rw.w.SetAccessibility(u)
	if held := a.held; swap && held != nil {
		a.held = nil
		for _, it := range held {
			h.accessAction(rw, it)
		}
	}
}

// accessAction sends action it to the active child window of rw, now or once
// it sent its tree.
func (h *Host) accessAction(rw *realWin, it heldAction) {
	a, cw := &rw.acc, rw.active
	switch {
	case cw == nil || !rw.access || rw.closed:
		return
	case a.owner != cw:
		a.held = append(a.held, it)
		return
	case it.owner != cw && !a.find(&it):
		return
	}
	none := platform.AccessTextRange{}
	ids := []*platform.AccessID{&it.e.Node}
	if r := &it.e.Range; *r != none {
		if it.owner != cw {
			return // of the text of an earlier build
		}
		ids = append(ids, &r.Anchor.Node, &r.Focus.Node)
	}
	for _, id := range ids {
		child, ok := a.toChild(*id)
		if !ok {
			return
		}
		*id = child
	}
	h.deliver(cw, it.e)
}

// find looks for the node of it, of an earlier build, in the tree: the one
// with its ID, role and name, else the only one with its role and name.
func (a *accessHost) find(it *heldAction) bool {
	like := func(n *platform.AccessNode) bool {
		return n.Kind == it.node.Kind && n.Role == it.node.Role && accessLabel(n) == accessLabel(it.node)
	}
	if n, ok := a.tree.Node(it.e.Node); ok && like(n) {
		return true
	}
	if accessLabel(it.node) == "" {
		return false
	}
	var found []platform.AccessID
	a.tree.Walk(func(n *platform.AccessNode, _ int) bool {
		if like(n) {
			found = append(found, n.ID)
		}
		return true
	})
	if len(found) != 1 {
		return false
	}
	it.e.Node = found[0]
	return true
}

// accessLabel returns the name of an element, or the text of a text.
func accessLabel(n *platform.AccessNode) string {
	if n.Kind == platform.AccessText {
		return n.Text
	}
	return n.Name
}

// accessSig is what two nodes that may be the same have alike.
type accessSig struct {
	kind             platform.AccessKind
	role, label, key string
}

// The passes of match over the children of two nodes that are the same: what
// a node must have alike, from the most to the least; ok is false for a node
// that the pass leaves out.
var accessPasses = [...]func(n *platform.AccessNode) (_ accessSig, ok bool){
	func(n *platform.AccessNode) (accessSig, bool) {
		return accessSig{n.Kind, n.Role, accessLabel(n), n.Key}, true
	},
	// Moved in the code.
	func(n *platform.AccessNode) (accessSig, bool) {
		return accessSig{n.Kind, n.Role, accessLabel(n), ""}, accessLabel(n) != ""
	},
	// Renamed.
	func(n *platform.AccessNode) (accessSig, bool) {
		return accessSig{n.Kind, n.Role, "", n.Key}, n.Key != ""
	},
	// A text that changed, a container without a name.
	func(n *platform.AccessNode) (accessSig, bool) {
		return accessSig{n.Kind, n.Role, "", ""}, n.Kind == platform.AccessText || n.Name == ""
	},
}

// match finds the nodes of u, the whole tree of the owner with its IDs, in the
// tree and fills real and child: the root is the root, and the children of a
// node found are looked for among those that it had, by accessPasses; then a
// node that is elsewhere is found by its role and name, when no other has them.
func (a *accessHost) match(u *platform.AccessUpdate) {
	a.real, a.child = map[platform.AccessID]platform.AccessID{}, map[platform.AccessID]platform.AccessID{}
	news := make(map[platform.AccessID]*platform.AccessNode, len(u.Nodes))
	for i := range u.Nodes {
		news[u.Nodes[i].ID] = &u.Nodes[i]
	}
	type pair struct{ old, new *platform.AccessNode }
	var todo []pair
	same := func(o, n *platform.AccessNode) {
		a.real[n.ID], a.child[o.ID] = o.ID, n.ID
		todo = append(todo, pair{o, n})
	}
	children := func() {
		for len(todo) > 0 {
			p := todo[len(todo)-1]
			todo = todo[:len(todo)-1]
			for _, sig := range accessPasses {
				olds := map[accessSig][]*platform.AccessNode{}
				for _, id := range p.old.Children {
					if o, _ := a.tree.Node(id); a.child[id] == 0 {
						if s, ok := sig(o); ok {
							olds[s] = append(olds[s], o)
						}
					}
				}
				if len(olds) == 0 {
					continue
				}
				for _, id := range p.new.Children {
					n := news[id]
					if n == nil || a.real[id] != 0 {
						continue
					}
					if s, ok := sig(n); ok && len(olds[s]) > 0 {
						same(olds[s][0], n)
						olds[s] = olds[s][1:]
					}
				}
			}
		}
	}
	oldRoot, _ := a.tree.Node(a.tree.Root())
	if n := news[u.Root]; n != nil && oldRoot != nil {
		same(oldRoot, n)
	}
	children()

	// What moved to another container.
	type place struct {
		n    *platform.AccessNode
		many bool
	}
	count := func(m map[accessSig]place, n *platform.AccessNode) {
		if l := accessLabel(n); l != "" {
			s := accessSig{n.Kind, n.Role, l, ""}
			_, twice := m[s]
			m[s] = place{n, twice}
		}
	}
	olds, moved := map[accessSig]place{}, map[accessSig]place{}
	a.tree.Walk(func(o *platform.AccessNode, _ int) bool {
		if a.child[o.ID] == 0 {
			count(olds, o)
		}
		return true
	})
	for i := range u.Nodes {
		if n := &u.Nodes[i]; a.real[n.ID] == 0 {
			count(moved, n)
		}
	}
	for i := range u.Nodes { // in the order of the tree, so that containers go first
		n := &u.Nodes[i]
		s := accessSig{n.Kind, n.Role, accessLabel(n), ""}
		if o, ok := olds[s]; ok && !o.many && moved[s].n == n && !moved[s].many && a.child[o.n.ID] == 0 && a.real[n.ID] == 0 {
			same(o.n, n)
			children()
		}
	}
}
