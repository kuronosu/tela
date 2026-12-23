package telatest

import "github.com/kuronosu/tela/internal/platform/headless"

// URL runs the app as in a browser's page whose address is location, a path
// inside the site such as "/notes/3?edit=1": a router.Router starts there and
// its navigations change the address. Without it the app has no address, as
// on a desktop. Read it with [App.URL], and move with [App.BrowserBack] and
// [App.BrowserForward].
//
//	app := telatest.Mount(t, App{}, telatest.URL("/notes/3"))
//	app.Click(telatest.ByRole("link", "Edit"))
//	if got := app.URL(); got != "/notes/3/edit" { ... }
func URL(location string) Option { return func(c *config) { c.url = location } }

func (a *App) page(method string) *headless.History {
	a.tb.Helper()
	h := a.backend.FakeHistory()
	if h == nil {
		a.tb.Fatalf("telatest: %s: the app has no address; mount it with telatest.URL(\"/\")", method)
	}
	return h
}

// URL returns the address of the page, as the option [URL] gives it.
func (a *App) URL() string {
	a.tb.Helper()
	a.settleQuery()
	es, i := a.page("URL").Entries()
	return es[i]
}

// BrowserBack presses the browser's back button. At the first entry nothing
// happens (the browser would leave the page).
func (a *App) BrowserBack() { a.tb.Helper(); a.browserGo("BrowserBack", -1) }

// BrowserForward presses the browser's forward button.
func (a *App) BrowserForward() { a.tb.Helper(); a.browserGo("BrowserForward", 1) }

func (a *App) browserGo(method string, delta int) {
	a.tb.Helper()
	a.page(method).Go(delta)
	a.settleAfter()
}
