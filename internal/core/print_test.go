package core

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/pdf"
	"github.com/kuronosu/tela/internal/gfx/pdf/pdftest"
	"github.com/kuronosu/tela/internal/gfx/raster"
	"github.com/kuronosu/tela/internal/layout"
)

// paginate lays root out on pages of w x h logical pixels without margins.
func paginate(t *testing.T, w, h float32, root Node, opts ...func(*PrintOptions)) []PrintPage {
	t.Helper()
	o := PrintOptions{Config: Config{Fonts: testFonts}, Paper: gfx.Size{W: w, H: h}}
	for _, f := range opts {
		f(&o)
	}
	pages, err := Paginate(root, o)
	if err != nil {
		t.Fatal(err)
	}
	return pages
}

// cutsOf returns the parts of the document the pages show, as "top-end".
func cutsOf(pages []PrintPage) []float32 {
	var out []float32
	for _, p := range pages {
		out = append(out, p.Top, p.End)
	}
	return out
}

func wantCuts(t *testing.T, pages []PrintPage, want ...float32) {
	t.Helper()
	got := cutsOf(pages)
	ok := len(got) == len(want)
	for i := 0; ok && i < len(got); i++ {
		ok = near(got[i], want[i], 0.01)
	}
	if !ok {
		t.Errorf("pages (top, end) = %v, want %v", got, want)
	}
}

// block is an empty box of the given height: monolithic.
func block(h string, classes ...string) Node {
	return div(Class("h-[" + h + "px] " + strings.Join(classes, " ")))
}

func TestPaginateBetweenBlocks(t *testing.T) {
	root := div(block("300"), block("300"), block("300"), block("300"), block("300"))
	wantCuts(t, paginate(t, 800, 1000, root), 0, 900, 900, 1500)
}

func TestPaginateOnePage(t *testing.T) {
	wantCuts(t, paginate(t, 800, 1000, div(block("100"))), 0, 1000)
	wantCuts(t, paginate(t, 800, 1000, div()), 0, 1000)
}

func TestPaginateForcedBreaks(t *testing.T) {
	for _, tc := range []struct {
		name    string
		classes [3]string
		want    []float32
	}{
		// The last page ends where the document does: at the end of the
		// page's content area when it is shorter.
		{"before", [3]string{"", "break-before-page", ""}, []float32{0, 100, 100, 1000}},
		{"after", [3]string{"", "break-after-page", ""}, []float32{0, 200, 200, 1000}},
		{"print variant", [3]string{"", "print:break-before-page", ""}, []float32{0, 100, 100, 1000}},
		{"left is page", [3]string{"", "break-before-left", ""}, []float32{0, 100, 100, 1000}},
		{"column ignored", [3]string{"", "break-before-column", ""}, []float32{0, 1000}},
		{"first ignored", [3]string{"break-before-page", "", ""}, []float32{0, 1000}},
		{"last ignored", [3]string{"", "", "break-after-page"}, []float32{0, 1000}},
		{"every", [3]string{"break-after-page", "break-after-page", ""}, []float32{0, 100, 100, 200, 200, 1000}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := div(block("100", tc.classes[0]), block("100", tc.classes[1]), block("100", tc.classes[2]))
			wantCuts(t, paginate(t, 800, 1000, root), tc.want...)
		})
	}
	t.Run("nested first child", func(t *testing.T) {
		// A forced break before the first child of a box breaks before
		// the box (they start in the same gap).
		root := div(block("100"), div(Class("pt-[10px]"), block("100", "break-before-page")))
		wantCuts(t, paginate(t, 800, 1000, root), 0, 100, 100, 1000)
	})
}

func TestPaginateAvoid(t *testing.T) {
	three := func(a, b, c string) Node { return div(block("400", a), block("400", b), block("400", c)) }
	wantCuts(t, paginate(t, 800, 1000, three("", "", "")), 0, 800, 800, 1200)
	wantCuts(t, paginate(t, 800, 1000, three("", "break-after-avoid", "")), 0, 400, 400, 1200)
	wantCuts(t, paginate(t, 800, 1000, three("", "", "break-before-avoid")), 0, 400, 400, 1200)
	wantCuts(t, paginate(t, 800, 1000, three("", "", "break-before-avoid-page")), 0, 400, 400, 1200)
	inside := div(block("400"), div(Class("break-inside-avoid"), block("400"), block("400")))
	wantCuts(t, paginate(t, 800, 1000, inside), 0, 400, 400, 1200)
	// When every break that fits is avoided, the last one is taken.
	wantCuts(t, paginate(t, 800, 1000, three("break-after-avoid", "break-after-avoid", "")), 0, 800, 800, 1200)
	// A forced break wins over avoid.
	forced := div(Class("break-inside-avoid"), block("400"), block("400", "break-after-page"), block("400"))
	wantCuts(t, paginate(t, 800, 1000, forced), 0, 800, 800, 1200)
}

// lines is a paragraph of n lines of 20px.
func lines(n int, classes string) Node {
	var sb strings.Builder
	for i := range n {
		if i > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString("line")
	}
	return p(Class("whitespace-pre text-[16px] leading-[20px] "+classes), Text(sb.String()))
}

func TestPaginateParagraphLines(t *testing.T) {
	// Ten lines of 20px: a page of 110 ends after the fifth line, never
	// in one.
	wantCuts(t, paginate(t, 800, 110, div(lines(10, ""))), 0, 100, 100, 200)
	// Widows: a page that could end after line 9 leaves two lines for the
	// next one.
	wantCuts(t, paginate(t, 800, 190, div(lines(10, ""))), 0, 160, 160, 200)
	// Orphans: a paragraph that would leave one line on the page moves
	// whole (a block before it takes 80 of the 110).
	wantCuts(t, paginate(t, 800, 110, div(block("80"), lines(4, ""))), 0, 80, 80, 160)
	// Two lines on each side are enough.
	wantCuts(t, paginate(t, 800, 110, div(block("70"), lines(4, ""))), 0, 110, 110, 150)
	// A page too short for two lines still breaks between lines.
	wantCuts(t, paginate(t, 800, 30, div(lines(3, ""))), 0, 20, 20, 40, 40, 60)
	// The padding of the paragraph goes with its last lines.
	wantCuts(t, paginate(t, 800, 110, div(lines(10, "pb-[10px]"))), 0, 100, 100, 210)
}

func TestPaginateBottomPadding(t *testing.T) {
	// A page ends between boxes and between lines, never in a box's bottom
	// padding or border, which stay with the box's content: a page whose
	// end falls in them ends before the box, or between its lines, as
	// Chromium prints (a break between a box's last child and its padding
	// is no break opportunity, CSS Fragmentation 3, section 4.1).
	//
	// A paragraph with bottom padding: its last two lines (widows) go on
	// with it to the next page.
	para := div(block("100"), lines(4, "pb-[20px] border-b-4"), block("40"))
	wantCuts(t, paginate(t, 400, 190, para), 0, 140, 140, 244)
	// The bottom margin of a box's last child is no place to break either:
	// the box goes on whole.
	margin := div(block("100"), div(Class("pb-[20px] border-b-4"), div(Class("h-[50px] mb-[60px]"), lines(1, ""))), block("40"))
	wantCuts(t, paginate(t, 400, 180, margin), 0, 100, 100, 274)
	// A box with a height of its own is cut at the page's end in the empty
	// space after its content, as far as its content box goes: its padding
	// and border go on whole to the next page.
	tall := div(block("100"), div(Class("h-[200px] pb-[20px] border-b-4"), lines(1, "")), block("40"))
	wantCuts(t, paginate(t, 400, 285, tall), 0, 276, 276, 340)
	wantCuts(t, paginate(t, 400, 298, tall), 0, 276, 276, 340)
	wantCuts(t, paginate(t, 400, 130, tall), 0, 130, 130, 260, 260, 340)
	// A line and a padding taller than a page go on to the next page, and
	// when that one cannot hold them either, the padding is cut at its end
	// (as a box too tall for a page) rather than the page cut through the
	// line.
	big := div(block("50"), lines(1, "pb-[100px]"))
	wantCuts(t, paginate(t, 400, 100, big), 0, 50, 50, 150, 150, 170)
}

func TestPaginateTopPadding(t *testing.T) {
	// The first line or monolithic box of a box that does not fit after its
	// top padding goes on to the next page, as in Chromium, and the padding
	// stays: a line is never cut where it could be whole.
	pad := func(classes string, kids ...Child) Node {
		return div(div(append([]Child{Class(classes)}, kids...)...), block("30"))
	}
	wantCuts(t, paginate(t, 400, 300, pad("pt-[290px]", lines(3, ""))), 0, 290, 290, 380)
	wantCuts(t, paginate(t, 400, 300, pad("pt-[20px]", block("290"))), 0, 20, 20, 310, 310, 340)
	wantCuts(t, paginate(t, 400, 300, pad("mt-[290px]", lines(3, ""))), 0, 290, 290, 380)
	// One taller than a page is cut where it must, from where it starts.
	wantCuts(t, paginate(t, 400, 300, pad("pt-[20px]", block("400"))), 0, 300, 300, 450)
}

func TestPaginateTallBox(t *testing.T) {
	// A monolithic box taller than a page is cut at the page's end.
	wantCuts(t, paginate(t, 800, 1000, div(block("2500"))), 0, 1000, 1000, 2000, 2000, 2500)
	// So is a line taller than a page.
	tall := p(Class("text-[16px] leading-[150px]"), Text("tall"))
	wantCuts(t, paginate(t, 800, 100, div(tall)), 0, 100, 100, 150)
}

func TestPaginateEmptySpace(t *testing.T) {
	// The empty rest of a tall box goes on to the next page from the
	// page's end, as browsers cut a box with a height of its own.
	box := func() Node { return div(Class("h-[600px]"), lines(1, "")) }
	wantCuts(t, paginate(t, 800, 1000, div(box(), box())), 0, 1000, 1000, 1200)
	// The margins between boxes at a break are dropped.
	m := div(block("300", "mb-[50px]"), block("300", "mb-[50px]"), block("300", "mb-[50px]"))
	pages := paginate(t, 800, 900, m)
	if got := cutsOf(pages); len(got) != 4 || got[1] != 650 || got[2] != 700 || got[3] < 1000 {
		t.Errorf("pages (top, end) = %v, want 0, 650, 700 and the end", got)
	}
}

func TestPaginateHScreen(t *testing.T) {
	// h-screen is the height of a page's content area.
	root := div(div(Class("h-screen"), lines(1, "")), div(Class("h-screen"), lines(1, "")))
	wantCuts(t, paginate(t, 800, 1000, root), 0, 1000, 1000, 2000)
	pages := paginate(t, 800, 1000, root, func(o *PrintOptions) {
		o.Margin = layout.Insets{Top: 100, Right: 50, Bottom: 100, Left: 50}
	})
	wantCuts(t, pages, 0, 800, 800, 1600)
}

func TestPaginateZoom(t *testing.T) {
	// At half the scale a page holds twice the content.
	root := div(block("1500"), block("1500"))
	pages := paginate(t, 1000, 1000, root, func(o *PrintOptions) { o.Zoom = 0.5 })
	wantCuts(t, pages, 0, 1500, 1500, 3000)
}

func TestPrintVariantInTree(t *testing.T) {
	// print:hidden is gone on paper, hidden print:block shows only there.
	root := div(block("2000", "print:hidden"), block("100", "hidden print:block bg-[#ff0000]"))
	pages := paginate(t, 400, 1000, root)
	wantCuts(t, pages, 0, 1000)
	img := rasterPage(pages[0], 400, 1000)
	if c := img.RGBAAt(10, 50); c != (color.RGBA{255, 0, 0, 255}) {
		t.Errorf("the print:block box is %v, want red", c)
	}
	// On screen the red box is not there.
	_, screen := Render(root, RenderOptions{Width: 400, Height: 1000, Config: Config{Fonts: testFonts}})
	if c := screen.RGBAAt(10, 50); c != (color.RGBA{255, 255, 255, 255}) {
		t.Errorf("on screen the print:block box shows: %v", c)
	}
}

func TestPaginateErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		o    PrintOptions
		want string
	}{
		{"no paper", PrintOptions{}, "paper"},
		{"negative margin", PrintOptions{Paper: gfx.Size{W: 100, H: 100}, Margin: layout.Insets{Top: -1}}, "margins"},
		{"no room", PrintOptions{Paper: gfx.Size{W: 100, H: 100}, Margin: layout.Insets{Left: 50, Right: 50}}, "no room"},
		{"zoom", PrintOptions{Paper: gfx.Size{W: 100, H: 100}, Zoom: 3}, "scale"},
	} {
		if _, err := Paginate(div(), tc.o); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want one about %q", tc.name, err, tc.want)
		}
	}
	if _, err := Paginate(nil, PrintOptions{Paper: gfx.Size{W: 100, H: 100}}); err == nil {
		t.Error("Paginate(nil) did not fail")
	}
}

// rasterPage renders a page at a scale of 1.
func rasterPage(pg PrintPage, w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	raster.Render(img, pg.List, raster.Options{Scale: 1, Workers: 1})
	return img
}

func TestPrintFixedRepeats(t *testing.T) {
	// A fixed header is on every page, over the document; the document's
	// content moves under it.
	root := div(
		div(Class("fixed top-0 left-0 w-full h-[40px] bg-[#ff0000]")),
		block("800", "bg-[#0000ff]"), block("800", "bg-[#00ff00]"), block("800", "bg-[#0000ff]"),
	)
	pages := paginate(t, 400, 1000, root)
	wantCuts(t, pages, 0, 800, 800, 1600, 1600, 2400)
	red, blue, green := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}, color.RGBA{0, 255, 0, 255}
	white := color.RGBA{255, 255, 255, 255}
	for i, want := range []color.RGBA{blue, green, blue} {
		img := rasterPage(pages[i], 400, 1000)
		if c := img.RGBAAt(10, 10); c != red {
			t.Errorf("page %d: the fixed header is %v, want red", i, c)
		}
		if c := img.RGBAAt(10, 500); c != want {
			t.Errorf("page %d: the content is %v, want %v", i, c, want)
		}
		// Below the page's part of the document: the canvas, not the
		// next block.
		if c := img.RGBAAt(10, 900); c != white {
			t.Errorf("page %d: below the page's end is %v, want the canvas", i, c)
		}
	}
}

// pageRun is a run of one color down a column of a page: rows [y0, y1) at
// x have color c (#rrggbb).
type pageRun struct {
	x, y0, y1 int
	c         string
}

// runs parses "x: y0-y1 rrggbb, y0-y1 rrggbb ..." (a column of a page as
// pdftoppm shows Chromium's PDF) into runs.
func runs(t *testing.T, col string) []pageRun {
	t.Helper()
	var x int
	head, rest, _ := strings.Cut(col, ":")
	fmt.Sscan(head, &x)
	var out []pageRun
	for _, f := range strings.Split(rest, ",") {
		r := pageRun{x: x}
		if _, err := fmt.Sscanf(strings.TrimSpace(f), "%d-%d %s", &r.y0, &r.y1, &r.c); err != nil {
			t.Fatalf("run %q: %v", f, err)
		}
		out = append(out, r)
	}
	return out
}

// wantRuns checks the first, middle and last row of every run of cols on
// img.
func wantRuns(t *testing.T, what string, img *image.RGBA, cols ...string) {
	t.Helper()
	for _, col := range cols {
		for _, r := range runs(t, col) {
			for _, y := range []int{r.y0, (r.y0 + r.y1) / 2, r.y1 - 1} {
				c := img.RGBAAt(r.x, y)
				if got := fmt.Sprintf("%02x%02x%02x", c.R, c.G, c.B); got != r.c {
					t.Errorf("%s: (%d,%d) is #%s, want #%s (rows %d-%d)", what, r.x, y, got, r.c, r.y0, r.y1)
					break
				}
			}
		}
	}
}

