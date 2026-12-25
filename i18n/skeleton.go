package i18n

import (
	"fmt"
	"strconv"
	"strings"
)

// ICU number skeletons (https://unicode-org.github.io/icu/userguide/format_parse/numbers/skeletons.html),
// the style of {n, number, ::...} in messages (ADR-266). A skeleton is
// stems separated by spaces, some with options after "/", at most one of
// each kind (one unit, one scale, one sign...), so their order does not
// matter; a second one of a kind fails, as in ICU. Supported, in
// their long and concise forms:
//
//	notation      compact-short K, compact-long KK, scientific, engineering, notation-simple;
//	              scientific/+ee (at least two exponent digits), scientific/sign-always (the
//	              exponent's sign: also sign-never, sign-except-zero, sign-negative), both
//	              also after engineering/; concise E0, EE0, E00, E+!00, EE+?0
//	unit          percent %, %x100 (percent of a fraction), permille, currency/EUR, base-unit
//	unit width    unit-width-short (symbol), unit-width-narrow, unit-width-iso-code, unit-width-full-name
//	precision     precision-integer ., .00 .0# .## .00+ .+ (fraction digits), @@@ @@# @+ (significant
//	              digits), precision-unlimited, precision-currency-standard,
//	              precision-currency-cash, precision-increment/0.05
//	integer width integer-width/##00 (two to four digits, the ones before dropped),
//	              integer-width/+000 or *000 (three or more) 000, integer-width-trunc
//	rounding      rounding-mode-half-even (the default), -half-up, -half-down, -half-ceiling,
//	              -half-floor, -ceiling, -floor, -up, -down (ICU has no concise forms)
//	scale         scale/100, scale/0.001... (powers of ten)
//	grouping      group-off ,_ group-min2 ,? group-auto group-on-aligned ,! group-thousands ,=
//	sign          sign-auto sign-always +! sign-never +_ sign-except-zero +? sign-negative +-
//	              sign-accounting () sign-accounting-always ()! sign-accounting-except-zero ()?
//	              sign-accounting-negative ()-
//	numbering     latin, numbering-system/arab
//	decimal       decimal-auto
//
// Other stems (measure units, the modes half-odd and unnecessary, options of
// precision stems, decimal-always) fail when the catalog loads; unit widths
// name only currencies, as Tela has no unit names. As in Intl.NumberFormat, and unlike ICU's
// NumberFormatter, a skeleton without a precision rounds to 3 fraction
// digits as {n, number} does (ICU keeps 6). A percent or per mille rounds
// to none. As in ICU, an exponent shows a plus sign only with sign-always:
// sign-except-zero (+?) is as sign-auto.

// parseSkeleton parses the skeleton of a number style (after "::").
func parseSkeleton(s string) (numberConfig, error) {
	c := defaultNumberConfig()
	stems := strings.Fields(s)
	if len(stems) == 0 {
		return c, fmt.Errorf("empty skeleton after \"::\"")
	}
	// As ICU's, a skeleton has one stem of each kind, so their order does
	// not matter (%x100 is a unit and a scale).
	seen := map[string]string{}
	for _, stem := range stems {
		for _, kind := range stemKinds(stem) {
			if prev, ok := seen[kind]; ok {
				return c, fmt.Errorf("stems %q and %q both set the %s; a skeleton has one of each kind", prev, stem, kind)
			}
			seen[kind] = stem
		}
		if err := c.stem(stem); err != nil {
			return c, err
		}
	}
	return c, nil
}

