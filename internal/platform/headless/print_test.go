package headless

import (
	"errors"
	"image"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

func printJob() platform.PrintJob {
	return platform.PrintJob{
		Title:    "Notes",
		PDF:      []byte("%PDF-1.7\n%%EOF\n"),
		Pages:    2,
		PageSize: platform.PrintSize{W: 72, H: 72},
		Render: func(page int, dpi float64, dst *image.RGBA) error {
			if page == 1 {
				return errors.New("no second page")
			}
			dst.Pix[0], dst.Pix[1], dst.Pix[2] = 1, 2, 3
			return nil
		},
	}
}

func TestPrintDialog(t *testing.T) {
	b := New(Options{})
	w := newWindow(t, b, platform.WindowOptions{})
	d := b.Desktop()
	var got []platform.PrintResult
	var errs []error
	job := printJob()
	job.Parent = w
	if err := d.Print(job, func(r platform.PrintResult, err error) { got, errs = append(got, r), append(errs, err) }); err != nil {
		t.Fatal(err)
	}
	open := b.OpenDialogs()
	if len(open) != 1 || open[0].Kind != DialogPrint || open[0].Print.Parent != w || open[0].Print.Title != "Notes" || open[0].Print.Pages != 2 {
		t.Fatalf("open dialogs %+v", open)
	}
	job.PDF[0] = 'X' // the record holds a copy
	if open[0].Print.PDF[0] != '%' {
		t.Error("the recorded job shares the app's PDF")
	}
	img, err := b.RenderPrintPage(open[0].ID, 0, 144)
	if err != nil || img.Rect != image.Rect(0, 0, 144, 144) || img.Pix[0] != 1 || img.Pix[4] != 0xff {
		t.Errorf("RenderPrintPage = %v, %v", img.Rect, err)
	}
	if _, err := b.RenderPrintPage(open[0].ID, 1, 72); err == nil {
		t.Error("RenderPrintPage of a failing page succeeded")
	}
	expectPanic(t, "pages 0 to 1", func() { b.RenderPrintPage(open[0].ID, 2, 72) })
	expectPanic(t, "no setup", func() {
		b.AnswerDialog(open[0].ID, DialogResponse{Print: platform.PrintResult{Setup: platform.PageSetup{Orientation: platform.OrientationPortrait}}})
	})
	expectPanic(t, "set Print", func() { b.AnswerDialog(open[0].ID, DialogResponse{Paths: []string{"/x"}}) })

	setup := platform.PageSetup{Paper: platform.PrintSize{W: 612, H: 792}, Orientation: platform.OrientationLandscape}
	b.AnswerDialog(open[0].ID, DialogResponse{Print: platform.PrintResult{Printed: true, Setup: setup}})
	if len(got) != 0 {
		t.Fatal("done ran inside AnswerDialog")
	}
	b.Drain(&recorder{})
	if len(got) != 1 || !got[0].Printed || got[0].Setup != setup || errs[0] != nil {
		t.Errorf("answers %+v, %v", got, errs)
	}

	// Answered by the responder: a cancel; then unsupported.
	b.SetDialogResponder(func(dl Dialog) DialogResponse { return DialogResponse{} })
	if err := d.Print(printJob(), func(r platform.PrintResult, err error) { got, errs = append(got, r), append(errs, err) }); err != nil {
		t.Fatal(err)
	}
	b.Drain(&recorder{})
	if len(got) != 2 || got[1] != (platform.PrintResult{}) || errs[1] != nil {
		t.Errorf("canceled answer %+v, %v", got, errs)
	}
	b.SetUnsupported(ServicePrint)
	if err := d.Print(printJob(), func(platform.PrintResult, error) { t.Error("done called") }); !errors.Is(err, platform.ErrUnsupported) {
		t.Errorf("unsupported Print = %v", err)
	}
	expectPanic(t, "Render is nil", func() {
		j := printJob()
		j.Render = nil
		d.Print(j, func(platform.PrintResult, error) {})
	})
}