func TestPrintSlicesDecorations(t *testing.T) {
	// A box split across pages has its background and borders cut at the
	// break (box-decoration-break: slice): its top border on the first
	// page, its bottom border on the last. Its fragment fills the page
	// below the break: Chromium stretches the fragment of a box whose
	// content goes on to the end of the page (CSS Fragmentation 3, section
	// 5.3). Each case's runs are those of Chromium 159's PDF (@page of
	// 400x300px, no margins; children of 120px with break-inside: avoid,
	// monolithic in Tela) rasterized at 96 dpi by pdftoppm.
	k := func(h string) Node { return block(h, "bg-[#ff00ff]") }
	sp := func(h string) Node { return block(h, "bg-[#cccccc]") }
	box := "border-4 border-[#00ff00] bg-[#0000ff]"
	pageOf := func(t *testing.T, root Node, cuts ...float32) []*image.RGBA {
		t.Helper()
		pages := paginate(t, 400, 300, root)
		wantCuts(t, pages, cuts...)
		var out []*image.RGBA
		for _, pg := range pages {
			out = append(out, rasterPage(pg, 400, 300))
		}
		return out
	}
	t.Run("split box", func(t *testing.T) {
		// The break before the second child leaves 76px: the box's
		// background and side borders fill them.
		p := pageOf(t, div(sp("100"), div(Class(box), k("120"), k("120"), k("120"))), 0, 224, 224, 468)
		wantRuns(t, "page 1", p[0], "2: 0-100 cccccc, 100-300 00ff00", "200: 0-100 cccccc, 100-104 00ff00, 104-224 ff00ff, 224-300 0000ff")
		wantRuns(t, "page 2", p[1], "2: 0-244 00ff00, 244-300 ffffff", "200: 0-240 ff00ff, 240-244 00ff00, 244-300 ffffff")
	})
	t.Run("padding", func(t *testing.T) {
		// The top padding is on the first fragment only.
		p := pageOf(t, div(sp("100"), div(Class(box+" p-[10px]"), k("120"), k("120"), k("120"))), 0, 234, 234, 488)
		wantRuns(t, "page 1", p[0], "200: 0-100 cccccc, 100-104 00ff00, 104-114 0000ff, 114-234 ff00ff, 234-300 0000ff")
		wantRuns(t, "page 2", p[1], "2: 0-254 00ff00, 254-300 ffffff", "200: 0-240 ff00ff, 240-250 0000ff, 250-254 00ff00, 254-300 ffffff")
	})
	t.Run("nested", func(t *testing.T) {
		// Both boxes split at the break fill the page.
		outer := div(Class("border-[6px] border-[#ff0000] bg-[#ffff00] p-[10px]"), div(Class(box), k("120"), k("120"), k("120")))
		p := pageOf(t, div(sp("50"), outer), 0, 190, 190, 450)
		wantRuns(t, "page 1", p[0], "2: 0-50 cccccc, 50-300 ff0000", "8: 0-50 cccccc, 50-56 ff0000, 56-300 ffff00",
			"18: 0-50 cccccc, 50-56 ff0000, 56-66 ffff00, 66-300 00ff00",
			"200: 0-50 cccccc, 50-56 ff0000, 56-66 ffff00, 66-70 00ff00, 70-190 ff00ff, 190-300 0000ff")
		wantRuns(t, "page 2", p[1], "2: 0-260 ff0000, 260-300 ffffff", "8: 0-254 ffff00, 254-260 ff0000, 260-300 ffffff",
			"18: 0-244 00ff00, 244-254 ffff00, 254-260 ff0000, 260-300 ffffff",
			"200: 0-240 ff00ff, 240-244 00ff00, 244-254 ffff00, 254-260 ff0000, 260-300 ffffff")
	})
	t.Run("inner box ends", func(t *testing.T) {
		// The inner box ends before the break; the outer one goes on and
		// fills the page.
		outer := div(Class("border-[6px] border-[#ff0000] bg-[#ffff00] p-[10px]"), div(Class(box), k("120")), k("120"))
		p := pageOf(t, div(sp("50"), outer), 0, 194, 194, 330)
		wantRuns(t, "page 1", p[0], "18: 0-50 cccccc, 50-56 ff0000, 56-66 ffff00, 66-194 00ff00, 194-300 ffff00")
		wantRuns(t, "page 2", p[1], "18: 0-120 ff00ff, 120-130 ffff00, 130-136 ff0000, 136-300 ffffff")
	})
	t.Run("row", func(t *testing.T) {
		// A box split in a grid row: the cell beside it, stretched to the
		// row, goes on with its empty space and fills the page too (a
		// table's row and a flex line print the same in Chromium).
		row := div(Class("grid grid-cols-2"),
			div(Class("bg-[#0000ff]"), div(Class("border-4 border-[#00ff00] bg-[#00ffff]"), k("120"), k("120"), k("120"))),
			div(Class("bg-[#ffff00] text-[16px] leading-[20px]"), Text("x")))
		p := pageOf(t, div(sp("100"), row), 0, 300, 224, 468)
		wantRuns(t, "page 1", p[0], "2: 0-100 cccccc, 100-300 00ff00", "100: 0-100 cccccc, 100-104 00ff00, 104-224 ff00ff, 224-300 00ffff",
			"300: 0-100 cccccc, 100-300 ffff00")
		wantRuns(t, "page 2", p[1], "2: 0-244 00ff00, 244-300 ffffff", "100: 0-240 ff00ff, 240-244 00ff00, 244-300 ffffff",
			"300: 0-244 ffff00, 244-300 ffffff")
	})
	t.Run("forced break", func(t *testing.T) {
		p := pageOf(t, div(sp("50"), div(Class(box), k("60"), block("60", "bg-[#ff00ff] break-before-page"))), 0, 114, 114, 300)
		wantRuns(t, "page 1", p[0], "2: 0-50 cccccc, 50-300 00ff00", "200: 0-50 cccccc, 50-54 00ff00, 54-114 ff00ff, 114-300 0000ff")
		wantRuns(t, "page 2", p[1], "2: 0-64 00ff00, 64-300 ffffff", "200: 0-60 ff00ff, 60-64 00ff00, 64-300 ffffff")
	})
	t.Run("own height ends", func(t *testing.T) {
		// A box whose content ends on the page and whose height goes on
		// ends its fragment at its content box (its padding and border
		// go on whole): nothing fills the page below it.
		tall := div(Class("h-[200px] pb-[20px] border-b-4 border-[#ff0000] bg-[#8080ff]"), lines(1, ""))
		pages := paginate(t, 400, 285, div(sp("100"), tall, block("50", "bg-[#80ff80]")))
		wantCuts(t, pages, 0, 276, 276, 350)
		wantRuns(t, "page 1", rasterPage(pages[0], 400, 285), "200: 0-100 cccccc, 100-276 8080ff, 276-285 ffffff")
		wantRuns(t, "page 2", rasterPage(pages[1], 400, 285), "200: 0-20 8080ff, 20-24 ff0000, 24-74 80ff80, 74-285 ffffff")
	})
	t.Run("repeated footer", func(t *testing.T) {
		// A table in a card, whose rows do not break: the footer repeats
		// after the page's last row and the table's and the card's
		// fragments go on below it to the page's end. Chromium: a table
		// with a thead and a tfoot whose rows have break-inside: avoid, a
		// cyan background, in a card with a 6px border.
		cell := func(h, bg string) Node { return div(Class("h-[" + h + "px] bg-[" + bg + "]")) }
		kids := []Child{Class("grid bg-[#00ffff]"), div(Class("table-header-group"), div(Class("contents"), cell("30", "#ff8080")))}
		for i := range 10 {
			bg := "#0000ff"
			if i%2 == 1 {
				bg = "#00ff00"
			}
			kids = append(kids, div(Class("contents"), cell("50", bg)))
		}
		kids = append(kids, div(Class("table-footer-group"), div(Class("contents"), cell("22", "#ff80ff"))))
		p := pageOf(t, div(div(Class("border-[6px] border-[#ff0000]"), div(kids...))), 0, 236, 236, 436, 436, 564)
		wantRuns(t, "page 1", p[0], "2: 0-300 ff0000",
			"200: 0-6 ff0000, 6-36 ff8080, 36-86 0000ff, 86-136 00ff00, 136-186 0000ff, 186-236 00ff00, 236-258 ff80ff, 258-300 00ffff")
		wantRuns(t, "page 2", p[1], "2: 0-300 ff0000",
			"200: 0-30 ff8080, 30-80 0000ff, 80-130 00ff00, 130-180 0000ff, 180-230 00ff00, 230-252 ff80ff, 252-300 00ffff")
		wantRuns(t, "page 3", p[2], "2: 0-158 ff0000, 158-300 ffffff",
			"200: 0-30 ff8080, 30-80 0000ff, 80-130 00ff00, 130-152 ff80ff, 152-158 ff0000, 158-300 ffffff")
	})
	t.Run("shadow below the end", func(t *testing.T) {
		// The last page shows the ink of its boxes below the document's
		// end down to the end of its content area: the bottom of a
		// rounded box's shadow (Chromium: border-radius 20px, box-shadow
		// 0 0 0 8px, margin 0 20px; the anti-aliased rows of the curves
		// are not checked).
		root := div(sp("100"), div(Class(box+" mx-[20px] rounded-[20px] shadow-[0_0_0_8px_#ff0000]"), k("120"), k("120"), k("120")))
		p := pageOf(t, root, 0, 224, 224, 468)
		wantRuns(t, "page 1", p[0], "200: 0-91 cccccc, 92-100 ff0000, 100-104 00ff00, 104-224 ff00ff, 224-300 0000ff", "14: 0-100 cccccc, 100-107 ffffff, 110-300 ff0000")
		wantRuns(t, "page 2", p[1], "200: 0-240 ff00ff, 240-244 00ff00, 244-252 ff0000, 252-300 ffffff",
			"30: 0-240 ff00ff, 242-250 ff0000, 251-300 ffffff", "14: 0-234 ff0000, 237-300 ffffff")
	})
	t.Run("shadow below a page's end", func(t *testing.T) {
		// A box that ends a page other than the last has its ink below
		// the page's part painted too, down to the end of the content
		// area (Chromium: a box of 150px with box-shadow 0 0 0 8px, margin
		// 0 20px).
		root := div(sp("100"), div(Class(box+" mx-[20px] h-[150px] shadow-[0_0_0_8px_#ff0000]")), k("120"), k("50"))
		p := pageOf(t, root, 0, 250, 250, 420)
		wantRuns(t, "page 1", p[0], "200: 0-92 cccccc, 92-100 ff0000, 100-104 00ff00, 104-246 0000ff, 246-250 00ff00, 250-258 ff0000, 258-300 ffffff",
			"14: 0-92 cccccc, 92-258 ff0000, 258-300 ffffff")
		wantRuns(t, "page 2", p[1], "200: 0-170 ff00ff, 170-300 ffffff", "14: 0-170 ff00ff, 170-300 ffffff")
	})
	t.Run("outline", func(t *testing.T) {
		// A split box's outline goes around each of its fragments,
		// closed, the fragments stitched together around the page's own:
		// page 1 shows the top edge of the second fragment's outline at
		// its end, page 2 the bottom edge of the first's at its top
		// (Chromium: outline 6px solid, outline-offset 2px, margin 0 20px).
		root := div(sp("100"), div(Class(box+" mx-[20px] outline-6 outline-offset-2 outline-[#ff0000]"), k("120"), k("120"), k("120")))
		p := pageOf(t, root, 0, 224, 224, 468)
		wantRuns(t, "page 1", p[0], "13: 0-92 cccccc, 92-300 ff0000", "16: 0-92 cccccc, 92-300 ff0000",
			"19: 0-92 cccccc, 92-98 ff0000, 98-100 cccccc, 100-292 ffffff, 292-298 ff0000, 298-300 ffffff",
			"200: 0-92 cccccc, 92-98 ff0000, 98-100 cccccc, 100-104 00ff00, 104-224 ff00ff, 224-292 0000ff, 292-298 ff0000, 298-300 0000ff")
		wantRuns(t, "page 2", p[1], "13: 0-252 ff0000, 252-300 ffffff", "16: 0-252 ff0000, 252-300 ffffff",
			"19: 0-2 ffffff, 2-8 ff0000, 8-246 ffffff, 246-252 ff0000, 252-300 ffffff",
			"200: 0-2 ff00ff, 2-8 ff0000, 8-240 ff00ff, 240-244 00ff00, 244-246 ffffff, 246-252 ff0000, 252-300 ffffff")
	})
	t.Run("rounded", func(t *testing.T) {
		// Corners only at the box's real ends: a fragment's background,
		// border, shadow, mask and overflow clip are square where it is
		// split, but its outline has the box's corners on every fragment,
		// the next one's top edge below page 1 and the one before's bottom
		// edge above page 2 (Chromium: border-radius 30px, outline 6px
		// solid, outline-offset 2px, margin 0 20px, children of 120px half
		// as wide; the anti-aliased rows of the curves are not checked).
		round := box + " mx-[20px] rounded-[30px]"
		kh := func() Node { return block("120", "w-1/2 bg-[#ff00ff]") }
		for _, c := range []struct{ extra, page1, page2 string }{
			{"", "26: 104-224 ff00ff, 224-300 0000ff", "26: 0-240 ff00ff, 240-300 ffffff"},
			{"shadow-[0_0_0_8px_#ff0000]", "18: 110-300 ff0000", "18: 0-234 ff0000, 236-300 ffffff"},
			// The mask clips the children to its corners.
			{"mask-[linear-gradient(#000,#000)]", "26: 100-110 ffffff, 112-224 ff00ff, 224-300 0000ff", "26: 0-232 ff00ff, 234-300 ffffff"},
		} {
			p := pageOf(t, div(sp("100"), div(Class(round+" "+c.extra), kh(), kh(), kh())), 0, 224, 224, 468)
			wantRuns(t, "page 1 "+c.extra, p[0], "22: 120-300 00ff00", c.page1)
			wantRuns(t, "page 2 "+c.extra, p[1], "22: 0-224 00ff00", c.page2)
		}
		clip := div(Class(round+" overflow-hidden"), block("120", "bg-[#ff00ff]"), block("120", "bg-[#ff00ff]"), block("120", "bg-[#ff00ff]"))
		p := pageOf(t, div(sp("100"), clip), 0, 224, 224, 468)
		wantRuns(t, "page 1 clip", p[0], "26: 113-117 00ff00, 120-224 ff00ff, 224-300 0000ff")
		wantRuns(t, "page 2 clip", p[1], "26: 0-224 ff00ff, 227-231 00ff00, 234-300 ffffff")
		outline := div(Class(round+" outline-6 outline-offset-2 outline-[#ff0000]"), kh(), kh(), kh())
		p = pageOf(t, div(sp("100"), outline), 0, 224, 224, 468)
		wantRuns(t, "page 1 outline", p[0], "18: 110-122 ff0000, 131-269 ffffff, 278-290 ff0000, 292-300 ffffff",
			"22: 120-285 00ff00, 288-295 ff0000, 297-299 00ff00", "200: 92-98 ff0000, 104-291 0000ff, 292-298 ff0000, 298-300 0000ff")
		wantRuns(t, "page 2 outline", p[1], "18: 10-22 ff0000, 31-213 ffffff, 222-234 ff0000, 236-300 ffffff",
			"22: 5-12 ff0000, 15-224 00ff00, 232-239 ff0000, 241-300 ffffff", "200: 2-8 ff0000, 8-239 0000ff, 240-244 00ff00, 246-252 ff0000")
	})
	t.Run("opacity", func(t *testing.T) {
		// The fragment is painted with the box's effects: half its
		// opacity. (Chromium's PDF anti-aliases the edges of the layer
		// at y 99 and 103, which are not checked.)
		p := pageOf(t, div(sp("100"), div(Class(box+" opacity-50"), k("120"), k("120"), k("120"))), 0, 224, 224, 468)
		wantRuns(t, "page 1", p[0], "200: 104-224 ff7fff, 224-300 7f7fff")
		wantRuns(t, "page 2", p[1], "200: 0-240 ff7fff, 240-244 7fff7f, 244-300 ffffff")
	})
}

func TestPrintSplitMask(t *testing.T) {
	// A split box's mask is positioned in each of its fragments, not in
	// the fragments stitched together: half of each fragment shows
	// (Chromium: mask-image linear-gradient(#000 50%, transparent 50%) on
	// a box with five children of 120px with break-inside: avoid, half its
	// width; the anti-aliased row at each edge is not checked).
	k := block("120", "w-1/2 bg-[#ff00ff]")
	box := div(Class("bg-[#0000ff] mask-[linear-gradient(#000_50%,transparent_50%)]"), k, k, k, k, k)
	pages := paginate(t, 400, 300, div(block("100", "bg-[#cccccc]"), box))
	wantCuts(t, pages, 0, 220, 220, 460, 460, 700)
	wantRuns(t, "page 1", rasterPage(pages[0], 400, 300), "100: 0-99 cccccc, 100-200 ff00ff, 201-300 ffffff", "300: 0-99 cccccc, 100-200 0000ff, 201-300 ffffff")
	wantRuns(t, "page 2", rasterPage(pages[1], 400, 300), "100: 0-150 ff00ff, 151-300 ffffff", "300: 0-150 0000ff, 151-300 ffffff")
	wantRuns(t, "page 3", rasterPage(pages[2], 400, 300), "100: 0-120 ff00ff, 121-300 ffffff", "300: 0-120 0000ff, 121-300 ffffff")
}

func TestPrintSplitClipPath(t *testing.T) {
	// A split box's clip path is resolved in each of its fragments, as
	// Chromium resolves it: the reference box is as wide as the box, starts
	// at the fragment's top and is as tall as the fragments stitched
	// together (200+240), so an inset from the top clips every fragment
	// and one from the bottom reaches below a short fragment (Chromium:
	// a box with three children of 120px with break-inside: avoid, half its
	// width; the anti-aliased rows at each edge are not checked).
	k := func() Node { return block("120", "w-1/2 bg-[#ff00ff]") }
	split := func(clip string) []*image.RGBA {
		box := div(Class("mx-[20px] bg-[#0000ff] [clip-path:"+clip+"]"), k(), k(), k())
		pages := paginate(t, 400, 300, div(block("100", "bg-[#cccccc]"), box, block("50", "bg-[#000000]")))
		wantCuts(t, pages, 0, 220, 220, 510)
		return []*image.RGBA{rasterPage(pages[0], 400, 300), rasterPage(pages[1], 400, 300)}
	}
	p := split("inset(20px_10px_20px_10px)")
	wantRuns(t, "page 1", p[0], "25: 0-100 cccccc, 100-300 ffffff", "50: 0-100 cccccc, 100-119 ffffff, 120-220 ff00ff, 220-300 0000ff",
		"250: 0-100 cccccc, 100-119 ffffff, 120-300 0000ff")
	wantRuns(t, "page 2", p[1], "25: 0-240 ffffff, 240-290 000000", "50: 0-19 ffffff, 20-240 ff00ff, 240-290 000000", "250: 0-19 ffffff, 20-240 0000ff, 240-290 000000")
	p = split("inset(250px_0_0_0)")
	wantRuns(t, "page 1", p[0], "50: 0-100 cccccc, 100-300 ffffff")
	wantRuns(t, "page 2", p[1], "50: 0-240 ffffff, 240-290 000000")
	// circle(150px at 50% 200px): centered 200px below each fragment's top.
	p = split("circle(150px_at_50%_200px)")
	wantRuns(t, "page 1", p[0], "150: 0-100 cccccc, 100-158 ffffff, 159-220 ff00ff, 220-300 0000ff", "250: 0-100 cccccc, 100-158 ffffff, 159-300 0000ff")
	wantRuns(t, "page 2", p[1], "150: 0-58 ffffff, 59-240 ff00ff, 240-290 000000", "250: 0-58 ffffff, 59-240 0000ff, 240-290 000000")
}

