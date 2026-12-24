package main

import (
	"strconv"
	"strings"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"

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
		info := tools[tool]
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
		Button(AriaPressed(filled), OnClick(s.toggleFilled),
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
	icon, name, look := icons.Ellipsis, "More tools", ""
	if now := s.tool.Get(); now == TextTool || now == Eraser {
		icon, name, look = tools[now].Icon, "More tools: "+tools[now].Name, "bg-primary text-primary-foreground"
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
		Items: []kit.MenuItem[Tool]{ // a negative key is of no tool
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
