// Command ahead is the program of TestLiveAhead: a form whose title needs a
// second font.
package main

import (
	"syscall/js"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
)

func app() tela.Node {
	text, setText := tela.UseState("")
	n, setN := tela.UseState(0)
	js.Global().Set("state", map[string]any{"text": text, "clicks": n})
	return Div(Class("flex h-full flex-col bg-white"),
		H1(Class("h-10 text-3xl"), Text("Write 🎈")),
		Input(AriaLabel("Message"), Class("h-10 w-80 border"), Bind(text, setText)),
		Button(Class("h-10 border"), OnClick(func() { setN.Set(n + 1) }), Text("Add")))
}

func main() { tela.Main(tela.App{Title: "Ahead", Root: tela.C(app)}) }
