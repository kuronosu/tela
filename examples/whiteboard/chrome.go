package main

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/router"
	"github.com/kuronosu/tela/web"

	"github.com/kuronosu/tela/examples/whiteboard/icons"
)

// The cards that float over the board. Each reads the few Values that it shows,
// so choosing a tool builds the tools and nothing else.

// bar is a card in a row: the shape of all of them.
const bar = float + " absolute flex h-12 items-center"

// keepFocus leaves the focus on the board when a button is pressed, so that the
// keys go on meaning what they do there. The Tab key still goes through all.
func keepFocus() tela.Prop {
	return OnMouseDown(func(e tela.MouseEvent) { e.PreventDefault() })
}

// cell is a button of a bar, with its name in a tooltip, and the key that does
// the same: "Mod+Z" is with Ctrl, or Command on a Mac.
type cell struct {
	Name, Key string
	Icon      tela.Icon
	Pressed   *bool // of one that stays down
	Disabled  bool
	Class     string
	OnClick   func()
}

func (c cell) Build() tela.Node {
	// As a person reads them, and as a screen reader needs them.
	keys, aria := strings.Replace(c.Key, "Mod", "Ctrl", 1), strings.Replace(c.Key, "Mod", "Control", 1)
	if tela.UsePlatformKeys() == "darwin" {
		keys = strings.NewReplacer("Mod+Shift+", "⇧⌘", "Mod+", "⌘").Replace(c.Key)
		aria = strings.Replace(c.Key, "Mod", "Meta", 1)
	}
	if c.Key == "+" {
		aria = "Plus"
	}
	look := "enabled:hover:bg-accent"
	if c.Pressed != nil && *c.Pressed {
		look = "bg-primary text-primary-foreground"
	}
	tip := Text(c.Name)
	if keys != "" {
		tip = Fragment(Text(c.Name), Span(Class("ps-2 opacity-70"), Text(keys)))
	}
	return kit.Tooltip{Delay: 500 * time.Millisecond, Content: tip, Trigger: kit.TriggerFunc(func(p tela.Prop) tela.Node {
		return Button(p, AriaLabel(c.Name), Disabled(c.Disabled), OnClick(c.OnClick),
			If(c.Pressed != nil, AriaPressed(c.Pressed != nil && *c.Pressed)),
			If(keys != "", AriaKeyShortcuts(aria)),
			Class("flex h-full w-11 min-w-9 shrink items-center justify-center disabled:opacity-60", focus, look, c.Class),
			Icon(c.Icon, Class("size-5 shrink-0")))
	})}
}

// ---- The tools.

type toolbar struct{ Stage *stage }

func (t toolbar) Build() tela.Node {
	s := t.Stage
	now := s.tool.Get()
	shape, setShape := tela.UseState(RectTool) // the one that the button takes
	if shaping := now == RectTool || now == EllipseTool; shaping && now != shape {
		setShape.Set(now)
		shape = now
	}
	const line = "border-e border-foreground/20 "
	button := func(tool Tool, class string) tela.Node {
		info := tools[slices.IndexFunc(tools, func(i toolInfo) bool { return i.Tool == tool })]
		return cell{Name: info.Name, Key: strings.ToUpper(string(info.Key)), Icon: info.Icon,
			Pressed: new(now == tool), Class: line + class, OnClick: func() { s.use(tool) }}
	}
	return Div(Class("pointer-events-none absolute inset-x-0 bottom-5 flex justify-center ps-5"),
		Div(Role("toolbar"), AriaLabel("Tools"), keepFocus(), Class(float, "pointer-events-auto relative flex h-12 min-w-0 items-center"),
			button(Select, ""), button(Hand, ""), button(Pen, ""), button(NoteTool, ""),
			Div(Class("relative flex h-full w-11 min-w-9 shrink"),
				button(shape, "w-full"),
				If(now == shape, shapes{s}),
			),
			button(ArrowTool, ""), button(TextTool, "max-sm:hidden"), button(Eraser, "max-sm:hidden"),
			toneButton{Stage: s, Class: "h-full w-11 min-w-9 shrink"},
			history{Stage: s, Class: "max-sm:hidden"},
			moreTools{s},
		),
	)
}

