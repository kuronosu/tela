package tela

import (
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"strings"

	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/pdf"
	"github.com/kuronosu/tela/internal/gfx/raster"
	"github.com/kuronosu/tela/internal/layout"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/text"
)

// Pages and PDF (ADR-328): a tree laid out on pages, as a browser prints
// a page. [Paginate] lays it out at the width of the paper less its
// margins, with the print: classes applying, and cuts it into pages
// between lines of text and between boxes, as the break-before-*,
// break-after-* and break-inside-* classes ask; [ExportPDF] writes the
// pages as a PDF document whose text is text and whose shapes are vectors.
// desktop.Print prints a [Document] with the OS's print dialog. [Snapshot]
// prints a window as it shows now.

// PDFOptions configures [Paginate] and [ExportPDF], with the names of
// Puppeteer's page.pdf: the paper, its orientation, the margins and the
// scale, the document's metadata, and how the tree looks. Sizes are in
// logical pixels, CSS's px: 96 per inch.
//
// The zero value prints US Letter in portrait without margins at a scale
// of 1, as Puppeteer and Playwright do, in the light color scheme with the
// running app's fonts, theme, class aliases and root class (when called
// on its UI thread), else the default fonts and theme.
type PDFOptions struct {
	// Format names the paper: "Letter" (the default), "Legal", "Tabloid",
	// "Ledger", or "A0" to "A6"; the case does not matter.
	Format string
	// Width and Height give the paper's size instead, in logical pixels
	// (A4 is 793.7 × 1122.5): both or neither.
	Width, Height float32
	// Landscape turns the paper: its sides swap.
	Landscape bool
	// Margin is the space between the paper's edges and the content, in
	// logical pixels; the zero value has none.
	Margin PDFMargin
	// Scale scales the content on the paper, from 0.1 to 2 (0 means 1):
	// the tree is laid out at the paper's width less the margins, divided
	// by it.
	Scale float32
	// Title, Author, Subject and Keywords are the document's metadata
	// (Title also names a print job).
	Title, Author, Subject, Keywords string
	// Fonts are fonts the text uses first, as [App].Fonts (then the
	// installed fonts). nil: the running app's fonts, else the default
	// ones.
	Fonts []Font
	// Theme is the theme of the classes; nil: the running app's, else
	// [DefaultTheme]. A [Preview] root's theme wins.
	Theme *Theme
	// ClassAliases are the class aliases, as [App].ClassAliases; nil: the
	// running app's.
	ClassAliases map[string]string
	// RootClass is the class of the root element, as [App].RootClass
	// ("bg-background text-foreground"); "": the running app's.
	RootClass string
	// ColorScheme is the color scheme of the classes: [System] (the
	// default) prints [Light], as browsers print; [Dark] prints dark, the
	// root's background on the whole paper; what [UseColorScheme] returns
	// prints in the window's. A [Preview] root's scheme wins.
	ColorScheme ColorScheme
	// Header and Footer draw what they return on every page, in its top
	// and bottom margins: page numbers, a title, a date (Puppeteer's
	// headerTemplate and footerTemplate, with their pageNumber and
	// totalPages). Each is called with the page's number, from 1, and
	// the number of pages; its node is laid out at the paper's width and
	// the margin's height (h-full fills the margin), with the document's
	// fonts, theme and print: classes, at a scale of 1 whatever Scale,
	// and clipped to the margin. The nodes of the pages are rendered in
	// turn by one tree, as a component renders again with new props: a
	// component in them keeps its state from page to page, and its
	// effects run when their dependencies change. nil, the default,
	// draws nothing, as Puppeteer and a browser's print without headers
	// and footers; one needs its margin.
	//
	//	Footer: func(page, pages int) tela.Node {
	//	    return Div(Class("flex h-full items-center justify-end px-12 text-xs text-muted-foreground"),
	//	        Textf("Page %d of %d", page, pages))
	//	},
	Header, Footer func(page, pages int) Node
}

// PDFMargin is the margin of each side of a page, in logical pixels.
type PDFMargin struct{ Top, Right, Bottom, Left float32 }

