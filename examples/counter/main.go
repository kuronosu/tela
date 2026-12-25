// Command counter is the first app to read: a card with a label, a number and
// a button, styled only with Tailwind classes. A click adds one, the hover: and
// active: classes restyle the button under the pointer, and transition animates
// the change. The tests compare its render with Chromium's of the same markup.
package main

import (
	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
)

// Counter shows a count and a button that adds one.
type Counter struct{}

func (Counter) Build() tela.Node {
	count, setCount := tela.UseState(0)

	return Div(Class("flex items-center justify-center h-full bg-stone-200"),
		Div(Class("flex flex-col items-center gap-6 w-80 p-10 rounded-2xl",
			"bg-stone-50 border border-stone-300 shadow-xl text-stone-800"),
			Span(Class("text-sm font-medium tracking-widest text-stone-500"), Text("COUNT")),
			H1(Class("text-8xl font-bold tracking-tight tabular-nums"), Textf("%d", count)),
			Button(Class("w-full py-3 rounded-xl bg-stone-800 text-stone-100 font-medium",
				"hover:bg-stone-700 active:scale-95 transition",
				"focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-stone-800"),
				OnClick(func() { setCount.Update(func(n int) int { return n + 1 }) }),
				Text("Increment"),
			),
		),
	)
}

// App is the window, and what `tela snapshot` and `tela inspect` render.
var App = tela.App{Title: "Demo", Width: 800, Height: 600, Root: Counter{}}

func main() { tela.Main(App) }
