package core

import (
	"image"
	"testing"

	"github.com/kuronosu/tela/internal/gfx/raster"
)

// What a page shows of a box that another page has too, against Chromium: the
// columns ("x: y0-y1 color, ...") are Chromium's, from Page.printToPDF with a
// page of 400x300 and pdftoppm -r 96 -aa no.

// printScene is a document and the columns of each of its pages.
type printScene struct {
	name  string
	root  Node
	pages [][]string
}

func checkPrintScenes(t *testing.T, scenes []printScene) {
	t.Helper()
	for _, s := range scenes {
		pages := paginate(t, 400, 300, s.root)
		if len(pages) != len(s.pages) {
			t.Errorf("%s: %d pages, want %d", s.name, len(pages), len(s.pages))
			continue
		}
		for i, cols := range s.pages {
			wantRuns(t, s.name+", page "+string(rune('1'+i)), rasterPage(pages[i], 400, 300), cols...)
		}
	}
}

// What a box draws outside itself (shadows, outlines, filters) crosses the
// end of its page: it is seen in the room left there, over the end of the
// page before, and not past a box that clips its overflow, whose filters it
// does not clip.
func TestPrintShadowsAcrossPages(t *testing.T) {
	k := func(classes ...string) Node { return block("120", append(classes, "bg-[#ff00ff]")...) }
	checkPrintScenes(t, []printScene{
		{"shadow over the end", div(Text(" "), block("270", "bg-[#cccccc]"), div(Class("h-[20px] bg-[#0000ff] shadow-[0_30px_0_#ff0000]")), k("w-1/2")), [][]string{
			{"100: 0-270 cccccc, 270-290 0000ff, 290-300 ffffff", "300: 0-270 cccccc, 270-290 0000ff, 290-300 ffffff"},
			{"100: 0-120 ff00ff, 120-300 ffffff", "300: 0-20 ff0000, 20-300 ffffff"},
		}},
		{"shadow in the room", div(Text(" "), block("100", "bg-[#cccccc]"), block("150", "bg-[#0000ff] shadow-[0_20px_0_#ff0000]"), k("w-1/2")), [][]string{
			{"100: 0-100 cccccc, 100-250 0000ff, 250-270 ff0000, 270-300 ffffff", "300: 0-100 cccccc, 100-250 0000ff, 250-270 ff0000, 270-300 ffffff"},
			{"100: 0-120 ff00ff, 120-300 ffffff", "300: 0-300 ffffff"},
		}},
		{"shadow past the room", div(Text(" "), block("200", "bg-[#cccccc]"), div(Class("h-[50px] bg-[#0000ff] shadow-[0_70px_0_#ff0000]")), k("w-1/2")), [][]string{
			{"100: 0-200 cccccc, 200-250 0000ff, 250-270 ffffff, 270-300 ff0000", "300: 0-200 cccccc, 200-250 0000ff, 250-270 ffffff, 270-300 ff0000"},
			{"100: 0-120 ff00ff, 120-300 ffffff", "300: 0-20 ff0000, 20-300 ffffff"},
		}},
		{"outline over the end", div(Text(" "), block("270", "bg-[#cccccc]"), div(Class("h-[20px] bg-[#0000ff] outline-[30px] outline-[#ff0000]")), k("w-1/2")), [][]string{
			{"100: 0-240 cccccc, 240-270 ff0000, 270-290 0000ff, 290-300 ff0000", "300: 0-240 cccccc, 240-270 ff0000, 270-290 0000ff, 290-300 ff0000"},
			{"100: 0-20 ff0000, 20-120 ff00ff, 120-300 ffffff", "300: 0-20 ff0000, 20-300 ffffff"},
		}},
		{"shadow up, full", div(Text(" "), block("180", "w-[50%] bg-[#cccccc]"), k("w-1/2"), k("shadow-[0_-30px_0_#ff0000]")), [][]string{
			{"100: 0-180 cccccc, 180-270 ff00ff, 270-300 ff0000", "300: 0-270 ffffff, 270-300 ff0000"},
			{"100: 0-120 ff00ff, 120-300 ffffff", "300: 0-120 ff00ff, 120-300 ffffff"},
		}},
		{"shadow up, big", div(Text(" "), block("100", "bg-[#cccccc]"), k("w-1/2"), k("shadow-[0_-130px_0_#ff0000]")), [][]string{
			{"100: 0-100 cccccc, 100-170 ff00ff, 170-290 ff0000, 290-300 ffffff", "300: 0-100 cccccc, 100-170 ffffff, 170-290 ff0000, 290-300 ffffff"},
			{"100: 0-120 ff00ff, 120-300 ffffff", "300: 0-120 ff00ff, 120-300 ffffff"},
		}},
		{"shadow up in a split card", div(Text(" "), block("100", "bg-[#cccccc]"), div(Class("bg-[#808080] p-[10px]"), k("w-1/2"), k("shadow-[0_-30px_0_#ff0000]"))), [][]string{
			{"100: 0-100 cccccc, 100-110 808080, 110-230 ff00ff, 230-270 808080, 270-300 ff0000", "390: 0-100 cccccc, 100-300 808080"},
			{"100: 0-120 ff00ff, 120-130 808080, 130-300 ffffff", "390: 0-130 808080, 130-300 ffffff"},
		}},
		{"shadow of a split box over the end", div(Text(" "), block("100", "bg-[#cccccc]"), div(Class("bg-[#0000ff] shadow-[0_20px_0_#ff0000]"), k("w-1/2"), k("w-1/2"), k("w-1/2"), div(Class("h-[50px]"))), k("w-1/2")), [][]string{
			{"100: 0-100 cccccc, 100-220 ff00ff, 220-300 0000ff", "300: 0-100 cccccc, 100-300 0000ff"},
			{"100: 0-240 ff00ff, 240-290 0000ff, 290-300 ff0000", "300: 0-290 0000ff, 290-300 ff0000"},
			{"100: 0-120 ff00ff, 120-300 ffffff", "300: 0-10 ff0000, 10-300 ffffff"},
		}},
		{"shadow in an item", div(Text(" "), block("100", "bg-[#cccccc]"), div(Class("flex items-start"), div(Class("flex-1"), block("130", "bg-[#0000ff] shadow-[0_20px_0_#ff0000]"), k("w-1/2")), div(Class("flex-1"), k("w-1/2"), k("w-1/2")))), [][]string{
			{"100: 0-100 cccccc, 100-230 0000ff, 230-250 ff0000, 250-300 ffffff", "300: 0-100 cccccc, 100-300 ffffff"},
			{"100: 0-300 ffffff", "300: 0-300 ffffff"},
		}},
		{"shadow, clipped card", div(Text(" "), block("100", "bg-[#cccccc]"), div(Class("bg-[#808080] overflow-hidden p-[10px]"), k("w-1/2"), k("shadow-[0_-30px_0_#ff0000]"))), [][]string{
			{"100: 0-100 cccccc, 100-110 808080, 110-230 ff00ff, 230-300 808080", "250: 0-100 cccccc, 100-300 808080"},
			{"100: 0-120 ff00ff, 120-130 808080, 130-300 ffffff", "250: 0-120 ff00ff, 120-130 808080, 130-300 ffffff"},
		}},
		{"shadow down, clipped card", div(Text(" "), block("100", "bg-[#cccccc]"), div(Class("bg-[#808080] overflow-hidden p-[10px]"), k("h-[180px] shadow-[0_30px_0_#ff0000]"), k("w-1/2"))), [][]string{
			{"100: 0-100 cccccc, 100-110 808080, 110-290 ff00ff, 290-300 ff0000", "250: 0-100 cccccc, 100-110 808080, 110-290 ff00ff, 290-300 ff0000"},
			{"100: 0-120 ff00ff, 120-130 808080, 130-300 ffffff", "250: 0-130 808080, 130-300 ffffff"},
		}},
	})
}