// paperFormat returns the paper of PDFOptions.Format name (lower case), in
// logical pixels, portrait: Puppeteer's PaperFormat (the ISO sizes from
// millimeters). A switch, not a map, so an app that never prints does not
// build the table at start.
func paperFormat(name string) (gfx.Size, bool) {
	switch name {
	case "letter":
		return gfx.Size{W: 8.5 * 96, H: 11 * 96}, true
	case "legal":
		return gfx.Size{W: 8.5 * 96, H: 14 * 96}, true
	case "tabloid":
		return gfx.Size{W: 11 * 96, H: 17 * 96}, true
	case "ledger":
		return gfx.Size{W: 17 * 96, H: 11 * 96}, true
	case "a0":
		return mm(841, 1189), true
	case "a1":
		return mm(594, 841), true
	case "a2":
		return mm(420, 594), true
	case "a3":
		return mm(297, 420), true
	case "a4":
		return mm(210, 297), true
	case "a5":
		return mm(148, 210), true
	case "a6":
		return mm(105, 148), true
	}
	return gfx.Size{}, false
}

func mm(w, h float32) gfx.Size { return gfx.Size{W: w * 96 / 25.4, H: h * 96 / 25.4} }

// paper returns the size of the paper of o, in logical pixels as it lies.
func (o PDFOptions) paper() (gfx.Size, error) {
	var s gfx.Size
	switch {
	case o.Width != 0 || o.Height != 0:
		if !(o.Width > 0 && o.Height > 0) || math.IsInf(float64(o.Width), 0) || math.IsInf(float64(o.Height), 0) {
			return s, fmt.Errorf("tela: PDFOptions: the paper is %gx%g px; give Width and Height both, positive and finite (or a Format)", o.Width, o.Height)
		}
		s = gfx.Size{W: o.Width, H: o.Height}
	default:
		name := strings.ToLower(o.Format)
		if name == "" {
			name = "letter"
		}
		var ok bool
		if s, ok = paperFormat(name); !ok {
			names := []string{"Letter", "Legal", "Tabloid", "Ledger", "A0", "A1", "A2", "A3", "A4", "A5", "A6"}
			return s, fmt.Errorf("tela: PDFOptions: unknown Format %q; use one of %s, or give Width and Height", o.Format, strings.Join(names, ", "))
		}
	}
	if o.Landscape {
		s.W, s.H = s.H, s.W
	}
	if pt := float32(platform.MaxPrintPoints / platform.PointsPerPx); s.W > pt || s.H > pt {
		return s, fmt.Errorf("tela: PDFOptions: the paper is %gx%g px; a PDF page is at most %g px (200 inches) a side", s.W, s.H, pt)
	}
	return s, nil
}

// Document is a tree laid out on pages ([Paginate]): write it as a PDF,
// draw its pages, or print it (desktop.Print). It is immutable, and its
// methods are safe from any goroutine.
type Document struct {
	pages []core.PrintPage
	paper gfx.Size
	meta  pdf.Options
}

// errNoDocument is the error of the methods of a nil Document.
var errNoDocument = errors.New("tela: a nil *Document; make one with tela.Paginate")

