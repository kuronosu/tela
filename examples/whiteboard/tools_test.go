//go:build !js

package main

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/router"
	"github.com/kuronosu/tela/telatest"
)

// desk is a board on a screen of 1000 by 700 at 100 %, its origin in the corner
// of the window, with Ben on it too.
type desk struct {
	*telatest.App
	t   *testing.T
	s   *stage
	hub *hub
	id  string
	ben *Client
}

func openDesk(t *testing.T, items ...Item) *desk {
	t.Helper()
	telatest.TempDesktopDirs(t)
	d := &desk{t: t, hub: freshBoards(t, "")}
	var there []*Item
	for i := range items {
		items[i].Z, items[i].By = float64(i+1), "Ben"
		there = append(there, &items[i])
	}
	d.id = newBoard(t, d.hub, there...)
	app := App
	app.Root = router.Router{Children: router.Routes(router.Route{Path: "/", Element: tela.C(func() tela.Node {
		d.s = useStage()
		return boardScreen{Stage: d.s, ID: d.id, Name: "Ana", Rename: func() {}}
	})})}
	d.App = telatest.MountApp(t, app, telatest.Size(1000, 700))
	d.WaitFor("the board is open", func() bool { return d.s.view.Latest().Zoom > 0 })
	d.s.look(View{0, 0, 1})
	d.ben = connect(t, d.id, "Ben")
	waitFor(t, "Ben is online", online(d.ben))
	d.WaitFor("Ana sees Ben", func() bool { return len(d.s.c.Others()) == 1 })
	return d
}

func (d *desk) drag(x0, y0, x1, y1 float32) {
	d.DragFromTo(tela.Point{X: x0, Y: y0}, tela.Point{X: x1, Y: y1}, telatest.Steps(8))
}

// only returns the item that the board has.
func (d *desk) only() *Item {
	d.t.Helper()
	items := d.s.c.Items()
	if len(items) != 1 {
		d.t.Fatalf("there are %d items: %v", len(items), contents(d.s.c.view))
	}
	return items[0]
}

func (d *desk) at(it *Item, want Box) {
	d.t.Helper()
	if it == nil || it.Box() != want {
		d.t.Fatalf("%+v, want it at %v", it, want)
	}
}

func box(id string, x, y, w, h float64) Item {
	return Item{ID: id, Kind: KindRect, X: x, Y: y, W: w, H: h, Line: 2, Fill: true}
}

func TestPenTool(t *testing.T) {
	d := openDesk(t)
	d.Press("p")
	d.drag(200, 200, 280, 240)
	it := d.only()
	if it.Kind != KindPen || it.Points.Len() < 6 || it.W != 80 || it.H != 40 || it.By != "Ana" {
		t.Errorf("%+v", it)
	}
	if d.s.tool.Latest() != Pen {
		t.Error("the pen was put away after one stroke")
	}
	waitFor(t, "Ben has the stroke", func() bool { return len(d.ben.Items()) == 1 })
	d.Press("Escape")
	d.Press("e")
	d.drag(240, 190, 240, 260) // across it
	if n := len(d.s.c.Items()); n != 0 {
		t.Error("the eraser left it there")
	}
	d.Press("ControlOrMeta+z")
	d.only()
	d.Press("ControlOrMeta+Shift+z")
	if len(d.s.c.Items()) != 0 {
		t.Error("redo did not erase it again")
	}
	d.Press("ControlOrMeta+z")
	d.Press("ControlOrMeta+z")
	if len(d.s.c.Items()) != 0 {
		t.Error("undo did not take back the stroke")
	}
	d.Press("ControlOrMeta+y")
	d.only()
	agree(t, d.hub, d.id, d.s.c, d.ben)
}