// The absolute children of a box split across pages are where they would be
// in the box on one page, cut with it, their content broken as a flow.
func TestPrintAbsoluteInSplitBox(t *testing.T) {
	k := func(classes ...string) Node { return block("120", append(classes, "bg-[#ff00ff]")...) }
	checkPrintScenes(t, []printScene{
		{"abs top", div(Text(" "), block("100", "bg-[#cccccc]"), div(Class("bg-[#808080] relative"), k("w-1/2"), k("w-1/2"), k("w-1/2"), div(Class("bg-[#0000ff] absolute right-[0px] w-[25%] top-[300px] h-[40px]"))), block("50", "bg-[#000000]")), [][]string{
			{"100: 0-100 cccccc, 100-220 ff00ff, 220-300 808080", "350: 0-100 cccccc, 100-300 808080"},
			{"100: 0-240 ff00ff, 240-290 000000, 290-300 ffffff", "350: 0-100 808080, 100-140 0000ff, 140-240 808080, 240-290 000000, 290-300 ffffff"},
		}},
		{"abs bottom", div(Text(" "), block("100", "bg-[#cccccc]"), div(Class("bg-[#808080] relative"), k("w-1/2"), k("w-1/2"), k("w-1/2"), div(Class("bg-[#0000ff] absolute right-[0px] w-[25%] bottom-[0px] h-[40px]"))), block("50", "bg-[#000000]")), [][]string{
			{"100: 0-100 cccccc, 100-220 ff00ff, 220-300 808080", "350: 0-100 cccccc, 100-300 808080"},
			{"100: 0-240 ff00ff, 240-290 000000, 290-300 ffffff", "350: 0-200 808080, 200-240 0000ff, 240-290 000000, 290-300 ffffff"},
		}},
		{"abs inset", div(Text(" "), block("100", "bg-[#cccccc]"), div(Class("bg-[#808080] relative"), k("w-1/2"), k("w-1/2"), k("w-1/2"), div(Class("bg-[#0000ff] absolute right-[0px] w-[25%] top-[10px] bottom-[10px]"))), block("50", "bg-[#000000]")), [][]string{
			{"100: 0-100 cccccc, 100-220 ff00ff, 220-300 808080", "350: 0-100 cccccc, 100-110 808080, 110-300 0000ff"},
			{"100: 0-240 ff00ff, 240-290 000000, 290-300 ffffff", "350: 0-230 0000ff, 230-240 808080, 240-290 000000, 290-300 ffffff"},
		}},
		{"abs static", div(Text(" "), block("100", "bg-[#cccccc]"), div(Class("bg-[#808080] relative"), k("w-1/2"), k("w-1/2"), div(Class("bg-[#0000ff] absolute right-[0px] w-[25%] h-[40px]")), k("w-1/2")), block("50", "bg-[#000000]")), [][]string{
			{"100: 0-100 cccccc, 100-220 ff00ff, 220-300 808080", "350: 0-100 cccccc, 100-300 808080"},
			{"100: 0-240 ff00ff, 240-290 000000, 290-300 ffffff", "350: 0-120 808080, 120-160 0000ff, 160-240 808080, 240-290 000000, 290-300 ffffff"},
		}},
		{"abs lines, divs", div(Text(" "), block("100", "bg-[#cccccc]"), div(Class("bg-[#808080] relative"), k("w-1/2"), k("w-1/2"), k("w-1/2"), div(Class("bg-[#0000ff] text-[16px] leading-[20px] font-mono text-transparent absolute right-[0px] w-[25%] top-[130px] p-[5px]"), block("20", "bg-[#00ff00]"), block("20", "bg-[#ffff00]"), block("20", "bg-[#00ffff]"), block("20", "bg-[#00ff00]"), block("20", "bg-[#ffff00]"))), block("50", "bg-[#000000]")), [][]string{
			{"100: 0-100 cccccc, 100-220 ff00ff, 220-300 808080", "301: 0-100 cccccc, 100-230 808080, 230-300 0000ff"},
			{"100: 0-240 ff00ff, 240-290 000000, 290-300 ffffff", "301: 0-45 0000ff, 45-240 808080, 240-290 000000, 290-300 ffffff"},
		}},
		{"abs scenes on three pages", div(Text(" "), block("100", "bg-[#cccccc]"), div(Class("bg-[#808080] relative"), k("w-1/2"), k("w-1/2"), k("w-1/2"), k("w-1/2"), k("w-1/2"), k("w-1/2"), div(Class("bg-[#0000ff] absolute right-[0px] w-[25%] top-[150px] bottom-[20px]"))), block("50", "bg-[#000000]")), [][]string{
			{"100: 0-100 cccccc, 100-220 ff00ff, 220-300 808080", "350: 0-100 cccccc, 100-250 808080, 250-300 0000ff"},
			{"100: 0-240 ff00ff, 240-300 808080", "350: 0-300 0000ff"},
			{"100: 0-240 ff00ff, 240-300 808080", "350: 0-300 0000ff"},
			{"100: 0-120 ff00ff, 120-170 000000, 170-300 ffffff", "350: 0-100 0000ff, 100-120 808080, 120-170 000000, 170-300 ffffff"},
		}},
		{"abs in abs", div(Text(" "), block("100", "bg-[#cccccc]"), div(Class("bg-[#808080] relative"), k("w-1/2"), k("w-1/2"), k("w-1/2"), div(Class("bg-[#0000ff] absolute right-[0px] w-[25%] top-[170px] h-[100px]"), div(Class("absolute left-[0px] top-[20px] w-[20px] h-[50px] bg-[#00ff00]")))), block("50", "bg-[#000000]")), [][]string{
			{"303: 0-100 cccccc, 100-270 808080, 270-290 0000ff, 290-300 00ff00", "350: 0-100 cccccc, 100-270 808080, 270-300 0000ff"},
			{"303: 0-40 00ff00, 40-70 0000ff, 70-240 808080, 240-290 000000, 290-300 ffffff", "350: 0-70 0000ff, 70-240 808080, 240-290 000000, 290-300 ffffff"},
		}},
	})
}

