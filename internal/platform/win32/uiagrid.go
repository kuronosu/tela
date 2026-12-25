package win32

import "github.com/kuronosu/tela/internal/platform"

// The rules of the Grid, GridItem, Table and TableItem patterns (ADR-376,
// ADR-387), pure Go. platform.AccessTable says where the cells are. UIA
// counts the rows and columns of the whole table from 0, so a row that a
// virtual table does not have in the tree keeps its number: RowIndex and
// ColIndex less 1, as in Chromium.

// uiaIsGrid reports whether n gets the Grid and Table patterns.
func uiaIsGrid(n *platform.AccessNode) bool {
	if n.Kind != platform.AccessElement {
		return false
	}
	switch n.Role {
	case "table", "grid", "treegrid":
		return true
	}
	return false
}

func uiaIsCell(n *platform.AccessNode) bool {
	if n.Kind != platform.AccessElement {
		return false
	}
	switch n.Role {
	case "cell", "gridcell", "columnheader", "rowheader":
		return true
	}
	return false
}

// gridOf returns the table of cell n, 0 when n is not a cell in a row of
// one.
func (s *uiaSnapshot) gridOf(n *platform.AccessNode) platform.AccessID {
	if !uiaIsCell(n) {
		return 0
	}
	return s.tree.TableOf(n.ID)
}

// uiaRowCount and uiaColCount return Grid.RowCount and ColumnCount. When the
// app does not know them they are up to the last one in the tree: "if the
// hidden rows and columns have not yet been loaded they should not be
// counted" (IGridProvider).
func uiaRowCount(t *platform.AccessTable) int {
	if t.RowCount >= 0 {
		return t.RowCount
	}
	last := 0
	if n := len(t.Rows); n > 0 {
		last = t.Rows[n-1].RowIndex
	}
	for i := range t.Cells {
		last = max(last, t.Cells[i].RowIndex+t.Cells[i].RowSpan-1)
	}
	return last
}

func uiaColCount(t *platform.AccessTable) int {
	if t.ColCount >= 0 {
		return t.ColCount
	}
	last := 0
	for i := range t.Cells {
		last = max(last, t.Cells[i].ColIndex+t.Cells[i].ColSpan-1)
	}
	return last
}

// uiaGridItem returns the cell that covers row and col, from 0; 0 when the
// tree has none; ok is false outside the table.
func uiaGridItem(t *platform.AccessTable, row, col int) (id platform.AccessID, ok bool) {
	if row < 0 || row >= uiaRowCount(t) || col < 0 || col >= uiaColCount(t) {
		return 0, false
	}
	return t.AtIndex(row+1, col+1), true
}

// uiaTableHeaders returns the column headers, or the row headers, of the
// whole table.
func uiaTableHeaders(t *platform.AccessTable, column bool) []platform.AccessID {
	role := "rowheader"
	if column {
		role = "columnheader"
	}
	var out []platform.AccessID
	for i := range t.Cells {
		if t.Cells[i].Role == role {
			out = append(out, t.Cells[i].ID)
		}
	}
	return out
}