func TestPrintRepeatedHeaderInSplitEffects(t *testing.T) {
	// The fragment of a box around a table starts at the page's top, above
	// the repeated header, and goes on below the repeated footer, as
	// Chromium lays it out: its mask and clip path are in the page's own
	// fragment over the repeated rows too, and the fragments stitched
	// together, which a clip path and a background are as tall as, count
	// them. Chromium: a table whose rows (a thead of 40px, ten of 50px, a
	// tfoot of 30px) have break-inside: avoid, in the box with the effect
	// (its anti-aliased rows at each edge are not checked).
	cell := func(h, bg string) Node { return div(Class("contents"), block(h, "bg-["+bg+"]")) }
	table := func(foot bool) Node {
		kids := []Child{Class("grid"), div(Class("table-header-group"), cell("40", "#ff8080"))}
		for i := range 10 {
			kids = append(kids, cell("50", []string{"#0000ff", "#00ff00"}[i%2]))
		}
		if foot {
			kids = append(kids, div(Class("table-footer-group"), cell("30", "#ff80ff")))
		}
		return div(kids...)
	}
	sp, black := block("50", "bg-[#cccccc]"), block("50", "bg-[#000000]")
	check := func(what string, root Node, pages ...[]string) {
		t.Helper()
		got := paginate(t, 400, 300, root)
		if len(got) != len(pages) {
			t.Fatalf("%s: %d pages, want %d", what, len(got), len(pages))
		}
		for i, cols := range pages {
			wantRuns(t, fmt.Sprintf("%s, page %d", what, i+1), rasterPage(got[i], 400, 300), cols...)
		}
	}
	mask := "mask-[linear-gradient(#000_20px,transparent_20px,transparent_60px,#000_60px)]"
	check("mask", div(sp, div(Class(mask), table(false)), black),
		[]string{"200: 0-49 cccccc, 50-70 ff8080, 71-110 ffffff, 111-139 0000ff, 140-189 00ff00"},
		[]string{"200: 0-20 ff8080, 21-60 ffffff, 61-89 0000ff, 90-139 00ff00"},
		[]string{"200: 0-20 ff8080, 21-60 ffffff, 61-90 00ff00, 90-140 000000, 140-300 ffffff"})
	check("mask from the bottom", div(sp, div(Class("mask-[linear-gradient(to_top,#000_10px,transparent_10px,transparent_50px,#000_50px)]"), table(true)), black),
		[]string{"200: 50-89 ff8080, 90-139 0000ff, 190-239 0000ff, 240-250 ff80ff, 251-300 ffffff"},
		[]string{"200: 0-39 ff8080, 40-89 00ff00, 190-239 0000ff, 240-250 ff80ff, 251-300 ffffff"},
		[]string{"200: 0-39 ff8080, 140-170 00ff00, 171-210 ffffff, 211-220 ff80ff, 220-270 000000"})
	check("clip path", div(sp, div(Class("[clip-path:circle(150px_at_50%_120px)]"), table(false)), black),
		[]string{"100: 0-50 cccccc, 50-57 ffffff, 59-90 ff8080, 90-140 0000ff, 240-281 00ff00, 283-300 ffffff"},
		[]string{"100: 0-7 ffffff, 9-40 ff8080, 40-90 0000ff, 190-231 00ff00, 233-300 ffffff", "200: 240-270 0000ff, 270-300 ffffff"},
		[]string{"100: 0-7 ffffff, 9-40 ff8080, 40-90 00ff00, 90-140 000000"})
	g4 := "bg-linear-[#ff0000_25%,#00ff00_25%,#00ff00_50%,#0000ff_50%,#0000ff_75%,#ffff00_75%]"
	check("gradient", div(sp, div(Class("px-[20px] "+g4), table(false)), black),
		[]string{"10: 0-49 cccccc, 50-210 ff0000, 211-300 00ff00"},
		[]string{"10: 0-70 00ff00, 71-230 0000ff, 231-300 ffff00"},
		[]string{"10: 0-90 ffff00, 90-140 000000, 140-300 ffffff"})
	// The table in an item of a row, whose container has the mask.
	k := block("120", "bg-[#ff00ff]")
	check("row", div(sp, div(Class("flex items-start "+mask), div(Class("flex-1"), table(false)), div(Class("flex-1"), k, k, k, k)), black),
		[]string{"100: 50-70 ff8080, 71-110 ffffff, 111-139 0000ff", "300: 50-70 ff00ff, 71-110 ffffff, 111-290 ff00ff"},
		[]string{"100: 0-20 ff8080, 21-60 ffffff, 61-89 0000ff", "300: 0-20 ff00ff, 21-60 ffffff, 61-240 ff00ff, 240-300 ffffff"},
		[]string{"100: 0-20 ff8080, 21-60 ffffff, 61-90 00ff00, 90-140 000000", "300: 0-90 ffffff, 90-140 000000"})
}

func TestPrintStitchedBackgrounds(t *testing.T) {
	// The background image of a box split across pages (a gradient here)
	// is positioned in the box its fragments make stitched together, as
	// Chromium paints box-decoration-break: slice: as tall as its
	// fragments, the room each one fills below its page's part included,
	// the margins dropped at the breaks not. Its origin box starts at the
	// stitched box's top on every fragment but the first and ends at its
	// bottom on every one but the last (a fragment has no border or
	// padding where it is split). The runs are those of Chromium 159's
	// PDF (@page of 400x300px, no margins; children of 120px with
	// break-inside: avoid, half as wide as the box) rasterized at 96 dpi by
	// pdftoppm, without the anti-aliased row at each color stop; the
	// shadings in its PDF start at 100, -200 and -500 on the three pages
	// and are 740px tall in the first case, not the 600px laid out.
	sp := func(h string) Node { return block(h, "bg-[#cccccc]") }
	k := func(h string, classes ...string) Node {
		return block(h, append([]string{"w-1/2 bg-[#ff00ff]"}, classes...)...)
	}
	// Four bands of a quarter of the box each.
	g4 := "bg-linear-[#ff0000_25%,#00ff00_25%,#00ff00_50%,#0000ff_50%,#0000ff_75%,#ffff00_75%]"
	pagesOf := func(t *testing.T, root Node, cuts ...float32) []*image.RGBA {
		t.Helper()
		pages := paginate(t, 400, 300, root)
		wantCuts(t, pages, cuts...)
		var out []*image.RGBA
		for _, pg := range pages {
			out = append(out, rasterPage(pg, 400, 300))
		}
		return out
	}
	t.Run("three pages", func(t *testing.T) {
		p := pagesOf(t, div(sp("100"), div(Class(g4), k("120"), k("120"), k("120"), k("120"), k("120"))), 0, 220, 220, 460, 460, 700)
		wantRuns(t, "page 1", p[0], "300: 0-99 cccccc, 100-285 ff0000, 286-300 00ff00", "100: 100-220 ff00ff, 220-285 ff0000, 286-300 00ff00")
		wantRuns(t, "page 2", p[1], "300: 0-170 00ff00, 171-300 0000ff")
		wantRuns(t, "page 3", p[2], "300: 0-55 0000ff, 56-240 ffff00, 240-300 ffffff")
	})
	t.Run("margins dropped", func(t *testing.T) {
		// Chromium: the box is a flow-root, so that the last child's
		// margin stays in it, as Tela lays it out.
		kids := []Child{Class(g4)}
		for range 4 {
			kids = append(kids, k("100", "mb-[30px]"))
		}
		p := pagesOf(t, div(sp("100"), div(kids...)), 0, 200, 230, 460, 490, 620)
		wantRuns(t, "page 1", p[0], "300: 0-99 cccccc, 100-257 ff0000, 258-300 00ff00")
		wantRuns(t, "page 2", p[1], "300: 0-115 00ff00, 116-272 0000ff, 273-300 ffff00")
		wantRuns(t, "page 3", p[2], "300: 0-130 ffff00, 130-300 ffffff")
	})
	half := "bg-linear-[#ff0000_50%,#0000ff_50%]"
	t.Run("padding box", func(t *testing.T) {
		box := div(Class("border-[6px] border-[#000000] p-[10px] bg-clip-padding "+half), k("120"), k("120"), k("120"))
		p := pagesOf(t, div(sp("100"), box), 0, 236, 236, 492)
		wantRuns(t, "page 1", p[0], "300: 0-100 cccccc, 100-106 000000, 106-300 ff0000")
		wantRuns(t, "page 2", p[1], "300: 0-25 ff0000, 26-250 0000ff, 250-256 000000, 256-300 ffffff")
	})
	t.Run("content box", func(t *testing.T) {
		box := div(Class("border-[6px] border-[#000000] p-[10px] bg-clip-content bg-origin-content "+half), k("120"), k("120"), k("120"))
		p := pagesOf(t, div(sp("100"), box), 0, 236, 236, 492)
		// Chromium's PDF fills the content box from 116 (pdftoppm
		// colors row 115 too).
		wantRuns(t, "page 1", p[0], "300: 0-100 cccccc, 100-106 000000, 106-115 ffffff, 116-300 ff0000")
		wantRuns(t, "page 2", p[1], "300: 0-20 ff0000, 21-240 0000ff, 240-250 ffffff, 250-256 000000, 256-300 ffffff")
	})
}

func TestPrintRowWithMonolithicItem(t *testing.T) {
	// A flex row whose item beside a split column is monolithic and does
	// not fit the page goes on whole to the next page, as Chromium moves
	// it (its item: a box of 240px with overflow: hidden and contain:
	// size; here an empty box); there the column breaks on its own again.
	// Runs of Chromium 159's PDF as in TestPrintSlicesDecorations.
	k := func() Node { return block("120", "bg-[#ff00ff]") }
	row := div(Class("flex items-start"), div(Class("flex-1 bg-[#0000ff]"), k(), k(), k()), div(Class("flex-1 h-[240px] bg-[#ffff00]")))
	pages := paginate(t, 400, 300, div(block("100", "bg-[#cccccc]"), row))
	wantCuts(t, pages, 0, 100, 100, 400, 340, 460)
	wantRuns(t, "page 1", rasterPage(pages[0], 400, 300), "100: 0-100 cccccc, 100-300 ffffff", "300: 0-100 cccccc, 100-300 ffffff")
	wantRuns(t, "page 2", rasterPage(pages[1], 400, 300), "100: 0-240 ff00ff, 240-300 0000ff", "300: 0-240 ffff00, 240-300 ffffff")
	wantRuns(t, "page 3", rasterPage(pages[2], 400, 300), "100: 0-120 ff00ff, 120-300 ffffff", "300: 0-300 ffffff")
}

func TestPrintDeepRows(t *testing.T) {
	// Each row is cut once on a page, also when no item may break on it: a
	// second cut of it would double the work at every level of nested rows.
	n := block("700", "bg-[#0000ff]")
	for range 40 {
		n = div(Class("flex items-start"), div(Class("flex-1"), n), block("20", "w-px"))
	}
	wantCuts(t, paginate(t, 400, 300, div(block("20"), n)), 0, 20, 20, 320, 320, 620, 620, 720)
}