// A line of an absolute box that a page's end would tear goes to the next page,
// so its content may go on after its container: at the top of the pages that
// follow, or of one added for it. In a container that clips, with content in
// flow, it is cut where the page ends instead.
func TestPrintAbsolutePastItsBox(t *testing.T) {
	col := func(classes string) Node {
		kids := []Child{Class("absolute top-0 w-[100px] " + classes)}
		for i := range 21 {
			kids = append(kids, block("28", []string{"bg-[#ff0000]", "bg-[#00ff00]", "bg-[#0000ff]"}[i%3]))
		}
		return div(kids...)
	}
	const (
		p1 = "350: 0-28 ff0000, 28-56 00ff00, 252-280 ff0000, 280-300 c0c0c0"
		p2 = "350: 0-28 00ff00, 28-56 0000ff, 252-280 00ff00, "
	)
	after, box := block("120", "bg-[#ff00ff]"), "relative h-[590px] bg-[#c0c0c0]"
	checkPrintScenes(t, []printScene{
		{"a page for it", div(div(Class(box), col("right-0"))), [][]string{
			{p1}, {p2 + "280-290 c0c0c0, 290-300 ffffff"}, {"1: 0-300 ffffff", "350: 0-28 0000ff, 28-300 ffffff"},
		}},
		{"over what follows", div(div(Class(box), col("right-0")), after), [][]string{
			{p1}, {p2 + "280-290 c0c0c0, 290-300 ffffff"}, {"1: 0-120 ff00ff, 120-300 ffffff", "350: 0-28 0000ff, 28-120 ff00ff, 120-300 ffffff"},
		}},
		{"under a positioned box", div(div(Class(box), col("right-0")), div(Class("relative"), after)), [][]string{
			{p1}, {p2 + "280-290 c0c0c0, 290-300 ffffff"}, {"350: 0-120 ff00ff, 120-300 ffffff"},
		}},
		{"in a box that clips", div(div(Class("overflow-hidden "+box), col("right-0")), after), [][]string{
			{p1}, {p2 + "280-290 c0c0c0, 290-300 ffffff"}, {"350: 0-28 0000ff, 28-120 ff00ff, 120-300 ffffff"},
		}},
		{"in an item of a row", div(div(Class("flex bg-[#800080]"), div(Class("flex-1"), block("100", "bg-[#008080]")), div(Class("flex-1 "+box), col("right-0"))), after), [][]string{
			{p1}, {p2 + "280-290 c0c0c0, 290-300 ffffff"}, {"1: 0-120 ff00ff, 120-300 ffffff", "350: 0-28 0000ff, 28-120 ff00ff, 120-300 ffffff"},
		}},
		{"in the room below its box", div(div(Class("relative h-[560px] bg-[#c0c0c0]"), col("right-0 h-[560px]")), after), [][]string{
			{p1}, {"1: 0-260 c0c0c0, 260-300 ffffff", p2 + "280-300 ffffff"}, {"350: 0-28 0000ff, 28-120 ff00ff, 120-300 ffffff"},
		}},
		{"cut in a box that clips", div(div(Class("overflow-hidden "+box), block("590"), col("right-0"))), [][]string{
			{"350: 0-28 ff0000, 252-280 ff0000, 280-300 00ff00"}, {"350: 0-8 00ff00, 8-36 0000ff, 260-288 0000ff, 288-290 c0c0c0, 290-300 ffffff"},
		}},
	})
}

// The fill of a page draws a box with a filter also where no part of the
// document goes on into it: at the edge of an opaque box, and beside a header.
func TestPrintFilterInFill(t *testing.T) {
	for _, s := range []printScene{
		{"above a split box", div(div(Class("blur-sm h-[2px]")), div(Class("bg-[#ff0000]"), block("20"), block("300"))), [][]string{
			{"100: 0-2 ffffff, 2-300 ff0000"}, {"100: 0-300 ff0000"},
		}},
		{"around a header", div(Class("drop-shadow-xl"), div(Class("grid grid-cols-2"), div(),
			div(div(Class("table-header-group"), block("20", "bg-[#00ff00]")), block("200", "bg-[#0000ff]"), block("200", "bg-[#0000ff]")))), [][]string{
			{"300: 0-20 00ff00, 20-220 0000ff"}, {"300: 0-20 00ff00, 20-220 0000ff"},
		}},
	} {
		t.Run(s.name, func(t *testing.T) { checkPrintScenes(t, []printScene{s}) })
	}
}

// An absolute box does not break the pages around it by its break values, and
// a forced break in it breaks its content.
func TestPrintAbsoluteBreakValues(t *testing.T) {
	checkPrintScenes(t, []printScene{
		{"its own", div(div(Class("relative"), block("50", "bg-[#ff0000]"), div(Class("absolute top-[60px] right-0 w-[100px] h-[50px] bg-[#00ff00] break-before-page")), block("150", "bg-[#ffff00]")), block("50", "bg-[#ff00ff]")), [][]string{
			{"20: 0-50 ff0000, 50-200 ffff00, 200-250 ff00ff, 250-300 ffffff", "390: 0-50 ff0000, 50-60 ffff00, 60-110 00ff00, 110-200 ffff00"},
		}},
		{"inside", div(div(Class("relative h-[590px] bg-[#c0c0c0]"), div(Class("absolute top-0 right-0 w-[100px]"), block("28", "bg-[#ff0000]"), block("28", "bg-[#00ff00] break-before-page"), block("28", "bg-[#0000ff]")))), [][]string{
			{"390: 0-28 ff0000, 28-300 c0c0c0"}, {"390: 0-28 00ff00, 28-56 0000ff, 56-290 c0c0c0, 290-300 ffffff"},
		}},
	})
}

// A forced break in an item of a row ends the page for the row: the boxes
// around it, and the stretched items beside, fill it.
func TestPrintForcedBreaksInRow(t *testing.T) {
	checkPrintScenes(t, []printScene{
		{"forced in item, fits", div(Text(" "), block("100", "bg-[#cccccc]"), div(Class("flex items-start bg-[#808080]"), div(Class("flex-1"), div(Class("h-[40px] bg-[#ff00ff]")), div(Class("h-[40px] bg-[#0000ff] break-before-page"))), div(Class("flex-1"), div(Class("h-[30px] bg-[#ffff00]")))), block("50", "bg-[#000000]")), [][]string{
			{"50: 0-100 cccccc, 100-140 ff00ff, 140-300 808080", "250: 0-100 cccccc, 100-130 ffff00, 130-300 808080"},
			{"50: 0-40 0000ff, 40-90 000000, 90-300 ffffff", "250: 0-40 808080, 40-90 000000, 90-300 ffffff"},
		}},
		{"forced in item, fits, stretch", div(Text(" "), block("100", "bg-[#cccccc]"), div(Class("flex items-start bg-[#808080] items-stretch"), div(Class("flex-1"), div(Class("h-[40px] bg-[#ff00ff]")), div(Class("h-[40px] bg-[#0000ff] break-before-page"))), div(Class("flex-1 bg-[#ffff00]"), div(Class("h-[30px] bg-[#00ffff]")))), block("50", "bg-[#000000]")), [][]string{
			{"50: 0-100 cccccc, 100-140 ff00ff, 140-300 808080", "250: 0-100 cccccc, 100-130 00ffff, 130-300 ffff00"},
			{"50: 0-40 0000ff, 40-90 000000, 90-300 ffffff", "250: 0-40 ffff00, 40-90 000000, 90-300 ffffff"},
		}},
		{"two forced", div(Text(" "), block("100", "bg-[#cccccc]"), div(Class("flex items-start bg-[#808080]"), div(Class("flex-1"), div(Class("h-[40px] bg-[#ff00ff]")), div(Class("h-[40px] bg-[#0000ff] break-before-page")), div(Class("h-[40px] bg-[#00ff00] break-before-page"))), div(Class("flex-1"), div(Class("h-[30px] bg-[#ffff00]")))), block("50", "bg-[#000000]")), [][]string{
			{"50: 0-100 cccccc, 100-140 ff00ff, 140-300 808080", "250: 0-100 cccccc, 100-130 ffff00, 130-300 808080"},
			{"50: 0-40 0000ff, 40-300 808080", "250: 0-300 808080"},
			{"50: 0-40 00ff00, 40-90 000000, 90-300 ffffff", "250: 0-40 808080, 40-90 000000, 90-300 ffffff"},
		}},
		{"two forced, stretch", div(Text(" "), block("100", "bg-[#cccccc]"), div(Class("flex items-start bg-[#808080] items-stretch"), div(Class("flex-1"), div(Class("h-[40px] bg-[#ff00ff]")), div(Class("h-[40px] bg-[#0000ff] break-before-page")), div(Class("h-[40px] bg-[#00ff00] break-before-page"))), div(Class("flex-1 bg-[#ffff00]"), div(Class("h-[30px] bg-[#00ffff]")))), block("50", "bg-[#000000]")), [][]string{
			{"50: 0-100 cccccc, 100-140 ff00ff, 140-300 808080", "250: 0-100 cccccc, 100-130 00ffff, 130-300 ffff00"},
			{"50: 0-40 0000ff, 40-300 808080", "250: 0-300 ffff00"},
			{"50: 0-40 00ff00, 40-90 000000, 90-300 ffffff", "250: 0-40 ffff00, 40-90 000000, 90-300 ffffff"},
		}},
		{"forced in both", div(Text(" "), block("100", "bg-[#cccccc]"), div(Class("flex items-start bg-[#808080]"), div(Class("flex-1"), div(Class("h-[40px] bg-[#ff00ff]")), div(Class("h-[40px] bg-[#0000ff] break-before-page"))), div(Class("flex-1"), div(Class("h-[60px] bg-[#ffff00]")), div(Class("h-[60px] bg-[#00ffff] break-before-page")))), block("50", "bg-[#000000]")), [][]string{
			{"50: 0-100 cccccc, 100-140 ff00ff, 140-300 808080", "250: 0-100 cccccc, 100-160 ffff00, 160-300 808080"},
			{"50: 0-40 0000ff, 40-60 808080, 60-110 000000, 110-300 ffffff", "250: 0-60 00ffff, 60-110 000000, 110-300 ffffff"},
		}},
		{"forced in a clipped row", div(Text(" "), block("100", "bg-[#cccccc]"), div(Class("flex items-start bg-[#808080] overflow-hidden"), div(Class("flex-1"), div(Class("h-[40px] bg-[#ff00ff]")), div(Class("h-[40px] bg-[#0000ff] break-before-page"))), div(Class("flex-1"), block("80", "bg-[#ffff00]"))), block("50", "bg-[#000000]")), [][]string{
			{"50: 0-100 cccccc, 100-140 ff00ff, 140-300 808080", "250: 0-100 cccccc, 100-180 ffff00, 180-300 808080"},
			{"50: 0-40 0000ff, 40-90 000000, 90-300 ffffff", "250: 0-40 808080, 40-90 000000, 90-300 ffffff"},
		}},
		{"forced in a nested row", div(Text(" "), block("100", "bg-[#cccccc]"), div(Class("flex items-start bg-[#808080]"), div(Class("flex-1"), div(Class("flex items-start bg-[#0000ff]"), div(Class("flex-1"), div(Class("h-[40px] bg-[#ff00ff]")), div(Class("h-[40px] bg-[#00ff00] break-before-page"))), div(Class("flex-1"), div(Class("h-[20px] bg-[#00ffff]"))))), div(Class("flex-1"), div(Class("h-[30px] bg-[#ffff00]")))), block("50", "bg-[#000000]")), [][]string{
			{"50: 0-100 cccccc, 100-140 ff00ff, 140-300 0000ff", "150: 0-100 cccccc, 100-120 00ffff, 120-300 0000ff", "250: 0-100 cccccc, 100-130 ffff00, 130-300 808080"},
			{"50: 0-40 00ff00, 40-90 000000, 90-300 ffffff", "150: 0-40 0000ff, 40-90 000000, 90-300 ffffff", "250: 0-40 808080, 40-90 000000, 90-300 ffffff"},
		}},
	})
}