// shapes is over the tool of the shapes while it is in use.
type shapes struct{ Stage *stage }

func (h shapes) Build() tela.Node {
	s := h.Stage
	now, filled := s.tool.Get(), s.filled.Get()
	return Div(Role("group"), AriaLabel("Shape"), Class(float, "absolute bottom-14 left-1/2 flex h-11 -translate-x-1/2 items-center"),
		cell{Name: "Rectangle", Key: "R", Icon: icons.Square, Pressed: new(now == RectTool), OnClick: func() { s.use(RectTool) }},
		cell{Name: "Ellipse", Key: "O", Icon: icons.Circle, Pressed: new(now == EllipseTool), OnClick: func() { s.use(EllipseTool) }},
		Button(AriaPressed(filled), OnClick(func() { s.filled.Set(!filled) }),
			Class("flex h-full items-center gap-2 border-s border-foreground/20 px-3 text-xs font-medium hover:bg-accent", focus),
			Span(Class("size-4 border-2 border-current"), If(filled, Class("bg-current"))), Text("Filled")),
	)
}

// history is undo and redo.
type history struct {
	Stage *stage
	Class string
}

func (h history) Build() tela.Node {
	s, state := h.Stage, h.Stage.views.State.Get()
	return Fragment(
		cell{Name: "Undo", Key: "Mod+Z", Icon: icons.Undo2, Disabled: !state.CanUndo, Class: h.Class, OnClick: s.undo},
		cell{Name: "Redo", Key: "Mod+Shift+Z", Icon: icons.Redo2, Disabled: !state.CanRedo, Class: h.Class, OnClick: s.redo},
	)
}

// moreTools has, on a phone, what has no room in the bar.
type moreTools struct{ Stage *stage }

func (m moreTools) Build() tela.Node {
	s, state := m.Stage, m.Stage.views.State.Get()
	icon, name := icons.Ellipsis, "More tools"
	now, look := s.tool.Get(), ""
	for _, t := range tools {
		if t.Tool == now && (now == TextTool || now == Eraser) {
			icon, name, look = t.Icon, "More tools: "+t.Name, "bg-primary text-primary-foreground"
		}
	}
	return kit.DropdownMenu[Tool]{OnOpenChange: s.menu, Placement: "top", Align: "end", Offset: 10, Class: "w-52",
		Trigger: kit.TriggerFunc(func(p tela.Prop) tela.Node {
			return Button(p, AriaLabel(name), Icon(icon, Class("size-5 shrink-0")),
				Class("flex h-full w-11 min-w-9 shrink items-center justify-center border-s border-foreground/20 sm:hidden", focus, look))
		}),
		OnSelect: func(t Tool) {
			if t >= 0 {
				s.use(t)
			}
			s.chosen()
		},
		Items: []kit.MenuItem[Tool]{
			{Key: TextTool, Label: "Text", Icon: icons.Type},
			{Key: Eraser, Label: "Eraser", Icon: icons.Eraser},
			{Kind: kit.MenuSeparator},
			{Key: -1, Label: "Undo", Icon: icons.Undo2, Disabled: !state.CanUndo, OnSelect: s.undo},
			{Key: -2, Label: "Redo", Icon: icons.Redo2, Disabled: !state.CanRedo, OnSelect: s.redo},
		},
	}
}

// ---- The tone.

type toneButton struct {
	Stage *stage
	Class string
}

