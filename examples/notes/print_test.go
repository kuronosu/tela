package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	"github.com/kuronosu/tela/i18n"
	"github.com/kuronosu/tela/internal/gfx/pdf/pdftest"
	"github.com/kuronosu/tela/telatest"
)

// longNote is a note that runs over three pages: headings, paragraphs,
// lists, tasks, a quote, code, a table and a link, as a person writes
// Markdown in Notes.
func longNote() Note {
	var b strings.Builder
	para := func(topic string, n int) {
		for i := range n {
			fmt.Fprintf(&b, "The %s needs an owner, a date and a place in the plan; item %d of the %s is the one that keeps slipping, so it is written down here where it cannot be forgotten. ", topic, i+1, topic)
		}
		b.WriteString("\n\n")
	}
	b.WriteString("This is the plan for the last quarter of the year: what ships, who owns it and what we decided not to do. See [the roadmap](https://example.com/roadmap) for the long version, and #planning for the rest.\n\n")
	b.WriteString("## Goals\n\n")
	para("launch", 3)
	b.WriteString("- Ship the **new editor** with Markdown preview\n- Cut the start-up time in half\n- Write the *migration guide* for the old library\n- Print and export every note as a PDF\n\n")
	b.WriteString("## Decisions\n\n> Keep it small. Every feature we add is a feature we have to explain, test and keep working on three platforms.\n\n")
	para("budget", 4)
	b.WriteString("### Open questions\n\n")
	para("hiring plan", 3)
	b.WriteString("## Schedule\n\n| Milestone | Owner | Date |\n| --- | --- | --- |\n| Editor beta | Ana | Oct 12 |\n| Migration guide | Luis | Oct 30 |\n| Print and PDF | Mei | Nov 14 |\n| Release | Ana | Dec 5 |\n\n")
	para("schedule", 3)
	b.WriteString("## Checklist\n\n- [x] Agree on the goals\n- [x] Book the review room\n- [ ] Send the plan to the team\n- [ ] Collect the feedback\n- [ ] Freeze the scope\n\n")
	para("risk register", 4)
	b.WriteString("## Build and release\n\nThe release is cut from the main branch with one command:\n\n```sh\ngit tag -a v2.0.0 -m \"Release 2.0\"\ngo build -o dist/notes ./cmd/notes\ndist/notes --version\n```\n\n")
	para("release process", 4)
	b.WriteString("### After the release\n\n1. Watch the crash reports for a week\n2. Write the retrospective\n3. Thank the people who tested the beta\n\n")
	para("retrospective", 3)
	b.WriteString("#planning #q4")
	text := b.String()
	return Note{
		ID: 7, Title: "Q4 plan", Text: text, Saved: text, Folder: "Work",
		Modified: time.Date(2026, time.October, 28, 16, 20, 0, 0, time.UTC),
	}
}

// printApp mounts the printed page of n as the application's root, with
// the app's theme.
func printApp(t *testing.T, n Note) *telatest.App {
	t.Helper()
	return telatest.Mount(t, printedNote{n}, telatest.Theme(theme), telatest.Size(800, 600),
		telatest.RootClass(App.RootClass))
}

// locale makes the system's locale (the paper's) loc for the test.
func locale(t *testing.T, loc string) {
	t.Helper()
	i18n.SetLocale(loc)
	t.Cleanup(func() { i18n.SetLocale("") })
}

// The pages of the long note: Letter in the United States, 2 cm margins,
// and the goldens of testdata/print_note_p1.png to p4.
func TestPrintedPagesGolden(t *testing.T) {
	locale(t, "en-US")
	n := longNote()
	a := printApp(t, n)
	doc := a.Document(printOptions(n))
	if got, want := doc.PageSize(), (tela.Size{Width: 816, Height: 1056}); got != want {
		t.Errorf("page size %v, want %v (Letter)", got, want)
	}
	if doc.Pages() != 4 {
		t.Errorf("%d pages, want 4", doc.Pages())
	}
	a.GoldenPages("print_note", printOptions(n))
}

