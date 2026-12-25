// The parsing of this file follows React Aria's NumberParser
// (https://github.com/adobe/react-spectrum, packages/@internationalized/number),
// and its steps react-stately's useNumberFieldState, Copyright 2020 Adobe,
// licensed under the Apache License, Version 2.0. See THIRD_PARTY.md.

package kit

import (
	"math"
	"math/big"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/kuronosu/tela/i18n"
)

// This file holds the arithmetic and the texts of [NumberInput]. The numbers
// are exact (big.Rat): a float64 is the shortest decimal that names it, so 0.1
// and 0.2 make 0.3, and an int64 has all its digits.

// number is what a NumberInput may hold: any integer or float type.
type number interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 | ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~float32 | ~float64
}

// ratOf returns v exactly, nil for a float that is not finite.
func ratOf[T number](v T) *big.Rat {
	x := reflect.ValueOf(v)
	switch {
	case x.CanInt():
		return new(big.Rat).SetInt64(x.Int())
	case x.CanUint():
		return new(big.Rat).SetUint64(x.Uint())
	}
	f := x.Float()
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	r, _ := new(big.Rat).SetString(strconv.FormatFloat(f, 'e', -1, x.Type().Bits()))
	return r
}

// numberOf returns the T nearest to r, which is within T's bounds.
func numberOf[T number](r *big.Rat) T {
	var v T
	x := reflect.ValueOf(&v).Elem()
	switch {
	case x.CanInt():
		x.SetInt(roundRat(r).Int64())
	case x.CanUint():
		x.SetUint(roundRat(r).Uint64())
	case x.Type().Bits() == 32:
		f, _ := r.Float32()
		x.SetFloat(float64(f))
	default:
		f, _ := r.Float64()
		x.SetFloat(f)
	}
	return v
}

// isFloat reports whether T has decimals.
func isFloat[T number]() bool { return reflect.TypeFor[T]().Kind() >= reflect.Float32 }

// boundsOf returns the ends of T.
func boundsOf[T number]() (lo, hi *big.Rat) {
	t := reflect.TypeFor[T]()
	bits := uint(t.Bits())
	power := func(n uint) *big.Int { return new(big.Int).Lsh(big.NewInt(1), n) }
	less := func(i *big.Int) *big.Rat { return new(big.Rat).SetInt(i.Sub(i, big.NewInt(1))) }
	switch x := reflect.Zero(t); {
	case x.CanInt():
		return new(big.Rat).SetInt(new(big.Int).Neg(power(bits - 1))), less(power(bits - 1))
	case x.CanUint():
		return new(big.Rat), less(power(bits))
	case bits == 32:
		hi = new(big.Rat).SetFloat64(math.MaxFloat32)
	default:
		hi = new(big.Rat).SetFloat64(math.MaxFloat64)
	}
	return new(big.Rat).Neg(hi), hi
}

// roundRat returns the integer nearest to r, ties away from zero.
func roundRat(r *big.Rat) *big.Int {
	half := big.NewRat(1, 2)
	if r.Sign() < 0 {
		half.Neg(half)
	}
	sum := half.Add(half, r)
	return new(big.Int).Quo(sum.Num(), sum.Denom())
}

func floorRat(r *big.Rat) *big.Int { // Div rounds down, the denominator being positive
	return new(big.Int).Div(r.Num(), r.Denom())
}

func ceilRat(r *big.Rat) *big.Int {
	i := floorRat(new(big.Rat).Neg(r))
	return i.Neg(i)
}

// numberSteps is where a NumberInput may go: its limits and the multiples of
// its step.
type numberSteps struct {
	lo, hi *big.Rat // the limits, those of the type where it has none
	base   *big.Rat // what the steps are counted from: Min, or 0
	step   *big.Rat // positive
}

func newNumberSteps[T number](lo, hi *T, step T) numberSteps {
	s := numberSteps{base: new(big.Rat), step: ratOf(step)}
	s.lo, s.hi = boundsOf[T]()
	if s.step == nil || s.step.Sign() <= 0 {
		s.step = big.NewRat(1, 1)
	}
	if lo != nil {
		if r := ratOf(*lo); r != nil {
			s.lo, s.base = r, r
		}
	}
	if hi != nil {
		if r := ratOf(*hi); r != nil {
			s.hi = r
		}
	}
	return s
}

