// Command hello is the smallest Tela program that looks like something: a
// static screen with a headline, a tagline and a rule, styled only with
// Tailwind classes. It is the README's hero image: `tela snapshot` renders it
// without a window.
package main

import (
	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
)

// Hello is the whole screen.
type Hello struct{}

func (Hello) Build() tela.Node {
	// The outer box scrolls: with large text or in a short window the screen
	// is taller than the window. When it is shorter, it is centered.
	return Div(Class("h-full overflow-y-auto bg-stone-200 text-stone-800"),
		Div(Class("flex flex-col justify-center min-h-full p-12"),
			Span(Class("text-sm font-medium tracking-widest text-stone-600"),
				Text("TELA / GO UI FRAMEWORK")),
			Span(Class("mt-4 text-8xl font-bold tracking-tight"),
				Text("Hello, Tela.")),
			Span(Class("mt-2 text-4xl text-stone-600"),
				Text("Interfaces, woven with Go.")),
			Div(Class("my-8 h-px bg-stone-300")),
			Span(Class("text-sm text-stone-600"),
				Text("No cgo. No webview. Every pixel drawn by Go.")),
		),
	)
}

// App is the window, and what `tela snapshot` and `tela inspect` render.
var App = tela.App{Title: "Tela", AppID: "dev.telaui.hello", Width: 800, Height: 450, Root: Hello{}}

func main() { tela.Main(App) }
