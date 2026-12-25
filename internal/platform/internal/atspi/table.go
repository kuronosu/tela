//go:build linux

package atspi

import (
	"strconv"
	"strings"
	"sync"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/platform"
)

// Tables: the Table interface of a table, grid or treegrid, TableCell of its
// cells, and the attributes that say where a row or a cell is, all from
// platform.AccessTable, as Chromium's bridge gives them
// (ax_platform_node_auralinux.cc, ax_platform_node_base.cc):
//
//   - The rows and columns of both interfaces count, from 0, what is in the
//     tree, so that GetAccessibleAt answers for each of them. A cell's index
//     (GetIndexAt, GetRowAtIndex...) is its place among the cells.
//   - The numbers of the whole table are attributes: rowcount and colcount of
//     the table (-1: unknown), rowindex of a row, and of a cell that has its
//     own, and colindex of a cell, only where the app says them or they are
//     not those of the interfaces. Orca prefers the attributes when it says
//     where a cell is, and moves with the interfaces.

// tableInfo is an AccessTable with where each row (in Rows) and cell (in
// Cells) is, by ID.
type tableInfo struct {
	*platform.AccessTable
	index map[platform.AccessID]int
}

// tableCache holds the tables that clients asked a view for. Successive views
// share it until an update may have moved a cell (updateView).
type tableCache struct {
	mu sync.Mutex
	m  map[platform.AccessID]*tableInfo
}

// table returns the cells of table id, nil when it is not one.
func (v *view) table(id platform.AccessID) *tableInfo {
	if id == 0 {
		return nil
	}
	v.tables.mu.Lock()
	defer v.tables.mu.Unlock()
	if t := v.tables.m[id]; t != nil {
		return t
	}
	a := v.tree.Table(id)
	if a == nil {
		return nil
	}
	t := &tableInfo{a, make(map[platform.AccessID]int, len(a.Rows)+len(a.Cells))}
	for i := range a.Rows {
		t.index[a.Rows[i].ID] = i
	}
	for i := range a.Cells {
		t.index[a.Cells[i].ID] = i
	}
	if v.tables.m == nil {
		v.tables.m = map[platform.AccessID]*tableInfo{}
	}
	v.tables.m[id] = t
	return t
}

// asked returns the tables that clients asked v for.
func (v *view) asked() map[platform.AccessID]*tableInfo {
	v.tables.mu.Lock()
	defer v.tables.mu.Unlock()
	out := make(map[platform.AccessID]*tableInfo, len(v.tables.m))
	for id, t := range v.tables.m {
		out[id] = t
	}
	return out
}

// samePlaces reports whether o and n say the same to Tree.Table.
func samePlaces(o, n *platform.AccessNode) bool {
	return o.Kind == n.Kind && o.Role == n.Role && o.RowCount == n.RowCount && o.RowIndex == n.RowIndex &&
		o.ColCount == n.ColCount && o.ColIndex == n.ColIndex && o.RowSpan == n.RowSpan && o.ColSpan == n.ColSpan
}

func isTable(n *platform.AccessNode) bool {
	return n.Kind == platform.AccessElement && (n.Role == "table" || n.Role == "grid" || n.Role == "treegrid")
}

func isHeader(role string) bool { return role == "columnheader" || role == "rowheader" }

// tableOf returns the table that n is, or is a row or a cell of, 0 for none.
func (v *view) tableOf(n *platform.AccessNode) platform.AccessID {
	if isTable(n) {
		return n.ID
	}
	return v.tree.TableOf(n.ID)
}

// attributes returns the object attributes of exposed node n (GetAttributes).
func (v *view) attributes(n *platform.AccessNode) map[string]string {
	return v.attributesIn(n, v.table(v.tableOf(n)))
}

// attributesIn is attributes given the table of n; without it, a place is what
// the app says of it.
func (v *view) attributesIn(n *platform.AccessNode, t *tableInfo) map[string]string {
	a := nodeAttributes(v.tree, n)
	set := func(name string, value int, say bool) {
		if say {
			a[name] = strconv.Itoa(value)
		}
	}
	if t == nil {
		set("rowcount", n.RowCount, n.RowCount != 0)
		set("colcount", n.ColCount, n.ColCount != 0)
		set("rowindex", n.RowIndex, n.RowIndex > 0)
		set("colindex", n.ColIndex, n.ColIndex > 0)
	} else if isTable(n) {
		set("rowcount", t.RowCount, n.RowCount != 0 || t.RowCount != len(t.Rows))
		set("colcount", t.ColCount, n.ColCount != 0 || t.ColCount != t.Cols)
	} else if i, ok := t.index[n.ID]; ok && n.Role == "row" {
		set("rowindex", t.Rows[i].RowIndex, n.RowIndex > 0 || t.Rows[i].RowIndex != i+1)
	} else if ok {
		c := &t.Cells[i]
		set("rowindex", c.RowIndex, n.RowIndex > 0)
		set("colindex", c.ColIndex, n.ColIndex > 0 || c.ColIndex != c.Col+1)
	}
	set("rowspan", n.RowSpan, n.RowSpan > 1)
	set("colspan", n.ColSpan, n.ColSpan > 1)
	return a
}

