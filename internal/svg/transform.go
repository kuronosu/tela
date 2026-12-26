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

// cssTransform is a parsed transform: t, or fns when it depends on the
// reference box or on a font, or has 3D functions (t is then the one of a box
// without size and the default font, about 0 0, which is enough to estimate
// the work of drawing).
type cssTransform struct {
	t     gfx.Affine
	fns   []cssFn
	solid bool // fns have 3D functions
}

// about returns the transform about o, for a reference box of the size of vp.
func (t *cssTransform) about(o origin, vp viewport, f fonts) gfx.Affine {
	if t.solid {
		m := move4(o[0], o[1], o[2])
		for i := range t.fns {
			k := t.fns[i].solid3(vp, f)
			m = m.mul(&k)
		}
		back := move4(-o[0], -o[1], -o[2])
		m = m.mul(&back)
		return gfx.Affine{float32(m[0][0]), float32(m[0][1]), float32(m[1][0]), float32(m[1][1]), float32(m[3][0]), float32(m[3][1])}
	}
	m := t.t
	if t.fns != nil {
		m = gfx.Identity
		for i := range t.fns {
			m = m.Mul(t.fns[i].flat(vp, f))
		}
	}
	if m == gfx.Identity || o[0] == 0 && o[1] == 0 {
		return m
	}
	return gfx.Translate(o[0], o[1]).Mul(m).Mul(gfx.Translate(-o[0], -o[1]))
}

// origin is where a transform is applied about.
type origin [3]float32

// originIn returns transform-origin o in a reference box of the size of vp.
func originIn(o [3]length, vp viewport, f fonts) origin {
	return origin{o[0].resolve(axisX, vp, f), o[1].resolve(axisY, vp, f), o[2].resolve(axisX, vp, f)}
}

// elemTransform returns the transform of e about its origin, and whether
// it has one that is not the identity. vp and f resolve lengths; box
// returns the bounding box of e in its own space, or is nil where
// transform-box is ignored.
func elemTransform(e *element, vp viewport, f fonts, box func() (gfx.Rect, bool)) (gfx.Affine, bool) {
	t, ok := ownTransform(e, declsOf(e))
	if !ok {
		return gfx.Identity, false
	}
	var at gfx.Point
	if declsOf(e).fillBox && box != nil {
		b, _ := box()
		vp, at = viewport{b.Width(), b.Height()}, gfx.Pt(b.X0, b.Y0)
	}
	m := aboutOrigin(e, t, vp, f, at)
	return m, m != gfx.Identity
}

// paintTransform returns the transform of a paint server's href chain: the
// first valid one, about the origin of the element that declares it. ok is
// false when there is none.
func (c *conv) paintTransform(chain []*element, vp viewport) (gfx.Affine, bool) {
	for _, e := range chain {
		if t, ok := ownTransform(e, declsOf(e)); ok {
			return aboutOrigin(e, t, vp, c.styleOf(e).fonts(), gfx.Point{}), true
		}
	}
	return gfx.Identity, false
}

// ownTransform returns the transform declared for e: in CSS, else in its
// transform attribute, which gradients and patterns name otherwise. An invalid
// value counts as none.
func ownTransform(e *element, d *decls) (cssTransform, bool) {
	if d.hasCSSTransform {
		return d.cssTransform, true
	}
	name := "transform"
	switch e.tag {
	case "linearGradient", "radialGradient":
		name = "gradientTransform"
	case "pattern":
		name = "patternTransform"
	}
	if v, ok := e.attr(name); ok {
		if t, ok := parseTransform(v); ok {
			return cssTransform{t: t}, true
		}
	}
	return cssTransform{t: gfx.Identity}, false
}

// aboutOrigin returns t applied about e's transform-origin, in the
// reference box of size vp at at.
func aboutOrigin(e *element, t cssTransform, vp viewport, f fonts, at gfx.Point) gfx.Affine {
	var o origin
	if d := declsOf(e); d.hasOrigin {
		o = originIn(d.origin, vp, f)
	}
	o[0], o[1] = o[0]+at.X, o[1]+at.Y
	return t.about(o, vp, f)
}

