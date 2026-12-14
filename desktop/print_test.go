package desktop_test

import (
	"bytes"
	"errors"
	"fmt"
	"image/color"
	"strings"
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
)

// invoice is two pages: a red block, then a blue one.
func invoice() tela.Node {
	return Div(
		Div(Class("h-[400px] bg-[#ff0000]"), Text("Invoice")),
		Div(Class("h-[400px] bg-[#0000ff] break-before-page"), Text("Terms")),
	)
}

// printer is an app whose button prints the invoice and shows the
// outcome.
func printer(t *testing.T, opts ...desktop.DialogOption) *telatest.App {
	return telatest.MountFunc(t, func() tela.Node {
		status, setStatus := tela.UseState("idle")
		print := func() {
			doc, err := tela.Paginate(invoice(), tela.PDFOptions{Format: "A5", Title: "Invoice 42"})
			if err != nil {
				setStatus.Set(err.Error())
				return
			}
			err = desktop.Print(doc, func(r desktop.PrintResult, err error) {
				switch {
				case err != nil:
					setStatus.Set("error " + err.Error())
				case !r.Printed:
					setStatus.Set("canceled")
				default:
					setStatus.Set(fmt.Sprintf("printed %.0fx%.0f landscape=%v", r.Paper.Width, r.Paper.Height, r.Landscape))
				}
			}, opts...)
			if err != nil {
				setStatus.Set("not shown: " + err.Error())
			}
		}
		return Div(Button(OnClick(print), Text("Print")), P(Text(status)))
	})
}

func TestPrint(t *testing.T) {
	app := printer(t)
	app.Click(telatest.ByRole("button", "Print"))
	ds := app.PrintDialogs()
	if len(ds) != 1 {
		t.Fatalf("%d print dialogs, want 1", len(ds))
	}
	d := ds[0]
	a5 := tela.Size{Width: 148 * 96 / 25.4, Height: 210 * 96 / 25.4}
	if d.Title != "Invoice 42" || d.Pages != 2 || !near(d.PageSize, a5) || !near(d.Paper, a5) || d.Landscape {
		t.Errorf("dialog %+v, want the job Invoice 42 of 2 A5 portrait pages", strings.Replace(fmt.Sprintf("%+v", d), string(d.PDF), "…", 1))
	}
	if !bytes.HasPrefix(d.PDF, []byte("%PDF-")) {
		t.Error("the job has no PDF")
	}
	// The pages as Windows prints them: page 1 red, page 2 blue.
	for i, want := range []color.RGBA{{255, 0, 0, 255}, {0, 0, 255, 255}} {
		img := app.PrintDialogPage(i, 192)
		if b := img.Rect; b.Dx() != 1119 || b.Dy() != 1587 {
			t.Errorf("page %d at 192 dpi is %v, want 1119x1587", i, b)
		}
		if c := img.RGBAAt(100, 400); c != want {
			t.Errorf("page %d is %v at (100, 400), want %v", i, c, want)
		}
	}
	app.AnswerPrintDialog(desktop.PrintResult{Printed: true})
	app.ExpectText("printed 559x794 landscape=false")
	if len(app.PrintDialogs()) != 0 {
		t.Error("the dialog is still open")
	}

	// The user chooses another paper and turns it.
	app.Click(telatest.ByRole("button", "Print"))
	app.AnswerPrintDialog(desktop.PrintResult{Printed: true, Paper: tela.Size{Width: 816, Height: 1056}, Landscape: true})
	app.ExpectText("printed 816x1056 landscape=true")

	app.Click(telatest.ByRole("button", "Print"))
	app.AnswerPrintDialog(desktop.PrintResult{})
	app.ExpectText("canceled")
}

func near(a, b tela.Size) bool {
	d := func(x, y float32) bool { return x-y < 0.01 && y-x < 0.01 }
	return d(a.Width, b.Width) && d(a.Height, b.Height)
}

func TestPrintTitleOption(t *testing.T) {
	app := printer(t, desktop.Title("Print the invoice"))
	app.Click(telatest.ByRole("button", "Print"))
	if ds := app.PrintDialogs(); len(ds) != 1 || ds[0].Title != "Print the invoice" {
		t.Fatalf("dialogs %d, want one titled by desktop.Title", len(ds))
	}
	app.AnswerPrintDialog(desktop.PrintResult{})
}

func TestPrintUnsupported(t *testing.T) {
	app := printer(t)
	app.Unsupported(telatest.Printing)
	app.Click(telatest.ByRole("button", "Print"))
	app.ExpectText("not shown: desktop: Print: desktop: unsupported operation")
	if len(app.PrintDialogs()) != 0 {
		t.Error("a dialog opened")
	}
	doc, err := tela.Paginate(invoice(), tela.PDFOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := desktop.Print(doc, func(desktop.PrintResult, error) {}); err == nil || !strings.Contains(err.Error(), "running app") && !errors.Is(err, desktop.ErrUnsupported) {
		t.Errorf("Print outside the app's handlers: %v", err)
	}
}
