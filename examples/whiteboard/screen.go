package main

import (
	"fmt"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/web"
)

// boardScreen is a board: the canvases, one over the other, and the cards that
// float over them. It joins when it is mounted.
type boardScreen struct {
	Stage    *stage
	ID, Name string
	// Before is what the board had under the name that the person had before,
	// to show until it comes again.
	Before []*Item
	// Ask is what asks for a name, over the board, or nil.
	Ask    tela.Node
	Rename func() // asks for another one
}

func (b boardScreen) Build() tela.Node {
	s := b.Stage
	s.c, s.views = useClient(b.ID, b.Name)
	tela.UseLayoutEffect(func() func() {
		if b.Before != nil {
			s.views.Items.Set(b.Before)
		}
		return nil
	}, tela.Once)
	// In a browser, two fingers and Ctrl with the wheel are the board's
	// everywhere, and not the page's.
	return Div(Role("main"), Class("relative h-screen w-full touch-none overflow-hidden"), OnWheel(s.zoomWheel),
		OnKeyDown(func(e tela.KeyboardEvent) {
			if !e.DefaultPrevented() && s.key(e) {
				e.PreventDefault()
			}
		}),
		OnKeyUp(func(e tela.KeyboardEvent) {
			if e.Key == " " {
				s.space = false
			}
		}),
		OnFocus(func() { s.away = !s.pad.Focused() }),
		OnBlur(func() { s.away = false }),
		arrival{s, b.ID},
		Div(Class("absolute inset-0"), Inert(b.Ask != nil), OnWheel(s.wheel),
			canvases{s},
			pad{s},
			editor{s},
		),
		// Everyone may look before giving a name, and then draw.
		IfElse(b.Ask != nil, b.Ask, Fragment(
			title{Stage: s, ID: b.ID},
			people{Stage: s, ID: b.ID, Rename: b.Rename},
			toolbar{s},
			zoomBar{s},
			selectionBar{s},
			itemList{s},
		)),
		notices{s},
	)
}

// canvases is the board as it is drawn. The functions read Values, so this
// builds once.
type canvases struct{ Stage *stage }

func (c canvases) Build() tela.Node {
	s, p := c.Stage, c.Stage.paint
	glide := !tela.UseReducedMotion()
	layer := func(draw func(c *tela.Canvas)) tela.Node {
		return Canvas(draw, Class("pointer-events-none absolute inset-0 size-full"), AriaHidden(true))
	}
	return Fragment(
		layer(func(c *tela.Canvas) { drawPaper(c, s.view.Get()) }),
		Div(Class("pointer-events-none absolute -inset-64 origin-[256px_256px] will-change-transform"),
			tela.TranslateFn(func() (x, y float32) {
				dx, dy, _ := s.drawn.Get().apart(s.view.Get())
				return float32(dx), float32(dy)
			}),
			tela.ScaleFn(func() (x, y float32) {
				_, _, scale := s.drawn.Get().apart(s.view.Get())
				return float32(scale), float32(scale)
			}), layer(func(c *tela.Canvas) {
				p.drawItems(c, s.views.Items.Get(), s.drawn.Get(), s.editing.Get(), s.erased.Get())
			})),
		layer(func(c *tela.Canvas) {
			handles := s.editing.Get() == "" && s.tool.Get() == Select
			drawMarks(c, s.views.Items.Get(), s.view.Get(), s.picked.Get(), s.marquee.Get(), handles)
		}),
		layer(func(c *tela.Canvas) { p.drawCursors(c, s.views.Cursors.Get(), s.view.Get(), glide) }),
		layer(func(c *tela.Canvas) { drawRulers(c, s.view.Get()) }),
	)
}

// pad has the pointer, the focus and the name of the board. It is over the
// canvases and shows nothing but the look of the pointer.
type pad struct{ Stage *stage }

func (p pad) Build() tela.Node {
	s := p.Stage
	class := s.cursor.Get()
	if class == "" {
		class = map[Tool]string{Select: "cursor-default", Hand: "cursor-grab", TextTool: "cursor-text"}[s.tool.Get()]
	}
	if class == "" {
		class = "cursor-crosshair"
	}
	return Fragment(
		Div(Ref(s.pad), TabIndex(0), Role("application"), Class("peer absolute inset-0 outline-none", class),
			AriaLabelFn(func() string {
				return fmt.Sprintf("Board %s, %s", s.views.State.Get().Title, plural(len(s.views.Items.Get()), "item"))
			}),
			AriaDescription("Press L for a list of the items, which reads, selects and edits them. The arrow keys move the selection, or the board."),
			OnPointerDown(s.down), OnPointerMove(s.move), OnPointerUp(s.up), OnPointerCancel(s.interrupted),
			OnPointerLeave(func() {
				if s.act == nil {
					s.leave()
				}
			}),
			OnDoubleClick(func(e tela.MouseEvent) {
				if items := s.selected(); len(items) == 1 && s.tool.Latest() == Select && !s.dragged {
					s.edit(items[0].ID)
				}
			}),
		),
		// The focus shows in the corner of the rulers: a ring around all of it
		// would be on the screen most of the time.
		Div(Class("pointer-events-none absolute top-0 left-0 hidden size-5 bg-ring peer-focus-visible:block")),
		// What is selected, for who does not see it.
		Div(Role("status"), Class("sr-only"), TextFn(func() string {
			picked := s.picked.Get()
			for id := range picked {
				if it := s.c.Item(id); it != nil && len(picked) == 1 {
					return "Selected: " + it.describe()
				}
			}
			if len(picked) == 0 {
				return ""
			}
			return fmt.Sprintf("%d items selected", len(picked))
		})),
	)
}

type editor struct{ Stage *stage }

func (e editor) Build() tela.Node {
	if e.Stage.editing.Get() == "" {
		return nil
	}
	return textEditor(e)
}

// arrival shows the board when it comes, and names the window after it.
type arrival struct {
	Stage *stage
	ID    string
}

func (a arrival) Build() tela.Node {
	s := a.Stage
	state := s.views.State.Get()
	_, remember := useLately()
	tela.UseEffectDo(func() {
		if state.Phase == Online {
			s.open()
			remember(opened{a.ID, state.Title})
		}
	}, state.Phase, state.Title)
	if state.Title == "" {
		return nil
	}
	// The address is the key to the board: no search engine gets it.
	return web.Head{Title: state.Title + " · Whiteboard", NoIndex: true}
}
