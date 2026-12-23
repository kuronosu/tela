//go:build !js

package telatest_test

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/router"
	"github.com/kuronosu/tela/telatest"
	"github.com/kuronosu/tela/web"
)

var pageTea = web.Query[string, string]("telatest.tea")

// A page that a server makes, and the app that starts in it.
func TestOpenPage(t *testing.T) {
	calls := 0
	pageTea.Handle(func(ctx context.Context, name string) (string, error) {
		calls++
		if c, err := web.Request(ctx).Cookie("who"); err == nil {
			web.SetCookie(ctx, &http.Cookie{Name: "seen", Value: "yes"})
			name = c.Value + "'s " + name
		}
		return name + " <tea> & milk", nil
	})
	app := tela.App{Title: "Shop", Root: router.Router{Children: router.Routes(
		router.Route{Path: "/tea/:name", Element: tela.C(func() tela.Node {
			tea := web.UseQuery(pageTea, router.UseParams()["name"])
			n, set := tela.UseState(0)
			return Div(web.Head{Title: "Tea \"1\"", Description: "Leaves & water"},
				P(Text("A "), Strong(Text("cup")), Text(" of")), P(Text(tea.Data)),
				router.Link{To: "/", Children: Text("Shop")},
				Button(OnClick(func() { set.Set(n + 1) }), Textf("Pour %d", n)))
		})},
		router.Route{Path: "/", Element: P(Text("Welcome"))},
		router.Route{Path: "/old", Element: router.Navigate{To: "/"}},
	)}}
	h := web.Handler(web.Pages(app))

	page := telatest.OpenPage(t, h, "/tea/green?x=1")
	if page.Status != 200 || page.Title != `Tea "1"` || page.Meta("description") != "Leaves & water" || page.Meta("og:site_name") != "Shop" || page.Meta("robots") != "" {
		t.Errorf("status %d, title %q, description %q, site %q", page.Status, page.Title, page.Meta("description"), page.Meta("og:site_name"))
	}
	page.ExpectText("A cup of green <tea> & milk Shop Pour 0")
	page.ExpectNoText("script")
	if !slices.Equal(page.Links, []string{"/"}) {
		t.Errorf("links %q", page.Links)
	}
	if len(page.Needs) != 1 {
		t.Errorf("needs %q", page.Needs)
	}
	calls = 0
	run := page.Start(app)
	run.ExpectText("A cup of green <tea> & milk Shop Pour 0")
	run.Click(telatest.ByRole("button", "Pour 0"))
	run.ExpectText("Pour 1")
	if calls != 0 || run.URL() != "/tea/green?x=1" {
		t.Errorf("at %s the app asked %d times for what its page had", run.URL(), calls)
	}

	telatest.OpenPage(t, h, "/").ExpectNoProgram()
	if p := telatest.OpenPage(t, h, "/none"); p.Status != 404 {
		t.Errorf("no such page: %d", p.Status)
	}
	if p := telatest.OpenPage(t, h, "/old"); p.Status != 302 || p.Header.Get("Location") != "/" {
		t.Errorf("a redirect: %d %v", p.Status, p.Header)
	}
	mine := telatest.OpenPage(t, h, "/tea/green", func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "who", Value: "Ana"}) })
	mine.ExpectText("Ana's green")
	if c := mine.Cookie("seen"); c == nil || c.Value != "yes" || mine.Cookie("none") != nil {
		t.Errorf("the cookie is %v", c)
	}
}

// What a page starts its app with, whatever the values: nothing, an error, and
// text that would end the script element that holds them.
func TestPageStartsWithEveryAnswer(t *testing.T) {
	const evil = "</script><!--\u2028\u2029&amp;\\u003c\x00"
	calls := 0
	nothing := web.Query[[]string, []string]("telatest.nothing")
	missing := web.Query[string, string]("telatest.missing")
	echo := web.Query[string, map[string]string]("telatest.echo")
	nothing.Handle(func(context.Context, []string) ([]string, error) { calls++; return nil, nil })
	missing.Handle(func(_ context.Context, s string) (string, error) {
		calls++
		return "", web.Errorf(web.NotFound, "no %s", s)
	})
	echo.Handle(func(_ context.Context, s string) (map[string]string, error) {
		calls++
		return map[string]string{s: s}, nil
	})
	app := tela.App{Root: tela.C(func() tela.Node {
		n, m, e := web.UseQuery(nothing, nil), web.UseQuery(missing, evil), web.UseQuery(echo, evil)
		ok := !n.IsPending && n.Err == nil && len(n.Data) == 0 && m.Err != nil && m.Err.Error() == "no "+evil && e.Data[evil] == evil
		fetching := n.IsFetching || m.IsFetching || e.IsFetching
		return Div(Textf("ok=%v fetching=%v", ok, fetching), Button(OnClick(func() {}), Text("x")))
	})}
	page := telatest.OpenPage(t, web.Handler(web.Pages(app)), "/")
	page.ExpectText("ok=true")
	calls = 0
	page.Start(app).ExpectText("ok=true fetching=false")
	if calls != 0 {
		t.Errorf("the app asked %d times", calls)
	}
}
