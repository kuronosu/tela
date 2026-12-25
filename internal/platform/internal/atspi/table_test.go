//go:build linux

package atspi

import (
	"maps"
	"slices"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/platformtest"
)

// gridTree is a grid of people of which only two rows of a thousand are in the
// tree, the 40th and the 41st:
//
//	            Name (columnheader)   Contact (columnheader, 2 columns)
//	row 40      Ana (rowheader)       ana@x.co   555
//	row 41      Ben (rowheader)       ben@x.co, no phone (2 columns)
func gridTree() platform.AccessUpdate {
	root := platform.AccessNode{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2}, Bounds: platform.Rect{W: 400, H: 300}}
	cell := func(id platform.AccessID, role, name string) platform.AccessNode {
		n := el(id, role, name)
		n.Actions = platform.AccessActionsOf(platform.AccessActionFocus)
		return n
	}
	grid := el(2, "grid", "People", 3, 4, 5)
	grid.RowCount = 1000
	grid.States = platform.AccessMultiSelectable
	head := el(4, "row", "", 10, 11)
	head.RowIndex = 1
	head.Actions = platform.AccessActionsOf(platform.AccessActionDefault) // not to be selected with
	contact := cell(11, "columnheader", "Contact")
	contact.ColSpan = 2
	row := func(id platform.AccessID, index int, sel platform.AccessToggle, cells ...platform.AccessID) platform.AccessNode {
		n := el(id, "row", "", cells...)
		n.RowIndex, n.Selected = index, sel
		n.Actions = platform.AccessActionsOf(platform.AccessActionDefault, platform.AccessActionSelect,
			platform.AccessActionAddToSelection, platform.AccessActionRemoveFromSelection)
		return n
	}
	ben := cell(17, "gridcell", "ben@x.co, no phone")
	ben.ColSpan = 2
	return platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{root, grid,
		el(3, "caption", "", 30), txt(30, "Everyone"), head, cell(10, "columnheader", "Name"), contact,
		el(5, "rowgroup", "", 6, 7),
		row(6, 40, platform.ToggleTrue, 12, 13, 14), cell(12, "rowheader", "Ana"), cell(13, "gridcell", "ana@x.co"), cell(14, "gridcell", "555"),
		row(7, 41, platform.ToggleFalse, 16, 17), cell(16, "rowheader", "Ben"), ben}}
}

func (a *at) attributes(path dbus.ObjectPath) map[string]string {
	a.t.Helper()
	var attrs map[string]string
	a.must(path, ifaceAccessible+".GetAttributes", nil, &attrs)
	return attrs
}

