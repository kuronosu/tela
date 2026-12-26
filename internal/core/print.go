package core

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/layout"
	"github.com/kuronosu/tela/internal/style"
)

// Printing (ADR-328): a tree laid out on pages, for a PDF or a printer.
//
// # Layout
//
// Paginate mounts the root in a Tree of its own whose viewport is the
// content area of a page (the paper less its margins, divided by the
// zoom), with the print: variants on (style.Context.Print) and no frame
// clock, like Render: transitions and starting: styles do not run, and
// keyframe animations show their first state. The tree is laid out once,
// at that width; the root is the viewport as in a window (scroll.go), so
// h-full and h-screen are the height of a page's content area, as in a
// browser's print, and the document is the root's content, as tall as it
// lays out. Sticky boxes of the document are painted where they are in flow
// (those of a scroll container where they stick in it, sticky.go),
// scrollbars are not painted, and every box is recorded (no culling).
//
// # Where pages break
//
// The document is cut into pages by horizontal cuts, each in a gap between
// what a page must not cut (the atoms): the line boxes of paragraphs,
// replaced content (images, icons, canvases, textures, text fields), and
// boxes that are monolithic on paper (empty boxes such as rules, bars and
// swatches; scroll containers whose content overflows downwards, which
// print what they show; transformed boxes). A gap is an interval no atom
// crosses: between two lines of a paragraph (empty), or between block-level boxes
// in any layout (block children, flex column items, the rows of a grid or
// of a wrapped flex line), but never through the line boxes of a column
// beside it. A cut in a gap ends the page after the last box that ends in
// the gap, so its bottom border and padding stay with it, or at the
// page's end when that is in the empty space after the content of a box
// that goes on past it (what is left of its height, up to its content
// box); the next page starts there, or at the first box that starts after
// the cut: the margins between boxes at a break are dropped, as CSS
// truncates them.
//
// A page never ends in a box's bottom padding or border, nor in the bottom
// margin of its last child: they stay with the box's content, since a
// break between a box's last child and its padding is a break opportunity
// only when the box's content box goes on past the child (CSS
// Fragmentation 3, section 4.1, class C). A gap where every place to end
// would leave the padding and border of a box whose content ends in it
// for the next page (a table row whose line fits the page and whose
// padding does not) is not one the page can end in, so the box goes on
// whole to the next page, as Chromium moves a row of a table or a grid;
// the empty space after the content of a box with a height of its own is
// cut only at the page's end, when the box goes on past it, and its
// padding and border go on whole.
//
// Each page takes, among the gaps that fit it and have a place to end, the
// first one with a forced break (break-before-page on a box that starts at
// the gap, or a first child that does; break-after-page on one that ends
// there), else the last one that nothing avoids, else the last one
// avoided; when no gap has a place to end, the last one ends after its
// last box (a padding goes on to the next page); else, when the first line
// or monolithic box does not fit after what is before it on the page (the
// top padding of its boxes), it goes on to the next page; else a hard cut
// at the page's end (a box taller than a page is cut where it must).
// Avoided gaps: those at a box with break-before-avoid or
// break-after-avoid, those inside a box with break-inside-avoid, and those
// that would leave fewer than two lines of a paragraph on a page (CSS's
// default orphans and widows, 2). A forced break with nothing before it on
// the page, or nothing after it in the document, is ignored, so no page is
// empty. The last page ends where the document does: at the end of a
// page's content area when the document is shorter.
//
// # Parallel flows
//
// Boxes side by side break each on its own, as Chromium breaks them
// (parallel flows, CSS Fragmentation 3, ADR-334): the items of a row of a
// flex box laid out in rows or of a grid (in flow, side by side: no two
// overlap horizontally) are each a flow of its own, and the row is an
// atom of the flow it is in. A page that ends inside a row ends each item
// as above, from the row's top (or the page's) to the page's end: an item
// that ends on the page leaves the rest of its column empty, one that goes
// on breaks in a gap of its own (its lines, its blocks, its avoided gaps);
// rows inside an item break the same way. The page's part of the row's
// flow ends at the page's end, which the row's fragment fills. When an
// item cannot break where it may (a monolithic item taller than what is
// left, a line its widows keep), the break is not one the row may break
// at, and the page ends before the row if a gap fits; but an item that
// starts on the page after the row's line (the content box of a flex
// container on one line, else the items' highest margin edge: an
// alignment or a margin between) and cannot break where it may, or only
// where it avoids, goes whole to the next page, where it starts at the
// top, as Chromium breaks before it (one that starts on a later page of the
// row breaks on it, where it avoids too, and only what does not fit after
// its top padding goes on). A forced break
// inside an item breaks the row there even when it fits the page (the
// other items go on to their ends, and the boxes around the row and its
// stretched items fill the page, as those that go on do); a break value before an item's first
// child or after its last one (through the paddings and rows around it)
// is the item's, so a break before or after the row, as CSS propagates it
// to the container; an item that starts after the page's end keeps its
// offset from it on the next page. The next page shows
// each item that goes on from where it broke, and what follows the row
// below the tallest of these rests. Its part of the flow is shifted as if
// the rests were one box ending where the row ends: PrintPage.Top, where
// the page starts, is the row's end less the tallest rest (and less the
// headers the items repeat), and can be before the end of the page before.
// The repeated headers and footers are a flow's own: a table in an item
// repeats its bands in the item's column.
//
// # Painting
//
// A page is the frame composed with the root's content in slices, each
// clipped to a part of the document's flows the page shows and moved up by
// where that part starts (the compositor's offset of the root's scroll
// space, as a scroll does): the document's part, and, for a row it breaks
// inside of or goes on in, its items' parts, each in a strip from halfway
// to the item before it to halfway to the one after (the outermost to the
// page's sides). Backgrounds and borders of a box split across pages are
// cut at the break, as CSS's box-decoration-break: slice. The fragment of
// a box split at a page's end fills the page below it, as Chromium lays
// fragments out (CSS Fragmentation 3, section 5.3): a box whose content
// goes on past the end (a child or line on the next page) to the end of
// the page's content area, a box whose content ends there (the rest of a
// height of its own, a cell stretched to its row) as far as its content
// box goes, up to the page's end. Below each part, the page shows these
// boxes again (fillList): their decorations, effects and overflow clips,
// painted with their bottom edges past the page's end (no bottom border,
// padding or corners on the page), under the repeated footers and clipped
// to their fragments; and the boxes that end on the page whose ink (a
// shadow, an outline) reaches below its end, as Chromium shows it down to
// the end of the page's content area. In an item's column, the fill below
// the item's part paints the boxes around the row too (its container and
// their ancestors in the flow), as their fragments go on beside the item:
// to the page's end when the row breaks there, to the end of the tallest
// rest when the row ends on the page; an item that ends there and is
// stretched to the row's height fills its column to that end. The image
// layers of a split box's background (gradients, images) are positioned,
// on each page, in the box its fragments make stitched together, as
// Chromium paints them (stitch): as tall as the fragments, each one's room
// below its page's part included and the margins dropped at the breaks
// not, with the top border and padding of the first fragment and the
// bottom ones of the last. A split box's mask is positioned in each of its
// fragments, and its outline goes around each of them, closed, with the
// box's corners on every fragment (its background, border, shadow, mask
// and overflow clip have them only at the box's real ends), the fragments
// stitched together around the page's own (a page shows the edges of the
// fragments next to its own that reach into it), as Chromium masks and
// outlines them. Its clip path is resolved in each fragment too, in a
// reference box from the fragment's top as tall as the fragments stitched
// together (Chromium's). The lists recorded before the cuts are known
// are recorded again for them, each page's fragment clipped to the part of
// the document it shows. That list is one for all of a page's slices; in
// an item's strip, below a row a page goes on in, the boxes around the
// row (its container and their ancestors in the row's flow) are drawn
// where the row's fragment is, not shifted with the item, as Chromium
// draws the container's fragment with the items in it (a gradient or an
// image of the container spans the strips as one, a mask or a clip path
// is the same in every strip): their decorations and outlines are lists of
// their own, a marker each in the document's list (printDecor), drawn in
// the strip at the row's shift, and the page's own fragment alone for a
// box split across pages, whose fragments the strips of the rest of a row
// overlap (an item goes on from above the end of the page before). Their
// effects that depend on where they are (a clip path, a mask, a backdrop
// filter) and overflow clips, and those of every split box with a clip
// path or a mask, are bracket markers around what they apply to
// (gfx.Builder.BracketMarker), which each slice pushes for its page's own
// fragment, at the row's shift in an item's strip (composeDecor), and at
// the shift of the page's part of the flow in the repeated bands of a
// table in it: the fragment of a box around a table holds the headers and
// footers that the page repeats (stitchOf), as Chromium lays it out, so
// its effects, background images and outline count and cover them.
// Opacity, filters and blending stay in the document's list: moved, a
// strip would show the same.
// What the filters of a box apply to, when they draw out of it (a blur, a
// drop shadow) over the edge of a page's part, is a list of its own, which
// the part and the fill below it both cut to the page's fragment and go on
// with what the fill paints in the box (printSource, composeSpill): the
// filters read nothing of the other pages, and what they draw below the
// part shows there, as in Chromium. A box that ends on a page whose filters
// draw past the page's own end goes on at the top of the next (Chromium).
// An absolutely positioned box placed in a box around a broken row (its
// containing block, or its parent when it has no top or bottom inset) is
// not in an item: it is a list of its own too (printAbs), drawn, in every
// strip and over the fills, where the page's fragment of that box puts it,
// as Chromium does: its insets are from the edges of the box's fragments
// stitched together, and it is as tall as they ask when both are set. One
// that goes on past the fragment is cut there, and goes on in the next. So is
// one that sticks out of its container, or in a box split across pages without
// a row; its content is a flow of its own (breakAbs): a line that the cut would tear goes to the next
// fragment, and the box shows bare in the room it leaves. It does not move
// where the pages break: what is left of it after the last fragment goes on
// at the top of the pages that follow, over what is there (pageGeom.over), and
// in pages of its own after the document's. One placed in the root by its
// insets is where the pages stitched together put it.
// One in a span that contains it goes with the span's lines (spanPadding). What a
// fill shows of these boxes has the opacity, filters and blend modes around them
// (pushGroups) and the order of their z-indexes (paintOrder).
//
// A box's shadows and outlines, and its filters, cross the page's end
// (findInks): what one draws below its page shows in the page's room and not
// on the next page, and what one draws above its own page's top shows at the
// end of the page before (pageFrag.over), as Chromium stacks the fragments.
// A box around it that clips its overflow stops the shadows there, not the
// filters.
//
// An item that paints past its strip (a line that does not fit, a shadow) is a
// list of its own too, a marker in the document's (findOverflows): the strips
// beside draw it, in its place in the painting order, where the page puts the
// item and not where they shift their own (composeItem, itemFrags). Not one
// with a broken row in it, whose parts are several, nor the positioned boxes in
// an item, which another list paints.
//
// Where two strips meet inside a device pixel, each covers a part of it and
// the paper shows between them. The innermost box around the row paints that
// edge again (seam), when it is opaque and no item paints there. Where a part
// meets the fill below it, the opaque box that both paint is painted before
// them (under). That is for PDFs: an image of a page has no such edges
// (raster.Options.SnapRects).
// The last page is clipped at the end of its content area, not at the
// document's end: the ink of its boxes below the end (a shadow, an
// outline) shows, as in Chromium.
// What is not in the root's content, fixed boxes (and anything in them),
// is on every page where it is in the viewport, as browsers print it; the
// root's own decorations (its background is the canvas, which covers the
// whole paper) are too.
// The list of a page is in the paper's logical pixels: the content area
// is placed at the margins, scaled by the zoom.
//
// # Repeated headers and footers
//
// A table's header and footer row groups (table-header-group and
// table-footer-group, ADR-330: display: contents elements, whose rows are
// the items of the grid or flex box around them, the table) repeat on the
// pages the table goes on, as browsers repeat a thead and a tfoot: a page
// that starts inside the table's body, after its header, shows the header
// at its top and the document below it, and a page that ends inside the
// body, before its footer, shows the footer after its last row. The rows
// of a group are a band of the document (the union of its boxes) drawn
// again: the document's content in it, as wide as the table, or as an
// ancestor of it with nothing else beside the band (a card around the
// table brings its background and sides), up to the whole page. Such a
// page holds that much less of the document. A group taller than a
// quarter of a page is not repeated (Chromium's limit), a page never
// breaks inside one, and a break right after a header or right before a
// footer is avoided. The body of the table is what it holds after the
// header and before the footer, in tree order: an HTML caption, first in
// the tree, is not.
//
// As in CSS 2.1 (section 17.2) and Chromium, a table's header is its first
// header group and its footer its first footer group: a later one (the
// heading row of a section of the body) is rows of the body, and a group
// inside another group is rows of the outer one. Groups count in tree
// order through display: contents wrappers, which leave no box, as
// Chromium counts them: the first header group in a wrapper of its own, or
// the heading row of the body's first section, is the table's header,
// repeated above the rows of the later sections. A table in a row of
// another is a table of its own: a page inside both bodies repeats both
// headers, the outer one first, and both footers, the inner one first.

// PrintOptions configures Paginate.
type PrintOptions struct {
	// Config configures the printed tree: its fonts, theme, class aliases,
	// root class, color scheme and dev mode. Debug overlays are never
	// drawn; an empty IDPrefix is "p-".
	Config
	// Paper is the size of a page in logical pixels (CSS px, 96 per inch).
	Paper gfx.Size
	// Margin is the page's margin on each side, in logical pixels of the
	// paper.
	Margin layout.Insets
	// Zoom scales the content on the paper (Puppeteer's scale): the
	// printed tree's viewport is the paper less the margins, divided by
	// Zoom. Zero means 1.
	Zoom float32
	// Header and Footer, when set, return what every page shows in its
	// top and bottom margins, for its number (from 1) and the number of
	// pages (Puppeteer's headerTemplate and footerTemplate). Each has a
	// tree of its own, laid out at the paper's width and the margin's
	// height (h-full is the margin) with the print: variants and the
	// document's configuration, not zoomed, whose frame is clipped to the
	// margin and painted over the page. The tree is mounted once and
	// renders the node of each page in turn, as a root mounted again
	// (marginTree). Each needs its margin.
	Header, Footer func(page, pages int) Node
}

// MaxPrintZoom and MinPrintZoom bound PrintOptions.Zoom (Puppeteer's
// scale goes from 0.1 to 2).
const (
	MinPrintZoom = 0.1
	MaxPrintZoom = 2
)

// ContentArea returns the size of a page's content area in logical pixels
// of the printed tree (its viewport), and the zoom: an error when the
// paper is not finite and positive, a margin negative or not finite, the
// margins leave no content area, or the zoom is outside [MinPrintZoom,
// MaxPrintZoom].
func (o PrintOptions) ContentArea() (area gfx.Size, zoom float32, err error) {
	finite := func(v float32) bool { return !math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0) }
	zoom = o.Zoom
	if zoom == 0 {
		zoom = 1
	}
	m := o.Margin
	switch {
	case !(o.Paper.W > 0 && o.Paper.H > 0) || !finite(o.Paper.W) || !finite(o.Paper.H):
		return area, zoom, fmt.Errorf("print: the paper is %gx%g px; give a positive, finite size", o.Paper.W, o.Paper.H)
	case !(m.Top >= 0 && m.Right >= 0 && m.Bottom >= 0 && m.Left >= 0) || !finite(m.Top) || !finite(m.Right) || !finite(m.Bottom) || !finite(m.Left):
		return area, zoom, fmt.Errorf("print: the margins %+v must be finite and not negative", m)
	case !(zoom >= MinPrintZoom && zoom <= MaxPrintZoom):
		return area, zoom, fmt.Errorf("print: the scale is %g; give one from %g to %g (1 is 100%%)", zoom, float32(MinPrintZoom), float32(MaxPrintZoom))
	}
	w, h := o.Paper.W-m.Left-m.Right, o.Paper.H-m.Top-m.Bottom
	if !(w >= 1 && h >= 1) {
		return area, zoom, fmt.Errorf("print: the margins %+v leave no room on a %gx%g px page", m, o.Paper.W, o.Paper.H)
	}
	return gfx.Size{W: w / zoom, H: h / zoom}, zoom, nil
}

// PrintPage is one page of a tree laid out on pages (Paginate).
type PrintPage struct {
	// List draws the page in the paper's logical pixels, y down from its
	// top-left corner: the canvas over the whole paper, then the content
	// area at the margins.
	List *gfx.DisplayList
	// Top and End are the part of the document the page shows, in the
	// printed tree's logical pixels from the top of the root's content:
	// [Top, End). The next page starts at or after End, unless the page
	// ends inside a row whose items break each on its own (parallel
	// flows): the next page starts where the tallest rest of its items
	// would start were it to end where the row ends. Both are the document's
	// end on a page after it, which shows the rest of an absolute box.
	Top, End float32
}

// errNoRoot is returned by Paginate for a nil root.
var errNoRoot = errors.New("print: no root component to print")

// Paginate lays root out on pages (see the comment at the top of
// print.go) and returns them, at least one. Without opts.Fonts the tree
// uses the default font set, like Render. The effects run as in Render;
// the tree is unmounted before Paginate returns. Call it on the thread of
// the app it is called from (the printed tree builds the components
// there), or on any goroutine without an app. The display lists may be
// rasterized on any goroutine.
func Paginate(root Node, opts PrintOptions) ([]PrintPage, error) {
	if root == nil {
		return nil, errNoRoot
	}
	area, zoom, err := opts.ContentArea()
	if err != nil {
		return nil, err
	}
	switch m := opts.Margin; {
	case opts.Header != nil && !(m.Top >= 1):
		return nil, errors.New("print: a header is drawn in the top margin of every page; give the pages a top margin")
	case opts.Footer != nil && !(m.Bottom >= 1):
		return nil, errors.New("print: a footer is drawn in the bottom margin of every page; give the pages a bottom margin")
	}
	cfg := opts.Config
	cfg.Debug = DebugOff
	if cfg.IDPrefix == "" {
		cfg.IDPrefix = "p-"
	}
	t := newPrintTree(cfg, area)
	t.pr = &printState{geom: &pageGeom{}}
	t.Mount(root)
	t.Settle()
	if t.snapScroll() {
		// The scroll containers of a Snapshot at their offsets in the
		// window, now that their extents are known (printsnap.go).
		t.Settle()
	}
	t.AwaitAsync(DefaultAsyncWait)
	cuts := t.pageCuts()
	if len(t.pr.stitch) > 0 || len(t.pr.geom.decor) > 0 {
		// The backgrounds of the boxes split across pages are positioned
		// in their fragments stitched together (stitches), and the boxes
		// around the rows the pages go on in draw their decorations
		// apart (printDecor), which the lists recorded before the cuts
		// were known do not know.
		// perf: records the whole document again; only the lists of
		// these boxes need it.
		p := painter{t: t, scale: float64(t.scale)}
		t.pr.runs = nil
		t.recordAll(&p)
	}
	m := opts.Margin
	place := gfx.Translate(m.Left, m.Top).Mul(gfx.Scale(zoom, zoom))
	paper := gfx.Rect{X1: opts.Paper.W, Y1: opts.Paper.H}
	// The slice of a page reaches the paper's left and right edges.
	t.pr.x0, t.pr.x1 = -m.Left/zoom-1, (opts.Paper.W-m.Left)/zoom+1
	t.pr.place = place
	pages := make([]PrintPage, 0, len(cuts))
	for _, c := range cuts {
		pages = append(pages, PrintPage{List: t.printPage(c, paper, place), Top: c.top, End: c.end})
	}
	t.FlushEffects()
	t.Unmount()
	if opts.Header != nil || opts.Footer != nil {
		// The trees of the margins share the document's fonts and parser.
		mcfg := cfg
		mcfg.Fonts, mcfg.Parser = t.fonts, t.parserBase
		var head, foot *marginTree
		if opts.Header != nil {
			head = newMarginTree(mcfg, gfx.Rect{X1: paper.X1, Y1: m.Top})
		}
		if opts.Footer != nil {
			foot = newMarginTree(mcfg, gfx.Rect{Y0: paper.Y1 - m.Bottom, X1: paper.X1, Y1: paper.Y1})
		}
		for i := range pages {
			b := gfx.NewBuilder()
			b.AppendList(pages[i].List, nil)
			if head != nil {
				head.draw(b, opts.Header(i+1, len(pages)))
			}
			if foot != nil {
				foot.draw(b, opts.Footer(i+1, len(pages)))
			}
			pages[i].List = b.Finish()
		}
		head.end()
		foot.end()
	}
	return pages, nil
}

