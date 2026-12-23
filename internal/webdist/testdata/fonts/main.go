// Command fonts is the program of TestLiveFonts: rows of text that each
// need another font, shown one more by each click.
package main

import (
	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
)

var rows = []tela.Node{
	Div(Class("h-10"), Text("Hello")),
	Div(Class("h-10"), Text("🎈🎈🎈")),
	Div(Class("h-10 font-mono"), Text("mono")),
	Div(Class("h-10 font-['Mine']"), Text("mine")),
	Div(Class("h-10"), Text("مرحبا")),
}

func app() tela.Node {
	n, setN := tela.UseState(1)
	args := []tela.Child{Class("size-full bg-white text-black text-3xl"), OnClick(func() { setN.Set(n + 1) })}
	for _, r := range rows[:min(n, len(rows))] {
		args = append(args, r)
	}
	return Div(args...)
}

func main() {
	tela.Main(tela.App{Title: "Fonts", Root: tela.C(app), Fonts: []tela.Font{tela.FontURL("Mine", "mine.ttf")}})
}
