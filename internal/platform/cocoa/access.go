package cocoa

import (
	"image/color"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/idmap"
	"github.com/kuronosu/tela/internal/utf16x"
)

// The OS-independent half of the NSAccessibility bridge (ADR-246):
// which nodes the bridge exposes and how they nest, the mapping of ARIA
// roles onto AXRole and AXSubrole (W3C Core-AAM 1.2's AXAPI column), the
// values, the text ranges in UTF-16, which NSAccessibility methods apply
// to a node, and the notifications an update posts. access_darwin.go
// answers AppKit from these. See "Accessibility" in doc.go.

// axTree is a window's accessibility tree as the bridge exposes it: the
// platform tree and, computed per update, the structure AppKit sees. It
// is immutable once built, like the AccessTree it wraps, but for asked, which
// has a lock: any thread may ask. Successive trees share what did not change (a
// persistent map, ADR-277): updateAXTree makes the next one from an update's
// changes.
type axTree struct {
	tree *platform.AccessTree
	// ents holds the root's entry and one for each exposed node: its
	// exposed parent (the nearest ancestor that is exposed, or the root,
	// the content view) and its exposed children, in order (the children
	// of ignored nodes take their place, and the children of a node whose
	// children are presentational are hidden). A node is exposed when it
	// has an entry, the root apart.
	ents idmap.Map[axEntry]
	// lost are the nodes exposed in the tree this one was made from and
	// not in this one; full reports a tree built in full, which has none
	// (lostSince compares in full).
	lost []platform.AccessID
	full bool

	asked struct {
		sync.Mutex
		tables map[platform.AccessID]*platform.AccessTable
		titles map[platform.AccessID][]platform.AccessID // nil until asked
	}
}

// axEntry is the exposed structure of a node.
type axEntry struct {
	up   platform.AccessID
	kids []platform.AccessID
	// leaf: the node's children are presentational (hidden).
	leaf bool
}

// newAXTree computes what the bridge exposes of t (nil for the empty
// tree).
func newAXTree(t *platform.AccessTree) *axTree {
	b := &axBuild{t: t, m: &idmap.Builder[axEntry]{}}
	if root, ok := t.Node(t.Root()); ok {
		b.m.Set(uint64(root.ID), axEntry{})
		b.region(root.ID, root)
	}
	return &axTree{tree: t, ents: b.m.Map(), full: true}
}

// axBuild makes an axTree's entries.
type axBuild struct {
	t *platform.AccessTree
	m *idmap.Builder[axEntry]
	// In an update: old is the tree it starts from, seeds the nodes whose
	// exposed children it must find again, done those it found again, lost
	// the nodes no longer exposed.
	old   *axTree
	seeds map[platform.AccessID]bool
	done  map[platform.AccessID]bool
	lost  map[platform.AccessID]bool
}

// set records the entry of exposed node id.
func (b *axBuild) set(id platform.AccessID, e axEntry) {
	if b.lost != nil {
		delete(b.lost, id)
	}
	b.m.Set(uint64(id), e)
}

// unexpose forgets node id's entry, if it has one.
func (b *axBuild) unexpose(id platform.AccessID) {
	if _, ok := b.m.Get(uint64(id)); ok {
		b.m.Delete(uint64(id))
		if b.lost != nil {
			b.lost[id] = true
		}
	}
}

// region finds the exposed children of k (the root or an exposed node,
// node n) through its ignored descendants, or hides its descendants when
// its children are presentational.
func (b *axBuild) region(k platform.AccessID, n *platform.AccessNode) {
	if b.done != nil {
		b.done[k] = true
	}
	e, _ := b.m.Get(uint64(k))
	e.leaf = k != b.t.Root() && childrenPresentational(n)
	if e.leaf {
		e.kids = nil
		b.m.Set(uint64(k), e)
		b.hide(n)
		return
	}
	var kids []platform.AccessID
	var walk func(n *platform.AccessNode)
	walk = func(n *platform.AccessNode) {
		for _, c := range n.Children {
			cn, ok := b.t.Node(c)
			if !ok {
				continue
			}
			if cn.Ignored() {
				b.unexpose(c)
				walk(cn)
				continue
			}
			b.child(c, cn, k)
			kids = append(kids, c)
		}
	}
	walk(n)
	e.kids = kids
	b.m.Set(uint64(k), e)
}

// child exposes c (node cn) below k: in an update, an exposed node that
// keeps its presentational state and is not a seed keeps its children.
func (b *axBuild) child(c platform.AccessID, cn *platform.AccessNode, k platform.AccessID) {
	o, had := b.m.Get(uint64(c))
	e := axEntry{up: k, leaf: childrenPresentational(cn)}
	if b.old != nil && had && o.leaf == e.leaf && !b.seeds[c] {
		e.kids = o.kids
		b.set(c, e)
		return
	}
	b.set(c, e)
	b.region(c, cn)
}

// hide forgets the entries of the descendants of n.
func (b *axBuild) hide(n *platform.AccessNode) {
	for _, c := range n.Children {
		if cn, ok := b.t.Node(c); ok {
			b.unexpose(c)
			b.hide(cn)
		}
	}
}

// updateAXTree returns the exposed structure of t made from old, that of
// the tree an update turned into t, which held the nodes changed and
// removed the nodes removed: only the children of the exposed nodes they
// reach are found again. old's tree must have t's root.
func updateAXTree(old *axTree, t *platform.AccessTree, changed, removed []platform.AccessID) *axTree {
	b := &axBuild{t: t, m: idmap.NewBuilder(old.ents), old: old,
		seeds: map[platform.AccessID]bool{}, done: map[platform.AccessID]bool{}, lost: map[platform.AccessID]bool{}}
	// The seeds: a changed node that is not ignored (its children may
	// differ) and the nearest ancestor of each changed node that is not
	// ignored (the changed node may be its exposed child, or lift its
	// children into it).
	for _, id := range changed {
		n, ok := t.Node(id)
		if !ok {
			continue
		}
		if !n.Ignored() {
			b.seeds[id] = true
		}
		for p, _ := t.Parent(id); p != 0; p, _ = t.Parent(p) {
			if pn, _ := t.Node(p); !pn.Ignored() {
				b.seeds[p] = true
				break
			}
		}
	}
	root := t.Root()
	for _, id := range removed {
		if id != root {
			b.unexpose(id)
		}
	}
	order := make([]platform.AccessID, 0, len(b.seeds))
	depth := make(map[platform.AccessID]int, len(b.seeds))
	for id := range b.seeds {
		order = append(order, id)
		d := 0
		for p, _ := t.Parent(id); p != 0; p, _ = t.Parent(p) {
			d++
		}
		depth[id] = d
	}
	// Ancestors first: a seed found again inside another's children is
	// done with it.
	slices.SortFunc(order, func(a, c platform.AccessID) int {
		if d := depth[a] - depth[c]; d != 0 {
			return d
		}
		return int(a) - int(c)
	})
	for _, id := range order {
		if b.done[id] {
			continue
		}
		n, _ := t.Node(id)
		if id == root {
			b.region(root, n)
			continue
		}
		hidden := false
		for p, _ := t.Parent(id); p != 0 && !hidden; p, _ = t.Parent(p) {
			pn, _ := t.Node(p)
			hidden = p != root && childrenPresentational(pn)
		}
		if hidden {
			b.unexpose(id)
			b.hide(n)
			continue
		}
		if _, exposed := b.m.Get(uint64(id)); !exposed {
			continue // only a seed's region exposes a node anew
		}
		b.region(id, n)
	}
	v := &axTree{tree: t, ents: b.m.Map()}
	for id := range b.lost {
		v.lost = append(v.lost, id)
	}
	slices.Sort(v.lost)
	return v
}

// lostSince returns the nodes exposed in old (the tree v was made from)
// that v does not expose, in ID order.
func (v *axTree) lostSince(old *axTree) []platform.AccessID {
	if !v.full {
		return v.lost
	}
	var lost []platform.AccessID
	if old != nil {
		old.ents.Range(func(k uint64, _ axEntry) bool {
			if id := platform.AccessID(k); id != old.root() && !v.exposed(id) {
				lost = append(lost, id)
			}
			return true
		})
	}
	slices.Sort(lost)
	return lost
}

// root returns the root's ID (0 for the empty tree).
func (v *axTree) root() platform.AccessID { return v.tree.Root() }

// exposed reports whether node id has an element of its own.
func (v *axTree) exposed(id platform.AccessID) bool {
	if id == v.root() {
		return false
	}
	_, ok := v.ents.Get(uint64(id))
	return ok
}

// up returns the exposed parent of exposed node id (the root for one at
// the top), 0 for a node that is not exposed.
func (v *axTree) up(id platform.AccessID) platform.AccessID {
	if !v.exposed(id) {
		return 0
	}
	e, _ := v.ents.Get(uint64(id))
	return e.up
}

// kids returns the exposed children of the root or of exposed node id.
func (v *axTree) kids(id platform.AccessID) []platform.AccessID {
	e, _ := v.ents.Get(uint64(id))
	return e.kids
}

// node returns the exposed node id, or nil.
func (v *axTree) node(id platform.AccessID) *platform.AccessNode {
	if !v.exposed(id) {
		return nil
	}
	n, _ := v.tree.Node(id)
	return n
}

// exposedAncestor returns id when it is exposed, else its nearest exposed
// ancestor, else the root: the element that stands for id.
func (v *axTree) exposedAncestor(id platform.AccessID) platform.AccessID {
	root := v.root()
	for id != 0 && id != root && !v.exposed(id) {
		id, _ = v.tree.Parent(id)
	}
	if id == 0 {
		return root
	}
	return id
}

// focus returns the element with the focus: that of the focused node (its
// exposed ancestor), or the active descendant that one names, as Chromium
// and WebKit answer AXFocusedUIElement (VoiceOver follows no other
// attribute while the arrows move in a combobox); the root when no element
// has the focus.
func (v *axTree) focus() platform.AccessID {
	f := v.exposedAncestor(v.tree.Focus())
	if a := v.activeDescendant(f); a != 0 {
		return a
	}
	return f
}

