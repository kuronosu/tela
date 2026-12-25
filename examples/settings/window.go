package main

import (
	"cmp"
	"slices"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"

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
// state, for the previews. A narrow window shows the list of sections first,
// unless Start names one.
type Preferences struct{ Start, Scenario string }

func (w Preferences) Build() tela.Node {
	current, setCurrent := tela.UseState(cmp.Or(w.Start, pages[0].Label))
	s := useSettings(defaults, scenario(w.Scenario))
	shown := pages[max(0, slices.IndexFunc(pages, func(p page) bool { return p.Label == current }))]
	// Whether a narrow window shows the section, rather than the list of them. A
	// wider one shows both, whatever it says.
	open, setOpen := tela.UseState(w.Start != "")
	back, scroller := tela.UseElementRef(), tela.UseElementRef()
	leave := func() {
		scroller.ScrollTo(0, 0) // the next section starts at its top
		setOpen.Set(false)
	}

	return kit.StyleProvider{Style: &touchStyle, Children: Div(Class("flex h-screen max-[640px]:flex-col"),
		OnKeyDown(func(e tela.KeyboardEvent) {
			// The back button has no size where the sidebar shows. With a select,
			// a dialog or the color picker open, Escape is theirs.
			if e.Key == tela.KeyEscape && !s.popupOpen() && back.Bounds().Width > 0 {
				e.PreventDefault()
				leave()
			}
			// Ctrl+S, or Cmd+S on macOS; a child that has the focus bubbles it up.
			if e.CmdOrCtrl() && e.Key == "s" {
				e.PreventDefault()
				s.Save()
			}
		}),
		sidebar{Settings: s, Current: current, Open: open, OnSelect: func(section string) {
			setCurrent.Set(section)
			setOpen.Set(true)
		}},
		// Under a narrow window's list of sections there is only the save bar.
		Div(Class("flex min-h-0 min-w-0 flex-1 flex-col"), If(!open, Class("max-[640px]:flex-none")),
			Div(Class("flex h-14 shrink-0 items-center gap-1 border-b border-border px-2 min-[640px]:hidden"),
				If(!open, Class("max-[640px]:hidden")),
				kit.Button{Variant: kit.Ghost, Size: kit.Icon, Icon: lucide.ChevronLeft, AriaLabel: "Back to sections",
					Props: Ref(back), OnClick: leave},
				Span(Class("text-base font-medium"), Text("Preferences"))),
			Div(Class("min-h-0 flex-1 overflow-y-auto"), If(!open, Class("max-[640px]:hidden")), Ref(scroller),
				// The saved density is the space between the header and the cards.
				Div(Class("mx-auto flex max-w-3xl flex-col px-10 py-8 max-[640px]:px-4 max-[640px]:py-5", densityGap[s.Saved().Density]),
					pageHeader(shown),
					shown.Section(s))),
			saveBar{Settings: s, Alone: !open}))}
}

func pageHeader(p page) tela.Node {
	return Div(Class("flex flex-col gap-1.5"),
		Span(Class("text-xs font-semibold tracking-[0.2em] text-accent-text uppercase"), Text(p.Eyebrow)),
		H1(Class("text-3xl font-semibold tracking-tight"), Text(p.Label)),
		P(Class("text-sm text-muted-foreground"), Text(p.Blurb)))
}
