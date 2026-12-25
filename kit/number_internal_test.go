package kit

import (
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
		{"de-CH", "1’234.5", "1'234.5"},
		{"fr", "1 234,5", "1\u202f234,5"},
		{"fr", "1\u00a0234,5", "1\u202f234,5"},
		{"fr", "1.5", no},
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
		x := newNumberText(i18n.For(c.lang))
		got := no
		if x.accepts(c.in, true, true) {
			got = x.format(x.parse(c.in))
		}
		if got != c.want {
			t.Errorf("%s: %q is %q (%+q), want %q", c.lang, c.in, got, got, c.want)
		}
	}
	x := newNumberText(i18n.For("en"))
	for _, s := range []string{"", "-", ".", "-.", ","} {
		if !x.accepts(s, true, true) || x.parse(s) != nil {
			t.Errorf("%q is a text to go on with, and no number", s)
		}
	}
	if x.accepts("-1", false, true) || x.accepts("1.5", true, false) {
		t.Error("a minus or decimals where there are none")
	}
}