// parseTransformOrigin parses transform-origin: one to three values, the x
// and y offsets (lengths, percentages or the keywords left, center, right,
// top and bottom) and the z offset, a length.
func parseTransformOrigin(s string) ([3]length, bool) {
	f := splitTop(s, cssSpace)
	if len(f) == 0 || len(f) > 3 {
		return [3]length{}, false
	}
	center := length{v: 50, u: uPercent}
	type val struct {
		l       length
		kw      string // "" for a length
		isXOnly bool   // left, right
		isYOnly bool   // top, bottom
	}
	parse := func(s string) (val, bool) {
		switch strings.ToLower(s) {
		case "left":
			return val{l: length{v: 0, u: uPercent}, kw: "left", isXOnly: true}, true
		case "right":
			return val{l: length{v: 100, u: uPercent}, kw: "right", isXOnly: true}, true
		case "top":
			return val{l: length{v: 0, u: uPercent}, kw: "top", isYOnly: true}, true
		case "bottom":
			return val{l: length{v: 100, u: uPercent}, kw: "bottom", isYOnly: true}, true
		case "center":
			return val{l: center, kw: "center"}, true
		}
		l, ok := parseLength(s)
		return val{l: l}, ok
	}
	a, ok := parse(f[0])
	if !ok {
		return [3]length{}, false
	}
	if len(f) == 1 {
		if a.isYOnly {
			return [3]length{center, a.l}, true
		}
		return [3]length{a.l, center}, true
	}
	b, ok := parse(f[1])
	if !ok {
		return [3]length{}, false
	}
	var z length
	if len(f) == 3 {
		if z, ok = parseLength(f[2]); !ok || !z.isAbsolute() {
			return [3]length{}, false
		}
	}
	switch {
	case a.isYOnly || b.isXOnly:
		// Two keywords in the order y x.
		if a.kw == "" || b.kw == "" || a.isXOnly || b.isYOnly {
			return [3]length{}, false
		}
		return [3]length{b.l, a.l, z}, true
	case a.isYOnly && b.isYOnly, a.isXOnly && b.isXOnly:
		return [3]length{}, false
	}
	return [3]length{a.l, b.l, z}, true
}

// parseCSSTransform parses the transform property in CSS syntax: none or
// a list of transform functions whose arguments are separated by commas
// and may have units (lengths and percentages in translations; deg, grad,
// rad or turn for angles) or be a calc(). SVG's own syntax, which CSS does
// not accept in places (rotate with a center, arguments without commas),
// is accepted as well. An element of an SVG is flat: of a list with 3D
// functions what stays is the 2D part of their product with the origin, whose
// perspective row is dropped, not applied (Blink's
// AffineTransform::FromTransform).
func parseCSSTransform(s string) (cssTransform, bool) {
	none := cssTransform{t: gfx.Identity}
	s = strings.TrimSpace(s)
	if strings.EqualFold(s, "none") {
		return none, true
	}
	var fns []cssFn
	for i := skipSpace(s, 0); i < len(s); i = skipSpace(s, i) {
		j := i
		for j < len(s) && (s[j] >= 'a' && s[j] <= 'z' || s[j] >= 'A' && s[j] <= 'Z' || s[j] == '3') {
			j++
		}
		if j >= len(s) || s[j] != '(' || len(fns) >= maxTransformFns {
			return none, false
		}
		fn := cssFn{name: strings.ToLower(s[i:j])}
		for i = skipSpace(s, j+1); ; i = skipSep(s, i) {
			if i >= len(s) || len(fn.args) > 16 {
				return none, false
			}
			if s[i] == ')' {
				i++
				break
			}
			a, k, ok := scanArg(s, i)
			if !ok {
				return none, false
			}
			fn.args, i = append(fn.args, a), k
		}
		if !fn.valid() {
			return none, false
		}
		fns = append(fns, fn)
	}
	return transformFns(fns)
}

// transformFns returns the transform of a list of functions; ok is false if it
// is not finite.
func transformFns(fns []cssFn) (m cssTransform, ok bool) {
	if len(fns) == 0 {
		return cssTransform{t: gfx.Identity}, true
	}
	relative := false
	m.fns = fns
	for i := range fns {
		relative = relative || fns[i].relative()
		m.solid = m.solid || fns[i].solid()
	}
	m.t = m.about(origin{}, viewport{}, fonts{defaultFontSize, defaultFontSize})
	if !relative && !m.solid {
		m.fns = nil
	}
	return m, m.t.IsFinite()
}

