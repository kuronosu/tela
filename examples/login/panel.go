package main

import (
	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// Panel is the brand side of the card, hidden below md:. It is decoration,
// so it keeps its own colors in both schemes: a gradient with a soft grid,
// two glows, and a glass card with a quote. Its headline follows the mode.
type Panel struct {
	Mode Mode
}

func (p Panel) Build() tela.Node {
	headline := "Desktop apps, woven from one codebase."
	if p.Mode == CreateAccount {
		headline = "Start weaving in minutes, free."
	}
	return Div(Class("relative hidden flex-col justify-between overflow-hidden bg-linear-to-br from-teal-500 via-emerald-600 to-cyan-900 p-10 text-white md:flex"),
		Div(Class("absolute inset-0 bg-[linear-gradient(to_right,rgba(255,255,255,0.08)_1px,transparent_1px),linear-gradient(to_bottom,rgba(255,255,255,0.08)_1px,transparent_1px)] bg-[size:32px_32px]")),
		Div(Class("absolute -top-24 -right-24 size-80 rounded-full bg-white/20 blur-3xl")),
		Div(Class("absolute -bottom-32 -left-24 size-96 rounded-full bg-cyan-300/25 blur-3xl")),
		Div(Class("relative flex flex-col items-start gap-5"),
			Div(Class("rounded-full border border-white/25 bg-white/10 px-3 py-1 text-xs font-medium backdrop-blur"),
				Text("Pure Go. One binary.")),
			H2(Class("max-w-xs text-4xl leading-tight font-semibold tracking-tight text-balance"),
				Text(headline)),
		),
		Div(Class("relative flex flex-col gap-5 rounded-2xl border border-white/25 bg-white/10 p-6 shadow-xl backdrop-blur-md"),
			P(Class("text-lg leading-snug font-medium tracking-tight text-balance"),
				Text("“We replaced three desktop codebases with one Go program, and it looks better than the web app did.”")),
			Div(Class("flex items-center gap-3"),
				kit.Avatar{Size: kit.Lg, Fallback: "PR", Class: "ring-2 ring-white/40", FallbackClass: "bg-white/25 text-sm font-medium text-white"},
				Div(Class("flex flex-col text-sm"),
					Span(Class("font-medium"), Text("Priya Raman")),
					Span(Class("text-white/70"), Text("Staff engineer, Northwind")),
				),
			),
		),
	)
}