// activeDescendant returns the element that exposed node id names with
// aria-activedescendant, 0 when there is none in the tree.
func (v *axTree) activeDescendant(id platform.AccessID) platform.AccessID {
	n := v.node(id)
	if n == nil || n.ActiveDescendant == 0 {
		return 0
	}
	if ids := v.stand([]platform.AccessID{n.ActiveDescendant}); len(ids) > 0 {
		return ids[0]
	}
	return 0
}

// stand returns the elements that stand for the nodes ids that a relation
// names: a node's own, or for one that is ignored (a layout div with the
// text of an error) the elements it leaves in its place. A node that is
// not in the tree, or whose element is hidden, has none.
func (v *axTree) stand(ids []platform.AccessID) []platform.AccessID {
	var out []platform.AccessID
	for _, id := range ids {
		if v.exposed(id) {
			out = append(out, id)
		} else if n, ok := v.tree.Node(id); ok && n.Ignored() {
			out = append(out, v.stand(n.Children)...)
		}
	}
	return out
}

// one is the list of a relation to one node, 0 for none.
func one(id platform.AccessID) []platform.AccessID {
	if id == 0 {
		return nil
	}
	return []platform.AccessID{id}
}

// titleElement returns AXTitleUIElement of n, 0 for none: the static text
// that names it on the screen. As in Chromium it is only for a control with
// a single label (VoiceOver ignores it on others), and not for a checkbox,
// switch or radio button; the element then has no AXDescription, so the
// name is not said twice. The label is one text that is the whole name:
// for any other, the name stays the element's own.
func (v *axTree) titleElement(n *platform.AccessNode) platform.AccessID {
	if n.Name == "" || len(n.LabelledBy) != 1 || n.Pressed != platform.ToggleUnset {
		return 0
	}
	switch n.Role {
	case "button", "combobox", "listbox", "searchbox", "slider", "spinbutton", "textbox":
	default:
		return 0
	}
	var title platform.AccessID
	texts := 0
	text := func(c *platform.AccessNode) bool {
		if c.Kind == platform.AccessText {
			if name := strings.Join(strings.Fields(c.Text), " "); name != "" {
				if texts++; name == n.Name {
					title = c.ID
				}
			}
		}
		return texts < 2
	}
	for _, id := range v.stand(n.LabelledBy) {
		if l := v.node(id); text(l) {
			v.walk(id, text)
		}
	}
	if texts != 1 {
		return 0
	}
	return title
}

// titleFor returns AXServesAsTitleForUIElements of n, the controls whose
// AXTitleUIElement it is, in tree order.
func (v *axTree) titleFor(n *platform.AccessNode) []platform.AccessID {
	if n.Kind != platform.AccessText {
		return nil
	}
	v.asked.Lock()
	defer v.asked.Unlock()
	if v.asked.titles == nil {
		v.asked.titles = map[platform.AccessID][]platform.AccessID{}
		v.walk(v.root(), func(c *platform.AccessNode) bool {
			if t := v.titleElement(c); t != 0 {
				v.asked.titles[t] = append(v.asked.titles[t], c.ID)
			}
			return true
		})
	}
	return v.asked.titles[n.ID]
}

// label returns AXDescription, the name of n, "" when another attribute has
// it: AXTitleUIElement, or the AXValue of an option.
func (v *axTree) label(n *platform.AccessNode) string {
	if n.Role == "option" || v.titleElement(n) != 0 {
		return ""
	}
	return n.Name
}

// hitTest returns the deepest exposed node under from (an exposed node or
// the root) whose bounds contain the point (x, y), in window logical
// pixels: the last such child wins, as it is painted on top. It returns
// from itself when no child contains the point, and 0 when from is the
// root and nothing does.
func (v *axTree) hitTest(from platform.AccessID, x, y float32) platform.AccessID {
	kids := v.kids(from)
	for i := len(kids) - 1; i >= 0; i-- {
		b := v.tree.Bounds(kids[i])
		if x >= b.X && x < b.X+b.W && y >= b.Y && y < b.Y+b.H {
			return v.hitTest(kids[i], x, y)
		}
	}
	if from == v.root() {
		return 0
	}
	return from
}

// walk calls f for every exposed node under id in tree order.
func (v *axTree) walk(id platform.AccessID, f func(n *platform.AccessNode) bool) {
	for _, c := range v.kids(id) {
		n, ok := v.tree.Node(c)
		if !ok {
			continue
		}
		if f(n) {
			v.walk(c, f)
		}
	}
}

// rows returns the rows of a table, grid, treegrid or tree (AXRows): the
// exposed rows and tree items below it, nested tree items included,
// in tree order; nil for other nodes.
func (v *axTree) rows(id platform.AccessID) []platform.AccessID {
	n := v.node(id)
	if n == nil || !tableLike(n.Role) {
		return nil
	}
	var out []platform.AccessID
	v.walk(id, func(c *platform.AccessNode) bool {
		switch c.Role {
		case "row", "treeitem":
			out = append(out, c.ID)
			return c.Role == "treeitem" // nested tree items are rows too
		case "table", "grid", "treegrid", "tree":
			return false // a nested table has its own rows
		}
		return true
	})
	return out
}

// tableOf returns the nearest exposed table-like ancestor of id, or 0.
func (v *axTree) tableOf(id platform.AccessID) platform.AccessID {
	for a := v.up(id); a != 0 && a != v.root(); a = v.up(a) {
		if n := v.node(a); n != nil && tableLike(n.Role) {
			return a
		}
	}
	return 0
}

// outlineRow reports whether n is a row that may hold others: a tree item,
// or a row of a treegrid. Both have the attributes of an outline's row; only
// the first has the subrole AXOutlineRow (Core-AAM, Chromium, WebKit).
func (v *axTree) outlineRow(n *platform.AccessNode) bool {
	switch n.Role {
	case "treeitem":
		return true
	case "row":
		t := v.node(v.tableOf(n.ID))
		return t != nil && t.Role == "treegrid"
	}
	return false
}

// rowLevel returns the level of an outline's row, from 1: its aria-level,
// else how many tree items it is in.
func (v *axTree) rowLevel(id platform.AccessID) int {
	n := v.node(id)
	if n.Level > 0 {
		return n.Level
	}
	level := 1
	for a := v.up(id); a != 0 && a != v.root(); a = v.up(a) {
		if v.node(a).Role == "treeitem" {
			level++
		}
	}
	return level
}

// disclosedRows returns AXDisclosedRows, the rows one level below outline
// row id, and disclosedBy returns AXDisclosedByRow, the row it is below (0
// for none): by level, in the order of the rows of its outline.
func (v *axTree) disclosedRows(id platform.AccessID) []platform.AccessID {
	rows := v.rows(v.tableOf(id))
	i := slices.Index(rows, id)
	if i < 0 {
		return nil
	}
	var out []platform.AccessID
	level := v.rowLevel(id)
	for _, r := range rows[i+1:] {
		l := v.rowLevel(r)
		if l <= level {
			break
		}
		if l == level+1 {
			out = append(out, r)
		}
	}
	return out
}

func (v *axTree) disclosedBy(id platform.AccessID) platform.AccessID {
	rows := v.rows(v.tableOf(id))
	i := slices.Index(rows, id)
	if i < 0 {
		return 0
	}
	level := v.rowLevel(id)
	for i--; i >= 0; i-- {
		if v.rowLevel(rows[i]) < level {
			return rows[i]
		}
	}
	return 0
}

// index returns AXIndex: a row's index among its table's rows, else an
// item's position in its set from 0.
func (v *axTree) index(id platform.AccessID) (int, bool) {
	n := v.node(id)
	if n == nil {
		return 0, false
	}
	if n.Role == "row" || n.Role == "treeitem" {
		if t := v.tableOf(id); t != 0 {
			if i := slices.Index(v.rows(t), id); i >= 0 {
				return i, true
			}
		}
	}
	if n.PosInSet > 0 {
		return n.PosInSet - 1, true
	}
	return 0, false
}

// container returns the element that holds the selection an item is part of:
// its nearest exposed ancestor of a role that selects, else its parent.
func (v *axTree) container(id platform.AccessID) platform.AccessID {
	for a := v.up(id); a != 0 && a != v.root(); a = v.up(a) {
		if selectContainer(v.node(a).Role) {
			return a
		}
	}
	return v.up(id)
}

// items returns the items that can be selected in container id, in tree
// order: the nodes below it with aria-selected, without those of a container
// inside it.
func (v *axTree) items(id platform.AccessID) []platform.AccessID {
	var out []platform.AccessID
	v.walk(id, func(c *platform.AccessNode) bool {
		if c.Selected != platform.ToggleUnset {
			out = append(out, c.ID)
		}
		return !selectContainer(c.Role)
	})
	return out
}

// selected returns the ones of ids that are selected.
func (v *axTree) selected(ids []platform.AccessID) []platform.AccessID {
	return v.filter(ids, func(n *platform.AccessNode) bool { return n.Selected == platform.ToggleTrue })
}

func (v *axTree) filter(ids []platform.AccessID, keep func(n *platform.AccessNode) bool) []platform.AccessID {
	var out []platform.AccessID
	for _, id := range ids {
		if n := v.node(id); n != nil && keep(n) {
			out = append(out, id)
		}
	}
	return out
}

// selectedChildren, selectedRows and selectedCells return the selected items
// of a container (AXSelectedChildren), and those that are rows and cells
// (AXSelectedRows, AXSelectedCells).
func (v *axTree) selectedChildren(id platform.AccessID) []platform.AccessID {
	return v.selected(v.items(id))
}

func (v *axTree) selectedRows(id platform.AccessID) []platform.AccessID {
	return v.selected(v.rows(id))
}

func (v *axTree) selectedCells(id platform.AccessID) []platform.AccessID {
	return v.filter(v.selectedChildren(id), (*platform.AccessNode).IsCell)
}

