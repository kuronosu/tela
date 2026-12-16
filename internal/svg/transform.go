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
// gradientTransform and patternTransform. Percentages of the origin and of
// translations refer to the reference box, transform-box: the nearest
// viewport (view-box, the initial value), or the element's bounding box
// (fill-box), whose corner is then the origin's zero, as in Chromium.

// cssTransform is a parsed transform: t, and what percentages of the
// reference box add to its translation. pct maps the box's size / 100.
type cssTransform struct {
	t   gfx.Affine
	pct [4]float32
}

// in returns the transform for a reference box of w by h.
func (t *cssTransform) in(w, h float32) gfx.Affine {
	m := t.t
	if t.pct != [4]float32{} {
		x, y := w/100, h/100
		m[4] += float32(t.pct[0]*x) + float32(t.pct[2]*y)
		m[5] += float32(t.pct[1]*x) + float32(t.pct[3]*y)
	}
	return m
}

// elemTransform returns the transform of e about its origin, and whether
// it has one that is not the identity. vp and f resolve lengths; box
// returns the bounding box of e in its own space, or is nil where
// transform-box is ignored.
func elemTransform(e *element, vp viewport, f fonts, box func() (gfx.Rect, bool)) (gfx.Affine, bool) {
	t, ok := ownTransform(e)
	if !ok {
		return gfx.Identity, false
	}
	var at gfx.Point
	if declsOf(e).fillBox && box != nil {
		b, _ := box()
		vp, at = viewport{b.Width(), b.Height()}, gfx.Pt(b.X0, b.Y0)
	}
	m := aboutOrigin(e, t.in(vp.w, vp.h), vp, f, at)
	return m, m != gfx.Identity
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
		return aboutOrigin(e, t, vp, c.styleOf(e).fonts(), gfx.Point{}), true
	}
	return gfx.Identity, false
}

// ownTransform returns the transform declared for e: in CSS, else in its
// transform attribute. An invalid value counts as none.
func ownTransform(e *element) (cssTransform, bool) {
	if d := declsOf(e); d.hasCSSTransform {
		return d.cssTransform, true
	}
	if v, ok := e.attr("transform"); ok {
		if t, ok := parseTransform(v); ok {
			return cssTransform{t: t}, true
		}
	}
	return cssTransform{t: gfx.Identity}, false
}

// aboutOrigin returns t applied about e's transform-origin, in the
// reference box of size vp at at.
func aboutOrigin(e *element, t gfx.Affine, vp viewport, f fonts, at gfx.Point) gfx.Affine {
	if t == gfx.Identity {
		return t
	}
	ox, oy := at.X, at.Y
	if d := declsOf(e); d.hasOrigin {
		ox += d.origin[0].resolve(axisX, vp, f)
		oy += d.origin[1].resolve(axisY, vp, f)
	}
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
// and may have units (px for lengths, percentages in translations; deg,
// grad, rad or turn for angles). SVG's own syntax, which CSS does not
// accept in places (rotate with a center, arguments without commas), is
// accepted as well. Of the 3D functions, those with a 2D equivalent are
// read: an element of an SVG is flat.
func parseCSSTransform(s string) (cssTransform, bool) {
	none := cssTransform{t: gfx.Identity}
	s = strings.TrimSpace(s)
	if strings.EqualFold(s, "none") {
		return none, true
	}
	m := none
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
			return none, false
		}
		end := strings.IndexByte(s[j:], ')')
		if end < 0 {
			return none, false
		}
		var args []float32
		var units []string
		for _, a := range strings.FieldsFunc(s[j+1:j+end], func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' }) {
			v, k, ok := scanNumber(a, 0)
			if !ok {
				return none, false
			}
			args = append(args, float32(v))
			units = append(units, strings.ToLower(a[k:]))
		}
		var ok bool
		if name, args, units, ok = flatTransform(name, args, units); !ok {
			return none, false
		}
		// The percentages of a translation, apart.
		var px, py float32
		for k := range args {
			if units[k] != "%" {
				continue
			}
			switch {
			case name == "scale" || name == "scalex" || name == "scaley":
				args[k] /= 100
			case k == 0 && (name == "translate" || name == "translatex"):
				px, args[k] = args[k], 0
			case name == "translatey" || name == "translate" && k == 1:
				py, args[k] = args[k], 0
			default:
				return none, false
			}
			units[k] = ""
		}
		t, ok := cssTransformOf(name, args, units)
		if !ok {
			return none, false
		}
		m.pct[0] += float32(m.t[0] * px)
		m.pct[1] += float32(m.t[1] * px)
		m.pct[2] += float32(m.t[2] * py)
		m.pct[3] += float32(m.t[3] * py)
		m.t = m.t.Mul(t)
		i = j + end + 1
	}
	return m, true
}

// flatTransform returns the 2D function that a 3D transform function is
// the same as for something flat, and other functions as they are. ok is
// false for those that turn it out of its plane, and for invalid ones.
func flatTransform(name string, a []float32, units []string) (string, []float32, []string, bool) {
	n := len(a)
	number := func(i int) bool { return units[i] == "" || units[i] == "%" }
	angle := func(i int) bool { return units[i] != "" && units[i] != "%" || a[i] == 0 }
	length := func(i int) bool { return units[i] == "px" || units[i] == "" && a[i] == 0 }
	switch name {
	case "rotatez":
		return "rotate", a, units, n == 1 && angle(0)
	case "rotate3d":
		if n != 4 || a[0] != 0 || a[1] != 0 || units[0] != "" || units[1] != "" || units[2] != "" || !angle(3) {
			return name, a, units, false
		}
		// The axis is a direction; none is no rotation.
		v := a[3]
		switch {
		case a[2] < 0:
			v = -v
		case a[2] == 0:
			v = 0
		}
		return "rotate", []float32{v}, units[3:], true
	case "translate3d":
		if n != 3 || !length(2) {
			return name, a, units, false
		}
		return "translate", a[:2], units[:2], true
	case "translatez":
		return "translate", []float32{0}, []string{""}, n == 1 && length(0)
	case "scale3d":
		if n != 3 || !number(2) {
			return name, a, units, false
		}
		return "scale", a[:2], units[:2], true
	case "scalez":
		return "scale", []float32{1}, []string{""}, n == 1 && number(0)
	case "matrix3d":
		if n != 16 {
			return name, a, units, false
		}
		for i, v := range a {
			switch i {
			case 0, 1, 4, 5, 12, 13: // the 2D matrix
				continue
			case 10, 14: // the scale and the translation along z
				continue
			}
			want := float32(0)
			if i == 15 {
				want = 1
			}
			if v != want || units[i] != "" {
				return name, a, units, false
			}
		}
		return "matrix", []float32{a[0], a[1], a[4], a[5], a[12], a[13]}, make([]string, 6), true
	}
	return name, a, units, true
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
