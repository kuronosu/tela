//go:build !js

package web_test

import (
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/i18n"
	"github.com/kuronosu/tela/web"
)

func TestPagesLanguage(t *testing.T) {
	err := i18n.Load(fstest.MapFS{
		"en.json": {Data: []byte(`{"hi": "Hello there"}`)},
		"es.json": {Data: []byte(`{"hi": "Hola"}`)},
	}, "*.json")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { i18n.SetLocale(""); _ = i18n.Unload() })
	app := tela.App{Root: tela.C(func() tela.Node {
		tr := i18n.UseT()
		return P(web.Head{MaxAge: time.Hour}, Text(tr("hi")))
	})}
	h := web.Handler(web.Pages(app))
	for range 2 { // the second time, the kept page
		for header, want := range map[string]string{
			"es-CO,es;q=0.9,en;q=0.8": "Hola",
			"fr, es;q=0.5":            "Hola",
			"en-GB":                   "Hello there",
			"es;q=0.1, en":            "Hello there",
			"de":                      "Hello there",
		} {
			w := get(h, "/", "Accept-Language", header)
			if !strings.Contains(w.Body.String(), want) || !strings.Contains(strings.Join(w.Header().Values("Vary"), ","), "Accept-Language") {
				t.Errorf("%q: want %q, got %v\n%s", header, want, w.Header(), brief(w.Body.String()))
			}
			if want == "Hola" && !strings.Contains(w.Body.String(), `lang="es`) {
				t.Errorf("%q: the page is not marked as Spanish", header)
			}
		}
	}
	i18n.SetLocale("en") // the app's own choice wins
	w := get(web.Handler(web.Pages(app)), "/", "Accept-Language", "es")
	if !strings.Contains(w.Body.String(), "Hello there") || strings.Contains(strings.Join(w.Header().Values("Vary"), ","), "Accept-Language") {
		t.Errorf("after SetLocale: %v\n%s", w.Header(), brief(w.Body.String()))
	}
}
