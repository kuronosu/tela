package kit_test

import (
	"fmt"
	"image"
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

func TestTableWiderThanThePagePrints(t *testing.T) {
	// A Table wider than the page is in a container that overflows
	// sideways: its rows go on across pages, under its header.
	rows := make([]int, 40)
	for i := range rows {
		rows[i] = i
	}
	cell := func(format string) func(int) tela.Node {
		return func(i int) tela.Node { return h.Text(fmt.Sprintf(format, i)) }
	}
	doc, err := tela.Paginate(kit.Table[int]{Rows: rows, Columns: []kit.Column[int]{
		{Header: "Invoice", Width: "200px", Cell: cell("INV-%03d")},
		{Header: "Customer", Width: "300px", Cell: cell("Customer %d")},
		{Header: "Address", Width: "300px", Cell: cell("%d Market Street")},
	}}, tela.PDFOptions{Width: 400, Height: 500})
	if err != nil {
		t.Fatal(err)
	}
	// 40 rows of 37px, at most 12 under the header of 40px.
	if n := doc.Pages(); n != 4 {
		t.Fatalf("%d pages, want 4", n)
	}
	header := func(page int) *image.RGBA {
		return doc.RenderPage(page, 96).SubImage(image.Rect(0, 0, 400, 38)).(*image.RGBA)
	}
	ink := 0
	first := header(0)
	for page := 1; page < doc.Pages(); page++ {
		got := header(page)
		for y := range 38 {
			for x := range 400 {
				if got.RGBAAt(x, y) != first.RGBAAt(x, y) {
					t.Fatalf("page %d has no table header at its top: (%d,%d) is %v, want %v", page+1, x, y, got.RGBAAt(x, y), first.RGBAAt(x, y))
				}
				if got.RGBAAt(x, y).R < 100 {
					ink++
				}
			}
		}
	}
	if ink == 0 {
		t.Error("the header has no text")
	}
}