// TestBridgeTable: the rows and columns of the interfaces are those in the
// tree, the numbers of the whole table are attributes.
func TestBridgeTable(t *testing.T) {
	h, w, _, _, a := activate(t)
	replaceTree(t, w, gridTree())
	node := func(id platform.AccessID) dbus.ObjectPath {
		if id == 0 {
			return nullPath
		}
		return pathOf(w, id)
	}
	grid := node(2)
	for name, want := range map[string]any{"NRows": int32(3), "NColumns": int32(3), "NSelectedRows": int32(1), "NSelectedColumns": int32(0)} {
		if got := a.prop(grid, ifaceTable, name); got != want {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
	if got := refOf(a.prop(grid, ifaceTable, "Caption")); got.Path != node(3) {
		t.Errorf("caption %v", got)
	}
	if got := refOf(a.prop(grid, ifaceTable, "Summary")); got.Path != nullPath {
		t.Errorf("summary %v", got)
	}
	for _, c := range []struct {
		row, col int32
		cell     platform.AccessID
		index    int32
		rows     int32
		cols     int32
	}{
		{0, 0, 10, 0, 1, 1}, {0, 1, 11, 1, 1, 2}, {0, 2, 11, 1, 1, 2},
		{1, 0, 12, 2, 1, 1}, {1, 2, 14, 4, 1, 1}, {2, 2, 17, 6, 1, 2},
		{3, 0, 0, -1, 0, 0}, {0, 3, 0, -1, 0, 0}, {-1, 0, 0, -1, 0, 0},
	} {
		var at ref
		var index, rows, cols int32
		a.must(grid, ifaceTable+".GetAccessibleAt", []any{c.row, c.col}, &at)
		a.must(grid, ifaceTable+".GetIndexAt", []any{c.row, c.col}, &index)
		a.must(grid, ifaceTable+".GetRowExtentAt", []any{c.row, c.col}, &rows)
		a.must(grid, ifaceTable+".GetColumnExtentAt", []any{c.row, c.col}, &cols)
		if at.Path != node(c.cell) || index != c.index || rows != c.rows || cols != c.cols {
			t.Errorf("at %d, %d: %v, index %d, %d rows, %d columns, want %+v", c.row, c.col, at.Path, index, rows, cols, c)
		}
	}
	type at struct {
		OK                   bool
		Row, Col, Rows, Cols int32
		Selected             bool
	}
	for i, want := range map[int32]at{2: {true, 1, 0, 1, 1, true}, 6: {true, 2, 1, 1, 2, false}, 7: {}, -1: {}} {
		var got at
		var row, col int32
		a.must(grid, ifaceTable+".GetRowColumnExtentsAtIndex", []any{i}, &got.OK, &got.Row, &got.Col, &got.Rows, &got.Cols, &got.Selected)
		a.must(grid, ifaceTable+".GetRowAtIndex", []any{i}, &row)
		a.must(grid, ifaceTable+".GetColumnAtIndex", []any{i}, &col)
		if got != want {
			t.Errorf("index %d is %+v, want %+v", i, got, want)
		}
		if want.OK && (row != want.Row || col != want.Col) || !want.OK && (row != -1 || col != -1) {
			t.Errorf("index %d is at %d, %d", i, row, col)
		}
	}
	// Headers, by line and by cell.
	for _, c := range []struct {
		method string
		i      int32
		id     platform.AccessID
		name   string
	}{{"Column", 0, 10, "Name"}, {"Column", 2, 11, "Contact"}, {"Column", 3, 0, ""}, {"Row", 1, 12, "Ana"}, {"Row", 0, 0, ""}} {
		var head ref
		var name string
		a.must(grid, ifaceTable+".Get"+c.method+"Header", []any{c.i}, &head)
		a.must(grid, ifaceTable+".Get"+c.method+"Description", []any{c.i}, &name)
		if head.Path != node(c.id) || name != c.name {
			t.Errorf("%s %d: header %v %q", c.method, c.i, head, name)
		}
	}
	for _, c := range []struct {
		id        platform.AccessID
		row, col  int32
		rows      int32
		cols      int32
		colH      []platform.AccessID
		rowH      []platform.AccessID
		attribute map[string]string
	}{
		{17, 2, 1, 1, 2, []platform.AccessID{11}, []platform.AccessID{16}, map[string]string{"colspan": "2"}},
		{12, 1, 0, 1, 1, []platform.AccessID{10}, nil, nil},
		{11, 0, 1, 1, 2, nil, nil, map[string]string{"colspan": "2"}},
	} {
		p := node(c.id)
		var row, col, rows, cols int32
		a.must(p, ifaceTableCell+".GetRowColumnSpan", nil, &row, &col, &rows, &cols)
		pos, _ := a.prop(p, ifaceTableCell, "Position").([]any)
		if row != c.row || col != c.col || rows != c.rows || cols != c.cols || !slices.Equal(pos, []any{c.row, c.col}) ||
			a.prop(p, ifaceTableCell, "RowSpan") != c.rows || a.prop(p, ifaceTableCell, "ColumnSpan") != c.cols {
			t.Errorf("cell %d: at %d, %d (%v), %d by %d", c.id, row, col, pos, rows, cols)
		}
		if got := refOf(a.prop(p, ifaceTableCell, "Table")); got.Path != grid {
			t.Errorf("cell %d is in %v", c.id, got)
		}
		heads := func(method string) (ids []platform.AccessID) {
			var refs []ref
			a.must(p, ifaceTableCell+"."+method, nil, &refs)
			for _, r := range refs {
				for id := platform.AccessID(1); id < 40; id++ {
					if r.Path == node(id) {
						ids = append(ids, id)
					}
				}
			}
			return ids
		}
		if got := heads("GetColumnHeaderCells"); !slices.Equal(got, c.colH) {
			t.Errorf("cell %d: column headers %v, want %v", c.id, got, c.colH)
		}
		if got := heads("GetRowHeaderCells"); !slices.Equal(got, c.rowH) {
			t.Errorf("cell %d: row headers %v, want %v", c.id, got, c.rowH)
		}
		if got := a.attributes(p); got["colspan"] != c.attribute["colspan"] || got["colindex"] != "" || got["rowindex"] != "" {
			t.Errorf("cell %d: attributes %v", c.id, got)
		}
	}
	if got := a.attributes(grid); got["rowcount"] != "1000" || got["colcount"] != "" {
		t.Errorf("grid attributes %v", got)
	}
	if got := a.attributes(node(7)); got["rowindex"] != "41" {
		t.Errorf("row attributes %v", got)
	}

	// Selected rows, and rows to select: the header is not one.
	var rows []int32
	a.must(grid, ifaceTable+".GetSelectedRows", nil, &rows)
	if !slices.Equal(rows, []int32{1}) {
		t.Errorf("selected rows %v", rows)
	}
	for _, c := range []struct {
		method string
		args   []any
		want   bool
		event  platform.AccessActionEvent
	}{
		{"IsRowSelected", []any{int32(1)}, true, platform.AccessActionEvent{}},
		{"IsRowSelected", []any{int32(2)}, false, platform.AccessActionEvent{}},
		{"IsColumnSelected", []any{int32(1)}, false, platform.AccessActionEvent{}},
		{"IsSelected", []any{int32(1), int32(2)}, true, platform.AccessActionEvent{}},
		{"IsSelected", []any{int32(2), int32(2)}, false, platform.AccessActionEvent{}},
		{"AddRowSelection", []any{int32(2)}, true, platform.AccessActionEvent{Node: 7, Action: platform.AccessActionAddToSelection}},
		{"AddRowSelection", []any{int32(1)}, true, platform.AccessActionEvent{}},
		{"AddRowSelection", []any{int32(0)}, false, platform.AccessActionEvent{}},
		{"AddRowSelection", []any{int32(9)}, false, platform.AccessActionEvent{}},
		{"RemoveRowSelection", []any{int32(1)}, true, platform.AccessActionEvent{Node: 6, Action: platform.AccessActionRemoveFromSelection}},
		{"RemoveRowSelection", []any{int32(2)}, false, platform.AccessActionEvent{}},
		{"AddColumnSelection", []any{int32(1)}, false, platform.AccessActionEvent{}},
	} {
		var got bool
		a.must(grid, ifaceTable+"."+c.method, c.args, &got)
		if got != c.want {
			t.Errorf("%s%v answered %v", c.method, c.args, got)
		}
		if c.event.Node != 0 {
			h.expect(c.event)
		}
	}
	h.expectNone()

	// A cell outside a table is no TableCell, and a row is none.
	var ifaces []string
	a.must(node(6), ifaceAccessible+".GetInterfaces", nil, &ifaces)
	if slices.Contains(ifaces, ifaceTableCell) || slices.Contains(ifaces, ifaceTable) {
		t.Errorf("a row's interfaces: %v", ifaces)
	}
}

// TestTableCache: an update that moves no cell keeps the tables, and one that
// may have moved one makes them again.
func TestTableCache(t *testing.T) {
	u := gridTree()
	tree, _, err := (*platform.AccessTree)(nil).Apply(&u)
	if err != nil {
		t.Fatal(err)
	}
	v := buildView(tree)
	was := v.table(2)
	step := func(n platform.AccessNode) *tableInfo {
		t.Helper()
		next, removed, err := tree.Apply(&platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{n}})
		if err != nil {
			t.Fatal(err)
		}
		nv, _ := updateView(v, next, []platform.AccessID{n.ID}, removed)
		return nv.table(2)
	}
	name := u.Nodes[9]
	name.Name, name.Selected = "Anna", platform.ToggleTrue
	if step(name) != was {
		t.Error("a name made the table again")
	}
	name.ColIndex = 5
	if step(name) == was {
		t.Error("the table of before a cell moved")
	}
}

// changes applies u and returns the paths of the attributes-changed events
// before the title that follows it.
func (a *at) changes(w *Window, u platform.AccessUpdate, member string) []dbus.ObjectPath {
	a.t.Helper()
	w.Update(u)
	w.SetTitle(w.st.title + "+")
	var out []dbus.ObjectPath
	for _, e := range a.waitEvent("the title", func(e event) bool { return e.path == w.path && e.name == "PropertyChange" }) {
		if e.name == member {
			out = append(out, e.path)
		}
	}
	slices.Sort(out)
	return out
}

// TestBridgeAttributeEvents: a client is told of each node whose attributes
// changed, once, also when they changed through another node.
func TestBridgeAttributeEvents(t *testing.T) {
	_, w, _, _, a := activate(t)
	u := gridTree()
	slider := el(20, "slider", "Volume")
	slider.Range, slider.Value = platform.AccessRange{Now: 5, Max: 11, HasNow: true, HasMin: true, HasMax: true}, "Normal"
	item := el(21, "listitem", "One")
	item.PosInSet, item.SetSize = 1, 2
	log := el(22, "log", "Log", 23, 24)
	log.Live, log.LiveRoot = "polite", 22
	note, link := txt(23, "Hi"), el(24, "link", "Home")
	note.LiveRoot, link.LiveRoot = 22, 22
	u.Nodes[0].Children = []platform.AccessID{2, 20, 21, 22}
	u.Nodes = append(u.Nodes, slider, item, log, note, link)
	replaceTree(t, w, u)
	a.drain()
	node := func(ids ...platform.AccessID) (out []dbus.ObjectPath) {
		for _, id := range ids {
			out = append(out, pathOf(w, id))
		}
		slices.Sort(out)
		return out
	}
	expect := func(what string, want []dbus.ObjectPath, nodes ...platform.AccessNode) {
		t.Helper()
		if got := a.changes(w, platform.AccessUpdate{Root: 1, Focus: 1, Nodes: nodes}, "AttributesChanged"); !slices.Equal(got, want) {
			t.Errorf("%s: changes of %v, want %v", what, got, want)
		}
	}
	slider.Value = "Loud"
	expect("a value text", node(20), slider)
	slider.Bounds.X++
	slider.Name = "Sound"
	expect("a name", nil, slider)
	item.PosInSet, item.SetSize = 2, 3
	link.Current, link.KeyShortcuts, link.LabelledBy = "page", "Alt+H", []platform.AccessID{23}
	expect("a place in a set, the current page and a label", node(21, 23, 24), item, link)
	log.States = platform.AccessBusy
	expect("a busy region", node(22, 24), log) // a text says nothing of its region

	// Nobody asked where the cells are: nobody has to know.
	head := u.Nodes[4]
	head.Children = []platform.AccessID{11}
	expect("a column that goes, of a table not read", nil, head)
	for _, id := range []platform.AccessID{2, 13, 14} {
		a.attributes(pathOf(w, id))
	}
	hidden := u.Nodes[6]
	hidden.ColIndex = 2
	grid := u.Nodes[1]
	grid.ColCount = 9
	expect("the numbers of the table and of a header", node(2, 11), grid, hidden)
	row := u.Nodes[8]
	row.Children = []platform.AccessID{13, 14}
	body := u.Nodes[10]
	body.ColIndex = 2
	expect("a column hidden", node(13, 14), row, body) // 14 follows 13
	if got := a.attributes(pathOf(w, 14)); got["colindex"] != "3" {
		t.Errorf("attributes %v", got)
	}
}

// TestBridgeSortAndSelectionEvents: a table sorted another way says so, and a
// container whose items were selected, once each.
func TestBridgeSortAndSelectionEvents(t *testing.T) {
	_, w, _, _, a := activate(t)
	u := gridTree()
	replaceTree(t, w, u)
	a.drain()
	name, contact, one, two := u.Nodes[5], u.Nodes[6], u.Nodes[8], u.Nodes[12]
	name.Sort, contact.Sort = "ascending", "none"
	if got := a.changes(w, platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{name, contact}}, "RowReordered"); !slices.Equal(got, []dbus.ObjectPath{pathOf(w, 2)}) {
		t.Errorf("reordered %v", got)
	}
	one.Selected, two.Selected = platform.ToggleFalse, platform.ToggleTrue
	if got := a.changes(w, platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{one, two}}, "SelectionChanged"); !slices.Equal(got, []dbus.ObjectPath{pathOf(w, 2)}) {
		t.Errorf("selection changed in %v", got)
	}
	two.Name = "Ben"
	if got := a.changes(w, platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{two}}, "SelectionChanged"); len(got) != 0 {
		t.Errorf("a name: selection changed in %v", got)
	}
}