func (t toneButton) Build() tela.Node {
	s := t.Stage
	open, setOpen := tela.UseState(false)
	now := s.tone.Get()
	s.picked.Get() // build again when the selection changes
	if on := s.selected(); len(on) > 0 {
		now = on[len(on)-1].Tone // of the item on top, when they differ
	}
	return kit.Popover{Open: &open, OnOpenChange: setOpen.Set, Placement: "top", Offset: 10, AriaLabel: "Tone", Class: "w-auto border-2 p-2",
		Trigger: kit.TriggerFunc(func(p tela.Prop) tela.Node {
			return Button(p, AriaLabel("Tone: "+toneNames[now]), Class("flex items-center justify-center hover:bg-accent", focus, t.Class),
				Span(Class("size-5 border border-foreground/40", noteClass[now])))
		}),
		Children: Div(Class("grid grid-cols-4 gap-1"), Range(int(tones), func(i int) tela.Node {
			return Button(Key(i), AriaLabel(toneNames[i]), AriaPressed(Tone(i) == now), AutoFocus(Tone(i) == now),
				Class("flex size-10 items-center justify-center hover:bg-accent aria-pressed:bg-accent", focus),
				OnClick(func() {
					s.setTone(Tone(i))
					setOpen.Set(false)
					s.chosen()
				}),
				Span(Class("size-7 border-3 border-current", noteClass[i], lineClass[i])))
		})),
	}
}

// selectionBar is near what is selected. It follows it, and the view, by its
// translation alone.
type selectionBar struct{ Stage *stage }

func (b selectionBar) Build() tela.Node {
	s := b.Stage
	bounds := tela.UseSize(s.pad)
	if len(s.picked.Get()) == 0 {
		return nil
	}
	const width, height = 5*40 + 4, 44
	return Div(Role("toolbar"), AriaLabel("Selection"), keepFocus(), Class(float, "absolute top-0 left-0 flex h-11 items-center"),
		tela.TranslateFn(func() (x, y float32) {
			frame, ok := around(only(s.views.Items.Get(), s.picked.Get()))
			if !ok || s.marquee.Get() != (Box{}) {
				return -10_000, 0 // not while the selection is being made
			}
			on, window := s.view.Get().box(frame).grow(framePad), bounds.Get()
			left := min(max(on.X+on.W/2-width/2, rulerWidth+8), float64(window.Width)-width-8)
			top := on.Y - height - 10
			if top < barTop {
				top = on.Y + on.H + 10 // under it
			}
			return float32(left), float32(min(max(top, barTop), float64(window.Height)-barBottom-height))
		}),
		toneButton{Stage: s, Class: "size-10"},
		cell{Name: "Duplicate", Key: "Mod+D", Icon: icons.Copy, Class: "w-10", OnClick: s.duplicate},
		cell{Name: "Bring to front", Key: "]", Icon: icons.BringToFront, Class: "w-10", OnClick: s.toFront},
		cell{Name: "Send to back", Key: "[", Icon: icons.SendToBack, Class: "w-10", OnClick: s.toBack},
		cell{Name: "Delete", Key: "Delete", Icon: icons.Trash2, Class: "w-10", OnClick: s.remove},
	)
}

// ---- The zoom.

type zoomBar struct{ Stage *stage }

func (z zoomBar) Build() tela.Node {
	s := z.Stage
	percent := func() string {
		zoom := s.view.Get().Zoom
		if zoom == 0 {
			zoom = 1 // the board is not here yet
		}
		return strconv.Itoa(int(zoom*100+.5)) + "%"
	}
	return Div(Role("group"), AriaLabel("Zoom"), keepFocus(), Class(bar, "right-4 bottom-20 max-sm:hidden lg:bottom-5"),
		cell{Name: "Zoom out", Key: "-", Icon: icons.Minus, OnClick: func() { s.step(false) }},
		kit.DropdownMenu[string]{OnOpenChange: s.menu, Placement: "top", Offset: 10, Class: "w-52",
			Trigger: kit.TriggerFunc(func(p tela.Prop) tela.Node {
				return Button(p, AriaLabelFn(func() string { return "Zoom: " + percent() }),
					Class("flex h-full w-14 items-center justify-center text-xs font-medium hover:bg-accent", focus), TextFn(percent))
			}),
			Items: zoomItems(s),
		},
		cell{Name: "Zoom in", Key: "+", Icon: icons.Plus, OnClick: func() { s.step(true) }},
	)
}

