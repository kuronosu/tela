package platform

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"testing"
)

// accessModel is a random tree that random edits change, and the updates
// that describe them (as core sends them: the nodes that changed, a
// parent whose children changed among them).
type accessModel struct {
	r      *rand.Rand
	nodes  map[AccessID]*AccessNode
	parent map[AccessID]AccessID
	next   AccessID
}

func newAccessModel(seed uint64) *accessModel {
	m := &accessModel{r: rand.New(rand.NewPCG(seed, 7)), nodes: map[AccessID]*AccessNode{}, parent: map[AccessID]AccessID{}, next: 1}
	root := m.add(0)
	root.Kind, root.Role = AccessRoot, ""
	for range 60 {
		m.add(m.pick())
	}
	return m
}

func (m *accessModel) add(parent AccessID) *AccessNode {
	id := m.next
	m.next++
	n := &AccessNode{ID: id, Kind: AccessElement, Role: "generic", Name: fmt.Sprint("n", id), Bounds: Rect{X: float32(m.r.IntN(50)), Y: float32(m.r.IntN(500)), W: 20, H: 10}}
	if m.contains(id) {
		n.States, n.Bounds.W, n.Bounds.H = AccessScrollable, 300, 300
	}
	m.nodes[id] = n
	if parent != 0 {
		p := m.nodes[parent]
		i := m.r.IntN(len(p.Children) + 1)
		p.Children = slices.Insert(slices.Clone(p.Children), i, id)
		m.parent[id] = parent
	}
	return n
}

