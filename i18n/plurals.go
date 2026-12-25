package i18n

import "golang.org/x/text/language"

// Plural categories (ADR-429): the rules of plurals_gen.go, CLDR's, and the
// operands of UTS #35 they are about.

// pluralOperands are the operands of a number as it is shown: its integer
// part i; v fraction digits, f as an integer; w and t without the trailing
// zeros; and the exponent e of compact notation, whose digits the others
// count ("1.5M" is i 1500000, e 6).
type pluralOperands struct {
	i, f, t uint64
	v, w, e uint64
}

// operandsOf returns the operands of the ASCII digits ip and fp with a
// compact exponent.
func operandsOf(ip, fp string, exp int) pluralOperands {
	if exp > 0 {
		n := min(exp, len(fp))
		ip, fp = ip+fp[:n]+"00000000000000000000"[:max(exp-n, 0)], fp[n:]
	}
	w := len(fp)
	for w > 0 && fp[w-1] == '0' {
		w--
	}
	return pluralOperands{i: operand(ip), f: operand(fp), t: operand(fp[:w]), v: uint64(len(fp)), w: uint64(w), e: uint64(exp)}
}

// operand is the value of a string of digits. A rule compares an operand with
// small numbers or takes it modulo a power of ten, so a longer one keeps its
// last 18 digits, over 10^18 to stay unlike them.
func operand(digits string) uint64 {
	var n uint64
	for i := max(len(digits)-18, 0); i < len(digits); i++ {
		n = n*10 + uint64(digits[i]-'0')
	}
	for i := 0; i < len(digits)-18; i++ {
		if digits[i] != '0' {
			return n + 1e18
		}
	}
	return n
}

func between(x, lo, hi uint64) bool { return x >= lo && x <= hi }

// pluralCategory returns the CLDR plural category of the operands for a tag:
// the rules of its language's region or script when they have their own
// (pt-PT), else its language's.
func pluralCategory(t language.Tag, ordinal bool, p pluralOperands) string {
	rules := cardinalRules
	if ordinal {
		rules = ordinalRules
	}
	base, script, region := t.Raw()
	lang := base.String()
	for _, name := range [...]string{lang + "-" + region.String(), lang + "-" + script.String(), lang} {
		if c := rules(name, p); c != "" {
			return c
		}
	}
	return "other"
}