func zoomItems(s *stage) []kit.MenuItem[string] {
	return []kit.MenuItem[string]{
		{Key: "fit", Label: "Show all", Shortcut: "F", OnSelect: func() { s.fitAll(); s.chosen() }},
		{Key: "100", Label: "100%", Shortcut: "0", OnSelect: func() { s.zoomTo(1); s.chosen() }},
	}
}

// ---- The board's name, and the way to others.

type title struct {
	Stage *stage
	ID    string
}

func (t title) Build() tela.Node {
	s, name := t.Stage, t.Stage.views.State.Get().Title
	editing, setEditing := tela.UseState(false)
	typed, setTyped := tela.UseState("")
	// The editor loses the focus after Enter and Escape too: it is over then.
	over := tela.UseRef(false)
	was := tela.UseRef("") // the name when the editor opened: someone may change it meanwhile
	save := func() {
		if over.Current {
			return
		}
		over.Current = true
		setEditing.Set(false)
		if n := strings.TrimSpace(typed); n != "" && n != was.Current {
			s.do("", Op{Do: Rename, Item: Item{Text: n}})
		}
	}
	return Div(Class(bar, "top-8 left-8 max-w-[calc(100%-11rem)]"),
		boardMenu(t),
		If(name != "", IfElse(editing,
			Input(AriaLabel("Name of the board"), AutoFocus(true), MaxLength(maxName), Bind(typed, setTyped),
				Class("me-2 h-8 w-52 min-w-0 bg-transparent px-1 text-sm font-semibold", focus),
				OnBlur(save),
				OnKeyDown(func(e tela.KeyboardEvent) {
					e.StopPropagation()
					switch e.Key {
					case tela.KeyEnter:
						save()
						s.pad.Focus()
					case tela.KeyEscape:
						over.Current = true
						setEditing.Set(false)
						s.pad.Focus()
					}
				})),
			H1(Class("flex h-full min-w-0"), Button(AriaLabel(name+", change the name"),
				Class("flex h-full min-w-0 items-center pe-4 text-sm font-semibold", focus), Span(Class("truncate"), Text(name)),
				OnClick(func() {
					over.Current, was.Current = false, name
					setTyped.Set(name)
					setEditing.Set(true)
				}))),
		)),
	)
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
	items := []kit.MenuItem[string]{
		{Key: "new", Label: "New board", OnSelect: func() {
			add.Mutate(NewBoard{}, func(id string, err error) {
				if err != nil {
					s.note.Set(err.Error())
					return
				}
				nav.To("/b/" + id)
			})
		}},
		{Key: "start", Label: "All your boards", OnSelect: func() { nav.To("/") }},
		{Kind: kit.MenuSeparator},
		{Key: "list", Label: "List of items", Shortcut: "L", OnSelect: func() { s.listing.Set(true) }},
	}
	items = append(items, zoomItems(s)...)
	if link != "" {
		items = append(items, kit.MenuItem[string]{Key: "link", Label: "Copy the link", OnSelect: func() { s.share(link) }})
	}
	var others []kit.MenuItem[string]
	for _, l := range lately {
		if l.ID != b.ID && len(others) < 5 {
			others = append(others, kit.MenuItem[string]{Key: l.ID, Label: l.Title, OnSelect: func() { nav.To("/b/" + l.ID) }})
		}
	}
	if len(others) > 0 {
		items = append(items, kit.MenuItem[string]{Kind: kit.MenuSeparator}, kit.MenuItem[string]{Kind: kit.MenuLabel, Label: "Opened lately"})
		items = append(items, others...)
	}
	return kit.DropdownMenu[string]{OnOpenChange: s.menu, Align: "start", Offset: 10, Class: "w-60", Items: items,
		Trigger: kit.TriggerFunc(func(p tela.Prop) tela.Node {
			return Button(p, AriaLabel("Boards"), keepFocus(), Class("flex h-full w-11 shrink-0 items-center justify-center", focus),
				Icon(icons.Menu, Class("size-5")))
		}),
	}
}

