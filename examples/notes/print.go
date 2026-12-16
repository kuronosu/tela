package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/i18n"
	"github.com/kuronosu/tela/kit"
)

// Printing and PDF export of a note (ADR-328, ADR-327, ADR-330).
//
// The page is a tree of its own, not the window with print: classes, nor
// the window as it shows (tela.Snapshot). The window is a three-pane screen
// with a textarea and scroll containers, none of which means anything on
// paper, and the preview pane prints only what it scrolls to. The note is
// in the store, so it is given to tela.Paginate as a prop, and a small
// component that lays out exactly what a page needs (the title, the date,
// the Markdown of the preview) is simpler than hiding the rest of the
// screen with print:hidden; its page breaks are set where the content is
// made (printStyle). The Markdown is the same kit.Markdown the Preview
// shows, so what is printed is what the preview shows.

// pageMargin is 2 cm, in logical pixels (96 per inch).
const pageMargin = 2 * 96 / 2.54

// letterRegions are the regions whose paper is US Letter; the rest of the
// world prints on A4.
var letterRegions = map[string]bool{
	"US": true, "CA": true, "MX": true, "CL": true, "CO": true, "VE": true, "PH": true,
	"CR": true, "GT": true, "PA": true, "DO": true, "SV": true, "NI": true, "HN": true,
	"PR": true, "BO": true,
}

// paperFor is the paper of a locale ("en-US", "de-DE", "es"): Letter where
// that is the paper, and where the locale names no region; A4 elsewhere.
func paperFor(locale string) string {
	for _, part := range strings.FieldsFunc(locale, func(r rune) bool { return r == '-' || r == '_' }) {
		if len(part) == 2 && part == strings.ToUpper(part) {
			if letterRegions[part] {
				return "Letter"
			}
			return "A4"
		}
	}
	return "Letter"
}

// printOptions are the page, margins and metadata of a note's document:
// the paper of the system's locale, 2 cm margins, light as paper is, a
// white page (the theme's background is stone) whose text is the theme's,
// and the page numbers in the bottom margin.
func printOptions(n Note) tela.PDFOptions {
	return tela.PDFOptions{
		Format:    paperFor(i18n.Locale()),
		Margin:    tela.PDFMargin{Top: pageMargin, Right: pageMargin, Bottom: pageMargin, Left: pageMargin},
		Title:     n.Heading(),
		Subject:   n.Folder,
		Keywords:  strings.Join(n.Tags(), ", "),
		RootClass: "bg-white text-foreground",
		Footer:    pageNumber,
	}
}

// pageNumber is the footer of a page: "Page 2 of 4", centered in the
// bottom margin, a little above its middle. A note on one page has none.
func pageNumber(page, pages int) tela.Node {
	if pages < 2 {
		return nil
	}
	return Div(Class("flex h-full items-start justify-center pt-5 text-xs text-muted-foreground"),
		Textf("Page %d of %d", page, pages))
}

// pdfName is the name Export as PDF suggests: the heading, safe for every
// file system, with the extension of PDF files.
func (n Note) pdfName() string {
	return strings.TrimSuffix(n.FileName(), ".txt") + ".pdf"
}

// printedNote is the page of a note: its title, when it has one, the date
// and where it is filed, and its text as Markdown. It has no hooks: the
// document is built from its first state.
type printedNote struct{ Note Note }

func (p printedNote) Build() tela.Node {
	return kit.StyleProvider{Style: &printStyle, Children: printedPage(p)}
}

// printedPage is the content of printedNote, under the print style.
type printedPage struct{ Note Note }

func (p printedPage) Build() tela.Node {
	n := p.Note
	title := strings.TrimSpace(n.Title)
	var meta []string
	if !n.Modified.IsZero() {
		meta = append(meta, n.Modified.Format("Monday, January 2, 2006, 15:04"))
	}
	if n.Folder != "" {
		meta = append(meta, n.Folder)
	}
	var body tela.Node
	if strings.TrimSpace(n.Text) != "" {
		body = kit.Markdown{Source: n.Text}
	}
	return Div(Class("flex flex-col gap-5"),
		// The heading stays with the first lines of the text.
		If(title != "" || len(meta) > 0 || len(n.Tags()) > 0,
			Div(Class("flex flex-col gap-1.5 border-b border-border pb-4 break-after-avoid"),
				If(title != "", H1(Class("text-[28px] leading-9 font-semibold tracking-tight"), Text(title))),
				Div(Class("flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground"),
					Text(strings.Join(meta, " · ")),
					Map(n.Tags(), func(t string) tela.Node {
						return Span(Key(t), Class("font-medium text-gold"), Text("#"+t))
					}),
				),
			)),
		body,
	)
}