// newPrintTree returns an empty tree that lays out on paper, in viewport:
// the print: variants on, everything recorded.
func newPrintTree(cfg Config, viewport gfx.Size) *Tree {
	t := NewTree(cfg)
	t.cx.Print = true
	t.lay.noCull = true
	t.SetViewport(viewport)
	return t
}

// marginTree is the tree of a page's margin, a header or a footer: laid
// out in r, the margin in the paper's logical pixels, as Render does (with
// the print: variants). It is mounted once and renders each page's node in
// turn, as a root mounted again: what does not change from one page to the
// next (styles, shaped text, boxes) is kept, and components keep their
// state where their types and keys match.
type marginTree struct {
	t *Tree
	r gfx.Rect
}

// newMarginTree returns the tree of margin r, empty.
func newMarginTree(cfg Config, r gfx.Rect) *marginTree {
	return &marginTree{t: newPrintTree(cfg, gfx.Size{W: r.Width(), H: r.Height()}), r: r}
}

// draw renders n, a page's node, and appends its frame to b, clipped to the
// margin; nil draws nothing.
func (m *marginTree) draw(b *gfx.Builder, n Node) {
	if n == nil {
		return
	}
	t := m.t
	t.Mount(n)
	dl := t.Settle()
	if last := t.AwaitAsync(DefaultAsyncWait); last != nil {
		dl = last
	}
	b.PushClipRect(m.r)
	b.PushTransform(gfx.Translate(m.r.X0, m.r.Y0))
	b.AppendList(dl, nil)
	b.PopTransform()
	b.PopClip()
}

// end unmounts the tree (nil-safe), running the cleanups of its effects.
func (m *marginTree) end() {
	if m == nil {
		return
	}
	m.t.FlushEffects()
	m.t.Unmount()
}

// RunningPrintConfig returns what a tree printed by the running app starts
// from (ADR-328): the fonts, the theme and the class aliases (its parser),
// the root class, the system's high contrast, text scale and accent, the
// scrollbar look, the key flavor and the dev mode and logs of the app
// whose UI thread calls it; false when no app runs or another goroutine
// calls it (a document made there uses the defaults). The color scheme is
// left to the caller (System, which prints light).
func RunningPrintConfig() (Config, bool) {
	t, g := postTarget()
	if t == nil || t.wv == nil || t.wv.host.ended {
		return Config{}, false
	}
	if h := t.wv.host; h.uiG != 0 && (g == 0 && goid() != h.uiG || g != 0 && g != h.uiG) {
		return Config{}, false
	}
	cfg := t.childConfig(strings.Join(t.rootClasses, " "), 0)
	cfg.Dark, cfg.Light, cfg.ColorScheme = false, false, ColorSchemeSystem
	cfg.IDPrefix, cfg.Debug, cfg.DebugClock = "", DebugOff, nil
	return cfg, true
}

// ParserWithAliases returns base (nil: the default parser) with its class
// aliases replaced: the theme of a document an app prints with aliases of
// its own. It panics like NewParser.
func ParserWithAliases(base *style.Parser, aliases map[string]string) *style.Parser {
	if base == nil {
		return NewParser(nil, aliases)
	}
	p, err := style.NewParserAliases(base.Theme(), aliases)
	if err != nil {
		panic("tela: " + err.Error())
	}
	return p
}

// printState is the state of a Tree laid out on pages (Tree.pr, nil for
// every other tree): the part of the document the page being composed
// shows, in window coordinates (y from 0 to the page's end less its top;
// x over the paper, on which place puts them).
type printState struct {
	x0, x1 float32
	place  gfx.Affine
	// next are the slices that the next chunk of the document draws on the
	// page, rest those of every one after the first, which draws the fills
	// (pageParts).
	next, rest []printSlice
	// geom is what pagination read of the document, with the boxes drawn
	// apart from its list (pageCuts); empty before, and for a document of
	// one page.
	geom *pageGeom
	// stitch holds the boxes split across pages whose backgrounds, masks
	// or outlines are painted per fragment (stitches).
	stitch map[*Box]*stitch
	// runs are the lists of the runs of children (recordRun).
	runs []*gfx.DisplayList
	// page is the page being composed, cur the slice of the document being
	// composed, fx what the open bracket markers pushed (composeDecor),
	// innermost last.
	page int
	cur  *printSlice
	fx   []int
	// base is the shift of the document on the page being composed
	// (pageEmit.base).
	base float32
}

// printDecor is a box that the slices of a page draw apart from the
// document's list, each where and as its page shows it (composeDecor): a
// box around a row that a page goes on in (the row's container, or an
// ancestor of it in the row's flow), and a box split across pages with a
// clip path or a mask. The decorations (paintSelf) and outline of a box
// around a row (deco) are lists of their own: there a marker each, here
// self and outline as the document's list would draw them. Its effects
// (fx: a clip path, a mask, a backdrop filter) and the overflow clip of a
// box around a row (oclip) are bracket markers there, an opening one
// before what they apply to and a closing one after it, which the
// composer pushes and pops. An item's strip below the row draws them at
// the row's shift (printSlice.around), and, for a box split across pages,
// its fragment on the page alone (onPage: pself and pout, for page; the
// effects of every split box). ink marks a box (deco too) whose shadow or
// outline reaches over the edge of a page's part: on the page before and on
// the one after it is where it is past their edge (printSource.shift). item is
// the flow of an item of a broken row that paints over the strips beside its
// own (findOverflows), body then the whole item, and slices what the page being
// composed shows of it: its part, and the fill below, a list.
type printDecor struct {
	bx              *Box
	at, next        int // its subtree in pageGeom.boxes
	id              uint32
	deco, fx, oclip bool
	self, outline   *gfx.DisplayList
	page            int
	pself, pout     *gfx.DisplayList
	abs             *printAbs
	path            []paintItem // (abs) stackPath
	kids            []*printDecor
	body            *gfx.DisplayList
	spill, ink      bool
	item            *pageFlow
	slices          []printSlice
	clipped         bool    // (ink) by a box around it, whose fragment on each page cuts what it draws there; Chromium does not cut filters
	y0, y1          float32 // of the box with what is in it (spill, ink)
}

// printSource is what a part of a page shows of the document, and the fill
// below it: the document from y0 to y1, as the part draws it, with the
// boxes around it drawn apart (printSlice.around), and what the fill
// paints in each box whose filters spill over a page's part
// (printDecor.spill). Both draw such a box from the same content, so the
// filters see the fragment of the page alone, and their result goes on
// from the part to the fill.
// A box on the page before draws here what it draws past that page's end,
// up from where the part draws the document (pageTop), and one on the next
// page what it draws before that page's start, down from it (next).
type printSource struct {
	flow       *pageFlow
	y0, y1     float32
	end        float32 // of the fill
	up, down   float32
	prev, next bool
	around     []printAround
	fills      []printSpill
}

// shift returns how far from where the part draws the document box d is: not
// at all when the part shows some of it, and where it is past the edge
// between the pages when it is on the one before or after; false when the
// page shows nothing of it.
func (src *printSource) shift(d *printDecor) (float32, bool) {
	switch {
	case d.y1 <= src.y0+printEps:
		return src.up, src.prev && !d.clipped
	case d.y0 >= src.y1-printEps:
		return src.down, src.next && !d.clipped
	}
	return 0, true
}

// printSpill is what a fill paints in box d, a list that it draws dy above
// where the part does the document.
type printSpill struct {
	d    *printDecor
	list *gfx.DisplayList
	dy   float32
}

// printAbs is where the pages show an absolutely positioned box beside a
// broken row: ref is the box around the row that it is placed in (its
// containing block, or its parent when it has no top or bottom inset), st
// the fragments of ref, and y0 and y1 its extent from the top of those
// fragments stitched together, where Chromium's resolution of its insets
// puts it; y is where it is laid out in the document. What it paints is a
// list of its own (printDecor.body), and so is what each of the positioned
// boxes in it that it does not paint itself does (printDecor.kids). clipped
// reports that ref, or a box around it, clips its overflow.
type printAbs struct {
	ref       *Box
	st        *stitch
	y, y0, y1 float32
	parts     []absPart
	clipped   bool
}

// absPart is what page page shows of the box: its content shifted by dy
// from where it is laid out, between y0 and y1 (in the document, as the page
// shows ref, shifted by at); from y1 to end the box goes on without content,
// which starts again on the next page (end is y1 when the content fills the
// part). past marks a page that shows nothing of ref.
type absPart struct {
	page                int
	at, dy, y0, y1, end float32
	past                bool
}

// on returns the part of the box that page page shows, nil for none.
func (a *printAbs) on(page int) *absPart {
	for i := range a.parts {
		if a.parts[i].page == page {
			return &a.parts[i]
		}
	}
	return nil
}

// printDecorMark marks the markers of printDecor boxes: the index of the
// box times eight, plus what the marker stands for (markSelf...). A
// closing bracket (markClose) has no index.
const printDecorMark = 1 << 31

// What a printDecor marker stands for.
const (
	markSelf    = iota // the decorations
	markOutline        // the outline
	markFX             // opens the effects
	markClip           // opens the overflow clip
	markClose          // closes the innermost one opened
	markBody           // the whole box (printAbs), or what its filters apply to (spill)
	markFill           // the same in a fill: the index is of printSource.fills
	markRun            // a run of children (recordRun): the index is of printState.runs
	markKinds   = 8
)

// printAround is a box of pageGeom.decor in an item's strip: dy moves it
// from where the strip draws the document to where the row's fragment is.
type printAround struct {
	bx *Box
	dy float32
}

// decorated reports whether a box with style cs paints decorations (a
// background, a border, a shadow) or an outline.
func decorated(cs *style.ComputedStyle) bool {
	return cs.Visibility == style.VisibilityVisible && (cs.BackgroundColor.A > 0 || len(cs.Backgrounds) > 0 ||
		len(cs.BoxShadows) > 0 || hasBorderWidth(cs) || hasOutline(cs))
}

// placedFX reports whether a box with style cs has effects that depend on
// where it is painted (a clip path, a mask, a backdrop filter) and no
// transform (which would make it monolithic on pages).
func placedFX(cs *style.ComputedStyle) bool {
	return cs.Transform.IsIdentity() && (!cs.ClipPath.IsNone() || !cs.Mask.IsNone() || !cs.BackdropFilter.IsEmpty())
}

// printDecorOf returns the box's printDecor when the painter records the
// document's list and the box is drawn apart, else nil.
func (p *painter) printDecorOf(bx *Box) *printDecor {
	if pr := p.t.pr; pr != nil && p.page == 0 && p.layer != nil && !p.apart {
		return pr.geom.decor[bx]
	}
	return nil
}

// recordApart returns what paint records, in a list of its own.
func (p *painter) recordApart(paint func()) *gfx.DisplayList {
	b := p.b
	p.b, p.apart = gfx.NewBuilder(), true
	paint()
	dl := p.b.Finish()
	p.b, p.apart = b, false
	return dl
}

// recordRun records what paint records, the painting of a run of the
// children of a box, in a list of its own, a marker in the one being
// recorded: the pages that show nothing of it skip it whole (appendPrinted),
// so that a page does not look at every command of a long table.
func (p *painter) recordRun(paint func()) {
	pr, b := p.t.pr, p.b
	p.b = gfx.NewBuilder()
	paint()
	pr.runs = append(pr.runs, p.b.Finish())
	p.b = b
	b.Marker(printDecorMark | uint32(len(pr.runs)-1)*markKinds | markRun)
}

// upright reports whether no transform applies to the children of bx (nil:
// the window's). In a transform, what AppendList drops is not what the
// bounds of a list say: it cuts the bounding boxes of a rotated command and
// of the clips around it apart.
func (bx *Box) upright() bool {
	for ; bx != nil; bx = bx.parent {
		if !bx.pcs.Transform.IsIdentity() || deferredLayer(bx) {
			return false
		}
	}
	return true
}

// appendPrinted appends dl, a list of a printed tree whose blocks and
// brackets are closed in it and that no transform applies to (upright), to
// the page being composed, unless the clip there (the slice's) holds nothing
// of its bounds: every command would be dropped. A list with a marker out of
// any clip is unbounded, so it is never skipped.
func (t *Tree) appendPrinted(dl *gfx.DisplayList) {
	b := t.lay.comp
	// The clip is the Builder's, which drops the empty block. The pixel
	// around is for the rounding of the bounds (the reach of filters).
	b.PushClipRect(dl.Bounds().Outset(1))
	hidden := b.Hidden()
	b.PopClip()
	if !hidden {
		b.AppendList(dl, t.lay.marker)
	}
}

// onPage returns the decorations (or the outline) of d, a box split across
// pages, on page page alone: its fragment there, unclipped.
func (d *printDecor) onPage(t *Tree, page int, outline bool) *gfx.DisplayList {
	if d.page != page {
		d.page, d.pself, d.pout = page, nil, nil
	}
	l := &d.pself
	if outline {
		l = &d.pout
	}
	if *l == nil {
		p := painter{t: t, b: gfx.NewBuilder(), scale: float64(t.scale), page: page + 1}
		if outline {
			p.paintOutline(d.bx)
		} else {
			p.paintSelf(d.bx)
		}
		*l = p.b.Finish()
	}
	return *l
}

// composeDecor composes the printDecor marker id where the marker is: in
// an item's strip that the box is around, at the row's shift, and its
// fragment on the page alone for a box split across pages (the strips of a
// row's rests overlap the part of the box the page before shows);
// elsewhere its decorations as the document's list would draw them. An
// opening bracket pushes the box's effects or overflow clip, for the
// fragment of a split box on the page, as Chromium applies them to each
// fragment; the closing one pops them. In a repeated band, the boxes
// around its table are where the page's part of the flow is (own).
func (t *Tree) composeDecor(id uint32) {
	pr := t.pr
	if pr == nil {
		return
	}
	kind := id % markKinds
	if kind == markClose {
		if n := len(pr.fx); n > 0 {
			p := painter{t: t, b: t.lay.comp}
			p.popEffects(pr.fx[n-1])
			pr.fx = pr.fx[:n-1]
		}
		return
	}
	i := int(id&^printDecorMark) / markKinds
	if kind == markFill {
		if sl := pr.cur; sl != nil && sl.src != nil && i < len(sl.src.fills) {
			s := &sl.src.fills[i]
			t.lay.comp.PushTransform(gfx.Translate(0, s.dy))
			t.composeSpill(s.d, sl.src)
			t.lay.comp.PopTransform()
		}
		return
	}
	if kind == markRun {
		t.appendPrinted(pr.runs[i])
		return
	}
	if i >= len(pr.geom.decors) {
		return
	}
	d := pr.geom.decors[i]
	if kind == markBody && d.item != nil {
		t.composeItem(d)
		return
	}
	if kind == markBody && d.abs == nil {
		if sl := pr.cur; sl != nil && sl.src != nil {
			t.composeSpill(d, sl.src)
		} else if d.body != nil {
			t.lay.comp.AppendList(d.body, t.lay.marker)
		}
		return
	}
	dy, in := float32(0), false
	if sl := pr.cur; sl != nil && d.abs == nil {
		for _, a := range sl.around {
			if a.bx == d.bx {
				dy, in = a.dy, true
				break
			}
		}
		if !in && sl.band && d.at <= sl.table && sl.table < d.next {
			dy, in = sl.own, true
		}
	}
	b := t.lay.comp
	shown := true
	if d.abs != nil {
		part := d.abs.on(pr.page)
		if sl := pr.cur; sl != nil && part != nil {
			switch {
			case sl.band, sl.list == nil && part.past && d.abs.clipped:
				part = nil // beside the rows a page repeats, not in them; see over
			case sl.list == nil:
				dy = part.at - pr.base - sl.dy // (a fill puts it in its place)
			}
		}
		shown = part != nil
		if kind == markBody {
			if shown && d.body != nil {
				show := func(y0, y1 float32, paint func()) {
					b.PushClipRect(gfx.Rect{X0: -printFar, Y0: y0, X1: printFar, Y1: y1})
					b.PushTransform(gfx.Translate(0, part.dy))
					paint()
					b.PopTransform()
					b.PopClip()
				}
				b.PushTransform(gfx.Translate(0, dy))
				show(part.y0, part.y1, func() { b.AppendList(d.body, t.lay.marker) })
				if part.end > part.y1 {
					// The box alone, its bottom edge past the part.
					show(part.y1, part.end, func() {
						p := painter{t: t, b: b, scale: float64(t.scale), page: pr.page + 1}
						u := d.bx.u
						d.bx.u.Y1 += part.end - part.y0 + u.Height()
						p.paintSelf(d.bx)
						d.bx.u = u
					})
				}
				b.PopTransform()
			}
			return
		}
		if shown {
			dy += part.dy
		}
	}
	if kind == markFX || kind == markClip {
		pops := pushedClip
		switch {
		case b.Hidden() || !shown:
			// Nothing of it shows: a block for the closing bracket.
			b.PushClipRect(gfx.Rect{})
		default:
			p := painter{t: t, b: b, scale: float64(t.scale), page: pr.page + 1, dy: dy}
			if kind == markFX {
				pops = p.pushEffects(d.bx)
			} else if !p.pushOverflowClip(d.bx) {
				pops = 0
			}
		}
		pr.fx = append(pr.fx, pops)
		return
	}
	outline := kind == markOutline
	dl := d.self
	if outline {
		dl = d.outline
	}
	if in && pr.stitch[d.bx] != nil {
		dl = d.onPage(t, pr.page, outline)
	}
	if sl := pr.cur; d.ink && !in && sl != nil && sl.src != nil && sl.src.flow == pr.geom.boxes[d.at].flow {
		var ok bool
		if dy, ok = sl.src.shift(d); !ok {
			return
		}
	}
	if dy != 0 {
		b.PushTransform(gfx.Translate(0, dy))
	}
	b.AppendList(dl, nil)
	if dy != 0 {
		b.PopTransform()
	}
}

// composeItem composes d, an item of a broken row that paints over the strips
// beside its own: where the page shows its parts, whatever the strip.
func (t *Tree) composeItem(d *printDecor) {
	pr, b := t.pr, t.lay.comp
	sl := pr.cur
	if sl == nil || slices.Contains(sl.items, d) {
		b.AppendList(d.body, t.lay.marker)
		return
	}
	if sl.band {
		return
	}
	if sl.list == nil {
		b.PushTransform(gfx.Translate(0, -pr.base-sl.dy)) // to the page (a fill is there already)
		defer b.PopTransform()
	}
	for i := range d.slices {
		c, dl := &d.slices[i], d.body
		if c.list != nil {
			dl = c.list
		}
		pr.cur = c
		b.PushClipRect(gfx.Rect{X0: -printFar, Y0: c.clip.Y0, X1: printFar, Y1: c.clip.Y1})
		b.PushTransform(gfx.Translate(0, pr.base+c.dy))
		b.AppendList(dl, t.lay.marker)
		b.PopTransform()
		b.PopClip()
	}
	pr.cur = sl
}