// clamp keeps v in the limits. The upper one wins when they cross, as in React
// Aria.
func (s numberSteps) clamp(v *big.Rat) *big.Rat {
	if v.Cmp(s.lo) < 0 {
		v = s.lo
	}
	if v.Cmp(s.hi) > 0 {
		v = s.hi
	}
	return v
}

func (s numberSteps) contains(v *big.Rat) bool { return s.clamp(v).Cmp(v) == 0 }

// from returns the value n steps above v, or below for a negative n, and false
// when there is none: the first step goes to the next multiple, and those that do
// not fit are left out.
func (s numberSteps) from(v *big.Rat, n int64) (*big.Rat, bool) {
	at := func(x *big.Rat) *big.Rat {
		q := new(big.Rat).Sub(x, s.base)
		return q.Quo(q, s.step)
	}
	first, last := ceilRat(at(s.lo)), floorRat(at(s.hi))
	var k *big.Int
	if n > 0 {
		k = floorRat(at(v))
	} else {
		k = ceilRat(at(v))
	}
	k.Add(k, big.NewInt(n))
	if k.Cmp(first) < 0 {
		k = first
	}
	if k.Cmp(last) > 0 {
		k = last
	}
	to := new(big.Rat).SetInt(k)
	to = s.clamp(to.Mul(to, s.step).Add(to, s.base))
	return to, to.Cmp(v) == int(n/max(n, -n))
}

// numberText is how a language writes numbers: what i18n makes of a few of them,
// as React Aria's NumberParser learns it from Intl.NumberFormat.
type numberText struct {
	f              i18n.Formatter
	digits         [10]string
	decimal, group string
	before, after  string // around a negative number
}

// newNumberText returns the texts of f in a field that is right to left or not.
func newNumberText(f i18n.Formatter, rtl bool) *numberText {
	t := &numberText{f: f}
	for i := range t.digits {
		t.digits[i] = f.Number(float64(i))
	}
	between := func(s, a, b string) string {
		_, s, _ = strings.Cut(s, a)
		s, _, _ = strings.Cut(s, b)
		return s
	}
	t.decimal = between(f.Number(0.5), t.digits[0], t.digits[5])
	t.group = between(f.Number(1e9), t.digits[1], t.digits[0])
	t.before, t.after, _ = strings.Cut(f.Number(-1), t.digits[1])
	if rtl && (t.before == "-" || t.before == "−") {
		// A language that is written left to right has no mark for its sign, which
		// would be drawn after the number: "5-".
		t.before = "\u200e" + t.before
	}
	return t
}

// format writes r, a decimal number of any length, with its digits in groups
// and as many decimals as it has, or places if they are more.
func (t *numberText) format(r *big.Rat, places int) string {
	n, _ := r.FloatPrec()
	n = max(n, places)
	whole, fraction, _ := strings.Cut(new(big.Rat).Abs(r).FloatString(n), ".")
	var b strings.Builder
	if r.Sign() < 0 {
		b.WriteString(t.before)
	}
	// The groups are those of the power of ten with as many digits.
	i := 0
	for _, c := range t.f.Number(math.Pow10(len(whole) - 1)) {
		if s := string(c); s == t.digits[0] || s == t.digits[1] {
			b.WriteString(t.digits[whole[i]-'0'])
			i++
		} else {
			b.WriteRune(c)
		}
	}
	if fraction != "" {
		b.WriteString(t.decimal)
		for _, c := range fraction {
			b.WriteString(t.digits[c-'0'])
		}
	}
	if r.Sign() < 0 {
		b.WriteString(t.after)
	}
	return b.String()
}

