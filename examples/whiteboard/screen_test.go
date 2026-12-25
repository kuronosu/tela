//go:build !js

package main

import (
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/router"
	"github.com/kuronosu/tela/telatest"
	"github.com/kuronosu/tela/web"
)

// What a visitor gets before the program.
func TestPages(t *testing.T) {
	h := freshBoards(t, "")
	id := newBoard(t, h)
	server := web.Handler(web.Pages(App))
	start := telatest.OpenPage(t, server, "/")
	start.ExpectText("New board")
	if start.Status != 200 || start.Title != "Whiteboard" {
		t.Errorf("/: %d %q", start.Status, start.Title)
	}
	board := telatest.OpenPage(t, server, "/b/"+id)
	board.ExpectText("Opening the board")
	if board.Status != 200 || board.Title != "Garden · Whiteboard" || board.Meta("robots") != "noindex" {
		t.Errorf("a board: %d %q %q", board.Status, board.Title, board.Meta("robots"))
	}
	for _, path := range []string{"/b/" + newBoardID, "/b/x", "/b/..%2Fsecret", "/nowhere"} {
		p := telatest.OpenPage(t, server, path)
		p.ExpectNoProgram()
		if p.Status != 404 {
			t.Errorf("%s: %d", path, p.Status)
		}
	}
	if len(h.rooms) != 0 {
		t.Error("a page left its board in memory")
	}
}

// From the start to a board, the first time on a device: the board shows, and
// asks for a name. The next time it does not, and the start has it.
func TestFirstVisit(t *testing.T) {
	telatest.TempDesktopDirs(t)
	h := freshBoards(t, "")
	app := telatest.MountApp(t, App, telatest.URL("/"), telatest.Size(1000, 700))
	app.ExpectNoText("Opened lately")
	app.Click(telatest.ByRole("button", "Open the sample"))
	name := telatest.ByRole("textbox", "Your name")
	app.ExpectFocused(name)
	app.Click(telatest.ByRole("button", "Join"))
	app.ExpectText("Write a name.")
	id := app.URL()[len("/b/"):]

	ben := connect(t, id, "Ben")
	waitFor(t, "Ben sees a guest", func() bool { return len(ben.Others()) == 1 && ben.Others()[0].Name == "Guest" })
	app.Fill(name, "Ana")
	app.Press("Enter")
	app.ExpectTitle("Rooftop garden · Whiteboard")
	app.ExpectText("Rooftop garden")
	waitFor(t, "Ben sees Ana", func() bool { return len(ben.Others()) == 1 && ben.Others()[0].Name == "Ana" })
	agree(t, h, id, ben)

	again := telatest.MountApp(t, App, telatest.URL("/"), telatest.Size(1000, 700))
	again.Click(telatest.ByRole("link", "Rooftop garden"))
	again.ExpectRole("toolbar", "Tools")
	again.ExpectCount(name, 0)
}

