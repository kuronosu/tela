package platform

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// tableTree returns a tree with a table (node 2) whose rows are written as
// cells of a role letter (c cell, g gridcell, h columnheader, r rowheader) with
// their attributes: "h", "c cs2", "c rs2 ci4", "g ri7"; "ri5" first is the
// row's. The cells are nodes 100*row + column, the rows 100*row, from 1.
func tableTree(t *testing.T, table AccessNode, rows ...string) *AccessTree {
	t.Helper()
	table.ID, table.Role = 2, "grid"
	nodes := []AccessNode{{ID: 1, Kind: AccessRoot, Children: []AccessID{2}}}
	group := AccessNode{ID: 3, Role: "rowgroup"}
	var rest []AccessNode
	attrs := func(n *AccessNode, words []string) {
		for _, w := range words {
			var v int
			if _, err := fmt.Sscanf(w[2:], "%d", &v); err != nil {
				t.Fatal(w, err)
			}
			*map[string]*int{"cs": &n.ColSpan, "rs": &n.RowSpan, "ci": &n.ColIndex, "ri": &n.RowIndex}[w[:2]] = v
		}
	}
	for i, r := range rows {
		row := AccessNode{ID: AccessID(100 * (i + 1)), Role: "row"}
		wrap := AccessNode{ID: row.ID + 50, Role: "generic"} // some cells are in a wrapper
		n := 0
		for _, c := range strings.Split(r, ",") {
			w := strings.Fields(c)
			role := ""
			if len(w) > 0 {
				role = map[string]string{"c": "cell", "g": "gridcell", "h": "columnheader", "r": "rowheader"}[w[0]]
			}
			if role == "" {
				attrs(&row, w)
				continue
			}
			n++
			cell := AccessNode{ID: row.ID + AccessID(n), Role: role}
			attrs(&cell, w[1:])
			rest = append(rest, cell)
			if n > 1 {
				wrap.Children = append(wrap.Children, cell.ID)
			} else {
				row.Children = append(row.Children, cell.ID)
			}
		}
		row.Children = append(row.Children, wrap.ID)
		rest = append(rest, row, wrap)
		group.Children = append(group.Children, row.ID)
	}
	table.Children = []AccessID{3}
	nodes = append(append(nodes, table, group), rest...)
	tr, _, err := (*AccessTree)(nil).Apply(&AccessUpdate{Root: 1, Focus: 1, Nodes: nodes})
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

// places writes where each cell is: "row,col rowindex,colindex", with the spans
// that are not 1.
func places(a *AccessTable) string {
	var out []string
	row := -1
	for _, c := range a.Cells {
		s := fmt.Sprintf("%d,%d %d,%d", c.Row, c.Col, c.RowIndex, c.ColIndex)
		if c.RowSpan > 1 || c.ColSpan > 1 {
			s += fmt.Sprintf(" %dx%d", c.RowSpan, c.ColSpan)
		}
		if c.Row != row {
			s, row = "\n"+s, c.Row
		}
		out = append(out, s)
	}
	return strings.TrimPrefix(strings.ReplaceAll(strings.Join(out, " | "), " | \n", "\n"), "\n")
}

func TestAccessTablePlaces(t *testing.T) {
	for _, c := range []struct {
		name       string
		table      AccessNode
		rows       []string
		want       string
		cols       int
		rowC, colC int
	}{
		{"plain", AccessNode{}, []string{"h, h", "c, c"}, "0,0 1,1 | 0,1 1,2\n1,0 2,1 | 1,1 2,2", 2, 2, 2},
		{"column spans", AccessNode{}, []string{"c, c, c", "c cs2, c"}, "0,0 1,1 | 0,1 1,2 | 0,2 1,3\n1,0 2,1 1x2 | 1,2 2,3", 3, 2, 3},
		{"row spans", AccessNode{}, []string{"c, c rs2, c", "c, c", "c, c, c"},
			"0,0 1,1 | 0,1 1,2 2x1 | 0,2 1,3\n1,0 2,1 | 1,2 2,3\n2,0 3,1 | 2,1 3,2 | 2,2 3,3", 3, 3, 3},
		{"both", AccessNode{}, []string{"c rs3 cs2, c", "c", "c"}, "0,0 1,1 3x2 | 0,2 1,3\n1,2 2,3\n2,2 3,3", 3, 3, 3},
		{"two row spans side by side", AccessNode{}, []string{"c rs2, c rs2, c", "c"}, "0,0 1,1 2x1 | 0,1 1,2 2x1 | 0,2 1,3\n1,2 2,3", 3, 2, 3},
		{"virtual rows", AccessNode{RowCount: 1000}, []string{"ri1, h, h", "ri40, c, c", "c, c"}, "0,0 1,1 | 0,1 1,2\n1,0 40,1 | 1,1 40,2\n2,0 41,1 | 2,1 41,2", 2, 1000, 2},
		{"unknown totals", AccessNode{RowCount: -1, ColCount: -1}, []string{"ri9, c"}, "0,0 9,1", 1, -1, -1},
		{"a row index on the first cell", AccessNode{}, []string{"ri3, c ri7, c", "c"}, "0,0 7,1 | 0,1 7,2\n1,0 8,1", 2, 8, 2},
		{"an index that goes back", AccessNode{}, []string{"ri5, c", "ri2, c"}, "0,0 5,1\n1,0 6,1", 1, 6, 1},
		{"virtual columns", AccessNode{ColCount: 50}, []string{"c ci11, c", "c ci11 cs2, c ci20"}, "0,0 1,11 | 0,1 1,12\n1,0 2,11 1x2 | 1,2 2,20", 3, 2, 50},
		{"a total that is too small", AccessNode{RowCount: 1, ColCount: 1}, []string{"c, c cs3", "c"}, "0,0 1,1 | 0,1 1,2 1x3\n1,0 2,1", 4, 2, 4},
		{"no rows", AccessNode{}, nil, "", 0, 0, 0},
		{"an empty row", AccessNode{}, []string{"c", "ri2", "c"}, "0,0 1,1\n2,0 3,1", 1, 3, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := tableTree(t, c.table, c.rows...).Table(2)
			if got := places(a); got != c.want {
				t.Errorf("got\n%s\nwant\n%s", got, c.want)
			}
			if a.Cols != c.cols || a.RowCount != c.rowC || a.ColCount != c.colC || len(a.Rows) != len(c.rows) {
				t.Errorf("%d rows, %d columns of %d by %d; want %d, %d of %d by %d", len(a.Rows), a.Cols, a.RowCount, a.ColCount, len(c.rows), c.cols, c.rowC, c.colC)
			}
		})
	}
}

