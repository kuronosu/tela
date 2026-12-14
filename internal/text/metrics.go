package text

import (
	"encoding/binary"

	"github.com/kuronosu/tela/internal/gfx"
)

// Metrics are the font-wide metrics of a Face, in em units: multiply by the
// font size (or use Scale) to get pixels. Vertical offsets follow the y-down
// em space of the glyphs: positive values are below the baseline.
type Metrics struct {
	// UnitsPerEm is the font's design grid.
	UnitsPerEm int
	// Ascent is the distance from the baseline to the top of the line box
	// (positive, above the baseline), Descent the distance from the
	// baseline to its bottom (positive, below the baseline) and LineGap the
	// extra leading. CSS line-height: normal is Ascent + Descent + LineGap.
	//
	// They come from OS/2 sTypo* when the font sets USE_TYPO_METRICS
	// (fsSelection bit 7), else from hhea, else from OS/2 sTypo*, with the
	// MVAR deltas hasc, hdsc and hlgp: HarfBuzz's rule, which is what
	// Chromium (through Skia and FreeType) and Firefox use on Linux.
	Ascent, Descent, LineGap float32
	// CapHeight and XHeight are the heights of flat capitals and of the
	// lowercase x above the baseline (positive). From OS/2 version 2
	// (with MVAR cpht and xhgt), else measured on the outlines of 'H' and
	// 'x'.
	CapHeight, XHeight float32
	// UnderlineOffset is the y offset of the top of the underline (post
	// table; positive: below the baseline) and UnderlineThickness its
	// thickness. MVAR undo and unds apply.
	UnderlineOffset, UnderlineThickness float32
	// StrikeoutOffset is the y offset of the top of the strikeout line (OS/2;
	// negative: above the baseline) and StrikeoutThickness its thickness.
	// MVAR stro and strs apply.
	StrikeoutOffset, StrikeoutThickness float32
	// AvgCharWidth is the average advance of the font's characters (OS/2
	// xAvgCharWidth; the advance of "0" without an OS/2 table) and
	// MaxCharWidth the width of the font's bounding box (head xMax -
	// xMin): what browsers size text fields with (an input's size, a
	// textarea's cols).
	AvgCharWidth, MaxCharWidth float32
}

// Scale returns m with every length multiplied by size.
func (m Metrics) Scale(size float32) Metrics {
	s := func(v float32) float32 { return v * size }
	return Metrics{
		UnitsPerEm: m.UnitsPerEm,
		Ascent:     s(m.Ascent), Descent: s(m.Descent), LineGap: s(m.LineGap),
		CapHeight: s(m.CapHeight), XHeight: s(m.XHeight),
		UnderlineOffset: s(m.UnderlineOffset), UnderlineThickness: s(m.UnderlineThickness),
		StrikeoutOffset: s(m.StrikeoutOffset), StrikeoutThickness: s(m.StrikeoutThickness),
		AvgCharWidth: s(m.AvgCharWidth), MaxCharWidth: s(m.MaxCharWidth),
	}
}

// Metrics returns the font-wide metrics in em units.
func (f *Face) Metrics() Metrics { return f.metrics }

// EmBox returns the top and the bottom of the font's em square, in em above
// and below the baseline: the ascender and descender of OS/2 (sTypo*), else
// Metrics' ascent and descent, scaled to add up to 1 em, as Blink does for
// the top, middle and bottom baselines of Canvas
// (SimpleFontData::NormalizedTypoAscentAndDescent).
func (f *Face) EmBox() (ascent, descent float32) {
	norm := func(a, d float64) bool {
		h := a + d
		if !(h > 0) || a < 0 || a > h {
			return false
		}
		ascent = float32(a / h)
		descent = 1 - ascent
		return true
	}
	if t := f.tf; t.hasOS2 && t.os2.STypoAscender > 0 && norm(float64(t.os2.STypoAscender), -float64(t.os2.STypoDescender)) {
		return ascent, descent
	}
	if norm(float64(f.metrics.Ascent), float64(f.metrics.Descent)) {
		return ascent, descent
	}
	return 1, 0
}

// Baseline returns where the font says its baseline called tag is, in em
// above the alphabetic one, and false when it does not say: the coordinate of
// the BASE table for horizontal text of the script DFLT, as Blink asks
// HarfBuzz (OpenTypeBaselineMetrics). "hang" is the hanging baseline, "ideo"
// the bottom of ideographs. The variations of a coordinate do not count.
func (f *Face) Baseline(tag string) (em float32, ok bool) {
	v, ok := baseCoord(f.tf.base, tag)
	return float32(float64(v) / f.upem), ok
}

// baseCoord reads a coordinate of the BASE table b.
func baseCoord(b []byte, tag string) (int16, bool) {
	// word returns the 16 bits of b at i, 0 past its end, and at what is at
	// the offset they are, nil when there is nothing.
	word := func(b []byte, i int) int {
		if i+2 > len(b) {
			return 0
		}
		return int(binary.BigEndian.Uint16(b[i:]))
	}
	at := func(b []byte, i int) []byte {
		if o := word(b, i); o != 0 && o < len(b) {
			return b[o:]
		}
		return nil
	}
	axis := at(b, 4) // horizAxisOffset
	// The place of the tag in the lists of coordinates.
	tags, index := at(axis, 0), -1
	for i := range word(tags, 0) {
		if j := 2 + 4*i; j+4 <= len(tags) && string(tags[j:j+4]) == tag {
			index = i
		}
	}
	scripts := at(axis, 2)
	for i := range word(scripts, 0) {
		j := 2 + 6*i
		if index < 0 || j+6 > len(scripts) || string(scripts[j:j+4]) != "DFLT" {
			continue
		}
		values := at(at(scripts, j+4), 0)
		if index >= word(values, 2) {
			break
		}
		coord := at(values, 4+2*index)
		return int16(word(coord, 2)), len(coord) >= 4
	}
	return 0, false
}