// What the PDF says: the note and nothing of the window, and no page ends
// on a heading or starts with the end of a sentence's heading's text.
func TestPrintedPagesText(t *testing.T) {
	locale(t, "en-US")
	n := longNote()
	a := printApp(t, n)
	text := pdftest.Text(t, a.PDF(printOptions(n)))
	pages := strings.Split(strings.TrimRight(text, "\f"), "\f")
	if len(pages) != 4 {
		t.Fatalf("pdftotext finds %d pages, want 4", len(pages))
	}
	for _, s := range []string{"Q4 plan", "Wednesday, October 28, 2026, 16:20", "Work", "#planning", "Goals", "Keep it small",
		"Editor beta", "Agree on the goals", "git tag -a v2.0.0", "After the release", "Thank the people who tested the beta"} {
		if !strings.Contains(text, s) {
			t.Errorf("the PDF has no %q", s)
		}
	}
	// The window's parts are not on the page: no rail, no toolbar, no editor.
	for _, s := range []string{"All notes", "Preferences", "Print or export", "words", "Unsaved"} {
		if strings.Contains(text, s) {
			t.Errorf("the PDF has %q of the window", s)
		}
	}
	// A heading is never the last line of a page (break-after-avoid); the
	// page's number is after it, in the bottom margin.
	headings := []string{"Goals", "Decisions", "Open questions", "Schedule", "Checklist", "Build and release", "After the release"}
	for i, pg := range pages {
		lines := strings.Split(strings.TrimSpace(pg), "\n")
		if got, want := strings.TrimSpace(lines[len(lines)-1]), fmt.Sprintf("Page %d of 4", i+1); got != want {
			t.Errorf("page %d ends with %q, want its number %q", i+1, got, want)
		} else {
			lines = lines[:len(lines)-1]
		}
		last := strings.TrimSpace(lines[len(lines)-1])
		for _, h := range headings {
			if last == h {
				t.Errorf("page %d ends with the heading %q", i+1, h)
			}
		}
	}
}

// The paper follows the locale: A4 for most of the world, Letter in the
// Americas and where the locale names no country.
func TestPaperFor(t *testing.T) {
	for loc, want := range map[string]string{
		"en-US": "Letter", "en_US": "Letter", "es-MX": "Letter", "en-CA": "Letter", "en": "Letter", "es": "Letter", "": "Letter",
		"de-DE": "A4", "en-GB": "A4", "fr-FR": "A4", "pt-BR": "A4", "ja-JP": "A4", "zh-Hans-CN": "A4", "es-ES": "A4",
	} {
		if got := paperFor(loc); got != want {
			t.Errorf("paperFor(%q) = %s, want %s", loc, got, want)
		}
	}
	locale(t, "de-DE")
	n := longNote()
	a := printApp(t, n)
	doc := a.Document(printOptions(n))
	if got, want := doc.PageSize(), (tela.Size{Width: 210 * 96 / 25.4, Height: 297 * 96 / 25.4}); got != want {
		t.Errorf("page size %v, want %v (A4)", got, want)
	}
	if doc.Pages() < 3 {
		t.Errorf("%d pages of A4, want at least 3", doc.Pages())
	}
}