// Paginate lays root out on pages as PDFOptions say and returns them.
// root is a node or a component, as for [App].Root. The tree is built
// and laid out once, effects run and clean up, and the UseAsync runs in
// flight are waited for (up to 5 seconds), as in a snapshot (telatest.Render);
// transitions and animations show their first state. Call it on the UI
// thread of a running app (a handler or an effect) to print with the app's
// fonts and theme, or anywhere without an app.
//
// What is printed and where pages break:
//
//   - The print: classes apply (print:hidden leaves an element out); h-screen
//     is the height of a page's content area.
//   - Pages break between lines of text (never through one, leaving at
//     least two lines of a paragraph on each side when it can) and between
//     boxes; break-before-page and break-after-page force a break,
//     break-before-avoid, break-after-avoid and break-inside-avoid avoid
//     one. A box too tall for a page is cut at the page's end.
//   - The items of a flex row or a grid row break each on its own, as in a
//     browser: a column that ends on the page leaves its rest empty, one
//     that goes on breaks between its own lines and boxes, and the next
//     page shows what follows the row below the longest column's rest. An
//     item that cannot break and does not fit moves the row to the next
//     page.
//   - A box split across pages has its background and borders cut at the
//     break, and its part on a page fills the page below the break, as in
//     a browser (a card's background and sides run to the page's end); the
//     margins at a break are dropped. A box's bottom padding and border
//     stay with its last line or child: a box whose padding does not fit
//     the page, such as a table row, goes on whole to the next one.
//   - Fixed elements are on every page; sticky ones stay where they are in
//     the document. A scroll container prints what it shows, without
//     scrollbars: in one piece, with its sticky elements stuck, when it
//     scrolls vertically; one that overflows only sideways, such as a wide
//     table, breaks across pages like any box.
//   - The rows of a table-header-group (kit's Table header) repeat at the
//     top of every page the table goes on, and those of a
//     table-footer-group after its last row on the page: a table's first
//     ones, as in browsers. A table nested in another repeats its own
//     below the outer table's header and above its footer.
//   - [PDFOptions] Header and Footer number the pages in their margins.
func Paginate(root Component, opts PDFOptions) (doc *Document, err error) {
	if root == nil {
		return nil, errors.New("tela.Paginate(nil): give the component to print (tela.Snapshot is nil for a ref attached to no mounted element)")
	}
	paper, err := opts.paper()
	if err != nil {
		return nil, err
	}
	cfg, err := opts.config(root)
	if err != nil {
		return nil, err
	}
	m := opts.Margin
	pages, err := core.Paginate(core.NodeOf(root), core.PrintOptions{
		Config: cfg,
		Paper:  paper,
		Margin: layout.Insets{Top: m.Top, Right: m.Right, Bottom: m.Bottom, Left: m.Left},
		Zoom:   opts.Scale,
		Header: marginNode(opts.Header),
		Footer: marginNode(opts.Footer),
	})
	if err != nil {
		return nil, errors.New("tela: " + strings.TrimPrefix(err.Error(), "print: "))
	}
	return &Document{
		pages: pages,
		paper: paper,
		meta:  pdf.Options{Title: opts.Title, Author: opts.Author, Subject: opts.Subject, Keywords: opts.Keywords},
	}, nil
}

// marginNode converts PDFOptions.Header or Footer for core.
func marginNode(f func(page, pages int) Node) func(page, pages int) core.Node {
	if f == nil {
		return nil
	}
	return func(page, pages int) core.Node {
		n := f(page, pages)
		if n == nil {
			return nil
		}
		return core.NodeOf(n)
	}
}

// Snapshot returns the element ref is attached to (h.Ref), and everything
// under it, as the window shows it now: the root to give [Paginate] or
// [ExportPDF] to print the window's state. A component given to them is
// mounted anew, from its first state; a snapshot is what the components
// rendered, as a browser prints the page as it is.
//
// It is frozen: the elements with the props of their last build, the
// texts as they read now (a TextFn's too), a text field's value. No
// component runs again, so no hook, effect or handler does, and nothing
// of the window changes: no build, no layout, no state. What the window
// shows beyond the props prints as Chromium prints the live page: a
// scroll container at its scroll offset (what it shows), the text styles
// the element's ancestors pass down (their classes evaluated on paper,
// print: included; not their color scheme, which is
// [PDFOptions].ColorScheme's), the popovers and menus that
// aria.UseFloating placed where they show next to the element (a fixed
// one on every page), a texture's current frame. Hover and focus states
// are not printed; a canvas draws again with its function. Call it on the
// UI thread, in a handler or an effect; it returns nil when ref is
// attached to no mounted element.
//
//	content := tela.UseElementRef()
//	print := func() {
//	    doc, err := tela.Paginate(tela.Snapshot(content), tela.PDFOptions{Format: "A4"})
//	    if err == nil {
//	        err = desktop.Print(doc, func(desktop.PrintResult, error) {})
//	    }
//	}
//	return Div(Button(OnClick(print), Class("print:hidden"), Text("Print")),
//	    Div(Ref(content), Class("p-6"), ...))
func Snapshot(ref ElementRef) Node { return core.Snapshot(ref) }

// config returns the configuration of the tree of a document of root.
func (o PDFOptions) config(root Component) (core.Config, error) {
	cfg, running := core.RunningPrintConfig()
	if !running {
		cfg = core.Config{Dev: core.ResolveDev(nil)}
	}
	theme, scheme := o.Theme, o.ColorScheme
	if p, ok := root.(Preview); ok {
		if p.Theme != nil {
			theme = p.Theme
		}
		if p.ColorScheme == Light || p.ColorScheme == Dark {
			scheme = p.ColorScheme
		}
	}
	cfg.ColorScheme = scheme
	if len(o.Fonts) > 0 {
		fonts := coreFonts(o.Fonts)
		if err := core.CheckFonts(fonts); err != nil {
			return cfg, err
		}
		cfg.Fonts, _ = core.NewFontCollection(fonts, nil, &text.SystemFontOptions{})
	}
	switch {
	case theme != nil:
		aliases := o.ClassAliases
		if aliases == nil && cfg.Parser != nil {
			aliases = cfg.Parser.Aliases()
		}
		cfg.Parser, cfg.Theme, cfg.ClassAliases = nil, (*core.Theme)(theme), aliases
	case o.ClassAliases != nil:
		cfg.Parser = core.ParserWithAliases(cfg.Parser, o.ClassAliases)
	}
	if o.RootClass != "" {
		cfg.RootClass = o.RootClass
	}
	return cfg, nil
}