func TestPrintParallelFlows(t *testing.T) {
	// The items of a flex line or a grid row that go on past a page's end
	// break each on its own, as Chromium breaks them (parallel flows, CSS
	// Fragmentation 3): an item that ends on the page leaves the rest of
	// its column empty, an item that goes on breaks where it may, and on
	// the next page what follows the row starts below the tallest rest.
	// Runs of Chromium 159's PDF as in TestPrintSlicesDecorations (the
	// lines: sans-serif 16px/20px, the color of their box; a box with a
	// line and a height of its own breaks after the line, as an empty box
	// of that height in Chromium).
	k := func() Node { return block("120", "bg-[#ff00ff]") }
	sp := block("100", "bg-[#cccccc]")
	left := func(n int, classes string) Node {
		kids := []Child{Class(classes + " bg-[#0000ff]")}
		for range n {
			kids = append(kids, k())
		}
		return div(kids...)
	}
	text := func(n int, classes string) Node { return lines(n, classes+" bg-[#ffff00] text-[#ffff00]") }
	line240 := func(classes string) Node {
		return div(Class(classes+" h-[240px] bg-[#ffff00] text-[#ffff00] text-[16px] leading-[20px]"), Text("x"))
	}
	green := block("50", "bg-[#00ff00]")
	pagesOf := func(t *testing.T, root Node) []*image.RGBA {
		t.Helper()
		pages := paginate(t, 400, 300, root)
		var out []*image.RGBA
		for _, pg := range pages {
			out = append(out, rasterPage(pg, 400, 300))
		}
		return out
	}
	want := func(t *testing.T, p []*image.RGBA, pages ...[]string) {
		t.Helper()
		if len(p) != len(pages) {
			t.Fatalf("%d pages, want %d", len(p), len(pages))
		}
		for i, cols := range pages {
			wantRuns(t, fmt.Sprintf("page %d", i+1), p[i], cols...)
		}
	}
	flex, grid := "flex items-start", "grid grid-cols-2 items-start"
	for _, c := range []struct{ name, row, item string }{{"flex", flex, "flex-1"}, {"grid", grid, ""}} {
		t.Run("item ends on the page/"+c.name, func(t *testing.T) {
			p := pagesOf(t, div(sp, div(Class(c.row), left(3, c.item), text(7, c.item))))
			want(t, p,
				[]string{"100: 0-100 cccccc, 100-220 ff00ff, 220-300 0000ff", "300: 0-100 cccccc, 100-240 ffff00, 240-300 ffffff"},
				[]string{"100: 0-240 ff00ff, 240-300 ffffff", "300: 0-300 ffffff"})
		})
		t.Run("both break/"+c.name, func(t *testing.T) {
			p := pagesOf(t, div(sp, div(Class(c.row), left(3, c.item), line240(c.item))))
			want(t, p,
				[]string{"100: 0-100 cccccc, 100-220 ff00ff, 220-300 0000ff", "300: 0-100 cccccc, 100-300 ffff00"},
				[]string{"100: 0-240 ff00ff, 240-300 ffffff", "300: 0-40 ffff00, 40-300 ffffff"})
		})
	}
	t.Run("monolithic item ends on the page", func(t *testing.T) {
		p := pagesOf(t, div(sp, div(Class(flex), left(3, "flex-1"), block("130", "flex-1 bg-[#ffff00]"))))
		want(t, p,
			[]string{"100: 0-100 cccccc, 100-220 ff00ff, 220-300 0000ff", "300: 0-100 cccccc, 100-230 ffff00, 230-300 ffffff"},
			[]string{"100: 0-240 ff00ff, 240-300 ffffff", "300: 0-300 ffffff"})
	})
	t.Run("lines", func(t *testing.T) {
		p := pagesOf(t, div(sp, div(Class(flex), left(3, "flex-1"), text(12, "flex-1"))))
		want(t, p,
			[]string{"100: 0-100 cccccc, 100-220 ff00ff, 220-300 0000ff", "300: 0-100 cccccc, 100-300 ffff00"},
			[]string{"100: 0-240 ff00ff, 240-300 ffffff", "300: 0-40 ffff00, 40-300 ffffff"})
	})
	t.Run("blocks", func(t *testing.T) {
		// The item breaks between its blocks and its fragment fills the
		// page below the break.
		b := func() Node { return block("80", "border-t-2 border-[#000000] bg-[#ffff00]") }
		p := pagesOf(t, div(sp, div(Class(flex), left(3, "flex-1"), div(Class("flex-1 bg-[#ffff00]"), b(), b(), b()))))
		want(t, p,
			[]string{"300: 0-100 cccccc, 100-102 000000, 102-180 ffff00, 180-182 000000, 182-300 ffff00"},
			[]string{"300: 0-2 000000, 2-80 ffff00, 80-300 ffffff"})
	})
	t.Run("after the row", func(t *testing.T) {
		// What follows the row starts below its tallest rest.
		p := pagesOf(t, div(sp, div(Class(flex), left(3, "flex-1"), line240("flex-1")), green))
		want(t, p,
			[]string{"100: 0-100 cccccc, 100-220 ff00ff, 220-300 0000ff", "300: 0-100 cccccc, 100-300 ffff00"},
			[]string{"100: 0-240 ff00ff, 240-290 00ff00, 290-300 ffffff", "300: 0-40 ffff00, 40-240 ffffff, 240-290 00ff00, 290-300 ffffff"})
		p = pagesOf(t, div(sp, div(Class(flex), left(2, "flex-1"), text(16, "flex-1")), green))
		want(t, p,
			[]string{"100: 0-100 cccccc, 100-220 ff00ff, 220-300 0000ff", "300: 0-100 cccccc, 100-300 ffff00"},
			[]string{"100: 0-120 ff00ff, 120-170 00ff00, 170-300 ffffff", "300: 0-120 ffff00, 120-170 00ff00, 170-300 ffffff"})
	})
	t.Run("container", func(t *testing.T) {
		// The row's container, with padding and a background, has a
		// fragment as tall as the rests and its bottom padding.
		row := div(Class(flex+" p-[10px] bg-[#808080]"), left(3, "flex-1"), text(12, "flex-1"))
		p := pagesOf(t, div(sp, row, green))
		want(t, p,
			[]string{"5: 0-100 cccccc, 100-300 808080", "50: 0-100 cccccc, 100-110 808080, 110-230 ff00ff, 230-300 0000ff",
				"300: 0-100 cccccc, 100-110 808080, 110-300 ffff00"},
			[]string{"5: 0-250 808080, 250-300 00ff00", "50: 0-240 ff00ff, 240-250 808080, 250-300 00ff00",
				"300: 0-60 ffff00, 60-250 808080, 250-300 00ff00"})
	})
	t.Run("container decorations", func(t *testing.T) {
		// A gradient of the row's container (or of an ancestor of it)
		// behind items whose rests differ spans the strips as one, where
		// the row's fragment is: on page 2 the right item's rest is 40px,
		// the left one's 240, and the stitched box is 200+240 tall (stops
		// at 110, 220 and 330; Chromium's anti-aliased rows at the stops
		// are not checked).
		g4 := "bg-linear-[#ff0000_25%,#00ff00_25%,#00ff00_50%,#0000ff_50%,#0000ff_75%,#ffff00_75%]"
		kh := func() Node { return block("120", "w-1/2 bg-[#ff00ff]") }
		e240 := func(classes string) Node {
			return div(Class(classes+" h-[240px] text-transparent text-[16px] leading-[20px]"), Text("x"))
		}
		black := block("50", "bg-[#000000]")
		page1 := []string{"50: 0-99 cccccc, 100-220 ff00ff, 220-300 00ff00", "150: 0-99 cccccc, 100-210 ff0000, 211-300 00ff00",
			"350: 0-99 cccccc, 100-210 ff0000, 211-300 00ff00"}
		rest := "0-20 00ff00, 21-130 0000ff, 131-240 ffff00, 240-290 000000, 290-300 ffffff"
		page2 := []string{"50: 0-240 ff00ff, 240-290 000000, 290-300 ffffff", "150: " + rest, "250: " + rest, "350: " + rest}
		for _, root := range []Node{
			div(sp, div(Class(flex+" "+g4), div(Class("flex-1"), kh(), kh(), kh()), e240("flex-1")), black),
			div(sp, div(Class(grid+" "+g4), div(kh(), kh(), kh()), e240("")), black),
			div(sp, div(Class("px-[10px] "+g4), div(Class(flex), div(Class("flex-1"), kh(), kh(), kh()), e240("flex-1"))), black),
		} {
			want(t, pagesOf(t, root), page1, page2)
		}
		// With padding: 200+250 tall.
		rest = "0-25 00ff00, 26-137 0000ff, 138-250 ffff00, 250-300 000000"
		want(t, pagesOf(t, div(sp, div(Class(flex+" p-[10px] "+g4), div(Class("flex-1"), kh(), kh(), kh()), e240("flex-1")), black)),
			[]string{"50: 0-99 cccccc, 100-110 ff0000, 110-230 ff00ff, 230-300 00ff00", "150: 0-99 cccccc, 100-212 ff0000, 213-300 00ff00"},
			[]string{"50: 0-240 ff00ff, 240-250 ffff00, 250-300 000000", "150: " + rest, "250: " + rest, "350: " + rest})
		// The item around a nested row, on a page where the outer row goes
		// on and breaks again (an item of six blocks of 120px beside it).
		var six []Child
		for range 6 {
			six = append(six, block("120", "bg-[#00ffff]"))
		}
		inner := div(Class(flex), div(Class("flex-1"), kh(), kh(), kh()), e240("flex-1"))
		rest = "0-20 00ff00, 21-130 0000ff, 131-240 ffff00, 240-300 ffffff"
		want(t, pagesOf(t, div(sp, div(Class(flex), div(Class("flex-[2] "+g4), inner), div(append([]Child{Class("flex-1")}, six...)...)), black)),
			[]string{"100: 0-99 cccccc, 100-210 ff0000, 211-300 00ff00", "300: 0-100 cccccc, 100-220 00ffff, 220-300 ffffff"},
			[]string{"30: 0-240 ff00ff, 240-300 ffffff", "100: " + rest, "230: " + rest, "300: 0-240 00ffff, 240-300 ffffff"},
			[]string{"100: 0-300 ffffff", "300: 0-240 00ffff, 240-300 ffffff"},
			[]string{"100: 0-120 ffffff, 120-170 000000, 170-300 ffffff", "300: 0-120 00ffff, 120-170 000000, 170-300 ffffff"})
		// A color and a bottom border: at the end of the row's fragment.
		rest = "0-240 808080, 240-246 ff0000, 246-276 000000, 276-300 ffffff"
		want(t, pagesOf(t, div(sp, div(Class(flex+" bg-[#808080] border-b-[6px] border-[#ff0000]"), div(Class("flex-1"), kh(), kh(), kh()), e240("flex-1")),
			block("30", "bg-[#000000]"))),
			[]string{"50: 0-100 cccccc, 100-220 ff00ff, 220-300 808080", "300: 0-100 cccccc, 100-300 808080"},
			[]string{"50: 0-240 ff00ff, 240-246 ff0000, 246-276 000000, 276-300 ffffff", "150: " + rest, "300: " + rest})
		// An outline goes around the row's fragment, in every strip, and
		// over the box after the row (its outline root paints it after
		// its in-flow content, as Chromium does: paint.go, "Outlines").
		want(t, pagesOf(t, div(sp, div(Class("mx-[20px] "+flex+" rounded-[20px] outline-4 outline-[#ff0000] bg-[#808080]"),
			div(Class("flex-1"), kh(), kh(), kh()), e240("flex-1")), black)),
			[]string{"100: 0-95 cccccc, 96-100 ff0000, 100-220 ff00ff, 220-295 808080, 296-300 ff0000", "300: 0-95 cccccc, 96-100 ff0000, 100-295 808080, 296-300 ff0000"},
			[]string{"100: 0-4 ff0000, 4-239 ff00ff, 240-244 ff0000, 244-290 000000", "300: 0-4 ff0000, 4-239 808080, 240-244 ff0000, 244-290 000000"})
	})
	t.Run("container effects", func(t *testing.T) {
		// The effects of the row's container (or of an ancestor of it) are
		// where the row's fragment is in every strip, as Chromium applies
		// them to the container's fragment on each page: on page 2 the
		// right item's rest is 40px, the left one's 240. A mask is
		// positioned in each fragment of the container, transparent from
		// 20px to 60px below its top; a clip path's reference box is each
		// fragment's top with the height of the fragments stitched
		// together (200+240); an overflow clip has its corners at the
		// container's ends. (Chromium's anti-aliased rows at the edges are
		// not checked.)
		kh := func() Node { return block("120", "w-1/2 bg-[#ff00ff]") }
		e240 := func() Node {
			return div(Class("flex-1 h-[240px] bg-[#ffff00] text-transparent text-[16px] leading-[20px]"), Text("x"))
		}
		left := func() Node { return div(Class("flex-1"), kh(), kh(), kh()) }
		black := block("50", "bg-[#000000]")
		mask := "mask-[linear-gradient(#000_20px,transparent_20px,transparent_60px,#000_60px)]"
		page1 := []string{"50: 0-99 cccccc, 100-120 ff00ff, 121-160 ffffff, 161-220 ff00ff, 220-300 808080",
			"150: 0-99 cccccc, 100-120 808080, 121-160 ffffff, 161-300 808080", "250: 0-99 cccccc, 100-120 ffff00, 121-160 ffffff, 161-300 ffff00"}
		page2 := []string{"50: 0-20 ff00ff, 21-60 ffffff, 61-240 ff00ff, 240-290 000000", "150: 0-20 808080, 21-60 ffffff, 61-240 808080, 240-290 000000",
			"250: 0-20 ffff00, 21-60 ffffff, 61-240 808080, 240-290 000000", "350: 0-20 ffff00, 21-60 ffffff, 61-240 808080, 240-290 000000"}
		for _, root := range []Node{
			div(sp, div(Class(flex+" bg-[#808080] "+mask), left(), e240()), black),
			div(sp, div(Class("px-[10px] bg-[#808080] "+mask), div(Class(flex), left(), e240())), black),
		} {
			want(t, pagesOf(t, root), page1, page2)
		}
		want(t, pagesOf(t, div(sp, div(Class(flex+" bg-[#808080] [clip-path:inset(20px_10px_20px_10px)]"), left(), e240()), black)),
			[]string{"50: 0-100 cccccc, 100-119 ffffff, 120-220 ff00ff, 220-300 808080", "250: 0-100 cccccc, 100-119 ffffff, 120-300 ffff00", "395: 0-100 cccccc, 100-300 ffffff"},
			[]string{"50: 0-19 ffffff, 20-240 ff00ff, 240-290 000000", "250: 0-19 ffffff, 20-40 ffff00, 40-240 808080, 240-290 000000", "395: 0-240 ffffff, 240-290 000000"})
		want(t, pagesOf(t, div(sp, div(Class(flex+" bg-[#808080] [clip-path:inset(0_0_210px_0)]"), left(), e240()), black)),
			[]string{"150: 0-100 cccccc, 100-300 808080", "250: 0-100 cccccc, 100-300 ffff00"},
			[]string{"150: 0-230 808080, 230-240 ffffff, 240-290 000000", "250: 0-40 ffff00, 40-230 808080, 230-240 ffffff, 240-290 000000"})
		// An item stretched to the row, whose rest is shorter than the
		// row's fragment, under the container's rounded overflow clip: one
		// pair of corners, at the end of the row's fragment.
		want(t, pagesOf(t, div(sp, div(Class("flex mx-[10px] rounded-[60px] overflow-hidden bg-[#808080]"), left(), text(12, "flex-1")), black)),
			[]string{"20: 0-100 cccccc, 100-125 ffffff, 127-220 ff00ff, 220-300 808080", "388: 0-100 cccccc, 100-144 ffffff, 149-300 ffff00"},
			[]string{"20: 0-213 ff00ff, 215-240 ffffff, 240-290 000000", "380: 0-211 ffff00, 214-240 ffffff, 240-290 000000",
				"388: 0-191 ffff00, 196-240 ffffff, 240-290 000000"})
		// The item around a nested row: its clip path in each of its
		// fragments, at the outer row's shift beside six blocks of 120px.
		var six []Child
		for range 6 {
			six = append(six, block("120", "bg-[#00ffff]"))
		}
		inner := div(Class(flex), left(), e240())
		want(t, pagesOf(t, div(sp, div(Class(flex), div(Class("flex-[2] bg-[#808080] [clip-path:inset(20px_10px_20px_10px)]"), inner),
			div(append([]Child{Class("flex-1")}, six...)...)), black)),
			[]string{"30: 0-100 cccccc, 100-119 ffffff, 120-220 ff00ff, 220-300 808080", "200: 0-100 cccccc, 100-119 ffffff, 120-300 ffff00",
				"300: 0-100 cccccc, 100-220 00ffff, 220-300 ffffff"},
			[]string{"30: 0-19 ffffff, 20-240 ff00ff, 240-300 ffffff", "200: 0-19 ffffff, 20-40 ffff00, 40-240 808080, 240-300 ffffff", "300: 0-240 00ffff, 240-300 ffffff"},
			[]string{"100: 0-300 ffffff", "300: 0-240 00ffff, 240-300 ffffff"},
			[]string{"100: 0-120 ffffff, 120-170 000000, 170-300 ffffff", "300: 0-120 00ffff, 120-170 000000, 170-300 ffffff"})
	})
	t.Run("forced break in an item", func(t *testing.T) {
		// A forced break inside an item breaks the row at the page's end
		// even when the row fits the page: the other items go on to their
		// ends.
		item := div(Class("flex-1 bg-[#0000ff]"), block("40", "bg-[#ff00ff]"), block("40", "bg-[#ff00ff] break-before-page"))
		p := pagesOf(t, div(sp, div(Class(flex), item, text(5, "flex-1")), block("30", "bg-[#00ff00]")))
		want(t, p,
			[]string{"100: 0-100 cccccc, 100-140 ff00ff, 140-300 0000ff", "300: 0-100 cccccc, 100-200 ffff00, 200-300 ffffff"},
			[]string{"100: 0-40 ff00ff, 40-70 00ff00, 70-300 ffffff", "300: 0-40 ffffff, 40-70 00ff00, 70-300 ffffff"})
	})
	t.Run("forced breaks at an item's ends", func(t *testing.T) {
		// A break-after on an item's last child is the item's, so the
		// row's, through the paddings around it and the rows it is in,
		// and a break-before on its first child too (CSS Fragmentation 3,
		// section 3.1): Chromium breaks before or after the row.
		k40 := func(classes ...string) Node { return block("40", append([]string{"bg-[#ff00ff]"}, classes...)...) }
		blue := func(kids ...Child) Node { return div(append([]Child{Class("flex-1 bg-[#0000ff]")}, kids...)...) }
		after := block("30", "bg-[#00ff00]")
		y5 := text(5, "flex-1")
		next := []string{"100: 0-30 00ff00, 30-300 ffffff", "300: 0-30 00ff00, 30-300 ffffff"}
		p := pagesOf(t, div(sp, div(Class(flex), blue(k40(), k40("break-after-page")), y5), after))
		want(t, p, []string{"100: 0-100 cccccc, 100-180 ff00ff, 180-300 ffffff", "300: 0-100 cccccc, 100-200 ffff00, 200-300 ffffff"}, next)
		p = pagesOf(t, div(sp, div(Class(grid), div(Class("bg-[#0000ff]"), k40(), k40("break-after-page")), text(5, "")), after))
		want(t, p, []string{"100: 0-100 cccccc, 100-180 ff00ff, 180-300 ffffff", "300: 0-100 cccccc, 100-200 ffff00, 200-300 ffffff"}, next)
		p = pagesOf(t, div(sp, div(Class(flex), blue(k40(), div(Class("pb-[10px]"), k40("break-after-page"))), y5), after))
		want(t, p, []string{"100: 0-100 cccccc, 100-180 ff00ff, 180-190 0000ff, 190-300 ffffff"}, next)
		p = pagesOf(t, div(sp, div(Class(flex), blue(k40("break-before-page"), k40()), y5), after))
		want(t, p, []string{"100: 0-100 cccccc, 100-300 ffffff", "300: 0-100 cccccc, 100-300 ffffff"},
			[]string{"100: 0-80 ff00ff, 80-100 ffffff, 100-130 00ff00, 130-300 ffffff", "300: 0-100 ffff00, 100-130 00ff00, 130-300 ffffff"})
		// The row goes on past the page: what follows it goes on a page
		// of its own after the rests.
		p = pagesOf(t, div(sp, div(Class(flex), blue(block("120", "bg-[#ff00ff]"), k40("break-after-page")), text(12, "flex-1")), after))
		want(t, p, []string{"100: 0-100 cccccc, 100-260 ff00ff, 260-300 ffffff", "300: 0-100 cccccc, 100-300 ffff00"},
			[]string{"100: 0-300 ffffff", "300: 0-40 ffff00, 40-300 ffffff"}, next)
		// Through a row in an item, the outer item's last child with its
		// bottom padding; a row in an item followed by a box breaks the
		// item after it instead.
		inner := div(Class(flex), div(Class("flex-1"), k40(), k40("break-after-page")), lines(3, "flex-1 bg-[#00ffff] text-[#00ffff]"))
		p = pagesOf(t, div(sp, div(Class(flex), div(Class("flex-1 bg-[#0000ff] pb-[10px]"), inner), y5), after))
		want(t, p, []string{"50: 0-100 cccccc, 100-180 ff00ff, 180-190 0000ff, 190-300 ffffff",
			"150: 0-100 cccccc, 100-160 00ffff, 160-190 0000ff, 190-300 ffffff", "300: 0-100 cccccc, 100-200 ffff00, 200-300 ffffff"},
			[]string{"50: 0-30 00ff00, 30-300 ffffff", "150: 0-30 00ff00, 30-300 ffffff", "300: 0-30 00ff00, 30-300 ffffff"})
		p = pagesOf(t, div(sp, div(Class(flex), blue(inner, block("20", "bg-[#ff00ff]")), y5), after))
		want(t, p, []string{"50: 0-100 cccccc, 100-180 ff00ff, 180-300 0000ff", "150: 0-100 cccccc, 100-160 00ffff, 160-300 0000ff",
			"300: 0-100 cccccc, 100-200 ffff00, 200-300 ffffff"},
			[]string{"50: 0-20 ff00ff, 20-50 00ff00, 50-300 ffffff", "300: 0-20 ffffff, 20-50 00ff00, 50-300 ffffff"})
	})
	t.Run("item that cannot break", func(t *testing.T) {
		// An item that starts inside the page after the row's line (its
		// alignment or its margin between) and cannot break where it may
		// on it (its first box or line does not fit, its widows, its
		// break-inside: avoid) goes whole to the top of the next page, as
		// Chromium breaks before it; at the line's top, it moves the row.
		y := func(classes string, kids ...Child) Node {
			return div(append([]Child{Class("flex-1 bg-[#ffff00] " + classes)}, kids...)...)
		}
		end := "flex items-end"
		first := []string{"100: 0-100 cccccc, 100-220 ff00ff, 220-300 0000ff", "300: 0-100 cccccc, 100-300 ffffff"}
		for _, c := range []struct {
			name      string
			row, item Node
			page2     string
		}{
			{"first box", nil, y("", block("150", "bg-[#00ffff]"), block("50", "bg-[#008080]")), "300: 0-150 00ffff, 150-200 008080, 200-300 ffffff"},
			{"first line", nil, y("pt-[20px] pb-[10px]", lines(8, "text-[#ffff00]")), "300: 0-190 ffff00, 190-300 ffffff"},
			{"orphans", nil, y("", lines(9, "text-[#ffff00]")), "300: 0-180 ffff00, 180-300 ffffff"},
			{"break-inside: avoid", nil, y("break-inside-avoid", block("30", "bg-[#00ffff]"), block("170", "bg-[#008080]")), "300: 0-30 00ffff, 30-200 008080, 200-300 ffffff"},
			{"margin", div(Class(flex), left(3, "flex-1"), y("mt-[160px]", block("100", "bg-[#00ffff]"))), nil, "300: 0-100 00ffff, 100-300 ffffff"},
		} {
			row := c.row
			if row == nil {
				row = div(Class(end), left(3, "flex-1"), c.item)
			}
			want(t, pagesOf(t, div(sp, row)), first, []string{"100: 0-240 ff00ff, 240-300 ffffff", c.page2})
		}
		// Every item: the row's fragment fills the page.
		row := div(Class("flex items-start bg-[#808080]"), div(Class("flex-1 mt-[150px] bg-[#0000ff]"), block("100", "bg-[#00ffff]")),
			div(Class("flex-1 mt-[170px] bg-[#ffff00]"), block("60", "bg-[#008080]")))
		want(t, pagesOf(t, div(sp, row, block("30", "bg-[#00ff00]"))), []string{"100: 0-100 cccccc, 100-300 808080", "300: 0-100 cccccc, 100-300 808080"},
			[]string{"100: 0-100 00ffff, 100-130 00ff00, 130-300 ffffff", "300: 0-60 008080, 60-100 808080, 100-130 00ff00, 130-300 ffffff"})
		// At the line's top: the row moves.
		moves := [][]string{{"100: 0-100 cccccc, 100-300 ffffff", "300: 0-100 cccccc, 100-300 ffffff"}, nil,
			{"100: 0-120 ff00ff, 120-300 ffffff", "300: 0-300 ffffff"}}
		moves[1] = []string{"100: 0-240 ff00ff, 240-300 0000ff", "300: 0-150 ffff00, 150-250 00ffff, 250-300 ffffff"}
		want(t, pagesOf(t, div(sp, div(Class(flex), left(3, "flex-1"), y("pt-[150px]", block("100", "bg-[#00ffff]"))))), moves...)
		moves[1] = []string{"100: 0-240 ff00ff, 240-300 0000ff", "300: 0-250 ffff00, 250-300 ffffff"}
		want(t, pagesOf(t, div(sp, div(Class(flex), left(3, "flex-1"), y("pt-[190px]", lines(3, "text-[#ffff00]"))))), moves...)
	})
	t.Run("item that does not fit a later page of its row", func(t *testing.T) {
		// An item that starts on the second page of its row, where its first
		// line or monolithic box does not fit: it goes on to the next page,
		// never cut, and the item's top padding stays, as in Chromium.
		y := func(n int) Node { return lines(n, "bg-[#ffff00] text-[#ffff00]") }
		c := func(n int) Node { return lines(n, "bg-[#00ffff] text-[#00ffff]") }
		at := func(classes string, kids ...Child) Node {
			return div(sp, div(Class("flex items-end"), div(Class("flex-1"), y(26)), div(append([]Child{Class("flex-1 " + classes)}, kids...)...)), block("30", "bg-[#00ff00]"))
		}
		first := []string{"100: 0-100 cccccc, 100-300 ffff00", "300: 0-100 cccccc, 100-300 ffffff"}
		want(t, pagesOf(t, at("bg-[#0000ff] pt-[20px] pb-[5px]", c(1))), first,
			[]string{"100: 0-300 ffff00", "300: 0-275 ffffff, 275-295 0000ff"},
			[]string{"100: 0-40 ffff00, 40-70 00ff00, 70-300 ffffff", "300: 0-20 00ffff, 20-25 0000ff, 25-40 ffffff, 40-70 00ff00, 70-300 ffffff"})
		want(t, pagesOf(t, at("", block("60", "bg-[#00ffff]"))), first,
			[]string{"100: 0-300 ffff00", "300: 0-300 ffffff"},
			[]string{"100: 0-40 ffff00, 40-60 ffffff, 60-90 00ff00, 90-300 ffffff", "300: 0-60 00ffff, 60-90 00ff00, 90-300 ffffff"})
		// The lines of a row in it.
		row := div(Class("flex items-start"), div(Class("flex-1"), c(1)), lines(1, "flex-1 bg-[#008080] text-[#008080]"))
		want(t, pagesOf(t, at("bg-[#0000ff] pt-[10px]", row)), append(first, "350: 0-100 cccccc, 100-300 ffffff"),
			[]string{"100: 0-300 ffff00", "250: 0-290 ffffff, 290-300 0000ff", "350: 0-290 ffffff, 290-300 0000ff"},
			[]string{"100: 0-40 ffff00, 40-70 00ff00, 70-300 ffffff", "250: 0-20 00ffff, 20-40 ffffff, 40-70 00ff00", "350: 0-20 008080, 20-40 ffffff, 40-70 00ff00"})
		// Beside a forced break, which breaks the row where it is.
		forced := div(Class("flex items-start"), div(Class("flex-1"), block("40", "bg-[#ffff00]"), block("40", "break-before-page bg-[#ffff00]")), block("250", "flex-1 bg-[#00ffff]"))
		want(t, pagesOf(t, div(sp, forced, block("30", "bg-[#00ff00]"))),
			[]string{"100: 0-100 cccccc, 100-140 ffff00, 140-300 ffffff", "300: 0-100 cccccc, 100-300 ffffff"},
			[]string{"100: 0-40 ffff00, 40-250 ffffff, 250-280 00ff00, 280-300 ffffff", "300: 0-250 00ffff, 250-280 00ff00, 280-300 ffffff"})
	})
	t.Run("row that does not fit after a padding", func(t *testing.T) {
		pad := func(h string, kids ...Child) Node {
			return div(append([]Child{Class("bg-[#0000ff] pt-[" + h + "px]")}, kids...)...)
		}
		p := pagesOf(t, pad("290", div(Class(flex), div(Class("flex-1"), lines(3, "bg-[#00ffff] text-[#00ffff]")), text(2, "flex-1"))))
		want(t, p, []string{"100: 0-290 0000ff", "300: 0-290 0000ff"},
			[]string{"100: 0-60 00ffff, 60-300 ffffff", "300: 0-40 ffff00, 40-60 0000ff, 60-300 ffffff"})
		p = pagesOf(t, pad("20", div(Class(flex), div(Class("flex-1"), lines(3, "bg-[#00ffff] text-[#00ffff]")), block("290", "flex-1 bg-[#ffff00]"))))
		want(t, p, []string{"100: 0-20 0000ff, 20-80 00ffff, 80-300 0000ff", "300: 0-300 0000ff"},
			[]string{"100: 0-290 0000ff, 290-300 ffffff", "300: 0-290 ffff00, 290-300 ffffff"})
	})
	t.Run("item below the page's end", func(t *testing.T) {
		// An item that starts after the page's end keeps its offset from
		// it on the next page (items-end).
		p := pagesOf(t, div(sp, div(Class("flex items-end"), left(3, "flex-1"), block("40", "flex-1 bg-[#ffff00]"))))
		want(t, p,
			[]string{"100: 0-100 cccccc, 100-220 ff00ff, 220-300 0000ff", "300: 0-100 cccccc, 100-300 ffffff"},
			[]string{"100: 0-240 ff00ff, 240-300 ffffff", "300: 0-120 ffffff, 120-160 ffff00, 160-300 ffffff"})
	})
	t.Run("nested rows", func(t *testing.T) {
		// A row in an item of a row: its items break on their own too.
		inner := div(Class(flex), left(3, "flex-1 bg-transparent"), lines(5, "flex-1 bg-[#00ffff] text-[#00ffff]"))
		p := pagesOf(t, div(sp, div(Class(flex), div(Class("flex-1 bg-[#0000ff]"), inner), text(12, "flex-1"))))
		want(t, p,
			[]string{"50: 0-100 cccccc, 100-220 ff00ff, 220-300 0000ff", "100: 0-100 cccccc, 100-200 00ffff, 200-300 0000ff",
				"300: 0-100 cccccc, 100-300 ffff00"},
			[]string{"50: 0-240 ff00ff, 240-300 ffffff", "100: 0-240 0000ff, 240-300 ffffff", "300: 0-40 ffff00, 40-300 ffffff"})
	})
}

