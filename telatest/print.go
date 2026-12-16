package telatest

import (
	"bytes"
	"fmt"
	"image"
	"strings"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/headless"
	"github.com/kuronosu/tela/internal/testutil/golden"
)

// Pages and printing in tests (ADR-328): the app's root laid out on pages
// as tela.Paginate lays it out on the app's UI thread, and the print
// dialogs desktop.Print opens, answered by the test as file dialogs are.

// Document lays the root the app was mounted with out on pages
// ([tela.Paginate]) as the app would on its UI thread: with the app's
// fonts, theme, class aliases and root class, in the light color scheme
// unless opts says otherwise. It is a new tree of the root, built from
// its first state, not the window's (an app prints what its window shows
// with tela.Snapshot). It fails the test on an error.
func (a *App) Document(opts tela.PDFOptions) *tela.Document {
	a.tb.Helper()
	a.mustRun()
	doc, err := tela.Paginate(a.sh.root, opts)
	if err != nil {
		a.fatalf("Document: %v", err)
	}
	return doc
}

// PDF returns the app's root as a PDF document ([App.Document],
// [tela.ExportPDF]).
func (a *App) PDF(opts tela.PDFOptions) []byte {
	a.tb.Helper()
	var buf bytes.Buffer
	if err := a.Document(opts).WritePDF(&buf); err != nil {
		a.fatalf("PDF: %v", err)
	}
	return buf.Bytes()
}

// Pages returns the pages of the app's root ([App.Document]) as images
// at 96 dots per inch, a pixel per logical pixel of the paper.
func (a *App) Pages(opts tela.PDFOptions) []*image.RGBA {
	a.tb.Helper()
	doc := a.Document(opts)
	out := make([]*image.RGBA, doc.Pages())
	for i := range out {
		out[i] = doc.RenderPage(i, 96)
	}
	return out
}

// GoldenPages compares the pages of the app's root ([App.Pages]) with
// testdata/<name>_p1.png, <name>_p2.png and so on, bit by bit as
// [App.Golden] does (TELA_UPDATE=1 writes them). A name with the ".png"
// extension has it removed first.
//
//	app.GoldenPages("invoice", tela.PDFOptions{Format: "A4"}) // testdata/invoice_p1.png, ...
func (a *App) GoldenPages(name string, opts tela.PDFOptions) {
	a.tb.Helper()
	base := strings.TrimSuffix(name, ".png")
	for i, img := range a.Pages(opts) {
		golden.Image(a.tb, fmt.Sprintf("%s_p%d.png", base, i+1), img)
	}
}

// PrintDialog is a print dialog the app shows (desktop.Print) and the
// test has not answered.
type PrintDialog struct {
	// Title names the job (desktop.Title, else the document's title).
	Title string
	// Pages is the number of pages and PageSize their size in logical
	// pixels.
	Pages    int
	PageSize tela.Size
	// Paper and Landscape are the dialog's initial paper (portrait, in
	// logical pixels) and orientation.
	Paper     tela.Size
	Landscape bool
	// PDF is the document the OS prints.
	PDF []byte
}

// PrintDialogs returns the print dialogs open now, oldest first, after
// settling the app.
func (a *App) PrintDialogs() []PrintDialog {
	a.tb.Helper()
	a.settleAfter()
	var out []PrintDialog
	for _, d := range a.backend.OpenDialogs() {
		if d.Kind != headless.DialogPrint {
			continue
		}
		j := d.Print
		out = append(out, PrintDialog{
			Title: j.Title, Pages: j.Pages, PageSize: pxSize(j.PageSize),
			Paper: pxSize(j.Setup.Paper), Landscape: j.InitialOrientation() == platform.OrientationLandscape,
			PDF: j.PDF,
		})
	}
	return out
}

// pxSize converts a size in points to logical pixels.
func pxSize(s platform.PrintSize) tela.Size {
	return tela.Size{Width: float32(s.W / platform.PointsPerPx), Height: float32(s.H / platform.PointsPerPx)}
}

// printDialog returns the oldest open print dialog, failing the test
// without one.
func (a *App) printDialog(what string) headless.Dialog {
	a.tb.Helper()
	a.mustRun()
	a.settleAfter()
	for _, d := range a.backend.OpenDialogs() {
		if d.Kind == headless.DialogPrint {
			return d
		}
	}
	a.fatalf("%s: no print dialog is open (the app's desktop.Print was not called, or was answered already)", what)
	return headless.Dialog{}
}

// AnswerPrintDialog answers the oldest open print dialog as the user
// would: r.Printed prints, with r's paper and orientation (a zero Paper:
// the dialog's initial ones); otherwise the user cancels. The app's
// callback runs and the app settles. It fails the test when no print
// dialog is open.
//
//	app.Click(telatest.ByRole("button", "Print"))
//	app.AnswerPrintDialog(desktop.PrintResult{Printed: true})
func (a *App) AnswerPrintDialog(r desktop.PrintResult) {
	a.tb.Helper()
	d := a.printDialog("AnswerPrintDialog")
	var res platform.PrintResult
	if r.Printed {
		res.Printed = true
		res.Setup = d.Print.Setup
		res.Setup.Orientation = d.Print.InitialOrientation()
		if r.Paper != (tela.Size{}) {
			res.Setup.Paper = platform.PrintSize{W: float64(r.Paper.Width) * platform.PointsPerPx, H: float64(r.Paper.Height) * platform.PointsPerPx}
			res.Setup.Orientation = platform.OrientationPortrait
			if r.Landscape {
				res.Setup.Orientation = platform.OrientationLandscape
			}
		}
		if res.Setup.Paper == (platform.PrintSize{}) {
			res.Setup.Paper = platform.PortraitPaper(d.Print.PageSize)
		}
	}
	a.backend.AnswerDialog(d.ID, headless.DialogResponse{Print: res})
	a.settleAfter()
}

// PrintDialogPage draws page (from 0) of the oldest open print dialog's
// job at dpi dots per inch, as Tela draws it for a printer on Windows. It
// fails the test when no print dialog is open or the drawing fails.
func (a *App) PrintDialogPage(page int, dpi float64) *image.RGBA {
	a.tb.Helper()
	d := a.printDialog("PrintDialogPage")
	if page < 0 || page >= d.Print.Pages {
		a.fatalf("PrintDialogPage(%d): the job has pages 0 to %d", page, d.Print.Pages-1)
	}
	img, err := a.backend.RenderPrintPage(d.ID, page, dpi)
	if err != nil {
		a.fatalf("PrintDialogPage(%d, %g): %v", page, dpi, err)
	}
	return img
}