func TestShapeTools(t *testing.T) {
	for _, c := range []struct {
		key  string
		kind Kind
	}{{"r", KindRect}, {"o", KindEllipse}, {"a", KindArrow}} {
		d := openDesk(t)
		d.Press(c.key)
		d.drag(300, 200, 420, 290)
		it := d.only()
		if it.Kind != c.kind || it.X != 300 || it.Y != 200 && it.Kind != KindArrow || it.W != 120 {
			t.Errorf("%+v", it)
		}
		if d.s.tool.Latest() != Select || !d.s.picked.Latest()[it.ID] {
			t.Error("it is not selected after it was drawn")
		}
	}
	d := openDesk(t)
	d.Press("r")
	d.Click(telatest.ByRole("button", "Filled"))
	d.ClickAt(400, 300)
	d.at(d.only(), Box{400 - shapeW/2, 300 - shapeH/2, shapeW, shapeH})
	if !d.only().Fill {
		t.Error("it is not filled")
	}
	d.Press("Delete")
	d.Press("a")
	d.ClickAt(400, 300) // an arrow needs a drag
	if len(d.s.c.Items()) != 0 {
		t.Error("an arrow to nowhere")
	}
}

func TestSelecting(t *testing.T) {
	d := openDesk(t, box("a", 100, 200, 80, 60), box("b", 220, 200, 80, 60), box("c", 700, 200, 80, 60))
	picked := func(want ...string) {
		t.Helper()
		if got := ids(d.s.selected()); !slices.Equal(got, want) {
			t.Fatalf("%v are selected, want %v", got, want)
		}
	}
	d.ClickAt(140, 230)
	picked("a")
	d.ExpectText("Selected: Rectangle")
	d.ClickAt(260, 230, telatest.Modifiers("Shift"))
	picked("a", "b")
	d.ClickAt(140, 230, telatest.Modifiers("Shift"))
	picked("b")
	d.ClickAt(500, 500)
	picked()
	d.drag(90, 190, 310, 270) // around two
	picked("a", "b")
	d.drag(140, 230, 150, 250) // both move
	d.at(d.s.c.Item("a"), Box{110, 220, 80, 60})
	d.at(d.s.c.Item("b"), Box{230, 220, 80, 60})
	d.ClickAt(150, 250) // one of them, alone
	picked("a")
	d.Press("ControlOrMeta+a")
	picked("a", "b", "c")
	d.Press("Escape")
	picked()
	d.ClickAt(740, 230)
	d.Press("ArrowRight")
	d.Press("Shift+ArrowDown")
	d.at(d.s.c.Item("c"), Box{701, 210, 80, 60})
	d.Press("ControlOrMeta+z") // both at once
	d.at(d.s.c.Item("c"), Box{700, 200, 80, 60})
	d.Press("[")
	if d.s.c.Items()[0].ID != "c" {
		t.Error("it is not at the back")
	}
	d.Press("]")
	if d.s.c.Items()[2].ID != "c" {
		t.Error("it is not in front")
	}
	d.Press("ControlOrMeta+d")
	d.at(d.s.selected()[0], Box{720, 220, 80, 60})
	d.Press("Backspace")
	picked()
	if len(d.s.c.Items()) != 3 {
		t.Error("the copy is still there")
	}
	agree(t, d.hub, d.id, d.s.c, d.ben)
}

func TestStretching(t *testing.T) {
	d := openDesk(t, box("a", 200, 200, 100, 50))
	d.ClickAt(250, 225)
	d.drag(306, 256, 356, 306) // the corner at the right and below
	d.at(d.only(), Box{200, 200, 150, 100})
	d.drag(194, 194, 144, 184) // the opposite one
	d.at(d.only(), Box{150, 190, 200, 110})
	d.drag(356, 306, 100, 100) // through itself: it stops
	d.at(d.only(), Box{150, 190, minSide, minSide})
	d.Press("ControlOrMeta+z")
	d.at(d.only(), Box{150, 190, 200, 110})
	d.MouseMove(356, 306)
	if d.Cursor() != "nwse-resize" {
		t.Errorf("the pointer over a corner is %q", d.Cursor())
	}

	d = openDesk(t, Item{ID: "t", Kind: KindText, X: 200, Y: 200, W: 100, H: 26, Font: 20, Text: "Tomatoes"})
	d.ClickAt(250, 210)
	d.drag(306, 232, 406, 234)
	if it := d.only(); it.Font != 40 || it.W != 200 || it.H != 52 {
		t.Errorf("twice as wide is %+v", it)
	}
}