func TestPrintFilterSpill(t *testing.T) {
	// What a filter draws out of a box (a drop shadow, a blur) shows below
	// the page's part, in the room the break leaves, and not over what the
	// next page starts with: the filter applies to the box's fragment on
	// the page. Past the page's own end it goes on at the next page's top.
	// Runs of Chromium 159's PDF (Skia's anti-aliased rows and its
	// rounding, fe01fe for ff00ff, aside).
	k := func(classes ...string) Node {
		return block("120", append([]string{"w-1/2 bg-[#ff00ff]"}, classes...)...)
	}
	sp := block("100", "bg-[#cccccc]")
	const red = " drop-shadow-[0_20px_0_#ff0000] "
	for _, c := range []struct {
		name         string
		root         Node
		page1, page2 []string
	}{
		{"a box that ends on the page", div(sp, block("150", "bg-[#0000ff]"+red), k()),
			[]string{"300: 100-250 0000ff, 250-270 ff0000, 270-300 ffffff"}, []string{"100: 0-120 ff00ff", "300: 0-300 ffffff"}},
		{"transformed", div(sp, block("150", "mx-[20px] translate-x-[10px] bg-[#0000ff]"+red), k()),
			[]string{"385: 100-250 0000ff, 250-270 ff0000, 270-300 ffffff"}, []string{"100: 0-120 ff00ff", "385: 0-300 ffffff"}},
		{"on what is in it", div(sp, div(Class(red), k(), block("30", "w-1/2 bg-[#0000ff]")), k()),
			[]string{"100: 100-220 ff00ff, 220-250 0000ff, 250-270 ff0000, 270-300 ffffff"}, []string{"100: 0-120 ff00ff, 120-300 ffffff"}},
		{"split, without a background", div(sp, div(Class(red), k(), k(), k())),
			[]string{"100: 100-220 ff00ff, 220-240 ff0000, 240-300 ffffff"}, []string{"100: 0-240 ff00ff, 240-260 ff0000, 260-300 ffffff"}},
		{"split, with a background", div(sp, div(Class("bg-[#0000ff]"+red), k(), k(), k())),
			[]string{"100: 100-220 ff00ff, 220-300 0000ff", "300: 100-300 0000ff"}, []string{"100: 0-240 ff00ff, 240-260 ff0000", "300: 0-240 0000ff, 240-260 ff0000"}},
		{"one in another, translucent", div(sp, div(Class("drop-shadow-[0_20px_0_rgb(255_0_0/50%)]"), k("drop-shadow-[0_10px_0_rgb(0_0_255/50%)]"), k(), k())),
			[]string{"100: 100-220 ff00ff, 220-230 7f3fbf, 230-240 ff7f7f, 240-250 ffbfbf, 250-300 ffffff"}, []string{"100: 0-240 ff00ff, 240-260 ff7f7f, 260-300 ffffff"}},
		{"in an item of a row", div(sp, div(Class("flex items-start"), div(Class("flex-1"), block("130", "bg-[#0000ff]"+red), block("120", "bg-[#ff00ff]")), div(Class("flex-1"), k(), k()))),
			[]string{"100: 100-230 0000ff, 230-250 ff0000, 250-300 ffffff"}, []string{"100: 0-120 ff00ff, 120-300 ffffff"}},
		{"around a broken row", div(sp, div(Class("flex items-start"+red), div(Class("flex-1"), k(), k(), k()), div(Class("flex-1"), k(), k())), block("10", "bg-[#000000] w-1/4")),
			[]string{"50: 100-220 ff00ff, 220-240 ff0000, 240-300 ffffff", "250: 100-220 ff00ff, 220-240 ff0000, 240-300 ffffff"},
			[]string{"50: 0-240 ff00ff, 240-260 ff0000", "250: 0-120 ff00ff, 120-140 ff0000, 140-300 ffffff"}},
		{"over the page's end", div(block("270", "bg-[#cccccc]"), block("20", "bg-[#0000ff] drop-shadow-[0_30px_0_#ff0000]"), k()),
			[]string{"300: 270-290 0000ff, 290-300 ffffff"}, []string{"100: 0-20 ff0000, 20-120 ff00ff", "300: 0-20 ff0000, 20-300 ffffff"}},
	} {
		pages := paginate(t, 400, 300, c.root)
		if len(pages) != 2 {
			t.Errorf("%s: %d pages, want 2", c.name, len(pages))
			continue
		}
		wantRuns(t, c.name+", page 1", rasterPage(pages[0], 400, 300), c.page1...)
		wantRuns(t, c.name+", page 2", rasterPage(pages[1], 400, 300), c.page2...)
	}

	// A blurred box split at 220 reads its fragment alone: nothing of the
	// next page's, with no seam where the part and the fill below it meet,
	// and it fades at the page's end, where the fragment ends.
	pages := paginate(t, 400, 300, div(sp, div(Class("bg-[#0000ff] blur-[8px]"), k(), k(), k())))
	img := rasterPage(pages[0], 400, 300)
	at := func(y int) int { return int(img.RGBAAt(100, y).R) }
	for y := 201; y < 240; y++ {
		if d := at(y-1) - at(y); d < 0 || d > 20 {
			t.Errorf("split blur: red goes from %d to %d at row %d, want a fade", at(y-1), at(y), y)
		}
	}
	if c := at(260); c != 0 {
		t.Errorf("split blur: red is %d at row 260, want 0: the background alone", c)
	}
	if c := at(299); c < 60 {
		t.Errorf("split blur: red is %d at the page's end, want it faded to the paper", c)
	}
}

func TestPrintAbsoluteAroundBrokenRow(t *testing.T) {
	// An absolutely positioned box in the container of a row that breaks
	// across pages belongs to the container, not to the items whose strips
	// it is in: its insets are from the edges of the container's fragments
	// stitched together (200+240), and it goes on from one fragment to the
	// next. On page 2 the rest of the left item is 240px, the right one's
	// 40. Runs of Chromium 159's PDF as in TestPrintSlicesDecorations
	// (the box is at x 150-250, over both items).
	k := func() Node { return block("120", "bg-[#ff00ff]") }
	sp, black := block("100", "bg-[#cccccc]"), block("50", "bg-[#000000]")
	left := func() Node { return div(Class("flex-1"), k(), k(), k()) }
	right := func(kids ...Child) Node {
		return div(append([]Child{Class("flex-1 h-[240px] bg-[#ffff00] text-transparent text-[16px] leading-[20px]"), Text("x")}, kids...)...)
	}
	row := "flex items-start bg-[#808080] "
	abs := func(classes string, kids ...Child) Node {
		return div(append([]Child{Class("absolute left-[150px] w-[100px] bg-[#0000ff] " + classes)}, kids...)...)
	}
	in := func(classes string, kids ...Child) Node {
		return div(sp, div(Class("relative "+row), left(), right(), abs(classes, kids...)), black)
	}
	whole := "190: 100-220 ff00ff, 220-300 808080"
	wholeR := "210: 100-300 ffff00"
	for _, c := range []struct {
		name         string
		root         Node
		page1, page2 []string
	}{
		{"top", in("top-[300px] h-[40px]"), []string{whole, wholeR},
			[]string{"190: 0-100 ff00ff, 100-140 0000ff, 140-240 ff00ff, 240-290 000000", "210: 0-40 ffff00, 40-100 808080, 100-140 0000ff, 140-240 808080, 240-290 000000"}},
		{"bottom", in("bottom-0 h-[40px]"), []string{whole, wholeR},
			[]string{"190: 0-200 ff00ff, 200-240 0000ff, 240-290 000000", "210: 0-40 ffff00, 40-200 808080, 200-240 0000ff, 240-290 000000"}},
		{"percentage", in("top-1/2 h-[40px]"), []string{whole, wholeR},
			[]string{"190: 0-20 ff00ff, 20-60 0000ff, 60-240 ff00ff", "210: 0-20 ffff00, 20-60 0000ff, 60-240 808080"}},
		{"top and bottom", in("inset-y-[10px]"), []string{"190: 100-110 ff00ff, 110-300 0000ff", "210: 100-110 ffff00, 110-300 0000ff"},
			[]string{"190: 0-230 0000ff, 230-240 ff00ff, 240-290 000000", "210: 0-230 0000ff, 230-240 808080, 240-290 000000"}},
		{"across the page's end", in("top-[170px] h-[80px]"), []string{"190: 100-220 ff00ff, 220-270 808080, 270-300 0000ff", "210: 100-270 ffff00, 270-300 0000ff"},
			[]string{"190: 0-50 0000ff, 50-240 ff00ff, 240-290 000000", "210: 0-50 0000ff, 50-240 808080, 240-290 000000"}},
		{"on the first page", in("top-[20px] h-[40px]"), []string{"190: 100-120 ff00ff, 120-160 0000ff, 160-220 ff00ff, 220-300 808080", "210: 100-120 ffff00, 120-160 0000ff, 160-300 ffff00"},
			[]string{"190: 0-240 ff00ff, 240-290 000000", "210: 0-40 ffff00, 40-240 808080, 240-290 000000"}},
		{"no insets", div(sp, div(Class("relative bg-[#808080]"), div(Class("flex items-start"), left(), right()), abs("h-[20px]")), black), []string{whole, wholeR},
			[]string{"190: 0-240 ff00ff, 240-260 0000ff, 260-290 000000", "210: 0-40 ffff00, 40-240 808080, 240-260 0000ff, 260-290 000000"}},
		{"in an item", div(sp, div(Class("relative "+row), left(), right(abs("bottom-0 h-[40px]"))), black), []string{whole, wholeR},
			[]string{"190: 0-200 ff00ff, 200-240 0000ff, 240-290 000000", "210: 0-40 ffff00, 40-200 808080, 200-240 0000ff, 240-290 000000"}},
		{"positioned boxes in it", in("top-[230px] h-[40px] overflow-hidden", div(Class("absolute left-0 top-[20px] w-[50px] h-[100px] bg-[#00ffff]"))), []string{whole, wholeR},
			[]string{"190: 0-30 ff00ff, 30-50 0000ff, 50-70 00ffff, 70-240 ff00ff", "210: 0-30 ffff00, 30-70 0000ff, 70-240 808080"}},
		{"in an item of a row", div(sp, div(Class("flex items-start"), div(Class("relative flex-[2] "+row), left(), right(), div(Class("absolute left-[100px] w-[60px] h-[40px] top-[300px] bg-[#0000ff]"))),
			div(Class("flex-1"), k(), k(), k())), black), []string{"110: 100-220 ff00ff, 220-300 808080", "140: 100-300 ffff00"},
			[]string{"110: 0-100 ff00ff, 100-140 0000ff, 140-240 ff00ff", "140: 0-40 ffff00, 40-100 808080, 100-140 0000ff, 140-240 808080", "300: 0-240 ff00ff, 240-290 000000"}},
	} {
		pages := paginate(t, 400, 300, c.root)
		if len(pages) != 2 {
			t.Errorf("%s: %d pages, want 2", c.name, len(pages))
			continue
		}
		wantRuns(t, c.name+", page 1", rasterPage(pages[0], 400, 300), c.page1...)
		wantRuns(t, c.name+", page 2", rasterPage(pages[1], 400, 300), c.page2...)
	}
}