// seedNotes writes a library with the welcome notes and extra, and opens
// the note selected.
func seedNotes(t *testing.T, selected int, extra ...Note) {
	t.Helper()
	data, err := json.Marshal(map[string]any{"notes": append(welcomeNotes(fixedNow, "Ctrl"), extra...), "selected": selected})
	if err != nil {
		t.Fatal(err)
	}
	dir, err := desktop.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// The parts of the print menu.
var (
	outputBtn  = telatest.ByRole("button", "Print or export")
	printItem  = telatest.ByRole("menuitem", "Print…")
	exportItem = telatest.ByRole("menuitem", "Export as PDF…")
)

// openLong opens the app on the long note, in the Letter locale.
func openLong(t *testing.T, opts ...telatest.Option) *telatest.App {
	t.Helper()
	sandbox(t)
	locale(t, "en-US")
	seedNotes(t, 7, longNote())
	a := mount(t, opts...)
	a.ExpectValue(titleBox, "Q4 plan")
	return a
}

// Print… in the note's menu shows the print dialog with the whole note:
// its pages and its paper, and the job is the note's title.
func TestPrintFlow(t *testing.T) {
	a := openLong(t)
	a.Click(outputBtn)
	a.Click(printItem)
	dialogs := a.PrintDialogs()
	if len(dialogs) != 1 {
		t.Fatalf("%d print dialogs after Print…, want 1", len(dialogs))
	}
	d := dialogs[0]
	if d.Title != "Q4 plan" || d.Pages != 4 || d.Landscape {
		t.Errorf("dialog = %q, %d pages, landscape %v; want Q4 plan, 4 pages, portrait", d.Title, d.Pages, d.Landscape)
	}
	if d.PageSize != (tela.Size{Width: 816, Height: 1056}) || d.Paper != d.PageSize {
		t.Errorf("paper %v, page %v; want Letter, 816x1056", d.Paper, d.PageSize)
	}
	// The PDF is the note's and has no window in it.
	text := pdftest.Text(t, d.PDF)
	for _, s := range []string{"Q4 plan", "After the release", "#planning"} {
		if !strings.Contains(text, s) {
			t.Errorf("the printed PDF has no %q", s)
		}
	}
	if strings.Contains(text, "All notes") {
		t.Error("the printed PDF has the rail")
	}
	// The pages Windows would send to the printer are the document's, and
	// the ones of the goldens (the same note on a page of its own).
	n := longNote()
	want := printApp(t, n).Document(printOptions(n))
	for i := range d.Pages {
		got, golden := a.PrintDialogPage(i, 96), want.RenderPage(i, 96)
		if got.Rect != golden.Rect || !bytes.Equal(got.Pix, golden.Pix) {
			t.Errorf("page %d printed from the window differs from the page of the golden", i+1)
		}
	}

	// The user prints on A4, in landscape.
	a.AnswerPrintDialog(desktop.PrintResult{Printed: true, Paper: tela.Size{Width: 210 * 96 / 25.4, Height: 297 * 96 / 25.4}, Landscape: true})
	a.ExpectText("Sent Q4 plan to the printer")
	if d := a.PrintDialogs(); len(d) != 0 {
		t.Errorf("%d print dialogs after answering", len(d))
	}
}

// Ctrl+P prints the open note, canceling says nothing, and with no note
// open nothing happens.
func TestPrintShortcutAndCancel(t *testing.T) {
	a := openLong(t)
	a.Click(editor)
	a.Press("ControlOrMeta+p")
	if d := a.PrintDialogs(); len(d) != 1 || d[0].Title != "Q4 plan" {
		t.Fatalf("Ctrl+P opened %+v, want the print dialog of Q4 plan", d)
	}
	a.AnswerPrintDialog(desktop.PrintResult{}) // cancel
	a.ExpectNoText("to the printer")
	a.ExpectNoText("Could not")

	a.Click(railItem("All notes"))
	a.ExpectCount(editor, 0)
	a.Press("ControlOrMeta+p")
	if d := a.PrintDialogs(); len(d) != 0 {
		t.Errorf("Ctrl+P with no note open showed %d print dialogs", len(d))
	}
}

// A card's context menu prints and exports its own note, which need not
// be the one that is open.
func TestPrintFromACard(t *testing.T) {
	a := openLong(t)
	a.Click(card("Groceries"), telatest.Right())
	a.Click(printItem)
	if d := a.PrintDialogs(); len(d) != 1 || d[0].Title != "Groceries" || d[0].Pages != 1 {
		t.Fatalf("dialogs = %+v, want one page of Groceries", d)
	}
	a.AnswerPrintDialog(desktop.PrintResult{Printed: true})
	a.ExpectText("Sent Groceries to the printer")
	a.ExpectValue(titleBox, "Q4 plan") // the open note did not change
}

// A note on one page has no page number.
func TestOnePageUnnumbered(t *testing.T) {
	a := openLong(t)
	a.Click(card("Groceries"), telatest.Right())
	a.Click(printItem)
	d := a.PrintDialogs()
	if len(d) != 1 || d[0].Pages != 1 {
		t.Fatalf("dialogs = %+v, want one page of Groceries", d)
	}
	if text := pdftest.Text(t, d[0].PDF); strings.Contains(text, "Page 1") {
		t.Errorf("a note on one page is numbered: %q", text)
	}
}

// A desktop with no print dialog says what to do.
func TestPrintUnsupported(t *testing.T) {
	a := openLong(t, telatest.WithUnsupported(telatest.Printing))
	a.Click(outputBtn)
	a.Click(printItem)
	a.ExpectText("This desktop cannot print")
	a.ExpectText("Export as PDF works without it")
}

// Export as PDF… asks where, writes the note and says so; the file is the
// note's PDF.
func TestExportFlow(t *testing.T) {
	a := openLong(t)
	a.Click(outputBtn)
	a.Click(exportItem)
	dialogs := a.FileDialogs()
	if len(dialogs) != 1 || dialogs[0].Kind != telatest.SaveFileDialog || dialogs[0].DefaultName != "Q4 plan.pdf" {
		t.Fatalf("dialogs after Export as PDF… = %+v, want a save dialog suggesting Q4 plan.pdf", dialogs)
	}
	target := filepath.Join(t.TempDir(), "plan.pdf")
	a.AnswerFileDialog(target)
	a.ExpectText("Exported plan.pdf")

	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		t.Fatalf("the file starts with %q, not a PDF", data[:min(8, len(data))])
	}
	text := pdftest.Text(t, data)
	if pages := strings.Count(strings.TrimRight(text, "\f"), "\f") + 1; pages != 4 {
		t.Errorf("the PDF has %d pages, want 4", pages)
	}
	for _, s := range []string{"Q4 plan", "Thank the people who tested the beta"} {
		if !strings.Contains(text, s) {
			t.Errorf("the PDF has no %q", s)
		}
	}
	// What was printed and what was exported are the same pages.
	a.Click(outputBtn)
	a.Click(printItem)
	if printed := pdftest.Text(t, a.PrintDialogs()[0].PDF); printed != text {
		t.Error("the printed document and the exported one have different text")
	}
	a.AnswerPrintDialog(desktop.PrintResult{})
	// The note was not touched: it is not a file of the note's.
	a.ExpectCount(unsaved, 0)
}