func TestChrome(t *testing.T) {
	d := openDesk(t, box("a", 2000, 200, 100, 50))
	must(t, d.ben.Do(set(SetText, Item{ID: "a", Text: "Compost"})))

	// The name of the board.
	d.Click(telatest.ByRole("button", "Garden, change the name"))
	d.Fill(telatest.ByRole("textbox", "Name of the board"), "Roof")
	d.Press("Enter")
	d.ExpectRole("button", "Roof, change the name")
	waitFor(t, "Ben sees the name", func() bool { return d.ben.State().Title == "Roof" })
	d.Press("ControlOrMeta+z")
	d.ExpectRole("button", "Garden, change the name")

	d.Click(telatest.ByRole("button", "Garden, change the name"))
	d.Fill(telatest.ByRole("textbox", "Name of the board"), "Roof")
	d.Press("Escape")
	d.ExpectRole("button", "Garden, change the name")
	if title := d.s.c.State().Title; title != "Garden" {
		t.Errorf("Escape gave the board the name %q", title)
	}

	// Who is here, and the way to them.
	d.ben.Point(3000, 3000)
	d.WaitFor("Ben is far", func() bool { return d.s.c.Others()[0].X == 3000 })
	d.Click(telatest.ByRole("button", "2 people here"))
	d.ExpectText("Ana (you)")
	d.Click(telatest.ByRole("button", "Ben. Go to where they are"))
	if at := d.s.view.Latest().screen(pt{3000, 3000}); at != (pt{500, 350}) {
		t.Errorf("Ben is at %v", at)
	}

	// The list has what the drawing has not: names, by the keyboard too.
	d.Press("Escape")
	d.Press("l")
	row := telatest.ByRole("button", "Rectangle: Compost, by Ben")
	d.Click(row)
	if !free(1000, 700).holds(d.s.view.Latest().box(d.only().Box())) || len(d.s.selected()) != 1 {
		t.Error("the list did not show and select it")
	}
	d.Click(telatest.ByRole("button", "Write in Rectangle: Compost"))
	d.Press("End")
	d.Type(" bin")
	d.Press("Escape")
	if d.only().Text != "Compost bin" {
		t.Errorf("%+v", d.only())
	}
	d.Click(telatest.ByRole("button", "Delete Rectangle: Compost bin"))
	d.ExpectText("0 items")
	d.Click(telatest.ByRole("button", "Close the list"))

	// A letter in a menu is no tool.
	d.Click(telatest.ByRole("button", "Boards"))
	d.Press("p")
	d.Press("Escape")
	if d.s.tool.Latest() != Select {
		t.Error("a letter in a menu took a tool")
	}

	undo, redo := telatest.ByRole("button", "Undo"), telatest.ByRole("button", "Redo")
	d.Click(undo)
	d.only()
	d.Click(redo)
	d.Expect(redo, telatest.Disabled(true))

	d.Click(telatest.ByRole("button", "Tone: plain"))
	d.Click(telatest.ByRole("button", "blue"))
	d.Press("n")
	d.KeyDownSpace()
	d.Press("Enter") // it pans: there is nothing to do
	d.s.space = false
	d.Press("Enter") // a note in the middle, without a pointer
	d.Type("Hi")
	if it := d.only(); it.Tone != Blue || it.Text != "Hi" {
		t.Errorf("%+v", it)
	}
	agree(t, d.hub, d.id, d.s.c, d.ben)
}

// What the server says of its trouble.
func TestNotices(t *testing.T) {
	telatest.TempDesktopDirs(t)
	show := func(s State) *telatest.App {
		return telatest.Mount(t, tela.C(func() tela.Node {
			view := notices{State: tela.UseValue(s), Note: useNotice()}
			return router.Router{Children: router.Routes(router.Route{Path: "/", Element: view})}
		}), telatest.FromApp(App), telatest.Size(1000, 700))
	}
	show(State{Phase: Failed, Err: "The board is full."}).ExpectText("The board is full.")
	show(State{Phase: Offline}).ExpectText("No connection. Stay on this board: what you do is sent when it is back.")
	show(State{Phase: Online, Refusals: 1, Refused: "It is too large."}).ExpectText("A change could not be saved. It is too large.")
	app := show(State{Phase: Connecting})
	app.ExpectNoText("Opening the board")
	app.Advance(time.Second)
	app.ExpectText("Opening the board")
}

// Everything is on the screen at each size, has a name, and can be read.
func TestGoldens(t *testing.T) {
	telatest.TempDesktopDirs(t)
	for _, name := range []string{"board", "start", "name"} {
		for size, wh := range map[string][2]float32{"": {1280, 800}, "_phone": {390, 780}} {
			for scheme, opts := range map[string][]telatest.Option{"": nil, "_dark": {telatest.Dark()}} {
				app := telatest.Mount(t, Previews[name], append(opts, telatest.FromApp(App), telatest.Size(wh[0], wh[1]))...)
				app.Golden(name + size + scheme)
				app.ExpectAccessible()
			}
		}
	}
}

