package main

import (
	"errors"
	"slices"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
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
		If(add.Err != nil, kit.Alert{Variant: kit.Destructive, Title: Text(errorText(add.Err))}),
		Div(Class("flex flex-wrap gap-3"),
			kit.Button{Loading: add.IsPending, OnClick: open(false), Children: Text("New board")},
			kit.Button{Variant: kit.Outline, Class: "bg-transparent dark:bg-transparent", Disabled: add.IsPending, OnClick: open(true), Children: Text("Open the sample")},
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
				router.Link{To: "/b/" + l.ID, Class: "min-w-0 grow truncate px-3 py-2.5 text-sm hover:bg-accent " + focus, Children: Text(l.Title)})
		})),
	)
}

func nowhere() tela.Node { return missing("Page not found", "There is nothing at this address.") }

func missing(title, text string) tela.Node {
	return page(title, text,
		web.Head{Title: title + " · Whiteboard", NoIndex: true},
		Div(router.Link{To: "/", Class: linkClass, Children: Text("Go to the start")}),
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

// opened is a board that was, on this device.
type opened struct{ ID, Title string }

// device is what is kept here, and not on the server. A preview gives one, so
// that it neither shows nor changes what is kept here.
type device struct {
	Name   string
	Boards []opened // the last one first
	Server string   // where its boards are
}

var (
	thisDevice    = new(device) // stands for the real one
	previewDevice = tela.CreateContext(thisDevice)
)

// useLately returns the boards opened here, and what to call when one opens.
func useLately() ([]opened, func(opened)) {
	preview := tela.UseContext(previewDevice)
	lately, set := desktop.UseSetting("whiteboard.boards", []opened(nil))
	if preview != thisDevice {
		return preview.Boards, func(opened) {}
	}
	return lately, func(o opened) {
		const most = 8
		set.Update(func(all []opened) []opened {
			all = slices.DeleteFunc(slices.Clone(all), func(a opened) bool { return a.ID == o.ID })
			all = append([]opened{o}, all...)
			return all[:min(len(all), most)]
		})
	}
}

// useName returns the name of the person, "" before they gave one.
func useName() (string, func(string)) {
	preview := tela.UseContext(previewDevice)
	name, set := desktop.UseSetting("whiteboard.name", "")
	if preview != thisDevice {
		return preview.Name, func(string) {}
	}
	return name, set.Set
}

// useLink returns the link of a board, "" when it has none.
func useLink(id string) string {
	if preview := tela.UseContext(previewDevice); preview != thisDevice {
		return preview.Server + "/b/" + id
	}
	return boardLink(id)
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
	return hereOnly{Child: visitor(b), Before: page(board.Data.Title, "Opening the board…",
		web.Head{Title: board.Data.Title + " · Whiteboard", NoIndex: true})}
}

// visitor is the person who opened the link. Without a name they see the board,
// and are asked for one before they draw.
type visitor struct{ ID string }

func (v visitor) Build() tela.Node {
	s := useStage()
	name, setName := useName()
	asking, setAsking := tela.UseState(false)
	screen := boardScreen{Stage: s, ID: v.ID, Name: name, Rename: func() { setAsking.Set(true) }}
	if name == "" {
		screen.Name = "Guest"
	}
	if s.c != nil {
		screen.Before = s.c.Items()
	}
	if name == "" || asking {
		screen.Ask = nameCard{Name: name, Save: func(n string) {
			setAsking.Set(false)
			setName(n)
		}}
	}
	return tela.WithKey(screen, screen.Name) // a Client has one name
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
			kit.Button{Type: "submit", Children: Text("Join")},
		),
	)
}
