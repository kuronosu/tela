package main

import (
	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// The rows and cards that more than one section uses.

// switchRow is a setting that is on or off, under a line that parts it from the
// one before.
func switchRow(label, hint string, on tela.Binding[bool]) tela.Node {
	return kit.Field{
		Orientation: kit.Horizontal, ControlAfter: true, Label: label, Description: hint,
		Class:    "items-center gap-6 border-t border-border py-4 first:border-t-0 first:pt-0 last:pb-0",
		Children: kit.Switch{Bind: on},
	}
}

// sliderRow is a number with its value written above the slider.
func sliderRow(label, hint string, v tela.Binding[float64], lo, hi float64, format string) tela.Node {
	return Div(Class("flex flex-col gap-3"),
		Div(Class("flex items-baseline justify-between"),
			Div(Class("flex flex-col gap-0.5"),
				Span(Class("text-sm leading-none font-medium"), Text(label)),
				Span(Class("text-sm text-muted-foreground"), Text(hint))),
			Span(Class("text-sm font-medium tabular-nums"), Textf(format, v.Get()))),
		kit.Slider{AriaLabel: label, Min: lo, Max: hi, Step: 1, Bind: v})
}

// optionCard draws a radio as a card, with picture above its label.
func optionCard(o kit.RadioItem[string], st kit.RadioState, picture tela.Node) tela.Node {
	return Button(Key(o.Value), st.Props,
		Class("flex flex-col items-start gap-1.5 rounded-lg border border-border bg-card p-3.5 text-left shadow-xs transition-colors outline-none",
			"hover:bg-accent aria-checked:border-primary aria-checked:bg-primary/10 aria-checked:ring-1 aria-checked:ring-primary",
			"focus-visible:ring-[3px] focus-visible:ring-ring/50"), // the last ring wins: after the checked one
		picture,
		Div(Class("flex items-center gap-2 text-sm font-medium"), st.Indicator, Text(o.Label)),
		P(Class("text-xs leading-snug text-muted-foreground"), Text(o.Description)))
}
