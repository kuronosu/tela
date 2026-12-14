package svg

import (
	"math"
	"strings"

	"github.com/kuronosu/tela/internal/gfx"
)

// Transforms: the transform attribute, a transform declared in CSS (the
// style attribute or a style sheet, which beats the attribute; CSS
// syntax, with units), and transform-origin (CSS Transforms 1), which
// usvg and Chromium apply to every transform of an element: transform,
// gradientTransform and patternTransform. A percentage of the origin is
// one of the nearest viewport (transform-box: view-box), as usvg does.

// elemTransform returns the transform of e about its origin, and whether
// it has one that is not the identity. vp and f resolve the origin.
func (c *conv) elemTransform(e *element, vp viewport, f fonts) (gfx.Affine, bool) {
	t, ok := ownTransform(e)
	if !ok {
		return gfx.Identity, false
	}
	t = aboutOrigin(e, t, vp, f)
	return t, t != gfx.Identity
}

// paintTransform returns the gradientTransform or patternTransform (name)
// of a paint server's href chain: the first valid one, about the origin
// of the element that declares it. ok is false when there is none.
func (c *conv) paintTransform(chain []*element, name string, vp viewport) (gfx.Affine, bool) {
	for _, e := range chain {
		v, ok := e.attr(name)
		if !ok {
			continue
		}
		t, ok := parseTransform(v)
		if !ok {
			continue
		}
		return aboutOrigin(e, t, vp, c.styleOf(e).fonts()), true
	}
	return gfx.Identity, false
}

// ownTransform returns the transform declared for e: in CSS, else in its
// transform attribute. An invalid value counts as none.
func ownTransform(e *element) (gfx.Affine, bool) {
	if d := declsOf(e); d.hasCSSTransform {
		return d.cssTransform, true
	}
	if v, ok := e.attr("transform"); ok {
		if t, ok := parseTransform(v); ok {
			return t, true
		}
	}
	return gfx.Identity, false
}

// aboutOrigin returns t applied about e's transform-origin.
func aboutOrigin(e *element, t gfx.Affine, vp viewport, f fonts) gfx.Affine {
	d := declsOf(e)
	if !d.hasOrigin || t == gfx.Identity {
		return t
	}
	ox, oy := d.origin[0].resolve(axisX, vp, f), d.origin[1].resolve(axisY, vp, f)
	if ox == 0 && oy == 0 {
		return t
	}
	return gfx.Translate(ox, oy).Mul(t).Mul(gfx.Translate(-ox, -oy))
}

// parseTransformOrigin parses transform-origin: one to three values, of
// which the first two are the x and y offsets (lengths, percentages or
// the keywords left, center, right, top and bottom); the z offset is
// ignored.
func parseTransformOrigin(s string) ([2]length, bool) {
	f := strings.Fields(s)
	if len(f) == 0 || len(f) > 3 {
		return [2]length{}, false
	}
	center := length{50, uPercent}
	type val struct {
		l       length
		kw      string // "" for a length
		isXOnly bool   // left, right
		isYOnly bool   // top, bottom
	}
	parse := func(s string) (val, bool) {
		switch strings.ToLower(s) {
		case "left":
			return val{l: length{0, uPercent}, kw: "left", isXOnly: true}, true
		case "right":
			return val{l: length{100, uPercent}, kw: "right", isXOnly: true}, true
		case "top":
			return val{l: length{0, uPercent}, kw: "top", isYOnly: true}, true
		case "bottom":
			return val{l: length{100, uPercent}, kw: "bottom", isYOnly: true}, true
		case "center":
			return val{l: center, kw: "center"}, true
		}
		l, ok := parseLength(s)
		return val{l: l}, ok
	}
	a, ok := parse(f[0])
	if !ok {
		return [2]length{}, false
	}
	if len(f) == 1 {
		if a.isYOnly {
			return [2]length{center, a.l}, true
		}
		return [2]length{a.l, center}, true
	}
	b, ok := parse(f[1])
	if !ok {
		return [2]length{}, false
	}
	if len(f) == 3 {
		if z, ok := parseLength(f[2]); !ok || z.u == uPercent {
			return [2]length{}, false
		}
	}
	switch {
	case a.isYOnly || b.isXOnly:
		// Two keywords in the order y x.
		if a.kw == "" || b.kw == "" || a.isXOnly || b.isYOnly {
			return [2]length{}, false
		}
		return [2]length{b.l, a.l}, true
	case a.isYOnly && b.isYOnly, a.isXOnly && b.isXOnly:
		return [2]length{}, false
	}
	return [2]length{a.l, b.l}, true
}

