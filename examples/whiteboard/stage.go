package main

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/kuronosu/tela"
)

// stage is what the person at this screen sees of a board and does with it. It
// outlives the Client, which is of one name. All of it is for the UI thread.
//
// What changes while someone draws, pans or zooms is in Values that the canvases
// read, so no component builds for it.
type stage struct {
	c     *Client
	views Views

	view    *tela.Value[View] // no zoom until the board is here
	drawn   *tela.Value[View] // the one that the items are drawn with: see look
	tool    *tela.Value[Tool]
	tone    *tela.Value[Tone]
	filled  *tela.Value[bool]            // of new shapes
	picked  *tela.Value[map[string]bool] // the selection, by ID; a map in it never changes
	marquee *tela.Value[Box]             // the frame that is selecting
	erased  *tela.Value[map[string]bool] // under the eraser, until it is lifted
	editing *tela.Value[string]          // the ID of the item whose text is being written
	cursor  *tela.Value[string]          // the class of the pointer's look over a handle
	note    *tela.Value[string]          // what to tell the person
	listing *tela.Value[bool]            // the list of items is open

	pad    tela.ElementRef // the board as an element: it has the pointer and the focus
	away   bool            // something else has the focus, such as a button
	inMenu bool            // a menu is open
	paint  *painter

	// last says what the last change was, for the ones that go on with it: one
	// undo takes back a whole text, or a walk with the arrow keys.
	last  string
	wrote bool // something, since the editor opened

	// Of the pointer: see tools.go.
	act      *action
	by       int // the pointer that acts
	from     pt  // where it was pressed
	dragged  bool
	fingers  []finger
	pinched  bool
	space    bool // the space bar is held
	mouse    pt
	turned   pt // what is left of the wheel's turns, less than a pixel
	hovering bool
}

func useStage() *stage {
	view, drawn := tela.UseValue(View{}), tela.UseValue(View{})
	tool, tone, filled := tela.UseValue(Select), tela.UseValue(Plain), tela.UseValue(false)
	picked, marquee, erased := tela.UseValue(map[string]bool(nil)), tela.UseValue(Box{}), tela.UseValue(map[string]bool(nil))
	editing, cursor, note, listing := tela.UseValue(""), tela.UseValue(""), tela.UseValue(""), tela.UseValue(false)
	pad := tela.UseElementRef()
	return tela.UseOnce(func() *stage {
		return &stage{view: view, drawn: drawn, tool: tool, tone: tone, filled: filled, picked: picked, marquee: marquee, erased: erased,
			editing: editing, cursor: cursor, note: note, listing: listing, pad: pad, paint: newPainter()}
	})
}

// menu notes that one opened or closed: the letters are its own.
func (s *stage) menu(open bool) { s.inMenu = open }

// chosen is after something was taken from a menu, which gives the focus back to
// its button: the keys are for the board again.
func (s *stage) chosen() { tela.Post(func() { s.pad.Focus() }) }

// ---- The view.

func (s *stage) size() (w, h float64) {
	b := s.pad.Bounds()
	return float64(b.Width), float64(b.Height)
}

// spare is how much more than the screen the items' canvas has on each side: the
// class -inset-64.
const spare = 256

// look changes the view. The items are not drawn again when it only moves, and
// by less than their canvas has to spare: the canvas moves, whose lines are
// then worked out already. The pointer is at another place of the board.
func (s *stage) look(v View) {
	s.view.Set(v)
	if d := s.drawn.Latest(); d.Zoom != v.Zoom || math.Abs(v.X-d.X) > spare || math.Abs(v.Y-d.Y) > spare {
		s.drawn.Set(v)
	}
	if s.hovering {
		s.point(s.mouse)
	}
}

func (s *stage) point(p pt) {
	at := s.view.Latest().board(p)
	s.c.Point(at.X, at.Y)
}

// zoomBy changes the zoom around a place of the screen.
func (s *stage) zoomBy(factor float64, p pt) {
	if v := s.view.Latest(); v.Zoom > 0 {
		s.look(v.zoom(v.Zoom*factor, p))
	}
}