func TestPrintRowStripEdges(t *testing.T) {
	// The strips of a row's items on a page leave no seam between them
	// where an edge is inside a pixel: three columns of a third of 400px
	// (133.33) on a page without margins, on one whose content area starts
	// at 37.8px (1cm) and on a zoomed one. Chromium paints the container
	// once: its background has one color across the page.
	k := func() Node { return block("120", "mx-[10px] bg-[#ff00ff]") }
	col := func(classes string) Node { return div(Class("flex-1 "+classes), k(), k(), k()) }
	for _, c := range []struct {
		name, container, item string
		margin, zoom          float32
	}{
		{"container", "bg-[#202020]", "", 0, 1},
		{"translucent container", "bg-[#202020]/50", "", 0, 1},
		{"container with opacity", "bg-[#202020] opacity-50", "", 0, 1},
		{"items side by side", "", "bg-[#202020]", 0, 1},
		{"margin", "bg-[#202020]", "", 37.8, 1},
		{"zoom", "bg-[#202020]", "", 20, 0.95},
	} {
		root := div(Class("bg-[#ffffff]"), block("100", "bg-[#cccccc]"), div(Class("flex items-start "+c.container), col(c.item), col(c.item), col(c.item)))
		m, z := c.margin, c.zoom
		w, h := 400*z+2*m, 300*z+2*m
		pages := paginate(t, w, h, root, func(o *PrintOptions) {
			o.Margin, o.Zoom = layout.Insets{Top: m, Right: m, Bottom: m, Left: m}, z
		})
		if len(pages) != 2 {
			t.Fatalf("%s: %d pages, want 2", c.name, len(pages))
		}
		img := rasterPage(pages[0], int(w), int(h))
		// Between the columns' boxes, and below them in their fills.
		for _, r := range [][3]float32{{126, 141, 150}, {260, 274, 150}, {5, 395, 280}} {
			x0, x1, y := int(m+r[0]*z), int(m+r[1]*z), int(m+r[2]*z)
			want := img.RGBAAt(x0, y)
			if want == (color.RGBA{255, 255, 255, 255}) {
				t.Errorf("%s: (%d,%d) is white, want the background", c.name, x0, y)
			}
			for x := x0; x <= x1; x++ {
				if got := img.RGBAAt(x, y); got != want {
					t.Errorf("%s: (%d,%d) is %v, want %v as beside it", c.name, x, y, got, want)
				}
			}
		}
	}
}

func TestPrintScrollContainer(t *testing.T) {
	// A scroll container prints what it shows, whole, without
	// scrollbars; a sticky box stays where it is in flow.
	root := div(
		div(Class("h-[300px] overflow-auto bg-[#ffffff]"), block("2000", "bg-[#0000ff]")),
		div(Class("sticky top-0 h-[50px] bg-[#ff0000]")),
		block("1000", "bg-[#00ff00]"),
	)
	pages := paginate(t, 400, 1000, root)
	wantCuts(t, pages, 0, 350, 350, 1350)
	blue, green := color.RGBA{0, 0, 255, 255}, color.RGBA{0, 255, 0, 255}
	p0, p1 := rasterPage(pages[0], 400, 1000), rasterPage(pages[1], 400, 1000)
	// The scrollbar would be at the right edge.
	if c := p0.RGBAAt(396, 150); c != blue {
		t.Errorf("the scroll container's right edge is %v, want its content (no scrollbar)", c)
	}
	if c := p1.RGBAAt(10, 10); c != green {
		t.Errorf("page 2 starts with %v, want the block after the sticky box", c)
	}
}

// snapshotScrolled returns what ref shows on the pages of 400 by 300 px of
// a window that shows root, with the container scrolled to at.
func snapshotScrolled(t *testing.T, at gfx.Point, root func(scroller ElementRef) Node) (*Tree, []PrintPage) {
	t.Helper()
	var ref, sc ElementRef
	tr := newTestTree(t, 400, 300, Component(func() Node {
		ref, sc = UseElementRef(), UseElementRef()
		return div(AttachRef(ref), root(sc))
	}), nil)
	tr.Frame()
	sc.ScrollTo(at.X, at.Y)
	for i := 0; i < 4 && tr.Dirty(); i++ {
		tr.Frame()
	}
	if x, y := sc.ScrollOffset(); x != at.X || y != at.Y {
		t.Fatalf("scrolled to (%g,%g), want %v", x, y, at)
	}
	return tr, paginate(t, 400, 300, Snapshot(ref))
}

func TestPrintSidewaysOverflow(t *testing.T) {
	// A container that overflows only sideways breaks across pages like
	// any box and shows its content at its scroll offset up to its edge,
	// with its sticky boxes stuck and its table's header repeated. Runs of
	// Chromium 159's PDF as in TestPrintSlicesDecorations, without the
	// room it leaves for a scrollbar under an overflow-x: auto box.
	colors := []string{"#ff0000", "#00ff00", "#0000ff", "#ffff00"}
	rows := func(first string, w2 int) []Child {
		var out []Child
		for i := range 12 {
			out = append(out, div(Class("flex w-[1600px]"),
				block("40", "shrink-0 "+first+" bg-["+colors[i%4]+"]"),
				block("40", fmt.Sprintf("shrink-0 bg-[#00ffff] w-[%dpx]", w2)),
				block("40", "grow bg-[#ff00ff]")))
		}
		return out
	}
	cell := func(h int, bg string) Node { return block(fmt.Sprint(h), "bg-["+bg+"]") }
	table := func() []Child {
		kids := []Child{Class("grid grid-cols-2 w-[1000px]"),
			div(Class("table-header-group"), div(Class("contents"), cell(40, "#ff0000"), cell(40, "#00ffff")))}
		for i, h := range []int{100, 100, 130, 130, 50} {
			kids = append(kids, div(Class("contents"), cell(h, []string{"#0000ff", "#00ff00"}[i%2]), cell(h, "#00ffff")))
		}
		return []Child{div(kids...)}
	}
	line := func() []Child {
		var kids []Child
		for i := range 20 {
			if i > 0 {
				kids = append(kids, Text("\n"))
			}
			kids = append(kids, span(Class("inline-block align-top h-[20px] w-[150px] bg-[#00ffff]")),
				span(Class("inline-block align-top h-[20px] w-[900px] bg-[#ff00ff]")))
		}
		return kids
	}
	for _, c := range []struct {
		name, classes string
		x             float32
		kids          []Child
		pages         [][]string
	}{
		{"hidden", "overflow-hidden", 0, rows("w-[100px]", 150), [][]string{
			{"50: 0-60 cccccc, 60-100 ff0000, 100-140 00ff00, 140-180 0000ff, 180-220 ffff00, 220-260 ff0000, 260-300 00ff00",
				"200: 0-60 cccccc, 60-300 00ffff", "390: 0-60 cccccc, 60-300 ff00ff"},
			{"50: 0-40 0000ff, 40-80 ffff00, 80-120 ff0000, 120-160 00ff00, 160-200 0000ff, 200-240 ffff00, 240-270 888888, 270-300 ffffff",
				"200: 0-240 00ffff, 240-270 888888, 270-300 ffffff", "390: 0-240 ff00ff, 240-270 888888, 270-300 ffffff"},
		}},
		{"scrolled", "overflow-x-auto", 120, rows("w-[100px]", 150), [][]string{
			{"50: 0-60 cccccc, 60-300 00ffff", "200: 0-60 cccccc, 60-300 ff00ff", "390: 0-60 cccccc, 60-300 ff00ff"},
			{"50: 0-240 00ffff, 240-270 888888, 270-300 ffffff", "200: 0-240 ff00ff, 240-270 888888, 270-300 ffffff"},
		}},
		{"sticky column", "overflow-x-auto", 120, rows("sticky left-0 w-[60px]", 200), [][]string{
			{"50: 0-60 cccccc, 60-100 ff0000, 100-140 00ff00, 140-180 0000ff, 180-220 ffff00, 220-260 ff0000, 260-300 00ff00",
				"200: 0-60 cccccc, 60-300 ff00ff"},
			{"50: 0-40 0000ff, 40-80 ffff00, 80-120 ff0000, 120-160 00ff00, 160-200 0000ff, 200-240 ffff00, 240-270 888888, 270-300 ffffff",
				"200: 0-240 ff00ff, 240-270 888888, 270-300 ffffff"},
		}},
		{"table", "overflow-x-auto", 300, table(), [][]string{
			{"50: 0-60 cccccc, 60-100 ff0000, 100-200 0000ff, 200-300 00ff00", "390: 0-60 cccccc, 60-300 00ffff"},
			{"50: 0-40 ff0000, 40-170 0000ff, 170-300 00ff00", "390: 0-300 00ffff"},
			{"50: 0-40 ff0000, 40-90 0000ff, 90-120 888888, 120-300 ffffff", "390: 0-90 00ffff, 90-120 888888, 120-300 ffffff"},
		}},
		{"paragraph", "overflow-x-auto whitespace-pre w-[300px] text-[16px] leading-[20px]", 100, line(), [][]string{
			{"20: 0-60 cccccc, 60-300 00ffff", "100: 0-60 cccccc, 60-300 ff00ff", "290: 0-60 cccccc, 60-300 ff00ff", "350: 0-60 cccccc, 60-300 ffffff"},
			{"20: 0-160 00ffff, 160-190 888888", "100: 0-160 ff00ff", "290: 0-160 ff00ff", "350: 0-160 ffffff"},
		}},
	} {
		_, pages := snapshotScrolled(t, gfx.Point{X: c.x}, func(sc ElementRef) Node {
			return div(block("60", "bg-[#cccccc]"), div(append([]Child{AttachRef(sc), Class(c.classes)}, c.kids...)...), block("30", "bg-[#888888]"))
		})
		if len(pages) != len(c.pages) {
			t.Errorf("%s: %d pages, want %d", c.name, len(pages), len(c.pages))
			continue
		}
		for i, cols := range c.pages {
			wantRuns(t, fmt.Sprintf("%s, page %d", c.name, i+1), rasterPage(pages[i], 400, 300), cols...)
		}
	}
}

func TestPrintSidewaysOverflowAsInTheWindow(t *testing.T) {
	// On one page, what a container scrolled sideways prints is what the
	// window shows: its text, boxes out of flow that it contains and others
	// that it does not, a popover, a sticky box, a scroller in it, right to
	// left too.
	for dir, x := range map[string]float32{"ltr": 90, "rtl": -90} {
		tr, pages := snapshotScrolled(t, gfx.Point{X: x}, func(sc ElementRef) Node {
			anchor := UseElementRef()
			below := func(in FloatInput) FloatResult { return FloatResult{X: in.Anchor.X, Y: in.Anchor.Bottom()} }
			return div(Class("relative h-[300px] bg-white text-[16px] leading-[20px]"), Dir(dir),
				div(AttachRef(sc), Class("overflow-x-hidden border-2 rounded-lg p-2 mt-4"),
					div(Class("w-[900px]"),
						p(Text("The quick brown fox jumps over the lazy dog and runs away from it, again and again and again.")),
						div(Class("relative h-[60px] bg-[#ffeeaa]"), div(AttachRef(anchor), Class("absolute left-[150px] top-2 w-[80px] h-[30px] bg-[#0000ff]")),
							div(Floating(FloatOptions{Anchor: anchor, Place: below}), Class("absolute top-0 left-0 w-[40px] h-[10px] bg-[#ff8800]"))),
						div(Class("absolute left-[20px] top-[200px] w-[80px] h-[30px] bg-[#ff0000]")),
						div(Class("absolute left-[120px] top-[200px] w-[80px] h-[30px] bg-[#00ffff]"), div(Class("fixed left-[220px] top-[240px] w-[80px] h-[30px] bg-[#ff00ff]")), div(Class("fixed w-[10px] h-[10px] bg-black"))),
						div(Class("fixed mt-2 w-[10px] h-[10px] bg-black")),
						div(Class("flex"), div(Class("sticky start-0 w-[70px] bg-[#00ff00]"), Text("stuck")), div(Class("w-[300px]"), Text("beside it"))),
						div(Class("overflow-x-hidden whitespace-pre w-[200px] bg-[#dddddd]"), Text("a line that does not fit in its box"))),
				))
		})
		win := image.NewRGBA(image.Rect(0, 0, 400, 300))
		dl, _ := tr.Frame()
		raster.Render(win, dl, raster.Options{Scale: 1, Workers: 1})
		if len(pages) != 1 {
			t.Fatalf("%s: %d pages, want 1", dir, len(pages))
		}
		page := rasterPage(pages[0], 400, 300)
		n := 0
		for i := range win.Pix {
			if d := int(win.Pix[i]) - int(page.Pix[i]); d > 1 || d < -1 {
				n++
			}
		}
		if n > 0 {
			t.Errorf("%s: the page differs from the window in %d values", dir, n)
		}
	}
}

func TestPrintStickyInScroller(t *testing.T) {
	// A container that scrolls down prints what it shows, with its sticky
	// header stuck at its top, also on a later page. Runs of Chromium
	// 159's PDF as in TestPrintSlicesDecorations.
	want := []string{"200: 0-30 000000, 30-60 0000ff, 60-90 00ff00, 90-120 0000ff, 120-150 00ff00, 150-180 0000ff, 180-200 00ff00, 200-300 ffffff",
		"350: 0-300 ffffff"}
	for page, above := range []string{"0", "250"} {
		_, pages := snapshotScrolled(t, gfx.Point{Y: 300}, func(sc ElementRef) Node {
			kids := []Child{AttachRef(sc), Class("h-[200px] w-[300px] overflow-auto bg-white"), block("30", "sticky top-0 bg-black")}
			for i := range 40 {
				kids = append(kids, block("30", []string{"bg-[#0000ff]", "bg-[#00ff00]"}[i%2]))
			}
			return div(block(above, "bg-[#cccccc]"), div(kids...))
		})
		if len(pages) != page+1 {
			t.Fatalf("%spx above it: %d pages, want %d", above, len(pages), page+1)
		}
		wantRuns(t, above+"px above it", rasterPage(pages[page], 400, 300), want...)
	}
}

// printTable is a two-column grid of n rows of 100px under a 40px red
// header group and, with foot, over a 30px yellow footer group: a table as
// kit's Table lays it out (display: contents row groups and rows).
func printTable(n int, foot bool, classes string) Node {
	cell := func(c string) Node { return div(Class(c)) }
	kids := []Child{Class("grid grid-cols-2 " + classes),
		div(Class("table-header-group"), div(Class("contents"), cell("h-[40px] bg-[#ff0000]"), cell("h-[40px] bg-[#ff0000]"))),
	}
	var rows []Child
	for i := range n {
		bg := "bg-[#0000ff]"
		if i%2 == 1 {
			bg = "bg-[#00ff00]"
		}
		rows = append(rows, div(Class("contents"), cell("h-[100px] "+bg), cell("h-[100px] "+bg)))
	}
	kids = append(kids, div(append([]Child{Class("contents")}, rows...)...))
	if foot {
		kids = append(kids, div(Class("table-footer-group"), div(Class("contents"), cell("h-[30px] bg-[#ffff00]"), cell("h-[30px] bg-[#ffff00]"))))
	}
	return div(kids...)
}

