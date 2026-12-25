package main

import (
	"errors"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/router"
	"github.com/kuronosu/tela/web"
)

// The pages: the start, a board's before anyone is on it, and what there is at
// a wrong address. The server makes them as HTML, light and dark.

// paper is the grid of the board, for a page.
const paper = "min-h-screen w-full bg-background bg-[length:32px_32px] " +
	"bg-[linear-gradient(var(--color-grid)_1px,transparent_1px),linear-gradient(90deg,var(--color-grid)_1px,transparent_1px)]"

const linkClass = "text-sm font-semibold underline underline-offset-4 " + focus

// page is a card of a few words on the paper.
func page(title, text string, children ...tela.Child) tela.Node {
	return Div(Class(paper, "flex flex-col items-center px-4 py-12 sm:py-24"),
		Div(append([]tela.Child{Role("main"), Class(float, "flex w-full max-w-lg flex-col gap-6 p-6 sm:p-10"),
			Div(Class("flex flex-col gap-3"),
				H1(Class("text-3xl font-bold tracking-tight"), Text(title)),
				P(Class("text-sm leading-relaxed"), Text(text)))},
			children...)...))
}

// start is /: make a board, or go back to one.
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
	return page("Whiteboard", "A board to draw and write on with others, at the same time. Everyone who has its link can use it.",
		web.Head{Title: "Whiteboard"},
		If(add.Err != nil, kit.Alert{Variant: kit.Destructive, Title: errorText(add.Err)}),
		Div(Class("flex flex-wrap gap-3"),
			kit.Button{Loading: add.IsPending, OnClick: open(false), Text: "New board"},
			kit.Button{Variant: kit.Outline, Class: "bg-transparent dark:bg-transparent", Disabled: add.IsPending, OnClick: open(true), Text: "Open the sample"},
		),
		hereOnly{Child: tela.C(latelyList)},
	)
}

func latelyList() tela.Node {
	lately, _ := useLately()
	if len(lately) == 0 {
		return nil
	}
	return Div(Class("flex flex-col gap-2 border-t border-foreground/20 pt-6"),
		H2(Class("text-sm font-semibold"), Text("Opened lately on this device")),
		Div(Role("list"), Class("-mx-3 flex flex-col"), Map(lately, func(l opened) tela.Node {
			return Div(Key(l.ID), Role("listitem"), Class("flex"),
				router.Link{To: "/b/" + l.ID, Class: "min-w-0 grow truncate px-3 py-2.5 text-sm hover:bg-accent " + focus, Text: l.Title})
		})),
	)
}

func nowhere() tela.Node { return missing("Page not found", "There is nothing at this address.") }

func missing(title, text string) tela.Node {
	return page(title, text,
		web.Head{Title: title + " · Whiteboard", NoIndex: true},
		Div(router.Link{To: "/", Class: linkClass, Text: "Go to the start"}),
	)
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// hereOnly shows what only this device knows, and before it, on the server's page
// too, something else.
type hereOnly struct {
	Child  tela.Component
	Before tela.Node
}

func (h hereOnly) Build() tela.Node {
	here, setHere := tela.UseState(false)
	tela.UseMount(func() func() {
		setHere.Set(true)
		return nil
	})
	return IfElse(here, h.Child, h.Before)
}

// boardPage is /b/:id.
func boardPage() tela.Node {
	id := router.UseParams()["id"]
	return tela.WithKey(boardRoom{id}, id)
}

type boardRoom struct{ ID string }

func (b boardRoom) Build() tela.Node {
	board := web.UseQuery(FindBoard, b.ID)
	if errors.Is(board.Err, web.NotFound) {
		return missing("Board not found", board.Err.Error())
	}
	// The server does not join a board: the program does.
	return hereOnly{Child: tela.WithKey(visitor(b), b.ID), Before: page(board.Data.Title, "Opening the board…",
		web.Head{Title: board.Data.Title + " · Whiteboard", NoIndex: true})}
}

// visitor is the person who opened the link, on its board. Without a name they
// see the board, and are asked for one before they draw.
type visitor struct{ ID string }

func (v visitor) Build() tela.Node {
	name, setName := useName()
	asking, setAsking := tela.UseState(false)
	shown := name // to the others
	if name == "" {
		shown = "Guest"
	}
	s := useStage(v.ID, shown)
	screen := boardScreen{Stage: s, ID: v.ID, Rename: func() { setAsking.Set(true) }}
	if name == "" || asking {
		screen.Ask = nameCard{Name: name, Save: func(n string) {
			setAsking.Set(false)
			setName(n)
			s.chosen()
		}}
	}
	return screen
}

// nameCard asks for the name that the others see.
type nameCard struct {
	Name string
	Save func(string)
}

func (n nameCard) Build() tela.Node {
	typed, setTyped := tela.UseState(n.Name)
	wrong, setWrong := tela.UseState("")
	return Div(Class("absolute inset-0 flex items-center justify-center bg-background/40 p-6"),
		Form(AriaLabel("Your name"), Class(float, "flex w-full max-w-sm flex-col gap-4 p-6"),
			OnKeyDown(func(e tela.KeyboardEvent) { e.StopPropagation() }), // letters are no shortcuts here
			OnSubmit(func() {
				name, err := checkName(typed)
				if err != nil {
					setWrong.Set(err.Error())
					return
				}
				n.Save(name)
			}),
			kit.Field{Label: "Your name", Description: "The others on the board see it.", Error: wrong,
				Children: kit.Input{Value: &typed, OnValueChange: setTyped.Set, AutoFocus: true}},
			kit.Button{Type: "submit", Text: "Join"},
		),
	)
}
