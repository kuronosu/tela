package main

import (
	"strconv"
	"strings"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/router"
	"github.com/kuronosu/tela/web"

	"github.com/kuronosu/tela/examples/whiteboard/icons"
)

// What floats at the top of the board: its menu and name at the left, and who
// is here at the right.

type title struct {
	Stage *stage
	ID    string
}

func (t title) Build() tela.Node {
	return Div(Class(bar, "top-8 left-8 max-w-[calc(100%-11rem)]"),
		boardMenu(t),
		boardName{t.Stage},
	)
}

// boardName is the name of the board. A press on it opens it to be changed.
type boardName struct{ Stage *stage }

func (n boardName) Build() tela.Node {
	name := n.Stage.views.State.Get().Title
	editing, setEditing := tela.UseState(false)
	switch {
	case name == "": // the board is not here yet
		return nil
	case editing:
		return nameField{Stage: n.Stage, Name: name, Done: func() { setEditing.Set(false) }}
	}
	return H1(Class("flex h-full min-w-0"), Button(AriaLabel(name+", change the name"),
		Class("flex h-full min-w-0 items-center pe-4 text-sm font-semibold", focus), Span(Class("truncate"), Text(name)),
		OnClick(func() { setEditing.Set(true) })))
}

// nameField is where the name of the board is written.
type nameField struct {
	Stage *stage
	Name  string // as the board has it
	Done  func()
}

func (f nameField) Build() tela.Node {
	s := f.Stage
	was := tela.UseOnce(func() string { return f.Name }) // someone may change it meanwhile
	typed, setTyped := tela.UseState(was)
	// The field loses the focus after Enter and Escape too: it is over then.
	over := tela.UseRef(false)
	finish := func(keep bool) {
		if over.Current {
			return
		}
		over.Current = true
		f.Done()
		if name := strings.TrimSpace(typed); keep && name != "" && name != was {
			s.rename(name)
		}
	}
	return Input(AriaLabel("Name of the board"), AutoFocus(true), MaxLength(maxName), Bind(typed, setTyped),
		Class("me-2 h-8 w-52 min-w-0 bg-transparent px-1 text-sm font-semibold", focus),
		OnBlur(func() { finish(true) }),
		OnKeyDown(func(e tela.KeyboardEvent) {
			e.StopPropagation() // letters are no shortcuts here
			if e.Key == tela.KeyEnter || e.Key == tela.KeyEscape {
				finish(e.Key == tela.KeyEnter)
				s.pad.Focus()
			}
		}))
}

// boardMenu goes to other boards, and has what a phone's bars have no room for.
type boardMenu struct {
	Stage *stage
	ID    string
}

func (b boardMenu) Build() tela.Node {
	s, nav := b.Stage, router.UseNavigate()
	lately, _ := useLately()
	link := useLink(b.ID)
	add := web.UseMutation(MakeBoard)
	goTo := func(id string) { nav.To("/b/" + id) }
	items := []kit.MenuItem[string]{
		{Key: "new", Label: "New board", OnSelect: func() {
			add.Mutate(NewBoard{}, func(id string, err error) {
				if err != nil {
					s.note.say(err.Error())
					return
				}
				goTo(id)
			})
		}},
		{Key: "start", Label: "All your boards", OnSelect: func() { nav.To("/") }},
		{Kind: kit.MenuSeparator},
		{Key: "list", Label: "List of items", Shortcut: "L", OnSelect: s.showList},
	}
	items = append(items, zoomItems(s)...)
	if link != "" {
		items = append(items, kit.MenuItem[string]{Key: "link", Label: "Copy the link", OnSelect: func() { s.note.share(link) }})
	}
	items = append(items, latelyItems(b.ID, lately, goTo)...)
	return kit.DropdownMenu[string]{OnOpenChange: s.menu, Align: "start", Offset: 10, Class: "w-60", Items: items,
		Trigger: kit.TriggerFunc(func(p tela.Prop) tela.Node {
			return Button(p, AriaLabel("Boards"), keepFocus(), Class("flex h-full w-11 shrink-0 items-center justify-center", focus),
				Icon(icons.Menu, Class("size-5")))
		}),
	}
}

