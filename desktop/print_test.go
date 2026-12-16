package desktop_test

import (
	"bytes"
	"errors"
	"fmt"
	"image/color"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/gfx/pdf/pdftest"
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
	// The dialog cannot be shown: done says so, after the PDF is written.
	app := printer(t)
	app.Unsupported(telatest.Printing)
	app.Click(telatest.ByRole("button", "Print"))
	app.ExpectText("error desktop: Print: desktop: unsupported operation")
	if len(app.PrintDialogs()) != 0 {
		t.Error("a dialog opened")
	}
	var got error
	doc, err := tela.Paginate(invoice(), tela.PDFOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := desktop.Print(doc, func(_ desktop.PrintResult, err error) { got = err }); err != nil {
		t.Fatalf("Print on the UI thread of a running app: %v", err)
	}
	app.PrintDialogs() // settles: the PDF is written, done runs
	if !errors.Is(got, desktop.ErrUnsupported) {
		t.Errorf("done got %v, want ErrUnsupported", got)
	}
}

func TestPrintWriteFails(t *testing.T) {
	// A writer that fails or panics off the UI thread: done gets the error,
	// and no dialog opens.
	for name, write := range map[string]func(*tela.Document, io.Writer) error{
		"error": func(*tela.Document, io.Writer) error { return errors.New("disk on fire") },
		"panic": func(*tela.Document, io.Writer) error { panic("disk on fire") },
	} {
		t.Run(name, func(t *testing.T) {
			defer desktop.SetWritePDF(write)()
			app := printer(t)
			app.Click(telatest.ByRole("button", "Print"))
			app.ExpectText("disk on fire")
			if len(app.PrintDialogs()) != 0 {
				t.Error("a dialog opened")
			}
		})
	}
}

func TestPrintMisuse(t *testing.T) {
	// The mistakes panic at the call, with what to do, not later from the
	// event loop.
	done := func(desktop.PrintResult, error) {}
	for name, tc := range map[string]struct {
		print func()
		want  string
	}{
		"no function": {func() { desktop.Print(new(tela.Document), nil) }, "pass the function"},
		"nil":         {func() { desktop.Print(nil, done) }, "pass a document made by tela.Paginate"},
		"zero":        {func() { desktop.Print(new(tela.Document), done) }, "the document has no pages; pass a document made by tela.Paginate"},
	} {
		t.Run(name, func(t *testing.T) {
			telatest.MountFunc(t, func() tela.Node { return Text("app") })
			defer func() {
				if got := fmt.Sprint(recover()); !strings.Contains(got, tc.want) {
					t.Errorf("panic %q, want one with %q", got, tc.want)
				}
			}()
			tc.print()
		})
	}
	doc, err := tela.Paginate(Div(), tela.PDFOptions{})
	if err != nil || doc.Pages() != 1 {
		t.Errorf("an empty document has %d pages (%v), want 1: it prints", doc.Pages(), err)
	}
}

func TestPrintNoApp(t *testing.T) {
	doc, err := tela.Paginate(invoice(), tela.PDFOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := desktop.Print(doc, func(desktop.PrintResult, error) { t.Error("done ran without an app") }); err == nil || !strings.Contains(err.Error(), "running app") {
		t.Errorf("Print without an app: %v", err)
	}
}

func TestPrintOffTheUIThread(t *testing.T) {
	// The PDF is written on a goroutine of its own: the app runs frames
	// meanwhile. The writer waits for the effect of the frame that shows
	// "preparing", which could never run if Print wrote on the UI thread.
	shown := make(chan struct{})
	var once sync.Once
	restore := desktop.SetWritePDF(func(doc *tela.Document, w io.Writer) error {
		select {
		case <-shown:
		case <-time.After(20 * time.Second):
			return errors.New("no frame ran while the PDF was written")
		}
		return doc.WritePDF(w)
	})
	defer restore()
	app := telatest.MountFunc(t, func() tela.Node {
		status, setStatus := tela.UseState("idle")
		count, setCount := tela.UseState(0)
		content := tela.UseElementRef()
		tela.UseEffect(func() func() {
			if status == "preparing" {
				once.Do(func() { close(shown) })
			}
			return nil
		}, status)
		print := func() {
			doc, err := tela.Paginate(tela.Snapshot(content), tela.PDFOptions{Format: "A5", Title: "Count"})
			if err != nil {
				setStatus.Set(err.Error())
				return
			}
			setStatus.Set("preparing")
			if err := desktop.Print(doc, func(r desktop.PrintResult, err error) {
				setStatus.Set(fmt.Sprintf("printed=%v err=%v", r.Printed, err))
			}); err != nil {
				setStatus.Set(err.Error())
			}
		}
		return Div(Button(OnClick(func() { setCount.Set(count + 1) }), Text("Add")),
			Button(OnClick(print), Text("Print")), P(Text(status)),
			Div(Ref(content), Textf("Count %d", count)))
	})
	app.Click(telatest.ByRole("button", "Add"))
	app.Click(telatest.ByRole("button", "Add"))
	app.Click(telatest.ByRole("button", "Print"))
	ds := app.PrintDialogs()
	if len(ds) != 1 {
		t.Fatalf("%d print dialogs, want 1", len(ds))
	}
	app.ExpectText("preparing")
	if text := pdftest.Text(t, ds[0].PDF); !strings.Contains(text, "Count 2") {
		t.Errorf("the job prints %q, want the window's count, 2", text)
	}
	app.AnswerPrintDialog(desktop.PrintResult{Printed: true})
	app.ExpectText("printed=true err=<nil>")
}