// The background of the boxes around a row goes on beside the header that
// one of its items repeats.
func TestPrintBesideRepeatedHeader(t *testing.T) {
	k := func(classes ...string) Node { return block("120", append(classes, "bg-[#ff00ff]")...) }
	checkPrintScenes(t, []printScene{
		{"header in item", div(Text(" "), block("100", "bg-[#cccccc]"), div(Class("flex items-start bg-[#808080] p-[20px]"), div(Class("flex-1"), div(Class("grid grid-cols-[repeat(1,1fr)]"), div(Class("table-header-group"), div(Class("h-[30px] bg-[#ff0000]"))), k(), k(), k())), div(Class("flex-1 ml-[20px]"), k(), k())), block("50", "bg-[#000000]")), [][]string{
			{"50: 0-100 cccccc, 100-120 808080, 120-150 ff0000, 150-270 ff00ff, 270-300 808080", "150: 0-100 cccccc, 100-120 808080, 120-150 ff0000, 150-270 ff00ff, 270-300 808080", "250: 0-100 cccccc, 100-120 808080, 120-240 ff00ff, 240-300 808080", "390: 0-100 cccccc, 100-300 808080"},
			{"50: 0-30 ff0000, 30-270 ff00ff, 270-290 808080, 290-300 ffffff", "150: 0-30 ff0000, 30-270 ff00ff, 270-290 808080, 290-300 ffffff", "250: 0-120 ff00ff, 120-290 808080, 290-300 ffffff", "390: 0-290 808080, 290-300 ffffff"},
			{"50: 0-50 000000, 50-300 ffffff", "150: 0-50 000000, 50-300 ffffff", "250: 0-50 000000, 50-300 ffffff", "390: 0-50 000000, 50-300 ffffff"},
		}},
		{"header, columns beside", div(Text(" "), block("100", "bg-[#cccccc]"), div(Class("flex items-start bg-[#808080] p-[10px]"), div(Class("flex-1 bg-[#ffff00] p-[10px]"), div(Class("grid grid-cols-[repeat(1,1fr)]"), div(Class("table-header-group"), div(Class("h-[30px] bg-[#ff0000]"))), k(), k(), k())), div(Class("flex-1 ml-[20px]"), k(), k())), block("50", "bg-[#000000]")), [][]string{
			{"5: 0-100 cccccc, 100-300 808080", "15: 0-100 cccccc, 100-110 808080, 110-300 ffff00", "100: 0-100 cccccc, 100-110 808080, 110-120 ffff00, 120-150 ff0000, 150-270 ff00ff, 270-300 ffff00", "185: 0-100 cccccc, 100-110 808080, 110-120 ffff00, 120-150 ff0000, 150-270 ff00ff, 270-300 ffff00", "195: 0-100 cccccc, 100-110 808080, 110-300 ffff00", "250: 0-100 cccccc, 100-110 808080, 110-230 ff00ff, 230-300 808080", "395: 0-100 cccccc, 100-300 808080"},
			{"5: 0-290 808080, 290-300 ffffff", "15: 0-280 ffff00, 280-290 808080, 290-300 ffffff", "100: 0-30 ff0000, 30-270 ff00ff, 270-280 ffff00, 280-290 808080, 290-300 ffffff", "185: 0-30 ff0000, 30-270 ff00ff, 270-280 ffff00, 280-290 808080, 290-300 ffffff", "195: 0-280 ffff00, 280-290 808080, 290-300 ffffff", "250: 0-120 ff00ff, 120-290 808080, 290-300 ffffff", "395: 0-290 808080, 290-300 ffffff"},
			{"5: 0-50 000000, 50-300 ffffff", "15: 0-50 000000, 50-300 ffffff", "100: 0-50 000000, 50-300 ffffff", "185: 0-50 000000, 50-300 ffffff", "195: 0-50 000000, 50-300 ffffff", "250: 0-50 000000, 50-300 ffffff", "395: 0-50 000000, 50-300 ffffff"},
		}},
	})
}

