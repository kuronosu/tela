// Command ahead is the program of TestLiveAhead: a form whose title needs a
// second font.
package main

import (
	"fmt"
	"syscall/js"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/core"
)

func app() tela.Node {
	text, setText := tela.UseState("")
	n, setN := tela.UseState(0)
	js.Global().Set("state", map[string]any{"text": text, "sent": n})
	add := &core.FormAction{Submit: func([]core.FormField, func()) { setN.Set(n + 1) }}
	return Div(Class("flex h-full flex-col bg-white"),
		H1(Class("h-10 text-3xl"), Text("Write 🎈")),
		Form(core.SubmitTo(add), Class("flex flex-col"),
			Input(AriaLabel("Message"), Name("text"), Class("h-10 w-80 border"), Bind(text, setText)),
			Button(Class("h-10 border"), Text("Add"))))
}

// long is a page taller than its window, with a list in it. where says how far
// each is scrolled.
func long() tela.Node {
	list := tela.UseElementRef()
	tela.UseMount(func() func() {
		js.Global().Set("where", js.FuncOf(func(js.Value, []js.Value) any {
			_, y := list.ScrollOffset()
			return fmt.Sprintf("%.0f %.0f", 40-list.Bounds().Y, y)
		}))
		return nil
	})
	return Div(H1(Class("h-10 text-3xl"), Text("Write 🎈")),
		Div(Ref(list), AriaLabel("List"), Class("h-20 overflow-y-auto"), Div(Class("h-[500px]"))),
		Div(Class("h-[3000px]")))
}

func main() {
	root := tela.C(app)
	if js.Global().Get("location").Get("search").String() == "?long" {
		root = tela.C(long)
	}
	tela.Main(tela.App{Title: "Ahead", Root: root})
}
