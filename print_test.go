package tela_test

import (
	"bytes"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/gfx/pdf/pdftest"
)

// report is a document of several pages: a title, sections of text (the
// odd ones kept whole, the even ones split between lines), a table, a
// fixed footer on every page and a section that starts a page.
func report() tela.Node {
	section := func(i int) tela.Node {
		keep, says, n := "", "splits between its lines", 13
		if i%2 == 1 {
			keep, says, n = " break-inside-avoid", "keeps its lines together", 4+3*(i%3)
		}
		return Div(Class("mb-6"+keep),
			H2(Class("text-lg font-semibold mb-2 break-after-avoid"), Textf("Section %d", i)),
			P(Class("text-sm leading-6 text-neutral-700"), Text(strings.Repeat(
				fmt.Sprintf("Paragraph %d %s across pages. ", i, says), n))),
		)
	}
	rows := []tela.Child{Class("grid grid-cols-3 border border-neutral-300 text-sm")}
	for i := range 12 {
		bg := ""
		if i%2 == 1 {
			bg = " bg-neutral-100"
		}
		rows = append(rows,
			Div(Class("px-2 py-1"+bg), Textf("Item %d", i)),
			Div(Class("px-2 py-1"+bg), Textf("%d units", 3*i+1)),
			Div(Class("px-2 py-1 text-right"+bg), Textf("$%d.00", 25*i+10)),
		)
	}
	kids := []tela.Child{
		Class("px-2"),
		Div(Class("fixed bottom-0 left-0 right-0 h-6 text-xs text-neutral-500 text-center"), Text("Quarterly report, printed by Tela")),
		H1(Class("text-3xl font-bold mb-4 text-blue-700"), Text("Quarterly report")),
	}
	for i := range 9 {
		kids = append(kids, section(i+1))
	}
	kids = append(kids,
		Div(Class("break-before-page"), H2(Class("text-lg font-semibold mb-2"), Text("Items")), Div(rows...)),
		Div(Class("mt-4 rounded-lg bg-blue-50 border border-blue-200 p-4 text-sm shadow-lg print:shadow-none"),
			Text("Totals are in US dollars.")),
	)
	return Div(kids...)
}

var reportOptions = tela.PDFOptions{
	Margin: tela.PDFMargin{Top: 48, Right: 48, Bottom: 48, Left: 48},
	Title:  "Quarterly report",
	Author: "Tela",
}

func TestExportPDF(t *testing.T) {
	doc, err := tela.Paginate(report(), reportOptions)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Pages() < 3 {
		t.Fatalf("%d pages, want at least 3", doc.Pages())
	}
	if got := doc.PageSize(); got != (tela.Size{Width: 816, Height: 1056}) {
		t.Errorf("page size %v, want Letter (816x1056)", got)
	}
	var a, b bytes.Buffer
	if err := tela.ExportPDF(&a, report(), reportOptions); err != nil {
		t.Fatal(err)
	}
	if err := doc.WritePDF(&b); err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(a.Bytes(), []byte("%PDF-")) || !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatal("ExportPDF and Paginate+WritePDF differ, or do not write a PDF")
	}
	text := pdftest.Text(t, a.Bytes())
	pages := strings.Split(strings.TrimRight(text, "\f"), "\f")
	if len(pages) != doc.Pages() {
		t.Errorf("pdftotext finds %d pages, want %d", len(pages), doc.Pages())
	}
	for i, pg := range pages {
		if !strings.Contains(pg, "Quarterly report, printed by Tela") {
			t.Errorf("page %d has no fixed footer: %q", i+1, pg)
		}
	}
	for _, s := range []string{"Section 1", "Section 9", "Paragraph 3 keeps its lines together", "Paragraph 8 splits", "Item 11", "$285.00", "Totals are in US dollars."} {
		if !strings.Contains(text, s) {
			t.Errorf("pdftotext: no %q", s)
		}
	}
	// The table starts a page (break-before-page).
	if last := pages[len(pages)-1]; !strings.HasPrefix(strings.TrimSpace(last), "Items") {
		t.Errorf("the last page does not start with the table: %q", last)
	}
}

// Every page of the report renders in poppler and Ghostscript as Tela
// renders it (ADR-328's done criterion), within the bounds of the PDF
// writer's viewer test.
func TestExportPDFViewers(t *testing.T) {
	pdftest.SkipWithoutViewers(t)
	doc, err := tela.Paginate(report(), reportOptions)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := doc.WritePDF(&buf); err != nil {
		t.Fatal(err)
	}
	for i := range doc.Pages() {
		c := pdftest.Compare(t, buf.Bytes(), i+1, 96, doc.RenderPage(i, 96))
		if bad := c.Within(0.06, 4); len(bad) > 0 {
			name := filepath.Join(os.TempDir(), fmt.Sprintf("tela-report-page%d.png", i+1))
			pdftest.SideBySide(name, c.Tela, c.Poppler, c.Ghostscript)
			t.Errorf("page %d: %s differ; tela, poppler and Ghostscript side by side in %s", i+1, strings.Join(bad, ", "), name)
		}
	}
}

