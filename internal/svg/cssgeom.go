package svg

import (
	"strings"

	"github.com/kuronosu/tela/internal/gfx"
)

// What only CSS sets (a style sheet or a style attribute), besides
// transforms: the geometry properties, which beat the attributes of the same
// names (SVG 2, section 7), and the mask and background shorthands. All as
// Chromium 154 does with an image: on a nested svg and on the root the
// geometry properties change nothing, on a use only x and y do.

// geomProp is a geometry property.
type geomProp uint8

const (
	gX geomProp = iota
	gY
	gCX
	gCY
	gR
	gRX
	gRY
	gWidth
	gHeight
	gD
	numGeom
)

var geomNames = map[string]geomProp{"x": gX, "y": gY, "cx": gCX, "cy": gCY, "r": gR, "rx": gRX, "ry": gRY,
	"width": gWidth, "height": gHeight, "d": gD}

// geomOf are the geometry properties that apply to an element.
var geomOf = map[string]uint16{
	"rect":    1<<gX | 1<<gY | 1<<gWidth | 1<<gHeight | 1<<gRX | 1<<gRY,
	"image":   1<<gX | 1<<gY | 1<<gWidth | 1<<gHeight,
	"use":     1<<gX | 1<<gY,
	"circle":  1<<gCX | 1<<gCY | 1<<gR,
	"ellipse": 1<<gCX | 1<<gCY | 1<<gRX | 1<<gRY,
	"path":    1 << gD,
}

// geomDecls are the declared geometry properties of an element.
type geomDecls struct {
	set, auto uint16
	l         [numGeom]length
	d         string // path data; "" for none
}

// declareGeom records a declaration of geometry property p. Lengths may go
// without a unit, as in Chromium.
func (d *decls) declareGeom(p geomProp, value string) {
	value = strings.TrimSpace(value)
	g := geomDecls{}
	if d.geom != nil {
		g = *d.geom
	}
	g.auto &^= 1 << p
	switch {
	case p == gD:
		path, ok := parsePathFunc(value)
		if !ok {
			return
		}
		g.d = path
	case strings.EqualFold(value, "auto") && p >= gRX:
		g.auto |= 1 << p
	default:
		l, ok := parseLength(value)
		if !ok || p >= gR && l.negative() {
			return
		}
		g.l[p] = l
	}
	g.set |= 1 << p
	d.geom = &g
}

// parsePathFunc parses the value of d: none, or path("...") without an error
// (an attribute is drawn up to its error).
func parsePathFunc(s string) (string, bool) {
	if strings.EqualFold(s, "none") {
		return "", true
	}
	if len(s) < 6 || !strings.EqualFold(s[:5], "path(") || s[len(s)-1] != ')' {
		return "", false
	}
	s = strings.TrimSpace(s[5 : len(s)-1])
	if len(s) < 2 || s[0] != '"' && s[0] != '\'' || s[len(s)-1] != s[0] {
		return "", false
	}
	s = s[1 : len(s)-1]
	_, _, want := scanPath(s)
	return s, want == ""
}

// cssGeom returns the declarations of e that hold p, or nil.
func cssGeom(e *element, name string) (*geomDecls, geomProp) {
	d := declsOf(e)
	if d.geom == nil {
		return nil, 0
	}
	p, ok := geomNames[name]
	if !ok || d.geom.set&geomOf[e.tag]&(1<<p) == 0 {
		return nil, 0
	}
	return d.geom, p
}

// pathData returns the path data of a path element.
func pathData(e *element) string {
	if g, _ := cssGeom(e, "d"); g != nil {
		return g.d
	}
	v, _ := e.attr("d")
	return v
}

// ---------------------------------------------------------------------
// Shorthands.

// layerWords are the keywords of a mask or background layer that change
// nothing here: a mask element is not positioned, sized nor repeated, and
// of a background only the color is drawn.
var layerWords = map[string]bool{
	"repeat": true, "repeat-x": true, "repeat-y": true, "no-repeat": true, "space": true, "round": true,
	"left": true, "right": true, "top": true, "bottom": true, "center": true, "cover": true, "contain": true, "auto": true,
	"border-box": true, "padding-box": true, "content-box": true,
}

var maskWords = map[string]bool{
	"fill-box": true, "stroke-box": true, "view-box": true, "margin-box": true, "no-clip": true,
	"add": true, "subtract": true, "intersect": true, "exclude": true,
}

var maskModes = map[string]uint8{"alpha": maskModeAlpha, "luminance": maskModeLuminance, "match-source": maskModeSource}

// layerToken reports whether t is a position, a size or a keyword of a layer.
func layerToken(t string) bool {
	if layerWords[strings.ToLower(t)] {
		return true
	}
	_, ok := parseLength(t)
	return ok
}

// layerTokens splits a layer at white space and around the slash between a
// position and a size, which it leaves out.
func layerTokens(s string) []string { return splitTop(s, cssSpace+"/") }

// parseMask parses the mask shorthand: the mask element that it names ("" for
// none, "\x00" for what is not in the document) and the mode, which it
// resets. Only one layer is read.
func parseMask(s string) (id string, mode uint8, ok bool) {
	var image, hasMode bool
	repeats, boxes := 0, 0
	for _, t := range layerTokens(s) {
		w := strings.ToLower(t)
		m, isMode := maskModes[w]
		switch {
		case isMode:
			if hasMode {
				return "", 0, false
			}
			mode, hasMode = m, true
		case w == "none" || strings.HasPrefix(w, "url("):
			if image {
				return "", 0, false
			}
			image = true
			if id, ok = parseMaskImage(t); !ok {
				return "", 0, false
			}
		case maskWords[w]:
			// (Boxes and composite operators.)
		case !layerToken(t):
			return "", 0, false
		case strings.HasSuffix(w, "-box"):
			boxes++
		case strings.Contains(w, "repeat") || w == "space" || w == "round":
			repeats++
		}
	}
	return id, mode, repeats <= 2 && boxes <= 2
}

// parseMaskImage parses mask-image: none, or url(#id).
func parseMaskImage(s string) (string, bool) {
	if strings.EqualFold(s, "none") {
		return "", true
	}
	id, rest, ok := scanFuncIRI(s)
	if ok && id == "" {
		id = "\x00" // an external reference: valid, matches no element
	}
	return id, ok && rest == ""
}

// parseBackground parses the color of the background shorthand, transparent
// without one: its last layer has it. Images are read past, not drawn.
func parseBackground(s string) (colorVal, bool) {
	c := colorVal{c: gfx.Transparent}
	layers := splitTop(s, ",")
	for i, l := range layers {
		ts := layerTokens(l)
		image, color := false, false
		for _, t := range ts {
			w := strings.ToLower(t)
			switch {
			case layerToken(t), w == "scroll", w == "fixed", w == "local", w == "text":
			case w == "none", strings.HasPrefix(w, "url("), strings.HasSuffix(w, ")") && strings.Contains(w, "gradient("):
				if image {
					return c, false
				}
				image = true
			default:
				v, ok := parseColor(t)
				if !ok || color || i < len(layers)-1 {
					return c, false
				}
				c, color = v, true
			}
		}
		if len(ts) == 0 {
			return c, false
		}
	}
	return c, true
}