// axSetSelected returns the action that a client asks for on item n when it
// sets AXSelected. The other items stay as they are where several can be
// selected. An item without the actions of a selection is clicked, but not
// when it is already as asked: a click may undo it.
func axSetSelected(n *platform.AccessNode, selected bool) (a platform.AccessAction, ok bool) {
	actions := []platform.AccessAction{platform.AccessActionRemoveFromSelection}
	was := platform.ToggleTrue
	if selected {
		actions = []platform.AccessAction{platform.AccessActionAddToSelection, platform.AccessActionSelect, platform.AccessActionDefault}
		was = platform.ToggleFalse
	}
	if n.Selected != was {
		return 0, false
	}
	for _, a := range actions {
		if n.Actions.Has(a) {
			return a, true
		}
	}
	return 0, false
}

// selectOnly returns the actions that leave want selected and no other of
// items, those of container n (its items, or its rows): what a client asks for
// when it sets AXSelectedChildren or AXSelectedRows.
func (v *axTree) selectOnly(n *platform.AccessNode, items, want []platform.AccessID) []platform.AccessActionEvent {
	want = slices.DeleteFunc(slices.Clone(items), func(id platform.AccessID) bool { return !slices.Contains(want, id) })
	var out []platform.AccessActionEvent
	do := func(id platform.AccessID, a platform.AccessAction) bool {
		if !v.node(id).Actions.Has(a) {
			return false
		}
		out = append(out, platform.AccessActionEvent{Node: id, Action: a})
		return true
	}
	was := v.selected(items)
	if len(want) == 0 {
		if len(was) > 0 && !do(n.ID, platform.AccessActionClearSelection) {
			for _, id := range was {
				do(id, platform.AccessActionRemoveFromSelection)
			}
		}
		return out
	}
	missing := slices.DeleteFunc(slices.Clone(want), func(id platform.AccessID) bool { return slices.Contains(was, id) })
	if len(missing) == 0 && len(want) == len(was) {
		return nil
	}
	if len(was) > 0 && len(want)-len(missing) == len(was) { // none to unselect
		for _, id := range missing {
			do(id, platform.AccessActionAddToSelection)
		}
		if len(out) > 0 {
			return out
		}
	}
	// Selecting one unselects the rest, those that are not in the tree too.
	if do(want[0], platform.AccessActionSelect) {
		for _, id := range want[1:] {
			do(id, platform.AccessActionAddToSelection)
		}
		return out
	}
	if len(missing) > 0 {
		if a, ok := axSetSelected(v.node(missing[0]), true); ok {
			do(missing[0], a)
		}
	}
	return out
}

// canSelect reports whether a client can set what is selected among items, of
// container n.
func (v *axTree) canSelect(n *platform.AccessNode, items []platform.AccessID) bool {
	return n.Actions.Has(platform.AccessActionClearSelection) || slices.ContainsFunc(items, func(id platform.AccessID) bool {
		a := v.node(id).Actions
		return a.Has(platform.AccessActionSelect) || a.Has(platform.AccessActionAddToSelection) || a.Has(platform.AccessActionDefault)
	})
}

// visibleChildren returns the children of a scroll container that show in it
// (AXVisibleChildren).
func (v *axTree) visibleChildren(n *platform.AccessNode) []platform.AccessID {
	if !n.Has(platform.AccessScrollable) {
		return nil
	}
	return v.filter(v.kids(n.ID), func(c *platform.AccessNode) bool { return v.tree.Place(c.ID).Shows })
}

// table returns where the cells of table id are, nil when it is not a table.
func (v *axTree) table(id platform.AccessID) *platform.AccessTable {
	v.asked.Lock()
	defer v.asked.Unlock()
	t, ok := v.asked.tables[id]
	if !ok {
		if t = v.tree.Table(id); t == nil {
			return nil
		}
		if v.asked.tables == nil {
			v.asked.tables = map[platform.AccessID]*platform.AccessTable{}
		}
		v.asked.tables[id] = t
	}
	return t
}

// cell returns where cell n is in its table; ok is false for any other node.
func (v *axTree) cell(n *platform.AccessNode) (t *platform.AccessTable, c platform.AccessCell, ok bool) {
	if !n.IsCell() {
		return nil, c, false
	}
	if t = v.table(v.tree.TableOf(n.ID)); t != nil {
		c, ok = t.Cell(n.ID)
	}
	return t, c, ok
}

// headers returns the column headers of a cell (AXColumnHeaderUIElements) or
// its row headers (AXRowHeaderUIElements), and all those of a table. A header
// has none of its own kind, as in Chromium.
func (v *axTree) headers(n *platform.AccessNode, column bool) []platform.AccessID {
	role := "rowheader"
	if column {
		role = "columnheader"
	}
	if t, c, ok := v.cell(n); ok && n.Role != role {
		return v.stand(t.Headers(c.ID, column))
	}
	if t := v.table(n.ID); t != nil {
		return v.stand(t.AllHeaders(column))
	}
	return nil
}

// --- roles ---

// axRoles maps ARIA roles onto AXRole and AXSubrole after W3C Core-AAM
// 1.2 (the AXAPI column) and HTML-AAM, as Chromium and AccessKit do.
// Roles missing here are AXGroup.
var axRoles = map[string][2]string{
	"alert":            {"AXGroup", "AXApplicationAlert"},
	"alertdialog":      {"AXGroup", "AXApplicationAlertDialog"},
	"application":      {"AXGroup", "AXLandmarkApplication"},
	"article":          {"AXGroup", "AXDocumentArticle"},
	"banner":           {"AXGroup", "AXLandmarkBanner"},
	"button":           {"AXButton", ""},
	"cell":             {"AXCell", ""},
	"checkbox":         {"AXCheckBox", ""},
	"code":             {"AXGroup", "AXCodeStyleGroup"},
	"columnheader":     {"AXCell", ""},
	"combobox":         {"AXComboBox", ""},
	"complementary":    {"AXGroup", "AXLandmarkComplementary"},
	"contentinfo":      {"AXGroup", "AXLandmarkContentInfo"},
	"definition":       {"AXGroup", "AXDefinition"},
	"deletion":         {"AXGroup", "AXDeleteStyleGroup"},
	"dialog":           {"AXGroup", "AXApplicationDialog"},
	"document":         {"AXGroup", "AXDocument"},
	"emphasis":         {"AXGroup", "AXEmphasisStyleGroup"},
	"form":             {"AXGroup", "AXLandmarkForm"},
	"grid":             {"AXTable", ""},
	"gridcell":         {"AXCell", ""},
	"heading":          {"AXHeading", ""},
	"image":            {"AXImage", ""},
	"img":              {"AXImage", ""},
	"insertion":        {"AXGroup", "AXInsertStyleGroup"},
	"link":             {"AXLink", ""},
	"list":             {"AXList", "AXContentList"},
	"listbox":          {"AXList", ""},
	"log":              {"AXGroup", "AXApplicationLog"},
	"main":             {"AXGroup", "AXLandmarkMain"},
	"marquee":          {"AXGroup", "AXApplicationMarquee"},
	"math":             {"AXGroup", "AXDocumentMath"},
	"menu":             {"AXMenu", ""},
	"menubar":          {"AXMenuBar", ""},
	"menuitem":         {"AXMenuItem", ""},
	"menuitemcheckbox": {"AXMenuItem", ""},
	"menuitemradio":    {"AXMenuItem", ""},
	"meter":            {"AXLevelIndicator", ""},
	"navigation":       {"AXGroup", "AXLandmarkNavigation"},
	"note":             {"AXGroup", "AXDocumentNote"},
	"option":           {"AXStaticText", ""},
	"progressbar":      {"AXProgressIndicator", ""},
	"radio":            {"AXRadioButton", ""},
	"radiogroup":       {"AXRadioGroup", ""},
	"region":           {"AXGroup", "AXLandmarkRegion"},
	"row":              {"AXRow", ""},
	"rowheader":        {"AXCell", ""},
	"scrollbar":        {"AXScrollBar", ""},
	"search":           {"AXGroup", "AXLandmarkSearch"},
	"searchbox":        {"AXTextField", "AXSearchField"},
	"separator":        {"AXSplitter", ""},
	"slider":           {"AXSlider", ""},
	"spinbutton":       {"AXIncrementor", ""},
	"status":           {"AXGroup", "AXApplicationStatus"},
	"strong":           {"AXGroup", "AXStrongStyleGroup"},
	"switch":           {"AXCheckBox", "AXSwitch"},
	"tab":              {"AXRadioButton", "AXTabButton"},
	"table":            {"AXTable", ""},
	"tablist":          {"AXTabGroup", ""},
	"tabpanel":         {"AXGroup", "AXTabPanel"},
	"term":             {"AXGroup", "AXTerm"},
	"textbox":          {"AXTextField", ""},
	"time":             {"AXGroup", "AXTimeGroup"},
	"timer":            {"AXGroup", "AXApplicationTimer"},
	"toolbar":          {"AXToolbar", ""},
	"tooltip":          {"AXGroup", "AXUserInterfaceTooltip"},
	"tree":             {"AXOutline", ""},
	"treegrid":         {"AXTable", ""},
	"treeitem":         {"AXRow", "AXOutlineRow"},
}

// axRole returns the AXRole and AXSubrole ("" for none) of n. Beyond the
// table: a text is AXStaticText; a toggle button (aria-pressed) is a
// checkbox with the AXToggle subrole, and a button with a menu popup an
// AXPopUpButton (Core-AAM); a multi-line text field is an AXTextArea, a
// password field an AXSecureTextField.
func axRole(n *platform.AccessNode) (role, subrole string) {
	switch n.Kind {
	case platform.AccessText:
		return "AXStaticText", ""
	case platform.AccessRoot:
		return "AXGroup", ""
	}
	switch n.Role {
	case "button":
		if n.Pressed != platform.ToggleUnset {
			return "AXCheckBox", "AXToggle"
		}
		if n.HasPopup == "menu" {
			return "AXPopUpButton", ""
		}
	case "textbox":
		switch {
		case n.Has(platform.AccessProtected):
			return "AXTextField", "AXSecureTextField"
		case n.Has(platform.AccessMultiline):
			return "AXTextArea", ""
		}
	}
	if r, ok := axRoles[n.Role]; ok {
		return r[0], r[1]
	}
	return "AXGroup", ""
}