// pick returns a random node.
func (m *accessModel) pick() AccessID {
	ids := make([]AccessID, 0, len(m.nodes))
	for id := range m.nodes {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids[m.r.IntN(len(ids))]
}

// inside reports whether id is a or below it.
func (m *accessModel) inside(id, a AccessID) bool {
	for ; id != 0; id = m.parent[id] {
		if id == a {
			return true
		}
	}
	return false
}

func (m *accessModel) removeSubtree(id AccessID) {
	for _, c := range m.nodes[id].Children {
		m.removeSubtree(c)
	}
	delete(m.nodes, id)
	delete(m.parent, id)
}

// contains reports whether node id is a scroll container of the model.
func (m *accessModel) contains(id AccessID) bool { return id%4 == 1 }

// scrollers gives every node its Scroller, the nearest container above it but
// for one in five, which goes to the next, and returns those it changes.
func (m *accessModel) scrollers() []AccessID {
	var changed []AccessID
	for id, n := range m.nodes {
		up, skip := m.parent[id], id%5 == 0
		for up != 0 && (skip || !m.contains(up)) {
			skip = skip && !m.contains(up)
			up = m.parent[up]
		}
		if n.Scroller != up {
			n.Scroller = up
			changed = append(changed, id)
		}
	}
	return changed
}

// scroll moves the content of a container, or gives it another height, and
// returns it, 0 for none.
func (m *accessModel) scroll() AccessID {
	id := m.pick()
	if !m.contains(id) {
		return 0
	}
	if n := m.nodes[id]; m.r.IntN(3) == 0 {
		n.Bounds.H = float32(m.r.IntN(200))
	} else {
		n.Origin.Y -= float32(1 + m.r.IntN(100))
	}
	return id
}

// bounds is where node id is in the window.
func (m *accessModel) bounds(id AccessID) Rect {
	r := m.nodes[id].Bounds
	for up := m.nodes[id].Scroller; up != 0; up = m.nodes[up].Scroller {
		r.X, r.Y = r.X+m.nodes[up].Origin.X, r.Y+m.nodes[up].Origin.Y
	}
	return r
}

// place is where node id is and whether it shows: some of it is in the window
// and in every container it moves with.
func (m *accessModel) place(id AccessID) AccessPlace {
	r := m.bounds(id)
	left, top, right, bottom := r.X, r.Y, r.X+r.W, r.Y+r.H
	clip := func(b Rect) {
		left, top, right, bottom = max(left, b.X), max(top, b.Y), min(right, b.X+b.W), min(bottom, b.Y+b.H)
	}
	clip(m.nodes[1].Bounds)
	for up := m.nodes[id].Scroller; up != 0; up = m.nodes[up].Scroller {
		clip(m.bounds(up))
	}
	if r.W == 0 || r.H == 0 {
		return AccessPlace{r, left <= right && top <= bottom}
	}
	return AccessPlace{r, left < right && top < bottom}
}

// edit changes the tree at random and returns the IDs of the nodes that
// changed.
func (m *accessModel) edit() []AccessID {
	var changed []AccessID
	for range 1 + m.r.IntN(4) {
		switch k := m.r.IntN(5); {
		case k == 0: // a new node, sometimes with a child
			p := m.pick()
			n := m.add(p)
			changed = append(changed, p, n.ID)
			if m.r.IntN(2) == 0 {
				changed = append(changed, m.add(n.ID).ID)
			}
		case k == 1: // a removal
			id := m.pick()
			if id == 1 {
				continue
			}
			p := m.parent[id]
			pn := m.nodes[p]
			pn.Children = slices.DeleteFunc(slices.Clone(pn.Children), func(c AccessID) bool { return c == id })
			m.removeSubtree(id)
			changed = append(changed, p)
		case k == 2: // a move
			id, to := m.pick(), m.pick()
			if id == 1 || m.inside(to, id) {
				continue
			}
			from := m.parent[id]
			fn := m.nodes[from]
			fn.Children = slices.DeleteFunc(slices.Clone(fn.Children), func(c AccessID) bool { return c == id })
			tn := m.nodes[to]
			tn.Children = slices.Insert(slices.Clone(tn.Children), m.r.IntN(len(tn.Children)+1), id)
			m.parent[id] = to
			changed = append(changed, from, to)
		case k == 3: // a reorder
			p := m.nodes[m.pick()]
			if len(p.Children) > 1 {
				p.Children = slices.Clone(p.Children)
				m.r.Shuffle(len(p.Children), func(i, j int) { p.Children[i], p.Children[j] = p.Children[j], p.Children[i] })
				changed = append(changed, p.ID)
			}
		default: // a new name
			id := m.pick()
			m.nodes[id].Name += "'"
			changed = append(changed, id)
		}
	}
	return changed
}

// update returns the update of the nodes ids (those still in the tree).
func (m *accessModel) update(ids []AccessID) AccessUpdate {
	u := AccessUpdate{Root: 1, Focus: 1}
	seen := map[AccessID]bool{}
	for _, id := range ids {
		if n := m.nodes[id]; n != nil && !seen[id] {
			seen[id] = true
			u.Nodes = append(u.Nodes, n.Clone())
		}
	}
	if m.r.IntN(4) == 0 {
		u.Focus = m.pick()
	}
	return u
}

// sameTrees fails unless a and b hold the same nodes and parents.
func sameTrees(t *testing.T, a, b *AccessTree) {
	t.Helper()
	if a.Len() != b.Len() || a.Root() != b.Root() || a.Focus() != b.Focus() {
		t.Fatalf("len %d root %d focus %d, full len %d root %d focus %d", a.Len(), a.Root(), a.Focus(), b.Len(), b.Root(), b.Focus())
	}
	b.Walk(func(n *AccessNode, _ int) bool {
		m, ok := a.Node(n.ID)
		if !ok || !m.Equal(n) {
			t.Fatalf("node %d: %+v, full %+v", n.ID, m, n)
		}
		pa, _ := a.Parent(n.ID)
		pb, _ := b.Parent(n.ID)
		if pa != pb {
			t.Fatalf("node %d: parent %d, full %d", n.ID, pa, pb)
		}
		return true
	})
}

// TestAccessTreeApplyIncremental: Apply, which follows the changed
// children lists, gives what a walk of the whole tree gives, with the
// same removed nodes, for random insertions, removals, moves, reorders
// and renames; the nodes an update does not name keep their pointers; and
// invalid updates fail with applyFull's error.
func TestAccessTreeApplyIncremental(t *testing.T) {
	for seed := range uint64(20) {
		m := newAccessModel(seed)
		all := make([]AccessID, 0, len(m.nodes))
		for id := range m.nodes {
			all = append(all, id)
		}
		m.scrollers()
		first := m.update(all)
		first.Focus = 1
		tree, _, err := (*AccessTree)(nil).Apply(&first)
		if err != nil {
			t.Fatal(err)
		}
		for step := range 200 {
			changed := append(m.edit(), m.scroll())
			changed = append(changed, m.scrollers()...)
			u := m.update(changed)
			got, removed, err := tree.Apply(&u)
			want, wremoved, werr := tree.applyFull(&u)
			if err != nil || werr != nil {
				t.Fatalf("seed %d step %d: %v, full %v", seed, step, err, werr)
			}
			sameTrees(t, got, want)
			slices.Sort(removed)
			slices.Sort(wremoved)
			if !slices.Equal(removed, wremoved) {
				t.Fatalf("seed %d step %d: removed %v, full %v", seed, step, removed, wremoved)
			}
			named := map[AccessID]bool{}
			for _, n := range u.Nodes {
				named[n.ID] = true
			}
			got.Walk(func(n *AccessNode, _ int) bool {
				if old, ok := tree.Node(n.ID); ok && !named[n.ID] && old != n {
					t.Fatalf("seed %d step %d: node %d, not in the update, has a new pointer", seed, step, n.ID)
				}
				return true
			})
			seen := map[AccessID]bool{}
			got.Moved(tree, slices.Collect(maps.Keys(named)), func(n *AccessNode, was, now AccessPlace) {
				if seen[n.ID] || named[n.ID] || was != tree.Place(n.ID) || now != got.Place(n.ID) {
					t.Fatalf("seed %d step %d: node %d moved from %v to %v, want %v and %v once", seed, step, n.ID, was, now, tree.Place(n.ID), got.Place(n.ID))
				}
				seen[n.ID] = true
			})
			for id := range m.nodes {
				if _, was := tree.Node(id); was && !named[id] && !seen[id] && tree.Place(id) != got.Place(id) {
					t.Fatalf("seed %d step %d: nothing said that node %d moved from %v to %v", seed, step, id, tree.Place(id), got.Place(id))
				}
				if p := got.Place(id); p != m.place(id) {
					t.Fatalf("seed %d step %d: node %d is at %v, want %v", seed, step, id, p, m.place(id))
				}
			}
			tree = got
		}
		// Invalid updates: a second parent, a cycle, an unknown child, a
		// focus outside the tree, a Scroller that is not around its node.
		root, _ := tree.Node(1)
		if len(root.Children) == 0 {
			continue
		}
		c := root.Children[0]
		cn, _ := tree.Node(c)
		twice := root.Clone()
		twice.Children = append(twice.Children, c)
		unknown := cn.Clone()
		unknown.Children = append(unknown.Children, 9999)
		cycle := cn.Clone()
		cycle.Children = append(cycle.Children, 1)
		below := root.Clone()
		below.Scroller = c
		for i, bad := range []AccessUpdate{
			{Root: 1, Focus: 1, Nodes: []AccessNode{twice}},
			{Root: 1, Focus: 1, Nodes: []AccessNode{unknown}},
			{Root: 1, Focus: 1, Nodes: []AccessNode{cycle}},
			{Root: 1, Focus: 9999},
			{Root: 1, Focus: 1, Nodes: []AccessNode{below}},
		} {
			_, _, err := tree.Apply(&bad)
			_, _, werr := tree.applyFull(&bad)
			if err == nil || werr == nil || err.Error() != werr.Error() {
				t.Errorf("seed %d, invalid update %d: %v, full %v", seed, i, err, werr)
			}
		}
	}
}

// TestAccessTreeWindow: where a node and its text are in the window, through a
// container in another, and that a scroll of either moves them without them in
// the update.
func TestAccessTreeWindow(t *testing.T) {
	text := FixedAccessText([]AccessLine{{End: 2, Rect: Rect{X: 5, Y: 300, W: 20, H: 10}}},
		[][]AccessChar{{{Start: 0, End: 1, Rect: Rect{X: 5, Y: 300, W: 10, H: 10}}, {Start: 1, End: 2, Rect: Rect{X: 15, Y: 300, W: 10, H: 10}}}})
	list := AccessNode{ID: 2, Kind: AccessElement, Role: "list", Scroller: 1, Bounds: Rect{X: 100, Y: 1000, W: 200, H: 100}, Origin: Point{X: 100, Y: 800}, Children: []AccessID{3}}
	u := AccessUpdate{Root: 1, Focus: 1, Nodes: []AccessNode{
		{ID: 1, Kind: AccessRoot, Bounds: Rect{W: 800, H: 600}, Origin: Point{Y: -900}, Children: []AccessID{2, 4}},
		list,
		{ID: 3, Kind: AccessText, Text: "ab", Scroller: 2, Bounds: Rect{X: 5, Y: 300, W: 20, H: 10}, Layout: text},
		{ID: 4, Kind: AccessElement, Role: "button", Bounds: Rect{X: 1, Y: 2, W: 3, H: 4}}, // fixed
	}}
	tree, _, err := (*AccessTree)(nil).Apply(&u)
	if err != nil {
		t.Fatal(err)
	}
	check := func(tree *AccessTree, id AccessID, want Rect) {
		t.Helper()
		if got := tree.Bounds(id); got != want {
			t.Errorf("node %d is at %v, want %v", id, got, want)
		}
	}
	check(tree, 1, Rect{W: 800, H: 600})
	check(tree, 2, Rect{X: 100, Y: 100, W: 200, H: 100})
	check(tree, 3, Rect{X: 105, Y: 200, W: 20, H: 10})
	check(tree, 4, Rect{X: 1, Y: 2, W: 3, H: 4})
	check(tree, 9, Rect{})
	check(nil, 1, Rect{})

	list.Origin.Y -= 120
	next, _, err := tree.Apply(&AccessUpdate{Root: 1, Focus: 1, Nodes: []AccessNode{list}})
	if err != nil {
		t.Fatal(err)
	}
	check(next, 2, Rect{X: 100, Y: 100, W: 200, H: 100})
	check(next, 3, Rect{X: 105, Y: 80, W: 20, H: 10})
	check(tree, 3, Rect{X: 105, Y: 200, W: 20, H: 10})

	l := next.Layout(3)
	if got := l.Lines(); len(got) != 1 || got[0].Rect != (Rect{X: 105, Y: 80, W: 20, H: 10}) {
		t.Errorf("lines %+v", got)
	}
	if got := l.Chars(0); len(got) != 2 || got[1].Rect != (Rect{X: 115, Y: 80, W: 10, H: 10}) {
		t.Errorf("characters %+v", got)
	}
	if c, _ := l.CharAt(2); c.Rect != (Rect{X: 125, Y: 80, H: 10}) {
		t.Errorf("the caret at the end is at %v", c.Rect)
	}
	if c, _ := l.CharAt(1); c.Rect != (Rect{X: 115, Y: 80, W: 10, H: 10}) {
		t.Errorf("the second character is at %v", c.Rect)
	}
	if got := l.RangeRects(0, 2); !slices.Equal(got, []Rect{{X: 105, Y: 80, W: 20, H: 10}}) {
		t.Errorf("the box of the text is %v", got)
	}
	if got := l.OffsetAt(120, 85); got != 1 {
		t.Errorf("the character at a point is %d", got)
	}
	if text.Lines()[0].Rect.Y != 300 || l.Equal(text) || !l.Equal(tree.Layout(3).Moved(Point{Y: -120})) {
		t.Error("the layout moved is not a layout of its own")
	}
	if next.Layout(4) != nil || next.Layout(9) != nil {
		t.Error("a layout of a node without one")
	}
}

// TestAccessTreePlaceClipped: a container that gets another size says what it
// shows now, also one that a user does not scroll (overflow: hidden) and whose
// content starts where the window does; a node that escapes it is not cut by it,
// and an empty one at the start of its content is there.
func TestAccessTreePlaceClipped(t *testing.T) {
	pane := AccessNode{ID: 2, Kind: AccessElement, Role: "generic", Bounds: Rect{W: 200, H: 100}, Children: []AccessID{3, 4, 5}}
	u := AccessUpdate{Root: 1, Focus: 1, Nodes: []AccessNode{
		{ID: 1, Kind: AccessRoot, Bounds: Rect{W: 400, H: 300}, Children: []AccessID{2}},
		pane,
		{ID: 3, Kind: AccessElement, Role: "status", Scroller: 2},
		{ID: 4, Kind: AccessElement, Role: "button", Scroller: 2, Bounds: Rect{X: 50, Y: 60, W: 20, H: 20}},
		{ID: 5, Kind: AccessElement, Role: "button", Bounds: Rect{X: 50, Y: 200, W: 20, H: 20}}, // fixed
	}}
	tree, _, err := (*AccessTree)(nil).Apply(&u)
	if err != nil {
		t.Fatal(err)
	}
	shows := func(tree *AccessTree, want ...AccessID) {
		t.Helper()
		var got []AccessID
		for id := range AccessID(5) {
			if tree.Place(id + 1).Shows {
				got = append(got, id+1)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%v show, want %v", got, want)
		}
	}
	change := func(from *AccessTree, n AccessNode, want ...AccessID) *AccessTree {
		t.Helper()
		next, _, err := from.Apply(&AccessUpdate{Root: 1, Focus: 1, Nodes: []AccessNode{n}})
		if err != nil {
			t.Fatal(err)
		}
		var got []AccessID
		next.Moved(from, []AccessID{n.ID}, func(n *AccessNode, was, now AccessPlace) { got = append(got, n.ID) })
		if !slices.Equal(got, want) {
			t.Errorf("%v moved, showed or hid, want %v", got, want)
		}
		return next
	}
	shows(tree, 1, 2, 3, 4, 5)
	if got := tree.Clip(4); got != (Rect{W: 200, H: 100}) {
		t.Errorf("the button can show in %v", got)
	}
	pane.Bounds.W = 40
	narrow := change(tree, pane, 4)
	shows(narrow, 1, 2, 3, 5)
	pane.Bounds, pane.Origin = Rect{X: 30, Y: 40, W: 200, H: 100}, Point{X: 30, Y: 40}
	moved := change(tree, pane, 3, 4)
	if got := moved.Bounds(3); got != (Rect{X: 30, Y: 40}) {
		t.Errorf("the empty element is at %v", got)
	}
	root := u.Nodes[0]
	root.Bounds.H = 70
	shows(change(tree, root, 5), 1, 2, 3, 4)
}

// accessBenchTree returns an update with a tree of about n nodes: a root,
// sections of groups of rows of 3 nodes.
func accessBenchTree(n int) AccessUpdate {
	u := AccessUpdate{Root: 1, Focus: 1}
	id := AccessID(1)
	newNode := func(role string) AccessID {
		id++
		u.Nodes = append(u.Nodes, AccessNode{ID: id, Kind: AccessElement, Role: role, Name: fmt.Sprint("node ", id)})
		return id
	}
	root := AccessNode{ID: 1, Kind: AccessRoot}
	for len(u.Nodes) < n {
		sec := newNode("group")
		var groups []AccessID
		for range 20 {
			g := newNode("list")
			var rows []AccessID
			for range 10 {
				r := newNode("listitem")
				a, b := newNode("checkbox"), newNode("button")
				i := slices.IndexFunc(u.Nodes, func(x AccessNode) bool { return x.ID == r })
				u.Nodes[i].Children = []AccessID{a, b}
				rows = append(rows, r)
			}
			i := slices.IndexFunc(u.Nodes, func(x AccessNode) bool { return x.ID == g })
			u.Nodes[i].Children = rows
			groups = append(groups, g)
		}
		i := slices.IndexFunc(u.Nodes, func(x AccessNode) bool { return x.ID == sec })
		u.Nodes[i].Children = groups
		root.Children = append(root.Children, sec)
	}
	u.Nodes = append([]AccessNode{root}, u.Nodes...)
	return u
}

// BenchmarkAccessTreeApplyChange10k applies a one-node change (a checked
// state) to a tree of about 10,000 nodes.
func BenchmarkAccessTreeApplyChange10k(b *testing.B) {
	first := accessBenchTree(10000)
	tree, _, err := (*AccessTree)(nil).Apply(&first)
	if err != nil {
		b.Fatal(err)
	}
	n, _ := tree.Node(5000)
	changes := [2]AccessUpdate{{Root: 1, Focus: 1, Nodes: []AccessNode{n.Clone()}}, {Root: 1, Focus: 1, Nodes: []AccessNode{n.Clone()}}}
	changes[1].Nodes[0].Checked = ToggleTrue
	b.ReportAllocs()
	b.ReportMetric(float64(tree.Len()), "nodes")
	i := 0
	for b.Loop() {
		tree, _, _ = tree.Apply(&changes[i&1])
		i++
	}
}

// BenchmarkAccessTreeApplyFull10k is the same change applied by a walk of
// the whole tree (ADR-246's Apply).
func BenchmarkAccessTreeApplyFull10k(b *testing.B) {
	first := accessBenchTree(10000)
	tree, _, err := (*AccessTree)(nil).Apply(&first)
	if err != nil {
		b.Fatal(err)
	}
	n, _ := tree.Node(5000)
	changes := [2]AccessUpdate{{Root: 1, Focus: 1, Nodes: []AccessNode{n.Clone()}}, {Root: 1, Focus: 1, Nodes: []AccessNode{n.Clone()}}}
	changes[1].Nodes[0].Checked = ToggleTrue
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		tree, _, _ = tree.applyFull(&changes[i&1])
		i++
	}
}
