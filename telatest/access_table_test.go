package telatest

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/aria"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/kit"
)

// accessTable returns the cells of the first table of the tree that the app's
// window sent.
func (a *App) accessTable() *platform.AccessTable {
	a.tb.Helper()
	tr := a.win.AccessTree()
	var out *platform.AccessTable
	tr.Walk(func(n *platform.AccessNode, _ int) bool {
		if out == nil {
			out = tr.Table(n.ID)
		}
		return out == nil
	})
	if out == nil {
		a.tb.Fatalf("no table in the bridge's tree:\n%v", tr)
	}
	return out
}

// TestAccessKitTable: the cells of a kit.Table that cover several columns say
// so, and those of a virtual one are at their rows of the whole table.
func TestAccessKitTable(t *testing.T) {
	cols := []kit.Column[int]{
		{Header: "A", Cell: func(i int) tela.Node { return h.Textf("a%d", i) }, Footer: h.Text("Total"), FooterSpan: 2},
		{Header: "B", Cell: func(i int) tela.Node { return h.Textf("b%d", i) }},
		{Header: "C", Cell: func(i int) tela.Node { return h.Textf("c%d", i) }, Footer: h.Text("9")},
	}
	last := func(a *App) string {
		tb := a.accessTable()
		c := tb.Cells[len(tb.Cells)-1]
		return fmt.Sprintf("row %d, columns %d+%d of %d by %d", c.RowIndex, c.ColIndex, c.ColSpan, tb.RowCount, tb.ColCount)
	}
	a := MountFunc(t, func() tela.Node { return kit.Table[int]{Columns: cols, Rows: []int{0, 1}} })
	a.accessOn()
	if got := last(a); got != "row 4, columns 3+1 of 4 by 3" {
		t.Errorf("the last cell of the footer: %s", got)
	}
	noFoot := []kit.Column[int]{{Header: "A", Cell: cols[0].Cell}, {Header: "B", Cell: cols[1].Cell}}
	a = MountFunc(t, func() tela.Node { return kit.Table[int]{Columns: noFoot, Empty: h.Text("No results")} })
	a.accessOn()
	if got := last(a); got != "row 2, columns 1+2 of 2 by 2" {
		t.Errorf("the cell of an empty table: %s", got)
	}
	rows := make([]int, 1000)
	for i := range rows {
		rows[i] = i
	}
	a = MountFunc(t, func() tela.Node {
		return h.Div(h.Class("h-60 flex flex-col"), kit.Table[int]{Columns: noFoot, Rows: rows, RowHeight: 40, Class: "h-full"})
	})
	a.accessOn()
	tb := a.accessTable()
	if tb.RowCount != 1001 || len(tb.Rows) > 100 {
		t.Errorf("a virtual table: %d rows of %d", len(tb.Rows), tb.RowCount)
	}
	if n, _ := a.win.AccessTree().Node(tb.AtIndex(3, 2)); n == nil || n.Role != "cell" {
		t.Errorf("nothing at row 3, column 2 of a virtual table")
	}
}

// TestAccessCalendarColumns: the days of a week that does not show them all are
// in the columns of their weekdays.
func TestAccessCalendarColumns(t *testing.T) {
	a := MountFunc(t, func() tela.Node {
		return kit.Calendar{DefaultFocusedDate: aria.Date{Year: 2026, Month: time.October, Day: 1}, HideOutsideDays: true}
	})
	a.accessOn()
	tr, tb := a.win.AccessTree(), a.accessTable()
	days := 0
	for _, c := range tb.Cells {
		if c.Role != "gridcell" {
			continue
		}
		days++
		n, _ := tr.Node(c.ID)
		var head *platform.AccessNode
		if ids := tb.Headers(c.ID, true); len(ids) == 1 {
			head, _ = tr.Node(ids[0])
		}
		if head == nil || !strings.HasPrefix(n.Name, head.Name) {
			t.Errorf("%q is in column %d, of %+v", n.Name, c.ColIndex, head)
		}
	}
	if days != 31 || tb.ColCount != 7 {
		t.Errorf("%d days, %d columns", days, tb.ColCount)
	}
}
