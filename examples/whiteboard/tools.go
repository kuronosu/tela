package main

import (
	"math"
	"slices"

	"github.com/kuronosu/tela"

	"github.com/kuronosu/tela/examples/whiteboard/icons"
)

// The tools, and what a press with each does until it is released.

// Tool is what a press on the board does.
type Tool int

// The tools.
const (
	Select Tool = iota
	Hand
	Pen
	NoteTool
	RectTool
	EllipseTool
	ArrowTool
	TextTool
	Eraser
)

// toolInfo is how a tool is shown, and the letter that takes it.
type toolInfo struct {
	Name string
	Key  tela.KeyName
	Icon tela.Icon
}

var tools = [...]toolInfo{
	Select:      {"Select", "v", icons.MousePointer2},
	Hand:        {"Move the board", "h", icons.Hand},
	Pen:         {"Pen", "p", icons.Pencil},
	NoteTool:    {"Note", "n", icons.StickyNote},
	RectTool:    {"Rectangle", "r", icons.Square},
	EllipseTool: {"Ellipse", "o", icons.Circle},
	ArrowTool:   {"Arrow", "a", icons.MoveUpRight},
	TextTool:    {"Text", "t", icons.Type},
	Eraser:      {"Eraser", "e", icons.Eraser},
}

// action is what a press does until it is released: it follows the pointer, in
// pixels, and ends, or is cancelled, which leaves the board as it was. A nil
// function is nothing to do.
type action struct {
	move   func(p pt)
	end    func(p pt)
	cancel func()
}

// start returns what a press at p does.
func (s *stage) start(p pt, e tela.PointerEvent) *action {
	tool := s.tool.Latest()
	if tool == Hand || s.space || e.Button == tela.MouseButtonMiddle || e.Button == tela.MouseButtonRight {
		return s.panning(p)
	}
	slop, reach := float64(mouseSlop), float64(mouseReach)
	if e.Kind != tela.PointerMouse {
		slop, reach = touchSlop, touchReach
	}
	switch tool {
	case Pen:
		return s.penning(p)
	case Eraser:
		return s.erasing(p, reach)
	case NoteTool:
		return &action{end: func(p pt) {
			at := s.view.Latest().board(p)
			s.put(Item{Kind: KindNote, X: at.X - noteW/2, Y: at.Y - noteH/2, W: noteW, H: noteH})
		}}
	case TextTool:
		return &action{end: func(p pt) {
			at := s.view.Latest().board(p)
			s.put(Item{Kind: KindText, X: at.X, Y: at.Y - textSize*.65, W: textSize, H: textSize * 1.3, Font: textSize})
		}}
	case RectTool, EllipseTool, ArrowTool:
		return s.shaping(tool, p, slop)
	}
	return s.selecting(p, e.Shift, e.Kind == tela.PointerTouch, slop, reach)
}

// The size of what a press alone makes, in units.
const (
	noteW, noteH   = 164, 148
	shapeW, shapeH = 140, 84
	textSize       = 20
	minSide        = 12 // of what is stretched
)

func (s *stage) panning(from pt) *action {
	return &action{move: func(p pt) {
		by := p.sub(from).whole()
		from = pt{from.X + by.X, from.Y + by.Y}
		s.glide(s.view.Latest().pan(by)) // the wheel may have moved it too
	}}
}

func (s *stage) penning(p pt) *action {
	at := s.view.Latest().board(p)
	s.c.Begin(Item{Kind: KindPen, X: at.X, Y: at.Y, Line: 3, Tone: s.tone.Latest()})
	return &action{
		move: func(p pt) {
			at := s.view.Latest().board(p)
			s.c.Extend(at.X, at.Y)
		},
		end: func(pt) {
			_, err := s.c.Finish()
			s.done("", err)
		},
		cancel: s.c.Cancel,
	}
}

