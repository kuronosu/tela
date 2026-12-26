package svg

import (
	"math"
	"strings"
)

// calc(), min(), max() and clamp() (CSS Values 4): sums, products and
// quotients of numbers, lengths, percentages and angles, wherever a length is
// read, attributes included (as Chromium), and in the arguments of a CSS
// transform. The relative parts stay apart until they are resolved, and so
// does a comparison between them (calcTerm).

// calcSum is the relative part of a calculated length (length.v is the px).
type calcSum struct {
	pct, em, rem float32
	terms        *[]calcTerm // nil: none
}

// hasPct reports whether the length depends on a viewport.
func (s *calcSum) hasPct() bool { return s.pct != 0 || s.terms != nil && termsHavePct(*s.terms) }

// calcTerm is k times the least (or with most the greatest) of args.
type calcTerm struct {
	k    float64
	most bool
	args []calcVal
}

// maxCalcDepth bounds the nesting of parentheses, and maxCalcLen the bytes of
// a calculation, which costs much more to read than a number (maxWork).
const (
	maxCalcDepth = 32
	maxCalcLen   = 4096
)

type calcKind uint8

const (
	calcNumber calcKind = iota
	calcLength
	calcAngle // in degrees
)

// calcVal is a value inside a calculation.
type calcVal struct {
	kind       calcKind
	v          float64 // the number, px or degrees
	pct, em, r float64
	unit       bool // a calcLength that has more than percentages
	terms      []calcTerm
}

func (a calcVal) finite() bool {
	for _, x := range [...]float64{a.v, a.pct, a.em, a.r} {
		if math.IsNaN(x) || math.Abs(x) > maxAbs {
			return false
		}
	}
	for _, t := range a.terms { // (its args are)
		if math.IsNaN(t.k) || math.Abs(t.k) > maxAbs {
			return false
		}
	}
	return true
}

func (a calcVal) scale(k float64) calcVal {
	b := calcVal{a.kind, float64(a.v * k), float64(a.pct * k), float64(a.em * k), float64(a.r * k), a.unit, nil}
	for _, t := range a.terms {
		t.k = float64(t.k * k)
		b.terms = append(b.terms, t)
	}
	return b
}

// add returns a + b, which are of the same kind.
func (a calcVal) add(b calcVal) calcVal {
	terms := a.terms[:len(a.terms):len(a.terms)]
	return calcVal{a.kind, a.v + b.v, a.pct + b.pct, a.em + b.em, a.r + b.r, a.unit || b.unit, append(terms, b.terms...)}
}

func (a *calcVal) hasPct() bool { return a.pct != 0 || termsHavePct(a.terms) }

func termsHavePct(terms []calcTerm) bool {
	for _, t := range terms {
		for i := range t.args {
			if t.args[i].hasPct() {
				return true
			}
		}
	}
	return false
}

// in returns the value of a where 1% is pct and the fonts are f.
func (a *calcVal) in(pct float64, f fonts) float64 {
	return a.v + float64(a.pct*pct) + float64(a.em*float64(f.em)) + float64(a.r*float64(f.rem)) + termsIn(a.terms, pct, f)
}

func termsIn(terms []calcTerm, pct float64, f fonts) float64 {
	var sum float64
	for _, t := range terms {
		best := t.args[0].in(pct, f)
		for i := range t.args[1:] {
			if v := t.args[i+1].in(pct, f); t.most {
				best = max(best, v)
			} else {
				best = min(best, v)
			}
		}
		// (Nested products must not reach the infinite.)
		sum += float64(t.k * min(max(best, -maxAbs), maxAbs))
	}
	return min(max(sum, -maxAbs), maxAbs)
}

// withFonts returns a with its fonts resolved: px and percentages.
func (a calcVal) withFonts(f fonts) calcVal {
	b := calcVal{kind: a.kind, v: a.v + float64(a.em*float64(f.em)) + float64(a.r*float64(f.rem)), pct: a.pct, unit: a.unit}
	for _, t := range a.terms {
		args := make([]calcVal, len(t.args))
		for i := range args {
			args[i] = t.args[i].withFonts(f)
		}
		b = b.add(extreme(args, t.most).scale(t.k))
	}
	return b
}