// A file name with no extension gets ".pdf"; Ctrl+Shift+E exports too; a
// canceled dialog writes nothing; a folder that cannot be written is an
// error, not a half-written file.
func TestExportEdges(t *testing.T) {
	a := openLong(t)
	dir := t.TempDir()
	a.Click(editor)
	a.Press("ControlOrMeta+Shift+e")
	if d := a.FileDialogs(); len(d) != 1 || d[0].Kind != telatest.SaveFileDialog {
		t.Fatalf("Ctrl+Shift+E opened %+v, want a save dialog", d)
	}
	a.AnswerFileDialog(filepath.Join(dir, "plan"))
	if _, err := os.Stat(filepath.Join(dir, "plan.pdf")); err != nil {
		t.Errorf("no plan.pdf: %v", err)
	}

	a.Press("ControlOrMeta+Shift+e")
	a.AnswerFileDialog() // cancel
	a.ExpectNoText("Could not")

	a.Press("ControlOrMeta+Shift+e")
	a.AnswerFileDialog(filepath.Join(dir, "missing", "plan.pdf"))
	a.ExpectText("Could not write plan.pdf")
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("the folder has %d entries, want only plan.pdf", len(entries))
	}
}

// Without file dialogs the user is told what to install.
func TestExportWithoutFileDialogs(t *testing.T) {
	a := openLong(t, telatest.WithUnsupported(telatest.FileDialogs))
	a.Click(outputBtn)
	a.Click(exportItem)
	a.ExpectText("This desktop has no file dialogs")
}

