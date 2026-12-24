package main

import (
	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// Gallery is the page. The fields only choose the first state, for the
// previews: Still starts the particles paused, Probe says which point of the
// chart shows its value before the pointer touches it (-1: none), and Doodle
// puts a drawing on the sketch pad.
type Gallery struct {
	Still  bool
	Probe  int
	Doodle bool
}

func (g Gallery) Build() tela.Node {
	return Div(Class("h-screen overflow-y-auto"),
		Div(Class("mx-auto flex max-w-6xl flex-col gap-5 px-4 py-6 sm:px-8"),
			Div(Class("flex flex-wrap items-end justify-between gap-x-6 gap-y-3"),
				Div(Class("flex flex-col gap-1.5"),
					Span(Class("text-xs font-semibold tracking-[0.2em] text-primary uppercase"), Text("h.Canvas")),
					H1(Class("text-3xl font-semibold tracking-tight"), Text("Drawn by a Go function")),
					P(Class("text-sm text-muted-foreground"),
						Text("The 2D context of a browser's canvas, as a Go function that runs when something changes and follows the theme."))),
				kit.Badge{Variant: kit.Outline, Dot: true, DotClass: "bg-emerald-500", Text: "0% CPU when nothing moves"}),
			ChartCard{Probe: g.Probe},
			Div(Class("grid grid-cols-1 gap-6 lg:grid-cols-2"),
				ParticlesCard{Still: g.Still},
				SketchCard{Doodle: g.Doodle})))
}

// tight is the padding of the parts of a card, which narrows in a narrow window.
const tight = "px-4 sm:px-6"

// cardTitle is the head of the three cards: an icon and a title.
func cardTitle(icon tela.Icon, title string) tela.Component {
	return Div(Class("flex items-center gap-2"),
		Icon(icon, Class("size-4 text-primary")), Span(Text(title)))
}