// The parts of a page leave no line between them at the resolutions where
// their edges are inside a pixel: neither the strips of a row's items, that
// touch or in a translucent container, nor a part and the fill below it. Nor
// in an opaque container with anti-aliased edges, as a viewer draws a PDF.
func TestPrintSeamsAtPrinterResolutions(t *testing.T) {
	k := func() Node { return block("120", "mx-[10px] bg-[#ff00ff]") }
	col := func(bg string) Node { return div(Class("flex-1 "+bg), k(), k(), k()) }
	for _, s := range []struct {
		name, row, item string
		snap            bool
	}{
		{"opaque", "bg-[#202020]", "", true}, {"translucent", "bg-[#202020]/50", "", true}, {"items that touch", "", "bg-[#202020]", true},
		{"anti-aliased", "bg-[#202020]", "", false},
	} {
		pages := paginate(t, 400, 300, div(block("101", "bg-[#cccccc]"),
			div(Class("flex items-start "+s.row), col(s.item), col(s.item), col(s.item))))
		if len(pages) != 2 {
			t.Fatalf("%s: %d pages, want 2", s.name, len(pages))
		}
		for _, dpi := range []float32{96, 125, 150, 200, 300} {
			sc := dpi / 96
			for i, pg := range pages {
				img := image.NewRGBA(image.Rect(0, 0, int(400*sc), int(300*sc)))
				raster.Render(img, pg.List, raster.Options{Scale: sc, Workers: 1, SnapRects: s.snap})
				same := func(x0, y0, x1, y1 float32) {
					r := image.Rect(int(x0*sc), int(y0*sc), int(x1*sc), int(y1*sc))
					want := img.RGBAAt(r.Min.X, r.Min.Y)
					if want.R > 0xa0 {
						t.Errorf("%s, %v dpi, page %d: %v at %v, want the background", s.name, dpi, i+1, want, r.Min)
					}
					for y := r.Min.Y; y < r.Max.Y; y++ {
						for x := r.Min.X; x < r.Max.X; x++ {
							if c := img.RGBAAt(x, y); c != want {
								t.Errorf("%s, %v dpi, page %d: (%d,%d) is %v, want %v as around it", s.name, dpi, i+1, x, y, c, want)
								return
							}
						}
					}
				}
				same(125, 110, 142, 220) // between the items
				same(258, 110, 275, 220)
				if i == 0 {
					same(2, 104, 8, 300) // the part and the fill, beside the blocks
					same(0, 224, 400, 300)
				}
			}
		}
	}
}

// Nor is that edge painted over a block that covers the row.
func TestPrintRowSeamUnderABlock(t *testing.T) {
	col := func() Node { return div(Class("flex-1 p-[20px]"), block("500", "bg-[#ff00ff]")) }
	checkPrintScenes(t, []printScene{{"pulled up", div(div(Class("flex bg-[#c0c0c0]"), col(), col()), block("100", "mt-[-200px] bg-[#00ff00]")), [][]string{
		{"199: 0-300 c0c0c0", "200: 0-300 c0c0c0"},
		{"199: 0-40 c0c0c0, 40-140 00ff00, 140-240 c0c0c0, 240-300 ffffff", "200: 0-40 c0c0c0, 40-140 00ff00, 140-240 c0c0c0, 240-300 ffffff"},
	}}})
}

// An item stretched to its row is, on the pages after a break, as tall as what
// its fragments leave of the row's height, or as its content.
func TestPrintStretchedItemAfterBreak(t *testing.T) {
	sp, end := block("100", "bg-[#cccccc]"), block("50", "bg-[#000000]")
	pink := func(h string) Node { return block(h, "bg-[#ff00ff]") }
	forced := func(bg string) Node { return block("30", "break-before-page bg-["+bg+"]") }
	scene := func(row string, left Node, right ...Child) Node {
		return div(sp, div(Class(row+" bg-[#808080]"), left, div(append([]Child{Class("flex-1 bg-[#ffff00]"), block("30", "bg-[#00ffff]"), forced("#0000ff")}, right...)...)), end)
	}
	one := func(kids ...Child) Node { return div(append([]Child{Class("flex-1")}, kids...)...) }
	first := "250: 0-100 cccccc, 100-130 00ffff, 130-300 ffff00"
	short := [][]string{
		{"50: 0-100 cccccc, 100-250 ff00ff, 250-300 808080", first},
		{"50: 0-30 808080, 30-80 000000, 80-300 ffffff", "250: 0-30 0000ff, 30-80 000000, 80-300 ffffff"},
	}
	checkPrintScenes(t, []printScene{
		{"its content is taller", scene("flex", one(pink("150"))), short},
		{"in a grid", scene("grid grid-cols-2", one(pink("150"))), short},
		{"the row goes on", scene("flex", one(lines(18, "bg-[#ff00ff] text-[#ff00ff]"))), [][]string{
			{"50: 0-100 cccccc, 100-300 ff00ff", first},
			{"50: 0-160 ff00ff, 160-210 000000, 210-300 ffffff", "250: 0-30 0000ff, 30-160 ffff00, 160-210 000000, 210-300 ffffff"},
		}},
		{"two breaks", scene("flex", one(pink("190")), forced("#00ff00")), [][]string{
			{"50: 0-100 cccccc, 100-290 ff00ff, 290-300 808080", first},
			{"50: 0-300 808080", "250: 0-30 0000ff, 30-300 ffff00"},
			{"50: 0-30 808080, 30-80 000000, 80-300 ffffff", "250: 0-30 00ff00, 30-80 000000, 80-300 ffffff"},
		}},
		{"padding and border", scene("flex", one(pink("150")), Class("p-[10px] border-b-[5px] border-[#ff0000]")), [][]string{
			{"205: 0-100 cccccc, 100-110 ffff00, 110-140 00ffff, 140-300 ffff00", "250: 0-100 cccccc, 100-110 ffff00, 110-140 00ffff, 140-300 ffff00"},
			{"50: 0-45 808080, 45-95 000000, 95-300 ffffff", "205: 0-30 0000ff, 30-40 ffff00, 40-45 ff0000, 45-95 000000, 95-300 ffffff", "250: 0-30 0000ff, 30-40 ffff00, 40-45 ff0000, 45-95 000000, 95-300 ffffff"},
		}},
	})
}

