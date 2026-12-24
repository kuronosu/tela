package main

import (
	"cmp"
	"slices"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"

	"github.com/kuronosu/tela/examples/settings/lucide"
)

// page is a section of the window: what the sidebar and the header say of it,
// and the component that shows it.
type page struct {
	Label, Eyebrow, Blurb string
	Icon                  tela.Icon
	Section               func(settings) tela.Node
}

// pages are the sections, in the order of the sidebar.
var pages = []page{
	{"General", "The room", "Where your negatives live and how they come in.", lucide.House,
		func(s settings) tela.Node { return generalSection{s} }},
	{"Develop", "The bath", "The look every new photo gets before you touch it.", lucide.SlidersHorizontal,
		func(s settings) tela.Node { return developSection{s} }},
	{"Export", "The print", "How finished frames leave the darkroom.", lucide.Upload,
		func(s settings) tela.Node { return exportSection{s} }},
	{"Safelight", "The light", "Dim the room, pick your red, size the contact sheet.", lucide.Lamp,
		func(s settings) tela.Node { return safelightSection{s} }},
	{"Account", "The ledger", "Who you are and what the archive costs.", lucide.User,
		func(s settings) tela.Node { return accountSection{s} }},
}

// Preferences is the window: the sidebar, the section that is open and the save
// bar. Start (a section) and Scenario (see scenario) only choose its first
// state, for the previews.
type Preferences struct{ Start, Scenario string }

func (w Preferences) Build() tela.Node {
	current, setCurrent := tela.UseState(cmp.Or(w.Start, pages[0].Label))
	s := useSettings(defaults, scenario(w.Scenario))
	shown := pages[max(0, slices.IndexFunc(pages, func(p page) bool { return p.Label == current }))]

	return Div(Class("flex h-screen max-[640px]:flex-col"),
		OnKeyDown(func(e tela.KeyboardEvent) {
			// Ctrl+S, or Cmd+S on macOS; a child that has the focus bubbles it up.
			if e.CmdOrCtrl() && e.Key == "s" {
				e.PreventDefault()
				s.Save()
			}
		}),
		sidebar{Settings: s, Current: current, OnSelect: setCurrent.Set},
		Div(Class("flex min-h-0 min-w-0 flex-1 flex-col"),
			Div(Class("min-h-0 flex-1 overflow-y-auto"),
				// The saved density is the space between the header and the cards.
				Div(Class("mx-auto flex max-w-3xl flex-col px-10 py-8 max-[640px]:px-4 max-[640px]:py-5", densityGap[s.Saved().Density]),
					pageHeader(shown),
					shown.Section(s))),
			saveBar{s}))
}

func pageHeader(p page) tela.Node {
	return Div(Class("flex flex-col gap-1.5"),
		Span(Class("text-xs font-semibold tracking-[0.2em] text-accent-text uppercase"), Text(p.Eyebrow)),
		H1(Class("text-3xl font-semibold tracking-tight"), Text(p.Label)),
		P(Class("text-sm text-muted-foreground"), Text(p.Blurb)))
}
