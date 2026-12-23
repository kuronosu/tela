package main

import (
	"errors"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/router"
	"github.com/kuronosu/tela/web"
)

// The screens, plain for now: the board is a list.

// start is /: make a board.
func start() tela.Node {
	add := web.UseMutation(MakeBoard)
	nav := router.UseNavigate()
	open := func(sample bool) func() {
		return func() {
			add.Mutate(NewBoard{Sample: sample}, func(id string, err error) {
				if err == nil {
					nav.To("/b/" + id)
				}
			})
		}
	}
	return page("Whiteboard", "A board without edges. Who has its link draws on it with you.",
		web.Head{Title: "Whiteboard"},
		If(add.Err != nil, kit.Alert{Variant: kit.Destructive, Title: Text(errorText(add.Err))}),
		Div(Class("flex flex-wrap gap-3"),
			kit.Button{Loading: add.IsPending, OnClick: open(false), Children: Text("New board")},
			kit.Button{Variant: kit.Outline, Disabled: add.IsPending, OnClick: open(true), Children: Text("Start from a sample")},
		),
	)
}

// page is a screen of a few words.
func page(title, text string, children ...tela.Child) tela.Node {
	return Div(append([]tela.Child{Role("main"), Class("mx-auto flex w-full max-w-md flex-col gap-4 px-4 py-16"),
		H1(Class("text-2xl font-bold tracking-tight"), Text(title)),
		P(Class("text-muted-foreground"), Text(text)),
	}, children...)...)
}

func nowhere() tela.Node { return missing("Page not found", "There is nothing at this address.") }

func missing(title, text string) tela.Node {
	return page(title, text,
		web.Head{Title: title + " · Whiteboard", NoIndex: true},
		router.Link{To: "/", Class: "font-medium underline underline-offset-4", Children: Text("Make a board")},
	)
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// boardPage is /b/:id. It asks for a name, and then joins the board.
func boardPage() tela.Node {
	id := router.UseParams()["id"]
	board := web.UseQuery(FindBoard, id)
	typed, setTyped := tela.UseState("")
	name, setName := tela.UseState("")
	wrong, setWrong := tela.UseState("")
	switch {
	case errors.Is(board.Err, web.NotFound):
		return missing("Board not found", board.Err.Error())
	case name != "":
		return tela.WithKey(boardScreen{ID: id, Name: name}, id+" "+name)
	}
	join := func() {
		n, err := checkName(typed)
		if err != nil {
			setWrong.Set(err.Error())
			return
		}
		setName.Set(n)
	}
	return page(board.Data.Title, "Who are you? The others on the board see your name.",
		// The address is the key to the board: no search engine gets it.
		web.Head{Title: board.Data.Title + " · Whiteboard", NoIndex: true},
		If(board.Err != nil, kit.Alert{Variant: kit.Destructive, Title: Text(errorText(board.Err))}),
		Form(Class("flex flex-col gap-4"), OnSubmit(join),
			kit.Field{Label: "Name", Error: wrong, Children: kit.Input{Value: &typed, OnValueChange: setTyped.Set, AutoFocus: true}},
			kit.Button{Type: "submit", Children: Text("Join")},
		),
	)
}

// boardScreen is a board as a list of its items.
type boardScreen struct{ ID, Name string }

func (b boardScreen) Build() tela.Node {
	c, views := useClient(b.ID, b.Name)
	state := views.State.Get()
	do := func(label string, on bool, f func()) tela.Node {
		return kit.Button{Variant: kit.Outline, Size: kit.Sm, Disabled: !on, OnClick: f, Children: Text(label)}
	}
	phase := map[Phase]string{Connecting: "Connecting…", Online: "Online", Offline: "Trying to reach the server…", Failed: state.Err}[state.Phase]
	return Div(Role("main"), Class("flex h-screen flex-col gap-3 overflow-y-auto p-4"),
		web.Head{Title: state.Title + " · Whiteboard", NoIndex: true},
		H1(Class("text-xl font-bold"), Text(state.Title)),
		P(Role("status"), Class("text-sm text-muted-foreground"), Text(phase+" "+state.Refused)),
		Div(Role("list"), AriaLabel("People"), Class("flex gap-2 text-sm"), Map(views.People.Get(), func(p Person) tela.Node {
			return Span(Key(p.ID), Role("listitem"), Text(p.Name))
		})),
		Div(Class("flex gap-2"),
			do("Add a note", state.Phase == Online || state.Phase == Offline, func() {
				_, _ = c.AddItem(Item{Kind: KindNote, W: 164, H: 148, Text: "A note by " + b.Name})
			}),
			do("Undo", state.CanUndo, func() { _ = c.Undo() }),
			do("Redo", state.CanRedo, func() { _ = c.Redo() }),
		),
		Div(Role("list"), AriaLabel("Items"), Class("flex flex-col gap-1"), Map(views.Items.Get(), func(it *Item) tela.Node {
			return Div(Key(it.ID), Role("listitem"), Class("flex items-center gap-2 text-sm"),
				Textf("%s %s", it.Kind, it.Text),
				kit.Button{Variant: kit.Ghost, Size: kit.Sm, AriaLabel: "Delete " + it.Text, Children: Text("×"), OnClick: func() {
					_ = c.Do(Op{Do: Remove, Item: Item{ID: it.ID}})
				}},
			)
		})),
	)
}
