//go:build darwin

package cocoa

import (
	"errors"
	"fmt"
	"sync"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/platform"
)

// Printing (platform contract v19, ADR-327): an NSPrintOperation of a
// TelaPrintView, a view that draws the job's PDF with CoreGraphics. See
// "Printing" in the platform package documentation.
//
//   - The view's pages are the paper's size, read from the operation's
//     NSPrintInfo in knowsPageRange:, which AppKit calls after the print
//     panel closed (and for the panel's preview): the paper and
//     orientation the user chose count. Its margins are 0, so a page
//     rectangle is the whole sheet; what falls outside the printer's
//     imageable area is clipped by the printer, as on Win32.
//   - drawRect: draws the operation's current page (1-based) fitted into
//     its rectangle: centered, shrunk to fit, never enlarged, with
//     CGContextDrawPDFPage on the graphics context's CGContext. The PDF's
//     MediaBox is taken to be [0 0 W H] of the job's PageSize, as Tela's
//     PDF writer makes it.
//   - The print panel shows copies, page range, paper size, orientation
//     and the preview; AppKit's printing system applies them.
//   - With a parent window on screen the panel is a sheet on it
//     (runOperationModalForWindow:delegate:didRunSelector:contextInfo:,
//     answered by TelaPrintDelegate's printOperationDidRun:success:contextInfo:).
//     Without one, runOperation runs its app-modal loop from a run loop
//     block, outside a delivery pass (as a popup menu's tracking loop).
//   - success NO is reported as a cancel: AppKit does not tell a canceled
//     panel from a failed job.
//   - canSpawnSeparateThread is NO: the view draws on the main thread.

// NSPrintPanel options (NSPrintPanel.h).
const (
	printPanelShowsCopies      = 1 << 0
	printPanelShowsPageRange   = 1 << 1
	printPanelShowsPaperSize   = 1 << 2
	printPanelShowsOrientation = 1 << 3
	printPanelShowsPreview     = 1 << 17
	paperOrientationLandscape  = 1 // NSPaperOrientationLandscape
)

// prsel holds the selectors of printing.
var prsel = struct {
	sharedPrintInfo, copy, setPaperSize, paperSize, setOrientation, orientation        darwin.SEL
	setTopMargin, setBottomMargin, setLeftMargin, setRightMargin                       darwin.SEL
	printOperationWithView, setJobTitle, setShowsPrintPanel, setShowsProgressPanel     darwin.SEL
	printPanel, options, setOptions, setCanSpawnSeparateThread, runOperation, runModal darwin.SEL
	printInfo, currentOperation, currentPage, setFrameSize, currentContext, cgContext  darwin.SEL
	didRun                                                                             darwin.SEL
}{
	sharedPrintInfo:           darwin.Sel("sharedPrintInfo"),
	copy:                      darwin.Sel("copy"),
	setPaperSize:              darwin.Sel("setPaperSize:"),
	paperSize:                 darwin.Sel("paperSize"),
	setOrientation:            darwin.Sel("setOrientation:"),
	orientation:               darwin.Sel("orientation"),
	setTopMargin:              darwin.Sel("setTopMargin:"),
	setBottomMargin:           darwin.Sel("setBottomMargin:"),
	setLeftMargin:             darwin.Sel("setLeftMargin:"),
	setRightMargin:            darwin.Sel("setRightMargin:"),
	printOperationWithView:    darwin.Sel("printOperationWithView:printInfo:"),
	setJobTitle:               darwin.Sel("setJobTitle:"),
	setShowsPrintPanel:        darwin.Sel("setShowsPrintPanel:"),
	setShowsProgressPanel:     darwin.Sel("setShowsProgressPanel:"),
	printPanel:                darwin.Sel("printPanel"),
	options:                   darwin.Sel("options"),
	setOptions:                darwin.Sel("setOptions:"),
	setCanSpawnSeparateThread: darwin.Sel("setCanSpawnSeparateThread:"),
	runOperation:              darwin.Sel("runOperation"),
	runModal:                  darwin.Sel("runOperationModalForWindow:delegate:didRunSelector:contextInfo:"),
	printInfo:                 darwin.Sel("printInfo"),
	currentOperation:          darwin.Sel("currentOperation"),
	currentPage:               darwin.Sel("currentPage"),
	setFrameSize:              darwin.Sel("setFrameSize:"),
	currentContext:            darwin.Sel("currentContext"),
	cgContext:                 darwin.Sel("CGContext"),
	didRun:                    darwin.Sel("printOperationDidRun:success:contextInfo:"),
}

