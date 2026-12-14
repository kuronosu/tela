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
// page's end when that is in the empty space at the end of a box that
// goes on (what is left of its height); the next page starts there, or at
// the first box that starts after the cut: the margins between boxes at a
// break are dropped, as CSS truncates them.
//
// Each page takes, among the gaps that fit it, the first one with a forced
// break (break-before-page on a box that starts at the gap, or a first
// child that does; break-after-page on one that ends there), else the
// last one that nothing avoids, else the last one avoided, else a hard cut
// at the page's end (a box taller than a page is cut where it must).
// Avoided gaps: those at a box with break-before-avoid or
// break-after-avoid, those inside a box with break-inside-avoid, and those
// that would leave fewer than two lines of a paragraph on a page (CSS's
// default orphans and widows, 2). A forced break with nothing before it on
// the page, or nothing after it in the document, is ignored, so no page is
// empty. The last page ends where the document does: at the end of a
// page's content area when the document is shorter.
//
// # Painting
//
// A page is the frame composed with the root's content moved up by the
// page's top (the compositor's offset of the root's scroll space, as a
// scroll does) and clipped to the part of the document the page shows:
// backgrounds and borders of a box split across pages are cut at the
// break, as CSS's box-decoration-break: slice. What is not in the root's
// content, fixed boxes (and anything in them), is on every page where it
// is in the viewport, as browsers print it; the root's own decorations
// (its background is the canvas, which covers the whole paper) are too.
// The list of a page is in the paper's logical pixels: the content area
// is placed at the margins, scaled by the zoom.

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
	limit := opts.AsyncLimit
	if limit <= 0 {
		limit = DefaultAsyncWait
	}
	t.AwaitAsync(limit)
	cuts := t.pageCuts()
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
	return pages, nil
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
		doc.soff = gfx.Point{Y: c.top}
	}
	t.pr.h = c.end - c.top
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

// printClip reports whether the chunk l is the document's content in the
// window's list (the root's content, or a box hoisted from it), which a
// page clips to the part of the document it shows, and that clip
// (composeLayer).
func (t *Tree) printClip(l *layer) (gfx.Rect, bool) {
	if l.parent != nil || !t.inDoc(l.space) {
		return gfx.Rect{}, false
	}
	return gfx.Rect{X0: t.pr.x0, X1: t.pr.x1, Y1: t.pr.h}, true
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

// pageCut is the part of the document a page shows: [top, end).
type pageCut struct{ top, end float32 }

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
}

// pageBox is a box of the document: its vertical extent and those of its
// children in the document (of its lines, for a paragraph).
type pageBox struct {
	y0, y1 float32
	kids   []ySpan
	root   bool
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
		return []pageCut{{0, ph}}
	}
	docEnd := t.viewport.H + doc.max.Y
	var g pageGeom
	t.pageWalk(&g, t.rootBox, doc)
	slices.Sort(g.bottoms)
	slices.SortFunc(g.atoms, func(a, b ySpan) int { return cmpf(a.y0, b.y0) })
	gaps := g.gaps(docEnd)
	var cuts []pageCut
	top := float32(0)
	for {
		limit := top + ph
		// The gaps this page can end at: after something on it, up to
		// its end.
		i0, _ := slices.BinarySearchFunc(gaps, top, func(a gap, y float32) int {
			if a.g0 > y+printEps {
				return 1
			}
			return -1
		})
		forced, ok, avoided := -1, -1, -1
		for i := i0; i < len(gaps) && gaps[i].g0 <= limit+printEps; i++ {
			switch {
			case gaps[i].forced && gaps[i].g1 < docEnd-printEps:
				forced = i // not one with nothing after it
			case gaps[i].avoid:
				avoided = i
			default:
				ok = i
			}
			if forced >= 0 {
				break
			}
		}
		if forced < 0 && docEnd <= limit+printEps {
			cuts = append(cuts, pageCut{top, docEnd})
			break
		}
		choose := forced
		if choose < 0 {
			choose = ok
		}
		if choose < 0 {
			choose = avoided
		}
		end, next := limit, limit // a hard cut: nothing fits
		if choose >= 0 {
			// The page ends after the last box that ends in the gap, or
			// at its end, in the empty space at the end of a box that
			// goes on past it; the next one starts at what comes next.
			gp := gaps[choose]
			hi := min(gp.g1, limit)
			end = g.lastEdge(g.bottoms, gp.g0, hi)
			if y, ok := g.trailing(end); ok {
				end = max(end, min(hi, y))
			}
			next = g.resume(end, gp.g1)
		}
		cuts = append(cuts, pageCut{top, end})
		if !(next > top) || next >= docEnd-printEps {
			break // float precision far down a document; the end
		}
		top = next
	}
	return cuts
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
	at := len(g.boxes)
	g.boxes = append(g.boxes, pageBox{y0: r.Y0, y1: r.Y1, root: root})
	if !root {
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
			return at
		}
	}
	if bx.mode == modeParagraph {
		para := bx.para
		if para == nil || para.lay == nil || para.empty {
			return at
		}
		c := contentRect(r, bx.ld.Layout())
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
		g.boxes[at].kids = lines
		return at
	}
	var kids []ySpan
	for _, k := range bx.kids {
		if i := t.pageWalk(g, k, doc); i >= 0 {
			kids = append(kids, ySpan{g.boxes[i].y0, g.boxes[i].y1})
		}
	}
	g.boxes[at].kids = kids
	return at
}

// spans reports whether box b goes on across y.
func (b *pageBox) spans(y float32) bool { return b.y0 < y-printEps && b.y1 > y+printEps }

// trailing reports whether y is in the empty space at the end of a box
// (every child of it ends before y), and where the first such space ends:
// a page that ends in it can end as late as there.
// perf: linear in the boxes, once per page.
func (g *pageGeom) trailing(y float32) (float32, bool) {
	end, ok := float32(math.Inf(1)), false
	for i := range g.boxes {
		b := &g.boxes[i]
		if b.root || !b.spans(y) {
			continue
		}
		if !slices.ContainsFunc(b.kids, func(k ySpan) bool { return k.y1 > y+printEps }) {
			end, ok = min(end, b.y1), true
		}
	}
	return end, ok
}

// resume returns where the page after a break at y starts: at y when a box
// goes on past it with empty space (its bottom padding, or what is left of
// its height), else at the first box that starts after it (the margins
// between are dropped), at most g1, the end of the gap.
func (g *pageGeom) resume(y, g1 float32) float32 {
	if _, ok := g.trailing(y); ok {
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
