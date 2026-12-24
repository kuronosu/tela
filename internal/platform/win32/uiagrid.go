package win32

import "github.com/kuronosu/tela/internal/platform"

// The Grid, GridItem, Table and TableItem patterns (ADR-376), pure Go: the
// rows and the cells of a table, found in the exposed tree when a client
// asks. The tree says where a row is (aria-rowindex) but not where a cell
// is nor its spans, so a cell's column is its place among the cells of its
// row, and every span is 1.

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
	row := false
	for id, _ := s.up(n.ID); id != 0; id, _ = s.up(id) {
		switch p, _ := s.tree.Node(id); {
		case uiaIsGrid(p):
			if row {
				return id
			}
			return 0
		case p.Kind == platform.AccessElement && p.Role == "row":
			row = true
		case uiaIsCell(p):
			return 0
		}
	}
	return 0
}

// uiaGrid is the cells of a table.
type uiaGrid struct {
	// rows holds the cells of each row in the tree by its index, from 0;
	// a table that shows some of its rows lacks the others.
	rows         map[int][]platform.AccessID
	nRows, nCols int
	cells        map[platform.AccessID]uiaCell
	heads, stubs []platform.AccessID // the column and the row headers
}

// uiaCell is where a cell is.
type uiaCell struct{ row, col int }

// gridView returns the cells of table n.
func (s *uiaSnapshot) gridView(n *platform.AccessNode) *uiaGrid {
	g := &uiaGrid{rows: map[int][]platform.AccessID{}, cells: map[platform.AccessID]uiaCell{}}
	next := 0
	var cells func(id platform.AccessID, row int)
	cells = func(id platform.AccessID, row int) {
		for _, c := range s.kids(id) {
			cn, _ := s.tree.Node(c)
			if !uiaIsCell(cn) {
				if !uiaIsGrid(cn) {
					cells(c, row)
				}
				continue
			}
			g.cells[c] = uiaCell{row, len(g.rows[row])}
			g.rows[row] = append(g.rows[row], c)
			switch cn.Role {
			case "columnheader":
				g.heads = append(g.heads, c)
			case "rowheader":
				g.stubs = append(g.stubs, c)
			}
		}
	}
	var rows func(id platform.AccessID)
	rows = func(id platform.AccessID) {
		for _, c := range s.kids(id) {
			switch cn, _ := s.tree.Node(c); {
			case cn.Kind == platform.AccessElement && cn.Role == "row":
				i := next
				if cn.RowIndex > 0 {
					i = cn.RowIndex - 1
				}
				if _, twice := g.rows[i]; twice {
					i = max(next, g.nRows)
				}
				g.rows[i] = nil
				cells(c, i)
				next = i + 1
				g.nRows, g.nCols = max(g.nRows, next), max(g.nCols, len(g.rows[i]))
			case !uiaIsGrid(cn) && !uiaIsCell(cn):
				rows(c)
			}
		}
	}
	rows(n.ID)
	g.nRows = max(g.nRows, n.RowCount)
	return g
}

// item returns the cell at row and col, 0 when the tree has none; ok is
// false outside the table.
func (g *uiaGrid) item(row, col int) (id platform.AccessID, ok bool) {
	if row < 0 || row >= g.nRows || col < 0 || col >= g.nCols {
		return 0, false
	}
	if r := g.rows[row]; col < len(r) {
		return r[col], true
	}
	return 0, true
}

// headers returns the column headers, or the row headers, of cell id.
func (g *uiaGrid) headers(id platform.AccessID, column bool) []platform.AccessID {
	at, ok := g.cells[id]
	if !ok {
		return nil
	}
	all := g.stubs
	if column {
		all = g.heads
	}
	var out []platform.AccessID
	for _, h := range all {
		if c := g.cells[h]; h != id && (column && c.col == at.col || !column && c.row == at.row) {
			out = append(out, h)
		}
	}
	return out
}