// axRoleDescriptions are the AXRoleDescriptions of the roles whose AXRole
// and AXSubrole AppKit's NSAccessibilityRoleDescription does not describe
// (it says "group" for a web subrole it does not know), in the words of
// WebKit and Chromium, in English. Where AppKit has a description, which is
// localized, that one is used (axPickDescription).
var axRoleDescriptions = map[string]string{
	"alert":         "alert",
	"alertdialog":   "alert dialog",
	"application":   "application",
	"article":       "article",
	"banner":        "banner",
	"complementary": "complementary",
	"contentinfo":   "content information",
	"definition":    "definition",
	"deletion":      "deletion",
	"dialog":        "dialog",
	"document":      "document",
	"figure":        "figure",
	"form":          "form",
	"heading":       "heading",
	"insertion":     "insertion",
	"log":           "log",
	"main":          "main",
	"marquee":       "marquee",
	"math":          "math",
	"navigation":    "navigation",
	"note":          "note",
	"region":        "region",
	"search":        "search",
	"separator":     "separator",
	"status":        "status",
	"switch":        "switch",
	"tab":           "tab",
	"tabpanel":      "tab panel",
	"term":          "term",
	"timer":         "timer",
	"tooltip":       "tooltip",
}

// axPickDescription chooses the role description of an element with role and
// subrole between own, the bridge's ("" for none), and system, what
// NSAccessibilityRoleDescription says of both. It is AppKit's when it knows
// the subrole, that is when it says something else than base, what it says of
// the role alone; or a heading, a role it has since macOS 26 (it answers
// the role itself for one it does not know, as WebKit notes).
func axPickDescription(own, role, subrole, system, base string) string {
	switch {
	case own == "":
		return system
	case system == "" || system == role || system == subrole:
		return own
	case subrole != "" && system != base, role == "AXHeading":
		return system
	}
	return own
}

// axRoleDescription returns the bridge's own role description of n, "" when
// AppKit's (NSAccessibilityRoleDescription of the role and subrole) is
// right.
func axRoleDescription(n *platform.AccessNode) string {
	if n.Kind != platform.AccessElement {
		return ""
	}
	return axRoleDescriptions[n.Role]
}

// childrenPresentational reports whether the children of n are not
// exposed: ARIA's "Children Presentational" roles (their name already
// says what the children show), and text fields, whose text is their
// value.
func childrenPresentational(n *platform.AccessNode) bool {
	if n.Kind != platform.AccessElement {
		return false
	}
	switch n.Role {
	case "button", "checkbox", "img", "image", "math", "menuitemcheckbox", "menuitemradio", "meter",
		"option", "progressbar", "radio", "scrollbar", "separator", "slider", "switch", "tab",
		"textbox", "searchbox":
		return true
	}
	return false
}

// tableLike reports whether role has rows (AXRows).
func tableLike(role string) bool {
	switch role {
	case "table", "grid", "treegrid", "tree":
		return true
	}
	return false
}

// selectContainer reports whether role holds selectable items
// (AXSelectedChildren).
func selectContainer(role string) bool {
	switch role {
	case "listbox", "tablist", "tree", "treegrid", "grid", "table", "menu", "menubar", "radiogroup":
		return true
	}
	return false
}

// rangeRole reports whether role has a numeric value (AXMinValue,
// AXMaxValue); a separator has one when it is that of a splitter.
func rangeRole(role string) bool {
	switch role {
	case "slider", "progressbar", "scrollbar", "spinbutton", "meter", "separator":
		return true
	}
	return false
}

// toggleRole reports whether the AXValue of role is its aria-checked.
func toggleRole(role string) bool {
	switch role {
	case "checkbox", "switch", "radio", "menuitemcheckbox", "menuitemradio":
		return true
	}
	return false
}

// textField reports whether n is an editable text field: its Value is the
// text of the NSAccessibility text methods.
func textField(n *platform.AccessNode) bool {
	if n.Kind != platform.AccessElement {
		return false
	}
	switch n.Role {
	case "textbox", "searchbox":
		return true
	case "combobox":
		return n.HasSelection
	}
	return false
}

// axText returns the text the NSAccessibility text methods read for n: the
// value of a text field (one with the role spinbutton too, whose AXValue is
// its number), a text's text, or the name of an option, an AXStaticText.
func axText(n *platform.AccessNode) (string, bool) {
	switch {
	case n.Kind == platform.AccessText:
		return n.Text, true
	case textField(n), n.Role == "spinbutton" && n.HasSelection:
		return n.Value, true
	case n.Role == "option":
		return n.Name, true
	}
	return "", false
}

// --- values ---

// axValueKind is the type of an AXValue.
type axValueKind uint8

const (
	axNoValue axValueKind = iota
	axStringValue
	axNumberValue
)

// axValue is an AXValue: a string or a number (an NSNumber).
type axValue struct {
	kind axValueKind
	str  string
	num  float64
}

// toggleNumber is the AXValue of a tri-state: 0 off, 1 on, 2 mixed.
func toggleNumber(t platform.AccessToggle) float64 {
	switch t {
	case platform.ToggleTrue:
		return 1
	case platform.ToggleMixed:
		return 2
	}
	return 0
}

// axValueOf returns the AXValue of n: a text's text, an option's name (as in
// Chromium: both are AXStaticText), a text field's value (also when empty), a
// toggle's state (aria-checked, a toggle button's aria-pressed, a tab's
// aria-selected), a heading's level, a range widget's number, or another
// element's aria-valuetext.
func axValueOf(n *platform.AccessNode) axValue {
	switch {
	case n.Kind == platform.AccessText:
		return axValue{kind: axStringValue, str: n.Text}
	case n.Kind != platform.AccessElement:
		return axValue{}
	case textField(n):
		return axValue{kind: axStringValue, str: n.Value}
	case n.Role == "option":
		return axValue{kind: axStringValue, str: n.Name}
	case toggleRole(n.Role):
		return axValue{kind: axNumberValue, num: toggleNumber(n.Checked)}
	case n.Role == "button" && n.Pressed != platform.ToggleUnset:
		return axValue{kind: axNumberValue, num: toggleNumber(n.Pressed)}
	case n.Role == "tab":
		return axValue{kind: axNumberValue, num: toggleNumber(n.Selected)}
	case n.Role == "heading" && n.Level > 0:
		return axValue{kind: axNumberValue, num: float64(n.Level)}
	case rangeRole(n.Role) && n.Range.HasNow:
		return axValue{kind: axNumberValue, num: n.Range.Now}
	case n.Value != "":
		return axValue{kind: axStringValue, str: n.Value}
	}
	return axValue{}
}

// axValueDescription returns AXValueDescription: a range widget's
// aria-valuetext ("" when Value is only the number).
func axValueDescription(n *platform.AccessNode) string {
	if !rangeRole(n.Role) || n.Value == "" {
		return ""
	}
	if f, err := strconv.ParseFloat(strings.TrimSpace(n.Value), 64); err == nil && n.Range.HasNow && f == n.Range.Now {
		return ""
	}
	return n.Value
}

// axSetValue returns the action that setting the AXValue of n to val asks
// for: replacing the text of a field, or setting the number of a range
// widget; one that only steps takes a step toward it. false when there is
// none.
func axSetValue(n *platform.AccessNode, val axValue) (e platform.AccessActionEvent, ok bool) {
	e.Node = n.ID
	has := n.Actions.Has
	if val.kind == axStringValue && has(platform.AccessActionSetValue) && !n.Has(platform.AccessReadOnly) {
		if _, isText := axText(n); isText {
			e.Action, e.Value = platform.AccessActionSetValue, val.str
			return e, true
		}
	}
	if !rangeRole(n.Role) {
		return e, false
	}
	num := val.num
	switch val.kind {
	case axNoValue:
		return e, false
	case axStringValue: // a client that writes the number
		f, err := strconv.ParseFloat(strings.TrimSpace(val.str), 64)
		if err != nil {
			return e, false
		}
		num = f
	}
	switch {
	case has(platform.AccessActionSetNumber):
		e.Action, e.Number = platform.AccessActionSetNumber, num
	case !n.Range.HasNow:
	case num > n.Range.Now && has(platform.AccessActionIncrement):
		e.Action = platform.AccessActionIncrement
	case num < n.Range.Now && has(platform.AccessActionDecrement):
		e.Action = platform.AccessActionDecrement
	}
	return e, e.Action != 0
}

// takesValue reports whether AXValue of n can be set.
func takesValue(n *platform.AccessNode) bool {
	has := n.Actions.Has
	_, isText := axText(n)
	return isText && has(platform.AccessActionSetValue) && !n.Has(platform.AccessReadOnly) ||
		rangeRole(n.Role) && (has(platform.AccessActionSetNumber) ||
			n.Range.HasNow && (has(platform.AccessActionIncrement) || has(platform.AccessActionDecrement)))
}

// --- text ranges ---

// NSAccessibility counts text in UTF-16 code units; AccessSelection in
// code points.

// u16Len returns the length of s in UTF-16 code units.
func u16Len(s string) int { return utf16x.Len(s) }

// u16ToCP returns the code point offset of the UTF-16 offset u in s: an
// offset inside a surrogate pair counts the characters before it;
// offsets are clamped to s.
func u16ToCP(s string, u int) int {
	return utf8.RuneCountInString(s[:utf16x.ToByte(s, u)])
}

// u16Slice returns the text of s from UTF-16 offset loc, n units long,
// clamped to s; offsets inside a surrogate pair move to its start.
func u16Slice(s string, loc, n int) string {
	if loc < 0 || n < 0 {
		return ""
	}
	a := utf16x.ToByte(s, loc)
	b := utf16x.ToByte(s, loc+n)
	if b < a {
		return ""
	}
	return s[a:b]
}

// selectionU16 returns the selection of a text field as an NSRange in
// UTF-16 (location, length); false when it has none.
func selectionU16(n *platform.AccessNode) (loc, length int, ok bool) {
	text, isText := axText(n)
	if !isText || !n.HasSelection {
		return 0, 0, false
	}
	a, f := utf16x.FromCodePoints(text, n.Selection.Anchor), utf16x.FromCodePoints(text, n.Selection.Focus)
	return min(a, f), max(a, f) - min(a, f), true
}

