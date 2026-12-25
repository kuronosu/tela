package platform

import "slices"

// Where the cells of a table are (contract v24, ADR-387), as Chromium counts
// them (ui/accessibility/ax_table_info.cc). The nodes carry only what the app
// said (RowIndex, ColIndex, RowSpan, ColSpan, RowCount, ColCount); the rest
// follows from their order, so a cell may move without being in the update.

// AccessTable is the cells of one table, grid or treegrid ([AccessTree.Table]).
// It is immutable, and stays right while the tree it came from does: a bridge
// makes it when a client asks and keeps it with its tree.
//
// A cell has two places. Row and Col count, from 0, what is in the tree, with
// no gaps: a row after another is the next one. RowIndex and ColIndex count,
// from 1, the rows and columns of the whole table: a virtual table, or one with
// a column that is not shown, has only some of them in the tree. The two agree
// but for the 1 where the app says nothing.
type AccessTable struct {
	// Rows are the rows in the tree.
	Rows []AccessTableRow
	// Cells are the cells in the tree, in order.
	Cells []AccessCell
	// Cols is the number of columns in the tree.
	Cols int
	// RowCount and ColCount are those of the whole table: aria-rowcount and
	// aria-colcount, never under an index of a cell; -1 when the app says
	// that it does not know.
	RowCount, ColCount int

	byID map[AccessID]int // in Cells
	at   [][]int          // of each row, the cells that cover it, in Cells, by column
}

// AccessTableRow is a row of an [AccessTable]: its node and its index, from 1,
// in the whole table.
type AccessTableRow struct {
	ID       AccessID
	RowIndex int
}

// AccessCell is a cell of an [AccessTable] (a cell, a gridcell, a columnheader
// or a rowheader) and where it is. The spans are at least 1.
type AccessCell struct {
	ID                 AccessID
	Role               string
	Row, Col           int
	RowSpan, ColSpan   int
	RowIndex, ColIndex int
}

// The largest spans, HTML's: a cell cannot say that it covers the rows of a
// table a million times.
const (
	maxColSpan = 1000
	maxRowSpan = 65534
)

// IsTable reports whether n is a table: a table, a grid or a treegrid.
func (n *AccessNode) IsTable() bool {
	return n.Kind == AccessElement && (n.Role == "table" || n.Role == "grid" || n.Role == "treegrid")
}

// IsRow reports whether n is a row of a table.
func (n *AccessNode) IsRow() bool { return n.Kind == AccessElement && n.Role == "row" }

// IsCell reports whether n is a cell of a table, a header or not.
func (n *AccessNode) IsCell() bool {
	if n.Kind != AccessElement {
		return false
	}
	switch n.Role {
	case "cell", "gridcell", "columnheader", "rowheader":
		return true
	}
	return false
}

// TableOf returns the table that a row or a cell of a row is in, 0 for any
// other node.
func (t *AccessTree) TableOf(id AccessID) AccessID {
	n, ok := t.Node(id)
	if !ok || !n.IsRow() && !n.IsCell() {
		return 0
	}
	row := n.IsRow()
	for id, _ = t.Parent(id); id != 0; id, _ = t.Parent(id) {
		switch p, _ := t.Node(id); {
		case p.IsTable():
			if row {
				return id
			}
			return 0
		case p.IsCell():
			return 0
		case p.IsRow():
			if row {
				return 0
			}
			row = true
		}
	}
	return 0
}