// parseCSSTransform parses the transform property in CSS syntax: none or
// a list of transform functions whose arguments are separated by commas
// and may have units (px for lengths; deg, grad, rad or turn for angles).
// SVG's own syntax, which CSS does not accept in places (rotate with a
// center, arguments without commas), is accepted as well.
func parseCSSTransform(s string) (gfx.Affine, bool) {
	s = strings.TrimSpace(s)
	if strings.EqualFold(s, "none") {
		return gfx.Identity, true
	}
	m := gfx.Identity
	i := 0
	for i < len(s) {
		i = skipSpace(s, i)
		if i == len(s) {
			break
		}
		j := i
		for j < len(s) && (s[j] >= 'a' && s[j] <= 'z' || s[j] >= 'A' && s[j] <= 'Z' || s[j] == '3') {
			j++
		}
		name := strings.ToLower(s[i:j])
		if j >= len(s) || s[j] != '(' {
			return gfx.Identity, false
		}
		end := strings.IndexByte(s[j:], ')')
		if end < 0 {
			return gfx.Identity, false
		}
		var args []float32
		var units []string
		for _, a := range strings.FieldsFunc(s[j+1:j+end], func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' }) {
			v, k, ok := scanNumber(a, 0)
			if !ok {
				return gfx.Identity, false
			}
			args = append(args, float32(v))
			units = append(units, strings.ToLower(a[k:]))
		}
		t, ok := cssTransformOf(name, args, units)
		if !ok {
			return gfx.Identity, false
		}
		m = m.Mul(t)
		i = j + end + 1
	}
	return m, true
}

// cssTransformOf returns the transform of one CSS transform function.
func cssTransformOf(name string, a []float32, units []string) (gfx.Affine, bool) {
	length := func(i int) bool { return units[i] == "" || units[i] == "px" }
	angle := func(i int) (float32, bool) {
		switch units[i] {
		case "deg", "":
			return a[i], true
		case "grad":
			return float32(float64(a[i]) * 0.9), true
		case "rad":
			return float32(float64(a[i]) * (180 / math.Pi)), true
		case "turn":
			return float32(float64(a[i]) * 360), true
		}
		return 0, false
	}
	for i := range a {
		switch name {
		case "rotate", "skew", "skewx", "skewy":
			if i == 0 || name == "skew" {
				if _, ok := angle(i); !ok {
					return gfx.Identity, false
				}
				continue
			}
		case "scale", "scalex", "scaley", "matrix":
			if units[i] != "" {
				return gfx.Identity, false
			}
			continue
		}
		if !length(i) {
			return gfx.Identity, false
		}
	}
	n := len(a)
	switch name {
	case "translatex":
		if n == 1 {
			return gfx.Translate(a[0], 0), true
		}
	case "translatey":
		if n == 1 {
			return gfx.Translate(0, a[0]), true
		}
	case "scalex":
		if n == 1 {
			return gfx.Scale(a[0], 1), true
		}
	case "scaley":
		if n == 1 {
			return gfx.Scale(1, a[0]), true
		}
	case "rotate", "skewx", "skewy":
		if n >= 1 {
			d, _ := angle(0)
			a[0] = d
		}
		return transformOf(map[string]string{"rotate": "rotate", "skewx": "skewX", "skewy": "skewY"}[name], a)
	case "skew":
		if n == 1 || n == 2 {
			dx, _ := angle(0)
			t := gfx.Affine{1, 0, tanDeg(dx), 1, 0, 0}
			if n == 2 {
				dy, _ := angle(1)
				t[1] = tanDeg(dy)
			}
			return t, true
		}
	default:
		return transformOf(name, a)
	}
	return gfx.Identity, false
}