// composeSpill composes what the filters of box d apply to on a page, where
// its part src draws the document: the box whole when the page has all of
// it, else its content in the part and, below it, what the fill paints in
// the box.
func (t *Tree) composeSpill(d *printDecor, src *printSource) {
	pr, b := t.pr, t.lay.comp
	cur := pr.cur
	show := func(sl *printSlice, dl *gfx.DisplayList, dy, y0, y1 float32) {
		if dl == nil || !(y1 > y0) {
			return
		}
		pr.cur = sl
		b.PushClipRect(gfx.Rect{X0: -printFar, Y0: y0, X1: printFar, Y1: y1})
		b.PushTransform(gfx.Translate(0, dy))
		b.AppendList(dl, t.lay.marker)
		b.PopTransform()
		b.PopClip()
		pr.cur = cur
	}
	part := &printSlice{around: src.around, src: src}
	switch dy, ok := src.shift(d); {
	case !ok:
	case d.y1 <= src.y0+printEps || d.y0 >= src.y1-printEps:
		show(&printSlice{}, d.body, dy, -printFar, printFar)
	case d.y0 >= src.y0-printEps && d.y1 <= src.y1+printEps:
		show(part, d.body, 0, -printFar, printFar)
	default:
		show(part, d.body, 0, src.y0, src.y1)
		for i := range src.fills {
			if s := &src.fills[i]; s.d == d {
				show(&printSlice{src: src}, s.list, -s.dy, src.y1, src.end)
			}
		}
	}
}

// docScroller returns the scroll space of the document's content: the
// root's, when its content moves (it overflows a page); nil otherwise (the
// document is one page).
func (t *Tree) docScroller() *scroller {
	if t.rootBox == nil {
		return nil
	}
	if s := t.rootBox.scr; s != nil && s.chunked {
		return s
	}
	return nil
}

// A container that overflows only sideways breaks across pages like any
// box: its content has no scroll space of its own there (painter.offset),
// so the boxes and the text in it are placed at its offset, and its overflow
// clip cuts what does not show.

// slide returns how far left such a container places its content (zero for
// every other box, and in a window).
func (b *Box) slide() float32 {
	if s := b.scr; s != nil && !s.chunked {
		return s.soff.X
	}
	return 0
}

// paperSlide returns how far left of its place in parent, its layout
// parent, the slides put bx: parent's, or, for a box out of flow whose
// containing block is further up, none of those between, which parent has
// (those of its own chain of containing blocks).
func paperSlide(bx, parent *Box) float32 {
	cb := containingBlock(bx)
	if cb == parent || cb == nil {
		return parent.slide()
	}
	d := float32(0)
	for a := containingBlock(parent); a != nil && a != cb; a = containingBlock(a) {
		d -= a.slide()
	}
	return d
}

// textRect returns the content rect of paragraph bx, where its text is
// painted.
func (p *painter) textRect(bx *Box) gfx.Rect {
	return contentRect(p.rect(bx), bx.ld.Layout()).Translate(-bx.slide(), 0)
}

// inDoc reports whether scroll space s moves with the document's content.
func (t *Tree) inDoc(s *scroller) bool {
	doc := t.docScroller()
	for ; s != nil; s = s.outer() {
		if s == doc {
			return true
		}
	}
	return false
}

// printPage composes the page that shows c of the document: the frame of
// the last paint with the document moved up by c.top and clipped to
// [0, c.end-c.top), placed on the paper by place, over the canvas.
func (t *Tree) printPage(c pageCut, paper gfx.Rect, place gfx.Affine) *gfx.DisplayList {
	doc := t.docScroller()
	var saved gfx.Point
	if doc != nil {
		saved = doc.soff
		doc.soff = gfx.Point{Y: c.top - c.flow.headH()} // the document starts below the repeated headers
	}
	t.pr.next, t.pr.rest = t.pageParts(&c)
	t.pr.page = c.page
	frame := t.composite()
	if doc != nil {
		doc.soff = saved
	}
	b := gfx.NewBuilder()
	b.FillRect(paper, t.CanvasColor())
	b.PushTransform(place)
	b.AppendList(frame, nil)
	b.PopTransform()
	return b.Finish()
}

// printSlice is a part of the document a page shows, for composeLayer: the
// clip in the page's content area, the vertical shift of the document
// beyond its scroll offset, the list drawn (nil: the chunk's), and, in an
// item's strip, the boxes around its rows that are drawn apart, at the
// rows' shifts (composeDecor).
type printSlice struct {
	clip   gfx.Rect
	dy     float32
	list   *gfx.DisplayList
	around []printAround
	src    *printSource // nil when no filter spills, and for a band
	// band: the slice is a repeated band of the rows of table (an index in
	// pageGeom.boxes); own is how far the part of its flow the page shows is
	// shifted from it, for the boxes around the table drawn apart.
	band  bool
	table int
	own   float32
	// items are the overflowing items (printDecor.item) that the slice shows a
	// part of.
	items []*printDecor
}

// printSlices returns the parts of the document a page shows of chunk l,
// when l is the document's content in the window's list (the root's
// content, or a box hoisted from it): the page's parts of the document's
// flows (pageParts), the fills below them (with the first such chunk),
// then the bands of the headers and footers they repeat (composeLayer).
// nil for every other chunk.
func (t *Tree) printSlices(l *layer) []printSlice {
	if l.parent != nil || !t.inDoc(l.space) {
		return nil
	}
	out := t.pr.next
	t.pr.next = t.pr.rest
	return out
}

// ---------------------------------------------------------------------
// Where pages break.

// Orphans and widows: the fewest lines of a paragraph a page break leaves
// on the page before it and after it, unless nothing else fits (CSS's
// initial values).
const (
	printOrphans = 2
	printWidows  = 2
)

// printEps is the tolerance of pagination's comparisons of edges, in
// logical pixels: lines that meet are adjacent even when their sums round
// apart.
const printEps = 1.0 / 64

// pageCut is a page: the part of the document it shows, [top, end) of the
// document's flow (whose cut, flow, holds those of the rows it breaks
// inside of or goes on in, the header and footer bands it repeats and the
// room below it), the index of the page, and whether it is the last one
// (whose part of the document is clipped at the end of its content area:
// the ink below the document's end shows).
// flow is nil for a document without a scrolling root. over marks a page
// after the document's end, which shows the rest of an absolute box
// (pageGeom.over).
type pageCut struct {
	top, end   float32
	flow       *flowCut
	page       int
	last, over bool
}

// pageFrag is a box painted again in a fill, below the part of a flow a
// page shows (fillList): one split at the part's end, whose fragment
// reaches grow below it, its bottom edge moved down by move and its
// fragment clipped at clip (in the document) when it ends before the fill
// does; or, ink, one that ended on the page, painted again for its ink
// below the end (a shadow, an outline). next is the index past those of
// its descendants (which are in it), dy the shift of it and of them from
// where their parent is drawn (the items of a row a page goes on in are
// shifted each on its own). One with abs is a box placed on its own
// (printAbs) in the box it is in; one with over is a box of the next page
// that draws over the end of this one; one with item is an item of a row
// that paints over the strip of another (composeItem).
type pageFrag struct {
	bx               *Box
	abs              *printDecor
	grow, move, clip float32
	dy               float32
	next             int
	ink              bool
	over             *printDecor
	item             *printDecor
}

// printFar is a coordinate beyond any document: what a clip leaves open.
const printFar = 1 << 24

// pageBand is the rows of a repeated header or footer: the document's
// [y0, y1) over [x0, x1], or over the whole page when full.
// table is the index of its table in pageGeom.boxes.
type pageBand struct {
	y0, y1, x0, x1 float32
	full           bool
	table          int
}

// rowGroup is a table's header or footer row group in the document
// (TableGroup): the union r of its boxes, the table (their parent box, at
// index at of pageGeom.boxes) and the flow it is in, whether it is a group of the body (a table's
// later header or footer group), whether it repeats, and where the
// table's body starts (before a footer) or ends (after a header).
type rowGroup struct {
	foot   bool
	r      gfx.Rect
	table  *Box
	at     int
	flow   *pageFlow
	body   bool
	repeat bool
	bodyAt float32
	band   pageBand
}

// ySpan is a vertical interval of the document.
type ySpan struct{ y0, y1 float32 }

// breakMark is a break-before or break-after value at y (a box's top or
// bottom), or an orphans and widows constraint between two lines (line).
type breakMark struct {
	y     float32
	b     style.Break
	after bool
	line  bool
}

// pageGeom is what pagination reads of the laid-out document: its boxes in
// tree order, its flows (the document's first, then the items of rows in
// tree order) and the tables' row groups.
type pageGeom struct {
	boxes  []pageBox
	doc    *pageFlow
	flows  []*pageFlow
	groups []*rowGroup
	byEl   map[*Element]*rowGroup
	// decor holds the boxes the pages draw apart (printDecor), decors them
	// by index, and abs those placed on their own (printAbs), in tree
	// order, by the box they are placed in.
	decor  map[*Box]*printDecor
	decors []*printDecor
	abs    map[*Box][]*printDecor
	// over holds, by page, the boxes placed on their own that the page shows
	// out of the box they are placed in.
	over map[int][]*printDecor
	// filtered reports that a box has filters, spills that those of one draw
	// out of it over the edge of a page's part (findSpills).
	filtered, spills bool
	// inked reports that a box has a shadow or an outline, inks that those of
	// one reach over the edge of a page's part.
	inked, inks bool
	// ph is the height of a page's content area; below reports, while a page
	// is cut, that it has something before the part being cut: the items of
	// a row that starts after the top of its flow's part, or what is after
	// the rests of one.
	ph    float32
	below bool
}

// pageBox is a box of the document (bx): its vertical extent and those of
// its children in the document (of its lines, for a paragraph); the end of
// its content box (c1) and its bottom margin (mb); where its last child (or
// line) ends (last), and with that child's bottom margin (kidEnd), the
// content box's top when it has none in the document; whether it is
// monolithic (atom); the index past its subtree in pageGeom.boxes (next:
// they are in tree order), that of its parent (-1 for the root), and the
// flow it is in (an item of a row is the first box of its own). ref is the
// index of the box an absolutely positioned one is placed in (absRef; -1 for
// every other box), apart whether the pages place it, or one it is in, on
// its own (printAbs), spill how far filters may draw out of the ink of its
// subtree (findSpills).
type pageBox struct {
	bx           *Box
	y0, y1       float32
	kids         []ySpan
	root, atom   bool
	c1, mb       float32
	last, kidEnd float32
	next         int
	parent, ref  int32
	apart        bool
	spill        float32
	flow         *pageFlow
}

// pageFlow is a flow of the document that a page breaks on its own (see
// "Parallel flows" at the top of print.go): the document, or an item of a
// row. y0 and y1 are its extent (the item's border box; the document's
// height); own its boxes in tree order (an item's first; not those of the
// items of its rows); atoms what a page must not cut in it (each of its
// rows is one); bottoms the bottom edges of its boxes (an item's own is
// the flow it is an item of); marks and inside its break values; rows its
// rows in order, and gaps where it may break. parts are its parts on the
// pages, in page order (collectParts). abs marks the flow of an absolutely
// positioned box inside the box it is placed in: it changes nothing of where
// the pages break, and breaks where they do (breakAbs).
type pageFlow struct {
	item    int
	abs     bool
	y0, y1  float32
	own     []int32
	atoms   []ySpan
	bottoms []float32
	marks   []breakMark
	inside  []ySpan
	rows    []*pageRow
	gaps    []gap
	parts   []*flowCut
}

// pageRow is a row of a flow: a flex line or a grid row whose items are
// side by side, each a flow of its own, from the items' top to their
// bottom (y0, y1), in container box (an index in pageGeom.boxes); line is
// where the line starts (the container's content box on one flex line,
// else the items' highest margin edge). items are in tree order, x0 and x1
// their border boxes' sides, byX their indices from left to right; forced
// is where the first forced break inside an item is (+Inf for none).
type pageRow struct {
	box    int
	y0, y1 float32
	line   float32
	items  []*pageFlow
	x0, x1 []float32
	byX    []int
	forced float32
	over   bool         // an item paints over the strips beside its own (findOverflows)
	inkX   [][2]float32 // the sides of what each item paints (seam)
	beside []gfx.Rect   // what the boxes outside the row paint over it, from the top (seam)
}

// gap is an interval between atoms where a page may break.
type gap struct {
	g0, g1        float32
	forced, avoid bool
}

// flowAt is where a flow goes on at the top of a page: at y, or, inside its
// row row, each item where items says (nil: it ended on a page before).
// For an item stretched to its row, used is how tall its fragments on the
// pages before are, and less how much shorter than what is laid out from
// here on its rest is (shorten).
type flowAt struct {
	y          float32
	row        *pageRow
	items      []*flowAt
	used, less float32
}

// flowCut is the part of a flow a page shows: [top, end) of it, with the
// rests of the row it goes on in (cont) at its top, band high, and the row
// it breaks inside of (brk) at its end; cont and brk are the same row when
// the row goes on past the page. With cont, top is where the rests would
// start were they one box ending where the row ends (the row's end less
// band), so the part is end - top high on the page in every case. heads
// and feet are the header and footer bands of its tables it repeats above
// and below it. The page places the part at at (from the top of its
// content area, below the heads), its strip reaching down to bottom (the
// band's end for an item of a row that ends on the page, else the end of
// the content area); room is the height below the part (the feet are drawn
// in it), frags the boxes painted again there (fragments). page is the index
// of the page, prev and next the parts of f on the pages before and after
// (collectParts). less is flowAt's, for a part that ends the flow.
type flowCut struct {
	f              *pageFlow
	top, end, band float32
	cont, brk      *rowCut
	heads, feet    []pageBand
	at, bottom     float32
	room           float32
	frags          []pageFrag
	page           int
	prev, next     *flowCut
	less           float32
}

// headH returns the height the repeated headers take above the part.
func (fc *flowCut) headH() float32 { return bandsH(fc.heads) }

// bandsH returns the height of bands stacked.
func bandsH(bands []pageBand) float32 {
	h := float32(0)
	for _, b := range bands {
		h += b.y1 - b.y0
	}
	return h
}

// rowCut is a row a page breaks inside of or goes on in, with the parts of
// its items (nil for one not on the page).
type rowCut struct {
	row   *pageRow
	items []*flowCut
}

// flowBreak is where a page ends a flow: at end, inside the row brk when
// it is not nil, going on at next (nil: the flow ends); ok when it is a
// place the flow may break at (or the flow ends), avoided when break values
// or orphans and widows avoid it.
type flowBreak struct {
	end         float32
	brk         *rowCut
	next        *flowAt
	ok, avoided bool
}

// pageCuts returns the parts of the document the pages show.
func (t *Tree) pageCuts() []pageCut {
	ph := t.viewport.H
	doc := t.docScroller()
	if doc == nil {
		return []pageCut{{top: 0, end: ph}}
	}
	g := &pageGeom{ph: ph}
	g.doc = g.newFlow(0, ph+doc.max.Y)
	t.pageWalk(g, t.rootBox, doc, g.doc, nil, -1)
	docEnd := g.docEnd()
	g.doc.y1 = docEnd
	t.rowGroups(g, doc, ph)
	for i := len(g.flows) - 1; i >= 0; i-- {
		f := g.flows[i]
		f.prepare() // the items' flows before the rows'
		if f != g.doc && !f.abs {
			g.propagate(f)
		}
	}
	var cuts []pageCut
	at := flowAt{}
	for {
		fc, next, _, _ := g.cut(g.doc, at, ph)
		c := pageCut{top: fc.top, end: fc.end, flow: fc, page: len(cuts)}
		if next == nil {
			c.last = true
			cuts = append(cuts, c)
			break
		}
		if nt := g.effTop(next); !moved(&at, next) || next.row == nil && nt >= docEnd-printEps {
			// The end (or float precision far down a document): with
			// nothing after the page but empty space, the last page.
			c.last = next.row == nil && nt >= docEnd-printEps && len(fc.feet) == 0
			cuts = append(cuts, c)
			break
		}
		cuts = append(cuts, c)
		at = *next
	}
	for i := range cuts {
		cuts[i].flow.collectParts(i)
	}
	g.findAbs()
	if len(cuts) > 1 {
		g.findSpills()
		g.findOverflows()
	}
	for i := range cuts {
		c := &cuts[i]
		g.place(c.flow, 0, ph, c.last)
	}
	t.pr.geom = g
	if len(cuts) > 1 || len(g.abs) > 0 {
		t.pr.stitch = g.stitches()
		// The pages that only the rest of an absolute box is on.
		for end := cuts[len(cuts)-1].end; len(g.over[len(cuts)]) > 0; {
			n := len(cuts)
			cuts = append(cuts, pageCut{top: end, end: end, flow: &flowCut{f: g.doc, top: end, end: end, page: n}, page: n, over: true})
		}
	}
	return cuts
}

// docEnd returns where the document ends: where its root's content does,
// without the absolute boxes that go on after everything else, whose rest has
// pages of its own (breakAbs).
func (g *pageGeom) docEnd() float32 {
	root := &g.boxes[0]
	flow, abs := root.kidEnd+root.y1-root.c1, float32(0)
	for i := range g.boxes {
		if b := &g.boxes[i]; b.flow.abs {
			abs = max(abs, b.y1)
		} else {
			flow = max(flow, b.y1)
		}
	}
	if abs < g.doc.y1-printEps {
		return g.doc.y1
	}
	return min(max(flow, g.ph), g.doc.y1)
}

// collectParts adds fc, on page page, to the parts of its flow, and those of
// the items of the rows it goes on in and breaks inside of to theirs.
func (fc *flowCut) collectParts(page int) {
	f := fc.f
	if n := len(f.parts); n > 0 {
		fc.prev = f.parts[n-1]
		fc.prev.next = fc
	}
	fc.page, f.parts = page, append(f.parts, fc)
	collect := func(rc *rowCut) {
		if rc == nil {
			return
		}
		for _, s := range rc.items {
			if s != nil {
				s.collectParts(page)
			}
		}
	}
	collect(fc.cont)
	if fc.brk != fc.cont {
		collect(fc.brk)
	}
}

// decorOf returns the printDecor of box bx, at index i of g.boxes (-1 for
// one that is not in it), a new one when it has none.
func (g *pageGeom) decorOf(bx *Box, i int) *printDecor {
	if d := g.decor[bx]; d != nil {
		return d
	}
	if g.decor == nil {
		g.decor = map[*Box]*printDecor{}
	}
	d := &printDecor{bx: bx, at: i, id: printDecorMark | uint32(len(g.decors))*markKinds, page: -1}
	if i >= 0 {
		d.next = g.boxes[i].next
	}
	g.decor[bx], g.decors = d, append(g.decors, d)
	return d
}