func TestPDFOptions(t *testing.T) {
	root := Div(Class("h-[100px]"))
	for _, tc := range []struct {
		o    tela.PDFOptions
		want tela.Size
	}{
		{tela.PDFOptions{}, tela.Size{Width: 816, Height: 1056}},
		{tela.PDFOptions{Format: "a4"}, tela.Size{Width: 210 * 96 / 25.4, Height: 297 * 96 / 25.4}},
		{tela.PDFOptions{Format: "A4", Landscape: true}, tela.Size{Width: 297 * 96 / 25.4, Height: 210 * 96 / 25.4}},
		{tela.PDFOptions{Format: "Legal"}, tela.Size{Width: 816, Height: 1344}},
		{tela.PDFOptions{Width: 400, Height: 300}, tela.Size{Width: 400, Height: 300}},
	} {
		doc, err := tela.Paginate(root, tc.o)
		if err != nil {
			t.Errorf("%+v: %v", tc.o, err)
			continue
		}
		if got := doc.PageSize(); got != tc.want || doc.Pages() != 1 {
			t.Errorf("%+v: %d pages of %v, want 1 of %v", tc.o, doc.Pages(), got, tc.want)
		}
	}
	for _, tc := range []struct {
		o    tela.PDFOptions
		want string
	}{
		{tela.PDFOptions{Format: "A7"}, `unknown Format "A7"`},
		{tela.PDFOptions{Width: 100}, "Width and Height both"},
		{tela.PDFOptions{Scale: 3}, "scale"},
		{tela.PDFOptions{Margin: tela.PDFMargin{Left: 500, Right: 400}}, "no room"},
		{tela.PDFOptions{Width: 20000, Height: 100}, "200 inches"},
	} {
		if _, err := tela.Paginate(root, tc.o); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: err = %v, want one with %q", tc.o, err, tc.want)
		}
	}
	if _, err := tela.Paginate(nil, tela.PDFOptions{}); err == nil {
		t.Error("Paginate(nil) did not fail")
	}
}

func TestDocumentDrawPageBand(t *testing.T) {
	doc, err := tela.Paginate(report(), reportOptions)
	if err != nil {
		t.Fatal(err)
	}
	full := doc.RenderPage(0, 150)
	if w, h := full.Rect.Dx(), full.Rect.Dy(); w != 1275 || h != 1650 {
		t.Fatalf("page at 150 dpi is %dx%d, want 1275x1650", w, h)
	}
	band := image.NewRGBA(image.Rect(0, 300, 1275, 420))
	for i := range band.Pix {
		band.Pix[i] = 0xff
	}
	doc.DrawPage(0, 150, band)
	for y := band.Rect.Min.Y; y < band.Rect.Max.Y; y++ {
		a := band.Pix[band.PixOffset(0, y) : band.PixOffset(0, y)+4*1275]
		b := full.Pix[full.PixOffset(0, y) : full.PixOffset(0, y)+4*1275]
		if !bytes.Equal(a, b) {
			t.Fatalf("row %d of the band differs from the full page", y)
		}
	}
}

func TestExportPDFPageNumbers(t *testing.T) {
	opts := reportOptions
	opts.Header = func(page, pages int) tela.Node {
		return Div(Class("flex h-full items-end px-12 pb-2 text-xs text-neutral-500"), Text("Quarterly report"))
	}
	opts.Footer = func(page, pages int) tela.Node {
		return Div(Class("flex h-full items-start justify-end px-12 pt-2 text-xs text-neutral-500"), Textf("Page %d of %d", page, pages))
	}
	doc, err := tela.Paginate(report(), opts)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := doc.WritePDF(&buf); err != nil {
		t.Fatal(err)
	}
	pages := strings.Split(strings.TrimRight(pdftest.Text(t, buf.Bytes()), "\f"), "\f")
	if len(pages) != doc.Pages() || len(pages) < 3 {
		t.Fatalf("pdftotext finds %d pages, want %d (at least 3)", len(pages), doc.Pages())
	}
	for i, pg := range pages {
		if want := fmt.Sprintf("Page %d of %d", i+1, len(pages)); !strings.Contains(pg, want) {
			t.Errorf("page %d has no %q: %q", i+1, want, pg)
		}
		if !strings.HasPrefix(strings.TrimSpace(pg), "Quarterly report") {
			t.Errorf("page %d does not start with its header: %q", i+1, pg)
		}
	}
	// No room for the footer: an error that says so.
	opts.Margin.Bottom = 0
	if _, err := tela.Paginate(report(), opts); err == nil || !strings.Contains(err.Error(), "bottom margin") {
		t.Errorf("a footer without a bottom margin: err = %v", err)
	}
}