// stemKinds returns what a stem sets, as ICU's parser checks it.
func stemKinds(stem string) []string {
	name, _, _ := strings.Cut(stem, "/")
	switch {
	case name == "integer-width" || stem == "integer-width-trunc" || isZeros(stem):
		return []string{"integer width"}
	case signStems[stem].sign != 0 || signStems[stem].accounting || stem == "sign-auto":
		return []string{"sign"}
	case groupStems[stem] != 0 || stem == "group-auto":
		return []string{"grouping"}
	case widthStems[stem] != 0 || stem == "unit-width-short":
		return []string{"unit width"}
	case roundingStems[stem] != 0 || stem == "rounding-mode-half-even":
		return []string{"rounding mode"}
	case stem == "%x100":
		return []string{"unit", "scale"}
	case stem == "percent" || stem == "%" || stem == "permille" || stem == "base-unit" || name == "currency":
		return []string{"unit"}
	case name == "scale":
		return []string{"scale"}
	case stem == "latin" || name == "numbering-system":
		return []string{"numbering system"}
	case stem == "decimal-auto":
		return []string{"decimal separator display"}
	case strings.HasPrefix(stem, ".") || strings.HasPrefix(stem, "@") || strings.HasPrefix(stem, "precision-"):
		return []string{"precision"}
	case strings.HasPrefix(stem, "compact-") || stem == "K" || stem == "KK" || name == "scientific" ||
		name == "engineering" || strings.HasPrefix(stem, "E") || stem == "notation-simple":
		return []string{"notation"}
	}
	return nil // unsupported: c.stem fails
}

var signStems = map[string]struct {
	sign       SignDisplayMode
	accounting bool
}{
	"sign-auto": {SignAuto, false}, "sign-always": {SignAlways, false}, "+!": {SignAlways, false},
	"sign-never": {SignNever, false}, "+_": {SignNever, false},
	"sign-except-zero": {SignExceptZero, false}, "+?": {SignExceptZero, false},
	"sign-negative": {SignNegative, false}, "+-": {SignNegative, false},
	"sign-accounting": {SignAuto, true}, "()": {SignAuto, true},
	"sign-accounting-always": {SignAlways, true}, "()!": {SignAlways, true},
	"sign-accounting-except-zero": {SignExceptZero, true}, "()?": {SignExceptZero, true},
	"sign-accounting-negative": {SignNegative, true}, "()-": {SignNegative, true},
}

// roundingStems are ICU's rounding modes other than half-even (the zero
// Rounding): up and down are away from and toward zero.
var roundingStems = map[string]Rounding{
	"rounding-mode-ceiling": RoundCeil, "rounding-mode-floor": RoundFloor,
	"rounding-mode-up": RoundExpand, "rounding-mode-down": RoundTrunc,
	"rounding-mode-half-up": RoundHalfExpand, "rounding-mode-half-down": RoundHalfTrunc,
	"rounding-mode-half-ceiling": RoundHalfCeil, "rounding-mode-half-floor": RoundHalfFloor,
}

var groupStems = map[string]groupingMode{
	"group-off": groupOff, ",_": groupOff, "group-min2": groupMin2, ",?": groupMin2,
	"group-auto": groupAuto, "group-on-aligned": groupAlways, ",!": groupAlways,
	"group-thousands": groupThousands, ",=": groupThousands,
}

var widthStems = map[string]CurrencyDisplayMode{
	"unit-width-short": CurrencySymbol, "unit-width-narrow": CurrencyNarrowSymbol,
	"unit-width-iso-code": CurrencyCode, "unit-width-full-name": CurrencyName,
}

// unlimited is the fraction digits of precision-unlimited: the value's
// shortest digits are never rounded.
const unlimited = 400