// tableInfo returns the table that the call's node is, or is a cell of; nil
// for none.
func (c *call) tableInfo() *tableInfo { return c.s.view.table(c.s.view.tableOf(c.v.n)) }

// isCell reports whether the call's node is a cell of a table.
func (c *call) isCell() bool {
	switch c.v.n.Role {
	case "cell", "gridcell", "columnheader", "rowheader":
		return c.s.view.tree.TableOf(c.v.n.ID) != 0
	}
	return false
}

func (c *call) refs(ids []platform.AccessID) []ref {
	out := make([]ref, 0, len(ids))
	for _, id := range ids {
		if x := c.s.node(id); x != nil {
			out = append(out, c.b.ref(c.w, x))
		}
	}
	return out
}

// --- org.a11y.atspi.Table ---

func (c *call) tableProps() map[string]dbus.Variant {
	t, mv := c.tableInfo(), dbus.MakeVariant
	return map[string]dbus.Variant{
		"NRows": mv(int32(len(t.Rows))), "NColumns": mv(int32(t.Cols)),
		"Caption": mv(c.refOrNull(c.caption())), "Summary": mv(c.b.nullRef()), // ARIA has no summary
		"NSelectedRows":    mv(int32(len(c.selectedLines(t, false)))),
		"NSelectedColumns": mv(int32(len(c.selectedLines(t, true)))),
	}
}

// caption returns the caption of the table, nil for none.
func (c *call) caption() *vnode {
	for _, id := range c.v.children {
		if x := c.s.node(id); x != nil && x.role == roleCaption {
			return x
		}
	}
	return nil
}

// selectedLines returns the selected rows of the table, or its columns: a
// row that is, and a row or a column whose cells, but for its headers, all
// are.
func (c *call) selectedLines(t *tableInfo, column bool) []int32 {
	n := len(t.Rows)
	if column {
		n = t.Cols
	}
	cells, sel := make([]int, n), make([]int, n)
	for i := range t.Cells {
		cell := &t.Cells[i]
		if isHeader(cell.Role) {
			continue
		}
		from, span := cell.Row, cell.RowSpan
		if column {
			from, span = cell.Col, cell.ColSpan
		}
		x := c.s.node(cell.ID)
		for l := from; l < min(from+span, n); l++ {
			cells[l]++
			if x != nil && isSelected(x) {
				sel[l]++
			}
		}
	}
	out := []int32{}
	for l := range n {
		if cells[l] > 0 && sel[l] == cells[l] || !column && c.rowSelected(t, l) {
			out = append(out, int32(l))
		}
	}
	return out
}

func (c *call) rowSelected(t *tableInfo, row int) bool {
	x := c.row(t, row)
	return x != nil && isSelected(x)
}

// row returns row i of the table, nil for none.
func (c *call) row(t *tableInfo, i int) *vnode {
	if i < 0 || i >= len(t.Rows) {
		return nil
	}
	return c.s.node(t.Rows[i].ID)
}

// headers returns the headers of column i of the table, or of its row.
func (c *call) headers(t *tableInfo, i int, column bool) []*vnode {
	var out []*vnode
	for j := range t.Cells {
		h := &t.Cells[j]
		if column && h.Role == "columnheader" && h.Col <= i && i < h.Col+h.ColSpan ||
			!column && h.Role == "rowheader" && h.Row <= i && i < h.Row+h.RowSpan {
			if x := c.s.node(h.ID); x != nil {
				out = append(out, x)
			}
		}
	}
	return out
}