// Table returns the cells of table id, nil when it is not a table.
func (t *AccessTree) Table(id AccessID) *AccessTable {
	n, ok := t.Node(id)
	if !ok || !n.IsTable() {
		return nil
	}
	a := &AccessTable{byID: map[AccessID]int{}}
	var rows []*AccessNode
	t.within(id, (*AccessNode).IsRow, func(r *AccessNode) { rows = append(rows, r) })
	a.at = make([][]int, len(rows))
	next := 1               // the index of the next row that has none
	maxRow, maxCol := 0, 0  // the highest indices
	var cells []*AccessNode // of a row
	for r, rn := range rows {
		cells = cells[:0]
		t.within(rn.ID, (*AccessNode).IsCell, func(c *AccessNode) { cells = append(cells, c) })
		index := rn.RowIndex
		if len(cells) > 0 && cells[0].RowIndex > 0 {
			index = cells[0].RowIndex
		}
		index = max(index, next)
		next = index + 1
		a.Rows = append(a.Rows, AccessTableRow{ID: rn.ID, RowIndex: index})
		maxRow = max(maxRow, index)
		// above is the cells of earlier rows that cover this one.
		above := a.at[r]
		a.at[r] = make([]int, 0, len(above)+len(cells))
		col, colIndex := 0, 1
		skip := func() {
			for len(above) > 0 && a.Cells[above[0]].Col <= col {
				c := &a.Cells[above[0]]
				if end := c.Col + c.ColSpan; end > col {
					colIndex += end - col
					col = end
				}
				a.at[r] = append(a.at[r], above[0])
				above = above[1:]
			}
		}
		for _, cn := range cells {
			skip()
			c := AccessCell{ID: cn.ID, Role: cn.Role, Row: r, Col: col, RowIndex: index,
				RowSpan: min(max(cn.RowSpan, 1), maxRowSpan), ColSpan: min(max(cn.ColSpan, 1), maxColSpan)}
			c.ColIndex = max(cn.ColIndex, colIndex)
			i := len(a.Cells)
			a.Cells, a.byID[c.ID] = append(a.Cells, c), i
			a.at[r] = append(a.at[r], i)
			for below := r + 1; below < min(r+c.RowSpan, len(rows)); below++ {
				j, _ := slices.BinarySearchFunc(a.at[below], c.Col, func(i, col int) int { return a.Cells[i].Col - col })
				a.at[below] = slices.Insert(a.at[below], j, i)
			}
			col, colIndex = col+c.ColSpan, c.ColIndex+c.ColSpan
			maxRow, maxCol = max(maxRow, index+c.RowSpan-1), max(maxCol, colIndex-1)
			a.Cols = max(a.Cols, col)
		}
		a.at[r] = append(a.at[r], above...)
	}
	count := func(said, highest int) int {
		if said < 0 {
			return -1
		}
		return max(said, highest)
	}
	a.RowCount, a.ColCount = count(n.RowCount, maxRow), count(n.ColCount, maxCol)
	return a
}

// within calls fn on the nodes below id that is reports, in order, without
// going into them, nor into another table or a cell.
func (t *AccessTree) within(id AccessID, is func(n *AccessNode) bool, fn func(n *AccessNode)) {
	n, _ := t.Node(id)
	for _, c := range n.Children {
		switch cn, _ := t.Node(c); {
		case is(cn):
			fn(cn)
		case !cn.IsTable() && !cn.IsCell():
			t.within(c, is, fn)
		}
	}
}

// Cell returns where cell id is; ok is false when it is not in the table.
func (a *AccessTable) Cell(id AccessID) (c AccessCell, ok bool) {
	i, ok := a.byID[id]
	if !ok {
		return AccessCell{}, false
	}
	return a.Cells[i], true
}

// At returns the cell that covers Row row and Col col, 0 when none does.
func (a *AccessTable) At(row, col int) AccessID {
	if row < 0 || row >= len(a.at) {
		return 0
	}
	for _, i := range a.at[row] {
		if c := &a.Cells[i]; c.Col <= col && col < c.Col+c.ColSpan {
			return c.ID
		}
	}
	return 0
}

// AtIndex returns the cell that covers RowIndex row and ColIndex col, 0 when
// none in the tree does.
func (a *AccessTable) AtIndex(row, col int) AccessID {
	r, ok := slices.BinarySearchFunc(a.Rows, row, func(r AccessTableRow, row int) int { return r.RowIndex - row })
	if !ok {
		return 0
	}
	for _, i := range a.at[r] {
		if c := &a.Cells[i]; c.ColIndex <= col && col < c.ColIndex+c.ColSpan {
			return c.ID
		}
	}
	return 0
}

// AllHeaders returns the column headers, or the row headers, of the table.
func (a *AccessTable) AllHeaders(column bool) []AccessID {
	var out []AccessID
	for i := range a.Cells {
		if a.Cells[i].Role == headerRole(column) {
			out = append(out, a.Cells[i].ID)
		}
	}
	return out
}

func headerRole(column bool) string {
	if column {
		return "columnheader"
	}
	return "rowheader"
}

// Headers returns the headers of cell id, in order: the column headers of the
// columns it covers, by their ColIndex (the first week of a calendar may lack
// days before the cell), or the row headers of its rows.
func (a *AccessTable) Headers(id AccessID, column bool) []AccessID {
	at, ok := a.Cell(id)
	if !ok {
		return nil
	}
	var out []AccessID
	for i := range a.Cells {
		c := &a.Cells[i]
		if c.Role != headerRole(column) || c.ID == id {
			continue
		}
		if column && c.ColIndex < at.ColIndex+at.ColSpan && at.ColIndex < c.ColIndex+c.ColSpan ||
			!column && c.Row < at.Row+at.RowSpan && at.Row < c.Row+c.RowSpan {
			out = append(out, c.ID)
		}
	}
	return out
}