// latelyItems are the other boards that were opened here, under their heading.
func latelyItems(here string, lately []opened, open func(id string)) []kit.MenuItem[string] {
	var others []kit.MenuItem[string]
	for _, l := range lately {
		if l.ID != here && len(others) < 5 {
			others = append(others, kit.MenuItem[string]{Key: l.ID, Label: l.Title, OnSelect: func() { open(l.ID) }})
		}
	}
	if len(others) == 0 {
		return nil
	}
	heading := []kit.MenuItem[string]{{Kind: kit.MenuSeparator}, {Kind: kit.MenuLabel, Label: "Opened lately"}}
	return append(heading, others...)
}

// ---- Who is here.

type people struct {
	Stage  *stage
	ID     string
	Rename func() // asks for another name of the person
}

func (p people) Build() tela.Node {
	s, others := p.Stage, p.Stage.views.People.Get()
	state := s.views.State.Get()
	open, setOpen := tela.UseState(false)
	me := Person{Name: state.Name, Tone: state.Tone}
	all := append([]Person{me}, others...)
	const most = 3
	link := useLink(p.ID)
	return Div(Class(bar, "top-8 right-4 gap-3 px-2"),
		kit.Popover{Open: &open, OnOpenChange: setOpen.Set, Align: "end", Offset: 14, AriaLabel: "Who is here", Class: "w-64 border-2 p-0",
			Trigger: kit.TriggerFunc(func(q tela.Prop) tela.Node {
				return Button(q, keepFocus(), AriaLabel(headcount(len(all))), Class("flex h-full items-center -space-x-2", focus),
					MapIndex(all[:min(len(all), most)], func(i int, who Person) tela.Node { return face(who) }),
					If(len(all) > most, Span(Class("ps-3 text-xs font-medium"), Textf("+%d", len(all)-most))))
			}),
			Children: Div(Class("flex max-h-80 flex-col overflow-y-auto py-1"),
				MapIndex(all, func(i int, who Person) tela.Node {
					return personRow(who, i == 0, func() {
						setOpen.Set(false)
						if i == 0 {
							p.Rename()
						} else {
							s.goTo(who.ID)
						}
					})
				}),
			),
		},
		If(link != "", Button(keepFocus(), OnClick(func() { s.note.share(link) }), Text("Share"),
			Class("flex h-8 items-center bg-primary px-4 text-xs font-semibold text-primary-foreground hover:bg-primary/85 max-sm:hidden",
				"outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-card"))),
	)
}

// personRow is a person in the list of who is here. A press goes to where they
// are or, on oneself, asks for another name.
func personRow(who Person, me bool, onClick func()) tela.Node {
	label, does := who.Name, "Go to where they are"
	if me {
		label, does = who.Name+" (you)", "Change your name"
	}
	return Button(Key(who.ID), AriaLabel(label+". "+does), OnClick(onClick),
		Class("flex items-center gap-3 px-3 py-2 text-start hover:bg-accent", focus),
		face(who),
		Span(Class("flex min-w-0 flex-col"),
			Span(Class("truncate text-sm font-medium"), Text(label)),
			Span(Class("text-xs text-muted-foreground"), Text(does))),
	)
}

func headcount(n int) string {
	if n == 1 {
		return "1 person here"
	}
	return strconv.Itoa(n) + " people here"
}

// face is a person's initial on their color.
func face(who Person) tela.Node {
	initial := ""
	for _, r := range who.Name {
		initial = strings.ToUpper(string(r))
		break
	}
	return Span(Key(who.ID), AriaHidden(true),
		Class("flex size-8 shrink-0 items-center justify-center rounded-full border-2 border-card text-xs font-semibold text-on-person", personClass[who.Tone]),
		Text(initial))
}
