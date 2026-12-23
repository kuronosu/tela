package router

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/core"
)

// Navigate goes to another place when it is shown, as React Router's
// <Navigate replace>: the way to say in a Build that a screen is somewhere
// else.
//
//	if me.Err != nil {
//	    return router.Navigate{To: "/sign-in"}
//	}
//
// It replaces the current entry of the history, so that Back does not come to
// it again. In a page that a server renders ([web.Pages]) it is a redirect: the
// browser gets the other address and nothing of this screen.
//
// [web.Pages]: https://pkg.go.dev/github.com/kuronosu/tela/web#Pages
type Navigate struct {
	// To is the destination, as in a [Link]: always in the app.
	To string
}

// Build goes there once it is on the screen.
func (n Navigate) Build() tela.Node {
	nav := UseNavigate()
	to := nav.resolve(n.To, nav.loc)
	tela.UseEffect(func() func() {
		if to != nav.loc { // else it is there: a screen that sends to itself
			nav.Replace(n.To)
		}
		return nil
	}, to)
	if _, ok := core.CurrentOwner().Markup(); ok && to != nav.loc {
		return core.PageNote{Redirect: to.String()}
	}
	return nil
}