func TestPanAndZoom(t *testing.T) {
	d := openDesk(t, box("a", 200, 200, 100, 50))
	under := pt{250, 225}
	at := func(want pt) {
		t.Helper()
		if v := d.s.view.Latest(); v.screen(under).distance(want) > .01 {
			t.Errorf("with %v the item is at %v, want %v", v, v.screen(under), want)
		}
	}
	d.ScrollAt(500, 300, 10, 30)
	at(pt{240, 195})
	d.Press("h")
	d.drag(500, 300, 510, 330)
	at(pt{250, 225})
	d.Press("v")
	d.KeyDownSpace()
	d.drag(250, 225, 300, 225)
	d.s.space = false
	at(pt{300, 225})
	d.at(d.only(), Box{200, 200, 100, 50})    // nothing moved it
	for _, tool := range []string{"v", "p"} { // whatever the tool, and on an item too
		d.Press(tool)
		for _, b := range []tela.MouseButton{tela.MouseButtonRight, tela.MouseButtonMiddle} {
			for _, x := range []float32{20, -20} {
				d.s.down(tela.PointerEvent{LocalX: 300, LocalY: 225, Button: b})
				d.s.move(tela.PointerEvent{LocalX: 300 + x, LocalY: 225})
				d.s.up(tela.PointerEvent{LocalX: 300 + x, LocalY: 225, Button: b})
				if x > 0 {
					at(pt{320, 225})
				}
			}
		}
	}
	d.Press("v")
	at(pt{300, 225})
	d.at(d.only(), Box{200, 200, 100, 50})
	for range 5 {
		d.s.zoomWheel(tela.WheelEvent{LocalX: 300, LocalY: 225, DeltaY: -53, Ctrl: true})
	}
	at(pt{300, 225})
	if z := d.s.view.Latest().Zoom; z < 2 {
		t.Errorf("five turns of the wheel are %v", z)
	}
	d.ExpectText("349%")
	d.Press("0")
	d.ExpectText("100%")
	d.Click(telatest.ByRole("button", "Zoom in"))
	d.ExpectText("150%")
	d.Click(telatest.ByRole("button", "Zoom out"))
	d.Click(telatest.ByRole("button", "Zoom out"))
	d.ExpectText("75%")
	d.Press("f")
	d.ExpectText("100%")
	if !free(1000, 700).holds(d.s.view.Latest().box(d.only().Box())) {
		t.Error("it is not on the screen")
	}
}

// TestGlide zooms and pans at random: the canvas of the items, moved and scaled,
// always has all that is seen, and is at the place of the view.
func TestGlide(t *testing.T) {
	d := openDesk(t, box("a", 200, 200, 100, 50))
	w, h := d.s.size()
	rng := rand.New(rand.NewPCG(1, 2))
	drawn, last := 0, d.s.drawn.Latest()
	for i := range 2000 {
		if rng.IntN(3) == 0 {
			d.s.glide(d.s.view.Latest().pan(pt{rng.Float64()*300 - 150, rng.Float64()*300 - 150}.whole()))
		} else { // some in a row the same way
			d.s.zoomBy(math.Exp(.1*math.Sin(float64(i)/40)+.05*rng.Float64()-.025), pt{rng.Float64() * w, rng.Float64() * h})
		}
		v, s := d.s.view.Latest(), d.s.drawn.Latest()
		if s != last {
			drawn, last = drawn+1, s
		}
		if !s.has(w, h).holds(v.sees(w, h)) {
			t.Fatalf("%d: the items of %v are not all that %v sees", i, s, v)
		}
		x, y, scale := s.apart(v)
		if x0, y0 := x-spare*scale, y-spare*scale; x0 > 1e-6 || y0 > 1e-6 || x0+(w+2*spare)*scale < w-1e-6 || y0+(h+2*spare)*scale < h-1e-6 {
			t.Fatalf("%d: the canvas of %v does not reach the edges of %v", i, s, v)
		}
		p := pt{100, 70}
		at := s.On.board(p)
		if q := (pt{x + p.X*scale, y + p.Y*scale}); q.distance(pt{v.X + at.X*v.Zoom, v.Y + at.Y*v.Zoom}) > 1e-6 {
			t.Fatalf("%d: %v of the canvas is at %v", i, p, q)
		}
	}
	if drawn > 400 {
		t.Errorf("2000 moves drew the items %d times", drawn)
	}
}