func TestPrintRepeatsTableHeader(t *testing.T) {
	// 20 rows of 100px after a 40px header and before a 30px footer, on
	// pages of 1000px: three pages, each but the first starting with the
	// header, each but the last ending with the footer after its last row.
	pages := paginate(t, 400, 1000, printTable(20, true, ""))
	wantCuts(t, pages, 0, 940, 940, 1840, 1840, 2070)
	red, blue, green := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}, color.RGBA{0, 255, 0, 255}
	yellow, white := color.RGBA{255, 255, 0, 255}, color.RGBA{255, 255, 255, 255}
	p := make([]*image.RGBA, len(pages))
	for i := range pages {
		p[i] = rasterPage(pages[i], 400, 1000)
	}
	for _, c := range []struct {
		page, x, y int
		want       color.RGBA
		what       string
	}{
		{0, 10, 20, red, "the header on page 1"},
		{0, 10, 60, blue, "row 0 on page 1"},
		{0, 390, 955, yellow, "the footer repeated after page 1's last row"},
		{0, 10, 980, white, "below the repeated footer"},
		{1, 10, 20, red, "the header repeated on page 2"},
		{1, 390, 20, red, "the header's right column on page 2"},
		{1, 10, 60, green, "row 9 below it"},
		{1, 10, 930, green, "row 17, page 2's last"},
		{1, 10, 955, yellow, "the footer repeated after page 2's last row"},
		{2, 10, 20, red, "the header repeated on page 3"},
		{2, 10, 60, blue, "row 18 below it"},
		{2, 10, 255, yellow, "the footer itself on page 3"},
		{2, 10, 300, white, "below the table"},
	} {
		if got := p[c.page].RGBAAt(c.x, c.y); got != c.want {
			t.Errorf("%s: page %d (%d,%d) is %v, want %v", c.what, c.page+1, c.x, c.y, got, c.want)
		}
	}
}

func TestPrintRowPaddingStaysWithItsRow(t *testing.T) {
	// A table as kit's Table lays it out: cells that are flex boxes with
	// p-[8px] and a 1px bottom border around a line of 20px (rows of
	// 37px), under a 40px header. Each page's end falls in a row's bottom
	// padding, where nothing may break: the page ends after the row
	// before, and the row starts the next page whole, under the repeated
	// header, as Chromium moves a table row or a grid row that does not
	// fit (no sliver of its padding and border).
	cell := func(c, text string) Node {
		return div(Class("flex items-center border-b border-[#000000] p-[8px] text-[16px] leading-[20px] "+c), Text(text))
	}
	kids := []Child{Class("grid grid-cols-2"),
		div(Class("table-header-group"), div(Class("contents"), cell("h-[40px] bg-[#ff0000]", "head"), cell("h-[40px] bg-[#ff0000]", "head")))}
	for i := range 20 {
		bg := "bg-[#0000ff]"
		if i%2 == 1 {
			bg = "bg-[#00ff00]"
		}
		label := fmt.Sprintf("r%d", i)
		kids = append(kids, div(Class("contents"), cell(bg, label), cell(bg, label)))
	}
	pages := paginate(t, 400, 296, div(div(kids...)))
	wantCuts(t, pages, 0, 262, 262, 484, 484, 706, 706, 780)
	for i, pg := range pages[1:] {
		img := rasterPage(pg, 400, 296)
		if c := img.RGBAAt(150, 20); c != (color.RGBA{255, 0, 0, 255}) {
			t.Errorf("page %d starts with %v, want the repeated header", i+2, c)
		}
		// Rows 6, 12 and 18 start the pages after the first: below the
		// header, the top padding of the row.
		for y := 40; y < 48; y++ {
			if c := img.RGBAAt(150, y); c != (color.RGBA{0, 0, 255, 255}) {
				t.Errorf("page %d at y %d is %v, want the top padding of its first row", i+2, y, c)
				break
			}
		}
	}
	// The text of each page: the header and its rows, each row on one
	// page only.
	text := strings.Split(strings.TrimRight(pdftest.Text(t, printPDF(t, pages, 400, 296)), "\f"), "\f")
	byPage := [][2]int{{0, 6}, {6, 12}, {12, 18}, {18, 20}}
	if len(text) != len(byPage) {
		t.Fatalf("pdftotext finds %d pages, want %d", len(text), len(byPage))
	}
	for i, rows := range byPage {
		want := map[string]int{"head": 2}
		for r := rows[0]; r < rows[1]; r++ {
			want[fmt.Sprintf("r%d", r)] = 2
		}
		got := map[string]int{}
		for _, w := range strings.Fields(text[i]) {
			got[w]++
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("page %d has the words %v, want %v", i+1, got, want)
		}
	}
}

func TestPrintTableHeaderBand(t *testing.T) {
	// A box beside the header keeps the repeated band to the table's
	// width: the box is not drawn again on page 2. The table, an item of
	// a row, repeats its header in its column (the runs of Chromium 159's
	// PDF of a thead and a tbody whose rows have break-inside: avoid).
	root := div(div(Class("flex items-start"),
		div(Class("w-[100px] h-[40px] bg-[#ff00ff]")),
		div(Class("flex-1"), printTable(12, false, "")),
	))
	pages := paginate(t, 400, 1000, root)
	wantCuts(t, pages, 0, 1000, 900, 1240)
	wantRuns(t, "page 1", rasterPage(pages[0], 400, 1000), "50: 0-40 ff00ff, 40-1000 ffffff",
		"150: 0-40 ff0000, 40-140 0000ff, 140-240 00ff00, 240-340 0000ff, 340-440 00ff00, 440-540 0000ff, 540-640 00ff00, 640-740 0000ff, 740-840 00ff00, 840-940 0000ff, 940-1000 ffffff")
	p1 := rasterPage(pages[1], 400, 1000)
	wantRuns(t, "page 2", p1, "50: 0-1000 ffffff", "150: 0-40 ff0000, 40-140 00ff00, 140-240 0000ff, 240-340 00ff00, 340-1000 ffffff")
	// A card around the table brings its background to the band.
	card := div(div(Class("bg-[#808080] px-[20px]"), printTable(12, false, "")))
	pages = paginate(t, 400, 1000, card)
	p1 = rasterPage(pages[1], 400, 1000)
	if c := p1.RGBAAt(10, 20); c != (color.RGBA{128, 128, 128, 255}) {
		t.Errorf("the card beside the repeated header: %v, want its background", c)
	}
}

func TestPrintNestedTables(t *testing.T) {
	// A table in a row of another, both going on across the breaks: each
	// page repeats both headers, the outer one first, and both footers:
	// the inner one after the inner table's last row on the page, the
	// outer one at the page's end, below the outer row's fragment, which
	// fills the page (parallel flows). The inner bands are as wide as the
	// inner table's cell (a cell beside it starts its row). The runs are
	// those of Chromium 159's PDF of the same tables (thead, tbody and
	// tfoot, cells without padding or spacing, the inner rows with
	// break-inside: avoid) rasterized at 96 dpi by pdftoppm.
	row := func(cells ...Node) Node { return div(append([]Child{Class("contents")}, printChildren(cells)...)...) }
	cell := func(c string) Node { return div(Class(c)) }
	var rows []Node
	for i := range 20 {
		bg := "bg-[#0000ff]"
		if i%2 == 1 {
			bg = "bg-[#00ff00]"
		}
		rows = append(rows, row(cell("h-[100px] "+bg), cell("h-[100px] "+bg)))
	}
	inner := div(Class("grid grid-cols-2"),
		div(Class("table-header-group"), row(cell("h-[40px] bg-[#ff00ff]"), cell("h-[40px] bg-[#ff00ff]"))),
		row(rows...),
		div(Class("table-footer-group"), row(cell("h-[30px] bg-[#00ffff]"), cell("h-[30px] bg-[#00ffff]"))))
	outer := div(Class("grid grid-cols-[100px_1fr]"),
		div(Class("table-header-group"), row(cell("h-[40px] bg-[#ff0000]"), cell("h-[40px] bg-[#ff0000]"))),
		row(
			row(cell("h-[100px] bg-[#808080]"), cell("h-[100px] bg-[#808080]")),
			row(cell("self-start h-[20px] bg-[#000000]"), div(inner)),
			row(cell("h-[100px] bg-[#808080]"), cell("h-[100px] bg-[#808080]"))),
		div(Class("table-footer-group"), row(cell("h-[30px] bg-[#ffff00]"), cell("h-[30px] bg-[#ffff00]"))))
	pages := paginate(t, 400, 1000, div(outer))
	if len(pages) != 3 {
		t.Fatalf("%d pages, want 3", len(pages))
	}
	wantRuns(t, "page 1", rasterPage(pages[0], 400, 1000),
		"50: 0-40 ff0000, 40-140 808080, 140-160 000000, 160-970 ffffff, 970-1000 ffff00",
		"200: 0-40 ff0000, 40-140 808080, 140-180 ff00ff, 180-280 0000ff, 280-380 00ff00, 380-480 0000ff, 480-580 00ff00, 580-680 0000ff, 680-780 00ff00, 780-880 0000ff, 880-910 00ffff, 910-970 ffffff, 970-1000 ffff00")
	wantRuns(t, "page 2", rasterPage(pages[1], 400, 1000),
		"50: 0-40 ff0000, 40-970 ffffff, 970-1000 ffff00",
		"200: 0-40 ff0000, 40-80 ff00ff, 80-180 00ff00, 180-280 0000ff, 280-380 00ff00, 380-480 0000ff, 480-580 00ff00, 580-680 0000ff, 680-780 00ff00, 780-880 0000ff, 880-910 00ffff, 910-970 ffffff, 970-1000 ffff00")
	wantRuns(t, "page 3", rasterPage(pages[2], 400, 1000),
		"50: 0-40 ff0000, 40-610 ffffff, 610-710 808080, 710-740 ffff00, 740-1000 ffffff",
		"200: 0-40 ff0000, 40-80 ff00ff, 80-180 00ff00, 180-280 0000ff, 280-380 00ff00, 380-480 0000ff, 480-580 00ff00, 580-610 00ffff, 610-710 808080, 710-740 ffff00, 740-1000 ffffff")
}

func TestPrintTableGroupsOfOneTable(t *testing.T) {
	// A table's first header group is its header; a later one, such as
	// the heading row of a section of the body, is rows of the body (CSS
	// 2.1 section 17.2, Chromium): it is not repeated, and a page may
	// break right after it.
	section := func(head string) Node {
		kids := []Child{Class("contents"), div(Class("table-header-group"), div(Class("h-[30px] "+head)))}
		for range 6 {
			kids = append(kids, block("100", "bg-[#0000ff]"))
		}
		return div(kids...)
	}
	table := div(Class("grid"),
		div(Class("table-header-group"), div(Class("h-[40px] bg-[#ff0000]"))),
		section("bg-[#ff00ff]"), section("bg-[#00ffff]"))
	pages := paginate(t, 400, 1000, div(table))
	if len(pages) != 2 {
		t.Fatalf("%d pages, want 2", len(pages))
	}
	p1 := rasterPage(pages[1], 400, 1000)
	if c := p1.RGBAAt(10, 20); c != (color.RGBA{255, 0, 0, 255}) {
		t.Errorf("page 2 starts with %v, want the table's header", c)
	}
	if c := p1.RGBAAt(10, 55); c == (color.RGBA{255, 0, 255, 255}) || c == (color.RGBA{0, 255, 255, 255}) {
		t.Errorf("a section's heading row is repeated below the header on page 2: %v", c)
	}
	// The first header group counts through display: contents wrappers,
	// as Chromium lays a table out (they leave no box): in a wrapper of
	// its own, or as the heading row of the body's first section, it is
	// the table's header, and repeats above the rows of the later
	// sections, whose heading rows are rows of the body.
	for name, table := range map[string]Node{
		"wrapper": div(Class("grid"),
			div(Class("contents"), div(Class("table-header-group"), div(Class("h-[40px] bg-[#ff0000]")))),
			section("bg-[#ff00ff]"), section("bg-[#00ffff]")),
		"first section": div(Class("grid"), section("bg-[#ff0000]"), section("bg-[#00ffff]"), section("bg-[#ffff00]")),
	} {
		pages := paginate(t, 400, 1000, div(table))
		if len(pages) != 2 {
			t.Fatalf("%s: %d pages, want 2", name, len(pages))
		}
		if c := rasterPage(pages[1], 400, 1000).RGBAAt(10, 10); c != (color.RGBA{255, 0, 0, 255}) {
			t.Errorf("%s: page 2 starts with %v, want the table's first header group", name, c)
		}
	}
	// A group inside another group is rows of it: one header of 300px,
	// taller than a quarter of the page, is not repeated, though each of
	// its parts is shorter.
	nested := div(div(Class("grid"),
		div(Class("table-header-group"), div(Class("h-[150px] bg-[#ff0000]")),
			div(Class("table-header-group"), div(Class("h-[150px] bg-[#ff00ff]")))),
		block("600"), block("600")))
	pages = paginate(t, 400, 1000, nested)
	if c := rasterPage(pages[1], 400, 1000).RGBAAt(10, 20); c != (color.RGBA{255, 255, 255, 255}) {
		t.Errorf("a 300px header made of two nested groups is repeated: page 2 starts with %v", c)
	}
}

// printChildren converts nodes to children.
func printChildren(ns []Node) []Child {
	out := make([]Child, len(ns))
	for i, n := range ns {
		out[i] = n
	}
	return out
}

func TestPrintTableHeaderNotRepeated(t *testing.T) {
	// A table that fits on a page, a header taller than a quarter of the
	// page, and a header without a body: nothing is repeated.
	wantCuts(t, paginate(t, 400, 1000, printTable(5, true, "")), 0, 1000)
	tall := div(div(Class("grid"),
		div(Class("table-header-group"), div(Class("h-[300px] bg-[#ff0000]"))),
		div(Class("h-[500px]")), div(Class("h-[500px]"))))
	pages := paginate(t, 400, 1000, tall)
	wantCuts(t, pages, 0, 800, 800, 1300)
	if c := rasterPage(pages[1], 400, 1000).RGBAAt(10, 20); c == (color.RGBA{255, 0, 0, 255}) {
		t.Error("a header taller than a quarter of the page is repeated")
	}
	// The print: variant makes a group only on paper; another display
	// class undoes it.
	for _, cls := range []string{"print:table-header-group", "table-header-group print:contents"} {
		root := div(div(Class("grid"),
			div(Class(cls), div(Class("h-[40px] bg-[#ff0000]"))),
			div(Class("contents"), block("600"), block("600"))))
		got := rasterPage(paginate(t, 400, 1000, root)[1], 400, 1000).RGBAAt(10, 20)
		if repeated := got == (color.RGBA{255, 0, 0, 255}); repeated != (cls == "print:table-header-group") {
			t.Errorf("%q: page 2 starts with %v", cls, got)
		}
	}
}

