//go:build !js

package web_test

import (
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/aria"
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

// What is no hook follows the visitor too, in pages made at once in two
// languages, and a goroutine of the server beside them does not.
func TestPagesLanguageWithoutHooks(t *testing.T) {
	err := i18n.Load(fstest.MapFS{
		"en.json": {Data: []byte(`{"hi": "Hello there", "tela.dialog.close": "Shut"}`)},
		"es.json": {Data: []byte(`{"hi": "Hola", "tela.dialog.close": "Cerrar"}`)},
	}, "*.json")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = i18n.Unload() })
	server := i18n.T("hi")
	day := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	row := func(i int) tela.Node {
		return tela.C(func() tela.Node { return P(Textf("%d %s", i, i18n.T("hi"))) })
	}
	var drawn sync.Map // the locale of the page: what its canvas said
	app := tela.App{Root: tela.C(func() tela.Node {
		loc := i18n.UseLocale()
		beside := make(chan string)
		go func() { beside <- i18n.T("hi") }()
		if got := <-beside; got != server {
			t.Errorf("a goroutine of the build in %s: %q, want %q", loc, got, server)
		}
		return Div(Text(i18n.Locale()+"|"+tela.Label("tela.dialog.close")+"|"+i18n.FormatDate(day, i18n.Long)), Range(20, row),
			Canvas(func(*tela.Canvas) { drawn.Store(loc, i18n.T("hi")) }, Class("size-10")))
	})}
	h := web.Handler(web.Pages(app))
	var wg sync.WaitGroup
	for range 4 {
		for header, want := range map[string][]string{
			"es": {"es|Cerrar|4 de marzo de 2026", "0 Hola", "19 Hola"},
			"en": {"en|Shut|March 4, 2026", "0 Hello there", "19 Hello there"},
		} {
			wg.Go(func() {
				for range 5 {
					body := get(h, "/", "Accept-Language", header).Body.String()
					for _, w := range want {
						if !strings.Contains(body, w) {
							t.Errorf("%s: no %q in\n%s", header, w, brief(body))
						}
					}
				}
			})
		}
		wg.Go(func() {
			for range 200 {
				if got := i18n.T("hi"); got != server {
					t.Errorf("beside the pages: %q, want %q", got, server)
				}
			}
		})
	}
	wg.Wait()
	for loc, want := range map[string]string{"es": "Hola", "en": "Hello there"} {
		if got, _ := drawn.Load(loc); got != want {
			t.Errorf("the canvas of the page in %s: %v, want %q", loc, got, want)
		}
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

// The options of a select, whose texts the app gives with a function, are in the
// visitor's language too.
func TestOptionsLanguage(t *testing.T) {
	err := i18n.Load(fstest.MapFS{
		"en.json": {Data: []byte(`{"fig": "Fig"}`)},
		"es.json": {Data: []byte(`{"fig": "Higo"}`)},
	}, "*.json")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = i18n.Unload() })
	h := web.Handler(web.Pages(tela.App{Root: tela.C(func() tela.Node {
		s := aria.UseSelect(aria.SelectOptions[string]{Keys: []string{"fig"}, TextValue: func(k string) string { return i18n.T(k) }})
		return Form(web.SubmitTo(web.UseMutation(formJoin)), Button(s.TriggerProps, Name("email"), Text("Fruit")))
	})}))
	for lang, want := range map[string]string{"es": ">Higo</option>", "en": ">Fig</option>"} {
		if s := get(h, "/", "Accept-Language", lang).Body.String(); !strings.Contains(s, want) {
			t.Errorf("%s: no %s in\n%s", lang, want, brief(s))
		}
	}
}