// ScriptOffsets returns how far the font moves subscripts down and
// superscripts up (OS/2 ySubscriptYOffset and ySuperscriptYOffset), in em,
// and false when it does not say (no OS/2 table).
func (f *Face) ScriptOffsets() (sub, super float32, ok bool) {
	tf := f.tf
	if !tf.hasScripts {
		return 0, 0, false
	}
	return float32(float64(tf.subOffset) / f.upem), float32(float64(tf.superOffset) / f.upem), true
}

// noFontMetrics are the metrics of text that has no face because the
// collection has no font at all: the ascent and descent computeMetrics
// gives a font without vertical metrics (0.8 and 0.2 em), so lines keep a
// height (1 em with line-height: normal) and the boxes around them do not
// collapse. The text itself has no glyphs and no width.
var noFontMetrics = Metrics{
	Ascent: 0.8, Descent: 0.2,
	CapHeight: 0.7, XHeight: 0.5,
	UnderlineOffset: 0.1, UnderlineThickness: 0.05,
	StrikeoutOffset: -0.3, StrikeoutThickness: 0.05,
	AvgCharWidth: 0.5, MaxCharWidth: 1,
}

// faceMetrics returns the metrics of f, or noFontMetrics for a nil face.
func faceMetrics(f *Face) Metrics {
	if f == nil {
		return noFontMetrics
	}
	return f.metrics
}

func (f *Face) computeMetrics() Metrics {
	tf := f.tf
	c := f.coords
	u := f.upem
	em := func(v float64) float32 { return float32(v / u) }
	m := Metrics{UnitsPerEm: tf.upem}

	var asc, desc, gap float64
	useTypo := tf.hasOS2 && tf.os2.FsSelection&(1<<7) != 0
	switch {
	case useTypo:
		asc, desc, gap = float64(tf.os2.STypoAscender), float64(tf.os2.STypoDescender), float64(tf.os2.STypoLineGap)
	case tf.hhea.Ascender != 0 || tf.hhea.Descender != 0:
		asc, desc, gap = float64(tf.hhea.Ascender), float64(tf.hhea.Descender), float64(tf.hhea.LineGap)
	case tf.hasOS2:
		asc, desc, gap = float64(tf.os2.STypoAscender), float64(tf.os2.STypoDescender), float64(tf.os2.STypoLineGap)
	default:
		asc, desc = float64(0.8*u), float64(-0.2*u)
	}
	asc += tf.mvarDelta("hasc", c)
	desc += tf.mvarDelta("hdsc", c)
	gap += tf.mvarDelta("hlgp", c)
	// Ascender is above the baseline and descender below, whatever the
	// signs in the font (HarfBuzz's _fix_ascender_descender).
	if asc < 0 {
		asc = -asc
	}
	if desc > 0 {
		desc = -desc
	}
	m.Ascent, m.Descent, m.LineGap = em(asc), em(-desc), em(max(gap, 0))

	if v, ok := tf.os2Higher(10); ok && v > 0 {
		m.CapHeight = em(float64(v) + tf.mvarDelta("cpht", c))
	} else {
		m.CapHeight = f.runeTop('H')
	}
	if v, ok := tf.os2Higher(8); ok && v > 0 {
		m.XHeight = em(float64(v) + tf.mvarDelta("xhgt", c))
	} else {
		m.XHeight = f.runeTop('x')
	}

	m.UnderlineOffset = em(-(float64(tf.underlinePosition) + tf.mvarDelta("undo", c)))
	m.UnderlineThickness = em(float64(tf.underlineThickness) + tf.mvarDelta("unds", c))
	if tf.hasOS2 {
		m.StrikeoutOffset = em(-(float64(tf.os2.YStrikeoutPosition) + tf.mvarDelta("stro", c)))
		m.StrikeoutThickness = em(float64(tf.os2.YStrikeoutSize) + tf.mvarDelta("strs", c))
	}
	if tf.hasOS2 && tf.os2.XAvgCharWidth > 0 {
		m.AvgCharWidth = em(float64(tf.os2.XAvgCharWidth))
	} else if g, ok := f.GlyphIndex('0'); ok {
		m.AvgCharWidth = f.Advance(g)
	}
	if w := float64(tf.head.XMax) - float64(tf.head.XMin); w > 0 {
		m.MaxCharWidth = em(w)
	}
	// Fallbacks for fonts that leave the decorations unset.
	if m.UnderlineThickness <= 0 {
		m.UnderlineThickness = 0.05
	}
	if m.StrikeoutThickness <= 0 {
		m.StrikeoutThickness = m.UnderlineThickness
	}
	if m.StrikeoutOffset == 0 {
		m.StrikeoutOffset = -m.XHeight / 2
	}
	return m
}

// runeTop returns the height of the top of r's outline above the baseline,
// in em, or 0.
func (f *Face) runeTop(r rune) float32 {
	g, ok := f.GlyphIndex(r)
	if !ok {
		return 0
	}
	b := f.entry(g).bounds
	if b == (gfx.Rect{}) {
		return 0
	}
	return -b.Y0
}
