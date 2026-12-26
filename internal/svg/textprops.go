package svg

import (
	"slices"
	"strings"
)

// Text properties (text.go). They are kept as the declared strings of each
// element (presentation attributes, then style sheets, then the style
// attribute, then the important declarations, as props.go cascades the
// other properties) and looked up along the ancestry of the text content
// when a text element is converted, the way usvg resolves them: an
// inheritable property takes the value of the nearest element that
// declares it, a property that is not inherited (alignment-baseline,
// baseline-shift, text-decoration) that of the element itself or else of
// its parent (unicode-bidi: of the element only, textbidi.go). A value that is not valid for the property is dropped where
// it is declared (CSS), so it never hides an inherited one.

// tprop identifies a text property.
type tprop uint8

const (
	tFontFamily tprop = iota
	tFontStyle
	tFontWeight
	tFontStretch
	tFontVariant
	tFontVariantCaps
	tFontVariantNumeric
	tFontKerning
	tFontFeatureSettings
	tFontVariationSettings
	tFontSizeAdjust
	tFontOpticalSizing
	tLetterSpacing
	tWordSpacing
	tTextAnchor
	tWritingMode
	tDirection
	tKerning
	tDominantBaseline
	// Not text properties, kept like them (image.go, marker.go).
	tImageRendering
	tMarkerStart
	tMarkerMid
	tMarkerEnd
	tPaintOrder
	// Not inherited.
	tAlignmentBaseline
	tBaselineShift
	tTextDecoration
	tUnicodeBidi
	numTextProps
)

var textPropNames = map[string]tprop{
	"font-family": tFontFamily, "font-style": tFontStyle, "font-weight": tFontWeight,
	"font-stretch": tFontStretch, "font-variant": tFontVariant, "font-variant-caps": tFontVariantCaps,
	"font-variant-numeric": tFontVariantNumeric, "font-kerning": tFontKerning,
	"font-feature-settings": tFontFeatureSettings, "font-variation-settings": tFontVariationSettings,
	"font-size-adjust": tFontSizeAdjust, "font-optical-sizing": tFontOpticalSizing,
	"letter-spacing": tLetterSpacing, "word-spacing": tWordSpacing, "text-anchor": tTextAnchor,
	"writing-mode": tWritingMode, "direction": tDirection, "unicode-bidi": tUnicodeBidi,
	"kerning": tKerning, "dominant-baseline": tDominantBaseline,
	"image-rendering": tImageRendering, "marker-start": tMarkerStart, "marker-mid": tMarkerMid,
	"marker-end": tMarkerEnd, "paint-order": tPaintOrder,
	"alignment-baseline": tAlignmentBaseline, "baseline-shift": tBaselineShift, "text-decoration": tTextDecoration,
}

// isProp reports whether name is a property that declarations may set (in
// style sheets and style attributes): one of props.go, a text property or
// the font shorthand.
func isProp(name string) bool {
	if _, ok := propNames[name]; ok {
		return true
	}
	if _, ok := geomNames[name]; ok {
		return true
	}
	_, ok := textPropNames[name]
	return ok || name == "font" || name == "marker" || extraProps[name] || strings.HasPrefix(name, "-webkit-mask")
}

// extraProps are the CSS properties outside propNames and textPropNames
// that declareAny records.
var extraProps = map[string]bool{"transform": true, "translate": true, "rotate": true, "scale": true, "transform-origin": true, "transform-box": true, "background": true, "background-color": true,
	"background-image": true, "background-position": true, "background-size": true, "background-repeat": true, "background-origin": true, "background-clip": true,
	"mask-image": true, "mask-position": true, "mask-size": true, "mask-repeat": true, "mask-origin": true, "mask-clip": true, "mask-mode": true, "mask-composite": true,
	"mix-blend-mode": true, "isolation": true}

func (p tprop) inherited() bool { return p < tAlignmentBaseline }

// cssOnly reports the properties that are not presentation attributes
// (SVG 2, section 6.6): only style sheets and style attributes set them.
func (p tprop) cssOnly() bool {
	switch p {
	case tFontVariantCaps, tFontVariantNumeric, tFontKerning, tFontFeatureSettings,
		tFontVariationSettings, tFontOpticalSizing:
		return true
	case tFontSizeAdjust:
		// A presentation attribute in SVG 2, but Chromium (159) maps no
		// attribute to it.
		return true
	}
	return false
}

// textDecl is a declared text property.
type textDecl struct {
	p     tprop
	value string
}

// text returns the declared value of p ("inherit" included).
func (d *decls) text(p tprop) (string, bool) {
	for i := len(d.texts) - 1; i >= 0; i-- {
		if d.texts[i].p == p {
			return d.texts[i].value, true
		}
	}
	return "", false
}