// TestBridgeLink: a link says where it leads.
func TestBridgeLink(t *testing.T) {
	_, w, _, _, a := activate(t)
	link := el(2, "link", "Tela")
	link.URL = "https://example.com/a"
	replaceTree(t, w, platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{
		{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2}}, link}})
	p := pathOf(w, 2)
	var uri, none string
	var self ref
	var valid bool
	a.must(p, ifaceHyperlink+".GetURI", []any{int32(0)}, &uri)
	a.must(p, ifaceHyperlink+".GetURI", []any{int32(1)}, &none)
	a.must(p, ifaceHyperlink+".GetObject", []any{int32(0)}, &self)
	a.must(p, ifaceHyperlink+".IsValid", nil, &valid)
	if uri != link.URL || none != "" || self.Path != p || !valid || a.prop(p, ifaceHyperlink, "NAnchors") != int32(1) {
		t.Errorf("uri %q, %q, object %v, valid %v", uri, none, self, valid)
	}
}

// TestAttributeChangesMatchFull: through random updates of a tree full of
// tables, the nodes reported by attributesChanged are those where new views
// find other attributes, when a client read them all.
func TestAttributeChangesMatchFull(t *testing.T) {
	changes, tables := 0, 0
	for seed := range uint64(20) {
		s := platformtest.NewAccessScript(seed)
		tabular := func(u platform.AccessUpdate) *platform.AccessUpdate {
			for i := range u.Nodes {
				if n := &u.Nodes[i]; n.Kind == platform.AccessElement {
					if r := [...]string{"table", "row", "row", "gridcell", "columnheader"}; n.ID%7 < 5 {
						n.Role = r[n.ID%7]
					}
				}
			}
			return &u
		}
		tree, _, err := (*platform.AccessTree)(nil).Apply(tabular(s.First()))
		if err != nil {
			t.Fatal(err)
		}
		v := buildView(tree)
		for step := range 200 {
			u := tabular(s.Next())
			next, removed, err := tree.Apply(u)
			if err != nil {
				t.Fatalf("seed %d step %d: %v", seed, step, err)
			}
			ids := make([]platform.AccessID, len(u.Nodes))
			for i := range u.Nodes {
				ids[i] = u.Nodes[i].ID
			}
			v.nodes.Range(func(_ uint64, x *vnode) bool {
				v.attributes(x.n)
				return true
			})
			got, ch := updateView(v, next, ids, removed)
			ov, nv := buildView(tree), buildView(next)
			var want []platform.AccessID
			nv.nodes.Range(func(k uint64, x *vnode) bool {
				o := ov.get(platform.AccessID(k))
				if o != nil && (!maps.Equal(ov.attributes(o.n), nv.attributes(x.n)) || !equalRelations(ov.relationsOf(o), nv.relationsOf(x))) {
					want = append(want, x.n.ID)
				}
				return true
			})
			out := got.attributesChanged(v, ch)
			slices.Sort(want)
			slices.Sort(out)
			if !slices.Equal(out, want) {
				t.Fatalf("seed %d step %d: attributes changed at %v, full %v", seed, step, out, want)
			}
			changes, tables = changes+len(want), tables+len(got.asked())
			tree, v = next, got
		}
	}
	if changes == 0 || tables == 0 {
		t.Errorf("%d changes, %d tables", changes, tables)
	}
}