// extreme returns the least or the greatest of args, which are of the same
// kind, at once if they have only one unit: that of a percentage and of a font
// is not negative.
func extreme(args []calcVal, most bool) calcVal {
	var px, pct, em, rem, terms, unit bool
	for i := range args {
		a := &args[i]
		px, pct, em, rem = px || a.v != 0, pct || a.pct != 0, em || a.em != 0, rem || a.r != 0
		terms, unit = terms || a.terms != nil, unit || a.unit
	}
	n := 0
	for _, has := range [...]bool{px, pct, em, rem} {
		if has {
			n++
		}
	}
	if n > 1 || terms {
		return calcVal{kind: args[0].kind, unit: unit, terms: []calcTerm{{1, most, args}}}
	}
	best := args[0]
	for _, a := range args[1:] {
		if d := a.v + a.pct + a.em + a.r - (best.v + best.pct + best.em + best.r); most && d > 0 || !most && d < 0 {
			best = a
		}
	}
	best.unit = unit
	return best
}

// length returns a as a length; ok is false for an angle. A number is user
// units, as an SVG length without a unit.
func (a calcVal) length() (length, bool) {
	l := length{v: float32(a.v), u: uCalc, sum: calcSum{pct: float32(a.pct), em: float32(a.em), rem: float32(a.r)}}
	if a.terms != nil {
		l.sum.terms = &a.terms
	}
	return l, a.kind != calcAngle
}

// calcOf returns the value of a uCalc length.
func (l length) calcOf() calcVal {
	a := calcVal{kind: calcLength, v: float64(l.v), pct: float64(l.sum.pct), em: float64(l.sum.em), r: float64(l.sum.rem)}
	if l.sum.terms != nil {
		a.terms = *l.sum.terms
	}
	return a
}

// mathFuncs are the functions of a calculation, with their parenthesis.
var mathFuncs = [...]string{"calc(", "min(", "max(", "clamp("}

// mathFunc returns the function that starts at s[i:], or "".
func mathFunc(s string, i int) string {
	if i >= len(s) || strings.IndexByte("cCmM", s[i]) < 0 {
		return ""
	}
	for _, f := range mathFuncs {
		if len(s)-i >= len(f) && strings.EqualFold(s[i:i+len(f)], f) {
			return f
		}
	}
	return ""
}

// isCalc reports whether a calculation starts at s[i:].
func isCalc(s string, i int) bool { return mathFunc(s, i) != "" }

// isCalcNumber reports whether s is a calculation of a number, which CSS does
// not take for a length even where it takes a number without a unit.
func isCalcNumber(s string) bool {
	if !isCalc(s, 0) {
		return false
	}
	v, _, ok := scanCalc(s, 0)
	return ok && v.kind == calcNumber
}

// scanCalc scans the calculation at s[i:] (isCalc).
func scanCalc(s string, i int) (calcVal, int, bool) {
	p := calcParser{s: s[:min(len(s), i+maxCalcLen)], i: i}
	v, ok := p.value(0)
	if !ok || !v.finite() {
		return calcVal{}, i, false
	}
	return v, p.i, true
}

type calcParser struct {
	s string
	i int
}

// sum parses terms joined by + and -, which need white space on both sides,
// up to and with the closing parenthesis, or a comma if there may be one; end
// is which.
func (p *calcParser) sum(depth int, comma bool) (a calcVal, end byte, ok bool) {
	if depth > maxCalcDepth {
		return a, 0, false
	}
	a, ok = p.product(depth)
	for ok {
		j := skipSpace(p.s, p.i)
		if j >= len(p.s) {
			return a, 0, false
		}
		op := p.s[j]
		if op == ')' || op == ',' && comma {
			p.i = j + 1
			return a, op, true
		}
		if op != '+' && op != '-' || j == p.i || j+1 >= len(p.s) || !isSpace(p.s[j+1]) {
			return a, 0, false
		}
		p.i = j + 1
		var b calcVal
		if b, ok = p.product(depth); !ok || a.kind != b.kind {
			return a, 0, false
		}
		if op == '-' {
			b = b.scale(-1)
		}
		a = a.add(b)
	}
	return a, 0, false
}

// function parses the arguments of the function name (mathFuncs).
func (p *calcParser) function(name string, depth int) (calcVal, bool) {
	var args []calcVal
	if name == "clamp(" {
		return p.clamp(depth)
	}
	for end := byte(','); end == ','; {
		var a calcVal
		var ok bool
		if a, end, ok = p.sum(depth, name != "calc("); !ok || !a.finite() || len(args) > 0 && a.kind != args[0].kind {
			return a, false
		}
		args = append(args, a)
	}
	if name == "calc(" {
		return args[0], true
	}
	return extreme(args, name == "max("), true
}

