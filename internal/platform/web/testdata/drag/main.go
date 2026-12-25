// Command drag is the program TestLiveDrag drives: what it drags and what is
// dropped on it, told in the page's array `log`.
package main

import (
	"fmt"
	"os"
	"strings"
	"syscall/js"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/fonts/inter"
	. "github.com/kuronosu/tela/h"
)

func log(format string, args ...any) {
	js.Global().Get("log").Call("push", fmt.Sprintf(format, args...))
}

const cardType, binType = "application/x-card", "application/x-bin"

// source is something to drag, whose data fill gives.
func source(name string, fill func(*tela.DataTransfer)) tela.Node {
	return Div(Draggable(true), Role("img"), AriaLabel(name), Class("h-10 w-24 shrink-0 bg-sky-500"),
		OnClick(func() { log("%s click", name) }),
		OnPointerCancel(func() { log("%s cancel", name) }),
		OnDragStart(func(e tela.DragEvent) { log("%s start", name); fill(e.DataTransfer) }),
		OnDrag(func(e tela.DragEvent) { log("%s drag", name) }),
		OnDragEnd(func(e tela.DragEvent) {
			if e.DataTransfer == nil {
				log("%s end", name)
				return
			}
			log("%s end %v", name, e.DataTransfer.DropEffect)
		}))
}

// target takes cards, which move, and files.
func target(name string) tela.Node {
	return Div(Role("img"), AriaLabel(name), Class("h-20 w-40 shrink-0 bg-amber-200"),
		OnDragEnter(func() { log("%s enter", name) }),
		OnDragLeave(func() { log("%s leave", name) }),
		OnDragOver(func(e tela.DragEvent) {
			// The types asked for are those that the drop reads.
			if e.DataTransfer.Has(cardType) && e.DataTransfer.Has(binType) || e.DataTransfer.Has("Files") {
				e.PreventDefault()
				e.DataTransfer.DropEffect = e.DataTransfer.EffectAllowed & tela.DropMove
			}
		}),
		OnDrop(func(e tela.DragEvent) {
			dt := e.DataTransfer
			bin, _ := dt.Get(binType)
			var files []string
			for _, p := range dt.Files() {
				b, err := os.ReadFile(p)
				files = append(files, fmt.Sprintf("%s %s %v", p, b, err))
			}
			log("%s drop %q %q %x %s", name, dt.GetData(cardType), dt.Text(), bin, strings.Join(files, ","))
			if dt.GetData(cardType) == "" {
				dt.DropEffect = tela.DropNone
			}
		}))
}

func app() tela.Node {
	text, setText := tela.UseState("")
	js.Global().Set("field", text)
	return Div(Class("flex h-full flex-col gap-4 bg-white p-4"),
		Div(Class("flex flex-row gap-4"),
			source("card", func(dt *tela.DataTransfer) {
				dt.SetData(cardType, "7")
				dt.SetText("a card")
				dt.SetData("url", "https://telaui.dev/")
				dt.Set(binType, []byte{0xff, 0})
				dt.EffectAllowed = tela.DropCopy | tela.DropMove
			}),
			source("file", func(dt *tela.DataTransfer) {
				_ = os.WriteFile("/tmp/a b.txt", []byte("hi"), 0o600)
				_ = dt.SetFiles("/tmp/a b.txt")
			}),
			source("slider", func(*tela.DataTransfer) {}),
			Input(Class("h-8 w-40 border"), AriaLabel("field"), Bind(text, setText))),
		target("bin"),
		tela.Window{Title: "Second", Width: 200, Height: 120, Root: Div(Class("h-full bg-white p-4"), target("tray"))},
	)
}

func main() {
	js.Global().Set("log", js.Global().Get("Array").New())
	tela.Main(tela.App{Title: "Drags", AppID: "dev.telaui.drags", Fonts: []tela.Font{inter.Sans}, Root: tela.C(app)})
}
