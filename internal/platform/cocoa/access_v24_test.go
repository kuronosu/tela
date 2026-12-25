package cocoa

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

// Tests of what the bridge does with contract v24 (ADR-387): where the cells
// of a table are, and selecting in a list.

// axTableTree is a grid of 100 rows and 6 columns that shows rows 1 and 41 to
// 42 and columns 1, 3 and 4 (a header row; "Ana", whose row header covers two
// rows; and a row with a cell that covers two columns), a list where several
// options can be selected, and a slider with its label.
func axTableTree() platform.AccessUpdate {
	root := platform.AccessNode{ID: 1, Kind: platform.AccessRoot, Bounds: platform.Rect{W: 400, H: 300}, Children: []platform.AccessID{2, 30, 40, 42}}
	grid := el(2, "grid", "People", 3, 10, 20)
	grid.RowCount, grid.ColCount = 100, 6
	grid.Bounds = platform.Rect{W: 100, H: 40}
	head := el(3, "row", "", 4, 5, 6)
	name, age, town := el(4, "columnheader", "Name"), el(5, "columnheader", "Age"), el(6, "columnheader", "Town")
	name.ColIndex, age.ColIndex, town.ColIndex = 1, 3, 4
	name.Sort = "ascending"
	one := el(10, "row", "", 11, 12, 13)
	one.RowIndex, one.Selected = 41, platform.ToggleTrue
	ana, n, x := el(11, "rowheader", "Ana"), el(12, "gridcell", "30"), el(13, "gridcell", "Lugo")
	ana.RowSpan, n.ColIndex, x.ColIndex = 2, 3, 4
	x.Selected = platform.ToggleTrue
	two := el(20, "row", "", 21)
	two.Selected = platform.ToggleFalse
	wide := el(21, "gridcell", "Unknown")
	wide.ColIndex, wide.ColSpan = 3, 2
	list := el(30, "listbox", "Fruit", 31, 32, 33)
	list.States, list.Bounds, list.Origin = platform.AccessScrollable, platform.Rect{Y: 40, W: 100, H: 40}, platform.Point{Y: 40}
	list.Actions = platform.AccessActionsOf(platform.AccessActionClearSelection)
	nodes := []platform.AccessNode{root, grid, head, name, age, town, one, ana, n, x, two, wide}
	for i, s := range []string{"Apple", "Banana", "Cherry"} {
		o := el(platform.AccessID(31+i), "option", s)
		o.Selected = platform.ToggleFalse
		o.Actions = platform.AccessActionsOf(platform.AccessActionDefault, platform.AccessActionSelect,
			platform.AccessActionAddToSelection, platform.AccessActionRemoveFromSelection)
		o.Bounds, o.Scroller = platform.Rect{Y: 20 * float32(i), W: 100, H: 20}, 30
		if i == 0 {
			o.Selected = platform.ToggleTrue
		}
		nodes = append(nodes, o)
	}
	label := el(40, "paragraph", "", 41)
	slider := el(42, "slider", "Volume")
	slider.LabelledBy = []platform.AccessID{40}
	return platform.AccessUpdate{Nodes: append(nodes, list, label, txt(41, "Volume"), slider), Root: 1, Focus: 1}
}