// The marks of the tools: a selection with its bar, a line of few points, and
// what is written, larger than life.
func TestGoldenMarks(t *testing.T) {
	stroke := Item{ID: "s", Kind: KindPen, X: 300, Y: 60, Line: 4, Tone: Blue, Points: Points{0, 0, 400, 0, 800, 400, 800, 900, 300, 1200}}
	d := openDesk(t, stroke.tidy(),
		Item{ID: "n", Kind: KindNote, X: 60, Y: 80, W: 164, H: 148, Tone: Ochre, Text: "Sun from 10 to 17, wind from the west"},
		Item{ID: "o", Kind: KindEllipse, X: 60, Y: 240, W: 120, H: 70, Line: 2, Tone: Green, Text: "table"},
		Item{ID: "f", Kind: KindRect, X: 200, Y: 250, W: 120, H: 60, Line: 2, Tone: Plum, Fill: true, Text: "chard"})
	d.s.look(View{40, 0, 2})
	d.ClickAt(250, 250)
	d.Golden("selected")
	d.ClickAt(480, 560, telatest.Modifiers("Shift"))
	d.Press("Escape")
	d.s.pick("n", "f")
	d.Golden("selected_two")
	d.s.edit("n")
	d.Golden("writing")
}

// Who closes the tab with changes that were not sent is asked, and nobody else.
func TestUnsent(t *testing.T) {
	d := openDesk(t, box("a", 200, 200, 100, 50))
	d.ClickAt(250, 225)
	d.Press("ArrowRight")
	if d.UnsavedChanges() {
		t.Error("with a connection")
	}
	// The connection is still there, so what is pending below has the number
	// of a change that it sent already: it does not send it again.
	d.WaitFor("the move is on the board", func() bool { return !d.s.c.State().Saving })
	d.s.c.phase(Offline, "")
	d.s.c.mu.Lock()
	d.s.c.pending = nil
	d.s.c.show(false)
	d.s.c.mu.Unlock()
	if d.UnsavedChanges() {
		t.Error("with nothing to send")
	}
	d.s.c.mu.Lock()
	d.s.c.pending = []Change{{N: d.s.c.last}}
	d.s.c.show(false)
	d.s.c.mu.Unlock()
	if !d.UnsavedChanges() {
		t.Error("with a change that was not sent")
	}
	d.s.c.phase(Online, "")
	if d.UnsavedChanges() {
		t.Error("with a connection again")
	}
}

// To open the editor of the board's name does not take back the name that
// someone else gives it meanwhile.
func TestNameMeanwhile(t *testing.T) {
	d := openDesk(t)
	d.Click(telatest.ByRole("button", "Garden, change the name"))
	must(t, d.ben.Do(Op{Do: Rename, Item: Item{Text: "Roof"}}))
	d.WaitFor("it has another name", func() bool { return d.s.c.State().Title == "Roof" })
	d.ClickAt(500, 500)
	d.ExpectRole("button", "Roof, change the name")
	agree(t, d.hub, d.id, d.s.c, d.ben)
}

// The keys are the board's after the name was given, and not before.
func TestKeysAndName(t *testing.T) {
	telatest.TempDesktopDirs(t)
	h := freshBoards(t, "")
	id := newBoard(t, h, new(box("a", 200, 200, 100, 50)))
	app := telatest.MountApp(t, App, telatest.URL("/b/"+id), telatest.Size(1000, 700))
	name := telatest.ByRole("textbox", "Your name")
	app.ExpectFocused(name)
	ben := connect(t, id, "Ben")
	waitFor(t, "Ben sees a guest", func() bool { return len(ben.Items()) == 1 && len(ben.Others()) == 1 })
	app.Advance(time.Second)
	app.ClickAt(100, 600) // beside the card
	app.Press("ControlOrMeta+a")
	app.Press("Delete")
	app.Press("n")
	app.Press("Enter")
	app.Fill(name, "Ana")
	app.Press("Enter")
	waitFor(t, "Ben sees Ana", func() bool { return len(ben.Others()) == 1 && ben.Others()[0].Name == "Ana" })
	agree(t, h, id, ben)
	if len(ben.Items()) != 1 || ben.Item("a") == nil {
		t.Errorf("without a name the board became %+v", contents(ben.view))
	}
	app.Press("n")
	app.Press("Enter")
	app.ExpectRole("textbox", "Text of the note")
	waitFor(t, "Ben has the note", func() bool { return len(ben.Items()) == 2 })
}