func (s *stage) shaping(tool Tool, from pt, slop float64) *action {
	a := s.view.Latest().board(from)
	begun := false
	// shape is the item that goes from a to b.
	shape := func(b pt) Item {
		it := Item{Line: 2, Tone: s.tone.Latest()}
		if tool == ArrowTool {
			it.Kind, it.X, it.Y = KindArrow, a.X, a.Y
			it.Points = bow(b.sub(a))
			return it
		}
		box := corners(a, b)
		it.Kind, it.Fill = KindRect, s.filled.Latest()
		if tool == EllipseTool {
			it.Kind = KindEllipse
		}
		it.X, it.Y, it.W, it.H = box.X, box.Y, box.W, box.H
		return it
	}
	return &action{
		move: func(p pt) {
			b := s.view.Latest().board(p)
			switch {
			case begun:
				s.c.Redraw(shape(b))
			case p.distance(from) > slop:
				begun = true
				s.c.Begin(shape(b))
			}
		},
		end: func(pt) {
			if !begun {
				if tool != ArrowTool {
					it := shape(pt{a.X + shapeW, a.Y + shapeH})
					it.X, it.Y = a.X-shapeW/2, a.Y-shapeH/2
					s.put(it)
				}
				return
			}
			id, err := s.c.Finish()
			s.done("", err)
			s.tool.Set(Select)
			s.pick(id)
		},
		cancel: s.c.Cancel,
	}
}

// bow returns the points of an arrow to d, a little bent, as a thread is.
func bow(d pt) Points {
	units := func(v float64) int32 { return int32(math.Round(min(max(v, -maxSide), maxSide) * 10)) }
	const bend = .12
	return Points{0, 0, units(d.X/2 + d.Y*bend), units(d.Y/2 - d.X*bend), units(d.X), units(d.Y)}
}

func (s *stage) erasing(from pt, reach float64) *action {
	gone := map[string]bool{}
	rub := func(p pt) {
		v := s.view.Latest()
		items := s.c.Items()
		n := max(1, math.Ceil(p.distance(from)/reach)) // it leaves nothing out when it is fast
		for i := 1.; i <= n; i++ {
			at := pt{from.X + (p.X-from.X)*i/n, from.Y + (p.Y-from.Y)*i/n}
			if it := hit(items, v.board(at), reach/v.Zoom, gone); it != nil {
				next := map[string]bool{it.ID: true} // the canvas has the one there was
				for id := range gone {
					next[id] = true
				}
				gone = next
				s.erased.Set(gone)
			}
		}
		from = p
	}
	rub(from)
	return &action{
		move: rub,
		end: func(pt) {
			var ops []Op
			for id := range gone {
				ops = append(ops, Op{Do: Remove, Item: Item{ID: id}})
			}
			s.erased.Set(nil)
			s.do("", ops...)
		},
		cancel: func() { s.erased.Set(nil) },
	}
}

func (s *stage) selecting(from pt, shift, touch bool, slop, reach float64) *action {
	v := s.view.Latest()
	at := v.board(from)
	picked := s.picked.Latest()
	frame, any := around(s.selected())
	if any && !shift {
		if i := handleAt(v, frame, from, reach); i >= 0 {
			return s.stretching(from, frame, i)
		}
	}
	it := hit(s.c.Items(), at, reach/v.Zoom, nil)
	switch {
	case shift && it != nil:
		next := map[string]bool{}
		for id := range picked {
			next[id] = true
		}
		if next[it.ID] {
			delete(next, it.ID)
		} else {
			next[it.ID] = true
		}
		s.pickAll(next)
		return nil
	case any && !shift && (it != nil && picked[it.ID] || v.box(frame).grow(framePad).contains(from)):
		// The whole selection moves; a click takes what is under it.
		return s.moving(from, slop, func() {
			if it == nil {
				s.pick()
			} else {
				s.pick(it.ID)
			}
		})
	case it != nil:
		s.pick(it.ID)
		return s.moving(from, slop, nil)
	case touch:
		pan, moved := s.panning(from), false
		return &action{
			move: func(p pt) {
				if moved = moved || p.distance(from) > slop; moved {
					pan.move(p)
				}
			},
			end: func(pt) {
				if !moved {
					s.pick()
				}
			},
		}
	}
	return s.framing(at, shift)
}

