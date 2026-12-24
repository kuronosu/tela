package main

import (
	"strings"
	"unicode/utf8"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// sidebar goes between the sections, marks the ones with unsaved changes, and
// shows whose window it is. In a narrow window (under 640 px) it is a header over
// the section: the name and whose window it is, and the sections as tabs.
type sidebar struct {
	Settings settings
	Current  string
	OnSelect func(section string)
}

func (x sidebar) Build() tela.Node {
	name := x.Settings.Get().Name
	return Div(Role("navigation"), AriaLabel("Preferences sections"),
		Class("flex w-60 shrink-0 flex-col gap-1 border-r border-border bg-card p-3",
			"max-[640px]:w-full max-[640px]:flex-row max-[640px]:flex-wrap max-[640px]:items-center max-[640px]:border-r-0 max-[640px]:border-b"),
		Div(Class("flex items-center gap-3 px-2 pt-2 pb-6 max-[640px]:pb-2"),
			Div(Class("relative flex size-9 items-center justify-center rounded-full bg-primary/20"),
				Div(Class("size-4 rounded-full bg-primary shadow-[0_0_14px_3px] shadow-primary/60"))),
			Div(Class("flex flex-col"),
				Span(Class("text-base leading-tight font-semibold tracking-tight"), Text("Darkroom")),
				Span(Class("text-xs text-muted-foreground"), Text("Preferences")))),
		// The sections are a row of their own in the narrow header.
		Div(Class("contents max-[640px]:order-1 max-[640px]:flex max-[640px]:w-full max-[640px]:flex-wrap max-[640px]:gap-1"), Map(pages, func(p page) tela.Node {
			current := ""
			if p.Label == x.Current {
				current = "page"
			}
			unsaved, note := x.Settings.Changed(p.Label), ""
			if unsaved {
				note = "Unsaved changes"
			}
			return Button(Key(p.Label), AriaCurrent(current), AriaDescription(note), OnClick(func() { x.OnSelect(p.Label) }),
				Class("group relative flex h-10 items-center gap-3 rounded-md px-3 text-sm text-muted-foreground transition-colors outline-none",
					"hover:bg-accent hover:text-accent-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50",
					"aria-[current=page]:bg-accent aria-[current=page]:font-medium aria-[current=page]:text-foreground",
					// A tab of the narrow header: the icon over the label.
					"max-[640px]:h-auto max-[640px]:flex-auto max-[640px]:flex-col max-[640px]:justify-center max-[640px]:gap-1 max-[640px]:px-1.5 max-[640px]:py-2 max-[640px]:text-xs"),
				Icon(p.Icon, Class("size-4 group-aria-[current=page]:text-primary")), Text(p.Label),
				If(unsaved, Span(Class("ml-auto size-1.5 rounded-full bg-primary max-[640px]:absolute max-[640px]:top-1.5 max-[640px]:right-1.5"))))
		})),
		Div(Class("mt-auto flex items-center gap-3 border-t border-border px-2 pt-4 max-[640px]:mt-0 max-[640px]:ms-auto max-[640px]:border-t-0 max-[640px]:pt-2 max-[640px]:pb-2"),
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
