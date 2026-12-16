// Package pdf writes display lists as vector PDF documents (ADR-324).
//
// A Writer turns each page, a *gfx.DisplayList with a page size in points
// and the mapping of the list's logical pixels to it, into PDF 1.7 content:
// shapes, clips, transforms and solid paints are PDF paths and colors;
// linear, radial and focal gradients are shadings (stitched sampled
// functions that hold the rasterizer's own color ramps, so Oklab
// interpolation, extended sRGB stops and reflect or repeat spreads come
// out as Tela paints them; conic gradients are triangle meshes); tiled
// images are tiling patterns; layers are isolated transparency groups with
// their opacity, PDF's blend modes and soft masks (alpha or luminosity);
// images are Flate-compressed with their alpha as a soft mask; and glyph
// runs are text, in TrueType fonts the Writer builds from the glyphs'
// outlines (subsets, CIDFontType2 with Identity-H, a ToUnicode map from the
// runs' Text), so it can be selected and searched.
//
// What PDF cannot express is rasterized with package raster at
// Options.RasterDPI, over the smallest region it covers, and placed as an
// image under the clip that is current there: layers with filters (blur,
// drop shadow, color matrix), backdrop filters, blurred shadows, layers
// whose blend mode PDF lacks (plus-lighter and the Porter-Duff operators),
// and gradients whose spread would need too many repetitions. See ADR-324
// for the exact rules and their limits.
//
// The output is deterministic: the same pages and options give the same
// bytes (no dates, no random IDs; float code is fusion-safe, ADR-041).
package pdf

import (
	"errors"
	"fmt"
	"io"
	"math"

	"github.com/kuronosu/tela/internal/gfx"
)

// Page sizes in points (1/72 inch), portrait.
var (
	A4     = gfx.Size{W: 595.2756, H: 841.8898}
	Letter = gfx.Size{W: 612, H: 792}
)

// DefaultRasterDPI is the resolution of rasterized fallbacks when
// Options.RasterDPI is 0.
const DefaultRasterDPI = 192

// Options configures a document.
type Options struct {
	// Title, Author, Subject, Keywords and Creator go into the document
	// information dictionary when not empty. The producer is "Tela".
	Title, Author, Subject, Keywords, Creator string
	// RasterDPI is the resolution, in dots per inch of the printed page,
	// at which the effects PDF cannot express are rasterized. 0 means
	// DefaultRasterDPI; values are clamped to [36, 1200].
	RasterDPI float32
}

// Page is one page of a document.
type Page struct {
	// Size is the size of the page in points, for example A4.
	Size gfx.Size
	// Transform maps the root space of List (logical pixels, y down) to
	// the page, in points from its top-left corner with y down. The zero
	// value means gfx.Scale(0.75, 0.75): 96 logical pixels per inch, as
	// CSS's px.
	Transform gfx.Affine
	// List is what the page shows; nil gives an empty page. Only the part
	// of it that falls on the page is written.
	List *gfx.DisplayList
}

// Writer writes a PDF document to an io.Writer, a page at a time. Pages
// are written as they are added; the fonts, the page tree and the
// cross-reference table are written by Close. It is not safe for
// concurrent use.
type Writer struct {
	o      objects
	opts   Options
	dpi    float64
	pages  []int
	pageTo int // the object number of the page tree
	closed bool
	err    error

	gstates  map[string]int
	images   map[imageKey]int
	fonts    []*font
	fontOf   map[uint64]*font
	glyphFms map[glyphFormKey]int
}

// New returns a Writer that writes a document to w. Nothing is written
// before the first AddPage or Close.
func New(w io.Writer, opts Options) *Writer {
	dpi := float64(opts.RasterDPI)
	switch {
	case dpi == 0 || dpi != dpi:
		dpi = DefaultRasterDPI
	case dpi < 36:
		dpi = 36
	case dpi > 1200:
		dpi = 1200
	}
	pw := &Writer{
		o:        objects{w: w},
		opts:     opts,
		dpi:      dpi,
		gstates:  map[string]int{},
		images:   map[imageKey]int{},
		fontOf:   map[uint64]*font{},
		glyphFms: map[glyphFormKey]int{},
	}
	return pw
}

// ErrClosed is returned by AddPage and Close after Close.
var ErrClosed = errors.New("pdf: the document is closed")

func (w *Writer) start() {
	if w.pageTo != 0 {
		return
	}
	// The binary comment tells transports that the file is binary.
	w.o.write([]byte("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n"))
	w.pageTo = w.o.alloc()
}