func (c *numberConfig) stem(stem string) error {
	name, opt, hasOpt := strings.Cut(stem, "/")
	if s, ok := signStems[stem]; ok {
		c.signDisplay = s.sign
		c.currencySign = CurrencySignStandard
		if s.accounting {
			c.currencySign = CurrencySignAccounting
		}
		return nil
	}
	if g, ok := groupStems[stem]; ok {
		c.grouping = g
		return nil
	}
	if w, ok := widthStems[stem]; ok {
		c.setCurrencyDisplay(w)
		return nil
	}
	switch {
	case stem == "compact-short" || stem == "K":
		c.setNotation(NotationCompact)
		c.compactDisplay = CompactShort
	case stem == "compact-long" || stem == "KK":
		c.setNotation(NotationCompact)
		c.compactDisplay = CompactLong
	case name == "scientific":
		c.setNotation(NotationScientific)
		return c.exponentOptions(stem, opt, hasOpt)
	case name == "engineering":
		c.setNotation(NotationEngineering)
		return c.exponentOptions(stem, opt, hasOpt)
	case strings.HasPrefix(stem, "E"):
		return c.conciseExponent(stem)
	case stem == "notation-simple":
		c.setNotation(NotationStandard)
	case stem == "percent" || stem == "%":
		c.style = stylePercent
	case stem == "permille":
		c.style, c.permille = stylePercent, true
	case stem == "%x100":
		c.style, c.scale = stylePercent, c.scale+2
	case stem == "base-unit":
		c.style = styleDecimal
	case name == "currency" && hasOpt:
		if len(opt) != 3 || !isASCIILetters(opt) {
			return fmt.Errorf("currency/%s: not an ISO 4217 code; use three letters, as in currency/EUR", opt)
		}
		c.setCurrency(strings.ToUpper(opt))
	case stem == "precision-integer" || stem == ".":
		c.minFrac, c.maxFrac, c.minSig, c.maxSig = 0, 0, 0, 0
	case stem == "precision-unlimited" || stem == ".+":
		c.minFrac, c.maxFrac, c.minSig, c.maxSig = 0, unlimited, 0, 0
	case stem == "precision-currency-standard":
		c.minFrac, c.maxFrac, c.minSig, c.maxSig = -1, -1, 0, 0
	case stem == "precision-currency-cash":
		c.cash = true
	case name == "precision-increment" && hasOpt:
		inc, digits, ok := parseIncrement(opt)
		if !ok {
			return fmt.Errorf("precision-increment/%s: not a positive increment of up to nine digits, as in precision-increment/0.05", opt)
		}
		c.increment, c.incrementDigits = inc, digits
	case stem == "integer-width-trunc":
		c.integerWidth, c.minInteger, c.maxInteger = true, 0, 0
	case name == "integer-width" && hasOpt:
		lo, hi, ok := integerWidth(opt)
		if !ok {
			return fmt.Errorf("integer-width/%s: use +000 (three digits or more) or ##00 (two to four)", opt)
		}
		c.integerWidth, c.minInteger, c.maxInteger = true, lo, hi
	case isZeros(stem):
		c.integerWidth, c.minInteger, c.maxInteger = true, len(stem), -1
	case roundingStems[stem] != 0 || stem == "rounding-mode-half-even":
		c.rounding = roundingStems[stem]
	case stem == "decimal-auto":
	case stem == "latin":
		c.numbering = "latn"
	case name == "numbering-system" && hasOpt:
		if _, ok := numberingDigits[opt]; !ok && opt != "latn" {
			return fmt.Errorf("numbering-system/%s: not a numeric numbering system (latn, arab, deva, thai...)", opt)
		}
		c.numbering = opt
	case name == "scale" && hasOpt:
		n, ok := powerOfTen(opt)
		if !ok {
			return fmt.Errorf("scale/%s: only powers of ten are supported (scale/100, scale/0.001)", opt)
		}
		c.scale += n
	case strings.HasPrefix(stem, "."):
		lo, hi, ok := digitStem(stem[1:], '0')
		if !ok {
			return fmt.Errorf("precision stem %q: use .00, .0#, .## or .00+ (options after / are not supported)", stem)
		}
		c.minFrac, c.maxFrac, c.minSig, c.maxSig = lo, hi, 0, 0
	case strings.HasPrefix(stem, "@"):
		lo, hi, ok := digitStem(stem, '@')
		if !ok || lo == 0 {
			return fmt.Errorf("precision stem %q: use @@@, @@# or @+ (options after / are not supported)", stem)
		}
		c.minFrac, c.maxFrac, c.minSig, c.maxSig = -1, -1, lo, hi
	default:
		return fmt.Errorf("unsupported skeleton stem %q; see the i18n package documentation for the supported ones", stem)
	}
	return nil
}