// clamp parses the arguments of clamp(), whose bounds may be none.
func (p *calcParser) clamp(depth int) (calcVal, bool) {
	var args [3]calcVal
	var none [3]bool
	for i := range args {
		var end byte
		ok := false
		j := skipSpace(p.s, p.i)
		if k := identEnd(p.s, j); i != 1 && strings.EqualFold(p.s[j:k], "none") {
			if j = skipSpace(p.s, k); j < len(p.s) {
				none[i], end, ok, p.i = true, p.s[j], true, j+1
			}
		} else {
			args[i], end, ok = p.sum(depth, true)
		}
		if !ok || !args[i].finite() || end != ",,)"[i] {
			return calcVal{}, false
		}
	}
	a := args[1]
	if !none[0] && args[0].kind != a.kind || !none[2] && args[2].kind != a.kind {
		return calcVal{}, false
	}
	if !none[2] {
		a = extreme([]calcVal{a, args[2]}, false)
	}
	if !none[0] {
		a = extreme([]calcVal{args[0], a}, true)
	}
	return a, true
}

// product parses factors joined by * and /.
func (p *calcParser) product(depth int) (calcVal, bool) {
	a, ok := p.value(depth)
	for ok {
		j := skipSpace(p.s, p.i)
		if j >= len(p.s) || p.s[j] != '*' && p.s[j] != '/' {
			return a, true
		}
		p.i = j + 1
		var b calcVal
		if b, ok = p.value(depth); !ok {
			return a, false
		}
		switch {
		case p.s[j] == '/':
			if b.kind != calcNumber || b.v == 0 {
				return a, false
			}
			a = a.scale(1 / b.v)
		case b.kind == calcNumber:
			a = a.scale(b.v)
		case a.kind == calcNumber:
			a = b.scale(a.v)
		default:
			return a, false
		}
	}
	return a, false
}

// value parses a number with its unit, or a parenthesized sum, or a function.
func (p *calcParser) value(depth int) (calcVal, bool) {
	p.i = skipSpace(p.s, p.i)
	if p.i < len(p.s) && p.s[p.i] == '(' {
		p.i++
		a, _, ok := p.sum(depth+1, false)
		return a, ok
	}
	if f := mathFunc(p.s, p.i); f != "" {
		p.i += len(f)
		return p.function(f, depth+1)
	}
	v, j, ok := scanNumber(p.s, p.i)
	if !ok {
		return calcVal{}, false
	}
	k := unitEnd(p.s, j)
	name := strings.ToLower(p.s[j:k])
	p.i = k
	if name == "" {
		return calcVal{v: v}, true
	}
	if deg, ok := angleUnits[name]; ok {
		return calcVal{kind: calcAngle, v: float64(v * deg)}, true
	}
	switch u := units[name]; u {
	case uNone:
		return calcVal{}, false
	case uPercent:
		return calcVal{kind: calcLength, pct: v}, true
	case uEm:
		return calcVal{kind: calcLength, em: v, unit: true}, true
	case uEx:
		return calcVal{kind: calcLength, em: v / 2, unit: true}, true
	case uRem:
		return calcVal{kind: calcLength, r: v, unit: true}, true
	default:
		px := length{v: 1, u: u}.resolve(axisX, viewport{}, fonts{})
		return calcVal{kind: calcLength, v: float64(v * float64(px)), unit: true}, true
	}
}

// angleUnits are the CSS angle units in degrees.
var angleUnits = map[string]float64{"deg": 1, "grad": 0.9, "rad": 180 / math.Pi, "turn": 360}

// unitEnd returns the end of the unit that starts at s[j].
func unitEnd(s string, j int) int {
	for j < len(s) && (s[j] == '%' || s[j] >= 'a' && s[j] <= 'z' || s[j] >= 'A' && s[j] <= 'Z') {
		j++
	}
	return j
}

// splitTop splits s at the bytes of sep that are outside parentheses and
// quotes, and drops empty parts when sep is white space.
func splitTop(s, sep string) []string {
	var out []string
	depth, start := 0, 0
	var quote byte
	spaces := strings.ContainsAny(sep, " ")
	add := func(end int) {
		if part := s[start:end]; part != "" || !spaces {
			out = append(out, part)
		}
	}
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case quote != 0:
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '(':
			depth++
		case c == ')':
			depth = max(depth-1, 0)
		case depth == 0 && strings.IndexByte(sep, c) >= 0:
			add(i)
			start = i + 1
		}
	}
	add(len(s))
	return out
}

const cssSpace = " \t\r\n\f"