func (c *call) table(name string) ([]any, error) {
	t := c.tableInfo()
	switch name {
	case "GetSelectedRows", "GetSelectedColumns":
		return []any{c.selectedLines(t, name == "GetSelectedColumns")}, nil
	}
	i, err := c.int(0)
	if err != nil {
		return nil, err
	}
	switch name {
	case "GetAccessibleAt", "GetIndexAt", "GetRowExtentAt", "GetColumnExtentAt", "IsSelected":
		col, err := c.int(1)
		if err != nil {
			return nil, err
		}
		id := t.At(i, col)
		cell, ok := t.Cell(id)
		x := c.s.view.get(id)
		switch name {
		case "GetAccessibleAt":
			return []any{c.refOrNull(x)}, nil
		case "GetIndexAt":
			if !ok {
				return []any{int32(-1)}, nil
			}
			return []any{int32(t.index[id])}, nil
		case "GetRowExtentAt": // 0 where no cell is
			return []any{int32(cell.RowSpan)}, nil
		case "GetColumnExtentAt":
			return []any{int32(cell.ColSpan)}, nil
		}
		return []any{x != nil && (isSelected(x) || c.rowSelected(t, i))}, nil
	case "GetRowAtIndex", "GetColumnAtIndex", "GetRowColumnExtentsAtIndex":
		var cell platform.AccessCell
		ok := i >= 0 && i < len(t.Cells)
		if ok {
			cell = t.Cells[i]
		}
		switch {
		case name == "GetRowColumnExtentsAtIndex":
			x := c.s.view.get(cell.ID)
			return []any{ok, int32(cell.Row), int32(cell.Col), int32(cell.RowSpan), int32(cell.ColSpan),
				x != nil && (isSelected(x) || c.rowSelected(t, cell.Row))}, nil
		case !ok:
			return []any{int32(-1)}, nil
		case name == "GetRowAtIndex":
			return []any{int32(cell.Row)}, nil
		}
		return []any{int32(cell.Col)}, nil
	case "GetRowHeader", "GetColumnHeader":
		var first *vnode
		if hs := c.headers(t, i, name == "GetColumnHeader"); len(hs) > 0 {
			first = hs[0]
		}
		return []any{c.refOrNull(first)}, nil
	case "GetRowDescription", "GetColumnDescription":
		var names []string
		for _, h := range c.headers(t, i, name == "GetColumnDescription") {
			if s := h.name(); s != "" {
				names = append(names, s)
			}
		}
		return []any{strings.Join(names, " ")}, nil
	case "IsRowSelected", "IsColumnSelected":
		for _, l := range c.selectedLines(t, name == "IsColumnSelected") {
			if int(l) == i {
				return []any{true}, nil
			}
		}
		return []any{false}, nil
	case "AddRowSelection":
		return []any{c.selectItem(c.row(t, i))}, nil
	case "RemoveRowSelection":
		return []any{c.deselectItem(c.row(t, i))}, nil
	case "AddColumnSelection", "RemoveColumnSelection":
		return []any{false}, nil // no widget selects a column
	}
	return nil, unknownMethod(ifaceTable, name)
}

// --- org.a11y.atspi.TableCell ---

// cellPosition is TableCell.Position, (ii).
type cellPosition struct{ Row, Col int32 }

func (c *call) cellProps() map[string]dbus.Variant {
	t, mv := c.tableInfo(), dbus.MakeVariant
	cell, _ := t.Cell(c.v.n.ID)
	return map[string]dbus.Variant{
		"RowSpan": mv(int32(cell.RowSpan)), "ColumnSpan": mv(int32(cell.ColSpan)),
		"Position": mv(cellPosition{int32(cell.Row), int32(cell.Col)}),
		"Table":    mv(c.refOrNull(c.s.node(c.s.view.tableOf(c.v.n)))),
	}
}

func (c *call) tableCell(name string) ([]any, error) {
	t := c.tableInfo()
	cell, _ := t.Cell(c.v.n.ID)
	switch name {
	case "GetRowColumnSpan":
		// The XML has a boolean first; at-spi2-atk does not send it and
		// libatspi does not read it.
		return []any{int32(cell.Row), int32(cell.Col), int32(cell.RowSpan), int32(cell.ColSpan)}, nil
	case "GetColumnHeaderCells", "GetRowHeaderCells":
		// A column header is not under the other headers of its column (the
		// row header of a line does have a column header).
		column := name == "GetColumnHeaderCells"
		if column && cell.Role == "columnheader" || !column && cell.Role == "rowheader" {
			return []any{[]ref{}}, nil
		}
		return []any{c.refs(t.Headers(cell.ID, column))}, nil
	}
	return nil, unknownMethod(ifaceTableCell, name)
}