// printClasses are the classes of printing, registered once.
var printClasses struct {
	once     sync.Once
	view     darwin.Class // TelaPrintView
	delegate darwin.Class // TelaPrintDelegate
	err      error
}

// printJobs maps a TelaPrintView, and its TelaPrintDelegate, to its
// request (main thread; the lock guards against a stray call).
var printJobs = struct {
	sync.Mutex
	views     map[darwin.ID]*printRequest
	delegates map[darwin.ID]*printRequest
}{views: map[darwin.ID]*printRequest{}, delegates: map[darwin.ID]*printRequest{}}

// printRequest is a print operation the app asked for.
type printRequest struct {
	b        *Backend
	job      platform.PrintJob
	done     func(platform.PrintResult, error)
	doc      uintptr       // CGPDFDocument (+1)
	pages    int           // printed pages: the job's, at most the PDF's
	page     darwin.CGSize // a page rectangle: the paper, as it lies
	view     darwin.ID     // TelaPrintView (+1)
	delegate darwin.ID     // TelaPrintDelegate (+1), or 0
	op       darwin.ID     // NSPrintOperation (+1)
	ended    bool
}

func setupPrint() error {
	c := &printClasses
	c.once.Do(func() {
		var err error
		c.view, err = darwin.RegisterClass("TelaPrintView", darwin.GetClass("NSView"), nil, []darwin.Method{
			{Sel: darwin.Sel("knowsPageRange:"), Fn: printKnowsPageRange},
			{Sel: darwin.Sel("rectForPage:"), Fn: printRectForPage},
			{Sel: darwin.Sel("drawRect:"), Fn: printDrawRect},
		})
		if err != nil {
			c.err = fmt.Errorf("cocoa: registering TelaPrintView: %w", err)
			return
		}
		c.delegate, err = darwin.RegisterClass("TelaPrintDelegate", darwin.GetClass("NSObject"), nil, []darwin.Method{
			{Sel: prsel.didRun, Fn: printDidRun},
		})
		if err != nil {
			c.err = fmt.Errorf("cocoa: registering TelaPrintDelegate: %w", err)
		}
	})
	return c.err
}

// Print shows the print panel for job and prints its PDF (see the
// comment at the top of the file).
func (d desktop) Print(job platform.PrintJob, done func(platform.PrintResult, error)) error {
	platform.CheckPrintJob(job, done != nil)
	b := d.b
	if b.closed {
		return errClosed
	}
	if err := setupPrint(); err != nil {
		return errNoHelpers("Print", err)
	}
	b.startPrint(&printRequest{b: b, job: job, done: done})
	return nil
}

// startPrint runs the operation from a run loop block, outside a pass and
// once [NSApp run] runs.
func (b *Backend) startPrint(r *printRequest) {
	b.onMain(func() {
		if b.pumping || !b.running {
			b.startPrint(r)
			return
		}
		if err := r.run(); err != nil {
			r.release()
			b.answer(func() { r.done(platform.PrintResult{}, err) })
		}
	})
}

// run creates the document, the view and the operation, and runs it.
func (r *printRequest) run() error {
	b := r.b
	if err := r.load(); err != nil {
		return err
	}
	info := r.newPrintInfo()
	if info == 0 {
		return errors.New("cocoa: Print: no NSPrintInfo")
	}
	defer darwin.Release(info)
	if err := r.newView(info); err != nil {
		return err
	}
	op := darwin.SendClass(darwin.GetClass("NSPrintOperation"), prsel.printOperationWithView, r.view, info)
	if op == 0 {
		return errors.New("cocoa: Print: creating the print operation failed")
	}
	r.op = darwin.Retain(op)
	if r.job.Title != "" {
		darwin.Send(op, prsel.setJobTitle, darwin.AutoString(r.job.Title))
	}
	darwin.Send(op, prsel.setShowsPrintPanel, true)
	darwin.Send(op, prsel.setShowsProgressPanel, true)
	darwin.Send(op, prsel.setCanSpawnSeparateThread, false)
	if panel := darwin.Send(op, prsel.printPanel); panel != 0 {
		opts := darwin.SendUint(panel, prsel.options) | printPanelShowsCopies | printPanelShowsPageRange |
			printPanelShowsPaperSize | printPanelShowsOrientation | printPanelShowsPreview
		darwin.Send(panel, prsel.setOptions, uint(opts))
	}

	if w := b.sheetParent(r.job.Parent); w != nil {
		r.delegate = darwin.Send(darwin.SendClass(printClasses.delegate, sel.alloc), sel.init)
		printJobs.Lock()
		printJobs.delegates[r.delegate] = r
		printJobs.Unlock()
		darwin.Send(op, prsel.runModal, w.ns, r.delegate, prsel.didRun, uintptr(0))
		return nil
	}
	activateApp()
	r.finish(darwin.SendBool(op, prsel.runOperation))
	return nil
}