// The paper moves by whole pixels, however small the turns of a touchpad are,
// and the items are drawn again only when they run out of spare paper.
func TestPanWhole(t *testing.T) {
	d := openDesk(t, box("a", 200, 200, 100, 50))
	for range 10 {
		d.s.wheel(tela.WheelEvent{DeltaX: .25, DeltaY: -.75})
	}
	if v := d.s.view.Latest(); v.X != -3 && v.X != -2 || v.Y != 7 && v.Y != 8 {
		t.Errorf("after 10 turns of (-.25, .75) the view is %v", v)
	}
	drawn := d.s.drawn.Latest()
	d.drag(500, 300, 500, 300) // a click on nothing
	d.s.wheel(tela.WheelEvent{DeltaX: 200})
	if now := d.s.drawn.Latest(); now != drawn {
		t.Errorf("a move of 200 draws the items again: %v, were %v", now, drawn)
	}
	d.s.wheel(tela.WheelEvent{DeltaX: 200})
	now := d.s.drawn.Latest()
	if now == drawn {
		t.Error("a move of 400 does not draw the items again")
	}
	d.s.wheel(tela.WheelEvent{DeltaX: 800})
	if d.s.drawn.Latest().On != now.On {
		t.Error("there is no canvas a screen further")
	}
}

func (d *desk) KeyDownSpace() { d.s.padKey(tela.KeyboardEvent{Key: " "}) }

func TestFingers(t *testing.T) {
	d := openDesk(t, box("a", 200, 200, 100, 50))
	s := d.s
	// One pans on the ground, and a tap there selects nothing.
	s.pick("a")
	one, two := d.Finger(), d.Finger()
	one.Down(600, 400)
	one.Move(604, 402)
	if s.view.Latest() != (View{0, 0, 1}) {
		t.Error("a finger that trembles moved the board")
	}
	one.Move(640, 430)
	one.Up()
	if s.view.Latest() != (View{40, 30, 1}) || len(s.selected()) != 1 {
		t.Errorf("one finger: %v", s.view.Latest())
	}
	one.Down(600, 400)
	one.Up()
	if len(s.selected()) != 0 {
		t.Error("a tap on the ground left the selection")
	}
	s.look(View{0, 0, 1})

	// With the pen it draws, and a second one takes the stroke away and holds
	// the paper: what is under each stays there.
	s.use(Pen)
	one.Down(300, 300)
	one.Move(320, 300)
	if len(s.c.Items()) != 2 {
		t.Error("a finger with the pen does not draw")
	}
	two.Down(420, 300)
	if len(s.c.Items()) != 1 {
		t.Error("the stroke stayed when a second finger came")
	}
	a, b := s.view.Latest().board(pt{320, 300}), s.view.Latest().board(pt{420, 300})
	one.Move(270, 350)
	two.Move(470, 350)
	v := s.view.Latest()
	if v.Zoom != 2 && !same(v.Zoom, 2) || v.screen(a).distance(pt{270, 350}) > 1e-6 || v.screen(b).distance(pt{470, 350}) > 1e-6 {
		t.Errorf("two fingers: %v, %v and %v", v, v.screen(a), v.screen(b))
	}
	// The one that stays goes on, and does not draw.
	two.Up()
	one.Move(280, 350)
	if next := s.view.Latest(); !same(next.X, v.X+10) || next.Zoom != v.Zoom {
		t.Errorf("the finger that stayed: %v", next)
	}
	one.Up()
	one.Down(300, 300)
	one.Move(330, 300)
	one.Up()
	if len(s.c.Items()) != 2 {
		t.Error("the pen does not draw after a pinch")
	}
	// The system may take a finger away.
	one.Down(300, 300)
	one.Move(330, 300)
	one.Cancel()
	if len(s.c.Items()) != 2 || len(s.fingers) != 0 || s.act != nil {
		t.Error("a stroke that was interrupted")
	}
	one.Down(700, 300)
	one.Up()
	if len(s.c.Items()) != 3 {
		t.Error("a dot")
	}
}