// textSelection returns the selected range of n's text in UTF-16: a field's,
// or the part of a text that is in the selection of the static text; false
// when it has none.
func (v *axTree) textSelection(n *platform.AccessNode) (loc, length int, ok bool) {
	if n.Kind != platform.AccessText {
		return selectionU16(n)
	}
	start, end, ok := v.tree.SelectedRange(n.ID)
	if !ok {
		return 0, 0, false
	}
	loc, length = u16Range(n.Text, start, end)
	return loc, length, true
}

// selectText returns the action that selects length UTF-16 units of n's text
// from loc: in a field, or in the text outside fields with the root's action.
func (v *axTree) selectText(n *platform.AccessNode, loc, length int) platform.AccessActionEvent {
	s, _ := axText(n)
	from, to := u16ToCP(s, loc), u16ToCP(s, loc+length)
	e := platform.AccessActionEvent{Node: n.ID, Action: platform.AccessActionSetSelection}
	if n.Kind != platform.AccessText {
		e.Selection = platform.AccessSelection{Anchor: from, Focus: to}
		return e
	}
	e.Node = v.tree.Root()
	e.Range = platform.AccessTextRange{Anchor: platform.AccessTextPosition{Node: n.ID, Offset: from},
		Focus: platform.AccessTextPosition{Node: n.ID, Offset: to}}
	return e
}

// u16Range returns the UTF-16 range of the code points from start to end of
// s.
func u16Range(s string, start, end int) (loc, n int) {
	loc = utf16x.FromCodePoints(s, start)
	return loc, utf16x.FromCodePoints(s, end) - loc
}

// Lines are those on the screen, soft wraps included, and characters are
// where they are drawn, when the node has a layout (AccessNode.Layout, which
// is computed when one of these first asks for it). Without one, lines are
// hard lines and a range's frame is the element's.

// textLineForIndex returns the line of the UTF-16 offset u in n's text.
func textLineForIndex(n *platform.AccessNode, u int) int {
	s, _ := axText(n)
	if l := n.Layout.LineAt(u16ToCP(s, u)); l >= 0 {
		return l
	}
	return lineForIndex(s, u)
}

// textRangeForLine returns the UTF-16 range of a line of n's text; false
// when there is no such line.
func textRangeForLine(n *platform.AccessNode, line int) (loc, length int, ok bool) {
	s, _ := axText(n)
	lines := n.Layout.Lines()
	switch {
	case len(lines) == 0:
		return rangeForLine(s, line)
	case line < 0 || line >= len(lines):
		return 0, 0, false
	}
	loc, length = u16Range(s, lines[line].Start, lines[line].End)
	return loc, length, true
}

// insertionLine returns the line of a field's caret, 0 when it has none.
func insertionLine(n *platform.AccessNode) int {
	if !n.HasSelection {
		return 0
	}
	if l := n.Layout.LineAt(n.Selection.Focus); l >= 0 {
		return l
	}
	s, _ := axText(n)
	return lineForIndex(s, utf16x.FromCodePoints(s, n.Selection.Focus))
}

// textFrame returns the box, in window logical pixels, around the
// characters of a UTF-16 range of n's text; for a range without any that
// shows, where the caret goes at its start.
func (v *axTree) textFrame(n *platform.AccessNode, loc, length int) platform.Rect {
	s, _ := axText(n)
	start, end := u16ToCP(s, loc), u16ToCP(s, loc+length)
	layout := v.tree.Layout(n.ID)
	rects := layout.RangeRects(start, end)
	if len(rects) == 0 {
		if c, ok := layout.CharAt(start); ok {
			c.Rect.W = 0
			return c.Rect
		}
		return v.tree.Bounds(n.ID)
	}
	r := rects[0]
	x1, y1 := r.X+r.W, r.Y+r.H
	for _, o := range rects[1:] {
		r.X, r.Y = min(r.X, o.X), min(r.Y, o.Y)
		x1, y1 = max(x1, o.X+o.W), max(y1, o.Y+o.H)
	}
	r.W, r.H = x1-r.X, y1-r.Y
	return r
}

// textRangeAt returns the UTF-16 range of the character of n's text nearest
// to a point in window logical pixels; false without a layout.
func (v *axTree) textRangeAt(n *platform.AccessNode, x, y float32) (loc, length int, ok bool) {
	layout := v.tree.Layout(n.ID)
	c, ok := layout.CharAt(layout.OffsetAt(x, y))
	if !ok {
		return 0, 0, false
	}
	s, _ := axText(n)
	loc, length = u16Range(s, c.Start, c.End)
	return loc, length, true
}

// textRangeForIndex returns the UTF-16 range of the character at the UTF-16
// offset u of n's text, a whole grapheme cluster when there is a layout;
// false past the end.
func textRangeForIndex(n *platform.AccessNode, u int) (loc, length int, ok bool) {
	s, _ := axText(n)
	loc, length, ok = u16CharRange(s, u)
	if !ok {
		return 0, 0, false
	}
	if c, in := n.Layout.CharAt(u16ToCP(s, u)); in && c.End > c.Start {
		loc, length = u16Range(s, c.Start, c.End)
	}
	return loc, length, true
}

// axTextAttrs are the attributes of a node's text in an attributed string:
// a node's text has one style.
type axTextAttrs struct {
	// styled is false when the style is not known: only language is.
	styled                          bool
	family                          string
	size                            float64 // points, which are logical pixels
	bold, italic, underline, strike bool
	fg, bg                          color.NRGBA // bg only when its alpha is not 0
	language                        string      // BCP 47, "" when not known
}

// textAttrs returns the attributes of n's text.
func (v *axTree) textAttrs(n *platform.AccessNode) axTextAttrs {
	a := axTextAttrs{language: v.tree.Language(n.ID)}
	if s := n.Style; s != nil {
		a.styled = true
		a.family, a.size = s.Family, float64(s.Size)
		// Bold from 700, as Chromium and AccessKit.
		a.bold, a.italic = s.Weight >= 700, s.Italic
		a.underline, a.strike = s.Underline, s.Strikethrough
		a.fg, a.bg = s.Color, s.Background
	}
	return a
}

// The lines of a text without a layout are hard lines: the text between
// line feeds, each line's range ending after its line feed (NSTextView's
// convention).

// lineForIndex returns the line of the UTF-16 offset u in s (offsets past
// the end are on the last line).
func lineForIndex(s string, u int) int {
	b := utf16x.ToByte(s, u)
	return strings.Count(s[:b], "\n")
}

// rangeForLine returns the UTF-16 range of line in s; false when s has no
// such line.
func rangeForLine(s string, line int) (loc, n int, ok bool) {
	if line < 0 {
		return 0, 0, false
	}
	start := 0
	for i := 0; i < line; i++ {
		j := strings.IndexByte(s[start:], '\n')
		if j < 0 {
			return 0, 0, false
		}
		start += j + 1
	}
	end := len(s)
	if j := strings.IndexByte(s[start:], '\n'); j >= 0 {
		end = start + j + 1
	}
	loc = utf16x.Len(s[:start])
	return loc, utf16x.Len(s[start:end]), true
}

// --- which methods apply ---

// The NSAccessibility methods whose answer depends on the node:
// isAccessibilitySelectorAllowed: answers from axAllows for these, so
// that a button does not claim to be a text field or a slider
// (TelaAccessElement implements all of them).
const (
	axSelPress            = "accessibilityPerformPress"
	axSelIncrement        = "accessibilityPerformIncrement"
	axSelDecrement        = "accessibilityPerformDecrement"
	axSelShowMenu         = "accessibilityPerformShowMenu"
	axSelSetFocused       = "setAccessibilityFocused:"
	axSelSetValue         = "setAccessibilityValue:"
	axSelSetSelectedRange = "setAccessibilitySelectedTextRange:"
	axSelSetExpanded      = "setAccessibilityExpanded:"
	axSelSetDisclosed     = "setAccessibilityDisclosed:"
	axSelSetSelected      = "setAccessibilitySelected:"
	axSelNumChars         = "accessibilityNumberOfCharacters"
	axSelSelectedText     = "accessibilitySelectedText"
	axSelSelectedRange    = "accessibilitySelectedTextRange"
	axSelStringForRange   = "accessibilityStringForRange:"
	axSelLineForIndex     = "accessibilityLineForIndex:"
	axSelRangeForLine     = "accessibilityRangeForLine:"
	axSelInsertionLine    = "accessibilityInsertionPointLineNumber"
	axSelVisibleRange     = "accessibilityVisibleCharacterRange"
	axSelFrameForRange    = "accessibilityFrameForRange:"
	axSelRangeForPosition = "accessibilityRangeForPosition:"
	axSelRangeForIndex    = "accessibilityRangeForIndex:"
	axSelStyleRange       = "accessibilityStyleRangeForIndex:"
	axSelAttributedString = "accessibilityAttributedStringForRange:"
	axSelTitleElement     = "accessibilityTitleUIElement"
	axSelLinkedElements   = "accessibilityLinkedUIElements"
	axSelSortDirection    = "accessibilitySortDirection"
	axSelDisclosedRows    = "accessibilityDisclosedRows"
	axSelDisclosedByRow   = "accessibilityDisclosedByRow"
	axSelMinValue         = "accessibilityMinValue"
	axSelMaxValue         = "accessibilityMaxValue"
	axSelValueDescription = "accessibilityValueDescription"
	axSelExpanded         = "isAccessibilityExpanded"
	axSelDisclosed        = "isAccessibilityDisclosed"
	axSelDisclosureLevel  = "accessibilityDisclosureLevel"
	axSelSelected         = "isAccessibilitySelected"
	axSelSelectedChildren = "accessibilitySelectedChildren"
	axSelRows             = "accessibilityRows"
	axSelIndex            = "accessibilityIndex"
	axSelURL              = "accessibilityURL"
	axSelPlaceholder      = "accessibilityPlaceholderValue"
	axSelIdentifier       = "accessibilityIdentifier"
	axSelOrientation      = "accessibilityOrientation"
	axSelValue            = "accessibilityValue"
	axSelLabel            = "accessibilityLabel"
	axSelHelp             = "accessibilityHelp"
	axSelRoleDescription  = "accessibilityRoleDescription"
	axSelRequired         = "isAccessibilityRequired"
	axSelTitleFor         = "accessibilityServesAsTitleForUIElements"
	axSelSelectedRows     = "accessibilitySelectedRows"
	axSelSelectedCells    = "accessibilitySelectedCells"
	axSelSetSelectedRows  = "setAccessibilitySelectedRows:"
	axSelSetSelectedKids  = "setAccessibilitySelectedChildren:"
	axSelRowCount         = "accessibilityRowCount"
	axSelColumnCount      = "accessibilityColumnCount"
	axSelRowRange         = "accessibilityRowIndexRange"
	axSelColumnRange      = "accessibilityColumnIndexRange"
	axSelRowHeaders       = "accessibilityRowHeaderUIElements"
	axSelColumnHeaders    = "accessibilityColumnHeaderUIElements"
	axSelCellAt           = "accessibilityCellForColumn:row:"
)