// findAbs finds the absolutely positioned boxes that the pages place on
// their own (printAbs): those placed in a box that is split across pages or
// around a broken row. They belong to it, not to the items whose strips they
// are in.
func (g *pageGeom) findAbs() {
	around := map[int32]bool{} // the boxes around broken rows
	for _, f := range g.flows {
		for _, fc := range f.parts {
			if fc.brk == nil {
				continue
			}
			for _, j := range g.chain(f, fc.brk.row.box) {
				around[int32(j)] = true
			}
		}
	}
	for i := range g.boxes {
		b := &g.boxes[i]
		if b.ref < 0 || around[int32(i)] || b.apart {
			continue
		}
		if !around[b.ref] && !g.leaves(b) {
			b.flow.parts = g.partsOf(b.ref) // it moves with the content
			continue
		}
		for j := i; j < b.next; j++ {
			g.boxes[j].apart = true
		}
		a := &printAbs{ref: g.boxes[b.ref].bx}
		// With the positioned boxes in it that it does not paint.
		var add func(bx *Box, i int) *printDecor
		var below func(d *printDecor, bx *Box)
		add = func(bx *Box, i int) *printDecor {
			d := g.decorOf(bx, i)
			d.abs, d.oclip = a, clipsOverflow(bx.pcs)
			if !stacking(bx) {
				below(d, bx)
				slices.SortStableFunc(d.kids, func(a, b *printDecor) int { return cmp.Compare(zIndex(a.bx), zIndex(b.bx)) })
			}
			return d
		}
		below = func(d *printDecor, bx *Box) {
			for _, k := range bx.kids {
				switch {
				case k.ls.Display == layout.DisplayNone || k.pcs == nil || k.pcs.Position == style.PositionFixed:
				case k.withAnchor() || k.inGroup(): // painted with a span
				case participant(k):
					d.kids = append(d.kids, add(k, -1))
				default:
					below(d, k)
				}
			}
		}
		if g.abs == nil {
			g.abs = map[*Box][]*printDecor{}
		}
		d := add(b.bx, i)
		d.path = stackPath(b.bx)
		g.abs[a.ref] = append(g.abs[a.ref], d)
	}
	for _, ds := range g.abs {
		slices.SortFunc(ds, paintOrder)
	}
}

// leaves reports whether absolute box b shows out of the page's part of the
// flow of the box it is placed in that has the top of that box, or whether
// the part ends inside the box. In the root, by its insets, it is where the
// pages stitched together put it.
func (g *pageGeom) leaves(b *pageBox) bool {
	r := &g.boxes[b.ref]
	y0, y1, at := b.y0, b.y1, r.y0
	if b.ref == 0 {
		at = b.y0
	}
	for i := int(b.ref); i > 0; i = int(g.boxes[i].parent) {
		if c := &g.boxes[i]; clipsOverflow(c.bx.pcs) {
			y0, y1 = max(y0, c.y0), min(y1, c.y1)
		}
	}
	parts := g.partsOf(b.ref)
	k := partAt(parts, at)
	if k == len(parts) {
		return true
	}
	fc := parts[k]
	end := fc.end
	if fc == g.doc.parts[len(g.doc.parts)-1] {
		end = max(end, fc.top+g.ph) // it shows what is below it
	}
	return end < y1-printEps || fc.top > y0+printEps || b.ref > 0 && end < r.y1-printEps ||
		b.ref == 0 && !b.static() && fc.top-fc.headH() != float32(fc.page)*g.ph
}

// partsOf returns the parts of the pages that show box i: those of its flow,
// or, for an item of a row that no page breaks, of the flow around it.
func (g *pageGeom) partsOf(i int32) []*flowCut {
	f := g.boxes[i].flow
	for len(f.parts) == 0 && f != g.doc {
		f = g.boxes[g.boxes[f.item].parent].flow
	}
	return f.parts
}

// static reports whether absolute box b has no top nor bottom inset.
func (b *pageBox) static() bool {
	return b.bx.ls.Inset.Top.IsAuto() && b.bx.ls.Inset.Bottom.IsAuto()
}

// partAt returns the index of the first of parts that ends after y.
func partAt(parts []*flowCut, y float32) int {
	k, _ := slices.BinarySearchFunc(parts, y, func(fc *flowCut, y float32) int {
		if fc.end > y+printEps {
			return 1
		}
		return -1
	})
	return k
}

// findSpills finds the boxes with filters that draw out of them (a blur, a
// drop shadow) over an edge of a part of the pages: their filters apply
// to the fragment on each page alone (composeSpill). A monolithic box
// that a page cuts is not one: it is drawn whole, and cut.
func (g *pageGeom) findSpills() {
	if g.inked {
		g.findInks()
	}
	if !g.filtered {
		return
	}
	end := g.doc.parts[len(g.doc.parts)-1] // shows what is below it
	for i := len(g.boxes) - 1; i > 0; i-- {
		b := &g.boxes[i]
		o := float32(0)
		if cs := b.bx.pcs; !cs.Filter.IsEmpty() {
			o = gfx.FiltersOutset(cs.Filter.List())
			b.spill += o
		}
		up := &g.boxes[b.parent]
		up.spill = max(up.spill, b.spill)
		if !(o > 0) || b.apart {
			continue
		}
		over, cut := false, false
		at := func(y float32) {
			over = over || y > min(b.y0, b.bx.ink.Y0)-b.spill && y < max(b.y1, b.bx.ink.Y1)+b.spill
			cut = cut || y > b.y0+printEps && y < b.y1-printEps
		}
		for _, fc := range b.flow.parts {
			if fc.top > fc.f.y0+printEps {
				at(fc.top)
			}
			if fc != end {
				at(fc.end)
			}
		}
		if over && !(cut && b.atom) {
			d := g.decorOf(b.bx, i)
			d.spill, d.y0, d.y1 = true, b.y0, b.y1
			for j := i + 1; j < b.next; j++ {
				d.y0, d.y1 = min(d.y0, g.boxes[j].y0), max(d.y1, g.boxes[j].y1)
			}
			g.spills = true
		}
	}
}

// findInks finds the boxes whose shadow or outline reaches over the edge of a
// part of the pages that the box itself does not cross.
func (g *pageGeom) findInks() {
	end := g.doc.parts[len(g.doc.parts)-1]
	for i := 1; i < len(g.boxes); i++ {
		b := &g.boxes[i]
		up, down := inkReach(b.bx.pcs)
		if !(max(up, down) > 0) || b.apart {
			continue
		}
		// The parts that the ink reaches, in order.
		parts := b.flow.parts
		k, _ := slices.BinarySearchFunc(parts, b.y0-up, func(fc *flowCut, y float32) int {
			if fc.end >= y {
				return 1
			}
			return -1
		})
		for ; k < len(parts) && parts[k].top <= b.y1+down; k++ {
			fc := parts[k]
			if y := fc.top; !(y > fc.f.y0+printEps && y >= b.y1-printEps && y < b.y1+down) {
				if y = fc.end; fc == end || !(y <= b.y0+printEps && y > b.y0-up || y >= b.y1-printEps && y < b.y1+down) {
					continue
				}
			}
			d := g.decorOf(b.bx, i)
			d.deco, d.ink, d.clipped, d.y0, d.y1 = true, true, g.clipped(i), b.y0, b.y1
			g.inks = true
			break
		}
	}
}

// findOverflows finds the items of the rows that the pages break inside of
// that paint past the strips the pages draw them in (row): a line that does
// not fit, a shadow.
func (g *pageGeom) findOverflows() {
	for _, f := range g.flows {
		for _, fc := range f.parts {
			if fc.brk == nil {
				continue
			}
			r := fc.brk.row
			for n, k := range r.byX {
				it := r.items[k]
				b := &g.boxes[it.item]
				if !(n > 0 && b.bx.ink.X0+1 < (r.x1[r.byX[n-1]]+r.x0[k])/2 || n < len(r.byX)-1 && b.bx.ink.X1-1 > (r.x1[k]+r.x0[r.byX[n+1]])/2) ||
					slices.ContainsFunc(it.parts, func(fc *flowCut) bool { return fc.cont != nil || fc.brk != nil }) {
					continue // (the strips of a row in it are not one part)
				}
				if d := g.decor[b.bx]; d == nil || !d.spill && d.abs == nil {
					g.decorOf(b.bx, it.item).item, r.over = it, true
				}
			}
		}
	}
}

// clipped reports whether a box around box i, below the root, clips its
// overflow.
func (g *pageGeom) clipped(i int) bool {
	for i = int(g.boxes[i].parent); i > 0; i = int(g.boxes[i].parent) {
		if clipsOverflow(g.boxes[i].bx.pcs) {
			return true
		}
	}
	return false
}

// shaped reports whether box i or a box around it, below the root, has a clip
// path or a mask, which cut what is out of the box.
func (g *pageGeom) shaped(i int) bool {
	for ; i > 0; i = int(g.boxes[i].parent) {
		if cs := g.boxes[i].bx.pcs; !cs.ClipPath.IsNone() || !cs.Mask.IsNone() {
			return true
		}
	}
	return false
}

// inkReach returns how far the outer shadows and the outline of a box with
// style cs reach above and below it.
func inkReach(cs *style.ComputedStyle) (up, down float32) {
	if cs.Visibility != style.VisibilityVisible {
		return 0, 0
	}
	for i := range cs.BoxShadows {
		if sh := &cs.BoxShadows[i]; !sh.Inset {
			r := sh.Spread + 1.5*max(sh.Blur, 0)
			up, down = max(up, r-sh.OffsetY), max(down, r+sh.OffsetY)
		}
	}
	if hasOutline(cs) {
		r := cs.Outline.Offset + cs.Outline.Width
		up, down = max(up, r), max(down, r)
	}
	return up, down
}

// stitchAbs finds where the pages show box i, one of findAbs, from the
// parts of the flows on the pages: its insets are from the edges of the
// fragments of the box it is placed in stitched together (as tall as them
// when both are set), as Chromium resolves them, or, without any, it stays
// where it is in the content.
func (g *pageGeom) stitchAbs(i int) {
	b := &g.boxes[i]
	d, r := g.decor[b.bx], &g.boxes[b.ref]
	a, st := d.abs, g.stitchOf(int(b.ref))
	if b.ref == 0 {
		st = g.stitchPages()
	}
	if st == nil {
		// Whole on a page.
		fcs, k := g.partsOf(b.ref), 0
		for k < len(fcs)-1 && fcs[k].end <= r.y0+printEps {
			k++
		}
		st = &stitch{h: r.y1 - r.y0, parts: []stitchPart{{page: fcs[k].page, y0: r.y0, y1: r.y1, top: r.y0, f0: r.y0, fh: r.y1 - r.y0}}}
	}
	// Its containing block: in the document, and where the stitched fragments
	// have its top.
	c0, c1, top0, h := r.y0, r.y1, float32(0), st.h
	if in, ok := b.bx.spanPadding(); ok {
		c0, c1 = in.Y0, in.Y1
		top0 = st.at(c0, true)
		h = st.at(c1, false) - top0
	} else if b.ref == 0 {
		h = c1 - c0 // its insets are from the edges of the first page
	}
	more := h - (c1 - c0)
	part := func(d layout.Dim) float32 { // of the added height, for a percentage
		if d.Unit == layout.UnitPercent {
			return more * d.Value
		}
		return 0
	}
	ls := &b.bx.ls
	top, bottom := ls.Inset.Top, ls.Inset.Bottom
	y, grow := top0+b.y0-c0, part(ls.Height)
	switch {
	case !top.IsAuto() && !bottom.IsAuto() && ls.Height.IsAuto():
		y, grow = y+part(top), more-part(top)-part(bottom)
	case !top.IsAuto():
		y += part(top)
	case !bottom.IsAuto():
		y += more - part(bottom) - grow
	default:
		y = st.at(b.y0, b.bx.anchor != nil) // with its line
	}
	a.st, a.y, a.y0, a.clipped = st, b.y0, y, b.ref > 0 && clipsOverflow(r.bx.pcs) || g.clipped(int(b.ref))
	a.y1 = y + max(b.y1-b.y0+grow, 0)
	b.bx.u.Y1 = b.y0 + a.y1 - a.y0
	g.breakAbs(b, d)
}

// spanPadding returns the containing block that a span of the paragraph beside
// bx, an absolutely positioned box, makes for it (Box.anchorCB), in the
// document; false when none does.
func (bx *Box) spanPadding() (gfx.Rect, bool) {
	an := bx.anchor
	if an == nil || an.parent != bx.parent || bx.anchorCB < 0 || an.para == nil {
		return gfx.Rect{}, false
	}
	r, ok := an.para.padding(int(bx.anchorCB))
	c := contentRect(an.u, an.ld.Layout())
	return r.Translate(c.X0, c.Y0), ok
}

// stitchPages returns the root's fragments: the pages.
func (g *pageGeom) stitchPages() *stitch {
	st := &stitch{bx: g.boxes[0].bx, h: float32(len(g.doc.parts)) * g.ph}
	for i, fc := range g.doc.parts {
		f0 := fc.top - fc.headH()
		st.parts = append(st.parts, stitchPart{page: i, y0: fc.top, y1: fc.end, top: f0 - float32(i)*g.ph, f0: f0, fh: g.ph})
	}
	return st
}

// breakAbs finds the parts of box b, whose decor is d, in the fragments of
// the box it is placed in. Its content breaks where the content of a flow may,
// as in Chromium: a line that a fragment's end crosses goes on to the next
// one, and what is left after the last one to the pages that follow, from
// their top, added to the document's when it has no more (pageCuts). What is
// above the page of the first one is at the end of the pages before.
func (g *pageGeom) breakAbs(b *pageBox, d *printDecor) {
	f, a, r := b.flow, d.abs, &g.boxes[b.ref]
	if a.clipped && slices.ContainsFunc(r.bx.kids, func(k *Box) bool {
		return k.ls.Display != layout.DisplayNone && k.ls.Position != layout.PositionAbsolute
	}) {
		// Cut where it must: it is clipped with content in flow, where
		// Chromium cuts it so too.
		f = &pageFlow{y0: b.y0}
	} else if d := a.y1 - a.y0 - (b.y1 - b.y0); d != 0 {
		b.y1, b.c1 = b.y1+d, b.c1+d
	}
	f.y1 = b.y0 + a.y1 - a.y0
	for _, s := range f.atoms {
		f.y1 = max(f.y1, s.y1) // past a height of its own
	}
	f.gaps = f.findGaps()
	ls := &b.bx.ls // of a height that its content does not change
	fixed := !ls.Height.IsAuto() || !ls.Inset.Top.IsAuto() && !ls.Inset.Bottom.IsAuto()
	at, pos, last := b.y0, a.y0, len(a.st.parts)-1
	fcs := g.partsOf(b.ref)
	shiftOn := func(page int) float32 {
		k, _ := slices.BinarySearchFunc(fcs, page, func(fc *flowCut, page int) int { return cmp.Compare(fc.page, page) })
		return fcs[k].at - fcs[k].top
	}
	first := a.st.parts[0]
	head := first.f0 + shiftOn(first.page) // the room above it on its page
	before := 0
	if up := first.f0 - first.top - head - pos; up > printEps {
		before = min(int(math.Ceil(float64((up-printEps)/g.ph))), first.page)
	}
	var part stitchPart
	f0, f1, shift := float32(0), float32(0), float32(0)
	for i := -before; ; i++ {
		switch {
		case i < 0:
			f0 = first.f0 - first.top - head + float32(i)*g.ph
			f1, part = f0+g.ph, stitchPart{page: first.page + i, top: -f0}
		case i <= last:
			part = a.st.parts[i]
			f0 = part.f0 - part.top
			f1, shift = f0+part.fh, shiftOn(part.page)
			if i == last {
				f1 = f0 + g.ph - (part.f0 + shift) // the end of the page
			}
		default:
			f0, f1 = f1, f1+g.ph
			part, shift = stitchPart{page: part.page + 1, top: -f0}, 0 // from its top
		}
		if !(f1 > f0) && i > last {
			return // float precision, far down
		}
		if pos >= f1-printEps {
			continue
		}
		p := absPart{page: part.page, at: shift, dy: part.top + pos - at, y0: -printFar, y1: printFar, end: printFar, past: i < 0 || i > last}
		if at > b.y0 {
			p.y0 = part.top + pos
		}
		end := f.y1
		if len(f.atoms) > 0 {
			if fc, next, _, _ := g.cutIn(f, flowAt{y: at}, f1-pos, false); next != nil {
				p.y1, p.end, end = part.top+pos+fc.end-at, part.top+f1, next.y
			}
		} else if f.y1-at > f1-pos+printEps {
			end = at + f1 - pos
			p.y1, p.end = part.top+f1, part.top+f1
		}
		if fixed {
			p.end = min(p.end, part.top+a.y1)
		}
		a.parts = append(a.parts, p)
		if (i < 0 || i >= last || b.ref == 0) && !g.shaped(int(b.parent)) {
			if g.over == nil {
				g.over = map[int][]*printDecor{}
			}
			g.over[p.page] = append(g.over[p.page], d)
		}
		if !(end < f.y1-printEps) {
			return
		}
		at, pos = end, f1
	}
}

// findDecors adds to g.decor the boxes drawn apart from the document's
// list: the boxes around the rows that the pages go on in (each
// row's container and its ancestors in the row's flow) that have
// decorations or an outline, effects that depend on where they are painted
// or an overflow clip, the boxes of stitch (split across pages) that have a
// clip path or a mask, and those around a table with a repeated header or
// footer that have background images or an outline.
func (g *pageGeom) findDecors(stitch map[*Box]*stitch) {
	for _, f := range g.flows {
		for _, fc := range f.parts {
			if fc.cont == nil {
				continue
			}
			for _, j := range g.chain(f, fc.cont.row.box) {
				bx := g.boxes[j].bx
				if cs := bx.pcs; decorated(cs) || placedFX(cs) || clipsOverflow(cs) {
					d := g.decorOf(bx, j)
					d.deco, d.fx, d.oclip = decorated(cs), placedFX(cs), clipsOverflow(cs)
				}
			}
		}
	}
	for _, f := range g.flows {
		for _, bi := range f.own {
			i, b := int(bi), &g.boxes[bi]
			if stitch[b.bx] == nil {
				continue
			}
			cs := b.bx.pcs
			if placedFX(cs) && (!cs.ClipPath.IsNone() || !cs.Mask.IsNone()) {
				g.decorOf(b.bx, i).fx = true
			}
			if (len(cs.Backgrounds) > 0 || hasOutline(cs)) &&
				slices.ContainsFunc(g.groups, func(rg *rowGroup) bool { return rg.repeat && i <= rg.at && rg.at < b.next }) {
				g.decorOf(b.bx, i).deco = true
			}
		}
	}
}

// newFlow returns a new flow from y0 to y1, added to g.flows.
func (g *pageGeom) newFlow(y0, y1 float32) *pageFlow {
	f := &pageFlow{y0: y0, y1: y1}
	g.flows = append(g.flows, f)
	return f
}

// effTop returns where the part of a flow that goes on at a starts on the
// next page, in the document: a's y, or, inside a row, the row's end less
// the height of its items' rests (see flowCut).
func (g *pageGeom) effTop(a *flowAt) float32 {
	if a.row == nil {
		return a.y
	}
	return a.row.y1 - g.restH(a)
}

// restH returns the height of the rests of the items of a row a flow goes
// on in (a): the tallest, each from where it goes on to its end.
func (g *pageGeom) restH(a *flowAt) float32 {
	h := float32(0)
	for k, ia := range a.items {
		if ia != nil {
			h = max(h, a.row.items[k].y1-g.effTop(ia)-ia.less)
		}
	}
	return h
}

