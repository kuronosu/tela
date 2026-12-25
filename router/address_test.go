package router_test

import (
	"slices"
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/router"
	"github.com/kuronosu/tela/telatest"
)

func expectURL(t *testing.T, app *telatest.App, want string) {
	t.Helper()
	if got := app.URL(); got != want {
		t.Errorf("the page's address is %s, want %s", got, want)
	}
}

func TestRouterFollowsTheAddress(t *testing.T) {
	var nav router.Navigator
	app := mountShell(t, &nav, nil, telatest.URL("/notes/3"))
	app.ExpectText("Note 3") // the address wins over Initial
	expectURL(t, app, "/notes/3")

	nav.To("/notes")
	expectURL(t, app, "/notes")
	nav.To("/notes/4?edit=1")
	expectURL(t, app, "/notes/4?edit=1")
	app.BrowserBack()
	app.ExpectText("Notes list")
	app.BrowserBack()
	app.ExpectText("Note 3")
	app.BrowserBack() // the first
	app.ExpectText("Note 3")
	app.BrowserForward()
	app.ExpectText("Notes list")

	// The Router's own moves move the page.
	nav.Forward()
	expectURL(t, app, "/notes/4?edit=1")
	nav.Back()
	expectURL(t, app, "/notes")
	app.BrowserBack()
	expectURL(t, app, "/notes/3")

	// Several changes in one build, after moves.
	nav.Replace("/notes/5")
	nav.To("/notes/6")
	nav.To("/notes/7")
	nav.Back()
	expectURL(t, app, "/notes/6")
	app.BrowserForward()
	app.ExpectText("Note 7")
	app.BrowserBack()
	app.BrowserBack()
	app.ExpectText("Note 5")
	nav.Forward()
	nav.Forward()
	nav.Back()
	nav.Back()
	nav.To("/notes/8")
	expectURL(t, app, "/notes/8")
	app.BrowserBack()
	expectURL(t, app, "/notes/5")
	app.ExpectText("Note 5")

	// A page that takes the place of the current one, by way of Back, leaves
	// nothing to go forward to.
	nav.To("/notes/1")
	nav.To("/notes/2")
	expectURL(t, app, "/notes/2")
	app.BrowserBack()
	app.ExpectText("Note 1")
	nav.Back()
	nav.To("/notes/9")
	expectURL(t, app, "/notes/9")
	app.BrowserForward()
	app.ExpectText("Note 9")
	app.BrowserBack()
	app.ExpectText("Note 5")
}

func TestInitialAtTheRootOfTheSite(t *testing.T) {
	app := telatest.Mount(t, tela.C(func() tela.Node { return shell("/notes", "", nil) }), telatest.Size(520, 300), telatest.URL("/"))
	app.ExpectText("Notes list")
	expectURL(t, app, "/notes")
}

func TestOnlyOneRouterHasTheAddress(t *testing.T) {
	var a, b router.Navigator
	app := telatest.Mount(t, tela.C(func() tela.Node {
		return h.Div(router.Router{Children: probe(&a)}, router.Router{Children: probe(&b)})
	}), telatest.URL("/x"))
	b.To("/b")
	expectURL(t, app, "/x")
	a.To("/a")
	expectURL(t, app, "/a")
	if b.CanGoForward() || !a.CanGoBack() {
		t.Error("the histories are mixed")
	}
}

// Navigate replaces the screen that shows it in the history.
func TestNavigate(t *testing.T) {
	signedIn := false
	app := telatest.Mount(t, router.Router{Children: router.Routes(
		router.Route{Path: "/", Element: router.Link{To: "/me", Text: "Me"}},
		router.Route{Path: "/me", Element: tela.C(func() tela.Node {
			if !signedIn {
				return router.Navigate{To: "/sign-in?next=/me"}
			}
			return h.Text("Hello")
		})},
		router.Route{Path: "/sign-in", Element: h.Text("Who are you?")},
		router.Route{Path: "/self", Element: h.Div(h.Text("Still here"), router.Navigate{To: "/self"})},
	)}, telatest.URL("/"))
	app.Click(telatest.ByRole("link", "Me"))
	app.ExpectText("Who are you?")
	expectURL(t, app, "/sign-in?next=/me")
	app.BrowserBack()
	expectURL(t, app, "/")
	telatest.Mount(t, router.Router{Initial: "/self", Children: router.Routes(router.Route{Path: "/self", Element: h.Div(h.Text("Still here"), router.Navigate{To: "/self"})})}).ExpectText("Still here")
}

// A click for another tab opens the link's address there, and the Router
// stays where it is; without a browser it is a click.
func TestLinkInAnotherTab(t *testing.T) {
	three := telatest.ByRole("link", "open three")
	app := mountShell(t, nil, nil, telatest.URL("/notes"))
	app.Click(three, telatest.Modifiers("ControlOrMeta"))
	app.Click(three, telatest.Modifiers("Shift"))
	if got := app.OpenedURLs(); !slices.Equal(got, []string{"/notes/3", "/notes/3"}) {
		t.Errorf("opened %q", got)
	}
	app.Focus(three)
	app.Press("ControlOrMeta+Enter")
	app.Press("Shift+Enter")
	if n := len(app.OpenedURLs()); n != 4 {
		t.Errorf("%d tabs after Enter with a modifier, want 4", n)
	}
	expectURL(t, app, "/notes")
	app.Click(three)
	expectURL(t, app, "/notes/3")

	app = mountShell(t, nil, nil)
	app.Click(telatest.ByRole("link", "Notes"), telatest.Modifiers("ControlOrMeta"))
	app.ExpectText("Notes list")
	app.Focus(telatest.ByRole("link", "Home"))
	app.Press("Shift+Enter")
	app.ExpectNoText("Notes list")
	if got := app.OpenedURLs(); len(got) != 0 {
		t.Errorf("a desktop app opened %q", got)
	}
}