// An absolute box that sticks out of the box it is placed in does not move
// where the pages end: they cut it, and go on with it.
func TestPrintAbsoluteOutOfItsBox(t *testing.T) {
	k := func() Node { return block("120", "w-1/2 bg-[#ff00ff]") }
	sp, end := block("100", "bg-[#cccccc]"), block("50", "bg-[#000000]")
	abs := func(classes string, kids ...Child) Node {
		return div(append([]Child{Class("absolute right-0 w-[100px] bg-[#0000ff] " + classes)}, kids...)...)
	}
	in := func(classes string, kids ...Child) Node {
		return div(append([]Child{Class("relative bg-[#808080] " + classes)}, kids...)...)
	}
	var cols []Child
	for i := range 7 {
		cols = append(cols, block("30", []string{"bg-[#ff0000]", "bg-[#00ff00]", "bg-[#00ffff]"}[i%3]))
	}
	row, yellow := "flex items-start bg-[#808080] ", block("40", "bg-[#ffff00]")
	rest := "100: 0-120 ff00ff, 120-300 ffffff"
	after := "100: 0-120 ff00ff, 120-170 000000, 170-300 ffffff"
	checkPrintScenes(t, []printScene{
		{"below", div(sp, in("h-[100px]", abs("top-[50px] h-[200px]")), end, k()), [][]string{
			{"100: 0-100 cccccc, 100-200 808080, 200-250 000000, 250-300 ffffff", "350: 0-100 cccccc, 100-150 808080, 150-300 0000ff"},
			{rest, "350: 0-50 0000ff, 50-300 ffffff"},
		}},
		{"its content", div(sp, in("h-[100px]", abs("top-[50px]", cols...)), end, k()), [][]string{
			{"100: 0-100 cccccc, 100-200 808080, 200-250 000000, 250-300 ffffff", "350: 0-100 cccccc, 100-150 808080, 150-180 ff0000, 180-210 00ff00, 210-240 00ffff, 240-270 ff0000, 270-300 00ff00"},
			{rest, "350: 0-30 00ffff, 30-60 ff0000, 60-300 ffffff"},
		}},
		{"above a page's top", div(sp, k(), in("h-[100px] break-before-page", abs("top-[-60px] h-[100px]")), end), [][]string{
			{"100: 0-100 cccccc, 100-220 ff00ff, 220-300 ffffff", "350: 0-100 cccccc, 100-240 ffffff, 240-300 0000ff"},
			{"100: 0-100 808080, 100-150 000000, 150-300 ffffff", "350: 0-40 0000ff, 40-100 808080, 100-150 000000, 150-300 ffffff"},
		}},
		{"on both sides of a gap", div(sp, k(), in("h-[20px]", abs("top-[10px] h-[80px]")), k(), end), [][]string{
			{"100: 0-100 cccccc, 100-220 ff00ff, 220-240 808080, 240-300 ffffff", "350: 0-100 cccccc, 100-220 ffffff, 220-230 808080, 230-300 0000ff"},
			{after, "350: 0-10 0000ff, 10-120 ffffff, 120-170 000000, 170-300 ffffff"},
		}},
		{"past the document", div(sp, in("h-[100px]", abs("top-[50px] h-[400px]"))), [][]string{
			{"100: 0-100 cccccc, 100-200 808080, 200-300 ffffff", "350: 0-100 cccccc, 100-150 808080, 150-300 0000ff"},
			{"100: 0-300 ffffff", "350: 0-250 0000ff, 250-300 ffffff"},
		}},
		{"past the document after a break", div(sp, block("150", "bg-[#ffff00]"), in("", k(), abs("top-[50px] h-[300px]"))), [][]string{
			{"100: 0-100 cccccc, 100-250 ffff00, 250-300 ffffff"},
			{rest, "350: 0-50 808080, 50-300 0000ff"},
			{"100: 0-300 ffffff", "350: 0-50 0000ff, 50-300 ffffff"},
		}},
		{"in an item", div(sp, div(Class(row), div(Class("flex-1"), k()), div(Class("flex-1 relative"), yellow, abs("top-[30px] h-[220px]"))), end, k()), [][]string{
			{"250: 0-100 cccccc, 100-140 ffff00, 140-220 808080, 220-270 000000, 270-300 ffffff", "350: 0-100 cccccc, 100-130 ffff00, 130-300 0000ff"},
			{rest, "350: 0-50 0000ff, 50-300 ffffff"},
		}},
		{"in an item of a broken row", div(sp, div(Class(row), div(Class("flex-1"), k(), k(), k()), div(Class("flex-1 relative"), yellow, abs("top-[30px] h-[250px]"))), end), [][]string{
			{"50: 0-100 cccccc, 100-220 ff00ff, 220-300 808080", "250: 0-100 cccccc, 100-140 ffff00, 140-300 808080", "350: 0-100 cccccc, 100-130 ffff00, 130-300 0000ff"},
			{"50: 0-240 ff00ff, 240-290 000000, 290-300 ffffff", "350: 0-80 0000ff, 80-240 808080, 240-290 000000, 290-300 ffffff"},
		}},
		{"around a broken row", div(sp, div(Class("relative "+row), div(Class("flex-1"), k(), k(), k()), div(Class("flex-1"), yellow), abs("top-[30px] h-[470px]")), end), [][]string{
			{"250: 0-100 cccccc, 100-140 ffff00, 140-300 808080", "350: 0-100 cccccc, 100-130 ffff00, 130-300 0000ff"},
			{"50: 0-240 ff00ff, 240-290 000000, 290-300 ffffff", "250: 0-240 808080, 240-290 000000, 290-300 ffffff", "350: 0-300 0000ff"},
		}},
		{"clipped", div(sp, in("h-[180px] overflow-hidden", abs("top-[50px] h-[200px]")), end, k()), [][]string{
			{"100: 0-100 cccccc, 100-280 808080, 280-300 ffffff", "350: 0-100 cccccc, 100-150 808080, 150-280 0000ff, 280-300 ffffff"},
			{"100: 0-50 000000, 50-170 ff00ff, 170-300 ffffff", "350: 0-50 000000, 50-300 ffffff"},
		}},
		{"without insets", div(sp, div(Class("h-[100px] bg-[#808080]"), k(), abs("h-[150px]")), end, k()), [][]string{
			{"100: 0-100 cccccc, 100-200 ff00ff, 200-250 000000, 250-300 ffffff", "350: 0-100 cccccc, 100-200 808080, 200-220 000000, 220-300 0000ff"},
			{rest, "350: 0-70 0000ff, 70-300 ffffff"},
		}},
		{"in the root", div(abs("top-[250px] h-[100px]"), sp, k(), k(), end), [][]string{
			{"100: 0-100 cccccc, 100-220 ff00ff, 220-300 ffffff", "350: 0-100 cccccc, 100-250 ffffff, 250-300 0000ff"},
			{after, "350: 0-50 0000ff, 50-120 ffffff, 120-170 000000, 170-300 ffffff"},
		}},
		{"in the root, on the second page", div(abs("top-[340px] h-[40px]"), sp, k(), k(), end), [][]string{
			{"350: 0-100 cccccc, 100-300 ffffff"},
			{after, "350: 0-40 ffffff, 40-80 0000ff, 80-120 ffffff, 120-170 000000, 170-300 ffffff"},
		}},
		{"in the root, without insets", div(sp, k(), abs("h-[100px]"), k(), end), [][]string{
			{"100: 0-100 cccccc, 100-220 ff00ff, 220-300 ffffff", "350: 0-100 cccccc, 100-220 ffffff, 220-300 0000ff"},
			{after, "350: 0-20 0000ff, 20-120 ffffff, 120-170 000000, 170-300 ffffff"},
		}},
		{"in the root, past the document", div(abs("top-[10px] h-[700px]"), sp, k(), k(), end), [][]string{
			{"100: 0-100 cccccc, 100-220 ff00ff, 220-300 ffffff", "350: 0-10 cccccc, 10-300 0000ff"},
			{after, "350: 0-300 0000ff"},
			{"100: 0-300 ffffff", "350: 0-110 0000ff, 110-300 ffffff"},
		}},
	})
}