// axAllows reports whether the method sel applies to the exposed node n
// of v (allowed), when known; known is false for the methods that apply
// to every element (NSAccessibilityElement decides).
func axAllows(v *axTree, n *platform.AccessNode, sel string) (allowed, known bool) {
	has := n.Actions.Has
	_, isText := axText(n)
	switch sel {
	case axSelPress:
		return has(platform.AccessActionDefault), true
	case axSelIncrement:
		return has(platform.AccessActionIncrement), true
	case axSelDecrement:
		return has(platform.AccessActionDecrement), true
	case axSelShowMenu:
		return has(platform.AccessActionShowMenu), true
	case axSelSetFocused:
		return has(platform.AccessActionFocus), true
	case axSelSetValue:
		return takesValue(n), true
	case axSelSetSelectedRange:
		if n.Kind == platform.AccessText {
			root, ok := v.tree.Node(v.tree.Root())
			return ok && root.Actions.Has(platform.AccessActionSetSelection), true
		}
		return isText && has(platform.AccessActionSetSelection), true
	case axSelSetExpanded, axSelSetDisclosed:
		if sel == axSelSetDisclosed && !v.outlineRow(n) {
			return false, true
		}
		return n.Expanded != platform.ToggleUnset && (has(platform.AccessActionExpand) || has(platform.AccessActionCollapse)), true
	case axSelSetSelected:
		return n.Selected != platform.ToggleUnset && (has(platform.AccessActionDefault) || has(platform.AccessActionSelect) ||
			has(platform.AccessActionAddToSelection) || has(platform.AccessActionRemoveFromSelection)), true
	case axSelNumChars, axSelSelectedText, axSelSelectedRange, axSelStringForRange, axSelLineForIndex,
		axSelRangeForLine, axSelInsertionLine, axSelVisibleRange, axSelFrameForRange,
		axSelRangeForIndex, axSelStyleRange, axSelAttributedString:
		return isText, true
	case axSelRangeForPosition:
		return isText && n.Layout != nil, true
	case axSelTitleElement:
		return v.titleElement(n) != 0, true
	case axSelLinkedElements:
		return len(v.stand(one(n.Controls))) > 0, true
	case axSelSortDirection:
		return n.Sort != "", true
	case axSelMinValue:
		return rangeRole(n.Role) && n.Range.HasMin, true
	case axSelMaxValue:
		return rangeRole(n.Role) && n.Range.HasMax, true
	case axSelValueDescription:
		return axValueDescription(n) != "", true
	case axSelExpanded:
		return n.Expanded != platform.ToggleUnset, true
	case axSelDisclosed, axSelDisclosureLevel, axSelDisclosedRows, axSelDisclosedByRow:
		return v.outlineRow(n), true
	case axSelSelected:
		return n.Selected != platform.ToggleUnset, true
	case axSelSelectedChildren:
		return selectContainer(n.Role), true
	case axSelRows:
		return tableLike(n.Role), true
	case axSelIndex:
		_, ok := v.index(n.ID)
		return ok, true
	case axSelURL:
		return n.URL != "", true
	case axSelPlaceholder:
		return n.Placeholder != "", true
	case axSelIdentifier:
		return n.AutomationID != "", true
	case axSelOrientation:
		return n.Orientation != "", true
	case axSelValue:
		return axValueOf(n).kind != axNoValue, true
	case axSelLabel:
		return v.label(n) != "", true
	case axSelHelp:
		return n.Description != "", true
	case axSelRequired:
		return n.Kind == platform.AccessElement, true
	case axSelTitleFor:
		return len(v.titleFor(n)) > 0, true
	case axSelSelectedRows:
		return tableLike(n.Role), true
	case axSelSetSelectedRows:
		return tableLike(n.Role) && v.canSelect(n, v.rows(n.ID)), true
	case axSelSetSelectedKids:
		return selectContainer(n.Role) && v.canSelect(n, v.items(n.ID)), true
	case axSelSelectedCells, axSelRowCount, axSelColumnCount, axSelCellAt:
		return v.table(n.ID) != nil, true
	case axSelRowRange, axSelColumnRange:
		_, _, ok := v.cell(n)
		return ok, true
	case axSelRowHeaders, axSelColumnHeaders:
		if n.Role == "columnheader" && sel == axSelColumnHeaders || n.Role == "rowheader" && sel == axSelRowHeaders {
			return false, true
		}
		_, _, ok := v.cell(n)
		return ok || v.table(n.ID) != nil, true
	}
	return false, false
}

// --- the attribute API ---

// The AX server reads elements through the attribute API of the older
// NSAccessibility informal protocol (accessibilityAttributeNames,
// accessibilityAttributeValue: and the parameterized and settable
// variants). AppKit's own bridge from it to the methods of the
// NSAccessibility protocol does not see TelaAccessElement's methods (on
// macOS 26 it answered nil for AXRole and every other attribute but
// AXWindow, and an AX client saw no element), so the element implements
// the attribute API itself, mapping each attribute onto its own method
// (Chromium's and WebKit's elements implement this API too).

// axAttrKind says how an attribute's value comes from its method.
type axAttrKind uint8

const (
	attrObject      axAttrKind = iota // the method returns the object
	attrBool                          // a BOOL, boxed in an NSNumber
	attrInt                           // an NSInteger, boxed
	attrRange                         // an NSRange, in an NSValue
	attrRect                          // a CGRect, in an NSValue
	attrPosition                      // accessibilityFrame's origin, in an NSValue
	attrSize                          // accessibilityFrame's size, in an NSValue
	attrParent                        // accessibilityParent, its unignored ancestor
	attrOrientation                   // accessibilityOrientation as AXOrientation's string
	attrSort                          // accessibilitySortDirection as AXSortDirection's string
	// The attributes of the web, which have no method: a string (axWebText),
	// a number (axWebNumber), an element and an array of elements (axWebNodes).
	attrText
	attrNumber
	attrNode
	attrNodes
)

// axAttr is one attribute: its name, the method that answers it ("" when
// there is none), how, and the method that sets it ("" when it cannot be
// set).
type axAttr struct {
	name, sel string
	kind      axAttrKind
	set       string
}

// axAttrs are the attributes of TelaAccessElement, in the order
// accessibilityAttributeNames lists them.
var axAttrs = []axAttr{
	{"AXRole", "accessibilityRole", attrObject, ""},
	{"AXSubrole", "accessibilitySubrole", attrObject, ""},
	{"AXRoleDescription", axSelRoleDescription, attrObject, ""},
	{"AXDescription", axSelLabel, attrObject, ""},
	{"AXHelp", axSelHelp, attrObject, ""},
	{"AXValue", axSelValue, attrObject, axSelSetValue},
	{"AXValueDescription", axSelValueDescription, attrObject, ""},
	{"AXMinValue", axSelMinValue, attrObject, ""},
	{"AXMaxValue", axSelMaxValue, attrObject, ""},
	{"AXPlaceholderValue", axSelPlaceholder, attrObject, ""},
	{"AXIdentifier", axSelIdentifier, attrObject, ""},
	{"AXEnabled", "isAccessibilityEnabled", attrBool, ""},
	{"AXFocused", "isAccessibilityFocused", attrBool, axSelSetFocused},
	{"AXRequired", axSelRequired, attrBool, ""},
	{"AXExpanded", axSelExpanded, attrBool, axSelSetExpanded},
	{"AXDisclosing", axSelDisclosed, attrBool, axSelSetDisclosed},
	{"AXDisclosureLevel", axSelDisclosureLevel, attrInt, ""},
	{"AXSelected", axSelSelected, attrBool, axSelSetSelected},
	{"AXModal", "isAccessibilityModal", attrBool, ""},
	{"AXParent", "accessibilityParent", attrParent, ""},
	{"AXChildren", "accessibilityChildren", attrObject, ""},
	{"AXSelectedChildren", axSelSelectedChildren, attrObject, axSelSetSelectedKids},
	{"AXVisibleChildren", "", attrNodes, ""},
	{"AXRows", axSelRows, attrObject, ""},
	{"AXSelectedRows", axSelSelectedRows, attrObject, axSelSetSelectedRows},
	{"AXSelectedCells", axSelSelectedCells, attrObject, ""},
	{"AXRowCount", axSelRowCount, attrInt, ""},
	{"AXColumnCount", axSelColumnCount, attrInt, ""},
	{"AXARIARowCount", "", attrNumber, ""},
	{"AXARIAColumnCount", "", attrNumber, ""},
	{"AXRowIndexRange", axSelRowRange, attrRange, ""},
	{"AXColumnIndexRange", axSelColumnRange, attrRange, ""},
	{"AXARIARowIndex", "", attrNumber, ""},
	{"AXARIAColumnIndex", "", attrNumber, ""},
	{"AXRowHeaderUIElements", axSelRowHeaders, attrObject, ""},
	{"AXColumnHeaderUIElements", axSelColumnHeaders, attrObject, ""},
	{"AXIndex", axSelIndex, attrInt, ""},
	{"AXWindow", "accessibilityWindow", attrObject, ""},
	{"AXTopLevelUIElement", "accessibilityTopLevelUIElement", attrObject, ""},
	{"AXPosition", "accessibilityFrame", attrPosition, ""},
	{"AXSize", "accessibilityFrame", attrSize, ""},
	{"AXFrame", "accessibilityFrame", attrRect, ""},
	{"AXURL", axSelURL, attrObject, ""},
	{"AXOrientation", axSelOrientation, attrOrientation, ""},
	{"AXNumberOfCharacters", axSelNumChars, attrInt, ""},
	{"AXSelectedText", axSelSelectedText, attrObject, ""},
	{"AXSelectedTextRange", axSelSelectedRange, attrRange, axSelSetSelectedRange},
	{"AXInsertionPointLineNumber", axSelInsertionLine, attrInt, ""},
	{"AXVisibleCharacterRange", axSelVisibleRange, attrRange, ""},
	{"AXTitleUIElement", axSelTitleElement, attrObject, ""},
	{"AXServesAsTitleForUIElements", axSelTitleFor, attrObject, ""},
	{"AXLinkedUIElements", axSelLinkedElements, attrObject, ""},
	{"AXDisclosedRows", axSelDisclosedRows, attrObject, ""},
	{"AXDisclosedByRow", axSelDisclosedByRow, attrObject, ""},
	{"AXSortDirection", axSelSortDirection, attrSort, ""},
	{"AXLanguage", "", attrText, ""},
	{"AXInvalid", "", attrText, ""},
	{"AXARIACurrent", "", attrText, ""},
	{"AXKeyShortcutsValue", "", attrText, ""},
	{"AXActiveElement", "", attrNode, ""},
	{"AXDescribedBy", "", attrNodes, ""},
	{"AXErrorMessageElements", "", attrNodes, ""},
}

