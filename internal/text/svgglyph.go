package text

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"io"
	"sort"
	"sync/atomic"

	"github.com/kuronosu/tela/internal/gfx"
)

// OpenType SVG glyphs (the SVG table): color glyphs that are SVG
// documents. Package text cannot draw SVG (internal/svg is above it,
// ADR-321): internal/svg registers the renderer, so the fonts of every
// program that links it draw their SVG glyphs; without it they draw their
// outlines, as before.

// SVGGlyphRenderer draws the element "glyph<id>" of an OpenType SVG
// document (uncompressed) in em space: the document's units are font
// units (upem to the em), y down, the origin at the glyph's origin on the
// baseline; fg is currentColor. It returns nil when it cannot draw it.
type SVGGlyphRenderer func(doc []byte, glyph gfx.GlyphID, upem int, fg gfx.Color) *gfx.DisplayList

var svgRenderer atomic.Pointer[SVGGlyphRenderer]

// RegisterSVGGlyphRenderer sets the renderer of OpenType SVG glyphs
// (internal/svg calls it from its init).
func RegisterSVGGlyphRenderer(r SVGGlyphRenderer) { svgRenderer.Store(&r) }

func svgGlyphRenderer() SVGGlyphRenderer {
	if r := svgRenderer.Load(); r != nil {
		return *r
	}
	return nil
}

// Limits of the SVG documents of a font: the bytes of one document
// decompressed.
const maxSVGGlyphDoc = 4 << 20

// svgGlyph is the SVG document of a glyph, decompressed, with the bounds
// and the foreground use of its drawing.
type svgGlyph struct {
	doc    []byte
	bounds gfx.Rect
	usesFG bool
}

var notSVG = &svgGlyph{}

// svgDocRecord is a record of the SVG document list.
type svgDocRecord struct {
	first, last uint16
	off, n      uint32
}

// svgDocs parses the document list of the SVG table once.
func (tf *Typeface) svgDocs() []svgDocRecord {
	tf.svgOnce.Do(func() {
		t := tf.svgRaw
		if len(t) < 10 || svgGlyphRenderer() == nil {
			return
		}
		off := binary.BigEndian.Uint32(t[2:])
		if uint64(off)+2 > uint64(len(t)) {
			return
		}
		list := t[off:]
		n := int(binary.BigEndian.Uint16(list))
		if 2+12*n > len(list) {
			return
		}
		recs := make([]svgDocRecord, 0, n)
		for i := 0; i < n; i++ {
			r := list[2+12*i:]
			d := svgDocRecord{binary.BigEndian.Uint16(r), binary.BigEndian.Uint16(r[2:]), binary.BigEndian.Uint32(r[4:]), binary.BigEndian.Uint32(r[8:])}
			if d.first > d.last || uint64(d.off)+uint64(d.n) > uint64(len(list)) {
				continue
			}
			d.off += off // from the start of the table
			recs = append(recs, d)
		}
		sort.Slice(recs, func(i, j int) bool { return recs[i].first < recs[j].first })
		tf.svgRecs = recs
		tf.svgGlyphs = newGlyphSlots[svgGlyph](tf.nGlyphs)
	})
	return tf.svgRecs
}

// hasSVG reports whether the font has SVG glyphs that can be drawn.
func (tf *Typeface) hasSVG() bool { return len(tf.svgDocs()) > 0 }

// svgGlyph returns the SVG glyph g, or nil.
func (f *Face) svgGlyph(g gfx.GlyphID) *svgGlyph {
	tf := f.tf
	recs := tf.svgDocs()
	if len(recs) == 0 {
		return nil
	}
	slot := tf.svgGlyphs.slot(int(g))
	if slot == nil {
		return nil
	}
	s := slot.Load()
	if s == nil {
		s = f.loadSVG(recs, g)
		if !slot.CompareAndSwap(nil, s) {
			s = slot.Load()
		}
	}
	if s == notSVG {
		return nil
	}
	return s
}

func (f *Face) loadSVG(recs []svgDocRecord, g gfx.GlyphID) *svgGlyph {
	i := sort.Search(len(recs), func(i int) bool { return recs[i].last >= uint16(g) })
	if i == len(recs) || uint16(g) < recs[i].first || int(g) > 0xFFFF {
		return notSVG
	}
	r := recs[i]
	doc := f.tf.svgRaw[r.off : r.off+r.n]
	if len(doc) > 2 && doc[0] == 0x1f && doc[1] == 0x8b {
		zr, err := gzip.NewReader(bytes.NewReader(doc))
		if err != nil {
			return notSVG
		}
		d, err := io.ReadAll(io.LimitReader(zr, maxSVGGlyphDoc+1))
		if err != nil || len(d) > maxSVGGlyphDoc {
			return notSVG
		}
		doc = d
	}
	render := svgGlyphRenderer()
	l := render(doc, g, f.tf.upem, gfx.Black)
	if l == nil || l.Len() == 0 {
		return notSVG
	}
	s := &svgGlyph{doc: doc, bounds: l.Bounds()}
	// A document that paints with currentColor draws in the text's color.
	s.usesFG = bytes.Contains(doc, []byte("currentColor"))
	return s
}

// svgList draws the SVG glyph s with the foreground fg.
func (f *Face) svgList(s *svgGlyph, g gfx.GlyphID, fg gfx.Color) *gfx.DisplayList {
	render := svgGlyphRenderer()
	if render == nil {
		return nil
	}
	return render(s.doc, g, f.tf.upem, fg)
}