// What an item of a broken row paints past its strip is where the item is, in
// the strips beside it too, above or below them as the items are.
func TestPrintOverflowingItem(t *testing.T) {
	colors := []string{"#ff0000", "#00ff00", "#00ffff"}
	wide := func(classes, w string) Node {
		kids := []Child{Class("flex-1 min-w-0 " + classes)}
		for i := range 14 {
			kids = append(kids, div(Class("h-[20px] whitespace-nowrap leading-[20px]"), span(Class("inline-block align-top h-[20px] "+w+" bg-["+colors[i%3]+"]"))))
		}
		return div(kids...)
	}
	long := func(classes string) Node { return wide(classes, "w-[260px]") }
	k := func(w string) Node { return block("120", w+" bg-[#ff00ff]") }
	col := func(classes, w string) Node { return div(Class("flex-1 min-w-0 "+classes), k(w), k(w), k(w)) }
	const (
		l0 = "100-120 ff0000, 120-140 00ff00, 140-160 00ffff, 160-180 ff0000, 180-200 00ff00, 200-220 00ffff, 220-240 ff0000, 240-260 00ff00, 260-280 00ffff, 280-300 ff0000"
		l1 = "0-20 00ff00, 20-40 00ffff, 40-60 ff0000, 60-80 00ff00, "
	)
	scene := func(name string, items []Child, pages ...[]string) printScene {
		row := append([]Child{Class("flex items-start bg-[#808080]")}, items...)
		return printScene{name, div(block("100", "bg-[#cccccc]"), div(row...), block("50", "bg-[#000000]")), pages}
	}
	end := "80-240 808080, 240-290 000000, 290-300 ffffff"
	checkPrintScenes(t, []printScene{
		scene("beside what the next one leaves", []Child{long(""), col("pl-[100px]", "w-1/2")},
			[]string{"190: 0-100 cccccc, " + l0, "230: 0-100 cccccc, " + l0, "250: 0-100 cccccc, 100-220 ff00ff, 220-240 ff0000, 240-260 00ff00, 260-280 00ffff, 280-300 ff0000"},
			[]string{"190: " + l1 + end, "230: " + l1 + end, "250: 0-240 ff00ff, 240-290 000000, 290-300 ffffff"}),
		scene("below the next one's end", []Child{long(""), div(Class("flex-1"), block("40", "bg-[#ff00ff]"))},
			[]string{"190: 0-100 cccccc, " + l0, "230: 0-100 cccccc, 100-140 ff00ff, 140-160 00ffff, 160-180 ff0000, 180-200 00ff00, 200-220 00ffff, 220-240 ff0000, 240-260 00ff00, 260-280 00ffff, 280-300 ff0000", "350: 0-100 cccccc, 100-140 ff00ff, 140-300 808080"},
			[]string{"190: " + l1 + "80-130 000000, 130-300 ffffff", "230: " + l1 + "80-130 000000, 130-300 ffffff", "350: 0-80 808080, 80-130 000000, 130-300 ffffff"}),
		scene("under the next one's background", []Child{long(""), col("bg-[#ffff00]", "w-1/2")},
			[]string{"190: 0-100 cccccc, " + l0, "230: 0-100 cccccc, 100-220 ff00ff, 220-300 ffff00"},
			[]string{"190: " + l1 + end, "230: 0-240 ff00ff, 240-290 000000, 290-300 ffffff", "350: 0-240 ffff00, 240-290 000000, 290-300 ffffff"}),
		scene("over the one before", []Child{col("", "w-[50px]"), long("flex justify-end flex-col items-end")},
			[]string{"20: 0-100 cccccc, 100-220 ff00ff, 220-300 808080", "150: 0-100 cccccc, " + l0, "230: 0-100 cccccc, " + l0},
			[]string{"20: 0-240 ff00ff, 240-290 000000, 290-300 ffffff", "150: " + l1 + end, "230: " + l1 + end}),
		scene("over a row", []Child{wide("", "w-[360px]"), div(Class("flex-[2] min-w-0 flex items-start"), col("ml-[40px]", "w-[50px]"), div(Class("flex-1 min-w-0"), block("40", "bg-[#00ff00]")))},
			[]string{"150: 0-100 cccccc, " + l0, "250: 0-100 cccccc, " + l0, "350: 0-100 cccccc, 100-140 00ff00, " + l0[32:]},
			[]string{"150: " + l1 + end, "250: " + l1 + end, "350: " + l1 + end}),
		scene("in a box that clips", []Child{Class("overflow-hidden w-[240px]"), long(""), div(Class("flex-1 min-w-0 ml-[60px]"), block("40", "bg-[#ff00ff]"))},
			[]string{"140: 0-100 cccccc, " + l0, "230: 0-100 cccccc, 100-140 ff00ff, " + l0[32:], "250: 0-100 cccccc, 100-300 ffffff"},
			[]string{"140: " + l1 + "80-130 000000, 130-300 ffffff", "230: " + l1 + "80-130 000000, 130-300 ffffff", "250: 0-80 ffffff, 80-130 000000, 130-300 ffffff"}),
		scene("a shadow", []Child{Class("items-stretch"), col("", "w-[50px]"), div(Class("flex-1 shadow-[-100px_0_0_#ff0000]"), block("90", "bg-[#00ff00]"), block("200", "bg-[#0000ff]"))},
			[]string{"20: 0-100 cccccc, 100-220 ff00ff, 220-300 808080", "75: 0-100 cccccc, 100-300 808080", "150: 0-100 cccccc, 100-300 ff0000", "250: 0-100 cccccc, 100-190 00ff00, 190-300 808080"},
			[]string{"75: 0-240 808080, 240-290 000000, 290-300 ffffff", "150: 0-240 ff0000, 240-290 000000, 290-300 ffffff", "250: 0-200 0000ff, 200-239 808080, 240-290 000000, 290-300 ffffff"}),
	})
}

// An absolute box in a relative span is placed from the span's lines, wherever
// the pages put them, and one without insets goes with its line. (In Chromium
// the span's box starts a pixel lower: another font.)
func TestPrintAbsoluteInSpan(t *testing.T) {
	sp, end := block("100", "bg-[#cccccc]"), block("50", "bg-[#000000]")
	k := func() Node { return block("120", "w-1/2 bg-[#ff00ff]") }
	atom := func(c string) Node { return span(Class("inline-block align-top size-[20px] bg-[" + c + "]")) }
	abs := func(classes string) Node {
		return span(Class("absolute left-[40px] w-[40px] h-[30px] bg-[#0000ff] " + classes))
	}
	in := func(classes string) Node { return span(Class("relative"), atom("#ff0000"), abs(classes)) }
	box := func(kids ...Child) Node {
		return div(append([]Child{Class("relative bg-[#808080] whitespace-pre text-[16px] leading-[20px]")}, kids...)...)
	}
	var ls []Child
	for range 9 {
		ls = append(ls, atom("#00ff00"), Text("\n"))
	}
	one := "45: 0-100 cccccc, 100-220 ff00ff, 220-300 808080"
	checkPrintScenes(t, []printScene{
		{"top", div(sp, box(k(), k(), in("top-0")), end), [][]string{{one}, {"45: 0-120 ff00ff, 120-150 0000ff, 150-190 000000, 190-300 ffffff"}}},
		{"bottom", div(sp, box(k(), k(), in("bottom-0"), k(), k()), end), [][]string{
			{one}, {"45: 0-110 ff00ff, 110-140 0000ff, 140-260 ff00ff, 260-300 808080"}, {"45: 0-120 ff00ff, 120-170 000000, 170-300 ffffff"},
		}},
		{"on the first page", div(sp, box(in("bottom-0"), k(), k()), end), [][]string{
			{"45: 0-90 cccccc, 90-120 0000ff, 120-240 ff00ff, 240-300 808080"}, {"45: 0-120 ff00ff, 120-170 000000, 170-300 ffffff"},
		}},
		{"in the root", div(Class("text-[16px] leading-[20px]"), sp, k(), k(), in("top-0"), end), [][]string{
			{"45: 0-100 cccccc, 100-220 ff00ff, 220-300 ffffff"}, {"45: 0-120 ff00ff, 120-150 0000ff"},
		}},
		{"without insets", div(block("110", "bg-[#cccccc]"), box(append(ls, atom("#ff0000"), abs(""), Text("\n"), atom("#00ff00"))...)), [][]string{
			{"45: 0-110 cccccc, 110-300 808080"}, {"10: 0-20 ff0000, 20-40 00ff00", "45: 0-30 0000ff, 30-40 808080, 40-300 ffffff"},
		}},
	})
}