// axWebText returns the value of n's attribute name of kind attrText, "" for
// none: the names of AXWebConstants.h (public in macOS 26's SDK; WebKit and
// Chromium gave them long before) and AXLanguage, a BCP 47 tag.
func axWebText(v *axTree, n *platform.AccessNode, name string) string {
	switch name {
	case "AXLanguage":
		return v.tree.Language(n.ID)
	case "AXInvalid":
		if n.Has(platform.AccessInvalid) {
			return "true"
		}
	case "AXARIACurrent":
		return n.Current
	case "AXKeyShortcutsValue":
		return axKeyShortcuts(n.KeyShortcuts)
	}
	return ""
}

// axWebNumber returns the value of n's attribute name of kind attrNumber: the
// size of a whole table and where a cell is in it, from 1 (aria-rowcount...),
// of which AXRows and the index ranges have only what is in the tree.
func axWebNumber(v *axTree, n *platform.AccessNode, name string) (int, bool) {
	switch name {
	case "AXARIARowCount", "AXARIAColumnCount":
		if t := v.table(n.ID); t != nil {
			if name == "AXARIARowCount" {
				return t.RowCount, true
			}
			return t.ColCount, true
		}
	case "AXARIARowIndex", "AXARIAColumnIndex":
		if _, c, ok := v.cell(n); ok {
			if name == "AXARIARowIndex" {
				return c.RowIndex, true
			}
			return c.ColIndex, true
		}
	}
	return 0, false
}

// axWebNodes returns the elements of n's attribute name of kind attrNode or
// attrNodes.
func axWebNodes(v *axTree, n *platform.AccessNode, name string) []platform.AccessID {
	switch name {
	case "AXActiveElement":
		return one(v.activeDescendant(n.ID))
	case "AXDescribedBy":
		return v.stand(one(n.DescribedBy))
	case "AXErrorMessageElements":
		return v.stand(one(n.ErrorMessage))
	case "AXVisibleChildren":
		return v.visibleChildren(n)
	}
	return nil
}

// axKeyShortcuts returns aria-keyshortcuts with the names on Apple's keys, as
// WebKit: VoiceOver reads it as it is.
func axKeyShortcuts(s string) string {
	combos := strings.Fields(s)
	for i, combo := range combos {
		keys := strings.Split(combo, "+")
		for j, k := range keys {
			switch strings.ToLower(k) {
			case "meta":
				keys[j] = "Command"
			case "alt":
				keys[j] = "Option"
			}
		}
		combos[i] = strings.Join(keys, "+")
	}
	return strings.Join(combos, " ")
}

// axSort returns the sort direction of n, an NSAccessibilitySortDirection,
// and the value of AXSortDirection.
func axSort(n *platform.AccessNode) (int, string) {
	switch n.Sort {
	case "ascending":
		return 1, "AXAscendingSortDirection"
	case "descending":
		return 2, "AXDescendingSortDirection"
	}
	return 0, "AXUnknownSortDirection"
}

// axParamAttrs are the parameterized attributes, of text and of a table, each
// answered by the method named.
var axParamAttrs = []axAttr{
	{"AXStringForRange", axSelStringForRange, attrObject, ""},
	{"AXAttributedStringForRange", axSelAttributedString, attrObject, ""},
	{"AXLineForIndex", axSelLineForIndex, attrInt, ""},
	{"AXRangeForLine", axSelRangeForLine, attrRange, ""},
	{"AXBoundsForRange", axSelFrameForRange, attrRect, ""},
	{"AXRangeForIndex", axSelRangeForIndex, attrRange, ""},
	{"AXRangeForPosition", axSelRangeForPosition, attrRange, ""},
	{"AXStyleRangeForIndex", axSelStyleRange, attrRange, ""},
	{"AXCellForColumnAndRow", axSelCellAt, attrObject, ""},
}

// axAttrApplies reports whether the attribute a applies to node n: its
// method is allowed (axAllows), and a subrole exists.
func axAttrApplies(v *axTree, n *platform.AccessNode, a axAttr) bool {
	if a.name == "AXSubrole" {
		_, s := axRole(n)
		return s != ""
	}
	if a.name == "AXModal" {
		return n.Has(platform.AccessModal)
	}
	switch a.kind {
	case attrText:
		return axWebText(v, n, a.name) != ""
	case attrNumber:
		_, ok := axWebNumber(v, n, a.name)
		return ok
	case attrNode, attrNodes:
		return len(axWebNodes(v, n, a.name)) > 0
	}
	allowed, known := axAllows(v, n, a.sel)
	return !known || allowed
}

// axAttributeNames returns the attribute names of n.
func axAttributeNames(v *axTree, n *platform.AccessNode) []string {
	var out []string
	for _, a := range axAttrs {
		if axAttrApplies(v, n, a) {
			out = append(out, a.name)
		}
	}
	return out
}

// axParamAttributeNames returns the parameterized attribute names of n:
// those of text for a node with one, that of its cells for a table.
func axParamAttributeNames(v *axTree, n *platform.AccessNode) []string {
	var out []string
	for _, a := range axParamAttrs {
		if axAttrApplies(v, n, a) {
			out = append(out, a.name)
		}
	}
	return out
}

// axFindAttr returns the attribute called name among attrs.
func axFindAttr(attrs []axAttr, name string) (axAttr, bool) {
	for _, a := range attrs {
		if a.name == name {
			return a, true
		}
	}
	return axAttr{}, false
}

// axSettable reports whether the attribute name of n can be set: it has
// a setter that applies to n.
func axSettable(v *axTree, n *platform.AccessNode, name string) bool {
	a, ok := axFindAttr(axAttrs, name)
	if !ok || a.set == "" {
		return false
	}
	allowed, known := axAllows(v, n, a.set)
	return known && allowed
}

// axOrientationValue is the AXOrientation string of n.
func axOrientationValue(n *platform.AccessNode) string {
	switch n.Orientation {
	case "vertical":
		return "AXVerticalOrientation"
	case "horizontal":
		return "AXHorizontalOrientation"
	}
	return "AXUnknownOrientation"
}

// u16CharRange returns the UTF-16 range of the character at UTF-16
// offset u of s (AXRangeForIndex): two units for a surrogate pair; false
// past the end.
func u16CharRange(s string, u int) (loc, n int, ok bool) {
	if u < 0 || u >= u16Len(s) {
		return 0, 0, false
	}
	loc = utf16x.FromCodePoints(s, u16ToCP(s, u))
	n = 1
	if r, _ := utf8.DecodeRuneInString(s[utf16x.ToByte(s, loc):]); r >= 0x10000 {
		n = 2
	}
	return loc, n, true
}

// --- coordinates off the main thread ---

// screenRectIn converts r, window logical pixels (points, y down) of a
// view whose bounds are at (vx, vy) with height vh in screen coordinates
// (points, y up), to screen coordinates.
func screenRectIn(vx, vy, vh float64, r platform.Rect) (x, y, w, h float64) {
	return vx + float64(r.X), vy + vh - float64(r.Y) - float64(r.H), float64(r.W), float64(r.H)
}

// viewPointIn converts the screen point (px, py) to the view's
// coordinates, the inverse of screenRectIn.
func viewPointIn(vx, vy, vh, px, py float64) (x, y float32) {
	return float32(px - vx), float32(vy + vh - py)
}

// --- name-based actions ---

// axActionTable maps the AX action names of the name-based API
// (accessibilityActionNames, accessibilityPerformAction:) onto the
// tree's actions, with English descriptions for the ones AppKit's
// NSAccessibilityActionDescription does not know.
var axActionTable = []struct {
	name   string
	action platform.AccessAction
	desc   string
}{
	{"AXPress", platform.AccessActionDefault, "press"},
	{"AXIncrement", platform.AccessActionIncrement, "increment"},
	{"AXDecrement", platform.AccessActionDecrement, "decrement"},
	{"AXShowMenu", platform.AccessActionShowMenu, "show menu"},
	{axScrollToVisible, platform.AccessActionScrollIntoView, "scroll to visible"},
}

// axScrollToVisible is the AX action of scrolling into view, which has
// no method of its own in the NSAccessibility protocol.
const axScrollToVisible = "AXScrollToVisible"

// axActionNames returns the AX action names of n's actions.
func axActionNames(n *platform.AccessNode) []string {
	var out []string
	for _, a := range axActionTable {
		if n.Actions.Has(a.action) {
			out = append(out, a.name)
		}
	}
	return out
}

// axActionNamed returns the action of an AX action name.
func axActionNamed(name string) (platform.AccessAction, bool) {
	for _, a := range axActionTable {
		if a.name == name {
			return a.action, true
		}
	}
	return 0, false
}

// axActionDescription returns the English description of an AX action
// name (the name itself when unknown).
func axActionDescription(name string) string {
	for _, a := range axActionTable {
		if a.name == name {
			return a.desc
		}
	}
	return name
}

