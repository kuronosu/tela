package kit

import (
	"strings"

	"github.com/kuronosu/tela"
)

// App returns app with what the components of the kit need from the window:
// [Theme] when it has no Theme, and the theme's background and text color
// under its RootClass. Nothing else changes:
//
//	var App = kit.App(tela.App{Title: "Notes", Width: 900, Height: 600, Root: Notes{}})
//
//	func main() { tela.Main(App) }
//
// Without the two, a window is white with black text whatever the color
// scheme, and the corners are not those that the recipes were made for.
//
// The classes of RootClass come after the kit's, so they win, and one that is
// about something else ("overflow-hidden") needs no colors beside it. A
// Transparent window gets no background. A [tela.Backdrop] shows only through
// a root that lets it: add a RootClass such as "bg-background/60".
func App(app tela.App) tela.App {
	if app.Theme == nil {
		t := Theme()
		app.Theme = &t
	}
	root := "bg-background text-foreground"
	if app.Transparent {
		root = "text-foreground"
	}
	app.RootClass = strings.TrimSpace(root + " " + app.RootClass)
	return app
}