// normal returns what the user wrote as the ASCII digits, '-', '.' for the
// decimal separator and ',' for that of the groups. A point or a comma that is
// neither in the language is of the decimals. ok is false for a character that is in
// no number.
func (t *numberText) normal(s string) (_ string, ok bool) {
	arabic := t.decimal == "٫"
	space := t.group == "\u202f" || t.group == "\u00a0"
	quote := t.group == "'" || t.group == "’"
	var b strings.Builder
	for _, c := range s {
		switch x := string(c); {
		case c >= '0' && c <= '9':
			b.WriteRune(c)
		case c == '\u200e' || c == '\u200f' || c == '\u061c': // the marks of a sign
		case c == '-' || c == '−':
			b.WriteByte('-')
		// Keyboards do not have every separator: Arabic is written with , and .
		// too, and the narrow space and the ’ with the plain ones.
		case x == t.decimal || arabic && (c == ',' || c == '،'):
			b.WriteByte('.')
		case x == t.group || arabic && c == '.' || quote && (c == '\'' || c == '’') ||
			space && (c == ' ' || c == '\u00a0' || c == '\u202f'):
			b.WriteByte(',')
		case c == '.' || c == ',':
			b.WriteByte('.')
		default:
			d := digitIn(t.digits, x)
			if d < 0 {
				return "", false
			}
			b.WriteByte('0' + byte(d))
		}
	}
	return b.String(), true
}

func digitIn(digits [10]string, s string) int {
	for i, d := range digits {
		if d == s {
			return i
		}
	}
	return -1
}

// accepts reports whether s is a number or may become one: a sign, if negative
// ones are allowed, digits in groups of any size, and decimals, if they are
// allowed. A paste may bring spaces around it.
func (t *numberText) accepts(s string, negative, decimals bool) bool {
	n, ok := t.normal(strings.TrimSpace(s))
	if !ok {
		return false
	}
	if rest, minus := strings.CutPrefix(n, "-"); minus {
		if !negative {
			return false
		}
		n = rest
	}
	_, fraction, has := strings.Cut(n, ".")
	return !strings.Contains(n, "-") && (!has || decimals && !strings.ContainsAny(fraction, ".,"))
}

// maxNumberText is the longest text that is read as a number, more than any
// float64 needs.
const maxNumberText = 2000

// parse reads a text that accepts takes; nil for one with no digits.
//
// typed is whether the user wrote a separator of the groups in it. Many write the
// decimals with the other separator, since the keypad has a point whatever the
// language is, so 1.5 in Spanish is one and a half and not 15. The last separator
// is one of decimals when what follows it cannot be a group: 1.234 stays a
// thousand, and a text with its groups wrong in any other way is no number. When
// it was not typed the groups are those of format, which the user has edited:
// 1,250 without its last digit is 125. Without decimals, 1.5 is no number.
func (t *numberText) parse(s string, typed, decimals bool) *big.Rat {
	n, ok := t.normal(strings.TrimSpace(s))
	if !ok || !strings.ContainsAny(n, "0123456789") || utf8.RuneCountInString(n) > maxNumberText {
		return nil
	}
	if typed && t.pointGroups() {
		sign := ""
		if rest, minus := strings.CutPrefix(n, "-"); minus {
			sign, n = "-", rest
		}
		whole, fraction, has := strings.Cut(n, ".")
		if groups := strings.Split(whole, ","); !grouped(groups) {
			last := len(groups) - 1
			if has || !decimals || !grouped(groups[:last]) {
				return nil
			}
			whole, fraction = strings.Join(groups[:last], ""), groups[last]
		}
		n = sign + whole + "." + fraction
	}
	r, ok := new(big.Rat).SetString(strings.ReplaceAll(n, ",", ""))
	if !ok {
		return nil
	}
	return r
}

// pointGroups reports whether the groups are separated by a character that is that
// of the decimals elsewhere.
func (t *numberText) pointGroups() bool { return t.group == "." || t.group == "," || t.group == "٬" }

// grouped reports whether the digits of a whole number may be in these groups: the
// last one of three, and those between of two (in India) or three.
func grouped(groups []string) bool {
	last := len(groups) - 1
	if last < 1 {
		return true
	}
	for i, g := range groups {
		switch n := len(g); {
		case i == 0 && (n < 1 || n > 3 || g[0] == '0'), i == last && n != 3, i > 0 && n != 2 && n != 3:
			return false
		}
	}
	return true
}