// A locked note has nothing to print while it is locked, can be printed
// while it is unlocked, and is never exported: it stays out of files.
func TestPrintLockedNote(t *testing.T) {
	sandbox(t)
	a := mount(t)
	lockGroceries(t, a)
	a.ExpectCount(outputBtn, 0)
	a.Click(lockedCard, telatest.Right())
	a.ExpectCount(printItem, 0)
	a.Press("Escape") // the menu
	a.Click(lockedCard)
	a.Press("ControlOrMeta+p")
	a.ExpectText("This note is locked")
	if d := a.PrintDialogs(); len(d) != 0 {
		t.Fatalf("a locked note opened %d print dialogs", len(d))
	}

	a.Click(unlockBtn)
	a.ExpectValue(editor, groceriesText)
	a.Click(outputBtn)
	a.Expect(exportItem, telatest.Disabled(true))
	a.Press("Escape")
	a.Press("ControlOrMeta+Shift+e")
	a.ExpectText("Locked notes stay in your library.")
	if d := a.FileDialogs(); len(d) != 0 {
		t.Fatalf("exporting a locked note opened %+v", d)
	}
	a.Click(outputBtn)
	a.Click(printItem)
	if d := a.PrintDialogs(); len(d) != 1 || d[0].Title != "Groceries" {
		t.Fatalf("an unlocked note did not print: %+v", d)
	}
	a.AnswerPrintDialog(desktop.PrintResult{})
}

// The same page in poppler and Ghostscript: ADR-328's done criterion, "a
// page exports to a PDF that two viewers render identically". The exported
// file of the long note is rendered by both at 96 dpi and each page is
// compared with Tela's own rendering of it and with the other viewer
// (the measures are logged: go test -v -run TestExportedPDFInTwoViewers).
func TestExportedPDFInTwoViewers(t *testing.T) {
	pdftest.SkipWithoutViewers(t)
	a := openLong(t)
	a.Press("ControlOrMeta+Shift+e")
	target := filepath.Join(t.TempDir(), "plan.pdf")
	a.AnswerFileDialog(target)
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	n := longNote()
	doc := printApp(t, n).Document(printOptions(n))
	if doc.Pages() != 4 {
		t.Fatalf("%d pages, want 4", doc.Pages())
	}
	for i := range doc.Pages() {
		c := pdftest.Compare(t, data, i+1, 96, doc.RenderPage(i, 96))
		if bad := c.Within(0.06, 4); len(bad) > 0 {
			name := filepath.Join(os.TempDir(), fmt.Sprintf("tela-notes-page%d.png", i+1))
			pdftest.SideBySide(name, c.Tela, c.Poppler, c.Ghostscript)
			t.Errorf("page %d: %s differ; tela, poppler and Ghostscript side by side in %s", i+1, strings.Join(bad, ", "), name)
		}
	}
}

// On a Mac, File has Export as PDF… and Print…, which do what the header's
// menu and the keys do; they need an open note.
func TestMacPrintMenuItems(t *testing.T) {
	sandbox(t)
	locale(t, "en-US")
	seedNotes(t, 7, longNote())
	a := mountMac(t)
	a.ExpectValue(titleBox, "Q4 plan")

	a.ChooseAppMenuItem("File", "Print…")
	if d := a.PrintDialogs(); len(d) != 1 || d[0].Title != "Q4 plan" || d[0].Pages != 4 {
		t.Fatalf("File > Print… opened %+v, want the 4 pages of Q4 plan", d)
	}
	a.AnswerPrintDialog(desktop.PrintResult{})

	a.ChooseAppMenuItem("File", "Export as PDF…")
	if d := a.FileDialogs(); len(d) != 1 || d[0].Kind != telatest.SaveFileDialog || d[0].DefaultName != "Q4 plan.pdf" {
		t.Fatalf("File > Export as PDF… opened %+v, want a save dialog for Q4 plan.pdf", d)
	}
	a.AnswerFileDialog()

	// With no note open both are off.
	a.Click(railItem("All notes"))
	for _, m := range a.AppMenuBar()[0].Submenu {
		if (m.Label == "Print…" || m.Label == "Export as PDF…") && !m.Disabled {
			t.Errorf("%s is enabled with no note open", m.Label)
		}
	}
}