// --- notifications ---

// axNoteKind is an NSAccessibility notification the bridge posts.
type axNoteKind uint8

const (
	noteDestroyed axNoteKind = iota
	noteLayout
	noteRowCount
	noteValue
	noteTitle
	noteSelectedText
	noteSelectedChildren
	noteSelectedRows
	noteSelectedCells
	noteExpanded
	noteRowExpanded
	noteRowCollapsed
	noteInvalid
	noteCurrent
	noteSort
	noteFocus
	noteAnnounce

	noteKindCount
)

// axNoteNames are the notifications' AppKit constants and their values
// (stable strings of the AX API, used when AppKit lacks a constant; the
// expanded, invalid, current and sort direction ones are of AXWebConstants.h,
// macros without a symbol).
var axNoteNames = [noteKindCount][2]string{
	{"NSAccessibilityUIElementDestroyedNotification", "AXUIElementDestroyed"},
	{"NSAccessibilityLayoutChangedNotification", "AXLayoutChanged"},
	{"NSAccessibilityRowCountChangedNotification", "AXRowCountChanged"},
	{"NSAccessibilityValueChangedNotification", "AXValueChanged"},
	{"NSAccessibilityTitleChangedNotification", "AXTitleChanged"},
	{"NSAccessibilitySelectedTextChangedNotification", "AXSelectedTextChanged"},
	{"NSAccessibilitySelectedChildrenChangedNotification", "AXSelectedChildrenChanged"},
	{"NSAccessibilitySelectedRowsChangedNotification", "AXSelectedRowsChanged"},
	{"NSAccessibilitySelectedCellsChangedNotification", "AXSelectedCellsChanged"},
	{"", "AXExpandedChanged"},
	{"NSAccessibilityRowExpandedNotification", "AXRowExpanded"},
	{"NSAccessibilityRowCollapsedNotification", "AXRowCollapsed"},
	{"", "AXInvalidStatusChanged"},
	{"", "AXCurrentStateChanged"},
	{"", "AXSortDirectionChanged"},
	{"NSAccessibilityFocusedUIElementChangedNotification", "AXFocusedUIElementChanged"},
	{"NSAccessibilityAnnouncementRequestedNotification", "AXAnnouncementRequested"},
}

func (k axNoteKind) String() string {
	if k < noteKindCount {
		return axNoteNames[k][1]
	}
	return "AXNote(" + strconv.Itoa(int(k)) + ")"
}

// axNote is one notification: its kind, the node it is about (0: the
// window, for the layout, a focus on no element and announcements) and
// an announcement's text and priority.
type axNote struct {
	kind      axNoteKind
	id        platform.AccessID
	text      string
	assertive bool
}

func (n axNote) String() string {
	s := n.kind.String()
	if n.id != 0 {
		s += " " + strconv.FormatUint(uint64(n.id), 10)
	}
	if n.kind == noteAnnounce {
		s += " " + strconv.Quote(n.text)
		if n.assertive {
			s += " high"
		} else {
			s += " medium"
		}
	}
	return s
}

// changedTables returns, in tree order, the exposed table-like nodes of
// cur whose rows update u (which turned old into cur, and left the nodes
// lost no longer exposed) may have changed: every table of a tree built in
// full, else the table-like exposed ancestors of the changed nodes and of
// the nodes lost (and those nodes themselves). A table's rows change only
// below it, where the update changed something.
func (cur *axTree) changedTables(old *axTree, u *platform.AccessUpdate, lost []platform.AccessID) []platform.AccessID {
	var tables []platform.AccessID
	if cur.full {
		cur.walk(cur.root(), func(n *platform.AccessNode) bool {
			if tableLike(n.Role) {
				tables = append(tables, n.ID)
			}
			return true
		})
		return tables
	}
	found := map[platform.AccessID]bool{}
	add := func(t *platform.AccessTree, seen map[platform.AccessID]bool, id platform.AccessID) {
		for ; id != 0; id, _ = t.Parent(id) {
			if seen[id] {
				return
			}
			seen[id] = true
			if n := cur.node(id); n != nil && tableLike(n.Role) && !found[id] {
				found[id] = true
				tables = append(tables, id)
			}
		}
	}
	seen := map[platform.AccessID]bool{}
	for i := range u.Nodes {
		add(cur.tree, seen, u.Nodes[i].ID)
	}
	seen = map[platform.AccessID]bool{}
	for _, id := range lost {
		add(old.tree, seen, id)
	}
	// Tree order: by the path of child indexes from the root.
	path := func(id platform.AccessID) []int {
		var p []int
		for id != 0 {
			parent, _ := cur.tree.Parent(id)
			if parent == 0 {
				break
			}
			pn, _ := cur.tree.Node(parent)
			p = append(p, slices.Index(pn.Children, id))
			id = parent
		}
		slices.Reverse(p)
		return p
	}
	paths := make(map[platform.AccessID][]int, len(tables))
	for _, t := range tables {
		paths[t] = path(t)
	}
	slices.SortFunc(tables, func(a, b platform.AccessID) int { return slices.Compare(paths[a], paths[b]) })
	return tables
}

// axNotes returns the notifications that update u, which turned the tree
// old (nil: the first update since the activation) into cur, posts, in
// order: the elements destroyed (exposed in old, not in cur), one layout
// change when the exposed structure changed (or for the first tree,
// which AppKit asked for and got empty), the row count changes of
// tables, then for each changed node that is exposed in both its value,
// title, text selection, the selection of its container, its expanded and
// invalid states, aria-current and its sort direction, then the selection of
// the static text (on the texts of its two ends) and the focus when they moved,
// and the announcements.
func axNotes(old, cur *axTree, u *platform.AccessUpdate) []axNote {
	var notes []axNote
	announce := func() []axNote {
		for _, a := range u.Announcements {
			if strings.TrimSpace(a.Text) != "" {
				notes = append(notes, axNote{kind: noteAnnounce, text: a.Text, assertive: a.Assertive})
			}
		}
		return notes
	}
	if old == nil {
		notes = append(notes, axNote{kind: noteLayout})
		return announce()
	}
	destroyed := cur.lostSince(old)
	for _, id := range destroyed {
		notes = append(notes, axNote{kind: noteDestroyed, id: id})
	}
	layout := len(destroyed) > 0 || old.root() != cur.root()
	checked := map[platform.AccessID]bool{}
	for i := range u.Nodes {
		id := u.Nodes[i].ID
		if !old.exposed(id) && cur.exposed(id) {
			layout = true
		}
		a := cur.exposedAncestor(id)
		if !checked[a] {
			checked[a] = true
			if !slices.Equal(old.kids(a), cur.kids(a)) {
				layout = true
			}
		}
	}
	if layout {
		notes = append(notes, axNote{kind: noteLayout})
		for _, t := range cur.changedTables(old, u, destroyed) {
			if old.exposed(t) && len(old.rows(t)) != len(cur.rows(t)) {
				notes = append(notes, axNote{kind: noteRowCount, id: t})
			}
		}
	}
	containers := map[axNote]bool{}
	for i := range u.Nodes {
		n := &u.Nodes[i]
		o := old.node(n.ID)
		if o == nil || !cur.exposed(n.ID) {
			continue
		}
		if axValueOf(o) != axValueOf(n) || o.Value != n.Value || o.Range != n.Range {
			notes = append(notes, axNote{kind: noteValue, id: n.ID})
		}
		if o.Name != n.Name {
			notes = append(notes, axNote{kind: noteTitle, id: n.ID})
		}
		if _, isText := axText(n); isText && (o.Selection != n.Selection || o.HasSelection != n.HasSelection) {
			notes = append(notes, axNote{kind: noteSelectedText, id: n.ID})
		}
		if o.Selected != n.Selected {
			note := axNote{kind: noteSelectedChildren, id: cur.container(n.ID)}
			if c := cur.node(note.id); c != nil && tableLike(c.Role) && c.Role != "tree" {
				switch {
				case n.Role == "row":
					note.kind = noteSelectedRows
				case n.IsCell():
					note.kind = noteSelectedCells
				}
			}
			if note.id != cur.root() && !containers[note] {
				containers[note] = true
				notes = append(notes, note)
			}
		}
		if o.Expanded != n.Expanded {
			switch {
			case (n.Role == "treeitem" || n.Role == "row") && n.Expanded == platform.ToggleTrue:
				notes = append(notes, axNote{kind: noteRowExpanded, id: n.ID})
			case (n.Role == "treeitem" || n.Role == "row") && o.Expanded == platform.ToggleTrue:
				notes = append(notes, axNote{kind: noteRowCollapsed, id: n.ID})
			default:
				notes = append(notes, axNote{kind: noteExpanded, id: n.ID})
			}
		}
		if o.Has(platform.AccessInvalid) != n.Has(platform.AccessInvalid) {
			notes = append(notes, axNote{kind: noteInvalid, id: n.ID})
		}
		if o.Current != n.Current {
			notes = append(notes, axNote{kind: noteCurrent, id: n.ID})
		}
		if o.Sort != n.Sort {
			notes = append(notes, axNote{kind: noteSort, id: n.ID})
		}
		if o.RowCount != n.RowCount && tableLike(n.Role) && !slices.Contains(notes, axNote{kind: noteRowCount, id: n.ID}) {
			notes = append(notes, axNote{kind: noteRowCount, id: n.ID})
		}
	}
	if was, is := old.tree.Selection(), cur.tree.Selection(); was != is {
		if is == (platform.AccessTextRange{}) {
			is = was // cleared: the texts that had it
		}
		ends := []platform.AccessID{is.Focus.Node, is.Anchor.Node}
		for i, id := range ends {
			if n := cur.node(id); n != nil && n.Kind == platform.AccessText && !slices.Contains(ends[:i], id) {
				notes = append(notes, axNote{kind: noteSelectedText, id: id})
			}
		}
	}
	if f := cur.focus(); f != old.focus() || old.tree.Focus() != cur.tree.Focus() {
		if f == cur.root() {
			f = 0
		}
		notes = append(notes, axNote{kind: noteFocus, id: f})
	}
	return announce()
}
