package semantics

import "slices"

// Positions in sets (aria-posinset and aria-setsize), computed as
// Chromium's accessibility tree does (ui/accessibility/ax_node.cc,
// GetPosInSet and GetSetSize over the ordered set items), simplified.
//
// A set is a container of one of the set roles (listbox, menu, menubar,
// tablist, radiogroup, tree, list, directory, group) and its items are the
// descendants of the matching item roles (setItems) that are not hidden,
// found through every other node but not inside an item or a nested set
// container: an option of a listbox, the menu items of a menu or menubar
// (menuitem, menuitemcheckbox and menuitemradio count together), a tab of
// a tablist, a radio of a radiogroup, a tree item of a tree, a list item of
// a list or directory, and the options, menu items, tree items and list
// items of a group (a group of options in a listbox, of radios in a menu,
// the children of a tree item, are sets of their own). Rows are not: a
// table numbers them with AriaRowIndex.
//
// An item's position is its AriaPosInSet when given, else one more than
// the previous item's (1 for the first); the set's size is the
// container's AriaSetSize when given (-1: unknown), else the number of
// items or the largest position if that is larger; an item's own
// AriaSetSize wins. Items that are not in a set container (an option in
// a plain Div) get none.
//
// The tree items of one container (a flat tree, without groups) are split
// by AriaLevel, as Chromium splits them: those of a level are a set until
// one of a lower level. An item without a level is of level 1, and the
// container's AriaSetSize is that of its lowest level.
//
// Chromium also numbers radios without a radiogroup by their name, the
// name attribute of an <input type=radio>: Tela has no such element, and
// one with the radio role has no name in Chromium either.

// setClass is a class of item roles that count together in a set.
type setClass uint8

const (
	setNone setClass = iota
	setOption
	setMenuItem
	setTab
	setRadio
	setTreeItem
	setListItem
)

// itemClass returns the set class of an item role.
func itemClass(role string) setClass {
	switch role {
	case "option":
		return setOption
	case "menuitem", "menuitemcheckbox", "menuitemradio":
		return setMenuItem
	case "tab":
		return setTab
	case "radio":
		return setRadio
	case "treeitem":
		return setTreeItem
	case "listitem":
		return setListItem
	}
	return setNone
}

// setContainer reports whether role is a set container, and whether it
// takes items of class c.
func setContainer(role string, c setClass) (container, takes bool) {
	switch role {
	case "listbox":
		return true, c == setOption
	case "menu", "menubar":
		return true, c == setMenuItem
	case "tablist":
		return true, c == setTab
	case "radiogroup":
		return true, c == setRadio
	case "tree":
		return true, c == setTreeItem
	case "list", "directory":
		return true, c == setListItem
	case "group":
		return true, c == setOption || c == setMenuItem || c == setTreeItem || c == setListItem
	}
	return false, false
}

// FillSetPositions computes the PosInSet and SetSize of the items of every
// set in the tree rooted at root (see the comment above). The values set
// on the nodes before the call are the explicit ones (AriaPosInSet,
// AriaSetSize); it must run once per tree.
func FillSetPositions(root *Node) {
	var items []*Node
	var vals []setVals
	root.Walk(func(n *Node) bool {
		if n.Kind != KindElement || n.Has(StateHidden) {
			return n.Kind == KindRoot
		}
		if c, _ := setContainer(n.Role, setNone); !c {
			return true
		}
		items = collectItems(n, items[:0])
		vals = vals[:0]
		for _, it := range items {
			vals = append(vals, setVals{it.PosInSet, it.SetSize})
		}
		numberItems(n, items, vals)
		for i, it := range items {
			it.PosInSet, it.SetSize = vals[i].pos, vals[i].size
		}
		return true
	})
}

// collectItems appends to items the item descendants of container n (see
// the comment above).
func collectItems(n *Node, items []*Node) []*Node {
	for _, c := range n.Children {
		if c.Kind != KindElement || c.Has(StateHidden) {
			continue
		}
		if itemClass(c.Role) != setNone {
			items = append(items, c)
			continue
		}
		if container, _ := setContainer(c.Role, setNone); container {
			continue
		}
		items = collectItems(c, items)
	}
	return items
}