// cut returns the part of flow f, going on at a, that a page shows when
// room is left for it below a's place, where f goes on after it (nil: it
// ends on the page) and how good the break is (flowBreak's ok and
// avoided): the headers of its tables the part repeats and the footers it
// may (those of the tables that go on past where it could end) take room
// from it (cutIn).
func (g *pageGeom) cut(f *pageFlow, a flowAt, room float32) (*flowCut, *flowAt, bool, bool) {
	top := g.effTop(&a)
	heads := g.headsAt(f, top)
	room -= bandsH(heads)
	feet := g.feetBefore(f, top, top+room)
	for _, rg := range feet {
		room -= rg.r.Height()
	}
	fc, next, ok, avoided := g.cutIn(f, a, room, false)
	fc.heads, fc.feet = heads, footBands(feet, fc.top, fc.end)
	return fc, next, ok, avoided
}

// cutIn is cut without the repeated bands. open reports something on the
// page before the part (a break right at its top is a break after that).
func (g *pageGeom) cutIn(f *pageFlow, a flowAt, room float32, open bool) (*flowCut, *flowAt, bool, bool) {
	if a.row != nil {
		return g.cutRests(f, a, room)
	}
	top := a.y
	limit := top + room
	if f != g.doc && top <= f.y0+printEps && f.y0 >= limit-printEps && limit > top+printEps {
		// An item that starts at or after the page's end: nothing of it is
		// on the page, and the next one shows it where it is from the
		// page's end, as Chromium keeps the offset of an item in its row.
		return &flowCut{f: f, top: top, end: limit}, &flowAt{y: limit}, true, false
	}
	// The gaps this page can end at: after something on it, up to its end,
	// and up to the first forced break (not one with nothing after it).
	gaps := f.gaps
	i0, _ := slices.BinarySearchFunc(gaps, top, func(gp gap, y float32) int {
		if gp.g0 > y+printEps || open && gp.g0 >= y-printEps {
			return 1
		}
		return -1
	})
	n, forced := i0, false
	for ; n < len(gaps) && gaps[n].g0 <= limit+printEps; n++ {
		if gaps[n].forced && gaps[n].g1 < f.y1-printEps {
			n, forced = n+1, true
			break
		}
	}
	if r := f.forcedRow(top, limit); r != nil && (!forced || r.y0 < gaps[n-1].g0-printEps) {
		// A forced break inside an item of a row ends the item there, as
		// Chromium breaks it: the row breaks at the page's end, each other
		// item where it may, unless a forced break of f comes first.
		b := g.cutRow(f, r, top, limit)
		return &flowCut{f: f, top: top, end: b.end, brk: b.brk}, b.next, true, false
	}
	if !forced && f.y1-a.less <= limit+printEps {
		return &flowCut{f: f, top: top, end: f.y1, less: a.less}, nil, true, false
	}
	var row *pageRow
	if !forced {
		row = f.rowAcross(top, limit)
	}
	b := g.pick(f, gaps[i0:n], forced, top, limit, row)
	return &flowCut{f: f, top: top, end: b.end, brk: b.brk}, b.next, b.ok, b.avoided
}

// cutRests is cut for a flow that goes on inside its row: the page starts
// with the rests of the row's items, each from where it goes on. When they
// all end on the page, what follows the row comes after the tallest, as
// one more part of the flow; else the row goes on past the page.
func (g *pageGeom) cutRests(f *pageFlow, a flowAt, room float32) (*flowCut, *flowAt, bool, bool) {
	row := a.row
	rc := &rowCut{row: row, items: make([]*flowCut, len(row.items))}
	nexts := make([]*flowAt, len(row.items))
	ok, avoided, more := true, false, false
	band := float32(0)
	for k, it := range row.items {
		ia := a.items[k]
		if ia == nil {
			continue
		}
		sub, next, iok, iav := g.cut(it, *ia, room)
		rc.items[k], nexts[k] = sub, next
		ok, avoided, more = ok && iok, avoided || iav, more || next != nil
		band = max(band, sub.headH()+sub.end-sub.top-sub.less)
	}
	if more {
		g.stretchRow(rc, nexts)
		for k, next := range nexts {
			if next != nil {
				g.shorten(row, k, next, a.items[k].used+room)
			}
		}
	} else {
		was := g.below
		g.below = was || band > printEps
		pc, next, pok, pav := g.cutIn(f, flowAt{y: row.y1}, room-band, true)
		g.below = was
		pc.top, pc.band, pc.cont = row.y1-band, band, rc
		return pc, next, pok, pav
	}
	top := row.y1 - g.restH(&a)
	fc := &flowCut{f: f, top: top, end: top + room, band: room, cont: rc, brk: rc}
	return fc, &flowAt{row: row, items: nexts}, ok, avoided || f.avoidsAt(row.y0, row.y1)
}

// rowAcross returns the row of f that goes on past limit, the end of a
// page whose part of f starts at top, or nil.
func (f *pageFlow) rowAcross(top, limit float32) *pageRow {
	i, _ := slices.BinarySearchFunc(f.rows, limit, func(r *pageRow, y float32) int {
		if r.y1 > y+printEps {
			return 1
		}
		return -1
	})
	if i < len(f.rows) && f.rows[i].y0 < limit-printEps && f.rows[i].y1 > top+printEps {
		return f.rows[i]
	}
	return nil
}

// forcedRow returns the first row of f from top with a forced break
// inside an item by limit, or nil.
func (f *pageFlow) forcedRow(top, limit float32) *pageRow {
	i, _ := slices.BinarySearchFunc(f.rows, top-printEps, func(r *pageRow, y float32) int { return cmp.Compare(r.y0, y) })
	for ; i < len(f.rows) && f.rows[i].y0 < limit-printEps; i++ {
		if r := f.rows[i]; r.forced <= limit+printEps && r.forced > top+printEps {
			return r
		}
	}
	return nil
}

// moved reports whether b, where a flow goes on after a page, is past a,
// where it went on before it: further down, in a row after it, or, in the
// same row, with an item further on or ended. (Entering a row, its items
// go on from where they broke, past its top.)
func moved(a, b *flowAt) bool {
	switch {
	case a.row == nil && b.row == nil:
		return b.y > a.y+printEps
	case b.row == nil:
		return b.y >= a.row.y1-printEps
	case a.row == nil:
		return b.row.y0 >= a.y-printEps
	case a.row != b.row:
		return b.row.y0 >= a.row.y1-printEps
	}
	for k, ia := range a.items {
		if ib := b.items[k]; ia != nil && (ib == nil || moved(ia, ib)) {
			return true
		}
	}
	return false
}

// avoidsAt reports whether a box of f with break-inside: avoid goes on
// across [y0, y1].
func (f *pageFlow) avoidsAt(y0, y1 float32) bool {
	return slices.ContainsFunc(f.inside, func(s ySpan) bool { return s.y0 < y0-printEps && s.y1 > y1+printEps })
}

// pick returns where the page whose part of f starts at top and whose end
// is at limit ends f, among gaps (those that fit the page, in order; with
// forced, the last one is a forced break) and, when row is not nil, inside
// row, the row of f across limit (cutRow): the forced gap, else the last
// place nothing avoids, else the last avoided one, among the gaps with a
// place to end and the row when each of its items breaks where it may
// (the row is the last place). When there is none, the last gap ends after
// its last box (looseEnd: a box's bottom padding goes on to the next page,
// which is better than a hard cut through a line), else the row breaks
// each item as well as it can (one at the top of a page can be pushed no
// further), else what crosses limit goes whole to the next page (pushed), as
// Chromium breaks before the first line or image that does not fit after
// the top padding of a box, else a hard cut at limit.
// perf: tries gaps from the last; each try is linear in the boxes of f.
func (g *pageGeom) pick(f *pageFlow, gaps []gap, forced bool, top, limit float32, row *pageRow) flowBreak {
	plain := func(i int, y float32, ok bool) flowBreak {
		return flowBreak{end: y, next: &flowAt{y: g.resume(f, y, gaps[i].g1)}, ok: ok, avoided: gaps[i].avoid}
	}
	if forced {
		last := len(gaps) - 1
		if y, ok := g.endIn(f, gaps[last], limit); ok {
			return plain(last, y, true)
		}
		return plain(last, g.looseEnd(f, gaps[last], limit), true)
	}
	var inside flowBreak
	if row != nil {
		inside = g.cutRow(f, row, top, limit)
	}
	for _, avoid := range [2]bool{false, true} {
		if inside.ok && inside.avoided == avoid {
			return inside
		}
		for i := len(gaps) - 1; i >= 0; i-- {
			if gaps[i].avoid != avoid {
				continue
			}
			if y, ok := g.endIn(f, gaps[i], limit); ok {
				return plain(i, y, true)
			}
		}
	}
	for _, avoid := range [2]bool{false, true} {
		for i := len(gaps) - 1; i >= 0; i-- {
			if gaps[i].avoid == avoid {
				return plain(i, g.looseEnd(f, gaps[i], limit), false)
			}
		}
	}
	if row != nil {
		return inside
	}
	if y, ok := g.pushed(f, top, limit); ok {
		return flowBreak{end: y, next: &flowAt{y: y}}
	}
	return flowBreak{end: limit, next: &flowAt{y: limit}}
}

// pushed returns where the atoms of f across limit start, when a page
// whose part of f goes from top to limit, without a gap to end at, leaves
// them whole for the next page: they are not at the page's top already, and
// they fit a page (one taller is cut where it must).
func (g *pageGeom) pushed(f *pageFlow, top, limit float32) (float32, bool) {
	i := slices.IndexFunc(f.atoms, func(a ySpan) bool { return a.y1 > top+printEps })
	if i < 0 {
		return 0, false
	}
	y, end := f.atoms[i].y0, f.atoms[i].y1
	for _, a := range f.atoms[i+1:] {
		if a.y0 >= end-printEps {
			break
		}
		end = max(end, a.y1)
	}
	return y, y < limit-printEps && end-y <= g.ph+printEps && (y > top+printEps || g.below && y > top-printEps)
}

// cutRow returns the break of f inside row, which goes on past limit, the
// end of a page whose part of f starts at top: each item breaks on its
// own, from the row's top (or the page's), as Chromium breaks the items of
// a flex line or a grid row (parallel flows), and the page's part of f
// ends at limit (the row's fragment fills the page). An item that starts
// after the row's line and cannot break where it may, or only where it
// avoids, goes whole to the next page. The break is ok when every other
// item ends on the page or breaks where it may (one that cannot, a
// monolithic item taller than what is left, moves the row to the next page
// when a gap fits: pick), and avoided when an item's is, or when a box of f
// with break-inside: avoid goes on across the row.
func (g *pageGeom) cutRow(f *pageFlow, row *pageRow, top, limit float32) flowBreak {
	y0, line := max(row.y0, top), max(row.line, top)
	rc := &rowCut{row: row, items: make([]*flowCut, len(row.items))}
	nexts := make([]*flowAt, len(row.items))
	b := flowBreak{end: limit, brk: rc, ok: true}
	more := false
	defer func(was bool) { g.below = was }(g.below)
	g.below = g.below || row.y0 > top+printEps
	for k, it := range row.items {
		sub, next, ok, av := g.cut(it, flowAt{y: y0}, limit-y0)
		if (!ok || av) && it.y0 > line+printEps && it.y0 < limit-printEps {
			// An item that starts inside the page, after the row's line
			// (its margin, or its alignment, between), and cannot break
			// where it may on it goes whole to the next page (its top
			// there), as Chromium breaks before it: its part shows nothing
			// of it.
			sub, next, ok, av = &flowCut{f: it, top: y0, end: it.y0}, &flowAt{y: it.y0}, true, false
		}
		b.ok, b.avoided = b.ok && ok, b.avoided || av
		rc.items[k], nexts[k] = sub, next
		more = more || next != nil
	}
	if more {
		g.stretchRow(rc, nexts)
		for k, next := range nexts {
			if next != nil {
				g.shorten(row, k, next, limit-y0)
			}
		}
	}
	b.avoided = b.avoided || f.avoidsAt(limit, limit)
	if more {
		b.next = &flowAt{row: row, items: nexts}
	} else {
		b.next = &flowAt{y: row.y1}
	}
	return b
}

// stretchRow makes the items of rc that end on a page the row goes on past
// (a forced break in another item breaks it before its end) go on with it
// when they are stretched to the row's height, without content (placeRow).
func (g *pageGeom) stretchRow(rc *rowCut, nexts []*flowAt) {
	for k, sub := range rc.items {
		if sub == nil || nexts[k] != nil || sub.brk != nil || !g.stretched(rc.row, k) {
			continue
		}
		if c := g.boxes[rc.row.items[k].item].c1; sub.end > c-printEps && c >= sub.top {
			sub.end, nexts[k] = c, &flowAt{y: c}
		}
	}
}

// shorten finds how tall the rest of item k of row is, which goes on at next
// when its fragments up to there are used high: for an item stretched to the
// row's height, what is left of that height, each fragment filling its page,
// or its content with its bottom padding and border when that is taller, as in
// Chromium; not the empty space that the content before a break left, too.
func (g *pageGeom) shorten(row *pageRow, k int, next *flowAt, used float32) {
	if !g.stretched(row, k) {
		return
	}
	it := row.items[k]
	b, y := &g.boxes[it.item], g.effTop(next)
	next.used = used
	next.less = max(it.y1-y-max(it.y1-it.y0-used, max(b.kidEnd-y, 0)+b.y1-b.c1), 0)
}

// rowGroups finds the tables' header and footer row groups that pagination
// repeats (see "Repeated headers and footers" at the top of print.go) among
// those pageWalk collected, with the bodies of their tables and their
// bands, and adds their break values: no break inside one, nor after a
// header or before a footer.
func (t *Tree) rowGroups(g *pageGeom, doc *scroller, ph float32) {
	// A table's first header group and first footer group are its header
	// and footer; a later one is a group of rows of its body (CSS 2.1
	// section 17.2, as Chromium lays tables out).
	var first map[*Box][2]*rowGroup
	for _, rg := range g.groups {
		if rg.table == nil {
			continue
		}
		if first == nil {
			first = map[*Box][2]*rowGroup{}
		}
		f, i := first[rg.table], 0
		if rg.foot {
			i = 1
		}
		if f[i] != nil {
			rg.body = true
			continue
		}
		f[i] = rg
		first[rg.table] = f
	}
	for _, rg := range g.groups {
		r, tb := rg.r, rg.table
		if tb == nil || rg.body || r.Height() <= printEps || r.Height() > ph/4+printEps {
			continue
		}
		// The body: the table's boxes after a header, or before a
		// footer, that are in no group of its own.
		var seen bool
		body0, body1 := float32(math.Inf(1)), float32(math.Inf(-1))
		for _, k := range tb.kids {
			if !t.inDocFlow(k, doc) {
				continue
			}
			own := g.byEl[rowGroupOf(k)]
			if own == rg {
				seen = true
				continue
			}
			if own != nil && !own.body || seen == rg.foot {
				continue
			}
			body0, body1 = min(body0, k.u.Y0), max(body1, k.u.Y1)
		}
		if body1 <= body0 {
			continue // an empty table
		}
		rg.repeat = true
		rg.bodyAt = body1
		if rg.foot {
			rg.bodyAt = body0
		}
		rg.band = t.bandOf(rg, doc)
		f := rg.flow
		f.inside = append(f.inside, ySpan{r.Y0, r.Y1})
		if rg.foot {
			f.marks = append(f.marks, breakMark{y: r.Y0, b: style.BreakAvoid})
		} else {
			f.marks = append(f.marks, breakMark{y: r.Y1, b: style.BreakAvoid, after: true})
		}
	}
}

// bandOf returns the band of rows of rg drawn again on other pages: as
// wide as its table, or as the outermost ancestor of the table that has
// nothing else beside the rows (the whole page when none has).
func (t *Tree) bandOf(rg *rowGroup, doc *scroller) pageBand {
	b := pageBand{y0: rg.r.Y0, y1: rg.r.Y1, x0: rg.table.u.X0, x1: rg.table.u.X1, table: rg.at}
	for a := rg.table; a != t.rootBox; {
		p := a.parent
		if p == nil {
			return b
		}
		for _, k := range p.kids {
			if k == a || !t.inDocFlow(k, doc) {
				continue
			}
			if k.u.Y0 < b.y1-printEps && k.u.Y1 > b.y0+printEps {
				return b // something beside the rows
			}
		}
		if p == t.rootBox {
			b.full = true
			return b
		}
		a, b.x0, b.x1 = p, p.u.X0, p.u.X1
	}
	return b
}

// headsAt returns the bands of the headers a part of flow f that starts at
// top repeats: those of its tables whose body goes on past top after their
// header, outermost first.
func (g *pageGeom) headsAt(f *pageFlow, top float32) []pageBand {
	var out []pageBand
	for _, rg := range g.groups {
		if rg.repeat && rg.flow == f && !rg.foot && rg.r.Y1 <= top+printEps && top < rg.bodyAt-printEps {
			out = append(out, rg.band)
		}
	}
	slices.SortFunc(out, func(a, b pageBand) int { return cmp.Compare(a.y0, b.y0) })
	return out
}

// feetBefore returns the footers a part of flow f from top that could end
// at limit keeps room for: those of its tables whose body starts before
// limit and that do not end by it (their footer is not on the page).
func (g *pageGeom) feetBefore(f *pageFlow, top, limit float32) []*rowGroup {
	var out []*rowGroup
	for _, rg := range g.groups {
		if rg.repeat && rg.flow == f && rg.foot && rg.bodyAt < limit-printEps && rg.r.Y0 > top+printEps && rg.r.Y1 > limit+printEps {
			out = append(out, rg)
		}
	}
	return out
}

// footBands returns the bands of the footers in feet a page [top, end)
// repeats: those of the tables whose body it ends inside of, innermost
// first.
func footBands(feet []*rowGroup, top, end float32) []pageBand {
	var out []pageBand
	for _, rg := range feet {
		if rg.bodyAt < end-printEps && end < rg.r.Y0-printEps && end > top {
			out = append(out, rg.band)
		}
	}
	slices.SortFunc(out, func(a, b pageBand) int { return cmp.Compare(a.y0, b.y0) })
	return out
}

// rowGroupOf returns the header or footer row group (TableGroup) box bx is
// a row of: the outermost display: contents element with a TableGroup that
// it is lifted out of (a group inside another one is rows of it, as CSS's
// table fixup makes it), or bx's own element when it has one and none
// encloses it; nil for none.
func rowGroupOf(bx *Box) *Element {
	if bx.el == nil {
		return nil
	}
	var g *Element
	if bx.cs != nil && bx.cs.TableGroup != style.TableGroupNone {
		g = bx.el
	}
	for e := bx.el.parent; e != nil; e = e.parent {
		if e.kind != elemPrimitive {
			continue
		}
		cs := e.box.cs
		if cs == nil || cs.Display != style.DisplayContents {
			break
		}
		if cs.TableGroup != style.TableGroupNone {
			g = e
		}
	}
	return g
}

// inDocFlow reports whether bx is a box of the document (the root, or in its
// scroll space doc): not one that is not displayed, nor a floating element.
func (t *Tree) inDocFlow(bx *Box, doc *scroller) bool {
	return bx.ls.Display != layout.DisplayNone && bx.pcs != nil && (bx == t.rootBox || bx.space == doc && bx.flt == nil)
}