// printStyle is kit's style for the page: the Markdown recipe of a document
// on paper. A heading stays with the paragraph after it (break-after-avoid)
// and blocks that would be hard to read split in two stay whole (code,
// quotes, tables, list items, images). Code wraps instead of scrolling, since
// a scroll container prints what it shows, and links are in the accent's
// text color, which is dark enough for white paper.
var printStyle = func() kit.Style {
	s := kit.DefaultStyle()
	m := &s.Markdown
	m.Root = "min-w-0 text-[15px] leading-7 break-words text-foreground"
	for _, h := range []*string{&m.H1, &m.H2, &m.H3, &m.H4, &m.H5, &m.H6} {
		*h += " break-after-avoid"
	}
	m.Blockquote += " break-inside-avoid"
	m.Item += " break-inside-avoid"
	m.CodeBlock = "mb-4 w-full rounded-lg border border-border bg-muted/50 break-inside-avoid last:mb-0"
	m.CodeBlockCode = "block w-full p-4 font-mono text-[0.8125rem] leading-relaxed whitespace-pre-wrap break-all"
	m.Table = "mb-4 w-full rounded-lg border border-border break-inside-avoid last:mb-0"
	m.Image += " break-inside-avoid"
	m.Link = "font-medium text-gold underline underline-offset-4"
	return s
}()

// printer is what Print and Export as PDF need of the screen: the toasts
// that say how they went and the window their dialogs are modal to.
type printer struct {
	Toast kit.ToastHandle
	Win   tela.WindowHandle
}

// refuse says why a note cannot be printed or exported, or "" when it can:
// a locked note that is not unlocked has no text to print, and one that is
// unlocked stays out of files as Save keeps it (lock.go): Print puts it on
// paper at the user's word, Export as PDF would leave it in a file.
func refuse(n Note, export bool) (title, hint string) {
	switch {
	case n.Hidden():
		return "This note is locked", "Unlock it first."
	case export && n.Locked:
		return "Locked notes stay in your library.", "Remove the lock to export it as a PDF."
	}
	return "", ""
}

// Print lays n out on pages and shows the system's print dialog for it.
// Paginate runs here, on the UI thread, so the document has the app's
// fonts and theme (ADR-328).
func (p printer) Print(n Note) {
	if title, hint := refuse(n, false); title != "" {
		p.Toast.Show(title, kit.ToastDescription(hint))
		return
	}
	doc, err := tela.Paginate(printedNote{n}, printOptions(n))
	if err != nil {
		p.Toast.Error("Could not lay the note out for printing", kit.ToastDescription(err.Error()))
		return
	}
	// The PDF is written off the UI thread; the dialog opens when it is.
	err = desktop.Print(doc, func(r desktop.PrintResult, err error) {
		switch {
		case errors.Is(err, desktop.ErrUnsupported):
			p.Toast.Error("This desktop cannot print", kit.ToastDescription(
				"Printing needs the XDG Desktop Portal with its print service (xdg-desktop-portal and a backend such as xdg-desktop-portal-gtk). Export as PDF works without it."))
		case err != nil:
			p.Toast.Error("Could not print the note", kit.ToastDescription(err.Error()))
		case r.Printed:
			p.Toast.Success("Sent " + n.Heading() + " to the printer")
		}
		// Canceled: nothing to say.
	}, desktop.Parent(p.Win))
	if err != nil {
		p.Toast.Error("Could not show the print dialog", kit.ToastDescription(err.Error()))
	}
}

// Export asks where to save n as a PDF and writes it there. The PDF is
// written whole and then stored, so a failure never leaves half a file.
func (p printer) Export(n Note) {
	if title, hint := refuse(n, true); title != "" {
		p.Toast.Show(title, kit.ToastDescription(hint))
		return
	}
	err := desktop.SaveFile(func(path string, err error) {
		switch {
		case err != nil:
			p.Toast.Error("Could not export the note", kit.ToastDescription(err.Error()))
		case path == "":
			// Canceled.
		default:
			if filepath.Ext(path) == "" {
				path += ".pdf"
			}
			var buf bytes.Buffer
			if err := tela.ExportPDF(&buf, printedNote{n}, printOptions(n)); err != nil {
				p.Toast.Error("Could not export the note", kit.ToastDescription(err.Error()))
				return
			}
			if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
				p.Toast.Error("Could not write "+filepath.Base(path), kit.ToastDescription(err.Error()))
				return
			}
			p.Toast.Success("Exported "+filepath.Base(path), kit.ToastDescription(path))
		}
	}, desktop.Title("Export as PDF"), desktop.DefaultName(n.pdfName()), desktop.Filter("PDF", "*.pdf"), desktop.Parent(p.Win))
	if err != nil {
		dialogError(p.Toast, "export", err)
	}
}
