package kit

import (
	"math/big"
	"testing"

	"github.com/kuronosu/tela/i18n"
)

// What each language takes for a number, and how it writes it back.
func TestNumberText(t *testing.T) {
	t.Parallel()
	const no = "refused"
	for _, c := range []struct{ lang, in, want string }{
		{"en", "1234.5", "1,234.5"},
		{"en", "1,234.5", "1,234.5"},
		{"en", "-1,234.5", "-1,234.5"},
		{"en", "−7", "-7"},
		{"en", "0.10", "0.1"},
		{"en", ".5", "0.5"},
		{"en", "5.", "5"},
		{"en", "-0", "0"},
		{"en", "1 234", no},
		{"en", "1.5,0", no},
		{"en", "1.5.0", no},
		{"en", "--1", no},
		{"en", "1-", no},
		{"en", "1e3", no},
		{"en", "٣", no},
		{"es", "1234,5", "1234,5"}, // no group of one digit
		{"es", "12345,5", "12.345,5"},
		{"es", "1.234.567", "1.234.567"},
		{"es", "1,5", "1,5"},
		{"de", "1234,5", "1.234,5"},
		{"de", "1.234", "1.234"},
		// The point of a keypad, which is the separator of the groups.
		{"es", "1.5", "1,5"},
		{"es", "-1.5", "-1,5"},
		{"es", "1234.50", "1234,5"},
		{"es", "0.500", "0,5"},
		{"es", ".5", "0,5"},
		{"es", "5.", "5"},
		{"es", "1.500", "1500"},
		{"es", "12.500.5", "12.500,5"},
		{"es", "1.5,0", "none"},
		{"es", "1.2.3", "none"},
		{"en", "1,5", "1.5"},
		{"en", "1,250", "1,250"},
		{"ar-EG", "1.5", "١٫٥"},
		{"de-CH", "1’234.5", "1'234.5"},
		{"fr", "1 234,5", "1\u202f234,5"},
		{"fr", "1\u00a0234,5", "1\u202f234,5"},
		// A point or a comma that is nothing in the language.
		{"fr", "1.5", "1,5"},
		{"fr", "1 234.5", "1\u202f234,5"},
		{"fr", "1.234.567", no},
		{"pl", "1.5", "1,5"},
		{"sv", "-1.5", "−1,5"},
		{"de-CH", "1,5", "1.5"},
		{"ar-EG", "١٢٣٤٫٥", "١٬٢٣٤٫٥"},
		{"ar-EG", "1234,5", "١٬٢٣٤٫٥"}, // what a keyboard has
		{"ar-EG", "-5", "\u061c-٥"},
		{"ar-EG", "\u061c-٥", "\u061c-٥"},
		{"ar", "1234.5", "1,234.5"},
		{"ar", "-5", "\u200e-5"},
		{"hi", "1234567.5", "12,34,567.5"},
		{"hi", "12,34,567", "12,34,567"},
		{"mr", "१२३४५६७", "१२,३४,५६७"},
		{"mr", "1234567", "१२,३४,५६७"},
		{"sv", "-5", "−5"},
	} {
		x := newNumberText(i18n.For(c.lang), false)
		got := no
		if x.accepts(c.in, true, true) {
			got = "none"
			if r := x.parse(c.in, true, true); r != nil {
				got = x.format(r, 0)
			}
		}
		if got != c.want {
			t.Errorf("%s: %q is %q (%+q), want %q", c.lang, c.in, got, got, c.want)
		}
	}
	x := newNumberText(i18n.For("en"), false)
	for _, s := range []string{"", "-", ".", "-.", ","} {
		if !x.accepts(s, true, true) || x.parse(s, true, true) != nil {
			t.Errorf("%q is a text to go on with, and no number", s)
		}
	}
	if x.accepts("-1", false, true) || x.accepts("1.5", true, false) {
		t.Error("a minus or decimals where there are none")
	}
	for in, want := range map[string]int64{"1.5": 0, "1.500": 1500, "12.34": 0, "12": 12} {
		got := newNumberText(i18n.For("es"), false).parse(in, true, false)
		if (got == nil) != (want == 0) || got != nil && got.Cmp(big.NewRat(want, 1)) != 0 {
			t.Errorf("%s in Spanish, without decimals, is %v, want %d", in, got, want)
		}
	}
	// What is left of a text of the field after an edit keeps its groups.
	if got := x.format(x.parse("1,25", false, true), 0); got != "125" {
		t.Errorf("1,250 without its last digit is %q, want 125", got)
	}
	if got := x.format(x.parse("1.5", true, true), 2); got != "1.50" {
		t.Errorf("with two decimals 1.5 is %q", got)
	}
	// Right to left, a sign without a mark gets one, and is read back.
	x = newNumberText(i18n.For("en"), true)
	if got := x.format(x.parse("-1234.5", true, true), 0); got != "\u200e-1,234.5" || x.parse(got, false, true).Cmp(x.parse("-1234.5", true, true)) != 0 {
		t.Errorf("right to left: %+q", got)
	}
	if got := newNumberText(i18n.For("ar"), true).before; got != "\u200e-" {
		t.Errorf("the sign of Arabic is %+q", got)
	}
}