// pageWalk collects the geometry of bx and its subtree for pagination:
// the boxes of the document (in its scroll space doc; fixed boxes, the
// content of scroll containers and floating elements are not), their
// edges and break values, the atoms, and the rows whose items are flows
// of their own. bx is in flow f; up is the flow it is an item of when it
// is the first box of f, an item (nil otherwise), and parent the index of
// its parent in g.boxes. It returns the index of bx in g.boxes, -1 when bx
// is not in the document.
func (t *Tree) pageWalk(g *pageGeom, bx *Box, doc *scroller, f, up *pageFlow, parent int) int {
	if !t.inDocFlow(bx, doc) {
		return -1
	}
	root := bx == t.rootBox
	cs, r := bx.cs, bx.u
	g.filtered = g.filtered || !bx.pcs.Filter.IsEmpty()
	g.inked = g.inked || len(bx.pcs.BoxShadows) > 0 || hasOutline(bx.pcs)
	l := bx.ld.Layout()
	c := contentRect(r, l)
	at := len(g.boxes)
	g.boxes = append(g.boxes, pageBox{bx: bx, y0: r.Y0, y1: r.Y1, root: root, c1: c.Y1, mb: l.Margin.Bottom, last: c.Y0, kidEnd: c.Y0,
		parent: int32(parent), ref: -1, flow: f})
	f.own = append(f.own, int32(at))
	if up != nil {
		f.item = at
	}
	defer func() { g.boxes[at].next = len(g.boxes) }()
	if !root {
		// An item's edges and break values are in the flow it is an item
		// of; what is inside it, in its own.
		edges := f
		if up != nil {
			edges = up
		}
		if ge := rowGroupOf(bx); ge != nil {
			g.addGroup(ge, bx, edges, parent)
		}
		if up == nil || !f.abs { // (an absolute box has none in the flow around it)
			edges.bottoms = append(edges.bottoms, r.Y1)
			if cs.BreakBefore != style.BreakAuto {
				edges.marks = append(edges.marks, breakMark{y: r.Y0, b: cs.BreakBefore})
			}
			if cs.BreakAfter != style.BreakAuto {
				edges.marks = append(edges.marks, breakMark{y: r.Y1, b: cs.BreakAfter, after: true})
			}
		}
		if cs.BreakInside == style.BreakAvoid && r.Y1 > r.Y0 {
			f.inside = append(f.inside, ySpan{r.Y0, r.Y1})
		}
		if bx.mode == modeImage || bx.mode == modeField || bx.scr != nil && bx.scr.chunked ||
			!bx.pcs.Transform.IsIdentity() || bx.mode == modeContainer && len(bx.kids) == 0 && !(up != nil && f.abs) {
			// Replaced content, a scroll container that prints what it
			// shows, a transformed box, an empty box (a rule, a bar, a
			// swatch): monolithic.
			f.atom(r.Y0, r.Y1)
			g.boxes[at].atom = true
			return at
		}
	}
	if bx.mode == modeParagraph {
		para := bx.para
		if para == nil || para.lay == nil || para.empty {
			return at
		}
		para.prepare(t, max(c.Width(), 0))
		// Its lines are its children (its atomic inlines are on them).
		n := para.lay.NumLines()
		lines := make([]ySpan, 0, n)
		for i := range n {
			ln := para.lay.Line(i)
			y0 := c.Y0 + ln.Top
			f.atom(y0, y0+ln.Height)
			lines = append(lines, ySpan{y0, y0 + ln.Height})
			if i > 0 && (i < printOrphans || n-i < printWidows) {
				f.marks = append(f.marks, breakMark{y: y0, b: style.BreakAvoid, line: true})
			}
		}
		b := &g.boxes[at]
		b.kids = lines
		for _, ln := range lines {
			b.last, b.kidEnd = max(b.last, ln.y1), max(b.kidEnd, ln.y1)
		}
		return at
	}
	var rows []*pageRow
	if !f.abs { // (such a flow has no parallel ones)
		rows = t.pageRows(bx, doc)
	}
	var kids []ySpan
	last, kidEnd := c.Y0, c.Y0
	for ki, k := range bx.kids {
		kf, kup := f, (*pageFlow)(nil)
		var row *pageRow
		if rows != nil {
			row = rows[ki]
		}
		ref := -1
		if row != nil {
			kf, kup = g.newFlow(k.u.Y0, k.u.Y1), f
		} else if k.ls.Position == layout.PositionAbsolute {
			ref = g.absRef(k, at)
			kf, kup = g.newFlow(k.u.Y0, k.u.Y1), g.boxes[ref].flow
			kf.abs = true
		}
		if i := t.pageWalk(g, k, doc, kf, kup, at); i >= 0 {
			kb := &g.boxes[i]
			kb.ref = int32(ref)
			if row == nil && kf != f {
				continue // not in the item this box is in
			}
			kids = append(kids, ySpan{kb.y0, kb.y1})
			last, kidEnd = max(last, kb.y1), max(kidEnd, kb.y1+kb.mb)
			if row != nil {
				if len(row.items) == 0 {
					row.box = at
					f.rows = append(f.rows, row)
					f.atom(row.y0, row.y1)
				}
				row.items = append(row.items, kf)
				row.x0, row.x1 = append(row.x0, k.u.X0), append(row.x1, k.u.X1)
			}
		}
	}
	b := &g.boxes[at]
	b.kids, b.last, b.kidEnd = kids, last, kidEnd
	return at
}

// absRef returns the index of the box that the absolutely positioned box k,
// a child of box at, is placed in: its containing block when it has a top
// or a bottom inset (0 for the root), else at (its static position).
func (g *pageGeom) absRef(k *Box, at int) int {
	for _, d := range [2]layout.Dim{k.ls.Inset.Top, k.ls.Inset.Bottom} {
		if d.IsAuto() {
			continue
		}
		cb := containingBlock(k)
		for i := at; i > 0; i = int(g.boxes[i].parent) {
			if g.boxes[i].bx == cb {
				return i
			}
		}
		return 0
	}
	return at
}

// pageRows returns, for each child of bx, the row it is an item of (nil
// for none), or nil when bx has no rows: only a flex container laid out in
// rows and a grid have them. Its children in flow are grouped where their
// vertical extents overlap, and a group of two or more side by side (no
// two overlap horizontally) is a row: a flex line, or a grid row (items
// that span rows join them; a group with items stacked in a column, as a
// grid item spanning rows beside two others, is not a row, and breaks at
// the one place of its flow).
func (t *Tree) pageRows(bx *Box, doc *scroller) []*pageRow {
	switch d := bx.ls.FlexDirection; {
	case bx.ls.Display == layout.DisplayGrid:
	case bx.ls.Display == layout.DisplayFlex && (d == layout.Row || d == layout.RowReverse):
	default:
		return nil
	}
	if len(bx.kids) < 2 {
		return nil
	}
	var in []int
	for i, k := range bx.kids {
		if !t.inDocFlow(k, doc) || k.ls.Position == layout.PositionAbsolute || !(k.u.Y1-k.u.Y0 > printEps) {
			continue
		}
		in = append(in, i)
	}
	if len(in) < 2 {
		return nil
	}
	slices.SortStableFunc(in, func(a, b int) int { return cmp.Compare(bx.kids[a].u.Y0, bx.kids[b].u.Y0) })
	var out []*pageRow
	group := func(g []int) {
		if len(g) < 2 {
			return
		}
		byX := slices.Clone(g)
		slices.SortStableFunc(byX, func(a, b int) int { return cmp.Compare(bx.kids[a].u.X0, bx.kids[b].u.X0) })
		right := float32(math.Inf(-1))
		for _, i := range byX {
			if u := bx.kids[i].u; u.X0 < right-printEps {
				return // stacked in a column
			} else {
				right = max(right, u.X1)
			}
		}
		row := &pageRow{y0: float32(math.Inf(1)), y1: float32(math.Inf(-1)), line: float32(math.Inf(1))}
		for _, i := range g {
			k := bx.kids[i]
			row.y0, row.y1 = min(row.y0, k.u.Y0), max(row.y1, k.u.Y1)
			row.line = min(row.line, k.u.Y0-k.ld.Layout().Margin.Top)
		}
		if bx.ls.Display == layout.DisplayFlex && bx.ls.FlexWrap == layout.NoWrap {
			row.line = min(row.line, contentRect(bx.u, bx.ld.Layout()).Y0)
		}
		if out == nil {
			out = make([]*pageRow, len(bx.kids))
		}
		for _, i := range g {
			out[i] = row
		}
	}
	start, y1 := 0, bx.kids[in[0]].u.Y1
	for n := 1; n < len(in); n++ {
		u := bx.kids[in[n]].u
		if u.Y0 >= y1-printEps {
			group(in[start:n])
			start = n
		}
		y1 = max(y1, u.Y1)
	}
	group(in[start:])
	return out
}

// addGroup adds bx, a box of the row group of element ge, to the group;
// f is the flow its table is in, at the table's index in g.boxes.
func (g *pageGeom) addGroup(ge *Element, bx *Box, f *pageFlow, at int) {
	rg := g.byEl[ge]
	if rg == nil {
		if g.byEl == nil {
			g.byEl = map[*Element]*rowGroup{}
		}
		rg = &rowGroup{foot: ge.box.cs.TableGroup == style.TableFooterGroup, r: bx.u, table: bx.parent, at: at, flow: f}
		g.byEl[ge] = rg
		g.groups = append(g.groups, rg)
		return
	}
	rg.r = rg.r.Union(bx.u)
	if rg.table != bx.parent {
		rg.table = nil // rows in different boxes: not a table's group
	}
}

// prepare sorts what pageWalk collected of f and finds its gaps.
func (f *pageFlow) prepare() {
	slices.Sort(f.bottoms)
	slices.SortFunc(f.atoms, func(a, b ySpan) int { return cmp.Compare(a.y0, b.y0) })
	slices.SortStableFunc(f.rows, func(a, b *pageRow) int { return cmp.Compare(a.y0, b.y0) })
	for _, r := range f.rows {
		r.byX = make([]int, len(r.items))
		for i := range r.byX {
			r.byX[i] = i
		}
		slices.SortStableFunc(r.byX, func(a, b int) int { return cmp.Compare(r.x0[a], r.x0[b]) })
		r.forced = float32(math.Inf(1))
		for _, it := range r.items {
			// Its flow is prepared: pageCuts prepares the flows from the
			// last, and an item's comes after the flow of its row.
			for _, gp := range it.gaps {
				if gp.forced && gp.g1 < it.y1-printEps {
					r.forced = min(r.forced, gp.g0)
					break
				}
			}
			for _, ir := range it.rows {
				r.forced = min(r.forced, ir.forced)
			}
		}
	}
	f.gaps = f.findGaps()
}

// propagate gives the flow an item of a row is in the break values at the
// start and the end of the item's own flow f (prepared): a break-before
// before the first place f may break (its first child's) is the item's,
// so the row's, and a break-after past the last one (its last child's,
// through the boxes and paddings around it) too, as CSS propagates them
// to the container (CSS Fragmentation 3, section 3.1) and Chromium breaks
// the row there. Rows inside the item recurse: an item's own values are
// in the flow it is an item of.
func (g *pageGeom) propagate(f *pageFlow) {
	item := &g.boxes[f.item]
	up := g.boxes[item.parent].flow
	for _, m := range f.marks {
		if m.line {
			continue
		}
		i := gapAt(f.gaps, m)
		switch {
		case !m.after && i < 0:
			up.marks = append(up.marks, breakMark{y: item.y0, b: m.b})
		case m.after && (i < 0 || f.gaps[i].g1 >= f.y1-printEps):
			up.marks = append(up.marks, breakMark{y: item.y1, b: m.b, after: true})
		}
	}
}

// spans reports whether box b goes on across y.
func (b *pageBox) spans(y float32) bool { return b.y0 < y-printEps && b.y1 > y+printEps }

// trailing reports whether y is in the empty space at the end of a box of
// f (every child of it ends before y), and where the first such space
// ends: the end of the box's content box (a page that ends in it can end
// as late as there), and of its border box.
// perf: linear in the boxes of f, once or twice per page.
func (g *pageGeom) trailing(f *pageFlow, y float32) (content, border float32, ok bool) {
	content, border = float32(math.Inf(1)), float32(math.Inf(1))
	for _, i := range f.own {
		b := &g.boxes[i]
		if b.root || !b.spans(y) {
			continue
		}
		if !slices.ContainsFunc(b.kids, func(k ySpan) bool { return k.y1 > y+printEps }) {
			content, border, ok = min(content, b.c1), min(border, b.y1), true
		}
	}
	return content, border, ok
}

// canEnd reports whether a page whose end is at limit may end flow f at
// y: no box goes on past y with only its bottom padding and border left,
// or its last child's bottom margin (they stay with its content). y may be
// after the last child of a box that goes on past it only when the box
// goes on past the page's end and y is in the empty space of its content
// box after the child (a height of its own): the box is cut there, its
// padding and border go on whole.
// perf: linear in the boxes of f; called for the few places a page may end.
func (g *pageGeom) canEnd(f *pageFlow, y, limit float32) bool {
	for _, i := range f.own {
		b := &g.boxes[i]
		if b.root || b.atom || !b.spans(y) || y < b.last-printEps {
			continue
		}
		if !(b.y1 > limit+printEps && b.c1 > b.kidEnd+printEps && y <= b.c1+printEps) {
			return false
		}
	}
	return true
}

// endIn returns the last place in gap gp of f, up to limit (the page's
// end), where the page can end (canEnd): after the last box that ends
// there, or at the page's end in the empty space after the content of a
// box that goes on past it, up to its content box's end; false when there
// is none.
func (g *pageGeom) endIn(f *pageFlow, gp gap, limit float32) (float32, bool) {
	hi := min(gp.g1, limit)
	j, _ := slices.BinarySearch(f.bottoms, hi+printEps)
	for {
		y := gp.g0
		if j > 0 && f.bottoms[j-1] >= gp.g0 {
			y = min(f.bottoms[j-1], hi)
		}
		if g.canEnd(f, y, limit) {
			if c, _, ok := g.trailing(f, y); ok {
				if e := min(hi, c); e > y && g.canEnd(f, e, limit) {
					return e, true
				}
			}
			return y, true
		}
		if y <= gp.g0 {
			return 0, false
		}
		// The edge before: past the bottoms at y.
		for j > 0 && f.bottoms[j-1] >= y-printEps {
			j--
		}
	}
}

// looseEnd returns where a page ends flow f in gap gp when no gap that
// fits it has a place to end (endIn): after the last box that ends in the
// gap, or at the page's end in the empty space at the end of a box that
// goes on past it, its bottom padding and border included.
func (g *pageGeom) looseEnd(f *pageFlow, gp gap, limit float32) float32 {
	hi := min(gp.g1, limit)
	end := lastEdge(f.bottoms, gp.g0, hi)
	if _, y, ok := g.trailing(f, end); ok {
		end = max(end, min(hi, y))
	}
	return end
}

// resume returns where the page after a break of flow f at y starts: at y
// when a box goes on past it with empty space (what is left of its
// height, or its bottom padding), else at the first box that starts after
// it (the margins between are dropped), at most g1, the end of the gap.
func (g *pageGeom) resume(f *pageFlow, y, g1 float32) float32 {
	if _, _, ok := g.trailing(f, y); ok {
		return y
	}
	next := g1
	for _, i := range f.own {
		b := &g.boxes[i]
		if !b.root && !b.spans(y) {
			continue
		}
		for _, k := range b.kids {
			if k.y0 >= y-printEps && k.y0 < next {
				next = max(k.y0, y)
			}
		}
	}
	return next
}

// place places the part fc of a flow on its page, at at (from the top of
// the content area) down to bottom, the parts of the rows in it with it,
// and finds the boxes its fill paints (none for the document's part of the
// last page, which shows what is below it).
func (g *pageGeom) place(fc *flowCut, at, bottom float32, last bool) {
	if fc == nil {
		return
	}
	at += fc.headH()
	fc.at, fc.bottom = at, bottom
	if rc := fc.cont; rc != nil {
		end := at + fc.band
		if rc == fc.brk {
			end = bottom
		}
		g.placeRow(rc, at, end, rc != fc.brk)
	}
	if rc := fc.brk; rc != nil && rc != fc.cont {
		g.placeRow(rc, at+max(rc.row.y0, fc.top)-fc.top, bottom, false)
	}
	end := at + fc.end - fc.top
	fc.room = bottom - end
	if !last {
		fc.frags = g.fragments(fc, fc.end, fc.room)
	}
}

// placeRow places the parts of the items of rc from top down to bottom.
// ends reports that the row ends on the page, its band at bottom: an item
// stretched to the row's height that ends there fills the band, as
// Chromium stretches the item's fragment to the row's (CSS Fragmentation
// 3, section 5.3): its bottom padding and border move to the band's end.
func (g *pageGeom) placeRow(rc *rowCut, top, bottom float32, ends bool) {
	for k, sub := range rc.items {
		if sub == nil {
			continue
		}
		g.place(sub, top, bottom, false)
		it := rc.row.items[k]
		b := &g.boxes[it.item]
		if !g.stretched(rc.row, k) || sub.brk != nil || ends && sub.end < it.y1-printEps || !ends && !(sub.end > b.c1-printEps && it.y1 <= b.c1+rc.row.y1-rc.row.y0) {
			continue
		}
		ext := bottom - (sub.at + it.y1 - sub.top)
		if !ends {
			ext += it.y1 - it.y0 // its bottom edge is on the next page
		}
		end := b.c1
		if sub.less > 0 {
			end = min(end, b.kidEnd)
		}
		if ext > printEps || sub.less > 0 {
			sub.end = max(min(end, it.y1), sub.top)
			sub.room = bottom - (sub.at + sub.end - sub.top)
			sub.frags = []pageFrag{{bx: b.bx, grow: sub.room, move: ext, clip: printFar}}
			for j := it.item + 1; j < b.next; j = g.boxes[j].next {
				sub.frags = g.inkFrags(sub.frags, j, sub.end)
			}
			sub.frags[0].next = len(sub.frags)
		}
	}
}

// stretched reports whether item k of row is stretched to the row's height
// (align-self stretch, or normal, with an auto height).
func (g *pageGeom) stretched(row *pageRow, k int) bool {
	it, c := g.boxes[row.items[k].item].bx, g.boxes[row.box].bx
	a := it.ls.AlignSelf &^ layout.AlignSafe
	if a == layout.AlignNormal {
		a = c.ls.AlignItems &^ layout.AlignSafe
	}
	return (a == layout.AlignNormal || a == layout.AlignStretch) && it.ls.Height.IsAuto() &&
		it.u.Y0 <= row.y0+printEps && it.u.Y1 >= row.y1-printEps
}

// fragments returns the boxes of flow f that a fill below its part of a
// page, ending at y with room below it, paints again, in tree order (see
// "Painting" at the top of print.go): the boxes split at y whose fragments
// reach below y (a box whose content goes on past y, a child or a line of
// it ending after y, fills the room, and so may its children split at y;
// one whose content ends by y fills it as far as its content box goes),
// and the boxes that end on the page whose ink reaches below y (inkFrags).
// Monolithic boxes, cut only by a hard cut, are not split.
// perf: linear in the children of the boxes split at y, once per page.
func (g *pageGeom) fragments(fc *flowCut, y, room float32) []pageFrag {
	if !(room > printEps) || len(g.boxes) == 0 {
		return nil
	}
	f := fc.f
	var out []pageFrag
	var visit func(j int)
	kids := func(i int) {
		for j := i + 1; j < g.boxes[i].next; j = g.boxes[j].next {
			visit(j)
		}
	}
	split := func(b *pageBox) (pageFrag, bool) {
		fr := pageFrag{bx: b.bx, grow: room, move: room, clip: printFar}
		if b.flow != f || b.atom || b.apart || !b.spans(y) {
			return fr, false // an item of a row of f is a flow of its own
		}
		if !slices.ContainsFunc(b.kids, func(k ySpan) bool { return k.y1 > y+printEps }) {
			fr.grow = min(room, b.c1-y)
			fr.clip = y + fr.grow
		}
		return fr, fr.grow > printEps // else its content box ends at y: its padding goes on
	}
	// behind adds the absolute boxes that are painted behind box j, and those in
	// it that are behind the boxes in it.
	var behind func(j int)
	behindKids := func(i int) {
		for j := i + 1; len(g.abs) > 0 && j < g.boxes[i].next; j = g.boxes[j].next {
			behind(j)
		}
	}
	behind = func(j int) {
		b := &g.boxes[j]
		if _, ok := split(b); !ok || stacking(b.bx) {
			return
		}
		for _, d := range g.abs[b.bx] {
			if d.behind() && !d.abs.clipped {
				out = absFrags(out, d)
			}
		}
		behindKids(j)
	}
	visit = func(j int) {
		b := &g.boxes[j]
		if b.y1 <= y+printEps {
			out = g.inkFrags(out, j, y)
			return
		}
		if n := fc.next; n != nil && b.y0 >= y-printEps {
			out = g.nextFrags(out, j, n)
			return
		}
		fr, ok := split(b)
		if !ok {
			return
		}
		at := len(out)
		out = append(out, fr)
		for _, d := range g.abs[b.bx] {
			if d.behind() && (d.abs.clipped || stacking(b.bx)) {
				out = absFrags(out, d)
			}
		}
		if stacking(b.bx) {
			behindKids(j)
		}
		kids(j)
		for _, d := range g.abs[b.bx] {
			if !d.behind() {
				out = absFrags(out, d)
			}
		}
		out[at].next = len(out)
	}
	if f == g.doc {
		behindKids(0)
		kids(0)
	} else {
		behind(f.item)
		visit(f.item)
	}
	return out
}