// The properties translate, rotate and scale (CSS Transforms 2, section 5),
// which apply in this order before transform, about the same origin. As in
// Chromium they apply also before the transform attribute.
const (
	moveTranslate = iota
	moveRotate
	moveScale
)

// parseMove parses the value of one of them as a transform function, without a
// name for none.
func parseMove(prop int, value string) (cssFn, bool) {
	value = strings.TrimSpace(value)
	if strings.EqualFold(value, "none") {
		return cssFn{}, true
	}
	var args []cssArg
	axis := -1 // a letter in the place of the axis of a rotation
	for i, t := range splitTop(value, cssSpace) {
		if k := strings.Index("xyz", strings.ToLower(t)); prop == moveRotate && len(t) == 1 && k >= 0 && axis < 0 && i < 2 {
			axis = k
			continue
		}
		a, end, ok := scanArg(t, 0)
		if !ok || end != len(t) || len(args) == 4 {
			return cssFn{}, false
		}
		if prop == moveTranslate && a.kind == calcNumber && (a.v != 0 || isCalc(t, 0)) {
			return cssFn{}, false
		}
		args = append(args, a)
	}
	fn := cssFn{args: args}
	switch n := len(args); {
	case n == 0:
		return cssFn{}, false
	case prop == moveTranslate:
		fn.name = "translate"
		if n == 3 {
			fn.name = "translate3d"
		}
	case prop == moveScale:
		fn.name = "scale"
		if n == 3 {
			fn.name = "scale3d"
		}
	default:
		if args[0].kind == calcAngle { // the axis may come first or last
			fn.args = append(args[1:n:n], args[0])
		}
		if fn.args[n-1].kind != calcAngle {
			return cssFn{}, false
		}
		switch {
		case n == 1 && (axis < 0 || axis == 2):
			fn.name = "rotate"
		case n == 1:
			fn.name = [...]string{"rotatex", "rotatey"}[axis]
		case axis < 0:
			fn.name = "rotate3d"
		}
	}
	return fn, fn.valid()
}

// applyMoves puts the properties of parseMove before the transform of e.
func (d *decls) applyMoves(e *element) {
	if d.moves == nil {
		return
	}
	var fns []cssFn
	for _, f := range d.moves {
		if f.name != "" {
			fns = append(fns, f)
		}
	}
	if len(fns) == 0 {
		return
	}
	t, _ := ownTransform(e, d)
	if t.fns != nil {
		fns = append(fns, t.fns...)
	} else if t.t != gfx.Identity {
		m := cssFn{name: "matrix", args: make([]cssArg, 6)}
		for i, v := range t.t {
			m.args[i].v = v
		}
		fns = append(fns, m)
	}
	if t, ok := transformFns(fns); ok {
		d.cssTransform, d.hasCSSTransform = t, true
	}
}

// maxTransformFns bounds the functions of a transform list.
const maxTransformFns = 256

// cssFn is a transform function with its arguments.
type cssFn struct {
	name string
	args []cssArg
}

// cssArg is a number (kind calcNumber), a length (l) or an angle, in
// degrees, as written: with a unit or not, or in a calc().
type cssArg struct {
	kind calcKind
	v    float32
	l    length
	pct  bool // a percentage alone
}

// scanArg scans an argument of a transform function at s[i:].
func scanArg(s string, i int) (cssArg, int, bool) {
	if isCalc(s, i) {
		c, j, ok := scanCalc(s, i)
		l, _ := c.length()
		a := cssArg{kind: c.kind, v: float32(c.v), l: l}
		if a.pct = c.kind == calcLength && !c.unit; a.pct {
			a.v = float32(c.pct)
		}
		return a, j, ok
	}
	v, j, ok := scanNumber(s, i)
	if !ok {
		return cssArg{}, i, false
	}
	k := unitEnd(s, j)
	unit := strings.ToLower(s[j:k])
	if deg, ok := angleUnits[unit]; ok {
		return cssArg{kind: calcAngle, v: float32(float64(float32(v)) * deg)}, k, true
	}
	if unit == "" {
		return cssArg{v: float32(v), l: length{v: float32(v)}}, k, true
	}
	u, ok := units[unit]
	return cssArg{kind: calcLength, v: float32(v), l: length{v: float32(v), u: u}, pct: u == uPercent}, k, ok
}

