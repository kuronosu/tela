// Command ahead is the program of TestLiveAhead: a form whose title needs a
// second font.
package main

import (
	"fmt"
	"io"
	"strings"
	"syscall/js"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/kit"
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

// choices says what its form sends when it is asked to.
func choices() tela.Node {
	send := &core.FormAction{Submit: func(fields []core.FormField, _ func()) {
		go func() { // it reads a file
			var all []string
			for _, f := range fields {
				if f.File != nil {
					r, err := f.File.Open()
					if err == nil {
						var b []byte
						b, err = io.ReadAll(r)
						f.Value = f.File.Name + " " + string(b)
					}
					if err != nil {
						f.Value = err.Error()
					}
				}
				all = append(all, f.Name+" "+f.Value)
			}
			js.Global().Set("sent", strings.Join(all, ", "))
		}()
	}}
	return Form(core.SubmitTo(send), Class("flex flex-col bg-white"),
		H1(Class("h-10 text-3xl"), Text("Write 🎈")),
		kit.Checkbox{Name: "terms", Class: "size-10"},
		kit.Switch{Name: "news", DefaultChecked: true, Class: "h-10"},
		kit.RadioGroup[int]{Name: "plan", AriaLabel: "Plan", ItemClass: "size-10", Class: "gap-0", Items: []kit.RadioItem[int]{{Value: 1, Label: "Free"}, {Value: 2, Label: "Pro"}}},
		kit.Select[string]{Name: "fruit", AriaLabel: "Fruit", Class: "h-10", Items: []kit.SelectItem[string]{{Value: "fig", Label: "Fig"}, {Value: "kiwi", Label: "Kiwi"}}},
		kit.FileInput{Name: "photo", AriaLabel: "Photo", Class: "h-10"},
		Button(Class("h-10 border"), Text("Send")))
}

func main() {
	root := tela.C(app)
	switch js.Global().Get("location").Get("search").String() {
	case "?long":
		root = tela.C(long)
	case "?choices":
		root = tela.C(choices)
	}
	tela.Main(tela.App{Title: "Ahead", Root: root})
}