// load reads the job's PDF into a CGPDFDocument.
func (r *printRequest) load() error {
	data := darwin.CFDataCreate(0, &r.job.PDF[0], len(r.job.PDF))
	if data == 0 {
		return errors.New("cocoa: Print: CFDataCreate failed")
	}
	provider := darwin.CGDataProviderCreateWithCFData(data)
	darwin.CFRelease(data)
	if provider == 0 {
		return errors.New("cocoa: Print: CGDataProviderCreateWithCFData failed")
	}
	r.doc = darwin.CGPDFDocumentCreateWithProvider(provider)
	darwin.CGDataProviderRelease(provider)
	if r.doc == 0 {
		return errors.New("cocoa: Print: CoreGraphics cannot read the job's PDF")
	}
	r.pages = min(r.job.Pages, int(darwin.CGPDFDocumentGetNumberOfPages(r.doc)))
	if r.pages < 1 {
		return errors.New("cocoa: Print: the job's PDF has no pages")
	}
	return nil
}

// newPrintInfo returns a copy (+1) of the shared print info with the
// job's paper and orientation and no margins, or 0.
func (r *printRequest) newPrintInfo() darwin.ID {
	info := darwin.Send(darwin.SendClass(darwin.GetClass("NSPrintInfo"), prsel.sharedPrintInfo), prsel.copy)
	if info == 0 {
		return 0
	}
	if !r.job.Setup.Paper.Empty() {
		p := platform.PortraitPaper(r.job.Setup.Paper)
		darwin.Send(info, prsel.setPaperSize, darwin.CGSize{Width: p.W, Height: p.H})
	}
	orientation := 0
	if r.job.InitialOrientation() == platform.OrientationLandscape {
		orientation = paperOrientationLandscape
	}
	darwin.Send(info, prsel.setOrientation, orientation) // swaps paperSize to lie as it says
	for _, m := range []darwin.SEL{prsel.setTopMargin, prsel.setBottomMargin, prsel.setLeftMargin, prsel.setRightMargin} {
		darwin.Send(info, m, darwin.CGFloat(0))
	}
	return info
}

// newView creates the request's TelaPrintView, a sheet of info's paper
// per page.
func (r *printRequest) newView(info darwin.ID) error {
	paper := darwin.SendPoint(info, prsel.paperSize) // an NSSize: two doubles, as a CGPoint
	r.page = darwin.CGSize{Width: paper.X, Height: paper.Y}
	r.view = darwin.Send(darwin.SendClass(printClasses.view, sel.alloc), sel.initWithFrame,
		darwin.CGRect{Size: darwin.CGSize{Width: r.page.Width, Height: r.page.Height * float64(r.pages)}})
	if r.view == 0 {
		return errors.New("cocoa: Print: creating the print view failed")
	}
	printJobs.Lock()
	printJobs.views[r.view] = r
	printJobs.Unlock()
	return nil
}

// finish answers the request with the operation's outcome and the paper
// its print info ended with, and releases it. Main thread.
func (r *printRequest) finish(success bool) {
	if r.ended {
		return
	}
	var res platform.PrintResult
	if success && r.op != 0 {
		res.Printed = true
		if info := darwin.Send(r.op, prsel.printInfo); info != 0 {
			p := darwin.SendPoint(info, prsel.paperSize)
			res.Setup = platform.PageSetup{Paper: platform.PortraitPaper(platform.PrintSize{W: p.X, H: p.Y}), Orientation: platform.OrientationPortrait}
			if darwin.SendInt(info, prsel.orientation) == paperOrientationLandscape {
				res.Setup.Orientation = platform.OrientationLandscape
			}
		}
	}
	r.release()
	done := r.done
	r.b.answer(func() { done(res, nil) })
}

