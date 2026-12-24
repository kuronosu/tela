package webhtml_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/stdfonts"
	"github.com/kuronosu/tela/internal/webhtml"
	"github.com/kuronosu/tela/router"
)

func siteRoot(home tela.Component) tela.Component {
	return tela.C(func() tela.Node {
		return router.Router{Children: router.Routes(router.Route{Path: "/", Element: tela.C(router.Outlet), Children: []router.Route{
			{Index: true, Element: home},
			{Path: "docs/start", Element: tela.C(func() tela.Node {
				v := tela.UseAsync(func(context.Context) (string, error) { return "loaded", nil })
				return Div(H1(Text("Start")), A(Href("/"), Text("Home")), Text(v.Data))
			})},
			{Path: "item/:id", Element: P(Text("Item"))},
			{Path: "*", Element: A(Href("/"), Text("Home"))},
		}})}
	})
}

func TestRenderSite(t *testing.T) {
	plain := siteRoot(tela.C(func() tela.Node { return H1(Text("Home")) }))
	click := siteRoot(tela.C(func() tela.Node { return Button(OnClick(func() {}), Text("Go")) }))
	opt := webhtml.Options{Config: core.Config{RootClass: "bg-white dark:bg-slate-950"}, Wait: 2 * time.Second}
	for _, c := range []struct {
		name   string
		root   tela.Component
		kind   webhtml.SiteKind
		static bool
		loaded bool
	}{
		{"auto", plain, webhtml.SiteAuto, false, false}, // it loads something
		{"static", plain, webhtml.SiteStatic, true, true},
		{"program", click, webhtml.SiteAuto, false, false},
		{"forced", click, webhtml.SiteStatic, false, true},
	} {
		s, err := webhtml.RenderSite(core.NodeOf(c.root), opt, c.kind)
		if err != nil {
			t.Fatal(err)
		}
		var paths []string
		for _, p := range s.Pages {
			paths = append(paths, p.Path)
		}
		if want := []string{"/", "/docs/start", "*"}; !slices.Equal(paths, want) {
			t.Fatalf("%s: pages %q, want %q", c.name, paths, want)
		}
		if s.Static != c.static {
			t.Errorf("%s: static %v, needs %q", c.name, s.Static, s.Pages[0].Needs)
		}
		if s.Light != "#ffffff" || s.Dark == "" || s.Dark == s.Light {
			t.Errorf("%s: windows of %q and %q", c.name, s.Light, s.Dark)
		}
		start, lost := s.Pages[1], s.Pages[2]
		if load := strings.Contains(strings.Join(start.Needs, "\n"), "UseAsync"); load == c.loaded {
			t.Errorf("%s: the page that loads needs %q", c.name, start.Needs)
		}
		if got := strings.Contains(start.Body, "loaded"); got != c.loaded {
			t.Errorf("%s: what the page loads is in it: %v, want %v\n%s", c.name, got, c.loaded, start.Body)
		}
		if !strings.HasPrefix(start.Head, `<base href="../../">`) || start.Title != "Start" || !strings.Contains(start.Body, `href="./"`) {
			t.Errorf("%s: the page of a route: %+v", c.name, start)
		}
		if !strings.HasPrefix(lost.Head, `<base href="/">`) {
			t.Errorf("%s: the page of any address starts with %.40q", c.name, lost.Head)
		}
	}
}

// A route with a Prerender has a page for each of its parameters, with the
// screen of each.
func TestRenderSitePrerender(t *testing.T) {
	root := tela.C(func() tela.Node {
		return router.Router{Children: router.Routes(
			router.Route{Path: "/", Element: P(Text("Home"))},
			router.Route{Path: "posts/:slug", Element: tela.C(func() tela.Node {
				return H1(Text("post " + router.UseParams()["slug"]))
			}), Prerender: []router.Params{{"slug": "green tea"}}},
		)}
	})
	s, err := webhtml.RenderSite(core.NodeOf(root), webhtml.Options{}, webhtml.SiteStatic)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Pages) != 2 || s.Pages[1].Path != "/posts/green tea" || !strings.Contains(s.Pages[1].Body, "post green tea") {
		t.Errorf("the pages are %+v", s.Pages)
	}
}

// A site without a program has the files of FontURL that are beside the app,
// and names the others.
func TestRenderSiteFontURL(t *testing.T) {
	root := tela.C(func() tela.Node { return P(Class("font-serif"), Text("hi")) })
	var data []byte
	for _, s := range stdfonts.Sources() {
		if s.Family == "Inter" {
			data = s.Data[0]
		}
	}
	opt := webhtml.Options{
		Fonts: []core.Font{core.Font(tela.FontURL("Lora", "fonts/Lora.ttf", "fonts/Missing.ttf").Serif())},
		Files: fstest.MapFS{"fonts/Lora.ttf": {Data: data}},
	}
	s, err := webhtml.RenderSite(core.NodeOf(root), opt, webhtml.SiteStatic)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Assets) != 1 || s.Assets[0].Name != "fonts/Lora.ttf" || len(s.Assets[0].Data) != len(data) {
		t.Errorf("the files are %v", s.Assets)
	}
	if css := s.Pages[0].Head; !strings.Contains(css, `url("fonts/Lora.ttf")`) || !strings.Contains(css, `url("fonts/Missing.ttf")`) {
		t.Errorf("the page does not name them:\n%s", css)
	}
}
