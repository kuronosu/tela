package platform

import (
	"errors"
	"image"
	"math"
	"testing"
)

func validJob() PrintJob {
	return PrintJob{
		PDF:      []byte("%PDF-1.7\n%%EOF\n"),
		Pages:    2,
		PageSize: PrintSize{W: 595.28, H: 841.89},
		Render:   func(int, float64, *image.RGBA) error { return nil },
	}
}

func TestCheckPrintJob(t *testing.T) {
	CheckPrintJob(validJob(), true)
	j := validJob()
	j.Setup = PageSetup{Paper: PrintSize{W: 612, H: 792}, Orientation: OrientationLandscape}
	CheckPrintJob(j, true)

	for _, c := range []struct {
		contains string
		edit     func(*PrintJob)
		noDone   bool
	}{
		{"nil callback", func(*PrintJob) {}, true},
		{"PDF is empty", func(j *PrintJob) { j.PDF = nil }, false},
		{"not a PDF", func(j *PrintJob) { j.PDF = []byte("<svg/>") }, false},
		{"Render is nil", func(j *PrintJob) { j.Render = nil }, false},
		{"Pages is 0", func(j *PrintJob) { j.Pages = 0 }, false},
		{"PageSize", func(j *PrintJob) { j.PageSize.W = math.NaN() }, false},
		{"PageSize", func(j *PrintJob) { j.PageSize.H = MaxPrintPoints + 1 }, false},
		{"Setup.Paper", func(j *PrintJob) { j.Setup.Paper = PrintSize{W: 100} }, false},
		{"Setup.Orientation", func(j *PrintJob) { j.Setup.Orientation = 3 }, false},
	} {
		j := validJob()
		c.edit(&j)
		expectPanic(t, c.contains, func() { CheckPrintJob(j, !c.noDone) })
	}
}

func TestUnsupportedPrint(t *testing.T) {
	var d Desktop = UnsupportedDesktop{}
	if err := d.Print(validJob(), func(PrintResult, error) {}); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("Print = %v, want ErrUnsupported", err)
	}
	expectPanic(t, "Pages", func() {
		j := validJob()
		j.Pages = -1
		d.Print(j, func(PrintResult, error) {})
	})
}

func TestPagePixelsAndOrientation(t *testing.T) {
	if got := PagePixels(PrintSize{W: 595.28, H: 841.89}, 300); got != image.Pt(2480, 3508) {
		t.Errorf("A4 at 300 dpi = %v, want 2480x3508", got)
	}
	if got := PagePixels(PrintSize{W: 0.1, H: 72}, 72); got != image.Pt(1, 72) {
		t.Errorf("a thin page = %v, want at least one pixel", got)
	}
	j := validJob()
	if o := j.InitialOrientation(); o != OrientationPortrait {
		t.Errorf("tall pages start %v", o)
	}
	j.PageSize = PrintSize{W: 842, H: 595}
	if o := j.InitialOrientation(); o != OrientationLandscape {
		t.Errorf("wide pages start %v", o)
	}
	j.Setup.Orientation = OrientationPortrait
	if o := j.InitialOrientation(); o != OrientationPortrait {
		t.Errorf("a set orientation is not kept: %v", o)
	}
	if p := PortraitPaper(PrintSize{W: 842, H: 595}); p != (PrintSize{W: 595, H: 842}) {
		t.Errorf("PortraitPaper = %v", p)
	}
	band := NewPrintBand(image.Rect(0, 10, 4, 12))
	for _, v := range band.Pix {
		if v != 0xff {
			t.Fatal("a new band is not opaque white")
		}
	}
}