// release frees the request's objects, once.
func (r *printRequest) release() {
	if r.ended {
		return
	}
	r.ended = true
	printJobs.Lock()
	delete(printJobs.views, r.view)
	delete(printJobs.delegates, r.delegate)
	printJobs.Unlock()
	darwin.Release(r.op)
	darwin.Release(r.view)
	darwin.Release(r.delegate)
	if r.doc != 0 {
		darwin.CGPDFDocumentRelease(r.doc)
	}
	r.op, r.view, r.delegate, r.doc = 0, 0, 0, 0
}

func printViewRequest(view darwin.ID) *printRequest {
	printJobs.Lock()
	defer printJobs.Unlock()
	return printJobs.views[view]
}

// printKnowsPageRange is TelaPrintView's knowsPageRange:: the pages, with
// the view sized to as many sheets of the paper the operation now has.
func printKnowsPageRange(self darwin.ID, _ darwin.SEL, rng *darwin.NSRange) bool {
	r := printViewRequest(self)
	if r == nil || r.ended || rng == nil {
		return false
	}
	if op := darwin.SendClass(darwin.GetClass("NSPrintOperation"), prsel.currentOperation); op != 0 {
		if info := darwin.Send(op, prsel.printInfo); info != 0 {
			p := darwin.SendPoint(info, prsel.paperSize)
			if p.X > 0 && p.Y > 0 {
				r.page = darwin.CGSize{Width: p.X, Height: p.Y}
			}
		}
	}
	darwin.Send(self, prsel.setFrameSize, darwin.CGSize{Width: r.page.Width, Height: r.page.Height * float64(r.pages)})
	rng.Location, rng.Length = 1, uint(r.pages)
	return true
}

// printRectForPage is TelaPrintView's rectForPage:: sheet n (1-based),
// from the view's bottom.
func printRectForPage(self darwin.ID, _ darwin.SEL, n int) darwin.CGRect {
	r := printViewRequest(self)
	if r == nil || n < 1 || n > r.pages {
		return darwin.CGRect{}
	}
	return darwin.CGRect{
		Origin: darwin.CGPoint{Y: r.page.Height * float64(n-1)},
		Size:   r.page,
	}
}

// printDrawRect is TelaPrintView's drawRect:: the operation's current
// page of the PDF, fitted into its sheet.
func printDrawRect(self darwin.ID, _ darwin.SEL, _ darwin.CGRect) {
	r := printViewRequest(self)
	if r == nil || r.ended || r.doc == 0 {
		return
	}
	op := darwin.SendClass(darwin.GetClass("NSPrintOperation"), prsel.currentOperation)
	gc := darwin.SendClass(darwin.GetClass("NSGraphicsContext"), prsel.currentContext)
	if op == 0 || gc == 0 {
		return
	}
	n := darwin.SendInt(op, prsel.currentPage)
	ctx := uintptr(darwin.Send(gc, prsel.cgContext))
	page := darwin.CGPDFDocumentGetPage(r.doc, uint(max(n, 1)))
	if ctx == 0 || page == 0 || n < 1 || n > r.pages {
		return
	}
	sheet := printRectForPage(self, 0, n)
	x, y, s := fitPage(r.job.PageSize, sheet.Size.Width, sheet.Size.Height)
	darwin.CGContextSaveGState(ctx)
	darwin.CGContextTranslateCTM(ctx, sheet.Origin.X+x, sheet.Origin.Y+y)
	darwin.CGContextScaleCTM(ctx, s, s)
	darwin.CGContextDrawPDFPage(ctx, page)
	darwin.CGContextRestoreGState(ctx)
}

// printDidRun is TelaPrintDelegate's printOperationDidRun:success:contextInfo:
// for a sheet. success is a BOOL in a register: only its low byte counts.
func printDidRun(self darwin.ID, _ darwin.SEL, _ darwin.ID, success uintptr, _ uintptr) {
	printJobs.Lock()
	r := printJobs.delegates[self]
	printJobs.Unlock()
	if r == nil {
		return
	}
	r.b.guard(func() { r.finish(success&0xff != 0) })
}
