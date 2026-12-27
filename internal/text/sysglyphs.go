package text

import (
	"image"
	"sync"

	"github.com/kuronosu/tela/internal/gfx"
)

// systemGlyphs draws the glyphs of one font file with the system's own text
// renderer: for the color images that only the system can read, which are
// those of an iPhone's emoji (sbix images of the type 'emjc', undocumented;
// ADR-455). It is safe for concurrent use.
type systemGlyphs interface {
	// Box returns the rectangle that glyph g covers at ppem pixels per em,
	// relative to the pen position with y down, or an empty one if it draws
	// nothing.
	Box(g, ppem uint16) image.Rectangle
	// Draw returns the premultiplied RGBA pixels of box, rows from the top,
	// or nil.
	Draw(g, ppem uint16, box image.Rectangle) []byte
}

// systemGlyph returns the image that the system draws, in a strike of ppem,
// for glyph g of a system font (file and index), whose image data Tela does
// not read. It is nil where the system draws none: a program for a desktop
// carries nothing of this file.
var systemGlyph func(file string, index int, g, ppem uint16, data []byte) (strikeGlyph, bool)

// useSystemGlyphs sets systemGlyph to draw with the fonts that open returns,
// or nil. A font stays open: the system's are few, and used until the end.
func useSystemGlyphs(open func(file string, index int) systemGlyphs) {
	var mu sync.Mutex
	fonts := map[entryKey]systemGlyphs{}
	systemGlyph = func(file string, index int, g, ppem uint16, data []byte) (strikeGlyph, bool) {
		if file == "" || len(data) == 0 {
			return strikeGlyph{}, false
		}
		mu.Lock()
		k := entryKey{file, index}
		s, ok := fonts[k]
		if !ok {
			s = open(file, index)
			fonts[k] = s
		}
		mu.Unlock()
		if s == nil {
			return strikeGlyph{}, false
		}
		box := s.Box(g, ppem)
		// A glyph is about an em: anything far larger is not one.
		if limit := 8 * int(ppem); box.Empty() || box.Dx() > limit || box.Dy() > limit {
			return strikeGlyph{}, false
		}
		w, h := box.Dx(), box.Dy()
		draw := func() *gfx.Image {
			if pix := s.Draw(g, ppem, box); len(pix) == 4*w*h {
				return gfx.NewImagePremul(w, h, pix)
			}
			return nil
		}
		return strikeGlyph{data: data, draw: draw, left: box.Min.X, top: box.Min.Y, w: w, h: h}, true
	}
}
