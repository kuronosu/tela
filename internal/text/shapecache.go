package text

import (
	"encoding/binary"

	"github.com/go-text/typesetting/harfbuzz"
	"github.com/go-text/typesetting/language"
	"github.com/kuronosu/tela/internal/gfx"
)

// runGlyph is a glyph of a shaped run, in font units (y grows upward),
// with the index in the run of the first rune of its HarfBuzz cluster.
type runGlyph struct {
	id          gfx.GlyphID
	cluster     int32
	adv, dx, dy int32
}

// The cache of shaped runs. A run is the text of one item (one face,
// script, language, direction and set of features), never a word of it:
// fonts kern and substitute across spaces (Inter's contextual alternates
// look at both sides of one), so a word does not shape alone as it does in
// its text, and a run does, given everything HarfBuzz reads of it. That is
// the key: the runes, the context around them it takes, and whether the
// text starts or ends with the run. The rows of a list repeat their
// labels, badges and dates, and a page that comes back repeats its texts.
//
// It holds runs of up to maxCachedRun runes in two generations of
// maxCachedRuns each: a full young generation replaces the old one, and a
// run found in the old one moves to the young. So at most 2*maxCachedRuns
// runs live here, about 1 MB of labels and 4 MB at the very worst, whether
// or not a text on the screen uses them.
const (
	maxCachedRun  = 64
	maxCachedRuns = 1024
)

// shapeContext is how many runes around a run HarfBuzz reads
// (harfbuzz.Buffer's contextLength).
const shapeContext = 5

type shapeKey struct {
	face   *Face
	script language.Script
	lang   language.Language
	rtl    bool
	// text is the variable part (appendShapeText).
	text string
}

// shapeRuns is the cache; guarded by shapeMu, like the scratch slices.
var (
	shapeRuns    struct{ young, old map[shapeKey][]runGlyph }
	shapeKeyBuf  []byte
	shapeScratch []runGlyph
)

// appendShapeText appends the part of the key of the run of n runes at off
// in ctx that varies in length: the features, the runes of the run and its
// context, each with its length before it.
func appendShapeText(b []byte, ctx []rune, off, n int, features []harfbuzz.Feature) []byte {
	b = binary.AppendUvarint(b, uint64(len(features)))
	for _, f := range features { // all of them over the whole run (styleFeatures)
		b = binary.AppendUvarint(b, uint64(f.Tag))
		b = binary.AppendUvarint(b, uint64(f.Value))
	}
	pre, post := max(off-shapeContext, 0), min(off+n+shapeContext, len(ctx))
	// The lengths of the context tell the start and the end of the text.
	b = append(b, byte(off-pre), byte(post-off-n))
	for _, r := range ctx[pre:post] {
		b = binary.AppendUvarint(b, uint64(uint32(r)))
	}
	return b
}

// shapeCached returns the glyphs of the n runes at off in ctx, shaped with
// face f as an item of the direction and script given and of style si,
// from the cache when it has them. They are valid until the next call and
// must not be written. shapeMu must be held.
func shapeCached(f *Face, ctx []rune, off, n int, rtl bool, script language.Script, si *styleInfo) []runGlyph {
	if n > maxCachedRun {
		shapeScratch = shapeGlyphs(shapeScratch[:0], f, ctx, off, n, rtl, script, si)
		return shapeScratch
	}
	c := &shapeRuns
	shapeKeyBuf = appendShapeText(shapeKeyBuf[:0], ctx, off, n, si.features)
	if g, ok := c.young[shapeKey{f, script, si.lang, rtl, string(shapeKeyBuf)}]; ok {
		return g
	}
	key := shapeKey{f, script, si.lang, rtl, string(shapeKeyBuf)}
	g, ok := c.old[key]
	if !ok {
		shapeScratch = shapeGlyphs(shapeScratch[:0], f, ctx, off, n, rtl, script, si)
		g = append(make([]runGlyph, 0, len(shapeScratch)), shapeScratch...)
	}
	if c.young == nil || len(c.young) >= maxCachedRuns {
		c.young, c.old = make(map[shapeKey][]runGlyph), c.young
	}
	c.young[key] = g
	return g
}

// shapeGlyphs shapes with HarfBuzz and appends the glyphs to dst.
func shapeGlyphs(dst []runGlyph, f *Face, ctx []rune, off, n int, rtl bool, script language.Script, si *styleInfo) []runGlyph {
	shapeCalls.Add(1)
	if shapeBuf == nil {
		shapeBuf = harfbuzz.NewBuffer()
	}
	hb := f.hbFontFor(script)
	buf := shapeBuf
	buf.Clear()
	buf.Props.Direction = harfbuzz.LeftToRight
	if rtl {
		buf.Props.Direction = harfbuzz.RightToLeft
	}
	buf.Props.Script = script
	buf.Props.Language = si.lang
	if off == 0 {
		buf.Flags |= harfbuzz.Bot
	}
	if off+n == len(ctx) {
		buf.Flags |= harfbuzz.Eot
	}
	buf.AddRunes(ctx, off, n)
	buf.Shape(hb, si.features)

	// The nominal advances come from Face.Advance, which is fusion-safe;
	// HarfBuzz's own (go-text's float32 HVAR code) can round differently
	// on another architecture.
	for k := range buf.Info {
		in, p := &buf.Info[k], &buf.Pos[k]
		adv := p.XAdvance
		if adv != 0 {
			adv += f.advanceUnits(gfx.GlyphID(in.Glyph)) - hb.GlyphHAdvance(in.Glyph)
		}
		dst = append(dst, runGlyph{id: gfx.GlyphID(in.Glyph), cluster: int32(in.Cluster - off), adv: adv, dx: p.XOffset, dy: p.YOffset})
	}
	return dst
}