// Two fingers, on the screen or on the touchpad, zoom what is between them or
// under the pointer, wherever it is.
func TestPinches(t *testing.T) {
	d := openDesk(t, box("a", 200, 200, 100, 50))
	at := pt{400, 300}
	for name, pinch := range map[string]func(x, y, scale float32){"fingers": d.PinchAt, "touchpad": d.TouchpadPinchAt} {
		d.s.look(View{0, 0, 1})
		pinch(400, 300, 2)
		if v := d.s.view.Latest(); math.Abs(v.Zoom-2) > 1e-4 || v.screen(at).distance(at) > .01 {
			t.Errorf("%s: %v, and what was at %v is at %v", name, v, at, v.screen(at))
		}
	}
	d.s.look(View{0, 0, 1})
	r := d.Bounds(telatest.ByRole("toolbar", "Tools"))
	d.TouchpadPinchAt(r.X+4, r.Y+4, 1.5)
	if v := d.s.view.Latest(); math.Abs(v.Zoom-1.5) > 1e-4 {
		t.Errorf("over the tools: %v", v)
	}
}

// Someone changes and deletes what is being dragged.
func TestRemoteChangeDuringDrag(t *testing.T) {
	d := openDesk(t, box("a", 200, 200, 100, 50), box("b", 400, 200, 100, 50))
	d.MouseMove(250, 225)
	d.MouseDown()
	d.MouseMove(300, 325)
	d.at(d.s.c.Item("a"), Box{200, 200, 100, 50})
	d.at(d.s.c.Items()[0], Box{250, 300, 100, 50})
	must(t, d.ben.Do(set(SetText, Item{ID: "a", Text: "Ben"}), set(SetPlace, Item{ID: "b", X: 500, Y: 200})))
	d.WaitFor("Ben's change is here", func() bool { return d.s.c.Item("a").Text == "Ben" })
	d.at(d.s.c.Items()[0], Box{250, 300, 100, 50}) // still under the pointer
	d.MouseMove(310, 325)
	d.MouseUp()
	if it := d.s.c.Item("a"); it.Text != "Ben" {
		t.Errorf("the drag took Ben's text back: %+v", it)
	}
	d.at(d.s.c.Item("a"), Box{260, 300, 100, 50})
	agree(t, d.hub, d.id, d.s.c, d.ben)

	d.MouseDown()
	d.MouseMove(400, 425)
	must(t, d.ben.Do(remove("a")))
	d.WaitFor("it is gone", func() bool { return d.s.c.Item("a") == nil })
	d.MouseMove(420, 425)
	d.MouseUp()
	agree(t, d.hub, d.id, d.s.c, d.ben)
}

// Escape in the middle of a stroke, a frame or a drag leaves all as it was.
func TestEscape(t *testing.T) {
	d := openDesk(t, box("a", 200, 200, 100, 50))
	for _, tool := range []string{"v", "p", "r", "e"} {
		d.Press(tool)
		d.MouseMove(250, 225)
		d.MouseDown()
		d.MouseMove(300, 325)
		d.Press("Escape")
		d.MouseMove(320, 325)
		d.MouseUp()
		d.at(d.only(), Box{200, 200, 100, 50})
		if d.s.erased.Latest() != nil {
			t.Error("the eraser left it faint")
		}
	}
}

