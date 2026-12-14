package remote

import (
	"errors"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/headless"
)

// printTestJob is a job whose Render paints each pixel with its page
// coordinates (R, G: x and y modulo 256, B: the page), so that a band in
// the wrong place shows.
func printTestJob() platform.PrintJob {
	return platform.PrintJob{
		Title:    "Report",
		PDF:      []byte("%PDF-1.7\n%%EOF\n"),
		Pages:    3,
		PageSize: platform.PrintSize{W: 72, H: 144}, // 1 × 2 inches
		Setup:    platform.PageSetup{Orientation: platform.OrientationPortrait},
		Render: func(page int, dpi float64, dst *image.RGBA) error {
			if page == 2 {
				return errors.New("page 3 is broken")
			}
			r := dst.Rect
			for y := r.Min.Y; y < r.Max.Y; y++ {
				for x := r.Min.X; x < r.Max.X; x++ {
					o := dst.PixOffset(x, y)
					dst.Pix[o], dst.Pix[o+1], dst.Pix[o+2], dst.Pix[o+3] = uint8(x), uint8(y), uint8(page), 0xff
				}
			}
			return nil
		},
	}
}

func TestPrintForwarded(t *testing.T) {
	old := maxPrintChunk
	maxPrintChunk = 4 * 100 * 7 // slices of 7 rows of a 100-pixel band
	t.Cleanup(func() { maxPrintChunk = old })

	p := newPair(t, HostOptions{}, headless.Options{})
	a := p.dial("a").start()
	w := a.newWindow(platform.WindowOptions{Title: "doc"})
	a.configured()
	hw := p.hostWindow("doc")
	d := a.b.Desktop()

	type answer struct {
		r   platform.PrintResult
		err error
	}
	got := make(chan answer, 1)
	a.ui(func() {
		job := printTestJob()
		job.Parent = w
		if err := d.Print(job, func(r platform.PrintResult, err error) { got <- answer{r, err} }); err != nil {
			t.Errorf("Print: %v", err)
		}
	})
	var dlg headless.Dialog
	waitFor(t, "the host's print dialog", func() bool {
		for _, x := range p.hb.OpenDialogs() {
			if x.Kind == headless.DialogPrint {
				dlg = x
				return true
			}
		}
		return false
	})
	job := dlg.Print
	if job.Parent != hw || job.Title != "Report" || string(job.PDF) != "%PDF-1.7\n%%EOF\n" || job.Pages != 3 ||
		job.PageSize != (platform.PrintSize{W: 72, H: 144}) || job.Setup.Orientation != platform.OrientationPortrait {
		t.Errorf("the host's job %+v", job)
	}

	// The host's Render asks the child, in slices of rows.
	img, err := p.hb.RenderPrintPage(dlg.ID, 1, 100) // 100 × 200 pixels
	if err != nil {
		t.Fatalf("RenderPrintPage: %v", err)
	}
	if img.Rect != image.Rect(0, 0, 100, 200) {
		t.Fatalf("page of %v", img.Rect)
	}
	for _, pt := range []image.Point{{0, 0}, {99, 6}, {3, 7}, {50, 199}} {
		o := img.PixOffset(pt.X, pt.Y)
		if c := img.Pix[o : o+4]; c[0] != uint8(pt.X) || c[1] != uint8(pt.Y) || c[2] != 1 || c[3] != 0xff {
			t.Errorf("pixel %v = %v, want (%d, %d, 1, 255)", pt, c, uint8(pt.X), uint8(pt.Y))
		}
	}
	// A band of a page.
	band := platform.NewPrintBand(image.Rect(0, 150, 100, 160))
	if err := job.Render(0, 100, band); err != nil {
		t.Fatalf("Render of a band: %v", err)
	}
	if o := band.PixOffset(10, 155); band.Pix[o] != 10 || band.Pix[o+1] != 155 || band.Pix[o+2] != 0 {
		t.Errorf("band pixel (10, 155) = %v", band.Pix[o:o+4])
	}
	// The app's error, and a band the child refuses (outside the page).
	if _, err := p.hb.RenderPrintPage(dlg.ID, 2, 100); err == nil || !strings.Contains(err.Error(), "page 3 is broken") {
		t.Errorf("Render of a failing page = %v, want the app's error", err)
	}
	if err := job.Render(0, 100, platform.NewPrintBand(image.Rect(0, 190, 100, 210))); err == nil {
		t.Error("Render of a band outside the page succeeded")
	}

	setup := platform.PageSetup{Paper: platform.PrintSize{W: 612, H: 792}, Orientation: platform.OrientationLandscape}
	p.hb.AnswerDialog(dlg.ID, headless.DialogResponse{Print: platform.PrintResult{Printed: true, Setup: setup}})
	select {
	case r := <-got:
		if r.err != nil || !r.r.Printed || r.r.Setup != setup {
			t.Errorf("Print answered %+v, %v; want printed with %+v", r.r, r.err, setup)
		}
	case <-time.After(waitTimeout):
		t.Fatal("the print answer never came")
	}
	// The job is gone with its dialog.
	if err := job.Render(0, 100, platform.NewPrintBand(image.Rect(0, 0, 10, 10))); err == nil {
		t.Error("Render after the dialog ended succeeded")
	}

	// A cancel, and an unsupported service.
	a.ui(func() {
		if err := d.Print(printTestJob(), func(r platform.PrintResult, err error) { got <- answer{r, err} }); err != nil {
			t.Errorf("Print: %v", err)
		}
	})
	waitFor(t, "the second print dialog", func() bool { return len(p.hb.OpenDialogs()) == 1 })
	p.hb.AnswerDialog(p.hb.OpenDialogs()[0].ID, headless.DialogResponse{})
	select {
	case r := <-got:
		if r.err != nil || r.r != (platform.PrintResult{}) {
			t.Errorf("canceled Print answered %+v, %v", r.r, r.err)
		}
	case <-time.After(waitTimeout):
		t.Fatal("the cancel never came")
	}
	p.hb.SetUnsupported(headless.ServicePrint)
	a.ui(func() {
		err := d.Print(printTestJob(), func(platform.PrintResult, error) { t.Error("done called after an error") })
		if !errors.Is(err, platform.ErrUnsupported) {
			t.Errorf("Print error %v, want ErrUnsupported", err)
		}
	})
}

func TestPrintEncoding(t *testing.T) {
	job := printTestJob()
	job.Setup = platform.PageSetup{Paper: platform.PrintSize{W: 595.28, H: 841.89}, Orientation: platform.OrientationLandscape}
	e := &enc{}
	e.printJob(job, 7)
	r := platform.PrintResult{Printed: true, Setup: job.Setup}
	e.printResult(r)
	d := &dec{b: e.b}
	got, parent := d.printJob()
	gr := d.printResult()
	if err := d.end(); err != nil {
		t.Fatal(err)
	}
	if parent != 7 || got.Title != job.Title || string(got.PDF) != string(job.PDF) || got.Pages != 3 ||
		got.PageSize != job.PageSize || got.Setup != job.Setup || gr != r {
		t.Errorf("decoded %+v (parent %d), %+v", got, parent, gr)
	}
	bad := &enc{}
	bad.pageSetup(platform.PageSetup{Orientation: 9})
	bd := &dec{b: bad.b}
	bd.pageSetup()
	if bd.end() == nil {
		t.Error("an invalid orientation decoded without an error")
	}
}