func TestAXTable(t *testing.T) {
	v := newAXTree(applyTree(t, nil, axTableTree()))
	for _, c := range []struct {
		id                   platform.AccessID
		row, rows, col, cols int
		ariaRow, ariaCol     int
		rowHeads, colHeads   []platform.AccessID
	}{
		{4, 0, 1, 0, 1, 1, 1, nil, nil},
		{11, 1, 2, 0, 1, 41, 1, nil, []platform.AccessID{4}},
		{12, 1, 1, 1, 1, 41, 3, []platform.AccessID{11}, []platform.AccessID{5}},
		{21, 2, 1, 1, 2, 42, 3, []platform.AccessID{11}, []platform.AccessID{5, 6}},
	} {
		n := v.node(c.id)
		_, at, ok := v.cell(n)
		if !ok || at.Row != c.row || at.RowSpan != c.rows || at.Col != c.col || at.ColSpan != c.cols {
			t.Errorf("cell %d is at %+v, %v; want %+v", c.id, at, ok, c)
		}
		row, _ := axWebNumber(v, n, "AXARIARowIndex")
		col, _ := axWebNumber(v, n, "AXARIAColumnIndex")
		if row != c.ariaRow || col != c.ariaCol {
			t.Errorf("cell %d has the indices %d, %d; want %d, %d", c.id, row, col, c.ariaRow, c.ariaCol)
		}
		if r, h := v.headers(n, false), v.headers(n, true); !slices.Equal(r, c.rowHeads) || !slices.Equal(h, c.colHeads) {
			t.Errorf("cell %d has the headers %v and %v, want %v and %v", c.id, r, h, c.rowHeads, c.colHeads)
		}
	}
	grid := v.node(2)
	rows, _ := axWebNumber(v, grid, "AXARIARowCount")
	cols, _ := axWebNumber(v, grid, "AXARIAColumnCount")
	if got := v.table(2); rows != 100 || cols != 6 || len(got.Rows) != 3 || got.Cols != 3 || got.At(2, 0) != 11 {
		t.Errorf("the grid has %d, %d of %d, %d; its cell 2, 0 is %d", len(got.Rows), got.Cols, rows, cols, got.At(2, 0))
	}
	if r, h := v.headers(grid, false), v.headers(grid, true); !slices.Equal(r, []platform.AccessID{11}) || !slices.Equal(h, []platform.AccessID{4, 5, 6}) {
		t.Errorf("the grid's headers are %v and %v", r, h)
	}
	if r, c := v.selectedRows(2), v.selectedCells(2); !slices.Equal(r, []platform.AccessID{10}) || !slices.Equal(c, []platform.AccessID{13}) {
		t.Errorf("selected rows %v, cells %v; want 10 and 13", r, c)
	}
	common := "AXRole AXRoleDescription %sAXEnabled AXFocused AXRequired %sAXParent AXChildren %sAXWindow AXTopLevelUIElement AXPosition AXSize AXFrame"
	for id, want := range map[platform.AccessID]string{
		2: fmt.Sprintf(common, "AXDescription ", "", "AXSelectedChildren AXRows AXSelectedRows AXSelectedCells AXRowCount AXColumnCount "+
			"AXARIARowCount AXARIAColumnCount AXRowHeaderUIElements AXColumnHeaderUIElements "),
		4: fmt.Sprintf(common, "AXDescription ", "", "AXRowIndexRange AXColumnIndexRange AXARIARowIndex AXARIAColumnIndex "+
			"AXRowHeaderUIElements ") + " AXSortDirection",
		30: fmt.Sprintf(common, "AXDescription ", "", "AXSelectedChildren AXVisibleChildren "),
	} {
		if got := strings.Join(axAttributeNames(v, v.node(id)), " "); got != want {
			t.Errorf("attributes of %d:\n got %s\nwant %s", id, got, want)
		}
	}
	if got := axParamAttributeNames(v, grid); !slices.Equal(got, []string{"AXCellForColumnAndRow"}) {
		t.Errorf("parameterized attributes of the grid = %v", got)
	}
	if got := v.visibleChildren(v.node(30)); !slices.Equal(got, []platform.AccessID{31, 32}) {
		t.Errorf("the list shows %v, want 31 and 32", got)
	}
	// The list scrolled by an item sends itself alone.
	list := v.node(30).Clone()
	list.Origin.Y -= 20
	down := updateAXTree(v, applyTree(t, v.tree, platform.AccessUpdate{Root: v.root(), Focus: v.root(), Nodes: []platform.AccessNode{list}}), []platform.AccessID{30}, nil)
	if got := down.visibleChildren(down.node(30)); !slices.Equal(got, []platform.AccessID{32, 33}) {
		t.Errorf("the scrolled list shows %v, want 32 and 33", got)
	}
	if got := v.titleFor(v.node(41)); !slices.Equal(got, []platform.AccessID{42}) || v.titleFor(v.node(40)) != nil {
		t.Errorf("the label is the title of %v, want 42", got)
	}
}