// Nothing builds while someone draws, pans or zooms, or when others move; and
// nothing at all runs at rest.
func TestNoBuilds(t *testing.T) {
	d := openDesk(t, box("a", 200, 200, 100, 50), box("b", 400, 200, 100, 50))
	still := func(what string, f func()) {
		t.Helper()
		if n := d.Measure(f).Builds; n != 0 {
			t.Errorf("%s: %d builds", what, n)
		}
	}
	d.MouseMove(600, 400) // the first move of all is news of the pointer
	d.Press("p")
	d.drag(600, 400, 640, 410) // and this one lights the undo button
	still("a stroke", func() { d.drag(600, 420, 680, 450) })
	still("a pan", func() { d.ScrollAt(600, 400, 10, 20) })
	still("a zoom", func() { d.s.zoomBy(1.1, pt{300, 300}) })
	still("the wheel", func() { d.ScrollAt(500, 300, 0, 53) })
	still("Ben's pointer", func() {
		d.ben.Point(300, 300)
		d.WaitFor("it is here", func() bool { return d.s.views.Cursors.Latest()[0].X == 300 })
	})
	still("Ben's stroke", func() {
		d.ben.Begin(Item{Kind: KindPen, X: 300, Y: 300, Line: 3})
		for i := range 20 {
			d.ben.Extend(300+float64(i), 310)
		}
		_, err := d.ben.Finish()
		must(t, err)
		d.WaitFor("it is here", func() bool { return len(d.s.c.Items()) == len(d.ben.Items()) })
	})
	d.Press("v")
	d.s.look(View{0, 0, 1})
	d.ClickAt(250, 225)
	d.MouseDown()
	d.MouseMove(260, 230)
	still("a drag", func() { d.MouseMove(280, 260); d.MouseMove(290, 270) })
	d.MouseUp()

	d.Advance(3 * time.Second)
	if n := d.Measure(func() { d.Advance(5 * time.Second) }).Frames; n != 0 {
		t.Errorf("%d frames at rest", n)
	}
	d.ExpectIdle()
}

// A cursor glides to where it is now, and then rests; with reduced motion it is
// there at once.
func TestCursorGlides(t *testing.T) {
	d := openDesk(t)
	id := d.s.c.Others()[0].ID
	d.ben.Point(300, 300)
	here := func(want pt) func() bool { return func() bool { return d.s.paint.cursors[id].distance(want) == 0 } }
	d.WaitFor("Ben is there", here(pt{300, 300}))
	before := d.Stats().Frames
	d.ben.Point(500, 400)
	d.WaitFor("Ben got there", here(pt{500, 400}))
	if n := d.Stats().Frames - before; n < 5 || n > 60 {
		t.Errorf("he took %d frames", n)
	}
	d.ExpectIdle()
	d.SetReducedMotion(true)
	before = d.Stats().Frames
	d.ben.Point(100, 100)
	d.WaitFor("Ben is back", here(pt{100, 100}))
	if n := d.Stats().Frames - before; n > 3 {
		t.Errorf("with reduced motion he took %d frames", n)
	}
}

func TestHit(t *testing.T) {
	frame := &Item{ID: "f", Kind: KindRect, X: 0, Y: 0, W: 100, H: 100, Line: 2}
	round := &Item{ID: "o", Kind: KindEllipse, X: 200, Y: 0, W: 100, H: 60, Line: 2}
	arrow := &Item{ID: "a", Kind: KindArrow, X: 0, Y: 200, W: 100, H: 100, Line: 2, Points: Points{0, 0, 0, 1000, 1000, 1000}}
	items := []*Item{frame, round, arrow}
	for _, c := range []struct {
		x, y float64
		want string
	}{
		{50, 50, ""}, {50, 3, "f"}, {104, 50, "f"}, {110, 50, ""},
		{250, 30, ""}, {250, 2, "o"}, {201, 30, "o"}, {202, 2, ""},
		{25, 275, "a"}, {50, 250, ""}, {100, 300, "a"},
	} {
		got := ""
		if it := hit(items, pt{c.x, c.y}, 5, nil); it != nil {
			got = it.ID
		}
		if got != c.want {
			t.Errorf("at %v, %v there is %q, want %q", c.x, c.y, got, c.want)
		}
	}
}

// The keys while something is dragged, by oneself or by another.
func TestNudgeDuringDrag(t *testing.T) {
	d := openDesk(t, box("a", 200, 200, 100, 50))
	d.MouseMove(250, 225)
	d.MouseDown()
	d.MouseMove(350, 225)
	d.Press("ArrowRight")
	d.at(d.only(), Box{301, 200, 100, 50})
	d.MouseUp()
	d.at(d.only(), Box{301, 200, 100, 50})
	agree(t, d.hub, d.id, d.s.c, d.ben)
	d.ben.Drag([]string{"a"}, Box{301, 200, 100, 50}, Box{401, 200, 100, 50})
	d.WaitFor("Ben drags it", func() bool { return d.only().X == 401 })
	d.Press("ArrowRight")
	waitFor(t, "Ben has it", func() bool { return d.ben.Item("a").X == 302 })
	must(t, d.ben.Drop())
	agree(t, d.hub, d.id, d.s.c, d.ben)
	d.at(d.ben.Item("a"), Box{402, 200, 100, 50})
}