// inkFrags appends to out box j, which ends by y, and its descendants
// whose ink (a shadow, an outline, what filters draw out of it; bx.ink is
// its subtree's, without the filters) reaches below y, when it does:
// Chromium paints the ink of a box that ends on a page below the page's
// part, down to the end of its content area.
func (g *pageGeom) inkFrags(out []pageFrag, j int, y float32) []pageFrag {
	b := &g.boxes[j]
	// The ink rect is at least a pixel larger than the box. A descendant
	// that goes on past y (positioned out of it) is on the next page.
	if b.apart || b.y1 > y+printEps || !(b.bx.ink.Y1+b.spill > y+1+printEps) {
		return out
	}
	at := len(out)
	out = append(out, pageFrag{bx: b.bx, clip: printFar, ink: true})
	if !b.atom {
		for k := j + 1; k < b.next; k = g.boxes[k].next {
			out = g.inkFrags(out, k, y)
		}
	}
	out[at].next = len(out)
	return out
}

// nextFrags appends to out the boxes in box j, which starts on or after part n
// of the next page, that draw out of it, over the end of the page before it:
// markers (fillList), as the part draws them.
func (g *pageGeom) nextFrags(out []pageFrag, j int, n *flowCut) []pageFrag {
	b := &g.boxes[j]
	if b.apart || b.flow != n.f || !(min(b.y0, b.bx.ink.Y0)-b.spill < n.top) {
		return out
	}
	if d := g.decor[b.bx]; d != nil && (d.spill || d.ink && !d.clipped) {
		out = append(out, pageFrag{next: len(out) + 1, over: d})
		if d.spill {
			return out // all that is in it
		}
	}
	if !b.atom {
		for k := j + 1; k < b.next; k = g.boxes[k].next {
			out = g.nextFrags(out, k, n)
		}
	}
	return out
}

// absFrags appends to out the boxes ds, placed on their own (printAbs) in
// the box whose fragment a fill paints, each with those in it.
func absFrags(out []pageFrag, ds ...*printDecor) []pageFrag {
	for _, d := range ds {
		at := len(out)
		out = absFrags(append(out, pageFrag{abs: d}), d.kids...)
		out[at].next = len(out)
	}
	return out
}

// chain returns the boxes of flow f from the outermost (below the root)
// to box j, the container of a row of f: the boxes a fill of an item of
// the row paints around it.
func (g *pageGeom) chain(f *pageFlow, j int) []int {
	var out []int
	for ; j > 0 && g.boxes[j].flow == f; j = int(g.boxes[j].parent) {
		out = append(out, j)
	}
	slices.Reverse(out)
	return out
}

// ---------------------------------------------------------------------
// Painting the parts of a page.

// pageEmit collects the slices of a page (pageParts): base is the shift of
// the document's chunks on the page (its scroll offset: a page y is a
// document y plus base), levels the rows the part being collected is an
// item of, outermost first.
type pageEmit struct {
	t                                 *Tree
	g                                 *pageGeom
	c                                 *pageCut
	base                              float32
	unders, parts, fill, seams, bands []printSlice
	levels                            []emitLevel
}

// emitLevel is a row a part is in: the flow of the row, the shift of its
// boxes (a page y is a document y plus dy) and how far those split at the
// page's end move down (fill).
type emitLevel struct {
	f        *pageFlow
	row      *pageRow
	item     int // of row
	dy, move float32
}

// pageParts returns the slices of the document page c shows (see
// "Painting" at the top of print.go): the parts of its flows, each the
// document's chunks clipped and shifted, the fills below them, each a list
// (fillList), what is painted again at the edges between them (under, seam),
// and the bands of the headers and footers they repeat, drawn over the fills:
// first with the fills, rest without them, never nil.
func (t *Tree) pageParts(c *pageCut) (first, rest []printSlice) {
	if c.flow == nil {
		return []printSlice{}, []printSlice{}
	}
	e := pageEmit{t: t, g: t.pr.geom, c: c, base: c.flow.at - c.top}
	t.pr.base = e.base
	for _, d := range e.g.decors {
		d.slices = nil
	}
	if !c.over {
		e.flow(c.flow, t.pr.x0, t.pr.x1, pageTop{y: -printFar})
	}
	e.over()
	rest = append(append([]printSlice{}, e.parts...), e.bands...)
	if first = rest; len(e.fill)+len(e.seams) > 0 {
		first = slices.Concat(e.unders, e.parts, e.fill, e.seams, e.bands)
	}
	return first, rest
}

// flow collects the slices of part fc in the strip [x0, x1]: the rests of
// the row it goes on in at its top, then the flow from where they end, to
// the row it breaks inside of, or to its end and the fill below it, and the
// bands it repeats above and below it.
func (e *pageEmit) flow(fc *flowCut, x0, x1 float32, from pageTop) {
	at, y := fc.at, fc.at
	dy := at - fc.top
	if fc.top > fc.f.y0+printEps {
		from = pageTop{y: at} // the pages before show what is above
		if p := fc.prev; p != nil {
			from.prev, from.dy = true, p.at-p.top-e.t.viewport.H
		}
	}
	if len(fc.heads) > 0 && len(e.levels) > 0 {
		// The boxes around the row, beside the headers.
		e.fills(nil, x0, x1, at-fc.headH(), at, 0, nil)
	}
	e.band(fc.heads, x0, x1, at-fc.headH(), dy)
	e.band(fc.feet, x0, x1, at+fc.end-fc.top, dy)
	if rc := fc.cont; rc != nil {
		end, move := at+fc.band, float32(0)
		if rc == fc.brk {
			end, move = fc.bottom, fc.fillMove(rc.row)
		}
		e.row(fc, rc, x0, x1, at, end, dy, move, from)
		if rc == fc.brk {
			return
		}
		y = end
	}
	end := at + fc.end - fc.top
	if rc := fc.brk; rc != nil {
		top := at + max(rc.row.y0, fc.top) - fc.top
		e.chunk(x0, x1, y, top, dy, e.source(fc.f, from, fc.bottom, fc.bottom, dy))
		e.row(fc, rc, x0, x1, top, fc.bottom, dy, fc.fillMove(rc.row), from)
		return
	}
	if fc == e.c.flow && e.c.last {
		// Nothing of the document is below its end but the ink of its
		// boxes (shadows, outlines), which the last page shows down to
		// the end of its content area, as Chromium prints it.
		e.chunk(x0, x1, y, max(end, e.t.viewport.H), dy, e.source(fc.f, from, printFar, printFar, dy))
		return
	}
	src := e.source(fc.f, from, end, fc.bottom, dy)
	if src != nil {
		if n := fc.next; n != nil {
			src.next, src.down = true, e.t.viewport.H+n.at-n.top-dy
		}
	}
	e.chunk(x0, x1, y, end, dy, src)
	if len(fc.frags) > 0 || len(e.levels) > 0 || len(e.g.over[e.c.page]) > 0 {
		e.fills(fc, x0, x1, end, fc.bottom, dy, src)
	}
}

// over adds the slice of the boxes placed on their own that go on after the
// box they are placed in, over the whole page: those that a box around it
// would clip in the document's list, though it has no fragment here (Chromium
// does not clip them), and all of them on a page of theirs alone.
func (e *pageEmit) over() {
	var frags []pageFrag
	for _, d := range e.g.over[e.c.page] {
		if e.c.over || d.abs.clipped && d.abs.on(e.c.page).past {
			frags = absFrags(frags, d)
		}
	}
	if len(frags) > 0 {
		clip := gfx.Rect{X0: e.t.pr.x0, X1: e.t.pr.x1, Y1: e.g.ph}
		e.fill = append(e.fill, printSlice{clip: clip, dy: -e.base, list: e.t.fillList(e.c.page, frags, nil, 0)})
	}
}

// fillMove returns how far down the bottom edges of the boxes around row,
// which the page breaks inside of, are in its fills: past the end of the
// page, also when a forced break in an item breaks a row that ends before it.
func (fc *flowCut) fillMove(row *pageRow) float32 {
	if row.y1 > fc.end+printEps {
		return fc.room
	}
	return fc.room + fc.end - max(row.y0, fc.top)
}

// pageTop is where a page starts to show a flow, y (far above when it
// shows its start), and, when the page before shows what is above (prev),
// its shift there, from this page's top.
type pageTop struct {
	y, dy float32
	prev  bool
}

// source returns what the page shows of the document, shifted by dy, down
// to y1, with a fill down to end, in flow f; nil when no filter, shadow or
// outline needs it.
func (e *pageEmit) source(f *pageFlow, from pageTop, y1, end, dy float32) *printSource {
	if !e.g.spills && !e.g.inks {
		return nil
	}
	return &printSource{flow: f, y0: from.y - dy, y1: y1 - dy, end: end - dy, prev: from.prev, up: from.dy - dy, around: e.around(dy)}
}

// snapX rounds x to a whole pixel of the paper.
func (pr *printState) snapX(x float32) float32 {
	s, o := float64(pr.place[0]), float64(pr.place[4])
	return float32((gfx.RoundDevice(float64(x)*s+o) - o) / s)
}

// row collects the slices of the items of rc, from top down to bottom: each
// in a strip of its own, from halfway to the item before it to halfway to
// the one after (the outermost to the strip's sides); an item not on the
// page is the fill of the boxes around it. The edges between strips are on
// whole pixels of the paper: two anti-aliased clips that meet inside a
// pixel would let the paper show through the boxes around the row, a seam
// that Chromium, which paints them once, does not have (seam).
func (e *pageEmit) row(fc *flowCut, rc *rowCut, x0, x1, top, bottom, dy, move float32, from pageTop) {
	e.levels = append(e.levels, emitLevel{f: fc.f, row: rc.row, dy: dy, move: move})
	r, sx0 := rc.row, x0
	for n, k := range r.byX {
		sx1 := x1
		e.levels[len(e.levels)-1].item = k
		if n < len(r.byX)-1 {
			sx1 = max(x0, min(x1, e.t.pr.snapX((r.x1[k]+r.x0[r.byX[n+1]])/2)))
		}
		if sub := rc.items[k]; sub != nil {
			e.flow(sub, sx0, sx1, from)
		} else {
			e.fills(nil, sx0, sx1, top, bottom, 0, e.source(nil, pageTop{y: top}, top, bottom, 0))
		}
		if n < len(r.byX)-1 {
			e.seam(r, k, r.byX[n+1], sx1, top, bottom)
		}
		sx0 = sx1
	}
	e.levels = e.levels[:len(e.levels)-1]
}

// spills reports whether what is in frags is painted from the part above them
// too (printSource).
func (e *pageEmit) spills(frags []pageFrag) bool {
	return slices.ContainsFunc(frags, func(f pageFrag) bool { d := e.g.decor[f.bx]; return f.over != nil || d != nil && d.spill })
}

// under adds, below the parts, the boxes of a fill, frags (shifted by base),
// at the edge between its part and it, in r: an edge inside a pixel would
// let the paper show between the two clips. Only in the outermost of the boxes
// that is opaque: the part and the fill, painted over it, paint that box too.
func (e *pageEmit) under(frags []pageFrag, r gfx.Rect, base float32) {
	i := slices.IndexFunc(frags, func(f pageFrag) bool { return f.bx != nil && !f.ink && opaque(f.bx, f.bx) })
	if i < 0 || e.spills(frags[i:]) {
		return
	}
	if u := frags[i].bx.u; r.X0 < u.X1 && r.X1 > u.X0 && r.Y0 < r.Y1 {
		r.X0, r.X1 = max(r.X0, u.X0), min(r.X1, u.X1)
		e.unders = append(e.unders, printSlice{clip: r, dy: base - e.base, list: e.t.fillList(e.c.page, frags, nil, 0)})
	}
}

// seam paints the boxes around the rows again over the edge between the
// strips of items k and l of r, at x from top down to bottom: the edge is on a
// whole pixel of the paper at 96 dpi (snapX), but at another resolution two
// anti-aliased clips meet inside a pixel, and the paper would show through
// the boxes. Only where nothing else is painted, between the items and beside
// what the boxes outside the row paint, and when the innermost box that paints
// something is opaque: a translucent one would be darker there.
func (e *pageEmit) seam(r *pageRow, k, l int, x, top, bottom float32) {
	g := e.g
	for k := range r.items {
		if d := g.overflow(r, k); d != nil && d.bx.ink.X0 < x+1.5 && d.bx.ink.X1 > x-1.5 {
			return
		}
	}
	if r.inkX == nil {
		for _, it := range r.items {
			x0, x1 := paintedX(g.boxes[it.item].bx)
			r.inkX = append(r.inkX, [2]float32{x0, x1})
		}
		r.beside = g.inkBeside(r)
	}
	x0, x1 := max(x-1.5, r.inkX[k][1]), min(x+1.5, r.inkX[l][0])
	if !(x0 < x && x < x1 && bottom > top) {
		return
	}
	frags, base := e.aroundFrags(false)
	for i := len(frags) - 1; i >= 0; i-- {
		bx := frags[i].bx
		if len(g.abs[bx]) > 0 {
			return
		}
		if !decorated(bx.pcs) {
			continue
		}
		if bx.u.X0 > x0 || bx.u.X1 < x1 || !opaque(g.boxes[r.box].bx, bx) {
			return
		}
		dy := float32(0)
		for _, fr := range frags[:i] {
			dy += fr.dy
		}
		frags = frags[i:]
		frags[0].dy += dy
		for j := range frags {
			frags[j].next = len(frags)
		}
		list, shift := e.t.fillList(e.c.page, frags, nil, 0), e.levels[len(e.levels)-1].dy
		add := func(y0, y1 float32) {
			if y1 > y0 {
				e.seams = append(e.seams, printSlice{clip: gfx.Rect{X0: x0, Y0: y0, X1: x1, Y1: y1}, dy: base - e.base, list: list})
			}
		}
		for _, o := range r.beside {
			if o.X0 < x1 && o.X1 > x0 {
				add(top, min(o.Y0+shift, bottom))
				top = max(top, o.Y1+shift)
			}
		}
		add(top, bottom)
		return
	}
}

// inkBeside returns what the boxes outside r paint where it is: the other
// children of its container and of the boxes around it.
func (g *pageGeom) inkBeside(r *pageRow) []gfx.Rect {
	var out []gfx.Rect
	var in *Box
	for i := r.box; i >= 0; i = int(g.boxes[i].parent) {
		bx := g.boxes[i].bx
		for _, k := range bx.kids {
			if k == in || k.pcs == nil || k.ink.Y0 >= r.y1 || k.ink.Y1 <= r.y0 ||
				in == nil && slices.ContainsFunc(r.items, func(it *pageFlow) bool { return g.boxes[it.item].bx == k }) {
				continue
			}
			out = append(out, k.ink)
		}
		in = bx
	}
	slices.SortFunc(out, func(a, b gfx.Rect) int { return cmp.Compare(a.Y0, b.Y0) })
	return out
}

// paintedX returns the sides of what bx and the boxes in it paint.
func paintedX(bx *Box) (x0, x1 float32) {
	if bx.mode != modeContainer || bx.scr != nil || decorated(bx.pcs) || stacking(bx) {
		return bx.ink.X0 + 1, bx.ink.X1 - 1 // (an ink rect is a pixel larger)
	}
	x0, x1 = printFar, -printFar
	for _, k := range bx.kids {
		if k.ls.Display != layout.DisplayNone && k.pcs != nil {
			a, b := paintedX(k)
			x0, x1 = min(x0, a), max(x1, b)
		}
	}
	return x0, x1
}

// opaque reports whether bx covers what is below it: it has an opaque
// background, and nothing around in, a box in it, has an effect.
func opaque(in, bx *Box) bool {
	if cs := bx.pcs; cs.BackgroundColor.A < 1 || cs.BackgroundClip != style.BackgroundBorderBox || cs.Visibility != style.VisibilityVisible {
		return false
	}
	for ; in != nil && in.pcs != nil; in = in.parent {
		if cs := in.pcs; cs.Opacity < 1 || !cs.Filter.IsEmpty() || cs.MixBlendMode != gfx.SrcOver || !cs.ClipPath.IsNone() || !cs.Mask.IsNone() || !cs.Transform.IsIdentity() {
			return false
		}
	}
	return true
}

// band adds bands, stacked from page y y in the strip [x0, x1]: each the
// document's rows of a header or a footer drawn again (as wide as its
// table, or as the ancestors with nothing beside it), beside a part of
// their flow shifted by dy.
func (e *pageEmit) band(bands []pageBand, x0, x1, y, dy float32) {
	for _, b := range bands {
		bx0, bx1 := x0, x1
		if !b.full {
			bx0, bx1 = max(b.x0, x0), min(b.x1, x1)
		}
		e.bands = append(e.bands, printSlice{clip: gfx.Rect{X0: bx0, X1: bx1, Y0: y, Y1: y + b.y1 - b.y0}, dy: y - b.y0 - e.base,
			around: e.around(y - b.y0), band: true, table: b.table, own: dy - (y - b.y0), items: e.items()})
		y += b.y1 - b.y0
	}
}

// chunk adds the part [y0, y1) of the page in the strip [x0, x1], where the
// document is shifted by dy.
func (e *pageEmit) chunk(x0, x1, y0, y1, dy float32, src *printSource) {
	if y1 > y0+printEps && x1 > x0 {
		sl := printSlice{clip: gfx.Rect{X0: x0, Y0: y0, X1: x1, Y1: y1}, dy: dy - e.base, around: e.around(dy), src: src, items: e.items()}
		for _, d := range sl.items {
			d.slices = append(d.slices, sl)
		}
		e.parts = append(e.parts, sl)
	}
}

// items returns the overflowing items that the part being collected is in.
func (e *pageEmit) items() []*printDecor {
	var out []*printDecor
	for _, l := range e.levels {
		if d := e.g.overflow(l.row, l.item); d != nil {
			out = append(out, d)
		}
	}
	return out
}

// overflow returns the printDecor of item k of r when it paints over the
// strips beside its own, else nil.
func (g *pageGeom) overflow(r *pageRow, k int) *printDecor {
	if !r.over {
		return nil
	}
	if d := g.decor[g.boxes[r.items[k].item].bx]; d != nil && d.item != nil {
		return d
	}
	return nil
}