// declareText records a declaration of a text property, or of the font
// shorthand (p is then numTextProps), when its value is valid.
func (d *decls) declareText(p tprop, value string) {
	value = strings.TrimSpace(value)
	if p == numTextProps {
		d.declareFont(value)
		return
	}
	if value != "inherit" && !validText(p, value) {
		return
	}
	d.setText(p, value)
}

func (d *decls) setText(p tprop, value string) {
	d.textSize += len(value)
	for i := range d.texts {
		if d.texts[i].p == p {
			d.texts[i].value = value
			return
		}
	}
	d.texts = append(d.texts, textDecl{p, value})
}

// validText reports whether value is valid for p. Values that need more
// than a keyword check (families, feature lists) are checked where they
// are used.
func validText(p tprop, v string) bool {
	switch p {
	case tFontStyle:
		return oneOf(v, "normal", "italic", "oblique") || strings.HasPrefix(v, "oblique ")
	case tFontWeight:
		_, ok := fontWeightValue(v, 400)
		return ok
	case tFontStretch:
		_, ok := fontStretchValue(v)
		return ok
	case tFontVariant, tFontVariantCaps:
		return oneOf(v, "normal", "small-caps", "none", "all-small-caps", "petite-caps", "all-petite-caps", "unicase", "titling-caps")
	case tFontKerning:
		return oneOf(v, "auto", "normal", "none")
	case tTextAnchor:
		return oneOf(v, "start", "middle", "end")
	case tDirection:
		return oneOf(v, "ltr", "rtl")
	case tUnicodeBidi:
		return oneOf(v, "normal", "embed", "isolate", "bidi-override", "isolate-override", "plaintext")
	case tDominantBaseline:
		return oneOf(v, "auto", "use-script", "no-change", "reset-size", "ideographic", "alphabetic", "hanging",
			"mathematical", "central", "middle", "text-after-edge", "text-before-edge")
	case tAlignmentBaseline:
		return oneOf(v, "auto", "baseline", "before-edge", "text-before-edge", "middle", "central", "after-edge",
			"text-after-edge", "ideographic", "alphabetic", "hanging", "mathematical")
	case tFontOpticalSizing:
		return oneOf(v, "auto", "none")
	case tFontSizeAdjust:
		_, ok := parseSizeAdjust(v)
		return ok
	case tImageRendering:
		return oneOf(v, "auto", "optimizeQuality", "optimizeSpeed", "smooth", "high-quality", "crisp-edges", "pixelated")
	case tMarkerStart, tMarkerMid, tMarkerEnd:
		if v == "none" {
			return true
		}
		_, rest, ok := scanFuncIRI(v)
		return ok && rest == ""
	case tPaintOrder:
		return true
	case tFontVariantNumeric:
		_, ok := numericVariant(v)
		return ok
	case tFontFeatureSettings:
		_, ok := parseFeatureSettings(v)
		return ok
	}
	return v != ""
}

func oneOf(v string, values ...string) bool { return slices.Contains(values, v) }

// fontWeightValue returns the weight v gives an element whose parent has
// the weight parent (CSS Fonts 4: bolder and lighter are relative).
func fontWeightValue(v string, parent float32) (float32, bool) {
	switch v {
	case "normal":
		return 400, true
	case "bold":
		return 700, true
	case "bolder":
		switch {
		case parent < 350:
			return 400, true
		case parent < 550:
			return 700, true
		case parent < 900:
			return 900, true
		}
		return parent, true
	case "lighter":
		switch {
		case parent < 550:
			return min(parent, 100), true
		case parent < 750:
			return 400, true
		}
		return 700, true
	}
	n, ok := parseNumber(v)
	if !ok || n < 1 || n > 1000 {
		return 0, false
	}
	return float32(n), true
}

// fontStretchValue returns the percentage of a font-stretch value.
func fontStretchValue(v string) (float32, bool) {
	switch v {
	case "normal":
		return 100, true
	case "ultra-condensed":
		return 50, true
	case "extra-condensed":
		return 62.5, true
	case "condensed", "narrower":
		return 75, true
	case "semi-condensed":
		return 87.5, true
	case "semi-expanded":
		return 112.5, true
	case "expanded", "wider":
		return 125, true
	case "extra-expanded":
		return 150, true
	case "ultra-expanded":
		return 200, true
	}
	if strings.HasSuffix(v, "%") {
		if n, ok := parseNumber(v[:len(v)-1]); ok && n >= 0 {
			return float32(n), true
		}
	}
	return 0, false
}