// The wheel in the middle of a drag: what is dragged stays under the pointer,
// and so does the paper.
func TestWheelDuringDrag(t *testing.T) {
	d := openDesk(t, box("a", 200, 200, 100, 50))
	d.MouseMove(250, 225)
	d.MouseDown()
	d.MouseMove(260, 225)
	d.ScrollAt(260, 225, 0, 300)
	d.MouseUp()
	d.at(d.only(), Box{210, 500, 100, 50})

	d.s.look(View{0, 0, 1})
	d.MouseMove(310, 550) // the corner, and a little
	d.MouseMove(316, 556)
	d.MouseDown()
	d.MouseMove(326, 556)
	d.ScrollAt(326, 556, 0, 100)
	d.MouseMove(336, 556)
	d.MouseUp()
	d.at(d.only(), Box{210, 500, 120, 150})

	d.s.look(View{0, 0, 1})
	d.Press("h")
	d.MouseMove(600, 300)
	d.MouseDown()
	d.MouseMove(610, 300)
	d.ScrollAt(610, 300, 0, 50)
	d.MouseMove(620, 300)
	d.MouseUp()
	if v := d.s.view.Latest(); v != (View{20, -50, 1}) {
		t.Errorf("the paper is at %v", v)
	}
}

// Caps Lock changes no key.
func TestCapsLock(t *testing.T) {
	d := openDesk(t, box("a", 200, 200, 100, 50))
	d.ClickAt(250, 225)
	d.Press("ArrowRight")
	d.s.key(tela.KeyboardEvent{Key: "Z", Ctrl: true, Meta: true})
	d.at(d.only(), Box{200, 200, 100, 50})
	d.s.key(tela.KeyboardEvent{Key: "z", Ctrl: true, Meta: true, Shift: true})
	d.at(d.only(), Box{201, 200, 100, 50})
	d.s.key(tela.KeyboardEvent{Key: "P"})
	if d.s.tool.Latest() != Pen {
		t.Error("P is not the pen")
	}
}

// After a button that had the focus is gone, the keys are the board's.
func TestKeysAfterDelete(t *testing.T) {
	d := openDesk(t, box("a", 200, 200, 100, 50))
	d.Press("l")
	d.Click(telatest.ByRole("button", "Delete Rectangle"))
	d.Press("n")
	d.Press("Enter")
	if d.s.editing.Latest() == "" || d.only().Kind != KindNote {
		t.Error("Enter made no note")
	}
}

// A zoom before the board came does not hide it.
func TestZoomEarly(t *testing.T) {
	for _, key := range []string{"0", "+", "-", "f"} {
		telatest.TempDesktopDirs(t)
		h := freshBoards(t, "")
		id := newBoard(t, h, new(box("a", 2000, 2000, 100, 50)))
		come := make(chan struct{})
		boards = func() *hub { <-come; return h } // freshBoards puts the old one back
		var s *stage
		app := telatest.Mount(t, router.Router{Children: router.Routes(router.Route{Path: "/", Element: tela.C(func() tela.Node {
			s = useStage()
			return boardScreen{Stage: s, ID: id, Name: "Ana", Rename: func() {}}
		})})}, telatest.FromApp(App), telatest.Size(1000, 700))
		app.Press(key)
		close(come)
		app.WaitFor("the board is open", func() bool { return s.view.Latest().Zoom > 0 && s.c.State().Phase == Online })
		app.Advance(time.Second)
		if on := s.view.Latest().box(s.c.Items()[0].Box()); !free(1000, 700).holds(on) {
			t.Errorf("after %q the item is at %v", key, on)
		}
	}
}
