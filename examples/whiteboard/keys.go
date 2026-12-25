package main

import (
	"slices"
	"strings"

	"github.com/kuronosu/tela"
)

// key does what a key does anywhere on the screen, but in a field, and reports
// whether it was one of the board's.
func (s *stage) key(e tela.KeyboardEvent) bool {
	if len(e.Key) == 1 {
		e.Key = tela.KeyName(strings.ToLower(string(e.Key))) // Caps Lock gives capitals
	}
	if e.CmdOrCtrl() {
		switch {
		case e.Key == "z" && !e.Shift:
			s.undo()
		case e.Key == "z":
			s.redo()
		case e.Shift:
			return false
		case e.Key == "y":
			s.redo()
		case e.Key == "a":
			s.tool.Set(Select)
			s.pick(ids(s.c.Items())...)
		case e.Key == "d":
			s.duplicate()
		default:
			return false
		}
		return true
	}
	if e.Alt || e.Meta || s.inMenu {
		return false
	}
	switch e.Key {
	case tela.KeyDelete, tela.KeyBackspace:
		s.remove()
	case "]":
		s.toFront()
	case "[":
		s.toBack()
	case "+", "=":
		s.step(true)
	case "-":
		s.step(false)
	case "0":
		s.zoomTo(1)
	case "f":
		s.fitAll()
	case "l":
		s.toggleList()
	case tela.KeyEscape:
		if s.away() {
			return false // it closes a menu
		}
		if s.act != nil {
			s.cancel()
		} else if len(s.picked.Latest()) > 0 {
			s.pick()
		} else {
			s.tool.Set(Select)
		}
	default:
		i := slices.IndexFunc(tools[:], func(t toolInfo) bool { return t.Key == e.Key })
		if i < 0 {
			return !s.away() && s.padKey(e)
		}
		s.use(Tool(i))
	}
	return true
}

// keyUp is for the one key that is held: with Space, a drag moves the board.
func (s *stage) keyUp(e tela.KeyboardEvent) {
	if e.Key == " " {
		s.space = false
	}
}

// padKey is for the keys that mean something else on a button: they act when
// none has the focus.
func (s *stage) padKey(e tela.KeyboardEvent) bool {
	step := 1.
	if e.Shift {
		step = 10
	}
	arrow := func(dx, dy float64) {
		if len(s.picked.Latest()) > 0 {
			s.nudge(dx*step, dy*step)
		} else {
			s.glide(s.view.Latest().pan(pt{-dx * 40, -dy * 40}))
		}
	}
	switch e.Key {
	case tela.KeyArrowLeft:
		arrow(-1, 0)
	case tela.KeyArrowRight:
		arrow(1, 0)
	case tela.KeyArrowUp:
		arrow(0, -1)
	case tela.KeyArrowDown:
		arrow(0, 1)
	case " ":
		s.space = true
	case tela.KeyEnter:
		s.enter()
	default:
		return false
	}
	return true
}

// enter writes in the item that is selected, or does what a click in the middle
// of the screen would.
func (s *stage) enter() {
	if items := s.selected(); len(items) == 1 {
		s.edit(items[0].ID)
		return
	}
	if s.space {
		return // a click pans now
	}
	switch s.tool.Latest() {
	case NoteTool, TextTool, RectTool, EllipseTool:
		w, h := s.size()
		p := pt{w / 2, h / 2}
		s.start(p, tela.PointerEvent{Button: tela.MouseButtonLeft}).end(p)
	}
}