// zoomTo changes the zoom around the middle of the screen.
func (s *stage) zoomTo(zoom float64) {
	w, h := s.size()
	s.look(s.view.Latest().zoom(zoom, pt{w / 2, h / 2}))
}

// step is a press of a zoom button: to the next round number.
func (s *stage) step(in bool) {
	stops := []float64{minZoom, .25, .5, .75, 1, 1.5, 2, 3, maxZoom}
	now, to := s.view.Latest().Zoom, minZoom
	if in {
		to = maxZoom
		slices.Reverse(stops)
	}
	for _, z := range stops {
		if in && z > now+.01 || !in && z < now-.01 {
			to = z
		}
	}
	s.zoomTo(to)
}

func (s *stage) fitAll() {
	w, h := s.size()
	b, ok := around(s.c.Items())
	if !ok {
		s.look(View{w / 2, h / 2, 1})
		return
	}
	s.look(fit(b, w, h))
}

// open shows a board that has just come.
func (s *stage) open() {
	if s.view.Latest().Zoom > 0 {
		return // it came again
	}
	w, h := s.size()
	if b, ok := around(s.c.Items()); ok {
		s.look(first(b, w, h))
		return
	}
	s.look(View{rulerWidth, rulerWidth, 1})
}

// show brings a box of the board into the free part of the screen, if it is not
// there.
func (s *stage) show(b Box) {
	w, h := s.size()
	v := s.view.Latest()
	on, room := v.box(b), free(w, h)
	if room.holds(on) {
		return
	}
	// To the middle, or the beginning of what is larger than the room.
	v.X += room.X + max((room.W-on.W)/2, 0) - on.X
	v.Y += room.Y + max((room.H-on.H)/2, 0) - on.Y
	s.look(v)
}

// goTo centers the view on where someone points.
func (s *stage) goTo(who Person) {
	w, h := s.size()
	v := s.view.Latest()
	at := v.screen(pt{who.X, who.Y})
	s.look(v.pan(pt{w/2 - at.X, h/2 - at.Y}))
}

// ---- The selection.

func (s *stage) pick(ids ...string) {
	picked := make(map[string]bool, len(ids))
	for _, id := range ids {
		picked[id] = true
	}
	s.pickAll(picked)
}

func (s *stage) pickAll(picked map[string]bool) {
	if len(picked) > 0 || len(s.picked.Latest()) > 0 {
		s.picked.Set(picked)
	}
}

// selected returns the items that are, from the back to the front.
func (s *stage) selected() []*Item { return only(s.c.Items(), s.picked.Latest()) }

func ids(items []*Item) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.ID
	}
	return out
}

func (s *stage) use(t Tool) {
	s.endEdit()
	s.cancel()
	s.tool.Set(t)
	if t != Select {
		s.pick()
	}
}

// ---- The changes. All go through do, which tells why one cannot be.

// do makes a change. What it is called says when it goes on with the last one;
// "" never does.
func (s *stage) do(what string, ops ...Op) {
	if len(ops) == 0 {
		return
	}
	var err error
	if what != "" && what == s.last {
		err = s.c.DoMore(ops...)
	} else {
		err = s.c.Do(ops...)
	}
	s.done(what, err)
}

func (s *stage) done(what string, err error) {
	s.last = what
	if err != nil {
		s.last = ""
		s.note.Set(err.Error())
	}
}

func (s *stage) undo() {
	s.endEdit()
	s.done("", s.c.Undo())
}

func (s *stage) redo() {
	s.endEdit()
	s.done("", s.c.Redo())
}

// change makes an Op of each selected item with what f does to it.
func (s *stage) change(what string, props Props, f func(i int, it *Item)) {
	var ops []Op
	for i, it := range s.selected() {
		next := *it
		f(i, &next)
		ops = append(ops, Op{Do: Set, Props: props, Item: next})
	}
	s.do(what, ops...)
}

func (s *stage) remove() {
	var ops []Op
	for _, it := range s.selected() {
		ops = append(ops, Op{Do: Remove, Item: Item{ID: it.ID}})
	}
	s.editing.Set("")
	s.pick()
	s.do("", ops...)
}

// setTone gives a tone to what is selected, and to what is made next.
func (s *stage) setTone(t Tone) {
	s.tone.Set(t)
	s.change("", SetTone, func(_ int, it *Item) { it.Tone = t })
}

