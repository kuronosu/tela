package main

import (
	"math"
	"slices"

	"github.com/kuronosu/tela"
)

// The mouse, the pen, the fingers and the wheel: who acts, and what moves and
// zooms the board at any time.

type finger struct {
	id int
	at pt
}

// How far a press moves before it is a drag and no click, in pixels, and how
// near it has to be to touch something.
const (
	mouseSlop, touchSlop   = 3, 8
	mouseReach, touchReach = 6, 14
)

func (s *stage) down(e tela.PointerEvent) {
	p := pt{float64(e.LocalX), float64(e.LocalY)}
	if e.Kind == tela.PointerTouch {
		s.fingers = append(s.fingers, finger{e.PointerID, p})
		if len(s.fingers) > 1 { // the first finger was not to draw
			s.cancel()
			s.pinched = true
			return
		}
	}
	if s.act != nil || s.view.Latest().Zoom == 0 {
		return
	}
	s.endEdit()
	s.mouse, s.hovering = p, true
	s.point(p)
	s.from, s.dragged = p, false
	s.act, s.by = s.start(p, e), e.PointerID
}

func (s *stage) move(e tela.PointerEvent) {
	p := pt{float64(e.LocalX), float64(e.LocalY)}
	if i := slices.IndexFunc(s.fingers, func(f finger) bool { return f.id == e.PointerID }); i >= 0 {
		before := slices.Clone(s.fingers)
		s.fingers[i].at = p
		if s.pinched {
			s.pinch(before, s.fingers)
			return
		}
	} else if e.Kind == tela.PointerTouch {
		return
	}
	s.mouse, s.hovering = p, true
	s.dragged = s.dragged || p.distance(s.from) > touchSlop
	if s.act == nil {
		s.hover(p)
	} else if e.PointerID == s.by && s.act.move != nil {
		s.act.move(p)
	}
	s.point(p)
}

func (s *stage) up(e tela.PointerEvent) {
	p := pt{float64(e.LocalX), float64(e.LocalY)}
	if e.PointerID == s.by && s.act != nil && e.Buttons == 0 {
		act := s.act
		s.act = nil
		if act.end != nil {
			act.end(p)
		}
	}
	s.lift(e)
}

// interrupted is when the system takes the pointer away.
func (s *stage) interrupted(e tela.PointerEvent) {
	if e.PointerID == s.by {
		s.cancel()
	}
	s.lift(e)
}

// pointerLeft is when the pointer goes out of the board. One that acts is
// still followed.
func (s *stage) pointerLeft() {
	if s.act == nil {
		s.leave()
	}
}

// doubleClick writes in the item that it is on.
func (s *stage) doubleClick() {
	if items := s.selected(); len(items) == 1 && s.tool.Latest() == Select && !s.dragged {
		s.edit(items[0].ID)
	}
}

// lift forgets a finger, which points at nothing any more.
func (s *stage) lift(e tela.PointerEvent) {
	if e.Kind != tela.PointerTouch {
		return
	}
	s.fingers = slices.DeleteFunc(s.fingers, func(f finger) bool { return f.id == e.PointerID })
	if len(s.fingers) == 0 {
		s.pinched = false
		s.leave()
	}
}

func (s *stage) leave() {
	s.hovering = false
	s.c.Leave()
}

func (s *stage) cancel() {
	if act := s.act; act != nil {
		s.act = nil
		if act.cancel != nil {
			act.cancel()
		}
	}
}

// pinch is after a finger moved while there are, or were, several: they hold the
// paper. The one that stays goes on moving it.
func (s *stage) pinch(before, after []finger) {
	v := s.view.Latest()
	if len(after) == 1 {
		s.glide(v.pan(after[0].at.sub(before[0].at)))
		return
	}
	from, to := middle(before[0].at, before[1].at), middle(after[0].at, after[1].at)
	v = v.pan(to.sub(from))
	if d := before[0].at.distance(before[1].at); d > 0 {
		v = v.zoom(v.Zoom*after[0].at.distance(after[1].at)/d, to)
	}
	s.glide(v)
}

// zoomWheel is the wheel with Ctrl, which a pinch of the touchpad comes as.
func (s *stage) zoomWheel(e tela.WheelEvent) {
	if e.CmdOrCtrl() || e.Ctrl {
		e.PreventDefault()
		s.zoomBy(wheelZoom(float64(e.DeltaY)), pt{float64(e.LocalX), float64(e.LocalY)})
	}
}

// wheel moves the board.
func (s *stage) wheel(e tela.WheelEvent) {
	if e.CmdOrCtrl() || e.Ctrl {
		return
	}
	e.PreventDefault()
	s.turned = s.turned.sub(pt{float64(e.DeltaX), float64(e.DeltaY)})
	by := s.turned.whole()
	s.turned = s.turned.sub(by)
	s.glide(s.view.Latest().pan(by))
}

// wheelZoom is how much a turn of the wheel zooms, or a pinch of the touchpad,
// which comes as many small ones and whose scale it is.
func wheelZoom(delta float64) float64 {
	return math.Exp(-min(max(delta, -25), 25) / 100)
}