// NumberSet computes the PosInSet and SetSize of the items of n, if n is a
// set container, as FillSetPositions does for every set of a tree: the
// incremental form, for a builder that shares unchanged subtrees between
// trees (package core, ADR-277). The explicit values are the nodes'
// AriaPosInSet and AriaSetSize, since PosInSet and SetSize may hold values
// computed for an earlier tree. An item whose values differ is
// changed through writable, which returns a node the call may modify: the
// node itself when it was made for this tree, else a copy that takes its
// place; the nodes between n and the item are replaced the same way, so
// that no shared node is modified. writable(n) must return n.
func NumberSet(n *Node, writable func(*Node) *Node) {
	if c, _ := setContainer(n.Role, setNone); !c || n.Kind != KindElement {
		return
	}
	items := collectItems(n, nil)
	if len(items) == 0 {
		return
	}
	vals := make([]setVals, len(items))
	for i, it := range items {
		vals[i] = setVals{it.AriaPosInSet, it.AriaSetSize}
	}
	numberItems(n, items, vals)
	i := 0
	applySet(n, vals, &i, writable)
}

// SameItems reports whether the items of a set stay as they are numbered when b
// takes the place of a below its container: b holds the same items, with the
// numbers they have in a.
func SameItems(a, b *Node) bool {
	if a == b {
		return true
	}
	none := func(n *Node) bool { return n.Kind != KindElement || n.Has(StateHidden) }
	if none(a) || none(b) {
		return none(a) && none(b)
	}
	c := itemClass(a.Role)
	if c != itemClass(b.Role) {
		return false
	}
	if c != setNone {
		return a.Level == b.Level && a.AriaPosInSet == b.AriaPosInSet && a.AriaSetSize == b.AriaSetSize &&
			a.PosInSet == b.PosInSet && a.SetSize == b.SetSize
	}
	ca, _ := setContainer(a.Role, setNone)
	cb, _ := setContainer(b.Role, setNone)
	if ca || cb {
		return ca == cb
	}
	return slices.EqualFunc(a.Children, b.Children, SameItems)
}

// setVals are the position and set size of an item.
type setVals struct{ pos, size int }

// numberItems numbers the items of container n in vals, which holds their
// explicit values.
func numberItems(n *Node, items []*Node, vals []setVals) {
	for _, c := range [...]setClass{setOption, setMenuItem, setTab, setRadio, setTreeItem, setListItem} {
		if _, takes := setContainer(n.Role, c); !takes {
			continue
		}
		var set []int
		for i, it := range items {
			if itemClass(it.Role) == c {
				set = append(set, i)
			}
		}
		if c == setTreeItem {
			numberLevels(n.SetSize, items, vals, set)
		} else {
			numberSet(n.SetSize, vals, set)
		}
	}
}

// numberLevels numbers the tree items set, of one container, by their
// levels: those of a level are a set until one of a lower level.
func numberLevels(setSize int, items []*Node, vals []setVals, set []int) {
	level := func(i int) int { return max(items[i].Level, 1) }
	for len(set) > 0 {
		top := level(set[0])
		for _, i := range set {
			top = min(top, level(i))
		}
		var own, below []int
		for _, i := range set {
			if level(i) > top {
				below = append(below, i)
				continue
			}
			numberLevels(0, items, vals, below)
			own, below = append(own, i), nil
		}
		numberSet(setSize, vals, own)
		set = below
		setSize = 0
	}
}

// numberSet numbers the items set (indices of vals) of one set; setSize is
// the container's explicit AriaSetSize.
func numberSet(setSize int, vals []setVals, set []int) {
	pos, largest := 0, 0
	for _, i := range set {
		if vals[i].pos > 0 {
			pos = vals[i].pos
		} else {
			pos++
			vals[i].pos = pos
		}
		largest = max(largest, pos)
	}
	size := setSize
	if size == 0 {
		size = max(len(set), largest)
	}
	for _, i := range set {
		if vals[i].size == 0 {
			vals[i].size = size
		}
	}
}

// applySet writes vals to the items below x, in collectItems' order (i is
// the next one), and returns x or the node that replaces it.
func applySet(x *Node, vals []setVals, i *int, writable func(*Node) *Node) *Node {
	var kids []*Node
	for j, c := range x.Children {
		if c.Kind != KindElement || c.Has(StateHidden) {
			continue
		}
		nc := c
		switch {
		case itemClass(c.Role) != setNone:
			v := vals[*i]
			*i++
			if c.PosInSet != v.pos || c.SetSize != v.size {
				nc = writable(c)
				nc.PosInSet, nc.SetSize = v.pos, v.size
			}
		default:
			if container, _ := setContainer(c.Role, setNone); container {
				continue
			}
			nc = applySet(c, vals, i, writable)
		}
		if nc != c {
			if kids == nil {
				kids = append([]*Node(nil), x.Children...)
			}
			kids[j] = nc
		}
	}
	if kids == nil {
		return x
	}
	w := writable(x)
	w.Children = kids
	return w
}