func TestAXSelect(t *testing.T) {
	const def, only, add, remove, clearAll = platform.AccessActionDefault, platform.AccessActionSelect,
		platform.AccessActionAddToSelection, platform.AccessActionRemoveFromSelection, platform.AccessActionClearSelection
	type ids = []platform.AccessID
	for _, c := range []struct {
		name      string
		container platform.AccessActions
		item      platform.AccessActions
		was, want ids
		out       string
	}{
		{"several, another", platform.AccessActionsOf(clearAll), platform.AccessActionsOf(def, only, add, remove), ids{31}, ids{32}, "select 32"},
		{"several, one more", 0, platform.AccessActionsOf(def, only, add, remove), ids{31}, ids{33, 31}, "add-to-selection 33"},
		{"several, others", 0, platform.AccessActionsOf(def, only, add, remove), ids{31}, ids{33, 32}, "select 32; add-to-selection 33"},
		{"several, from none", 0, platform.AccessActionsOf(def, only, add, remove), nil, ids{31, 32}, "select 31; add-to-selection 32"},
		{"several, less", 0, platform.AccessActionsOf(def, only, add, remove), ids{31, 32, 33}, ids{32}, "select 32"},
		{"several, as it is", 0, platform.AccessActionsOf(def, only, add, remove), ids{31}, ids{31}, ""},
		{"several, none", platform.AccessActionsOf(clearAll), platform.AccessActionsOf(def, only, add, remove), ids{31, 32}, nil, "clear-selection 30"},
		{"one needed, none", 0, platform.AccessActionsOf(def, only), ids{31}, nil, ""},
		{"one, two asked", 0, platform.AccessActionsOf(def, only), ids{31}, ids{31, 32}, "select 31"},
		{"clicks, another", 0, platform.AccessActionsOf(def), ids{31}, ids{32}, "default 32"},
		{"clicks, as it is", 0, platform.AccessActionsOf(def), ids{31}, ids{31}, ""},
		{"not an item", 0, platform.AccessActionsOf(def, only), ids{31}, ids{32, 12}, "select 32"},
		{"no actions", 0, 0, ids{31}, ids{32}, ""},
	} {
		u := axTableTree()
		for i := range u.Nodes {
			switch n := &u.Nodes[i]; {
			case n.ID == 30:
				n.Actions = c.container
			case n.Role == "option":
				n.Actions, n.Selected = c.item, platform.ToggleFalse
				if slices.Contains(c.was, n.ID) {
					n.Selected = platform.ToggleTrue
				}
			}
		}
		v := newAXTree(applyTree(t, nil, u))
		list := v.node(30)
		var out []string
		for _, e := range v.selectOnly(list, v.items(30), c.want) {
			out = append(out, fmt.Sprintf("%v %d", e.Action, e.Node))
		}
		if got := strings.Join(out, "; "); got != c.out {
			t.Errorf("%s: %q, want %q", c.name, got, c.out)
		}
		if got := axSettable(v, list, "AXSelectedChildren"); got != (c.item != 0 || c.container != 0) {
			t.Errorf("%s: AXSelectedChildren settable = %v", c.name, got)
		}
	}
	for _, c := range []struct {
		item platform.AccessActions
		was  platform.AccessToggle
		ask  bool
		want platform.AccessAction
	}{
		{platform.AccessActionsOf(def, only, add, remove), platform.ToggleFalse, true, add},
		{platform.AccessActionsOf(def, only, add, remove), platform.ToggleTrue, true, 0},
		{platform.AccessActionsOf(def, only, add, remove), platform.ToggleTrue, false, remove},
		{platform.AccessActionsOf(def, only), platform.ToggleFalse, true, only},
		{platform.AccessActionsOf(def), platform.ToggleFalse, true, def},
		{platform.AccessActionsOf(def), platform.ToggleTrue, false, 0},
		{platform.AccessActionsOf(def), platform.ToggleUnset, true, 0},
	} {
		n := el(1, "option", "Apple")
		n.Actions, n.Selected = c.item, c.was
		if got, ok := axSetSelected(&n, c.ask); got != c.want || ok != (c.want != 0) {
			t.Errorf("AXSelected = %v on %v, selected %v: %v, want %v", c.ask, c.item, c.was, got, c.want)
		}
	}
}

func TestAXSelectionNotes(t *testing.T) {
	u := axTableTree()
	v := newAXTree(applyTree(t, nil, u))
	node := func(id platform.AccessID, change func(n *platform.AccessNode)) platform.AccessNode {
		n := *v.node(id)
		change(&n)
		return n
	}
	off := func(n *platform.AccessNode) { n.Selected = platform.ToggleFalse }
	on := func(n *platform.AccessNode) { n.Selected = platform.ToggleTrue }
	next := platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{
		node(4, func(n *platform.AccessNode) { n.Sort = "descending" }),
		node(10, off), node(20, on), node(13, off), node(31, off), node(32, on),
	}}
	cur := newAXTree(applyTree(t, v.tree, next))
	want := "AXSortDirectionChanged 4; AXSelectedRowsChanged 2; AXSelectedCellsChanged 2; AXSelectedChildrenChanged 30"
	if got := noteStrings(axNotes(v, cur, &next)); got != want {
		t.Errorf("notes %q, want %q", got, want)
	}
}