// TestAccessTableHeaders: the headers of a cell are those over the columns, or
// beside the rows, that it covers.
func TestAccessTableHeaders(t *testing.T) {
	tr := tableTree(t, AccessNode{}, "h, h cs2, h", "r rs2, c, c cs2", "c, c, c")
	a := tr.Table(2)
	for _, c := range []struct {
		cell   AccessID
		column bool
		want   []AccessID
	}{
		{202, true, []AccessID{102}}, {203, true, []AccessID{102, 103}}, {202, false, []AccessID{201}},
		{301, true, []AccessID{102}}, {301, false, []AccessID{201}}, {303, true, []AccessID{103}},
		{201, true, []AccessID{101}}, {201, false, nil}, {102, true, nil}, {999, true, nil},
	} {
		if got := a.Headers(c.cell, c.column); !slices.Equal(got, c.want) {
			t.Errorf("Headers(%d, %v) = %v, want %v", c.cell, c.column, got, c.want)
		}
	}
	if c, ok := a.Cell(202); !ok || !reflect.DeepEqual(c, AccessCell{ID: 202, Role: "cell", Row: 1, Col: 1, RowSpan: 1, ColSpan: 1, RowIndex: 2, ColIndex: 2}) {
		t.Errorf("Cell = %+v, %v", c, ok)
	}
	if a.AtIndex(2, 4) != 203 || a.AtIndex(3, 1) != 201 || a.AtIndex(3, 5) != 0 || a.AtIndex(9, 1) != 0 || a.At(-1, 0) != 0 {
		t.Error("AtIndex or At is wrong")
	}
}

// TestAccessTableNested: a table in a cell has its own cells, and TableOf finds
// the table of a row and of a cell.
func TestAccessTableNested(t *testing.T) {
	tr, _, err := (*AccessTree)(nil).Apply(&AccessUpdate{Root: 1, Focus: 1, Nodes: []AccessNode{
		{ID: 1, Kind: AccessRoot, Children: []AccessID{2, 20}},
		{ID: 2, Role: "table", Children: []AccessID{3}},
		{ID: 3, Role: "row", Children: []AccessID{4}},
		{ID: 4, Role: "cell", Children: []AccessID{5}},
		{ID: 5, Role: "grid", Children: []AccessID{6}},
		{ID: 6, Role: "row", Children: []AccessID{7, 8}},
		{ID: 7, Role: "gridcell"},
		{ID: 8, Role: "gridcell"},
		{ID: 20, Role: "cell"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if a, b := tr.Table(2), tr.Table(5); len(a.Cells) != 1 || len(b.Cells) != 2 || tr.Table(3) != nil || tr.Table(99) != nil {
		t.Errorf("%d and %d cells", len(a.Cells), len(b.Cells))
	}
	for id, want := range map[AccessID]AccessID{3: 2, 4: 2, 6: 5, 8: 5, 20: 0, 5: 0, 1: 0, 99: 0} {
		if got := tr.TableOf(id); got != want {
			t.Errorf("TableOf(%d) = %d, want %d", id, got, want)
		}
	}
}

// TestAccessTableRandom compares the places with those of a grid filled slot
// by slot.
func TestAccessTableRandom(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 9))
	for range 300 {
		var rows []string
		for range 1 + r.IntN(6) {
			var cells []string
			for range r.IntN(5) {
				cells = append(cells, fmt.Sprintf("c rs%d cs%d", r.IntN(4), r.IntN(3)))
			}
			rows = append(rows, strings.Join(cells, ","))
		}
		a := tableTree(t, AccessNode{}, rows...).Table(2)
		owner := map[[2]int]AccessID{} // the first cell of each slot
		cols := 0
		i := 0
		for y := range rows {
			x := 0
			for ; i < len(a.Cells) && a.Cells[i].Row == y; i++ {
				for owner[[2]int{y, x}] != 0 {
					x++
				}
				c := a.Cells[i]
				if c.Col != x || c.ColIndex != x+1 {
					t.Fatalf("%q: cell %d at column %d (index %d), want %d", rows, c.ID, c.Col, c.ColIndex, x)
				}
				for dy := range c.RowSpan {
					for dx := range c.ColSpan {
						if k := [2]int{y + dy, x + dx}; owner[k] == 0 {
							owner[k] = c.ID
						}
					}
				}
				x += c.ColSpan
				cols = max(cols, x)
			}
		}
		if a.Cols != cols {
			t.Fatalf("%q: %d columns, want %d", rows, a.Cols, cols)
		}
		for y := range rows {
			for x := range cols + 1 {
				got, want := a.At(y, x), owner[[2]int{y, x}]
				if (got == 0) != (want == 0) || got != a.AtIndex(y+1, x+1) {
					t.Fatalf("%q: At(%d, %d) = %d, want %d", rows, y, x, got, want)
				}
			}
		}
	}
}
