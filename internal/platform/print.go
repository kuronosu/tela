package platform

import (
	"bytes"
	"fmt"
	"image"
	"math"
)

// Printing (platform contract v19, ADR-327): Desktop.Print shows the OS's
// print dialog and prints a document the layers above prepared, as a PDF
// (Linux and macOS hand it to the OS) and as pages rasterized on demand
// (Win32 sends pixels through GDI). See "Printing" in the package
// documentation.

// MaxPrintPoints bounds a side of a page or a paper, in points: 14,400
// (200 inches), the largest page a PDF may declare.
const MaxPrintPoints = 14400

// MaxPrintPages bounds the pages of a print job.
const MaxPrintPages = 1 << 20

// PrintSize is a size in points (1/72 inch).
type PrintSize struct{ W, H float64 }

func (s PrintSize) String() string { return fmt.Sprintf("%gx%gpt", s.W, s.H) }

// Empty reports whether s has no area (the zero value: not given).
func (s PrintSize) Empty() bool { return !(s.W > 0 && s.H > 0) }

// PagePixels returns the size in device pixels of a page of size points
// rasterized at dpi dots per inch: each side size × dpi / 72, rounded
// half away from zero, at least 1.
func PagePixels(size PrintSize, dpi float64) image.Point {
	side := func(pt float64) int {
		return max(1, int(math.Round(pt*dpi/72)))
	}
	return image.Pt(side(size.W), side(size.H))
}

// NewPrintBand returns the image a Render call draws into: r (a band of
// a page in device pixels, see [PrintJob].Render), opaque white.
func NewPrintBand(r image.Rectangle) *image.RGBA {
	img := image.NewRGBA(r)
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	return img
}

// PageOrientation is how the page lies on the paper.
type PageOrientation uint8

const (
	// OrientationAuto, in a job's Setup, lets the backend choose:
	// landscape when the job's pages are wider than tall, else portrait.
	// A result never has it.
	OrientationAuto PageOrientation = iota
	OrientationPortrait
	OrientationLandscape
)

var orientationNames = [...]string{"auto", "portrait", "landscape"}

func (o PageOrientation) String() string {
	if int(o) < len(orientationNames) {
		return orientationNames[o]
	}
	return fmt.Sprintf("PageOrientation(%d)", uint8(o))
}

// PageSetup is the paper and its orientation: the initial choice of a
// print dialog (PrintJob.Setup) and what the user chose (PrintResult).
type PageSetup struct {
	// Paper is the sheet's size in points as the paper is named, portrait
	// (210 × 297 mm, 595.28 × 841.89 pt, for A4, whatever the
	// orientation); Orientation turns it. Zero in a job: the OS's default
	// paper (the printer's, or the locale's: A4 or Letter). Zero in a
	// result: the OS did not tell.
	Paper PrintSize
	// Orientation turns the paper: the printed page is Paper with W and H
	// swapped when OrientationLandscape.
	Orientation PageOrientation
}

// PrintJob is a document to print ([Desktop.Print]). Every field but
// Parent, Title and Setup is required ([CheckPrintJob]): a backend uses
// the PDF or Render, and the layers above give both, so a job prints on
// every OS.
type PrintJob struct {
	// Parent is the window the dialog is modal to (nil: none; Win32 then
	// owns the dialog by a hidden window of its own, and Cocoa runs its
	// panel app-modal instead of as a sheet).
	Parent Window
	// Title names the job in the print queue, and is the dialog's title
	// where the OS shows one ("": the OS's default name).
	Title string
	// PDF is the document: a PDF file (starting "%PDF-") with Pages
	// pages of PageSize. The Linux portal and Cocoa print it. It is not
	// modified, and kept only until done runs.
	PDF []byte
	// Pages is the number of pages, from 1 to MaxPrintPages.
	Pages int
	// PageSize is the size of every page, in points (the PDF's MediaBox).
	PageSize PrintSize
	// Render draws page (0-based) at dpi dots per inch into dst, for the
	// backends that rasterize (Win32). The whole page covers
	// image.Rectangle{Max: PagePixels(PageSize, dpi)} and dst.Rect is a
	// band of it (often the whole page): the page's pixel (x, y) is dst's
	// (x, y). dst is opaque white when Render is called; what it leaves is
	// premultiplied color over white paper (pixels it makes transparent
	// print white). Render is called off the UI thread, never twice at
	// once, in print order, with the same page again for its other bands
	// and copies; it must not touch state of the UI thread without its own
	// synchronization. An error ends the job, which done reports. Under
	// tela dev the call crosses the remote connection.
	Render func(page int, dpi float64, dst *image.RGBA) error
	// Setup is the initial paper and orientation of the dialog.
	Setup PageSetup
}

