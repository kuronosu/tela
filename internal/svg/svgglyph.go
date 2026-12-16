package svg

import (
	"strconv"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/text"
)

// OpenType SVG glyphs: package text draws the SVG glyphs of color fonts
// through this renderer (ADR-321). The glyph is the element with the id
// "glyph<id>" of the document; its units are font units, y down, from the
// glyph's origin on the baseline, scaled here to the em. A glyph that is
// the root svg element draws the whole document, without the root's
// viewport.

func init() { text.RegisterSVGGlyphRenderer(drawSVGGlyph) }

func drawSVGGlyph(doc []byte, glyph gfx.GlyphID, upem int, fg gfx.Color) *gfx.DisplayList {
	if upem <= 0 {
		return nil
	}
	// perf: the document is decoded for every glyph and color drawn; the
	// rasterizers cache the glyphs they draw.
	root, err := decode(doc)
	if err != nil {
		return nil
	}
	c := &conv{ids: map[string]*element{}, active: map[*element]bool{}, defaultRootColor: gfx.Black, m: gfx.Identity, page: float64(upem) * float64(upem)}
	indexIDs(root, c.ids)
	e := c.ids["glyph"+strconv.Itoa(int(glyph))]
	if e == nil {
		return nil
	}
	init := initialStyle()
	st := cascade(declsOf(root), &init, true)
	root.styled = &st
	u := float32(upem)
	vp := viewport{u, u}
	c.rootVP = vp
	var n node
	var ok bool
	if e == root {
		n, ok = c.convertRoot(root, &st, vp)
	} else {
		n, ok = c.convert(e, c.styleOf(e.parent), vp)
	}
	if !ok || c.err != nil {
		return nil
	}
	b := gfx.NewBuilder()
	b.PushTransform(gfx.Scale(1/u, 1/u))
	dr := drawer{b: b, opts: &Options{CurrentColor: fg}, rc: fg, defaultRC: gfx.Black}
	dr.node(&n)
	b.PopTransform()
	return b.Finish()
}
