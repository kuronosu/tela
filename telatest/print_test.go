package telatest_test

import (
	"bytes"
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/gfx/pdf/pdftest"
	"github.com/kuronosu/tela/telatest"
)

// letter is a short letter on two pages, with a toolbar that is not
// printed and a header in the theme's primary color.
func letter() tela.Node {
	para := func(s string) tela.Node { return P(Class("mb-3 text-sm leading-6"), Text(s)) }
	return Div(Class("p-2"),
		Div(Class("print:hidden mb-2"), Button(Class("px-3 py-1 rounded bg-muted"), Text("Print"))),
		Div(Class("bg-primary text-primary-foreground rounded-md px-4 py-3 mb-4"),
			H1(Class("text-xl font-bold"), Text("Acme Supplies")),
			P(Class("text-xs opacity-80"), Text("12 Market Street, Springfield"))),
		para("Dear customer,"),
		para(strings.Repeat("Thank you for your order. The goods ship within two working days of payment. ", 3)),
		para(strings.Repeat("Returns are accepted within thirty days, unused and in their packaging. ", 3)),
		Div(Class("break-before-page"),
			H1(Class("text-lg font-semibold mb-2"), Text("Terms")),
			para(strings.Repeat("Prices include taxes. Payment is due on receipt of this letter. ", 3)),
			P(Class("text-sm mt-6 text-muted-foreground"), Text("Kind regards, the Acme team"))),
	)
}

var letterPaper = tela.PDFOptions{Width: 480, Height: 640, Margin: tela.PDFMargin{Top: 32, Right: 32, Bottom: 32, Left: 32}, Title: "Letter"}

// letterApp mounts the letter with a violet theme, dark.
func letterApp(t *testing.T) *telatest.App {
	th := tela.DefaultTheme()
	th.Colors["primary"] = tela.SchemeColor{Light: tela.Hex("#7c3aed"), Dark: tela.Hex("#4c1d95")}
	th.Colors["primary-foreground"] = tela.SchemeColor{Light: tela.Hex("#ffffff"), Dark: tela.Hex("#ede9fe")}
	return telatest.Mount(t, letter(), telatest.Size(480, 400), telatest.Theme(th),
		telatest.RootClass("bg-background text-foreground"), telatest.ColorScheme(tela.Dark))
}

func TestAppPages(t *testing.T) {
	app := letterApp(t)
	app.ExpectRole("button", "Print") // on screen, not on paper
	pages := app.Pages(letterPaper)
	if len(pages) != 2 {
		t.Fatalf("%d pages, want 2", len(pages))
	}
	for _, p := range pages {
		if b := p.Rect; b.Dx() != 480 || b.Dy() != 640 {
			t.Fatalf("a page is %v, want 480x640", b)
		}
	}
	// The app's theme, in the light scheme though the app is dark; the
	// margins are the canvas, the root's background.
	if c := pages[0].RGBAAt(60, 50); c != (color.RGBA{0x7c, 0x3a, 0xed, 0xff}) {
		t.Errorf("the header is %v, want the theme's light primary", c)
	}
	if c := pages[0].RGBAAt(5, 5); c != (color.RGBA{255, 255, 255, 255}) {
		t.Errorf("the margin is %v, want the light background", c)
	}
	app.GoldenPages("print_letter", letterPaper)

	dark := letterPaper
	dark.ColorScheme = tela.Dark
	pages = app.Pages(dark)
	if c := pages[0].RGBAAt(60, 50); c != (color.RGBA{0x4c, 0x1d, 0x95, 0xff}) {
		t.Errorf("dark: the header is %v, want the theme's dark primary", c)
	}
	if c := pages[0].RGBAAt(5, 5); c.R > 40 {
		t.Errorf("dark: the margin is %v, want the dark background", c)
	}
}

func TestAppPDF(t *testing.T) {
	app := letterApp(t)
	doc := app.PDF(letterPaper)
	if !bytes.HasPrefix(doc, []byte("%PDF-")) {
		t.Fatal("not a PDF")
	}
	text := pdftest.Text(t, doc)
	if strings.Contains(text, "Print") {
		t.Errorf("the print:hidden toolbar is in the PDF: %q", text)
	}
	for _, s := range []string{"Acme Supplies", "Dear customer,", "Terms", "Kind regards, the Acme team"} {
		if !strings.Contains(text, s) {
			t.Errorf("pdftotext: no %q in %q", s, text)
		}
	}
	if n := app.Document(letterPaper).Pages(); n != 2 {
		t.Errorf("Document has %d pages, want 2", n)
	}
}

func TestAppPagesNumbered(t *testing.T) {
	app := letterApp(t)
	paper := letterPaper
	paper.Header = func(page, pages int) tela.Node {
		return Div(Class("flex h-full items-center justify-between px-8 text-[10px] text-muted-foreground"),
			Span(Text("Acme Supplies")), Span(Text("Letter")))
	}
	paper.Footer = func(page, pages int) tela.Node {
		return Div(Class("flex h-full items-center justify-center text-[10px] text-muted-foreground"), Textf("Page %d of %d", page, pages))
	}
	app.GoldenPages("print_numbered", paper)
	text := pdftest.Text(t, app.PDF(paper))
	for _, s := range []string{"Page 1 of 2", "Page 2 of 2", "Acme Supplies"} {
		if !strings.Contains(text, s) {
			t.Errorf("pdftotext: no %q in %q", s, text)
		}
	}
}

// A snapshot of a dark window prints light, and dark, its margins too,
// when the app asks for it with ColorScheme (ADR-330).
func TestSnapshotColorScheme(t *testing.T) {
	var ref tela.ElementRef
	var scheme tela.ColorScheme
	telatest.MountFunc(t, func() tela.Node {
		ref, scheme = tela.UseElementRef(), tela.UseColorScheme()
		return Div(Class("p-4"), Div(Ref(ref), Class("bg-card h-20")))
	}, telatest.RootClass("bg-background text-foreground"), telatest.ColorScheme(tela.Dark))
	for _, c := range []struct {
		scheme tela.ColorScheme
		dark   bool
	}{{tela.System, false}, {scheme, true}} {
		doc, err := tela.Paginate(tela.Snapshot(ref), tela.PDFOptions{
			Width: 200, Height: 200, Margin: tela.PDFMargin{Top: 20, Left: 20, Right: 20, Bottom: 20},
			RootClass: "bg-background text-foreground", ColorScheme: c.scheme,
		})
		if err != nil {
			t.Fatal(err)
		}
		page := doc.RenderPage(0, 96)
		for _, at := range []image.Point{{5, 5}, {50, 50}, {50, 150}} { // margin, card, below it
			if got := page.RGBAAt(at.X, at.Y); (got.R < 60) != c.dark {
				t.Errorf("ColorScheme %v: %v at %v, want dark %v", c.scheme, got, at, c.dark)
			}
		}
	}
}