// Argument types of the transform functions.
const (
	argNumber  = 'n'
	argFactor  = 'f' // a number or a percentage
	argAngle   = 'a' // an angle; a number is degrees (SVG)
	argAngle3  = 'A' // an angle, or 0
	argLength  = 'l' // a length or a percentage; a number is px (SVG)
	argLength3 = 'L' // a length, or 0
	argDepth   = 'd' // a length, 0 or more
)

// cssFns gives the arguments of each function: a letter each, and after a
// '|' the ones that may be left out. A second list, after a '/', is SVG's.
var cssFns = map[string]string{
	"matrix": "nnnnnn", "translate": "l|l", "translatex": "l", "translatey": "l",
	"scale": "f|f", "scalex": "f", "scaley": "f", "rotate": "a/all", "skew": "a|a", "skewx": "a", "skewy": "a",
	"translatez": "L", "translate3d": "llL", "scalez": "f", "scale3d": "fff", "rotatez": "A",
	"rotatex": "A", "rotatey": "A", "rotate3d": "nnnA", "perspective": "d", "matrix3d": "nnnnnnnnnnnnnnnn",
}

func (f *cssFn) valid() bool {
	sig, ok := cssFns[f.name]
	if !ok {
		return false
	}
	sig, other, _ := strings.Cut(sig, "/")
	if other != "" && len(f.args) == len(other) {
		sig = other
	}
	req, opt, _ := strings.Cut(sig, "|")
	if len(f.args) < len(req) || len(f.args) > len(req)+len(opt) {
		return false
	}
	for i := range f.args {
		a := &f.args[i]
		zero := a.kind == calcNumber && a.v == 0
		switch (req + opt)[i] {
		case argNumber:
			ok = a.kind == calcNumber
		case argFactor:
			if ok = a.kind == calcNumber || a.pct; a.pct {
				a.v /= 100
			}
		case argAngle:
			ok = a.kind != calcLength
		case argAngle3:
			ok = a.kind == calcAngle || zero
		case argLength:
			ok = a.kind != calcAngle
		case argLength3:
			ok = a.kind == calcLength && a.l.isAbsolute() || zero
		case argDepth:
			ok = a.kind == calcLength && a.l.isAbsolute() && !a.l.negative() || zero
		}
		if !ok {
			return false
		}
	}
	return true
}

// relative reports whether f depends on the reference box or on a font.
func (f *cssFn) relative() bool {
	for i, a := range f.args {
		// (Percentages of factors are numbers by now.)
		if strings.HasPrefix(f.name, "translate") || f.name == "rotate" && i > 0 {
			switch a.l.u {
			case uPercent, uEm, uEx, uRem, uCalc:
				return true
			}
		}
	}
	return false
}

// solid reports a function that may turn a list out of its plane, or that
// only shows with one that does or about an origin out of it.
func (f *cssFn) solid() bool {
	switch f.name {
	case "rotatex", "rotatey", "rotate3d", "matrix3d", "translatez", "translate3d", "scalez", "scale3d", "perspective":
		return true
	}
	return false
}