// around returns, for a part of an item's strip whose flow is shifted by
// dy, the boxes around the rows the part is in that draw their
// decorations apart, each moved to its row's shift (printDecor).
func (e *pageEmit) around(dy float32) []printAround {
	if len(e.levels) == 0 || len(e.g.decor) == 0 {
		return nil
	}
	var out []printAround
	for _, l := range e.levels {
		for _, j := range e.g.chain(l.f, l.row.box) {
			if bx := e.g.boxes[j].bx; e.g.decor[bx] != nil {
				out = append(out, printAround{bx: bx, dy: l.dy - dy})
			}
		}
	}
	return out
}

// aroundFrags returns the boxes around the rows that the part being collected
// is in, from the outermost, as fills and seam paint them, and the shift of
// the first one.
func (e *pageEmit) aroundFrags(items bool) (frags []pageFrag, base float32) {
	if len(e.levels) == 0 {
		return nil, 0
	}
	base = e.levels[0].dy
	prev := base
	for _, l := range e.levels {
		for n, j := range e.g.chain(l.f, l.row.box) {
			fr := pageFrag{bx: e.g.boxes[j].bx, move: l.move, clip: printFar}
			if n == 0 {
				fr.dy, prev = l.dy-prev, l.dy
			}
			frags = append(frags, fr)
		}
		if items {
			frags = e.itemFrags(frags, l, true)
		}
	}
	return frags, base
}

// itemFrags appends to frags the items of the row of l that paint over the
// strips beside theirs, those painted before the item that the part being
// collected is in, or those painted after it.
func (e *pageEmit) itemFrags(frags []pageFrag, l emitLevel, before bool) []pageFrag {
	for k := range l.row.items {
		if d := e.g.overflow(l.row, k); d != nil && k != l.item && k < l.item == before {
			frags = append(frags, pageFrag{item: d, dy: -l.dy, next: len(frags) + 1})
		}
	}
	return frags
}

// fills adds the fill of [y0, y1) of the page in the strip [x0, x1] below
// part fc (nil: an item not on the page), whose flow is shifted by dy: the
// boxes around the rows it is in (each row's container and its ancestors
// in the row's flow, stretched to the page's end when the row breaks
// there) and fc's fragments (fc.frags), as Chromium paints the fragments
// of those boxes there.
func (e *pageEmit) fills(fc *flowCut, x0, x1, y0, y1, dy float32, src *printSource) {
	if !(y1 > y0+printEps) || !(x1 > x0) {
		return
	}
	frags, base := e.aroundFrags(true)
	if len(frags) == 0 {
		base = dy
	}
	prev := base
	for _, fr := range frags {
		if fr.item == nil {
			prev += fr.dy
		}
	}
	around := len(frags)
	if fc != nil {
		for i := 0; i < len(fc.frags); {
			top := len(frags)
			for _, fr := range fc.frags[i:fc.frags[i].next] {
				fr.next += around
				frags = append(frags, fr)
			}
			frags[top].dy = dy - prev
			i = fc.frags[i].next
		}
	}
	var behind []pageFrag // the absolute boxes that are painted behind the page
	alone := func(frags []pageFrag, d *printDecor) []pageFrag {
		at := len(frags)
		frags = absFrags(frags, d)
		frags[at].dy = d.abs.on(e.c.page).at - base
		return frags
	}
	for i := around - 1; i >= 0; i-- {
		if frags[i].item != nil {
			continue
		}
		for _, l := range e.levels {
			if e.g.boxes[l.row.box].bx == frags[i].bx {
				frags = e.itemFrags(frags, l, false)
			}
		}
		for _, d := range e.g.abs[frags[i].bx] {
			if d.path[0].z < 0 && !d.abs.clipped && d.abs.on(e.c.page) != nil {
				behind = alone(behind, d)
			} else {
				frags = absFrags(frags, d)
			}
		}
		frags[i].next = len(frags)
	}
	for _, d := range e.g.over[e.c.page] {
		// Below the end of the box it is placed in.
		is := func(f pageFrag) bool { return f.abs == d }
		if d.abs.clipped || slices.ContainsFunc(frags, is) || slices.ContainsFunc(behind, is) {
			continue
		}
		if d.path[0].z < 0 {
			behind = alone(behind, d)
		} else {
			frags = alone(frags, d)
		}
	}
	if len(behind) > 0 {
		e.fill = append(e.fill, printSlice{clip: gfx.Rect{X0: x0, Y0: y0, X1: x1, Y1: y1}, dy: base - e.base, list: e.t.fillList(e.c.page, behind, nil, 0)})
	}
	if len(frags) == 0 {
		return
	}
	e.fill = append(e.fill, printSlice{clip: gfx.Rect{X0: x0, Y0: y0, X1: x1, Y1: y1}, dy: base - e.base, list: e.t.fillList(e.c.page, frags, src, dy-base), src: src})
	if fc != nil {
		if n := len(e.levels); n > 0 && len(fc.frags) > 0 && !e.spills(fc.frags) {
			if d := e.g.overflow(e.levels[n-1].row, e.levels[n-1].item); d != nil {
				d.slices = append(d.slices, printSlice{clip: gfx.Rect{Y0: y0, Y1: y1}, dy: dy - e.base, list: e.t.fillList(e.c.page, fc.frags, nil, 0)})
			}
		}
		e.under(frags, gfx.Rect{X0: x0, Y0: max(y0-1.5, fc.at), X1: x1, Y1: min(y0+1.5, y1)}, base)
	}
}

// fillList paints frags (a fill, see pageFrag) for page page, in the
// document's coordinates: each box as in the document, its bottom edge
// moved down (its fragment has no bottom border, padding or corners on the
// page: slice), with its effects (opacity, filters, clip path, mask) and
// outline, its overflow clip around its children, and clipped to its
// fragment.
func (t *Tree) fillList(page int, frags []pageFrag, src *printSource, dy float32) *gfx.DisplayList {
	p := painter{t: t, b: gfx.NewBuilder(), scale: float64(t.scale), page: page + 1}
	var in *Box // the one that what is painted is in
	var paint func(i int) int
	paint = func(i int) int {
		f := &frags[i]
		if d := f.over; d != nil {
			// Where the part would draw it (printSource.shift).
			p.b.PushTransform(gfx.Translate(0, dy-f.dy))
			if d.spill {
				pops := p.pushEffects(d.bx)
				p.b.Marker(d.id + markBody)
				p.popEffects(pops)
			} else {
				p.b.Marker(d.id + markSelf)
				p.b.Marker(d.id + markOutline)
			}
			p.b.PopTransform()
			return f.next
		}
		if d := f.item; d != nil {
			p.b.PushTransform(gfx.Translate(0, f.dy)) // to the page's coordinates
			p.b.Marker(d.id + markBody)
			p.b.PopTransform()
			return f.next
		}
		if d := f.abs; d != nil {
			// Placed where the fragment of the box it is in is on the page,
			// in the groups that the fill does not paint.
			groups, was := p.pushGroups(d.bx, in), in
			in = d.bx
			if f.dy != 0 {
				p.b.PushTransform(gfx.Translate(0, f.dy))
			}
			j := i + 1
			for !d.oclip && j < f.next && zIndex(frags[j].abs.bx) < 0 {
				j = paint(j) // behind it
			}
			p.b.Marker(d.id + markBody)
			if j < f.next {
				if d.oclip {
					p.b.BracketMarker(d.id + markClip)
				}
				for j < f.next {
					j = paint(j)
				}
				if d.oclip {
					p.b.BracketMarker(printDecorMark + markClose)
				}
			}
			if f.dy != 0 {
				p.b.PopTransform()
			}
			for range groups {
				p.b.PopLayer()
			}
			in = was
			return f.next
		}
		bx, was := f.bx, in
		in = bx
		if f.dy != 0 {
			p.b.PushTransform(gfx.Translate(0, f.dy))
			dy -= f.dy
		}
		// Every painting step reads the box's rect (painter.rect): moved
		// for this pass only.
		u := bx.u
		bx.u.Y1 += f.move
		pops := p.pushEffects(bx)
		b := p.b
		d := t.pr.geom.decor[bx]
		spill := d != nil && d.spill && src != nil // (without src nothing goes on from a part)
		if spill {
			p.b = gfx.NewBuilder()
		}
		clipped := f.clip < printFar
		if clipped {
			p.b.PushClipRect(gfx.Rect{X0: -printFar, Y0: -printFar, X1: printFar, Y1: f.clip})
		}
		p.paintSelf(bx)
		if j := i + 1; j < f.next {
			oc := clipsOverflow(bx.pcs) && p.pushOverflowClip(bx)
			for j < f.next {
				j = paint(j)
			}
			if oc {
				p.b.PopClip()
			}
		}
		if clipped {
			p.b.PopClip()
		}
		// The outline of a split box goes around its fragments
		// (paintOutlineSplit), not cut where its fragment ends.
		p.paintOutline(bx)
		if spill {
			src.fills = append(src.fills, printSpill{d: d, list: p.b.Finish(), dy: dy})
			p.b = b
			b.Marker(printDecorMark | uint32(len(src.fills)-1)*markKinds | markFill)
		}
		p.popEffects(pops)
		bx.u, in = u, was
		if f.dy != 0 {
			p.b.PopTransform()
			dy += f.dy
		}
		return f.next
	}
	for i := 0; i < len(frags); {
		i = paint(i)
	}
	return p.b.Finish()
}

// stackPath returns the stacking contexts around bx, the outermost first, and bx.
func stackPath(bx *Box) []paintItem {
	var out []paintItem
	if a := bx.parent; a != nil && a.parent != nil {
		if out = stackPath(a); !stacking(a) {
			out = out[:len(out)-1]
		}
	}
	for _, l := range bx.spansAround() {
		if l.stacks {
			out = append(out, paintItem{bx.anchor, l.z, boxPiece(l.k + 1)})
		}
	}
	return append(out, paintItem{bx, zIndex(bx), 0})
}

// spansAround returns the positioned spans and those with an effect that hold
// bx, an out-of-flow box, the outermost first.
func (bx *Box) spansAround() []inlineLayer {
	an := bx.anchor
	if an == nil || an.parent != bx.parent || an.para == nil || len(an.para.posInl) == 0 {
		return nil
	}
	k := an.para.lay.BoxLayer(int(bx.anchorBox))
	var out []inlineLayer
	for _, l := range an.para.layers {
		if l.k <= k && k <= an.para.lastIn(l.k) {
			out = append(out, l)
		}
	}
	return out
}

// paintOrder compares absolutely positioned boxes by their stacking contexts,
// then in tree order.
func paintOrder(a, b *printDecor) int {
	for i := range min(len(a.path), len(b.path)) {
		if p, q := a.path[i], b.path[i]; p != q {
			if c := cmp.Compare(p.z, q.z); c != 0 {
				return c
			}
			break
		}
	}
	return cmp.Compare(a.at, b.at)
}

// behind reports whether d has a negative z-index in the stacking context of the
// box it is placed in: it is painted behind what is in flow there.
func (d *printDecor) behind() bool {
	n := len(stackPath(d.abs.ref))
	if !stacking(d.abs.ref) {
		n--
	}
	return d.path[n].z < 0
}

// pushGroups opens the groups around bx, an absolutely positioned box, up to
// box in (nil: the root): a layer for each box and each span between that has an
// opacity, a filter or a blend mode, or isolates one. It returns how many.
func (p *painter) pushGroups(bx, in *Box) int {
	n := 0
	push := func(cs *style.ComputedStyle, isolates bool) {
		if isolates || cs.Opacity < 1 || !cs.Filter.IsEmpty() || cs.MixBlendMode != gfx.SrcOver {
			p.b.PushLayer(cs.Opacity, cs.MixBlendMode, cs.Filter.List()...)
			n++
		}
	}
	if a := bx.parent; a != nil && a != in && a != p.t.rootBox {
		n += p.pushGroups(a, in)
		push(a.pcs, a.blendDesc && stacking(a))
	}
	for _, l := range bx.spansAround() {
		if l.group {
			push(bx.anchor.para.inlineStyle(l.k), bx.anchor.para.blends)
		}
	}
	return n
}

// stitch is a box split across pages whose background image layers
// (gradients, images) are positioned in its fragments stitched together,
// as Chromium paints a box with box-decoration-break: slice, whose mask is
// positioned in each fragment (cssMaskSplit), whose clip path is resolved
// in each fragment (clipBox), or whose outline goes around each fragment
// (paintOutlineSplit): h is the sum of the heights of its fragments (each
// to where it ends on its page, the room it fills below the page's part
// included), parts its fragments in page order.
type stitch struct {
	bx    *Box
	h     float32
	parts []stitchPart
}

// stitchPart is the fragment of a stitched box on page page: the part of
// the document it shows there, [y0, y1) (from where the one before ends:
// the parts of a flow that goes on inside a row start before the end of
// the page before), where the top of the stitched box is in the document
// on that page (where the part starts less the heights of the fragments
// before it), and where the fragment starts in the document (f0) and how
// tall it is (fh).
type stitchPart struct {
	page        int
	y0, y1, top float32
	f0, fh      float32
}

// on reports whether a painter of page page (painter.page: the page's
// number from 1, 0 for the document's list, which holds every fragment)
// paints the fragment.
func (part *stitchPart) on(page int) bool { return page == 0 || part.page == page-1 }

// at returns where y, of the document, is in the fragments stitched together:
// where one ends and the next one starts, in that one when next, else in the
// first of them.
func (s *stitch) at(y float32, next bool) float32 {
	i := 0
	for i < len(s.parts)-1 && (y > s.parts[i].y1+printEps || next && y >= s.parts[i].y1-printEps) {
		i++
	}
	return max(y, s.parts[i].y0) - s.parts[i].top
}

// shown returns the part of the document that the page of fragment i shows
// of the box, all that is above its first fragment and below its last one
// included: what clips the fragment in the document's list.
func (s *stitch) shown(i int) gfx.Rect {
	r := gfx.Rect{X0: -printFar, Y0: -printFar, X1: printFar, Y1: printFar}
	if i > 0 {
		r.Y0 = s.parts[i].y0
	}
	if i < len(s.parts)-1 {
		r.Y1 = max(s.parts[i].y1, r.Y0) // empty on a page that shows nothing of the box
	}
	return r
}

// stitches returns the boxes split across the pages whose backgrounds have
// image layers or that have a mask, a clip path or an outline, with their
// fragments (nil for none): each from the parts of its flow. Monolithic
// boxes are not split: a hard cut slices them as laid out.
// perf: linear in the boxes, and in the pages and fragments of each box
// with a background image, a mask or an outline.
func (g *pageGeom) stitches() map[*Box]*stitch {
	var out map[*Box]*stitch
	for _, f := range g.flows {
		for _, bi := range f.own {
			b := &g.boxes[bi]
			if cs := b.bx.pcs; b.root || b.atom || b.apart || len(cs.Backgrounds) == 0 && cs.Mask.IsNone() && cs.ClipPath.IsNone() && !hasOutline(cs) || !(b.y1 > b.y0) {
				continue
			}
			if st := g.stitchOf(int(bi)); st != nil {
				if out == nil {
					out = map[*Box]*stitch{}
				}
				out[b.bx] = st
			}
		}
	}
	for _, ds := range g.abs {
		for _, d := range ds {
			g.stitchAbs(d.at)
		}
	}
	for _, ds := range g.over {
		slices.SortFunc(ds, paintOrder)
	}
	g.findDecors(out)
	return out
}

// stitchOf returns the fragments of box i over the parts of its flow, nil
// when it is whole on a page. The headers that a page repeats of the tables
// in it are in its fragment there.
func (g *pageGeom) stitchOf(i int) *stitch {
	b := &g.boxes[i]
	parts := b.flow.parts
	k := partAt(parts, b.y0)
	var st *stitch
	prev := float32(math.Inf(-1))
	for ; k < len(parts) && (st == nil || parts[k].top < b.y1-printEps); k++ {
		fc := parts[k]
		y0, y1 := max(b.y0, fc.top), min(b.y1, fc.end)
		f0 := y0
		for _, hd := range fc.heads {
			if i <= hd.table && hd.table < b.next {
				f0 -= hd.y1 - hd.y0
			}
		}
		h := max(y1-y0, 0) + y0 - f0
		for _, fr := range fc.frags {
			if fr.bx == b.bx && !fr.ink {
				h += fr.grow
				break
			}
		}
		if rc := fc.brk; rc != nil && i <= rc.row.box && rc.row.box < b.next && b.y1 <= fc.end+printEps {
			h = fc.end - f0 + fc.room // a forced break in a row that ends on the page
		} else if st == nil && b.y1 <= fc.end+printEps {
			return nil // whole on its page
		}
		if st == nil {
			st = &stitch{bx: b.bx}
		}
		st.parts = append(st.parts, stitchPart{page: fc.page, y0: max(y0, prev), y1: y1, top: f0 - st.h, f0: f0, fh: h})
		st.h += h
		prev = y1
	}
	if st == nil || len(st.parts) < 2 {
		return nil
	}
	return st
}

// atom adds what a page must not cut in f, unless it has no height.
func (f *pageFlow) atom(y0, y1 float32) {
	if y1-y0 > printEps {
		f.atoms = append(f.atoms, ySpan{y0, y1})
	}
}

// findGaps returns the gaps between the atoms of f (sorted), in order,
// after the first one (a break before everything would leave a page empty)
// and up to the end of f, with what their break values ask.
func (f *pageFlow) findGaps() []gap {
	atoms := f.atoms
	var out []gap
	if len(atoms) == 0 {
		return nil
	}
	end := atoms[0].y1
	for _, a := range atoms[1:] {
		if a.y0 >= end-printEps {
			out = append(out, gap{g0: end, g1: max(a.y0, end)})
			end = a.y1
			continue
		}
		end = max(end, a.y1)
	}
	if f.y1 > end+printEps {
		out = append(out, gap{g0: end, g1: f.y1})
	}
	for _, m := range f.marks {
		i := gapAt(out, m)
		if i < 0 {
			continue
		}
		if m.b == style.BreakPage {
			out[i].forced = true
		} else {
			out[i].avoid = true
		}
	}
	for _, s := range f.inside {
		// The gaps inside it, in order: the first one, up to its end.
		i, _ := slices.BinarySearchFunc(out, s.y0+printEps, func(gp gap, y float32) int {
			if gp.g0 > y {
				return 1
			}
			return -1
		})
		for ; i < len(out) && out[i].g1 < s.y1-printEps; i++ {
			out[i].avoid = true
		}
	}
	return out
}

// gapAt returns the gap a break mark asks about: the gap at its y, or, for
// a box edge within an atom (a box beside a column of text), the gap just
// before it (break-before) or after it (break-after); -1 when there is
// none.
func gapAt(gaps []gap, m breakMark) int {
	// The first gap that does not end before y.
	i, _ := slices.BinarySearchFunc(gaps, m.y, func(a gap, y float32) int {
		if a.g1 < y-printEps {
			return -1
		}
		return 1
	})
	if i < len(gaps) && gaps[i].g0 <= m.y+printEps {
		return i // y is in it
	}
	switch {
	case m.line:
		return -1
	case m.after:
		if i < len(gaps) {
			return i
		}
	case i > 0:
		return i - 1
	}
	return -1
}

// lastEdge returns the largest edge in edges (sorted) within [lo, hi], or
// lo.
func lastEdge(edges []float32, lo, hi float32) float32 {
	i, _ := slices.BinarySearch(edges, hi+printEps)
	if i > 0 && edges[i-1] >= lo {
		return min(edges[i-1], hi)
	}
	return lo
}