// declareFont expands the font shorthand: [style || variant || weight ||
// stretch]? size [/ line-height]? family. Like usvg (and CSS), it first
// resets the font properties it covers. An invalid value declares nothing.
func (d *decls) declareFont(v string) {
	var style, variant, weight, stretch string
	rest := v
	for {
		rest = strings.TrimLeft(rest, " \t\r\n\f")
		end := strings.IndexAny(rest, " \t\r\n\f")
		if end < 0 {
			return // no family
		}
		tok := rest[:end]
		rest = rest[end:]
		_, isStretch := fontStretchValue(tok)
		_, isWeight := fontWeightValue(tok, 400)
		switch {
		case tok == "normal":
			continue
		case style == "" && oneOf(tok, "italic", "oblique"):
			style = tok
			continue
		case variant == "" && tok == "small-caps":
			variant = tok
			continue
		case weight == "" && isWeight:
			weight = tok
			continue
		case stretch == "" && isStretch && !strings.HasSuffix(tok, "%"):
			stretch = tok
			continue
		}
		// The size, an optional line height, then the family.
		size, lh, hasLH := strings.Cut(tok, "/")
		rest = strings.TrimLeft(rest, " \t\r\n\f")
		if !hasLH && strings.HasPrefix(rest, "/") {
			hasLH, rest = true, strings.TrimLeft(rest[1:], " \t\r\n\f")
		}
		if hasLH && lh == "" {
			i := strings.IndexAny(rest, " \t\r\n\f")
			if i < 0 {
				return
			}
			rest = rest[i:]
		}
		family := strings.TrimSpace(rest)
		if !validFontSize(size) || len(parseFamilies(family)) == 0 {
			return
		}
		for _, r := range [...]struct {
			p tprop
			v string
		}{{tFontStyle, style}, {tFontVariant, variant}, {tFontWeight, weight}, {tFontStretch, stretch}} {
			if r.v == "" {
				r.v = "normal"
			}
			d.setText(r.p, r.v)
		}
		d.setText(tFontVariantCaps, "normal")
		d.setText(tFontVariantNumeric, "normal")
		d.setText(tFontKerning, "auto")
		d.setText(tFontSizeAdjust, "none")
		d.setText(tFontFeatureSettings, "normal")
		d.setText(tFontVariationSettings, "normal")
		d.setText(tFontFamily, family)
		d.declare(pFontSize, size)
		return
	}
}

// validFontSize reports whether v is a font-size: a non-negative length or
// percentage, or a keyword.
func validFontSize(v string) bool {
	if _, ok := namedFontSize(v); ok {
		return true
	}
	l, ok := parseLength(v)
	return ok && !l.negative()
}

// namedFontSize returns the scale of a font-size keyword relative to the
// parent's size, as usvg resolves them (1.2 per step from medium; ported
// from usvg 0.51.0's parser/units.rs, Copyright 2019 the Resvg Authors,
// Apache-2.0 OR MIT).
func namedFontSize(v string) (float64, bool) {
	steps := map[string]int{"xx-small": -3, "x-small": -2, "small": -1, "medium": 0, "large": 1,
		"x-large": 2, "xx-large": 3, "smaller": -1, "larger": 1}
	n, ok := steps[v]
	if !ok {
		return 0, false
	}
	f := 1.0
	for ; n > 0; n-- {
		f = float64(f * 1.2)
	}
	for ; n < 0; n++ {
		f = float64(f / 1.2)
	}
	return f, true
}

// parseFamilies splits a font-family list into names: quoted strings, or
// identifiers joined by single spaces. The generic families keep their
// keywords; an invalid list is empty.
func parseFamilies(s string) []string {
	var out []string
	for _, part := range splitList(s) {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil
		}
		if q := part[0]; q == '"' || q == '\'' {
			if len(part) < 2 || part[len(part)-1] != q {
				return nil
			}
			out = append(out, part[1:len(part)-1])
			continue
		}
		out = append(out, strings.Join(strings.Fields(part), " "))
	}
	return out
}

// splitList splits s at the commas outside quotes.
func splitList(s string) []string {
	var out []string
	var q byte
	start := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case q != 0:
			if c == q {
				q = 0
			}
		case c == '"' || c == '\'':
			q = c
		case c == ',':
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// ancestry is the chain of elements that text content inherits from: an
// element, its parent, and so on to the root (through use instances).
type ancestry []*element

// find returns the value of p for the first element of a, with the index
// of the element that declares it.
func (a ancestry) find(p tprop) (string, int, bool) {
	for i, e := range a {
		v, ok := declsOf(e).text(p)
		if ok && v != "inherit" {
			return v, i, true
		}
		if !p.inherited() && i >= 1 {
			break // not inherited: the element's own value, or its parent's
		}
	}
	return "", -1, false
}

// own returns the value of p declared on a[0] itself.
func (a ancestry) own(p tprop) (string, bool) {
	if len(a) == 0 {
		return "", false
	}
	v, ok := declsOf(a[0]).text(p)
	if v == "inherit" {
		return "", false
	}
	return v, ok
}