func (s *stage) share(link string) {
	if err := desktop.WriteClipboardText(link); err != nil {
		s.note.Set("The link could not be copied: " + link)
		return
	}
	s.note.Set("Link copied. Whoever has it can draw here.")
}

// ---- Who is here.

type people struct {
	Stage  *stage
	ID     string
	Rename func()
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
					label, does := who.Name, "Go to where they are"
					if i == 0 {
						label, does = who.Name+" (you)", "Change your name"
					}
					return Button(Key(who.ID), AriaLabel(label+". "+does), Class("flex items-center gap-3 px-3 py-2 text-start hover:bg-accent", focus),
						OnClick(func() {
							setOpen.Set(false)
							if i == 0 {
								p.Rename()
								return
							}
							// Where they are now, which is not in what was built.
							for _, now := range s.c.Others() {
								if now.ID == who.ID {
									s.goTo(now)
								}
							}
						}),
						face(who),
						Span(Class("flex min-w-0 flex-col"),
							Span(Class("truncate text-sm font-medium"), Text(label)),
							Span(Class("text-xs text-muted-foreground"), Text(does))),
					)
				}),
			),
		},
		If(link != "", Button(keepFocus(), OnClick(func() { s.share(link) }), Text("Share"),
			Class("flex h-8 items-center bg-primary px-4 text-xs font-semibold text-primary-foreground hover:bg-primary/85 max-sm:hidden",
				"outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-card"))),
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

// ---- What there is to say.

// notices is a small card with how things are when they are not as usual, and
// with what was not done.
type notices struct{ Stage *stage }

func (n notices) Build() tela.Node {
	s := n.Stage
	state, note := s.views.State.Get(), s.note.Get()
	slow, setSlow := tela.UseState(false) // a board that opens at once says nothing
	var wait time.Duration
	if state.Phase == Connecting {
		wait = 600 * time.Millisecond
	}
	tela.UseTimeout(wait, func() { setSlow.Set(true) })
	// For who closes the tab; the text is for who goes to another page of the app.
	tela.UseUnsavedChanges(state.Phase == Offline && state.Saving)
	tela.UseEffectDo(func() {
		if state.Refusals > 0 {
			s.note.Set("A change could not be saved. " + state.Refused)
		}
	}, state.Refusals)
	var hide time.Duration
	if note != "" {
		hide = 5 * time.Second
	}
	tela.UseTimeout(hide, func() { s.note.Set("") }, note)

	text := note
	switch {
	case state.Phase == Failed:
		return Div(Role("alert"), Class("absolute inset-0 flex items-center justify-center p-6"),
			Div(Class(float, "flex max-w-sm flex-col items-start gap-3 p-5"),
				P(Class("text-sm font-semibold"), Text("The board did not open")),
				P(Class("text-sm"), Text(state.Err)),
				router.Link{To: "/", Class: linkClass, Children: Text("Go to the start")}))
	case note != "":
	case state.Phase == Offline:
		text = "No connection. Stay on this board: what you do is sent when it is back."
	case state.Phase == Connecting && slow:
		text = "Opening the board…"
	}
	return Div(Role("status"), Class("pointer-events-none absolute inset-x-0 top-24 flex justify-center px-8"),
		If(text != "", Div(Class(float, "pointer-events-auto flex max-w-md items-center gap-3 py-2 ps-4 pe-2 text-sm"),
			Span(Class("py-1 pe-2"), Text(text)),
			If(note != "", Button(AriaLabel("Close"), keepFocus(), OnClick(func() { s.note.Set("") }),
				Class("flex size-7 shrink-0 items-center justify-center hover:bg-accent", focus), Icon(icons.X, Class("size-4")))))),
	)
}
