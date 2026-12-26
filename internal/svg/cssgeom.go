package svg

import (
	"strings"
)

// What only CSS sets (a style sheet or a style attribute), besides
// transforms: the geometry properties, which beat the attributes of the same
// names (SVG 2, section 7), and the layers of masks and backgrounds
// (csslayers.go). The geometry as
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
