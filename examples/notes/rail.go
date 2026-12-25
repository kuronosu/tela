package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/notes/icons"
	. "github.com/kuronosu/tela/h"
)

// Rail is the first pane: the New note button, the views, the folders and
// the tags, and Preferences at the bottom. It shares the title bar's color,
// so the window's chrome is one frame around the notes. Choosing an item
// shows the overview of that filter (OnFilter), also when it is the one
// that is already chosen: that is the way back from a note.
type Rail struct {
	Book    notebook
	Filter  filter
	OnPrefs func()
	// Account is the sign-in and the sync status (account.go), shown above
	// Preferences; Notice is the update notice (updates.go). Either may be
	// nil.
	Account, Notice tela.Child
}

func (r Rail) Build() tela.Node {
	notes := r.Book.seen()
	count := func(f filter) int { return len(visible(notes, f, "")) }
	item := func(icon tela.Icon, label string, f filter) tela.Node {
		return tela.WithKey(RailItem{Icon: icon, Label: label, Count: count(f), Active: r.Filter == f,
			OnClick: func() { r.Book.choose(f) }}, f.Kind+":"+f.Name)
	}
	return Div(Class("flex w-44 shrink-0 flex-col gap-5 bg-sidebar px-2 pb-2 text-sm max-[45rem]:w-full"),
		Button(OnClick(r.Book.newNote),
			Class("flex h-9 w-full items-center justify-center gap-2 rounded-lg bg-primary text-[0.8125rem] font-semibold text-primary-foreground",
				"outline-none transition hover:bg-primary/90 focus-visible:ring-[3px] focus-visible:ring-ring/40 active:scale-[0.98]"),
			Icon(icons.Plus, Class("size-4")), Text("New note")),
		Div(Class("flex min-h-0 flex-1 flex-col gap-5 overflow-y-auto max-[45rem]:flex-none max-[45rem]:overflow-visible"), Role("navigation"), AriaLabel("Library"),
			Div(Class("flex flex-col gap-px max-[45rem]:flex-row max-[45rem]:flex-wrap"),
				item(icons.Library, "All notes", viewAll),
				item(icons.Pin, "Pinned", viewPinned),
				item(icons.CircleDashed, "Unsaved", viewUnsaved),
			),
			If(len(folders(notes)) > 0, Div(Class("flex flex-col gap-px max-[45rem]:flex-row max-[45rem]:flex-wrap"),
				Span(Class("px-2 pb-1 max-[45rem]:w-full text-[0.6875rem] font-medium tracking-wide text-muted-foreground uppercase"), Text("Folders")),
				Map(folders(notes), func(f string) tela.Node { return item(icons.Folder, f, filter{kindFolder, f}) }),
			)),
			If(len(tagsOf(notes)) > 0, Div(Class("flex flex-col gap-1.5"),
				Span(Class("px-2 text-[0.6875rem] font-medium tracking-wide text-muted-foreground uppercase"), Text("Tags")),
				Div(Class("flex flex-wrap gap-1 px-1"),
					Map(tagsOf(notes), func(t string) tela.Node {
						f := filter{kindTag, t}
						return tela.WithKey(TagChip{Tag: t, Active: r.Filter == f, OnClick: func() { r.Book.choose(f) }}, t)
					}),
				),
			)),
		),
		r.Account,
		r.Notice,
		Button(OnClick(r.OnPrefs),
			Class("flex h-8 w-full items-center gap-2.5 rounded-md px-2 text-start text-[0.8125rem] text-foreground/70 outline-none transition-colors",
				"hover:bg-accent/60 hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/40"),
			Icon(icons.Settings, Class("size-4 shrink-0 text-muted-foreground")), Text("Preferences")),
	)
}

// RailItem is a row of the rail: an icon, a name and a count. The chosen one
// is aria-current. It is named by its label alone, without the count.
type RailItem struct {
	Icon    tela.Icon
	Label   string
	Count   int
	Active  bool
	OnClick func()
}

func (r RailItem) Build() tela.Node {
	cur := ""
	if r.Active {
		cur = "page"
	}
	return Button(AriaLabel(r.Label), AriaCurrent(cur), OnClick(r.OnClick),
		Class("group flex h-8 w-full items-center gap-2.5 rounded-md px-2 max-[45rem]:w-auto max-[45rem]:flex-auto text-start text-[0.8125rem] text-foreground/70 outline-none transition-colors",
			"hover:bg-accent/60 hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/40",
			"aria-[current=page]:bg-accent aria-[current=page]:font-medium aria-[current=page]:text-foreground"),
		Icon(r.Icon, Class("size-4 shrink-0 text-muted-foreground group-aria-[current=page]:text-gold")),
		Span(Class("min-w-0 flex-1 truncate"), Text(r.Label)),
		If(r.Count > 0, Span(Class("text-[0.6875rem] text-muted-foreground tabular-nums"), Textf("%d", r.Count))),
	)
}

// TagChip is a #tag of the rail that filters the notes.
type TagChip struct {
	Tag     string
	Active  bool
	OnClick func()
}

func (t TagChip) Build() tela.Node {
	cur := ""
	if t.Active {
		cur = "page"
	}
	return Button(AriaCurrent(cur), OnClick(t.OnClick),
		Class("rounded-md border border-border px-1.5 py-0.5 text-[0.75rem] text-muted-foreground outline-none transition-colors",
			"hover:border-input hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/40",
			"aria-[current=page]:border-gold/50 aria-[current=page]:bg-gold/10 aria-[current=page]:text-gold"),
		Text("#"+t.Tag))
}
