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
	"github.com/kuronosu/tela/router"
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

// The page that a form without the program gets back is in the visitor's
// language too, and the one kept for that language is dropped.
func TestFormLanguage(t *testing.T) {
	err := i18n.Load(fstest.MapFS{
		"en.json": {Data: []byte(`{"hi": "Hello there"}`)},
		"es.json": {Data: []byte(`{"hi": "Hola"}`)},
	}, "*.json")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = i18n.Unload() })
	made := 0
	screen := tela.C(func() tela.Node {
		tr, join := i18n.UseT(), web.UseMutation(formJoin)
		made++
		return Form(web.SubmitTo(join), web.Head{MaxAge: time.Hour}, Input(Name("email")), Textf("%s %v", tr("hi"), join.Err))
	})
	h := web.Handler(web.Site(blogSite(t)), web.Pages(tela.App{Root: router.Router{Children: router.Routes(
		router.Route{Path: "/posts/:slug", Element: screen})}}))
	const at = "/posts/report.pdf" // a screen whose address looks like a file
	es := []string{"Accept-Language", "es"}
	get(h, at, es...)
	kept := made
	if get(h, at, es...); made != kept {
		t.Fatal("the page is not kept, so the test shows nothing")
	}
	w := sendForm(h, at, formKey(t, h, at, "formtest.join", 0)+"&email=none", es...)
	if s := w.Body.String(); w.Code != 409 || !strings.Contains(s, "Hola no address: none") {
		t.Errorf("%d\n%s", w.Code, brief(s))
	}
	if w := sendForm(h, at, formKey(t, h, at, "formtest.join", 0)+"&email=a%40b", es...); w.Code != 303 || w.Header().Get("Location") != at {
		t.Errorf("%d %v", w.Code, w.Header())
	}
	kept = made
	if get(h, at, es...); made == kept {
		t.Error("the page after the form is an old one")
	}
}
