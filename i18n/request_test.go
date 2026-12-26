package i18n

import (
	"strings"
	"testing"
)

func TestMatchHeader(t *testing.T) {
	isolate(t)
	if err := Load(catalogs(map[string]string{"en.json": "{}", "es.json": "{}", "pt-BR.json": "{}", "ca.json": "{}", "ca-valencia.json": "{}"}), "locales/*.json"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ header, want string }{
		{"", ""},
		{"fr-CH, fr;q=0.9, es;q=0.8", "es"},
		{"en;q=0.1,es", "es"},
		{"es;q=0,en;q=0.2", "en"},
		{"fr, *;q=0.5", "en"},
		// A language that is not known, or not one, leaves the others.
		{"zz,es;q=0.3", "es"},
		{"xx-yyyyyyyyyy,en;q=0.2,es;q=0.3", "es"},
		{"zz", "en"},
		{"es-CO", "es-CO"},
		// What is free text in a tag is not in the locale.
		{"es-CO-x-a1,en", "es-CO"},
		{"es-u-nu-arab-x-a1", "es"},
		{"ca-valencia", "ca-valencia"},
		{"ca-ES-x-a1", "ca-ES"},
		// What does not fit is left out whole.
		{"es, " + strings.Repeat("fr,", 164) + "fr-CH;q=0.5,pt-BR", "es"},
	} {
		if got, varies := matchHeader(c.header); got != c.want || !varies {
			t.Errorf("%.40q: %q, %v; want %q", c.header, got, varies, c.want)
		}
	}
}
