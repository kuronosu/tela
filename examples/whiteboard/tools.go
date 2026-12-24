package main

import (
	"math"
	"slices"
	"strings"

	"github.com/kuronosu/tela"

	"github.com/kuronosu/tela/examples/whiteboard/icons"
)

// The tools: what the pointer, the fingers and the keys do on the board.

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
	Tool Tool
	Name string
	Key  tela.KeyName
	Icon tela.Icon
}

var tools = []toolInfo{
	{Select, "Select", "v", icons.MousePointer2},
	{Hand, "Move the board", "h", icons.Hand},
	{Pen, "Pen", "p", icons.Pencil},
	{NoteTool, "Note", "n", icons.StickyNote},
	{RectTool, "Rectangle", "r", icons.Square},
	{EllipseTool, "Ellipse", "o", icons.Circle},
	{ArrowTool, "Arrow", "a", icons.MoveUpRight},
	{TextTool, "Text", "t", icons.Type},
	{Eraser, "Eraser", "e", icons.Eraser},
}

// action is what a press does until it is released: it follows the pointer, in
// pixels, and ends, or is cancelled, which leaves the board as it was. A nil
// function is nothing to do.
type action struct {
	move   func(p pt)
	end    func(p pt)
	cancel func()
}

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

// ---- What is under a place.

// hit returns the item in front at p, but for those in without. What is within
// reach of a line is on it.
func hit(items []*Item, p pt, reach float64, without map[string]bool) *Item {
	for _, it := range slices.Backward(items) {
		if !without[it.ID] && it.at(p, reach) {
			return it
		}
	}
	return nil
}

func (it *Item) at(p pt, reach float64) bool {
	reach += it.Line / 2
	if !it.Box().grow(reach).contains(p) {
		return false
	}
	p = pt{p.X - it.X, p.Y - it.Y}
	switch it.Kind {
	case KindPen:
		return near(it.Points, p, reach)
	case KindArrow:
		var line Points // the curve as straight pieces
		for i := range 17 {
			t := float64(i) / 16
			a, b, c := (1-t)*(1-t), 2*t*(1-t), t*t
			for axis := range 2 {
				line = append(line, int32(a*float64(it.Points[axis])+b*float64(it.Points[2+axis])+c*float64(it.Points[4+axis])))
			}
		}
		return near(line, p, reach)
	case KindRect, KindEllipse:
		if it.Fill || it.Text != "" {
			return true
		}
		if it.Kind == KindRect { // an empty frame is only its line
			return !(Box{W: it.W, H: it.H}).grow(-reach).contains(p)
		}
		rx, ry := max(it.W/2, 1), max(it.H/2, 1)
		d := math.Hypot((p.X-rx)/rx, (p.Y-ry)/ry)
		return math.Abs(d-1)*min(rx, ry) <= reach
	}
	return true
}

// near reports whether a line of points passes by p.
func near(line Points, p pt, reach float64) bool {
	x, y := line.At(0)
	a := pt{x, y}
	if a.distance(p) <= reach {
		return true
	}
	for i := 1; i < line.Len(); i++ {
		x, y := line.At(i)
		b := pt{x, y}
		d := b.sub(a)
		t := 0.
		if l := d.X*d.X + d.Y*d.Y; l > 0 {
			t = min(max(((p.X-a.X)*d.X+(p.Y-a.Y)*d.Y)/l, 0), 1)
		}
		if (pt{a.X + d.X*t, a.Y + d.Y*t}).distance(p) <= reach {
			return true
		}
		a = b
	}
	return false
}

// ---- The keys.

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
		s.listing.Update(func(on bool) bool { return !on })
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
		i := slices.IndexFunc(tools, func(t toolInfo) bool { return t.Key == e.Key })
		if i < 0 {
			return !s.away() && s.padKey(e)
		}
		s.use(tools[i].Tool)
	}
	return true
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
