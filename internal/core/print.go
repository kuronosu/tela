package core

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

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
// lays out. Sticky boxes are laid out and painted where they are in flow,
// scrollbars are not painted, and every box is recorded (no culling).
//
// # Where pages break
//
// The document is cut into pages by horizontal cuts, each in a gap between
// what a page must not cut (the atoms): the line boxes of paragraphs,
// replaced content (images, icons, canvases, textures, text fields), and
// boxes that are monolithic on paper (empty boxes such as rules, bars and
// swatches; scroll containers whose content overflows, which print what
// they show; transformed boxes). A gap is an interval no atom crosses:
// between two lines of a paragraph (empty), or between block-level boxes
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
// last box (a padding goes on to the next page); else a hard cut at the
// page's end (a box taller than a page is cut where it must).
// Avoided gaps: those at a box with break-before-avoid or
// break-after-avoid, those inside a box with break-inside-avoid, and those
// that would leave fewer than two lines of a paragraph on a page (CSS's
// default orphans and widows, 2). A forced break with nothing before it on
// the page, or nothing after it in the document, is ignored, so no page is
// empty. The last page ends where the document does: at the end of a
// page's content area when the document is shorter.
//
// Boxes side by side (the items of a flex row, the cells of a grid row)
// break at the page's one cut, in a gap of every column. Chromium breaks
// each of them on its own (parallel flows): a box beside a split one that
// ends a little after the break stays whole on the page, a column of text
// beside it fills the page, and the next page starts each column where it
// broke, with what follows the row after its tallest rest. Here such a
// box goes on to the next page from the cut, and an atom across it, or a
// last line the widows keep, moves the page's end to a gap before it,
// often before the row. Columns that break apart would make a page more
// than one cut of the layout: a slice and a shift per column, and another
// for what follows the row.
//
// # Painting
//
// A page is the frame composed with the root's content moved up by the
// page's top (the compositor's offset of the root's scroll space, as a
// scroll does) and clipped to the part of the document the page shows:
// backgrounds and borders of a box split across pages are cut at the
// break, as CSS's box-decoration-break: slice. The fragment of a box split
// at a page's end fills the page below it, as Chromium lays fragments out
// (CSS Fragmentation 3, section 5.3): a box whose content goes on past the
// end (a child or line on the next page) to the end of the page's content
// area, a box whose content ends there (the rest of a height of its own,
// a cell stretched to its row) as far as its content box goes, up to the
// page's end. Below the page's part of the document, the page shows these
// boxes again (fragmentList): their decorations, effects and overflow
// clips, painted with their bottom edges past the page's end (no bottom
// border, padding or corners on the page), under the repeated footers and
// clipped to their fragments. The image layers of a split box's background
// (gradients, images) are positioned, on each page, in the box its
// fragments make stitched together, as Chromium paints them (stitch): as
// tall as the fragments, each one's room below its page's part included
// and the margins dropped at the breaks not, with the top border and
// padding of the first fragment and the bottom ones of the last. The lists
// recorded before the cuts are known are recorded again for them, each
// page's fragment clipped to the part of the document it shows.
// The last page is clipped at the end of its content area, not at the
// document's end: the ink of its boxes below the end (a shadow, an
// outline) shows, as in Chromium. The other pages are clipped at their
// ends: the ink of a box that ends a page is cut there, which Chromium
// shows down to the end of the page's content area.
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
	// AsyncLimit is how long, in real time, Paginate waits for the
	// UseAsync runs in flight; zero means DefaultAsyncWait.
	AsyncLimit time.Duration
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
	// [Top, End). The next page starts at or after End.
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
	t := NewTree(cfg)
	t.pr = &printState{}
	t.cx.Print = true
	t.lay.noCull = true
	t.SetViewport(area)
	t.Mount(root)
	t.Frame()
	for i := 1; i < MaxRenderFrames && t.Dirty(); i++ {
		t.Frame()
	}
	if t.snapScroll() {
		// The scroll containers of a Snapshot at their offsets in the
		// window, now that their extents are known (printsnap.go).
		for i := 0; i < MaxRenderFrames && t.Dirty(); i++ {
			t.Frame()
		}
	}
	limit := opts.AsyncLimit
	if limit <= 0 {
		limit = DefaultAsyncWait
	}
	t.AwaitAsync(limit)
	cuts := t.pageCuts()
	if len(t.pr.stitch) > 0 {
		// The backgrounds of the boxes split across pages are positioned
		// in their fragments stitched together (stitches), which the
		// lists recorded before the cuts were known do not know.
		// perf: records the whole document again; only the lists of the
		// stitched boxes need it.
		p := painter{t: t, scale: float64(t.scale)}
		t.recordAll(&p)
	}
	m := opts.Margin
	place := gfx.Translate(m.Left, m.Top).Mul(gfx.Scale(zoom, zoom))
	paper := gfx.Rect{X1: opts.Paper.W, Y1: opts.Paper.H}
	// The slice of a page reaches the paper's left and right edges.
	t.pr.x0, t.pr.x1 = -m.Left/zoom-1, (opts.Paper.W-m.Left)/zoom+1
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
			head = newMarginTree(mcfg, gfx.Rect{X1: paper.X1, Y1: m.Top}, limit)
		}
		if opts.Footer != nil {
			foot = newMarginTree(mcfg, gfx.Rect{Y0: paper.Y1 - m.Bottom, X1: paper.X1, Y1: paper.Y1}, limit)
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

// marginTree is the tree of a page's margin, a header or a footer: laid
// out in r, the margin in the paper's logical pixels, as Render does (with
// the print: variants). It is mounted once and renders each page's node in
// turn, as a root mounted again: what does not change from one page to the
// next (styles, shaped text, boxes) is kept, and components keep their
// state where their types and keys match.
type marginTree struct {
	t     *Tree
	r     gfx.Rect
	limit time.Duration
}

// newMarginTree returns the tree of margin r, empty.
func newMarginTree(cfg Config, r gfx.Rect, limit time.Duration) *marginTree {
	t := NewTree(cfg)
	t.cx.Print = true
	t.lay.noCull = true
	t.SetViewport(gfx.Size{W: r.Width(), H: r.Height()})
	return &marginTree{t: t, r: r, limit: limit}
}

// draw renders n, a page's node, and appends its frame to b, clipped to the
// margin; nil draws nothing.
func (m *marginTree) draw(b *gfx.Builder, n Node) {
	if n == nil {
		return
	}
	t := m.t
	t.Mount(n)
	dl, _ := t.Frame()
	for i := 1; i < MaxRenderFrames && t.Dirty(); i++ {
		dl, _ = t.Frame()
	}
	if last := t.AwaitAsync(m.limit); last != nil {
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
// x over the paper).
type printState struct {
	x0, x1 float32
	h      float32
	// cut is the page being composed: its repeated bands.
	cut pageCut
	// frags is the list of the fragments below the page's part of the
	// document (fragmentList), nil for none; fragsDrawn reports that the
	// page's first chunk of the document drew it.
	frags      *gfx.DisplayList
	fragsDrawn bool
	// stitch holds the boxes split across pages whose backgrounds are
	// positioned in their fragments stitched together (stitches).
	stitch map[*Box]*stitch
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
		doc.soff = gfx.Point{Y: c.top - c.headH()} // the document starts below the repeated headers
	}
	t.pr.h, t.pr.cut = c.end-c.top, c
	t.pr.frags, t.pr.fragsDrawn = t.fragmentList(&c), false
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
// beyond its scroll offset, and the list drawn (nil: the chunk's).
type printSlice struct {
	clip gfx.Rect
	dy   float32
	list *gfx.DisplayList
}

// printSlices returns the parts of the document a page shows of chunk l,
// when l is the document's content in the window's list (the root's
// content, or a box hoisted from it): the page's part of the document
// below its repeated headers, the fragments below it (with the first such
// chunk), then the bands of the headers and footers (composeLayer). nil
// for every other chunk.
func (t *Tree) printSlices(l *layer) []printSlice {
	if l.parent != nil || !t.inDoc(l.space) {
		return nil
	}
	c := &t.pr.cut
	headH := c.headH()
	main := gfx.Rect{X0: t.pr.x0, X1: t.pr.x1, Y0: headH, Y1: headH + t.pr.h}
	if c.last {
		// Nothing of the document is below its end but the ink of its
		// boxes (shadows, outlines), which the last page shows down to
		// the end of its content area, as Chromium prints it.
		main.Y1 = max(main.Y1, t.viewport.H)
	}
	out := []printSlice{{clip: main}}
	if t.pr.frags != nil && !t.pr.fragsDrawn {
		// In the document's coordinates, as the part above them; the
		// footers are drawn over them.
		t.pr.fragsDrawn = true
		out = append(out, printSlice{clip: gfx.Rect{X0: t.pr.x0, X1: t.pr.x1, Y0: headH + t.pr.h, Y1: headH + t.pr.h + c.room}, list: t.pr.frags})
	}
	// The document is shifted so that c.top is at headH: a band of rows
	// [y0, y1) drawn at y is shifted by y - y0 - (headH - c.top).
	band := func(b pageBand, y float32) {
		x0, x1 := b.x0, b.x1
		if b.full {
			x0, x1 = t.pr.x0, t.pr.x1
		}
		out = append(out, printSlice{clip: gfx.Rect{X0: x0, X1: x1, Y0: y, Y1: y + b.y1 - b.y0}, dy: y - b.y0 - headH + c.top})
	}
	y := float32(0)
	for _, b := range c.heads {
		band(b, y)
		y += b.y1 - b.y0
	}
	y = headH + t.pr.h
	for _, b := range c.feet {
		band(b, y)
		y += b.y1 - b.y0
	}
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

// pageCut is the part of the document a page shows, [top, end), the
// header and footer bands it repeats above and below it, in order, the
// boxes split at its end whose fragments fill the room below it (to the
// end of the page's content area; the footers are drawn in it), the index
// of the page, and whether it is the last one (whose part of the document
// is clipped at the end of its content area: the ink below the document's
// end shows).
type pageCut struct {
	top, end    float32
	heads, feet []pageBand
	room        float32
	frags       []pageFrag
	page        int
	last        bool
}

// pageFrag is a box split at a page's end whose fragment reaches grow below
// it; next is the index, in the page's frags, past those of its
// descendants (which are in its fragment).
type pageFrag struct {
	bx   *Box
	grow float32
	next int
}

// headH returns the height the repeated headers take at the top of the
// page.
func (c *pageCut) headH() float32 {
	h := float32(0)
	for _, b := range c.heads {
		h += b.y1 - b.y0
	}
	return h
}

// pageBand is the rows of a repeated header or footer: the document's
// [y0, y1) over [x0, x1], or over the whole page when full.
type pageBand struct {
	y0, y1, x0, x1 float32
	full           bool
}

// rowGroup is a table's header or footer row group in the document
// (TableGroup): the union r of its boxes, the table (their parent box),
// whether it is a group of the body (a table's later header or footer
// group), whether it repeats, and where the table's body starts (before a
// footer) or ends (after a header).
type rowGroup struct {
	el     *Element
	foot   bool
	r      gfx.Rect
	table  *Box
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

// pageGeom is what pagination reads of the laid-out document.
type pageGeom struct {
	atoms   []ySpan
	boxes   []pageBox
	bottoms []float32
	inside  []ySpan
	marks   []breakMark
	groups  []*rowGroup
	byEl    map[*Element]*rowGroup
}

// pageBox is a box of the document (bx): its vertical extent and those of
// its children in the document (of its lines, for a paragraph); the end of
// its content box (c1) and its bottom margin (mb); where its last child (or
// line) ends (last), and with that child's bottom margin (kidEnd), the
// content box's top when it has none in the document; whether it is
// monolithic (atom); the index past its subtree in pageGeom.boxes (next:
// they are in tree order).
type pageBox struct {
	bx           *Box
	y0, y1       float32
	kids         []ySpan
	root, atom   bool
	c1, mb       float32
	last, kidEnd float32
	next         int
}

// gap is an interval between atoms where a page may break.
type gap struct {
	g0, g1        float32
	forced, avoid bool
}

// pageCuts returns the parts of the document the pages show.
func (t *Tree) pageCuts() []pageCut {
	ph := t.viewport.H
	doc := t.docScroller()
	if doc == nil {
		return []pageCut{{top: 0, end: ph}}
	}
	docEnd := t.viewport.H + doc.max.Y
	var g pageGeom
	t.pageWalk(&g, t.rootBox, doc)
	t.rowGroups(&g, doc, ph)
	slices.Sort(g.bottoms)
	slices.SortFunc(g.atoms, func(a, b ySpan) int { return cmpf(a.y0, b.y0) })
	gaps := g.gaps(docEnd)
	var cuts []pageCut
	top := float32(0)
	for {
		// The headers the page repeats, and the footers it may: those of
		// the tables that go on past where it could end.
		heads := g.headsAt(top)
		limit := top + ph
		for _, b := range heads {
			limit -= b.y1 - b.y0
		}
		feet := g.feetBefore(top, limit)
		for _, rg := range feet {
			limit -= rg.r.Height()
		}
		// The gaps this page can end at: after something on it, up to
		// its end, and up to the first forced break (not one with
		// nothing after it).
		i0, _ := slices.BinarySearchFunc(gaps, top, func(a gap, y float32) int {
			if a.g0 > y+printEps {
				return 1
			}
			return -1
		})
		n, forced := i0, false
		for ; n < len(gaps) && gaps[n].g0 <= limit+printEps; n++ {
			if gaps[n].forced && gaps[n].g1 < docEnd-printEps {
				n, forced = n+1, true
				break
			}
		}
		if !forced && docEnd <= limit+printEps {
			cuts = append(cuts, pageCut{top: top, end: docEnd, heads: heads, feet: footBands(feet, top, docEnd), last: true, page: len(cuts)})
			break
		}
		end, next := limit, limit // a hard cut: nothing fits
		if i, y := g.pick(gaps[i0:n], forced, limit); i >= 0 {
			// The next page starts at what comes after the end.
			end, next = y, g.resume(y, gaps[i0+i].g1)
		}
		c := pageCut{top: top, end: end, heads: heads, feet: footBands(feet, top, end), page: len(cuts)}
		c.room = ph - c.headH() - (end - top)
		c.frags = g.fragments(end, c.room)
		if !(next > top) || next >= docEnd-printEps {
			// The end (or float precision far down a document): with
			// nothing after the page but empty space, the last page.
			c.last = next >= docEnd-printEps && len(c.feet) == 0
			cuts = append(cuts, c)
			break
		}
		cuts = append(cuts, c)
		top = next
	}
	t.pr.stitch = g.stitches(cuts)
	return cuts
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
			if k.ls.Display == layout.DisplayNone || k.pcs == nil || k.space != doc || k.flt != nil {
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
		g.inside = append(g.inside, ySpan{r.Y0, r.Y1})
		if rg.foot {
			g.marks = append(g.marks, breakMark{y: r.Y0, b: style.BreakAvoid})
		} else {
			g.marks = append(g.marks, breakMark{y: r.Y1, b: style.BreakAvoid, after: true})
		}
	}
}

// bandOf returns the band of rows of rg drawn again on other pages: as
// wide as its table, or as the outermost ancestor of the table that has
// nothing else beside the rows (the whole page when none has).
func (t *Tree) bandOf(rg *rowGroup, doc *scroller) pageBand {
	b := pageBand{y0: rg.r.Y0, y1: rg.r.Y1, x0: rg.table.u.X0, x1: rg.table.u.X1}
	for a := rg.table; a != t.rootBox; {
		p := a.parent
		if p == nil {
			return b
		}
		for _, k := range p.kids {
			if k == a || k.ls.Display == layout.DisplayNone || k.pcs == nil || k.space != doc || k.flt != nil {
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

// headsAt returns the bands of the headers a page that starts at top
// repeats: those of the tables whose body goes on past top after their
// header, outermost first.
func (g *pageGeom) headsAt(top float32) []pageBand {
	var out []pageBand
	for _, rg := range g.groups {
		if rg.repeat && !rg.foot && rg.r.Y1 <= top+printEps && top < rg.bodyAt-printEps {
			out = append(out, rg.band)
		}
	}
	slices.SortFunc(out, func(a, b pageBand) int { return cmpf(a.y0, b.y0) })
	return out
}

// feetBefore returns the footers a page from top that could end at limit
// keeps room for: those of the tables whose body starts before limit and
// that do not end by it (their footer is not on the page).
func (g *pageGeom) feetBefore(top, limit float32) []*rowGroup {
	var out []*rowGroup
	for _, rg := range g.groups {
		if rg.repeat && rg.foot && rg.bodyAt < limit-printEps && rg.r.Y0 > top+printEps && rg.r.Y1 > limit+printEps {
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
	slices.SortFunc(out, func(a, b pageBand) int { return cmpf(a.y0, b.y0) })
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

// pageWalk collects the geometry of bx and its subtree for pagination:
// the boxes of the document (in its scroll space doc; fixed boxes, the
// content of scroll containers and floating elements are not), their
// edges and break values, and the atoms. It returns the index of bx in
// g.boxes, -1 when bx is not in the document.
func (t *Tree) pageWalk(g *pageGeom, bx *Box, doc *scroller) int {
	if bx.ls.Display == layout.DisplayNone || bx.pcs == nil {
		return -1
	}
	root := bx == t.rootBox
	if !root && (bx.space != doc || bx.flt != nil) {
		return -1
	}
	cs, r := bx.cs, bx.u
	l := bx.ld.Layout()
	c := contentRect(r, l)
	at := len(g.boxes)
	g.boxes = append(g.boxes, pageBox{bx: bx, y0: r.Y0, y1: r.Y1, root: root, c1: c.Y1, mb: l.Margin.Bottom, last: c.Y0, kidEnd: c.Y0})
	defer func() { g.boxes[at].next = len(g.boxes) }()
	if !root {
		if ge := rowGroupOf(bx); ge != nil {
			g.addGroup(ge, bx)
		}
		g.bottoms = append(g.bottoms, r.Y1)
		if cs.BreakBefore != style.BreakAuto {
			g.marks = append(g.marks, breakMark{y: r.Y0, b: cs.BreakBefore})
		}
		if cs.BreakAfter != style.BreakAuto {
			g.marks = append(g.marks, breakMark{y: r.Y1, b: cs.BreakAfter, after: true})
		}
		if cs.BreakInside == style.BreakAvoid && r.Y1 > r.Y0 {
			g.inside = append(g.inside, ySpan{r.Y0, r.Y1})
		}
		if bx.mode == modeImage || bx.mode == modeField || bx.scr != nil && bx.scr.chunked ||
			!bx.pcs.Transform.IsIdentity() || bx.mode == modeContainer && len(bx.kids) == 0 {
			// Replaced content, a scroll container that prints what it
			// shows, a transformed box, an empty box (a rule, a bar, a
			// swatch): monolithic.
			g.atom(r.Y0, r.Y1)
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
			g.atom(y0, y0+ln.Height)
			lines = append(lines, ySpan{y0, y0 + ln.Height})
			if i > 0 && (i < printOrphans || n-i < printWidows) {
				g.marks = append(g.marks, breakMark{y: y0, b: style.BreakAvoid, line: true})
			}
		}
		b := &g.boxes[at]
		b.kids = lines
		for _, ln := range lines {
			b.last, b.kidEnd = max(b.last, ln.y1), max(b.kidEnd, ln.y1)
		}
		return at
	}
	var kids []ySpan
	last, kidEnd := c.Y0, c.Y0
	for _, k := range bx.kids {
		if i := t.pageWalk(g, k, doc); i >= 0 {
			kb := &g.boxes[i]
			kids = append(kids, ySpan{kb.y0, kb.y1})
			last, kidEnd = max(last, kb.y1), max(kidEnd, kb.y1+kb.mb)
		}
	}
	b := &g.boxes[at]
	b.kids, b.last, b.kidEnd = kids, last, kidEnd
	return at
}

// addGroup adds bx, a box of the row group of element ge, to the group.
func (g *pageGeom) addGroup(ge *Element, bx *Box) {
	rg := g.byEl[ge]
	if rg == nil {
		if g.byEl == nil {
			g.byEl = map[*Element]*rowGroup{}
		}
		rg = &rowGroup{el: ge, foot: ge.box.cs.TableGroup == style.TableFooterGroup, r: bx.u, table: bx.parent}
		g.byEl[ge] = rg
		g.groups = append(g.groups, rg)
		return
	}
	rg.r = rg.r.Union(bx.u)
	if rg.table != bx.parent {
		rg.table = nil // rows in different boxes: not a table's group
	}
}

// spans reports whether box b goes on across y.
func (b *pageBox) spans(y float32) bool { return b.y0 < y-printEps && b.y1 > y+printEps }

// trailing reports whether y is in the empty space at the end of a box
// (every child of it ends before y), and where the first such space ends:
// the end of the box's content box (a page that ends in it can end as late
// as there), and of its border box.
// perf: linear in the boxes, once or twice per page.
func (g *pageGeom) trailing(y float32) (content, border float32, ok bool) {
	content, border = float32(math.Inf(1)), float32(math.Inf(1))
	for i := range g.boxes {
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

// canEnd reports whether a page whose end is at limit may end at y: no
// box goes on past y with only its bottom padding and border left, or its
// last child's bottom margin (they stay with its content). y may be after
// the last child of a box that goes on past it only when the box goes on
// past the page's end and y is in the empty space of its content box
// after the child (a height of its own): the box is cut there, its padding
// and border go on whole.
// perf: linear in the boxes; called for the few places a page may end.
func (g *pageGeom) canEnd(y, limit float32) bool {
	for i := range g.boxes {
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

// pick returns the gap of gaps (those that fit the page whose end is at
// limit, in order; with forced, the last one is a forced break) the page
// ends in, and where (endIn): the forced one, else the last one that
// nothing avoids, else the last avoided one, among those with a place to
// end. When none has one, the forced one, else the last one nothing
// avoids, else the last avoided one ends after its last box (looseEnd: a
// box's bottom padding goes on to the next page, which is better than a
// hard cut through a line). -1 when gaps is empty.
// perf: tries gaps from the last; each try is linear in the boxes.
func (g *pageGeom) pick(gaps []gap, forced bool, limit float32) (int, float32) {
	if len(gaps) == 0 {
		return -1, 0
	}
	if forced {
		last := len(gaps) - 1
		if y, ok := g.endIn(gaps[last], limit); ok {
			return last, y
		}
		return last, g.looseEnd(gaps[last], limit)
	}
	for _, avoid := range [2]bool{false, true} {
		for i := len(gaps) - 1; i >= 0; i-- {
			if gaps[i].avoid != avoid {
				continue
			}
			if y, ok := g.endIn(gaps[i], limit); ok {
				return i, y
			}
		}
	}
	for _, avoid := range [2]bool{false, true} {
		for i := len(gaps) - 1; i >= 0; i-- {
			if gaps[i].avoid == avoid {
				return i, g.looseEnd(gaps[i], limit)
			}
		}
	}
	return -1, 0
}

// endIn returns the last place in gap gp, up to limit (the page's end),
// where the page can end (canEnd): after the last box that ends there, or
// at the page's end in the empty space after the content of a box that
// goes on past it, up to its content box's end; false when there is none.
func (g *pageGeom) endIn(gp gap, limit float32) (float32, bool) {
	hi := min(gp.g1, limit)
	j, _ := slices.BinarySearch(g.bottoms, hi+printEps)
	for {
		y := gp.g0
		if j > 0 && g.bottoms[j-1] >= gp.g0 {
			y = min(g.bottoms[j-1], hi)
		}
		if g.canEnd(y, limit) {
			if c, _, ok := g.trailing(y); ok {
				if e := min(hi, c); e > y && g.canEnd(e, limit) {
					return e, true
				}
			}
			return y, true
		}
		if y <= gp.g0 {
			return 0, false
		}
		// The edge before: past the bottoms at y.
		for j > 0 && g.bottoms[j-1] >= y-printEps {
			j--
		}
	}
}

// looseEnd returns where a page ends in gap gp when no gap that fits it has
// a place to end (endIn): after the last box that ends in the gap, or at
// the page's end in the empty space at the end of a box that goes on past
// it, its bottom padding and border included.
func (g *pageGeom) looseEnd(gp gap, limit float32) float32 {
	hi := min(gp.g1, limit)
	end := g.lastEdge(g.bottoms, gp.g0, hi)
	if _, y, ok := g.trailing(end); ok {
		end = max(end, min(hi, y))
	}
	return end
}

// resume returns where the page after a break at y starts: at y when a box
// goes on past it with empty space (what is left of its height, or its
// bottom padding), else at the first box that starts after it (the margins
// between are dropped), at most g1, the end of the gap.
func (g *pageGeom) resume(y, g1 float32) float32 {
	if _, _, ok := g.trailing(y); ok {
		return y
	}
	next := g1
	for i := range g.boxes {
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

// fragments returns the boxes split at y, the end of a page with room
// below it, whose fragments reach below y, in tree order (see "Painting"
// at the top of print.go): a box whose content goes on past y (a child or
// a line of it ends after y) fills the room, and so may its children split
// at y; a box whose content ends by y fills it as far as its content box
// goes. Monolithic boxes, cut only by a hard cut, are not.
// perf: linear in the children of the boxes split at y, once per page.
func (g *pageGeom) fragments(y, room float32) []pageFrag {
	if !(room > printEps) || len(g.boxes) == 0 {
		return nil
	}
	var out []pageFrag
	var kids func(i int)
	kids = func(i int) {
		for j := i + 1; j < g.boxes[i].next; j = g.boxes[j].next {
			b := &g.boxes[j]
			if b.atom || !b.spans(y) {
				continue
			}
			on := slices.ContainsFunc(b.kids, func(k ySpan) bool { return k.y1 > y+printEps })
			grow := room
			if !on {
				if grow = min(room, b.c1-y); !(grow > printEps) {
					continue // its content box ends at y: its padding goes on
				}
			}
			at := len(out)
			out = append(out, pageFrag{bx: b.bx, grow: grow})
			if on {
				kids(j)
			}
			out[at].next = len(out)
		}
	}
	kids(0)
	return out
}

// fragmentList paints the fragments of the boxes split at the end of page
// c below it (c.frags), in the document's coordinates; nil for none. Each
// box is painted as in the document, its bottom edge moved past the page's
// end (its fragment has no bottom border, padding or corners: slice), with
// its effects (opacity, filters, clip path, mask) and outline, its overflow
// clip around its children's fragments, and clipped to its fragment.
func (t *Tree) fragmentList(c *pageCut) *gfx.DisplayList {
	if len(c.frags) == 0 {
		return nil
	}
	const far = 1 << 24
	p := painter{t: t, b: gfx.NewBuilder(), scale: float64(t.scale), page: c.page + 1}
	var paint func(i int) int
	paint = func(i int) int {
		f := &c.frags[i]
		bx := f.bx
		u := bx.u
		// Every painting step reads the box's rect (painter.rect): moved
		// for this pass only.
		bx.u.Y1 += c.room
		pops := p.pushEffects(bx)
		short := f.grow < c.room-printEps
		if short {
			p.b.PushClipRect(gfx.Rect{X0: -far, Y0: -far, X1: far, Y1: c.end + f.grow})
		}
		p.paintSelf(bx)
		if j := i + 1; j < f.next {
			clipped := clipsOverflow(bx.pcs) && p.pushOverflowClip(bx)
			for j < f.next {
				j = paint(j)
			}
			if clipped {
				p.b.PopClip()
			}
		}
		p.paintOutline(bx)
		if short {
			p.b.PopClip()
		}
		p.popEffects(pops)
		bx.u = u
		return f.next
	}
	for i := 0; i < len(c.frags); {
		i = paint(i)
	}
	return p.b.Finish()
}

// stitch is a box split across pages whose background image layers
// (gradients, images) are positioned in its fragments stitched together,
// as Chromium paints a box with box-decoration-break: slice: h is the sum
// of the heights of its fragments (each to where it ends on its page, the
// room it fills below the page's part included), parts its fragments in
// page order.
type stitch struct {
	bx    *Box
	h     float32
	parts []stitchPart
}

// stitchPart is the fragment of a stitched box on page page: the part of
// the document it shows there, [y0, y1), and where the top of the stitched
// box is in the document on that page (y0 less the heights of the
// fragments before it).
type stitchPart struct {
	page        int
	y0, y1, top float32
}

// stitches returns the boxes split across the pages of cuts whose
// backgrounds have image layers, with their fragments (nil for none).
// Monolithic boxes are not split: a hard cut slices them as laid out.
// perf: linear in the boxes, and in the pages and fragments of each box
// with a background image.
func (g *pageGeom) stitches(cuts []pageCut) map[*Box]*stitch {
	if len(cuts) < 2 {
		return nil
	}
	var out map[*Box]*stitch
	for i := range g.boxes {
		b := &g.boxes[i]
		if b.root || b.atom || len(b.bx.pcs.Backgrounds) == 0 || !(b.y1 > b.y0) {
			continue
		}
		// The first page that ends after the box's top.
		k, _ := slices.BinarySearchFunc(cuts, b.y0, func(c pageCut, y float32) int {
			if c.end > y+printEps {
				return 1
			}
			return -1
		})
		var st *stitch
		for ; k < len(cuts) && (st == nil || cuts[k].top < b.y1-printEps); k++ {
			c := &cuts[k]
			y0, y1 := max(b.y0, c.top), min(b.y1, c.end)
			h := max(y1-y0, 0)
			for _, f := range c.frags {
				if f.bx == b.bx {
					h += f.grow
					break
				}
			}
			if st == nil {
				if b.y1 <= c.end+printEps {
					break // whole on its page
				}
				st = &stitch{bx: b.bx}
			}
			st.parts = append(st.parts, stitchPart{page: k, y0: y0, y1: y1, top: y0 - st.h})
			st.h += h
		}
		if st == nil || len(st.parts) < 2 {
			continue
		}
		if out == nil {
			out = map[*Box]*stitch{}
		}
		out[b.bx] = st
	}
	return out
}

// atom adds what a page must not cut, unless it has no height.
func (g *pageGeom) atom(y0, y1 float32) {
	if y1-y0 > printEps {
		g.atoms = append(g.atoms, ySpan{y0, y1})
	}
}

// gaps returns the gaps between the atoms (sorted), in order, after the
// first one (a break before everything would leave a page empty) and up to
// the end of the document, with what their break values ask.
func (g *pageGeom) gaps(docEnd float32) []gap {
	atoms := g.atoms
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
	if docEnd > end+printEps {
		out = append(out, gap{g0: end, g1: docEnd})
	}
	for _, m := range g.marks {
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
	// perf: gaps times break-inside boxes; a sweep would be linear.
	for _, s := range g.inside {
		for i := range out {
			if gp := &out[i]; gp.g0 > s.y0+printEps && gp.g1 < s.y1-printEps {
				gp.avoid = true
			}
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
func (g *pageGeom) lastEdge(edges []float32, lo, hi float32) float32 {
	i, _ := slices.BinarySearch(edges, hi+printEps)
	if i > 0 && edges[i-1] >= lo {
		return min(edges[i-1], hi)
	}
	return lo
}

func cmpf(a, b float32) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