// exponentOptions reads the options after scientific/ and engineering/: the
// exponent's least digits (+ee) and when it shows its sign.
func (c *numberConfig) exponentOptions(stem, opts string, has bool) error {
	if !has {
		return nil
	}
	var sign, digits bool
	for _, o := range strings.Split(opts, "/") {
		s, isSign := signStems[o]
		switch {
		case (isSign && !s.accounting || o == "sign-auto") && !sign && strings.HasPrefix(o, "sign-"):
			c.exponentSign, sign = s.sign, true
		case len(o) > 1 && (o[0] == '+' || o[0] == '*') && strings.Trim(o[1:], "e") == "" && !digits:
			c.exponentDigits, digits = len(o)-1, true
		default:
			return fmt.Errorf("skeleton stem %q: after / use +ee (two exponent digits) and sign-always, sign-never, sign-except-zero or sign-negative, one of each", stem)
		}
	}
	return nil
}

// conciseExponent reads E0, EE00, E+!0...: scientific or (EE) engineering, the
// exponent's sign (+! always, +? except zero) and its least digits.
func (c *numberConfig) conciseExponent(stem string) error {
	s := stem[1:]
	notation := NotationScientific
	if rest, ok := strings.CutPrefix(s, "E"); ok {
		s, notation = rest, NotationEngineering
	}
	if rest, ok := strings.CutPrefix(s, "+!"); ok {
		s, c.exponentSign = rest, SignAlways
	} else if rest, ok := strings.CutPrefix(s, "+?"); ok {
		s, c.exponentSign = rest, SignExceptZero
	}
	if !isZeros(s) {
		return fmt.Errorf("unsupported skeleton stem %q: use E0 (scientific) or EE0 (engineering), with +! or +? before the zeros", stem)
	}
	c.setNotation(notation)
	c.exponentDigits = len(s)
	return nil
}

// isZeros says whether s is one or more zeros (the concise integer width).
func isZeros(s string) bool { return s != "" && strings.Trim(s, "0") == "" }

// parseIncrement reads a rounding increment ("0.05", "50", "0.50") as inc
// over 10^digits; the digits written after the point are those shown.
func parseIncrement(s string) (inc uint64, digits int, ok bool) {
	ip, fp, _ := strings.Cut(s, ".")
	all := strings.TrimLeft(ip+fp, "0")
	if all == "" || len(all) > 9 || len(fp) > 20 || strings.Trim(all, "0123456789") != "" {
		return 0, 0, false
	}
	inc, err := strconv.ParseUint(all, 10, 64)
	return inc, len(fp), err == nil
}

// integerWidth reads integer-width's option: "+000" or "*000" is three digits
// or more, "##00" two to four (-1: no maximum).
func integerWidth(s string) (lo, hi int, ok bool) {
	if s != "" && (s[0] == '+' || s[0] == '*') {
		lo = len(s) - 1
		return lo, -1, strings.Trim(s[1:], "0") == "" && lo < 1000
	}
	zeros := strings.TrimLeft(s, "#")
	return len(zeros), len(s), s != "" && strings.Trim(zeros, "0") == "" && len(s) < 1000
}

// digitStem reads a precision stem's digits: some required marks (0 or
// @), then # marks or a +: the minimum and maximum digits.
func digitStem(s string, mark byte) (lo, hi int, ok bool) {
	i := 0
	for i < len(s) && s[i] == mark {
		i++
	}
	lo = i
	switch {
	case i == len(s):
		return lo, lo, true
	case s[i:] == "+":
		return lo, unlimited, true
	}
	j := i
	for j < len(s) && s[j] == '#' {
		j++
	}
	if j != len(s) {
		return 0, 0, false
	}
	return lo, lo + j - i, true
}

// powerOfTen returns n when s is 10^n written as a plain decimal ("100",
// "0.01").
func powerOfTen(s string) (int, bool) {
	ip, fp, hasFrac := strings.Cut(s, ".")
	switch {
	case !hasFrac && len(ip) > 0 && ip[0] == '1' && strings.Trim(ip[1:], "0") == "":
		return len(ip) - 1, true
	case hasFrac && strings.Trim(ip, "0") == "" && len(fp) > 0 && fp[len(fp)-1] == '1' && strings.Trim(fp[:len(fp)-1], "0") == "":
		return -len(fp), true
	}
	return 0, false
}
