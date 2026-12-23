package web_test

import (
	"testing"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/router"
	"github.com/kuronosu/tela/telatest"
	"github.com/kuronosu/tela/web"
)

// The window is called as the last Head on the screen that has a title.
func TestHeadInTheApp(t *testing.T) {
	app := telatest.MountApp(t, tela.App{Title: "Shop", Root: router.Router{Children: Div(
		web.Head{Description: "All of it"},
		router.Link{To: "/tea", Children: Text("Tea")}, router.Link{To: "/", Children: Text("Home")},
		router.Routes(
			router.Route{Path: "/"},
			router.Route{Path: "/tea", Element: tela.C(func() tela.Node {
				n, set := tela.UseState(0)
				return Div(web.Head{Title: "Teas"}, If(n > 0, web.Head{Title: "Tea 1"}), Button(OnClick(func() { set.Set(1 - n) }), Text("Open")))
			})},
		))}})
	app.ExpectTitle("Shop")
	app.Click(telatest.ByRole("link", "Tea"))
	app.ExpectTitle("Teas")
	app.Click(telatest.ByRole("button", "Open"))
	app.ExpectTitle("Tea 1")
	app.Click(telatest.ByRole("button", "Open"))
	app.ExpectTitle("Teas")
	app.Click(telatest.ByRole("link", "Home"))
	app.ExpectTitle("Shop")
	app.ExpectIdle()
}