// The part of an absolute box below its page's part of the document, or on a
// page after it, is faded and filtered by what is around it, boxes and spans; a
// clip path cuts it.
func TestPrintAbsoluteInGroups(t *testing.T) {
	sp := block("100", "bg-[#cccccc]")
	k := func() Node { return block("120", "w-1/2 bg-[#ff00ff]") }
	abs := func(h string) Node { return span(Class("absolute left-[40px] top-0 w-[40px] bg-[#0000ff] " + h)) }
	el := func(kind func(...Child) Node, classes string, kids ...Child) Node {
		return kind(append([]Child{Class(classes)}, kids...)...)
	}
	short, next := abs("h-[120px]"), "45: 0-40 7f00ff, 40-120 ff00ff, 120-300 ffffff"
	checkPrintScenes(t, []printScene{
		{"a box", div(sp, k(), el(div, "relative opacity-50 h-[20px]", short), k()), [][]string{
			{"45: 0-100 cccccc, 100-220 ff00ff, 220-300 7f7fff"}, {next},
		}},
		{"a box around its container", div(sp, k(), el(div, "opacity-50", el(div, "relative h-[20px]", short)), k()), [][]string{
			{"45: 0-100 cccccc, 100-220 ff00ff, 220-300 7f7fff"}, {next},
		}},
		{"spans", div(sp, k(), el(p, "leading-[20px]", el(span, "opacity-50", el(span, "relative opacity-50", Text("a"), short))), k()), [][]string{
			{"45: 0-100 cccccc, 100-220 ff00ff, 230-300 bfbfff"}, {"45: 0-30 bf00ff, 50-120 ff00ff, 120-300 ffffff"},
		}},
		{"a filter", div(sp, k(), el(div, "relative invert h-[20px]", short), k()), [][]string{
			{"45: 0-100 cccccc, 100-220 ff00ff, 220-300 ffff00"}, {"45: 0-40 ffff00, 40-120 ff00ff, 120-300 ffffff"},
		}},
		{"a blend mode that a box isolates", div(sp, el(div, "bg-[#ffff00]", k(), el(div, "isolate", el(div, "relative mix-blend-multiply h-[20px]", short)), k())), [][]string{
			{"45: 0-100 cccccc, 100-220 ff00ff, 220-300 0000ff"}, {"45: 0-40 0000ff, 40-120 ff00ff, 120-300 ffffff"},
		}},
		{"on pages of its own", div(sp, k(), el(div, "relative opacity-50 h-[20px]", abs("h-[500px]"))), [][]string{
			{"45: 0-100 cccccc, 100-220 ff00ff, 220-300 7f7fff"}, {"45: 0-300 7f7fff"}, {"45: 0-120 7f7fff, 120-300 ffffff"},
		}},
		{"a clip path", div(sp, k(), el(div, "relative [clip-path:inset(0)] h-[20px]", short), k()), [][]string{
			{"45: 0-100 cccccc, 100-220 ff00ff, 220-240 0000ff, 240-300 ffffff"}, {},
		}},
	})
}

// The parts of absolute boxes below a page's part of the document are in the
// order of their z-indexes, a negative one behind what goes on there.
func TestPrintAbsoluteOrder(t *testing.T) {
	sp := block("100", "bg-[#cccccc]")
	k := func() Node { return block("120", "w-1/2 bg-[#ff00ff]") }
	in := func(classes string, kids ...Child) Node {
		return div(append([]Child{Class("relative " + classes)}, kids...)...)
	}
	blue := func(classes string) Node { return div(Class("absolute left-[200px] w-[50px] bg-[#0000ff] " + classes)) }
	green := func(classes string) Node { return div(Class("absolute left-[150px] right-0 bg-[#00ff00] " + classes)) }
	yellow := func(kids ...Child) Node { return div(append([]Child{Class("bg-[#ffff00]")}, kids...)...) }
	behind, gray := blue("top-[100px] h-[200px] -z-1"), "bg-[#808080]"
	checkPrintScenes(t, []printScene{
		{"in a split box", div(sp, in("", k(), k(), blue("top-[100px] h-[200px] z-10"), green("inset-y-0"))), [][]string{
			{"230: 0-100 cccccc, 100-200 00ff00, 200-300 0000ff"}, {"230: 0-100 0000ff, 100-120 00ff00, 120-300 ffffff"},
		}},
		{"past their boxes", div(sp, in("h-[50px]", blue("top-[50px] h-[200px] z-10")), in("h-[50px]", green("top-[20px] h-[200px]")), k()), [][]string{
			{"230: 0-100 cccccc, 100-150 ffffff, 150-300 0000ff"}, {"230: 0-50 0000ff, 50-70 00ff00, 70-300 ffffff"},
		}},
		{"behind its box", div(sp, in(gray, k(), k(), behind)), [][]string{{"230: 0-100 cccccc, 100-300 808080"}, {"230: 0-120 808080, 120-300 ffffff"}}},
		{"over its box", div(sp, in("isolate "+gray, k(), k(), behind)), [][]string{{"230: 0-100 cccccc, 100-200 808080, 200-300 0000ff"}, {}}},
		{"behind the content", div(sp, in("isolate "+gray, yellow(k(), k()), behind)), [][]string{{"230: 0-100 cccccc, 100-300 ffff00"}, {}}},
		{"behind what follows", div(sp, in("h-[50px]", blue("top-0 h-[200px] -z-1")), yellow(block("60"), k())), [][]string{
			{"230: 0-100 cccccc, 100-150 0000ff, 150-300 ffff00"}, {},
		}},
		{"behind a row", div(sp, in("flex "+gray, div(Class("flex-1"), k(), k()), div(Class("flex-1"), block("40", "bg-[#00ff00]")), blue("inset-y-0 -z-1"))), [][]string{
			{"230: 0-100 cccccc, 100-140 00ff00, 140-300 808080"}, {"230: 0-120 808080, 120-300 ffffff"},
		}},
		{"behind an absolute box around it", div(sp, k(), in("h-[20px]", div(Class("absolute left-[150px] w-[200px] h-[150px]"),
			div(Class("h-[150px] bg-[#ffff00]")), div(Class("absolute inset-0 left-[50px] -z-1 bg-[#0000ff]")))), k()), [][]string{
			{"230: 0-100 cccccc, 100-220 ffffff, 220-300 ffff00"}, {"230: 0-70 ffff00, 70-300 ffffff"},
		}},
		{"behind an item", div(sp, div(Class("flex"), div(Class("flex-1"), k(), k()), in("flex-1 "+gray, block("40", "bg-[#00ff00]"), div(Class("absolute inset-0 -z-1 bg-[#0000ff]"))))), [][]string{
			{"230: 0-100 cccccc, 100-140 00ff00, 140-300 808080"}, {"230: 0-120 808080, 120-300 ffffff"},
		}},
	})
}

// In an absolute box, whose pages paint its positioned spans after the
// paragraph, a span with an effect is a group too: with the positioned boxes and
// the outlines in it.
func TestPrintGroupInAbsoluteBox(t *testing.T) {
	in := func(classes string, kids ...Child) Node {
		kids = append([]Child{Class("opacity-50 " + classes), span(Class("inline-block align-top size-[20px] bg-[#ff0000]"))}, kids...)
		return div(Class("relative h-[60px]"), div(Class("absolute left-0 top-[10px] w-[120px] leading-[20px]"), p(span(kids...))))
	}
	at := func(classes string) Node { return span(Class("h-[20px] w-[30px] bg-[#0000ff] " + classes)) }
	red := "10: 0-10 ffffff, 10-30 ff7f7f, 30-300 ffffff"
	checkPrintScenes(t, []printScene{
		{"absolute", div(in("", at("absolute left-[40px] top-0"))), [][]string{{red, "45: 0-10 ffffff, 10-30 7f7fff, 30-300 ffffff"}}},
		{"in a relative span", div(in("relative", at("absolute left-[40px] top-0 h-[10px]"))), [][]string{{red, "45: 0-10 ffffff, 12-20 7f7fff, 25-300 ffffff"}}},
		{"atomic", div(in("", at("relative inline-block align-top"))), [][]string{{red, "45: 0-10 ffffff, 10-30 7f7fff, 30-300 ffffff"}}},
		{"behind", div(in("", at("relative inline-block align-top -z-10 -left-[20px]"))), [][]string{{red, "25: 0-10 ffffff, 10-30 7f7fff, 30-300 ffffff"}}},
		{"an outline", div(in("outline-[10px] outline-[#00ff00]")), [][]string{{"25: 5-35 7fff7f, 45-300 ffffff"}}},
		{"unseen", div(in("opacity-0", at("absolute left-[40px] top-0"))), [][]string{{"10: 0-300 ffffff", "45: 0-300 ffffff"}}},
	})
}
