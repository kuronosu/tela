package platformtest

import (
	"fmt"

	"github.com/kuronosu/tela/internal/platform"
)

// AccessList is a window that shows a long list, not virtual, for the
// benchmarks of a scroll in the bridges (ADR-277): a scroll container with
// Rows rows in groups of 20, six nodes each, the tree of internal/core's
// BenchmarkAccessScroll10k.
type AccessList struct {
	u  platform.AccessUpdate
	at float32
}

// AccessNotch is how far Notch scrolls.
const AccessNotch = 120

// NewAccessList returns the list with rows rows.
func NewAccessList(rows int) *AccessList {
	l := &AccessList{}
	add := func(n platform.AccessNode) platform.AccessID {
		n.ID = platform.AccessID(len(l.u.Nodes) + 1)
		l.u.Nodes = append(l.u.Nodes, n)
		return n.ID
	}
	text := func(s string, r platform.Rect) platform.AccessID {
		line := platform.AccessLine{End: len(s), Rect: r}
		chars := make([]platform.AccessChar, len(s))
		for i := range chars {
			chars[i] = platform.AccessChar{Start: i, End: i + 1, Rect: platform.Rect{X: r.X + 8*float32(i), Y: r.Y, W: 8, H: r.H}}
		}
		return add(platform.AccessNode{Kind: platform.AccessText, Text: s, States: platform.AccessInline, Bounds: r,
			Layout: platform.FixedAccessText([]platform.AccessLine{line}, [][]platform.AccessChar{chars})})
	}
	view := platform.Rect{W: 800, H: 600}
	root := add(platform.AccessNode{Kind: platform.AccessRoot, Bounds: view})
	box := add(platform.AccessNode{Role: "generic", States: platform.AccessScrollable, Bounds: view,
		Actions: platform.AccessActionsOf(platform.AccessActionScrollBy)})
	height := float32(rows) * 28
	list := add(platform.AccessNode{Role: "generic", Bounds: platform.Rect{W: 800, H: height}})
	l.node(root).Children, l.node(box).Children = []platform.AccessID{box}, []platform.AccessID{list}
	l.node(box).Scroll = platform.AccessScroll{ViewW: 800, ViewH: 600, ContentW: 800, ContentH: height}
	var groups []platform.AccessID
	for g := 0; g < rows; g += 20 {
		var kids []platform.AccessID
		for i := g; i < min(g+20, rows); i++ {
			y := float32(i) * 28
			check := add(platform.AccessNode{Role: "checkbox", Name: fmt.Sprintf("Row %d", i), Checked: platform.ToggleFalse, Bounds: platform.Rect{X: 8, Y: y + 6, W: 16, H: 16}})
			at := platform.Rect{X: 32, Y: y + 4, W: 700, H: 20}
			name := add(platform.AccessNode{Role: "generic", Bounds: at, Children: []platform.AccessID{text(fmt.Sprintf("Item number %d", i), at)}})
			at.X, at.W = 740, 40
			num := add(platform.AccessNode{Role: "generic", Bounds: at, Children: []platform.AccessID{text(fmt.Sprint(i), at)}})
			kids = append(kids, add(platform.AccessNode{Role: "generic", Bounds: platform.Rect{Y: y, W: 800, H: 28}, Children: []platform.AccessID{check, name, num}}))
		}
		groups = append(groups, add(platform.AccessNode{Role: "group", Bounds: platform.Rect{Y: float32(g) * 28, W: 800, H: float32(len(kids)) * 28}, Children: kids}))
	}
	l.node(list).Children = groups
	l.u.Root, l.u.Focus = root, root
	return l
}

func (l *AccessList) node(id platform.AccessID) *platform.AccessNode { return &l.u.Nodes[id-1] }

// First returns the update with the whole tree.
func (l *AccessList) First() platform.AccessUpdate { return l.u.Clone() }

// Notch scrolls the list down by a notch, up again from the tenth, and
// returns the update of it.
func (l *AccessList) Notch() platform.AccessUpdate {
	d := float32(AccessNotch)
	if l.at >= 10*AccessNotch {
		d = -l.at
	}
	l.at += d
	l.node(2).Scroll.Y = l.at
	u := platform.AccessUpdate{Root: l.u.Root, Focus: l.u.Focus}
	u.Nodes = append(u.Nodes, l.node(2).Clone())
	for i := 2; i < len(l.u.Nodes); i++ {
		n := &l.u.Nodes[i]
		n.Bounds.Y -= d
		if n.Layout != nil {
			lines, chars := n.Layout.Lines(), n.Layout.Chars(0)
			line, moved := lines[0], make([]platform.AccessChar, len(chars))
			line.Rect.Y -= d
			for j, c := range chars {
				c.Rect.Y -= d
				moved[j] = c
			}
			n.Layout = platform.FixedAccessText([]platform.AccessLine{line}, [][]platform.AccessChar{moved})
		}
		u.Nodes = append(u.Nodes, n.Clone())
	}
	return u
}

// IDs returns the nodes that u holds.
func (l *AccessList) IDs(u *platform.AccessUpdate) []platform.AccessID {
	ids := make([]platform.AccessID, len(u.Nodes))
	for i := range u.Nodes {
		ids[i] = u.Nodes[i].ID
	}
	return ids
}
