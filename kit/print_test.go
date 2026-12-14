package kit_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/gfx/pdf/pdftest"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/telatest"
)

// A realistic document printed with kit's components (ADR-328): an
// invoice whose table of lines runs over two A4 pages.

// invoiceLine is a line of the printed invoice.
type invoiceLine struct {
	Item       string
	Qty, Cents int
}

func invoiceLines() []invoiceLine {
	items := []string{"Paper, A4, 500 sheets", "Ink cartridge, black", "Stapler", "Envelopes, C5, 50", "Desk lamp", "Notebook, ruled"}
	var out []invoiceLine
	for i := range 34 {
		out = append(out, invoiceLine{Item: fmt.Sprintf("%s (line %d)", items[i%len(items)], i+1), Qty: 1 + i%4, Cents: 450 + 175*(i%9)})
	}
	return out
}

func money(cents int) string { return fmt.Sprintf("$%d.%02d", cents/100, cents%100) }

// printedInvoice is the invoice; its toolbar is for the screen only.
func printedInvoice() tela.Node {
	lines := invoiceLines()
	total := 0
	for _, l := range lines {
		total += l.Qty * l.Cents
	}
	return h.Div(h.Class("flex flex-col gap-4 p-1"),
		h.Div(h.Class("flex gap-2 print:hidden"), kit.Button{Children: h.Text("Print")}, kit.Button{Variant: kit.Outline, Children: h.Text("Export PDF")}),
		kit.Card{
			TitleLevel: 1, Title: h.Text("Invoice INV-2026-042"),
			Description: h.Text("Acme Supplies · 12 Market Street, Springfield"),
			Action:      kit.Badge{Variant: kit.Success, Dot: true, Children: h.Text("Paid")},
			Children: h.Div(h.Class("grid grid-cols-2 gap-4 text-sm"),
				h.Div(h.Div(h.Class("text-muted-foreground"), h.Text("Billed to")), h.Div(h.Text("Jordan Rivera, Northwind Traders"))),
				h.Div(h.Class("text-right"), h.Div(h.Class("text-muted-foreground"), h.Text("Issued")), h.Div(h.Text("December 13, 2026")))),
		},
		kit.Table[invoiceLine]{
			Caption: "Lines of invoice INV-2026-042.",
			Rows:    lines,
			Columns: []kit.Column[invoiceLine]{
				{Header: "Item", Cell: func(l invoiceLine) tela.Node { return h.Text(l.Item) }},
				{Header: "Qty", Align: kit.AlignRight, Cell: func(l invoiceLine) tela.Node { return h.Textf("%d", l.Qty) }},
				{Header: "Price", Align: kit.AlignRight, Cell: func(l invoiceLine) tela.Node { return h.Text(money(l.Cents)) }},
				{Header: "Amount", Align: kit.AlignRight, Cell: func(l invoiceLine) tela.Node { return h.Text(money(l.Qty * l.Cents)) }},
			},
		},
		h.Div(h.Class("break-inside-avoid flex flex-col gap-4"),
			kit.Separator{},
			h.Div(h.Class("flex justify-between text-base font-semibold"), h.Span(h.Text("Total")), h.Span(h.Text(money(total)))),
			kit.Alert{Role: "note", Title: h.Text("Thank you"), Description: h.Text("Payment was received on December 13, 2026. Keep this invoice for your records.")}),
	)
}

var invoicePaper = tela.PDFOptions{Format: "A4", Margin: tela.PDFMargin{Top: 40, Right: 40, Bottom: 40, Left: 40}, Title: "Invoice INV-2026-042", Author: "Acme Supplies"}

func invoiceApp(t *testing.T) *telatest.App {
	return telatest.Mount(t, printedInvoice(), telatest.Size(800, 600), telatest.Theme(kit.Theme()),
		telatest.RootClass("bg-background text-foreground"))
}

func TestPrintInvoice(t *testing.T) {
	t.Parallel()
	app := invoiceApp(t)
	doc := app.Document(invoicePaper)
	if doc.Pages() != 2 {
		t.Errorf("%d pages, want 2", doc.Pages())
	}
	app.GoldenPages("print_invoice", invoicePaper)
	text := pdftest.Text(t, app.PDF(invoicePaper))
	for _, s := range []string{"Invoice INV-2026-042", "Paid", "Jordan Rivera", "line 1)", "line 34)", "Total", "Thank you"} {
		if !strings.Contains(text, s) {
			t.Errorf("pdftotext: no %q", s)
		}
	}
	if strings.Contains(text, "Export PDF") {
		t.Error("the print:hidden toolbar is in the PDF")
	}
}

// The invoice's pages render in poppler and Ghostscript as Tela renders
// them, within the bounds of the PDF writer's viewer test.
func TestPrintInvoiceViewers(t *testing.T) {
	t.Parallel()
	pdftest.SkipWithoutViewers(t)
	app := invoiceApp(t)
	doc := app.Document(invoicePaper)
	var buf bytes.Buffer
	if err := doc.WritePDF(&buf); err != nil {
		t.Fatal(err)
	}
	for i := range doc.Pages() {
		c := pdftest.Compare(t, buf.Bytes(), i+1, 96, doc.RenderPage(i, 96))
		if bad := c.Within(0.06, 4); len(bad) > 0 {
			name := filepath.Join(os.TempDir(), fmt.Sprintf("tela-invoice-page%d.png", i+1))
			pdftest.SideBySide(name, c.Tela, c.Poppler, c.Ghostscript)
			t.Errorf("page %d: %s differ; tela, poppler and Ghostscript side by side in %s", i+1, strings.Join(bad, ", "), name)
		}
	}
}