// AddPage writes a page. It returns the error of the underlying writer,
// if any, or an error for a page size that is not positive and finite.
func (w *Writer) AddPage(p Page) error {
	if w.closed {
		return ErrClosed
	}
	if w.err != nil {
		return w.err
	}
	if !(p.Size.W > 0 && p.Size.H > 0) || math.IsInf(float64(p.Size.W), 0) || math.IsInf(float64(p.Size.H), 0) {
		return fmt.Errorf("pdf: page size %vx%v points: a page needs a positive, finite width and height", p.Size.W, p.Size.H)
	}
	t := p.Transform
	if t == (gfx.Affine{}) {
		t = gfx.Scale(0.75, 0.75)
	}
	if !t.IsFinite() || t.Det() == 0 {
		return fmt.Errorf("pdf: page transform %v is singular or not finite", t)
	}
	w.start()
	num, content := w.o.alloc(), w.o.alloc()
	// The page's default space has y up from the bottom-left corner.
	pageCM := gfx.Affine{1, 0, 0, -1, 0, p.Size.H}.Mul(t)
	inv, _ := t.Invert()
	area := inv.TransformRect(gfx.Rect{X1: p.Size.W, Y1: p.Size.H})
	pg := &pageInfo{area: area, scale: float64(t.MaxScale()) * w.dpi / 72}
	pt := newPainter(w, pg, p.List, gfx.Identity, pageCM)
	pt.cull = true
	pt.b = appendCM(pt.b, pageCM)
	if p.List != nil {
		pt.run(0, p.List.Len())
	}
	w.o.stream(content, nil, pt.b, false)
	var d []byte
	d = append(d, "<</Type/Page/Parent "...)
	d = appendRef(d, w.pageTo)
	d = append(d, "/MediaBox["...)
	d = appendNums(d, 0, 0, float64(p.Size.W), float64(p.Size.H))
	d = append(d, "]/Contents "...)
	d = appendRef(d, content)
	d = append(d, "/Resources"...)
	d = pt.res.appendDict(d)
	d = append(d, "/Group<</Type/Group/S/Transparency/CS/DeviceRGB>>>>"...)
	w.o.obj(num, d)
	w.pages = append(w.pages, num)
	w.err = w.o.err
	return w.err
}

// Close writes the fonts, the page tree, the document catalog and
// information and the cross-reference table. A document without pages
// gets one empty A4 page (a PDF needs one). Close does not close the
// underlying writer.
func (w *Writer) Close() error {
	if w.closed {
		return ErrClosed
	}
	if w.err == nil && len(w.pages) == 0 {
		w.AddPage(Page{Size: A4})
	}
	w.closed = true
	if w.err != nil {
		return w.err
	}
	for _, f := range w.fonts {
		f.write(w)
	}
	var d []byte
	d = append(d, "<</Type/Pages/Kids["...)
	for i, p := range w.pages {
		if i > 0 {
			d = append(d, ' ')
		}
		d = appendRef(d, p)
	}
	d = fmt.Appendf(d, "]/Count %d>>", len(w.pages))
	w.o.obj(w.pageTo, d)

	cat := w.o.alloc()
	w.o.obj(cat, fmt.Appendf(nil, "<</Type/Catalog/Pages %d 0 R>>", w.pageTo))
	info := w.o.alloc()
	d = append(d[:0], "<</Producer(Tela)"...)
	for _, kv := range [...]struct{ k, v string }{
		{"Title", w.opts.Title}, {"Author", w.opts.Author}, {"Subject", w.opts.Subject},
		{"Keywords", w.opts.Keywords}, {"Creator", w.opts.Creator},
	} {
		if kv.v != "" {
			d = appendName(d, kv.k)
			d = appendText(d, kv.v)
		}
	}
	d = append(d, ">>"...)
	w.o.obj(info, d)
	w.o.xref(cat, info)
	w.err = w.o.err
	return w.err
}

// pageInfo is what the painters of a page share: the page's area in root
// space (logical pixels) and the device pixels per logical pixel of its
// rasterized fallbacks.
type pageInfo struct {
	area  gfx.Rect
	scale float64
	tiles map[tileKey]int // the patterns written for list patterns
}

// tileKey identifies the tiling pattern of a list pattern: its tile and
// where it is drawn.
type tileKey struct {
	tile      *gfx.Tile
	base, def gfx.Affine
	depth     int
}

// resources lists the named resources a content stream uses. Every
// resource is named after its object number (ExtGState /G12, XObject /X7,
// pattern /P9, font /F3, shading /S4), so names never collide and any
// stream can use any of them.
type resources struct {
	kinds [5][]int
}

const (
	resGS = iota
	resXObject
	resPattern
	resFont
	resShading
)

var resNames = [5]struct{ dict, prefix string }{
	{"ExtGState", "G"}, {"XObject", "X"}, {"Pattern", "P"}, {"Font", "F"}, {"Shading", "S"},
}

// use adds the object num as a resource of the kind and returns its name
// (without the slash).
func (r *resources) use(kind, num int) string {
	l := r.kinds[kind]
	found := false
	for _, n := range l {
		if n == num {
			found = true
			break
		}
	}
	if !found {
		r.kinds[kind] = append(l, num)
	}
	return fmt.Sprintf("%s%d", resNames[kind].prefix, num)
}

func (r *resources) appendDict(d []byte) []byte {
	d = append(d, "<<"...)
	for k, l := range r.kinds {
		if len(l) == 0 {
			continue
		}
		d = appendName(d, resNames[k].dict)
		d = append(d, "<<"...)
		for _, n := range l {
			d = fmt.Appendf(d, "/%s%d %d 0 R", resNames[k].prefix, n, n)
		}
		d = append(d, ">>"...)
	}
	return append(d, ">>"...)
}

// gstate returns the ExtGState object with the given entries (without
// << >>), one object per distinct dictionary.
func (w *Writer) gstate(entries string) int {
	if n, ok := w.gstates[entries]; ok {
		return n
	}
	n := w.o.alloc()
	w.o.obj(n, []byte("<<"+entries+">>"))
	w.gstates[entries] = n
	return n
}
