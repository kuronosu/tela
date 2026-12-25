package svg

import (
	"math"
	"strings"
)

// calc() (CSS Values 4): sums, products and quotients of numbers, lengths,
// percentages and angles, wherever a length is read, attributes included
// (as Chromium), and in the arguments of a CSS transform. The relative parts
// stay apart until they are resolved. min(), max() and clamp() are not read.

// calcSum is the relative part of a calculated length (length.v is the px).
type calcSum struct{ pct, em, rem float32 }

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
}

func (a calcVal) finite() bool {
	for _, x := range [...]float64{a.v, a.pct, a.em, a.r} {
		if math.IsNaN(x) || math.Abs(x) > maxAbs {
			return false
		}
	}
	return true
}

func (a calcVal) scale(k float64) calcVal {
	return calcVal{a.kind, float64(a.v * k), float64(a.pct * k), float64(a.em * k), float64(a.r * k), a.unit}
}

// length returns a as a length; ok is false for an angle. A number is user
// units, as an SVG length without a unit.
func (a calcVal) length() (length, bool) {
	return length{v: float32(a.v), u: uCalc, sum: calcSum{float32(a.pct), float32(a.em), float32(a.r)}}, a.kind != calcAngle
}

// isCalc reports whether a calc() starts at s[i:].
func isCalc(s string, i int) bool {
	return len(s)-i >= 5 && (s[i] == 'c' || s[i] == 'C') && strings.EqualFold(s[i:i+5], "calc(")
}

// isCalcNumber reports whether s is a calculation of a number, which CSS does
// not take for a length even where it takes a number without a unit.
func isCalcNumber(s string) bool {
	if !isCalc(s, 0) {
		return false
	}
	v, _, ok := scanCalc(s, 0)
	return ok && v.kind == calcNumber
}

// scanCalc scans the calc() at s[i:] (isCalc).
func scanCalc(s string, i int) (calcVal, int, bool) {
	p := calcParser{s: s[:min(len(s), i+maxCalcLen)], i: i + len("calc(")}
	v, ok := p.sum(0)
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
// up to and with the closing parenthesis.
func (p *calcParser) sum(depth int) (calcVal, bool) {
	if depth > maxCalcDepth {
		return calcVal{}, false
	}
	a, ok := p.product(depth)
	for ok {
		j := skipSpace(p.s, p.i)
		if j >= len(p.s) {
			return a, false
		}
		op := p.s[j]
		if op == ')' {
			p.i = j + 1
			return a, true
		}
		if op != '+' && op != '-' || j == p.i || j+1 >= len(p.s) || !isSpace(p.s[j+1]) {
			return a, false
		}
		p.i = j + 1
		var b calcVal
		if b, ok = p.product(depth); !ok || a.kind != b.kind {
			return a, false
		}
		if op == '-' {
			b = b.scale(-1)
		}
		a.v, a.pct, a.em, a.r, a.unit = a.v+b.v, a.pct+b.pct, a.em+b.em, a.r+b.r, a.unit || b.unit
	}
	return a, false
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

// value parses a number with its unit, or a parenthesized sum.
func (p *calcParser) value(depth int) (calcVal, bool) {
	p.i = skipSpace(p.s, p.i)
	switch {
	case p.i < len(p.s) && p.s[p.i] == '(':
		p.i++
		return p.sum(depth + 1)
	case isCalc(p.s, p.i):
		p.i += len("calc(")
		return p.sum(depth + 1)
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
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '(':
			depth++
		case c == ')':
			depth--
		case depth == 0 && strings.IndexByte(sep, c) >= 0:
			add(i)
			start = i + 1
		}
	}
	add(len(s))
	return out
}

const cssSpace = " \t\r\n\f"
