package svg

import (
	"strings"
)

// font-size-adjust (CSS Fonts 5, section 2.6), as Chromium applies it to
// SVG text: the used font size makes the chosen metric of the span's first
// available font the given multiple of the computed size, x-height by
// default (size × value / aspect, the aspect taken at the computed size).
// Glyphs, baselines and decorations use the adjusted size; lengths in em
// keep the computed one. Chromium maps no presentation attribute to it, so
// only style sheets and style attributes set it (cssOnly); resvg ignores
// it.

// sizeMetric is the metric of a font-size-adjust value.
type sizeMetric uint8

const (
	exHeight sizeMetric = iota
	capHeight
	chWidth
	icWidth
	icHeight
)

// sizeAdjust is a font-size-adjust value; the zero value is none.
type sizeAdjust struct {
	set      bool // not none
	fromFont bool // the font's own aspect: no change
	metric   sizeMetric
	value    float32
}

// zero reports a value of 0: text of size 0, which draws nothing.
func (a sizeAdjust) zero() bool { return a.set && !a.fromFont && a.value == 0 }

// parseSizeAdjust parses none | [ex-height | cap-height | ch-width |
// ic-width | ic-height]? [from-font | <number>], the number not
// negative.
func parseSizeAdjust(v string) (sizeAdjust, bool) {
	f := strings.Fields(v)
	if len(f) == 1 && f[0] == "none" {
		return sizeAdjust{}, true
	}
	a := sizeAdjust{set: true}
	if len(f) == 2 {
		switch f[0] {
		case "ex-height":
		case "cap-height":
			a.metric = capHeight
		case "ch-width":
			a.metric = chWidth
		case "ic-width":
			a.metric = icWidth
		case "ic-height":
			a.metric = icHeight
		default:
			return sizeAdjust{}, false
		}
		f = f[1:]
	}
	if len(f) != 1 {
		return sizeAdjust{}, false
	}
	if f[0] == "from-font" {
		a.fromFont = true
		return a, true
	}
	n, ok := parseNumber(f[0])
	if !ok || n < 0 {
		return sizeAdjust{}, false
	}
	a.value = float32(n)
	return a, true
}

// adjustSize sets the used font size of sp from its font-size-adjust and
// its first available font. A font without the metric leaves the size;
// ic-width and ic-height take the advance of U+6C34 (水), else 1 em, as
// Chromium does.
func (c *conv) adjustSize(sp *tspan) {
	a := sp.adjust
	sp.size = sp.computed
	if !a.set || a.fromFont || c.fonts == nil {
		return
	}
	face := c.primaryFace(sp)
	if face == nil {
		return
	}
	m := face.Metrics()
	var aspect float32
	switch a.metric {
	case exHeight:
		aspect = m.XHeight
	case capHeight:
		aspect = m.CapHeight
	case chWidth:
		if g, ok := face.GlyphIndex('0'); ok {
			aspect = face.Advance(g)
		}
	case icWidth, icHeight:
		aspect = 1
		if g, ok := face.GlyphIndex('水'); ok {
			if adv := face.Advance(g); adv > 0 {
				aspect = adv
			}
		}
	}
	if !(aspect > 0) {
		return
	}
	sp.size = float32(float64(sp.size) * float64(a.value) / float64(aspect))
}