// PrintResult is the outcome of a print dialog.
type PrintResult struct {
	// Printed is set when the user chose to print and the job reached the
	// OS (spooled; the printer itself may still fail later, which is not
	// reported). False with a nil error: the user canceled.
	Printed bool
	// Setup is the paper and orientation the user chose, where the OS
	// tells (the portal's page setup, the Win32 printer's DEVMODE and
	// device, NSPrintInfo); zero otherwise, and when canceled.
	Setup PageSetup
}

// CheckPrintJob panics with an actionable message if a Print call has a
// nil callback or an invalid job: no PDF (or one that does not start with
// "%PDF-"), no Render, Pages outside 1..MaxPrintPages, a PageSize or a
// Setup.Paper that is not finite and positive up to MaxPrintPoints (a
// zero Paper is the default), or an invalid Setup.Orientation.
func CheckPrintJob(job PrintJob, done bool) {
	checkDone("Print", done)
	switch {
	case len(job.PDF) == 0:
		panic("platform: Print: PrintJob.PDF is empty; give the document as a PDF (the Linux portal and macOS print it)")
	case !bytes.HasPrefix(job.PDF, []byte("%PDF-")):
		panic("platform: Print: PrintJob.PDF is not a PDF file (it does not start with \"%PDF-\")")
	case job.Render == nil:
		panic("platform: Print: PrintJob.Render is nil; give the function that rasterizes a page (Windows prints pixels)")
	case job.Pages < 1 || job.Pages > MaxPrintPages:
		panicf("platform: Print: PrintJob.Pages is %d; a job has 1 to %d pages", job.Pages, MaxPrintPages)
	case !validPrintSize(job.PageSize):
		panicf("platform: Print: PrintJob.PageSize is %v; each side must be finite, above 0 and at most %d points", job.PageSize, MaxPrintPoints)
	case job.Setup.Paper != PrintSize{} && !validPrintSize(job.Setup.Paper):
		panicf("platform: Print: PrintJob.Setup.Paper is %v; give a size in points (each side above 0, at most %d) or zero for the default paper", job.Setup.Paper, MaxPrintPoints)
	case job.Setup.Orientation > OrientationLandscape:
		panicf("platform: Print: invalid Setup.Orientation %d; use one of the platform.Orientation… values", job.Setup.Orientation)
	}
}

func validPrintSize(s PrintSize) bool {
	ok := func(v float64) bool { return v > 0 && v <= MaxPrintPoints } // false for NaN
	return ok(s.W) && ok(s.H)
}

// InitialOrientation returns the orientation a dialog starts with: the
// job's Setup.Orientation, or for OrientationAuto landscape when the
// pages are wider than tall.
func (job PrintJob) InitialOrientation() PageOrientation {
	if job.Setup.Orientation != OrientationAuto {
		return job.Setup.Orientation
	}
	if job.PageSize.W > job.PageSize.H {
		return OrientationLandscape
	}
	return OrientationPortrait
}

// PortraitPaper returns s with its sides ordered portrait (W ≤ H), for
// backends that read the paper of a page as it lies (Win32's device,
// NSPrintInfo.paperSize).
func PortraitPaper(s PrintSize) PrintSize {
	if s.W > s.H {
		s.W, s.H = s.H, s.W
	}
	return s
}

// PointsPerPx is the number of points in a logical pixel (96 per inch).
const PointsPerPx = 72.0 / 96

// PointsPerMM is the number of points in a millimeter.
const PointsPerMM = 72 / 25.4