// ExportPDF lays root out on pages ([Paginate]) and writes them to w as a
// PDF document: text as text (selectable, searchable, with the fonts
// embedded), shapes and gradients as vectors, the effects PDF cannot
// express (blurs, filters) as images.
//
//	f, err := os.Create("invoice.pdf")
//	...
//	err = tela.ExportPDF(f, Invoice(order), tela.PDFOptions{Format: "A4", Margin: tela.PDFMargin{Top: 48, Right: 48, Bottom: 48, Left: 48}, Title: "Invoice"})
func ExportPDF(w io.Writer, root Component, opts PDFOptions) error {
	if w == nil {
		return errors.New("tela.ExportPDF: the writer is nil")
	}
	doc, err := Paginate(root, opts)
	if err != nil {
		return err
	}
	return doc.WritePDF(w)
}

// Pages returns the number of pages, at least 1.
func (d *Document) Pages() int {
	if d == nil {
		return 0
	}
	return len(d.pages)
}

// PageSize returns the size of the pages in logical pixels (the paper as
// it lies: landscape swaps the sides).
func (d *Document) PageSize() Size {
	if d == nil {
		return Size{}
	}
	return Size{Width: d.paper.W, Height: d.paper.H}
}

// Title returns the document's title (PDFOptions.Title).
func (d *Document) Title() string {
	if d == nil {
		return ""
	}
	return d.meta.Title
}

// WritePDF writes the document to w as a PDF. The output is the same for
// the same document: no dates or random IDs.
func (d *Document) WritePDF(w io.Writer) error {
	if d == nil {
		return errNoDocument
	}
	pw := pdf.New(w, d.meta)
	size := gfx.Size{W: d.paper.W * platform.PointsPerPx, H: d.paper.H * platform.PointsPerPx}
	for _, pg := range d.pages {
		if err := pw.AddPage(pdf.Page{Size: size, List: pg.List}); err != nil {
			return err
		}
	}
	return pw.Close()
}

// RenderPage returns page (from 0) as an image at dpi dots per inch (96:
// a device pixel per logical pixel), over white paper.
func (d *Document) RenderPage(page int, dpi float64) *image.RGBA {
	img := platform.NewPrintBand(image.Rectangle{Max: d.pagePixels(dpi)})
	d.DrawPage(page, dpi, img)
	return img
}

// DrawPage draws page (from 0) at dpi dots per inch into dst, compositing
// over its pixels: the page covers the rectangle from (0, 0) of the size
// RenderPage returns, and dst may hold any part of it (a band). It panics
// for a page out of range or a dpi that is not positive and finite.
func (d *Document) DrawPage(page int, dpi float64, dst *image.RGBA) {
	if d == nil {
		panic(errNoDocument.Error())
	}
	if page < 0 || page >= len(d.pages) {
		panic(fmt.Sprintf("tela: Document.DrawPage(%d): the document has pages 0 to %d", page, len(d.pages)-1))
	}
	d.pagePixels(dpi) // checks dpi
	raster.Render(dst, d.pages[page].List, raster.Options{Scale: float32(dpi / 96), SnapRects: true})
}

// pagePixels returns the size of a page in device pixels at dpi.
func (d *Document) pagePixels(dpi float64) image.Point {
	if !(dpi > 0) || math.IsInf(dpi, 0) {
		panic(fmt.Sprintf("tela: Document: the resolution is %g dpi; give a positive, finite one (96 is a device pixel per logical pixel)", dpi))
	}
	if d == nil {
		panic(errNoDocument.Error())
	}
	return platform.PagePixels(platform.PrintSize{W: float64(d.paper.W) * platform.PointsPerPx, H: float64(d.paper.H) * platform.PointsPerPx}, dpi)
}