func (s *stage) nudge(dx, dy float64) {
	what := "nudge " + strings.Join(ids(s.selected()), " ")
	s.change(what, SetPlace, func(_ int, it *Item) { it.X, it.Y = it.X+dx, it.Y+dy })
}

// toFront and toBack keep the order of the items among them.
func (s *stage) toFront() {
	if all := s.c.Items(); len(all) > 0 {
		top := all[len(all)-1].Z
		s.change("", SetZ, func(i int, it *Item) { it.Z = top + 1 + float64(i) })
	}
}

func (s *stage) toBack() {
	if all := s.c.Items(); len(all) > 0 {
		bottom, n := all[0].Z, len(s.picked.Latest())
		s.change("", SetZ, func(i int, it *Item) { it.Z = bottom - float64(n-i) })
	}
}

func (s *stage) duplicate() {
	items := s.selected()
	if len(items) == 0 {
		return
	}
	all := s.c.Items()
	top := all[len(all)-1].Z
	var ops []Op
	var made []string
	for i, it := range items {
		next := *it
		next.ID, next.By = newID(), s.c.State().Name
		next.X, next.Y, next.Z = it.X+20, it.Y+20, top+1+float64(i)
		ops, made = append(ops, Op{Do: Add, Item: next}), append(made, next.ID)
	}
	s.do("", ops...)
	s.pick(made...)
}

// put places a new item, selects it and, if it may have a text, opens it.
func (s *stage) put(it Item) {
	it.Tone = s.tone.Latest()
	id, err := s.c.AddItem(it)
	s.done("write "+id, err) // the text goes on with it: one undo takes back both
	if err != nil {
		return
	}
	s.tool.Set(Select)
	s.pick(id)
	if it.Kind == KindNote || it.Kind == KindText {
		s.edit(id)
	}
}

// ---- The text of an item.

// edit opens the editor over an item that may have a text.
func (s *stage) edit(id string) {
	it := s.c.Item(id)
	if it == nil || !it.hasText() {
		return
	}
	s.pick(id)
	s.wrote = false
	s.editing.Set(id)
	s.show(it.Box())
}

func (s *stage) write(id, text string) {
	s.wrote = true
	text = strings.ReplaceAll(text, "\t", "    ") // a canvas has no tabs
	s.do("write "+id, Op{Do: Set, Props: SetText, Item: Item{ID: id, Text: text}})
}

// fitText is after a text took w by h units: a text is as large as that, and
// what is around another one grows when it has no room.
func (s *stage) fitText(id string, w, h float64) {
	it := s.c.Item(id)
	if it == nil || !s.wrote { // to look at a text does not change it
		return
	}
	next := *it
	switch area, _ := it.textArea(); it.Kind {
	case KindText:
		next.W, next.H = math.Ceil(w), math.Ceil(h)
	default:
		next.H = max(it.H, math.Ceil(it.H-area.H+h))
	}
	if next.W != it.W || next.H != it.H {
		s.do("write "+id, Op{Do: Set, Props: SetSize, Item: next})
	}
}

// endEdit closes the editor. A text with nothing in it goes.
func (s *stage) endEdit() {
	id := s.editing.Latest()
	if id == "" {
		return
	}
	s.editing.Set("")
	if it := s.c.Item(id); it != nil && it.Kind == KindText && strings.TrimSpace(it.Text) == "" {
		s.pick()
		s.do("write "+id, Op{Do: Remove, Item: Item{ID: id}})
	}
	s.last = ""
	s.pad.Focus()
}

// ---- What a screen reader says of the board.

func kindName(k Kind) string {
	switch k {
	case KindPen:
		return "stroke"
	case KindRect:
		return "rectangle"
	}
	return string(k)
}

// describe says what an item is, in a few words.
func (it *Item) describe() string {
	name := kindName(it.Kind)
	name = strings.ToUpper(name[:1]) + name[1:]
	if it.Tone != Plain {
		name += ", " + toneNames[it.Tone]
	}
	if text := strings.Join(strings.Fields(it.Text), " "); text != "" {
		return name + ": " + text
	}
	return name
}

func plural(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}
