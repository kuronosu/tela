package headless

import (
	"fmt"
	"image"
	"slices"

	"github.com/kuronosu/tela/internal/platform"
)

// --- printing (platform contract v19, ADR-327) ---
//
// A print dialog is a Dialog of kind DialogPrint, recorded with its job
// and answered like the other dialogs (SetDialogResponder, AnswerDialog)
// with a DialogResponse whose Print is the outcome: Printed and the setup
// the user chose, the zero value for a cancel, or Err. Nothing is
// printed and Render is never called by the backend; a test may call
// the recorded job's Render as a rasterizing backend would
// (RenderPrintPage). ServicePrint makes Print unsupported.

// Print records a print dialog and answers it through the responder, or
// leaves it open.
func (d desktop) Print(job platform.PrintJob, done func(platform.PrintResult, error)) error {
	platform.CheckPrintJob(job, done != nil)
	job.PDF = slices.Clone(job.PDF)
	return d.request(Dialog{Kind: DialogPrint, Print: job}, ServicePrint, func(r DialogResponse) {
		if r.Err != nil {
			done(platform.PrintResult{}, r.Err)
			return
		}
		done(r.Print, nil)
	})
}

// checkPrintResponse panics if r is not an answer a print dialog could
// give: paths, a menu item or a message box answer, a result that is not
// printed but has a setup, or an invalid setup.
func checkPrintResponse(d Dialog, r DialogResponse) {
	switch {
	case len(r.Paths) > 0 || r.Item != 0 || r.Answer != 0:
		panic(fmt.Sprintf("headless: dialog %d is a print dialog, answered with paths, an item or a message box answer; set Print", d.ID))
	case r.Err != nil:
	case !r.Print.Printed && r.Print.Setup != (platform.PageSetup{}):
		panic(fmt.Sprintf("headless: dialog %d: a canceled print dialog reports no setup (got %+v)", d.ID, r.Print.Setup))
	case r.Print.Setup.Orientation == platform.OrientationAuto && r.Print.Setup.Paper != (platform.PrintSize{}):
		panic(fmt.Sprintf("headless: dialog %d: a print result's setup has a paper and no orientation (portrait or landscape)", d.ID))
	case r.Print.Setup.Orientation > platform.OrientationLandscape:
		panic(fmt.Sprintf("headless: dialog %d: invalid orientation %d", d.ID, r.Print.Setup.Orientation))
	}
}

// RenderPrintPage calls the Render of the print dialog id's job for page
// at dpi, as a rasterizing backend does: into an opaque white image of
// the whole page. It panics if id is not a print dialog or page is not
// one of the job's. Call it off the UI thread, or from a test goroutine
// while the app is not running a frame, as the job's contract says.
func (b *Backend) RenderPrintPage(id, page int, dpi float64) (*image.RGBA, error) {
	b.mu.Lock()
	if id < 1 || id > len(b.desktop.dialogs) || b.desktop.dialogs[id-1].Kind != DialogPrint {
		b.mu.Unlock()
		panic(fmt.Sprintf("headless: RenderPrintPage(%d): not a print dialog (see Dialogs)", id))
	}
	job := b.desktop.dialogs[id-1].Print
	b.mu.Unlock()
	if page < 0 || page >= job.Pages {
		panic(fmt.Sprintf("headless: RenderPrintPage(%d, %d): the job has pages 0 to %d", id, page, job.Pages-1))
	}
	img := platform.NewPrintBand(image.Rectangle{Max: platform.PagePixels(job.PageSize, dpi)})
	if err := job.Render(page, dpi, img); err != nil {
		return nil, err
	}
	return img, nil
}
