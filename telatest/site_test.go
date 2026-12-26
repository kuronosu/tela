package telatest_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
)

// TestSiteJSON checks what tela build -web reads; internal/webhtml has the
// tests of the pages.
func TestSiteJSON(t *testing.T) {
	root := tela.C(func() tela.Node {
		n, set := tela.UseState(0)
		return Div(H1(Text("Hello")), Button(OnClick(func() { set.Set(n + 1) }), Textf("%d", n)))
	})
	app := tela.App{RootClass: "bg-white p-4", Root: root}
	for kind, static := range map[telatest.SiteKind]bool{telatest.SiteAuto: false, telatest.SiteStatic: false, telatest.SiteProgram: false} {
		js, err := telatest.SiteJSON(app.Root, kind, telatest.FromApp(app))
		if err != nil {
			t.Fatal(err)
		}
		var s struct {
			Static bool
			Light  string
			Pages  []struct {
				Path, Title, Head, Root, Body string
				Needs                         []string
			}
		}
		if err := json.Unmarshal(js, &s); err != nil {
			t.Fatal(err)
		}
		if s.Static != static || s.Light != "#ffffff" || len(s.Pages) != 1 {
			t.Fatalf("kind %d: %s", kind, js)
		}
		p := s.Pages[0]
		if p.Path != "/" || p.Title != "Hello" || !strings.Contains(p.Head, "<style") || !strings.Contains(p.Root, "tela-root") ||
			!strings.Contains(p.Body, "<h1>Hello</h1>") || len(p.Needs) != 1 || !strings.Contains(p.Needs[0], "click") {
			t.Errorf("kind %d: %+v", kind, p)
		}
	}
	app.Fonts = []tela.Font{tela.FontURL("Lora", "https://example.com/Lora.ttf").Sans()} // for a browser alone
	if js, err := telatest.SiteJSON(app.Root, telatest.SiteAuto, telatest.FromApp(app)); err != nil || !strings.Contains(string(js), "https://example.com/Lora.ttf") {
		t.Errorf("no font of tela.FontURL: %v\n%s", err, js)
	}
	bad := tela.C(func() tela.Node { panic("no") })
	if _, err := telatest.SiteJSON(bad, telatest.SiteAuto); err == nil || !strings.Contains(err.Error(), "no") {
		t.Errorf("a component that panics: %v", err)
	}
}