// printPDF writes pages of w x h logical pixels as a PDF.
func printPDF(t *testing.T, pages []PrintPage, w, h float32) []byte {
	t.Helper()
	var buf bytes.Buffer
	pw := pdf.New(&buf, pdf.Options{})
	for _, pg := range pages {
		if err := pw.AddPage(pdf.Page{Size: gfx.Size{W: w * 0.75, H: h * 0.75}, List: pg.List}); err != nil {
			t.Fatal(err)
		}
	}
	if err := pw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPrintPageNumbers(t *testing.T) {
	// Five blocks of 300px on pages of 1000px with margins of 50px: a
	// content area of 900px, three pages. The footer numbers them, the
	// header is a band of red across the top margin.
	root := div(block("300"), block("300"), block("300"), block("300"), block("300"), block("300"), block("300"))
	pages := paginate(t, 400, 1000, root, func(o *PrintOptions) {
		o.Margin = layout.Insets{Top: 50, Right: 20, Bottom: 50, Left: 20}
		o.Header = func(page, pages int) Node { return div(Class("h-full bg-[#ff0000]")) }
		o.Footer = func(page, pages int) Node {
			return div(Class("flex h-full items-center justify-end px-[20px] text-[12px]"), Text(fmt.Sprintf("Page %d of %d", page, pages)))
		}
	})
	wantCuts(t, pages, 0, 900, 900, 1800, 1800, 2100)
	text := pdftest.Text(t, printPDF(t, pages, 400, 1000))
	got := strings.Split(strings.TrimRight(text, "\f"), "\f")
	if len(got) != 3 {
		t.Fatalf("pdftotext finds %d pages, want 3: %q", len(got), text)
	}
	for i, pg := range got {
		if want := fmt.Sprintf("Page %d of 3", i+1); strings.TrimSpace(pg) != want {
			t.Errorf("page %d: text %q, want %q", i+1, pg, want)
		}
	}
	img := rasterPage(pages[1], 400, 1000)
	for _, c := range []struct {
		x, y int
		want color.RGBA
	}{{5, 5, color.RGBA{255, 0, 0, 255}}, {395, 45, color.RGBA{255, 0, 0, 255}}, {200, 55, color.RGBA{255, 255, 255, 255}}} {
		if got := img.RGBAAt(c.x, c.y); got != c.want {
			t.Errorf("page 2 at (%d,%d): %v, want %v (the header fills the top margin, and only it)", c.x, c.y, got, c.want)
		}
	}
	// A header or a footer needs its margin.
	for _, o := range []PrintOptions{
		{Paper: gfx.Size{W: 400, H: 1000}, Header: func(int, int) Node { return div() }},
		{Paper: gfx.Size{W: 400, H: 1000}, Margin: layout.Insets{Top: 50}, Footer: func(int, int) Node { return div() }},
	} {
		if _, err := Paginate(div(), o); err == nil || !strings.Contains(err.Error(), "margin") {
			t.Errorf("a header or footer without its margin: err = %v", err)
		}
	}
}

func TestPrintMarginTreeMountedOnce(t *testing.T) {
	// A header is one tree for every page, which renders each page's
	// node in turn: its component mounts once (its UseMount runs once,
	// and its cleanup after the last page) and builds for each page, and
	// every page shows its own number. A page whose footer is nil has
	// none.
	mounts, cleanups, builds := 0, 0, 0
	root := div(block("300"), block("300"), block("300"), block("300"), block("300"), block("300"), block("300"))
	pages := paginate(t, 400, 1000, root, func(o *PrintOptions) {
		o.Margin = layout.Insets{Top: 50, Bottom: 50}
		o.Header = func(page, pages int) Node {
			return Component(func() Node {
				builds++
				UseMount(func() func() { mounts++; return func() { cleanups++ } })
				return div(Class("h-full text-[12px]"), Text(fmt.Sprintf("Header %d/%d", page, pages)))
			})
		}
		o.Footer = func(page, pages int) Node {
			if page == 1 {
				return nil
			}
			return div(Class("h-full text-[12px]"), Text(fmt.Sprintf("Footer %d", page)))
		}
	})
	if len(pages) != 3 {
		t.Fatalf("%d pages, want 3", len(pages))
	}
	if mounts != 1 || cleanups != 1 || builds != 3 {
		t.Errorf("the header mounted %d times, cleaned up %d times and built %d times; want 1, 1 and 3", mounts, cleanups, builds)
	}
	text := pdftest.Text(t, printPDF(t, pages, 400, 1000))
	got := strings.Split(strings.TrimRight(text, "\f"), "\f")
	want := []string{"Header 1/3", "Header 2/3\nFooter 2", "Header 3/3\nFooter 3"}
	if len(got) != len(want) {
		t.Fatalf("pdftotext finds %d pages, want %d: %q", len(got), len(want), text)
	}
	for i := range want {
		if s := strings.Join(strings.Fields(got[i]), " "); s != strings.Join(strings.Fields(want[i]), " ") {
			t.Errorf("page %d: text %q, want %q", i+1, s, want[i])
		}
	}
}

// BenchmarkPaginateMargins lays out a document of 200 pages with a
// header and a numbered footer: the margins' trees render 400 nodes.
func BenchmarkPaginateMargins(b *testing.B) {
	var kids []Child
	for i := range 400 {
		kids = append(kids, div(Class("h-[450px] p-4"), p(Text(fmt.Sprintf("Block %d", i)))))
	}
	root := div(kids...)
	o := PrintOptions{Config: Config{Fonts: testFonts}, Paper: gfx.Size{W: 800, H: 1000},
		Margin: layout.Insets{Top: 50, Right: 40, Bottom: 50, Left: 40},
		Header: func(page, pages int) Node {
			return div(Class("flex h-full items-center justify-between border-b border-[#cccccc] px-[40px] text-[12px]"),
				span(Text("Quarterly report")), span(Text("Confidential")))
		},
		Footer: func(page, pages int) Node {
			return div(Class("flex h-full items-center justify-end px-[40px] text-[12px]"), Text(fmt.Sprintf("Page %d of %d", page, pages)))
		},
	}
	b.ReportAllocs()
	for b.Loop() {
		if pages, err := Paginate(root, o); err != nil || len(pages) != 200 {
			b.Fatal(len(pages), err)
		}
	}
}

func TestPrintSnapshotLiveState(t *testing.T) {
	// A counter incremented in the window, with a Value read by a TextFn,
	// is printed as it shows: the new count. The window's tree is left as
	// it was: no build, no frame owed, no effect run again or cleaned up,
	// the ref still on the window's element.
	var (
		ref                ElementRef
		setCount           Setter[int]
		val                *Value[int]
		effects, cleanups  int
		builds, itemBuilds int
	)
	item := func() Node {
		itemBuilds++
		UseEffect(func() func() { effects++; return func() { cleanups++ } })
		return p(Class("print:font-bold"), Text("an item"))
	}
	app := Component(func() Node {
		builds++
		n, set := UseState(0)
		setCount = set
		val = UseValue(1)
		ref = UseElementRef()
		UseEffect(func() func() { effects++; return func() { cleanups++ } }, n)
		return div(AttachRef(ref), Class("p-4"),
			p(Text(fmt.Sprintf("Count: %d", n))),
			p(TextFn(func() string { return fmt.Sprintf("Value %d", val.Get()) })),
			Component(item),
			div(Class("hidden print:block"), Text("Printed only")))
	})
	tr := newTestTree(t, 400, 300, app, nil)
	tr.Frame()
	tr.FlushEffects()
	setCount.Set(5)
	val.Set(7)
	tr.Frame()
	tr.FlushEffects()
	frame, b0, i0, e0, c0 := tr.LastFrame(), builds, itemBuilds, effects, cleanups
	bounds := ref.Bounds()

	root := Snapshot(ref)
	if root == nil {
		t.Fatal("Snapshot of a mounted element is nil")
	}
	pages := paginate(t, 400, 600, root)
	text := pdftest.Text(t, printPDF(t, pages, 400, 600))
	for _, s := range []string{"Count: 5", "Value 7", "an item", "Printed only"} {
		if !strings.Contains(text, s) {
			t.Errorf("the printed page has no %q: %q", s, text)
		}
	}
	if builds != b0 || itemBuilds != i0 || effects != e0 || cleanups != c0 {
		t.Errorf("printing built (%d, %d) or ran effects (%d) or cleanups (%d); want none of them again (%d, %d, %d, %d)",
			builds, itemBuilds, effects, cleanups, b0, i0, e0, c0)
	}
	if tr.Dirty() || tr.LastFrame() != frame {
		t.Error("printing left the window's tree with work to do, or another frame")
	}
	if got := ref.Bounds(); got != bounds || ref.element() == nil || ref.element().tree != tr {
		t.Errorf("the ref moved: bounds %v, want %v, element %v", got, bounds, ref.element())
	}
	// The window goes on with its state.
	setCount.Update(func(n int) int { return n + 1 })
	tr.Frame()
	if text := tr.Inspect(); !strings.Contains(dump(&text), "Count: 6") {
		t.Errorf("the window after printing:\n%s", dump(&text))
	}
	if Snapshot(ElementRef{}) != nil {
		t.Error("Snapshot of a ref attached to nothing is not nil")
	}
}

func TestPrintSnapshotFromHandler(t *testing.T) {
	// The window's Print button prints what the window shows after two
	// clicks and some typing: the count and the field's value, which no
	// prop holds (the field is uncontrolled).
	var pages []PrintPage
	var perr error
	effects := 0
	app := Component(func() Node {
		n, set := UseState(0)
		ref := UseElementRef()
		UseEffect(func() func() { effects++; return nil }, n)
		return div(AttachRef(ref), Class("flex flex-col gap-2 p-2"),
			button(Key("inc"), Class("print:hidden h-[30px]"), On("click", func(MouseEvent) { set.Update(func(n int) int { return n + 1 }) }), Text("Add")),
			p(Text(fmt.Sprintf("Count: %d", n))),
			input(Key("f"), Class("h-[30px] w-[200px]"), DefaultValue("")),
			button(Key("print"), Class("print:hidden h-[30px]"), On("click", func(MouseEvent) {
				pages, perr = Paginate(Snapshot(ref), PrintOptions{Config: Config{Fonts: testFonts}, Paper: gfx.Size{W: 400, H: 600}})
			}), Text("Print")))
	})
	x := newInput(t, app, 400, 300)
	x.w.SetFocused(true)
	x.b.Drain(x.h)
	x.click(x.center("inc"))
	x.click(x.center("inc"))
	x.click(x.center("f"))
	x.typeText("draft")
	x.frame()
	e0 := effects
	x.click(x.center("print"))
	if perr != nil || len(pages) != 1 {
		t.Fatalf("Paginate in the handler: %d pages, %v", len(pages), perr)
	}
	text := pdftest.Text(t, printPDF(t, pages, 400, 600))
	if !strings.Contains(text, "Count: 2") || !strings.Contains(text, "draft") || strings.Contains(text, "Print") {
		t.Errorf("the printed page: %q; want the count of 2, the field's draft, no buttons", text)
	}
	if effects != e0 {
		t.Errorf("printing ran %d effects", effects-e0)
	}
	if got := x.value("f"); got != "draft" {
		t.Errorf("the field's value after printing is %q", got)
	}
}

func TestPrintSnapshotScrollOffsets(t *testing.T) {
	// A scroll container prints at the offset it has in the window, as
	// Chromium prints an overflow box; a VirtualList scrolled to item 500
	// prints the items the window shows, though its snapshot holds only
	// the items it built, one after another. The window keeps its
	// offsets.
	var ref, box, list ElementRef
	app := Component(func() Node {
		ref, box, list = UseElementRef(), UseElementRef(), UseElementRef()
		item := func(i int) Node {
			bg := "bg-[#ffffff]"
			switch i {
			case 500:
				bg = "bg-[#ff0000]"
			case 501:
				bg = "bg-[#00ff00]"
			}
			return div(Class("h-[20px] text-[12px] "+bg), Text(fmt.Sprintf("Item %d", i)))
		}
		return div(AttachRef(ref),
			div(AttachRef(box), Class("h-[100px] w-[200px] overflow-auto"),
				block("100", "bg-[#ff0000]"), block("100", "bg-[#00ff00]"), block("100", "bg-[#0000ff]")),
			VirtualList(1000, func(int) float32 { return 20 }, item, AttachRef(list), Class("h-[100px] w-[200px]")))
	})
	tr := newTestTree(t, 400, 400, app, nil)
	tr.Frame()
	box.ScrollTo(0, 100)
	list.ScrollTo(0, 500*20)
	for i := 0; i < 4 && tr.Dirty(); i++ {
		tr.Frame()
	}
	if _, y := list.ScrollOffset(); y != 10000 {
		t.Fatalf("the list scrolled to %g, want 10000", y)
	}
	img := rasterPage(paginate(t, 400, 600, Snapshot(ref))[0], 400, 600)
	red, green := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 255, 0, 255}
	for _, c := range []struct {
		x, y int
		want color.RGBA
		what string
	}{
		{150, 5, green, "the box's top"},
		{150, 95, green, "the box's bottom"},
		{150, 105, red, "item 500 at the list's top"},
		{150, 125, green, "item 501 below it"},
	} {
		if got := img.RGBAAt(c.x, c.y); got != c.want {
			t.Errorf("%s: (%d,%d) is %v, want %v", c.what, c.x, c.y, got, c.want)
		}
	}
	if _, y := box.ScrollOffset(); y != 100 {
		t.Errorf("the window's box scrolled to %g after printing, want 100", y)
	}
}

func TestPrintSnapshotInheritsFromAncestors(t *testing.T) {
	// The printed element takes the text styles its ancestors pass down,
	// from their classes evaluated on paper (their print: variants), and
	// nothing else of them: not their background or padding.
	var ref ElementRef
	app := Component(func() Node {
		ref = UseElementRef()
		return div(Class("bg-[#0000ff] p-[50px] text-[#ff0000] print:text-[#00ff00] text-[30px] print:hidden"),
			div(Class("p-2"), p(AttachRef(ref), Text("HHHH"))))
	})
	tr := newTestTree(t, 400, 300, app, nil)
	tr.Frame()
	img := rasterPage(paginate(t, 400, 600, Snapshot(ref))[0], 400, 600)
	if c := img.RGBAAt(200, 200); c != (color.RGBA{255, 255, 255, 255}) {
		t.Errorf("the page is %v, want the canvas: an ancestor's background is not printed", c)
	}
	x0, y0, x1, y1 := 400, 600, 0, 0
	for y := range 600 {
		for x := range 400 {
			if c := img.RGBAAt(x, y); c.G > 200 && c.R < 80 && c.B < 80 {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
			}
		}
	}
	if x1 < x0 {
		t.Fatal("no green text: the ancestors' print:text color is not inherited")
	}
	if h := y1 - y0 + 1; h < 18 || x0 > 10 || y0 > 20 {
		t.Errorf("the text is %d px tall at (%d, %d); want the ancestors' 30px font, at the page's top-left (no padding of theirs)", h, x0, y0)
	}
}

func TestPrintSnapshotFloating(t *testing.T) {
	// Popovers open in the window print where they show, relative to the
	// printed element (here 100px below the window's top): a fixed one in
	// a Portal on every page, as Chromium repeats fixed boxes, an absolute
	// one once, with the document.
	var ref, a1, a2 ElementRef
	below := func(a *ElementRef) func(FloatInput) FloatResult {
		return func(in FloatInput) FloatResult { return FloatResult{X: in.Anchor.X, Y: in.Anchor.Bottom()} }
	}
	app := Component(func() Node {
		ref, a1, a2 = UseElementRef(), UseElementRef(), UseElementRef()
		return div(block("100"),
			div(AttachRef(ref), Class("relative"),
				button(AttachRef(a1), Class("absolute left-[50px] top-[50px] w-[60px] h-[30px]")),
				button(AttachRef(a2), Class("absolute left-[200px] top-[300px] w-[60px] h-[30px]")),
				block("700"), block("700"),
				Portal(div(Floating(FloatOptions{Anchor: a1, Place: below(&a1)}), Class("fixed top-0 left-0 w-[80px] h-[40px] bg-[#ff0000]"))),
				div(Floating(FloatOptions{Anchor: a2, Place: below(&a2)}), Class("absolute top-0 left-0 w-[80px] h-[40px] bg-[#00ff00]"))))
	})
	tr := newTestTree(t, 400, 300, app, nil)
	tr.Frame()
	pages := paginate(t, 400, 1000, Snapshot(ref))
	if len(pages) != 2 {
		t.Fatalf("%d pages, want 2", len(pages))
	}
	red, green, white := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 255, 0, 255}, color.RGBA{255, 255, 255, 255}
	p0, p1 := rasterPage(pages[0], 400, 1000), rasterPage(pages[1], 400, 1000)
	for _, c := range []struct {
		img  *image.RGBA
		x, y int
		want color.RGBA
		what string
	}{
		{p0, 90, 100, red, "the fixed popover below its anchor on page 1"},
		{p1, 90, 100, red, "the fixed popover on page 2"},
		{p0, 240, 350, green, "the absolute popover below its anchor on page 1"},
		{p1, 240, 350, white, "no absolute popover on page 2"},
	} {
		if got := c.img.RGBAAt(c.x, c.y); got != c.want {
			t.Errorf("%s: (%d,%d) is %v, want %v", c.what, c.x, c.y, got, c.want)
		}
	}
}

func TestPrintLiveTexture(t *testing.T) {
	// A texture given to Paginate itself (not in a Snapshot), in the
	// document and in a margin: the pages keep the frame it showed when they
	// were made, though the producer draws again in its buffer, which the
	// next frame of the window released.
	var tex *Texture
	told := 0
	show := func() Node { return texture(tex, Class("w-40 h-20 bg-black")) }
	x := newWinHarness(t, Options{Root: Component(func() Node {
		tex = UseTexture()
		tex.OnResize(func(TextureSize) { told++ })
		return div(Class("p-4"), show())
	})})
	buf := solid(8, 4, texRed)
	var rel texReleases
	if err := tex.SubmitImage(buf, rel.fn("red")); err != nil {
		t.Fatal(err)
	}
	x.drain()
	size, was := tex.Size(), told
	pages := paginate(t, 400, 300, div(Class("w-80 h-60"), texture(tex, Class("w-80 h-40")), show()), func(o *PrintOptions) {
		o.Margin.Top, o.Header = 100, func(int, int) Node { return show() }
	})
	if told != was || tex.Size() != size {
		t.Errorf("printing told the producer of a size %d times, Size is %+v, want none and %+v", told-was, tex.Size(), size)
	}
	if err := tex.SubmitImage(solid(8, 4, texGreen), nil); err != nil {
		t.Fatal(err)
	}
	x.drain()
	if got := rel.got(t, tex); got != "red" {
		t.Fatalf("released %q, want red: the pages hold the producer's frame", got)
	}
	copy(buf.Pix, solid(8, 4, texGreen).Pix)
	img := rasterPage(pages[0], 400, 300)
	for name, at := range map[string]image.Point{"document": {80, 140}, "header": {80, 40}} {
		if c := img.RGBAAt(at.X, at.Y); c != texRed {
			t.Errorf("the texture of the %s prints %v after its buffer was drawn in again, want the red frame", name, c)
		}
	}
}

func TestPrintSnapshotTexture(t *testing.T) {
	// A texture prints the frame it shows, a copy: the window's next frame
	// does not change the snapshot taken before it. Before its first frame
	// it prints nothing (its background).
	var tex *Texture
	var ref ElementRef
	app := Component(func() Node {
		tex, ref = UseTexture(), UseElementRef()
		return div(AttachRef(ref), Class("p-4"), texture(tex, Class("w-40 h-20 bg-black")))
	})
	x := newWinHarness(t, Options{Root: app})
	at := func(n Node) color.RGBA {
		return rasterPage(paginate(t, 400, 300, n)[0], 400, 300).RGBAAt(96, 56)
	}
	if c := at(Snapshot(ref)); c != (color.RGBA{0, 0, 0, 255}) {
		t.Errorf("a texture without a frame prints %v, want its background", c)
	}
	if err := tex.SubmitImage(solid(8, 4, texRed), nil); err != nil {
		t.Fatal(err)
	}
	x.drain()
	snap := Snapshot(ref)
	if err := tex.SubmitImage(solid(8, 4, texGreen), nil); err != nil {
		t.Fatal(err)
	}
	x.drain()
	if c := x.pixel(96, 56); c != texGreen {
		t.Fatalf("the window shows %v, want the green frame", c)
	}
	if c := at(snap); c != texRed {
		t.Errorf("the snapshot taken over the red frame prints %v", c)
	}
	if c := at(Snapshot(ref)); c != texGreen {
		t.Errorf("a snapshot of the green frame prints %v", c)
	}
}
