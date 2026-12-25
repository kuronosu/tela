package main

import (
	"fmt"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/notes/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// searchBox is the flat search field of the list and the overview: it
// filters the notes by their title and text.
func searchBox(query string, set func(string), class string) tela.Node {
	return Label(Class("relative flex", class),
		Icon(icons.Search, Class("pointer-events-none absolute start-3 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground")),
		Input(Type("search"), AriaLabel("Search notes"), Placeholder("Search"), Bind(query, set),
			Class("block h-9 w-full rounded-lg border border-border bg-card ps-9 pe-3 text-[0.8125rem] outline-none placeholder:text-muted-foreground",
				"focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/25")))
}

// List is the second pane, next to an open note: the search field and the
// cards of the notes of the chosen filter in a column, the open one marked
// with aria-current. Escape in it clears the search and then goes back to
// the overview (OnBack).
type List struct {
	Filter   filter
	Query    string
	Notes    []Note
	Current  int
	Previews bool
	Card     Card // what every card has
}

func (l List) Build() tela.Node {
	book := l.Card.Book
	escape := OnKeyDown(func(e tela.KeyboardEvent) {
		if e.Key != "Escape" || e.Ctrl || e.Alt || e.Meta || e.Shift {
			return
		}
		e.PreventDefault()
		if l.Query != "" {
			book.search("")
			return
		}
		book.choose(l.Filter)
	})
	return Div(Class("flex w-64 shrink-0 flex-col gap-3 border-e border-border pt-3 max-[45rem]:h-72 max-[45rem]:w-full max-[45rem]:border-e-0 max-[45rem]:border-b"), escape,
		searchBox(l.Query, book.search, "mx-3"),
		Div(Class("flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto px-3 pb-3"), Role("navigation"), AriaLabel("Notes"),
			Map(l.Notes, func(n Note) tela.Node {
				c := l.Card
				c.Note, c.Active, c.Preview = n, n.ID == l.Current, l.Previews
				return tela.WithKey(c, n.ID)
			}),
			If(len(l.Notes) == 0, Span(Class("px-1 py-6 text-center text-[0.8125rem] text-muted-foreground"), Text(nothingText(l.Query)))),
		),
	)
}

// nothingText says why a list is empty.
func nothingText(query string) string {
	if query != "" {
		return fmt.Sprintf("Nothing matches %q.", query)
	}
	return "No notes here yet."
}

// Card is a note as a card: its title, a few lines of text, its folder and
// its date, a dot while it has unsaved changes and a pin while it is
// pinned. It is a button named by the heading of the note, and aria-current
// while it is the open one. Grid is the card of the overview, which shows
// more text than the one of the list; Preview, for the list, turns the text
// off.
type Card struct {
	Book    notebook
	Files   files
	Locks   locks
	Note    Note
	Active  bool
	Grid    bool
	Preview bool
	Keys    keyring
}

func (c Card) Build() tela.Node {
	n := c.Note
	cur := ""
	if c.Active {
		cur = "page"
	}
	name := n.Heading()
	if n.Dirty() {
		name += ", unsaved changes"
	}
	if n.Locked {
		name += ", locked"
	}
	lines, limit := "line-clamp-2", 140
	if c.Grid {
		lines, limit = "line-clamp-4", 280
	}
	pin := "Pin"
	if n.Pinned {
		pin = "Unpin"
	}
	lock := "Lock"
	switch {
	case n.Hidden():
		lock = "Unlock"
	case n.Locked:
		lock = "Lock now"
	}
	noLock := c.Keys.Missing || c.Keys.Busy
	// The context menu: a right click, or Shift+F10 with the card focused.
	items := []kit.MenuItem[string]{
		{Key: "pin", Label: pin, Icon: icons.Pin, OnSelect: func() { c.Book.togglePin(n.ID) }},
		{Key: "lock", Label: lock, Icon: icons.Lock, Disabled: noLock, OnSelect: func() { c.Locks.toggleLock(n.ID) }},
	}
	if n.Unlocked {
		items = append(items, kit.MenuItem[string]{Key: "remove-lock", Label: "Remove lock", Icon: icons.LockOpen, Disabled: noLock,
			OnSelect: func() { c.Locks.removeLock(n.ID) }})
	}
	items = append(items, kit.MenuItem[string]{Key: "copy-link", Label: "Copy link", Icon: icons.Link, OnSelect: func() { c.Book.copyLink(n.ID) }})
	if !n.Hidden() {
		items = append(items,
			kit.MenuItem[string]{Key: "print", Label: "Print…", Icon: icons.Printer, OnSelect: func() { c.Files.print(n.ID) }},
			kit.MenuItem[string]{Key: "export", Label: "Export as PDF…", Icon: icons.FileDown, Disabled: n.Locked, OnSelect: func() { c.Files.export(n.ID) }})
	}
	items = append(items,
		kit.MenuItem[string]{Key: "delete", Label: "Delete", Icon: icons.Trash, Variant: kit.Destructive, OnSelect: func() { c.Book.askDelete(n.ID) }})
	return kit.ContextMenu[string]{
		AriaLabel: "Note actions", Class: "w-full",
		Items:    items,
		Children: c.button(name, cur, lines, limit),
	}
}

// button is the card itself.
func (c Card) button(name, cur, lines string, limit int) tela.Node {
	n := c.Note
	return Button(AriaLabel(name), AriaCurrent(cur), OnClick(func() { c.Book.selectNote(n.ID) }),
		Class("flex w-full flex-col gap-2 rounded-xl border border-border bg-card p-3.5 text-start outline-none transition-colors",
			"hover:border-input aria-[current=page]:border-gold/60 aria-[current=page]:ring-1 aria-[current=page]:ring-gold/25",
			"focus-visible:ring-[3px] focus-visible:ring-ring/40"), // the last ring wins: after the current one
		Span(Class("flex items-center gap-2"),
			Span(Class("min-w-0 flex-1 truncate text-[0.875rem] font-semibold tracking-tight"), Text(n.Heading())),
			If(n.Dirty(), Span(Class("size-1.5 shrink-0 rounded-full bg-gold"), AriaHidden(true))),
			If(n.Locked, Icon(icons.Lock, Class("size-3 shrink-0 text-muted-foreground"), AriaHidden(true))),
			If(n.Pinned, Icon(icons.Pin, Class("size-3 shrink-0 text-gold"), AriaHidden(true))),
		),
		If((c.Grid || c.Preview) && !n.Locked, Span(Class("text-start text-[0.8125rem] leading-5 text-muted-foreground", lines), Text(n.Snippet(limit)))),
		Span(Class("flex items-center gap-1.5 text-[0.6875rem] text-muted-foreground"),
			If(n.Folder != "", Span(Class("flex min-w-0 items-center gap-1"),
				Icon(icons.Folder, Class("size-3 shrink-0")), Span(Class("truncate"), Text(n.Folder)))),
			Span(Class("ms-auto shrink-0 tabular-nums"), Text(n.When())),
		),
	)
}

// Overview is what the notes pane shows with no note open: the title of the
// filter with the number of notes, the search field and a grid of cards.
type Overview struct {
	Filter filter
	Query  string
	Notes  []Note
	Card   Card // what every card has
}

func (o Overview) Build() tela.Node {
	return Div(Class("flex min-w-0 flex-1 flex-col gap-4 overflow-y-auto px-7 pt-6 pb-6 max-[45rem]:flex-none max-[45rem]:overflow-visible max-[45rem]:px-4"),
		Div(Class("flex items-center gap-4 max-[45rem]:flex-wrap"),
			Div(Class("flex min-w-0 flex-1 items-baseline gap-3 max-[45rem]:basis-full"),
				H1(Class("truncate text-2xl font-semibold tracking-tight"), Text(o.Filter.Title())),
				Span(Class("text-sm text-muted-foreground tabular-nums"), Textf("%d", len(o.Notes))),
			),
			searchBox(o.Query, o.Card.Book.search, "w-56 shrink-0 max-[45rem]:w-full"),
		),
		Div(Class("grid grid-cols-2 items-start gap-3 min-[880px]:grid-cols-3 max-[45rem]:grid-cols-1"),
			Map(o.Notes, func(n Note) tela.Node {
				c := o.Card
				c.Note, c.Grid = n, true
				return tela.WithKey(c, n.ID)
			}),
		),
		If(len(o.Notes) == 0, Span(Class("py-10 text-center text-sm text-muted-foreground"), Text(nothingText(o.Query)))),
	)
}
