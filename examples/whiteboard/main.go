// Whiteboard is a shared whiteboard: notes, pen strokes, shapes, arrows and
// text on a board without edges, where everyone who has the link sees the
// others draw. One package main runs in a browser with its server and in a
// desktop window. See README.md.
//
// This file is the app. From what a board is up to what a person sees of it:
//
//   - item.go and doc.go are what a board has and how it changes, on both
//     sides; api.go says what crosses between them.
//   - client.go is the board as a screen uses it, with undo.go and
//     connection.go.
//   - stage.go is what the person does with it: tools.go, pointer.go and
//     keys.go.
//   - screen.go is what they see: bars.go, header.go, list.go and notice.go.
//   - server.go, room.go and store.go are what only the server has: who may do
//     what, the open boards, and their files.
package main

import (
	"flag"
	"log"
	"strings"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/fonts/jetbrainsmono"
	"github.com/kuronosu/tela/router"
	"github.com/kuronosu/tela/web"
)

// App is the app. Each route is also a page that the server makes.
var App = tela.App{
	Title:       "Whiteboard",
	Description: "A whiteboard for everyone who has its link.",
	Width:       1280,
	Height:      800,
	Theme:       &theme,
	RootClass:   "bg-background text-foreground",
	Fonts:       []tela.Font{jetbrainsmono.Mono},
	Root:        router.Router{Children: routes},
}

var routes = router.Routes(
	router.Route{Path: "/", Element: tela.C(start)},
	router.Route{Path: "/b/:id", Element: tela.C(boardPage)},
	router.Route{Path: "*", Element: tela.C(nowhere)},
)

// server is the address of the server that a window works with, for the links of
// its boards; "" when it has the boards itself.
var server string

// atExit saves the boards. The server's files set it.
var atExit = func() {}

// main runs the app in the browser; the server, in the program that "tela build
// -web" makes or with the argument serve; and otherwise a window. A window
// works alone, unless it is given the address of a server or the link of a
// board:
//
//	whiteboard https://whiteboard.telaui.dev
//	whiteboard https://whiteboard.telaui.dev/b/JBSWY3DPEHPK3PXPJBSWY3DPEH
func main() {
	app := App
	if !web.ParseFlags() && !web.InBrowser && flag.Arg(0) != "" {
		address, board, linked := strings.Cut(flag.Arg(0), "/b/")
		server = strings.TrimSuffix(address, "/")
		if err := web.SetServer(address); err != nil {
			log.Fatal(err)
		}
		if linked {
			app.Root = router.Router{Initial: "/b/" + board, Children: routes}
		}
	}
	web.Main(app)
	atExit()
}
