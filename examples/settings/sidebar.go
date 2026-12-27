package main

import (
	"strings"
	"unicode/utf8"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"

	"github.com/kuronosu/tela/examples/settings/lucide"
)

// sidebar goes between the sections, marks the ones with unsaved changes, and
// shows whose window it is. In a narrow window (under 640 px) it is a screen of
// its own, the list of the sections.
type sidebar struct {
	Settings settings
	Current  string
	Open     bool // a narrow window shows the section instead
	OnSelect func(section string)
}

func (x sidebar) Build() tela.Node {
	name := x.Settings.Get().Name
	return Div(Role("navigation"), AriaLabel("Preferences sections"),
		Class("flex w-60 shrink-0 flex-col gap-1 border-r border-border bg-card p-3",
			"max-[640px]:min-h-0 max-[640px]:w-full max-[640px]:flex-1 max-[640px]:shrink max-[640px]:overflow-y-auto max-[640px]:border-r-0"),
		If(x.Open, Class("max-[640px]:hidden")),
		Div(Class("flex items-center gap-3 px-2 pt-2 pb-6"),
			Div(Class("relative flex size-9 items-center justify-center rounded-full bg-primary/20"),
				Div(Class("size-4 rounded-full bg-primary shadow-[0_0_14px_3px] shadow-primary/60"))),
			Div(Class("flex flex-col"),
				Span(Class("text-base leading-tight font-semibold tracking-tight"), Text("Darkroom")),
				Span(Class("text-xs text-muted-foreground"), Text("Preferences")))),
		Map(pages, func(p page) tela.Node {
			current := ""
			if p.Label == x.Current {
				current = "page"
			}
			unsaved, note := x.Settings.Changed(p.Label), ""
			if unsaved {
				note = "Unsaved changes"
			}
			return Button(Key(p.Label), AriaCurrent(current), AriaDescription(note), OnClick(func() { x.OnSelect(p.Label) }),
				// The current section is marked where it shows beside the list.
				Class("group relative flex h-10 shrink-0 items-center gap-3 rounded-md px-3 text-sm text-muted-foreground transition-colors outline-none",
					"hover:bg-accent hover:text-accent-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50",
					"min-[640px]:aria-[current=page]:bg-accent min-[640px]:aria-[current=page]:font-medium min-[640px]:aria-[current=page]:text-foreground",
					"max-[640px]:h-12 max-[640px]:text-base max-[640px]:text-foreground"),
				Icon(p.Icon, Class("size-4 min-[640px]:group-aria-[current=page]:text-primary")), Text(p.Label),
				If(unsaved, Span(Class("ml-auto size-1.5 rounded-full bg-primary"))),
				Icon(lucide.ChevronRight, Class("size-4 text-muted-foreground min-[640px]:hidden"), If(!unsaved, Class("ml-auto"))))
		}),
		Div(Class("mt-auto flex items-center gap-3 border-t border-border px-2 pt-4"),
			kit.Avatar{Fallback: initials(name)},
			Div(Class("flex min-w-0 flex-col text-sm"),
				Span(Class("truncate font-medium"), Text(name)),
				Span(Class("text-xs text-muted-foreground"), Text("Fixer plan")))),
	)
}

// initials are the first letter of each word of a name.
func initials(name string) string {
	out := ""
	for _, word := range strings.Fields(name) {
		first, _ := utf8.DecodeRuneInString(word)
		out += string(first)
	}
	return out
}