// flat returns the transform of a 2D function, with its lengths in vp and f.
func (f *cssFn) flat(vp viewport, fs fonts) gfx.Affine {
	a := f.args
	x := func(i int) float32 { return a[i].l.resolve(axisX, vp, fs) }
	y := func(i int) float32 { return a[i].l.resolve(axisY, vp, fs) }
	switch f.name {
	case "matrix":
		return gfx.Affine{a[0].v, a[1].v, a[2].v, a[3].v, a[4].v, a[5].v}
	case "translate":
		if len(a) == 1 {
			return gfx.Translate(x(0), 0)
		}
		return gfx.Translate(x(0), y(1))
	case "translatex":
		return gfx.Translate(x(0), 0)
	case "translatey":
		return gfx.Translate(0, y(0))
	case "scale":
		if len(a) == 1 {
			return gfx.Scale(a[0].v, a[0].v)
		}
		return gfx.Scale(a[0].v, a[1].v)
	case "scalex":
		return gfx.Scale(a[0].v, 1)
	case "scaley":
		return gfx.Scale(1, a[0].v)
	case "rotate", "rotatez":
		if len(a) == 3 {
			c := gfx.Pt(x(1), y(2))
			return gfx.Translate(c.X, c.Y).Mul(rotateDeg(a[0].v)).Mul(gfx.Translate(-c.X, -c.Y))
		}
		return rotateDeg(a[0].v)
	case "skew", "skewx":
		t := gfx.Affine{1, 0, tanDeg(a[0].v), 1, 0, 0}
		if len(a) == 2 {
			t[1] = tanDeg(a[1].v)
		}
		return t
	case "skewy":
		return gfx.Affine{1, tanDeg(a[0].v), 0, 1, 0, 0}
	}
	return gfx.Identity
}

// mat4 is a 3D transform, as the columns of a 4x4 matrix.
type mat4 [4][4]float64

var identity4 = mat4{{1, 0, 0, 0}, {0, 1, 0, 0}, {0, 0, 1, 0}, {0, 0, 0, 1}}

func move4(x, y, z float32) mat4 {
	m := identity4
	m[3] = [4]float64{float64(x), float64(y), float64(z), 1}
	return m
}

func (a *mat4) mul(b *mat4) mat4 {
	var m mat4
	for c := range m {
		for r := range m[c] {
			m[c][r] = float64(a[0][r]*b[c][0]) + float64(a[1][r]*b[c][1]) + float64(a[2][r]*b[c][2]) + float64(a[3][r]*b[c][3])
		}
	}
	return m
}

// solid3 returns the transform of any function.
func (f *cssFn) solid3(vp viewport, fs fonts) mat4 {
	a, m := f.args, identity4
	z := func(i int) float32 { return a[i].l.resolve(axisX, viewport{}, fs) }
	switch f.name {
	case "translatez":
		return move4(0, 0, z(0))
	case "translate3d":
		return move4(a[0].l.resolve(axisX, vp, fs), a[1].l.resolve(axisY, vp, fs), z(2))
	case "scalez":
		m[2][2] = float64(a[0].v)
	case "scale3d":
		m[0][0], m[1][1], m[2][2] = float64(a[0].v), float64(a[1].v), float64(a[2].v)
	case "rotatex":
		return turn3(1, 0, 0, a[0].v)
	case "rotatey":
		return turn3(0, 1, 0, a[0].v)
	case "rotate3d":
		return turn3(float64(a[0].v), float64(a[1].v), float64(a[2].v), a[3].v)
	case "perspective":
		m[2][3] = -1 / float64(max(z(0), 1)) // (CSS Transforms 2, section 13.1)
	case "matrix3d":
		for i := range m {
			for j := range m[i] {
				m[i][j] = float64(a[4*i+j].v)
			}
		}
	default:
		t := f.flat(vp, fs)
		m[0][0], m[0][1], m[1][0], m[1][1] = float64(t[0]), float64(t[1]), float64(t[2]), float64(t[3])
		m[3][0], m[3][1] = float64(t[4]), float64(t[5])
	}
	return m
}

// turn3 returns a rotation about the axis (x, y, z), a direction; none is no
// rotation (CSS Transforms 2, section 14).
func turn3(x, y, z float64, deg float32) mat4 {
	l := math.Sqrt(float64(x*x) + float64(y*y) + float64(z*z))
	if l == 0 {
		return identity4
	}
	x, y, z = x/l, y/l, z/l
	s32, c32 := sinCosDeg(deg)
	s, c := float64(s32), float64(c32)
	k := 1 - c
	xy, xz, yz := float64(float64(x*y)*k), float64(float64(x*z)*k), float64(float64(y*z)*k)
	return mat4{
		{float64(float64(x*x)*k) + c, xy + float64(z*s), xz - float64(y*s), 0},
		{xy - float64(z*s), float64(float64(y*y)*k) + c, yz + float64(x*s), 0},
		{xz + float64(y*s), yz - float64(x*s), float64(float64(z*z)*k) + c, 0},
		{0, 0, 0, 1},
	}
}
