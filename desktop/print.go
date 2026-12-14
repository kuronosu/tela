package desktop

import (
	"bytes"
	"fmt"
	"image"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/platform"
)

// PrintResult is the outcome of a print dialog ([Print]).
type PrintResult struct {
	// Printed is set when the user chose to print and the job reached the
	// OS (the printer itself may still fail later, which is not
	// reported). False with a nil error: the user canceled.
	Printed bool
	// Paper is the paper the user chose, in logical pixels as it is named
	// (portrait: A4 is 793.7 × 1122.5 whatever the orientation), where the
	// OS tells; zero otherwise.
	Paper tela.Size
	// Landscape is set when the user turned the paper.
	Landscape bool
}

// Print shows the OS's print dialog for doc, a tree laid out on pages
// ([tela.Paginate]), and prints it on the printer the user chooses:
//
//	doc, err := tela.Paginate(Invoice(order), tela.PDFOptions{Format: "A4", Title: "Invoice 42"})
//	if err != nil {
//	    return err
//	}
//	desktop.Print(doc, func(r desktop.PrintResult, err error) {
//	    if err == nil && r.Printed {
//	        setStatus("Sent to the printer")
//	    }
//	})
//
// The dialog starts with the document's paper and orientation, and names
// the job with [Title], else the document's title; [Parent] makes it
// modal to a window. The other options are ignored. On Linux and macOS
// the OS prints the document's PDF; on Windows Tela draws each page at
// the printer's resolution, off the UI thread.
//
// Same rules as [OpenFile]: call it on the UI thread; done runs later on
// the UI thread, exactly once, with Printed false and a nil error when the
// user canceled. The returned error says the dialog could not be shown
// (errors.Is(err, [ErrUnsupported]): on Linux, no XDG Desktop Portal with
// printing), and done is then never called. Tests answer the dialog with
// telatest's App.AnswerPrintDialog.
func Print(doc *tela.Document, done func(PrintResult, error), opts ...DialogOption) error {
	switch {
	case done == nil:
		panic("desktop.Print(doc, nil): pass the function that receives the outcome, such as desktop.Print(doc, func(r desktop.PrintResult, err error) { ... })")
	case doc == nil:
		panic("desktop.Print(nil, ...): pass a document made by tela.Paginate")
	}
	c := dialogOptions("Print", opts)
	d, err := running("Print")
	if err != nil {
		return err
	}
	// perf: the PDF is written on the UI thread; a long document could be
	// written on another goroutine before the dialog opens.
	var buf bytes.Buffer
	if err := doc.WritePDF(&buf); err != nil {
		return wrap("Print", err)
	}
	title := c.title
	if title == "" {
		title = doc.Title()
	}
	size := doc.PageSize()
	orient := platform.OrientationPortrait
	if size.Width > size.Height {
		orient = platform.OrientationLandscape
	}
	pt := platform.PrintSize{W: float64(size.Width) * 0.75, H: float64(size.Height) * 0.75}
	job := platform.PrintJob{
		Parent:   d.PlatformWindow(window(d, c.parent)),
		Title:    title,
		PDF:      buf.Bytes(),
		Pages:    doc.Pages(),
		PageSize: pt,
		Render:   renderPage(doc),
		Setup:    platform.PageSetup{Paper: platform.PortraitPaper(pt), Orientation: orient},
	}
	err = d.Services().Print(job, func(r platform.PrintResult, err error) {
		done(printResult(r), wrap("Print", err))
	})
	return wrap("Print", err)
}

// renderPage returns the Render of a print job of doc: a band of a page at
// a DPI, with a panic returned as the error that ends the job.
func renderPage(doc *tela.Document) func(page int, dpi float64, dst *image.RGBA) (err error) {
	return func(page int, dpi float64, dst *image.RGBA) (err error) {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("drawing page %d: %v", page+1, r)
			}
		}()
		doc.DrawPage(page, dpi, dst)
		return nil
	}
}

// printResult converts the platform's outcome.
func printResult(r platform.PrintResult) PrintResult {
	out := PrintResult{Printed: r.Printed, Landscape: r.Setup.Orientation == platform.OrientationLandscape}
	if p := r.Setup.Paper; !p.Empty() {
		out.Paper = tela.Size{Width: float32(p.W / 0.75), Height: float32(p.H / 0.75)}
	}
	return out
}