// framing selects what is inside a frame.
func (s *stage) framing(from pt, shift bool) *action {
	before := map[string]bool{}
	if shift {
		before = s.picked.Latest()
	} else {
		s.pick()
	}
	end := func() { s.marquee.Set(Box{}) }
	return &action{
		move: func(p pt) {
			box := corners(from, s.view.Latest().board(p))
			s.marquee.Set(box)
			picked := map[string]bool{}
			for _, it := range s.c.Items() {
				if before[it.ID] || box.holds(it.Box()) {
					picked[it.ID] = true
				}
			}
			s.pickAll(picked)
		},
		end:    func(pt) { end() },
		cancel: end,
	}
}

// moving drags the selection; click is for a press that does not move.
func (s *stage) moving(from pt, slop float64, click func()) *action {
	items := s.selected()
	frame, _ := around(items)
	list, dragging := ids(items), false
	a := s.view.Latest().board(from)
	move := func(p pt) {
		if dragging = dragging || p.distance(from) > slop; !dragging {
			return
		}
		by, to := s.view.Latest().board(p).sub(a), frame
		to.X, to.Y = frame.X+by.X, frame.Y+by.Y
		s.c.Drag(list, frame, to)
	}
	return &action{
		move: move,
		end: func(p pt) {
			if dragging {
				move(p) // the wheel may have moved the board under it
				s.done("", s.c.Drop())
			} else if click != nil {
				click()
			}
		},
		cancel: s.c.Cancel,
	}
}

// stretching drags the corner i of the selection; the opposite one stays.
func (s *stage) stretching(from pt, frame Box, i int) *action {
	items := s.selected()
	// Letters have one size, so what has a text alone keeps its proportions.
	keep := slices.ContainsFunc(items, func(it *Item) bool { return it.Kind == KindText })
	all := cornersOf(frame)
	grabbed, fixed := all[i], all[(i+2)%4]
	list := ids(items)
	a := s.view.Latest().board(from)
	return &action{
		move: func(p pt) {
			by := s.view.Latest().board(p).sub(a)
			side := func(size, d float64, back bool) float64 {
				if back {
					d = -d
				}
				if size == 0 {
					return 0 // a straight line has no width to stretch
				}
				return max(size+d, min(minSide, size))
			}
			to := Box{W: side(frame.W, by.X, grabbed.X < fixed.X), H: side(frame.H, by.Y, grabbed.Y < fixed.Y)}
			if keep {
				k := max(to.W/max(frame.W, 1), to.H/max(frame.H, 1))
				to.W, to.H = frame.W*k, frame.H*k
			}
			to.X, to.Y = fixed.X, fixed.Y
			if grabbed.X < fixed.X {
				to.X -= to.W
			}
			if grabbed.Y < fixed.Y {
				to.Y -= to.H
			}
			s.c.Drag(list, frame, to)
		},
		end:    func(pt) { s.done("", s.c.Drop()) },
		cancel: s.c.Cancel,
	}
}

// handleAt returns which corner of a selection is at p, -1 for none.
func handleAt(v View, frame Box, p pt, reach float64) int {
	all := cornersOf(v.box(frame).grow(framePad))
	return slices.IndexFunc(all[:], func(c pt) bool { return c.distance(p) <= reach+2 })
}

// hover gives the pointer the look of what it would do.
func (s *stage) hover(p pt) {
	class := ""
	if s.tool.Latest() == Select && !s.space {
		if frame, ok := around(s.selected()); ok {
			switch handleAt(s.view.Latest(), frame, p, mouseReach) {
			case 0, 2:
				class = "cursor-nwse-resize"
			case 1, 3:
				class = "cursor-nesw-resize"
			}
		}
	}
	s.cursor.Set(class)
}
