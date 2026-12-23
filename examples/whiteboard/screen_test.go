//go:build !js

package main

import (
	"testing"

	"github.com/kuronosu/tela/telatest"
	"github.com/kuronosu/tela/web"
)

// What a visitor gets before the program.
func TestPages(t *testing.T) {
	h := freshBoards(t, "")
	id := newBoard(t, h)
	server := web.Handler(web.Pages(App))
	if p := telatest.OpenPage(t, server, "/"); p.Status != 200 || p.Title != "Whiteboard" {
		t.Errorf("/: %d %q", p.Status, p.Title)
	}
	board := telatest.OpenPage(t, server, "/b/"+id)
	board.ExpectText("Who are you?")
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

// From the start to a board that someone else is on.
func TestScreen(t *testing.T) {
	h := freshBoards(t, "")
	app := telatest.MountApp(t, App, telatest.URL("/"), telatest.Size(1000, 700))
	app.Click(telatest.ByRole("button", "New board"))
	app.ExpectText("Who are you?")
	app.Click(telatest.ByRole("button", "Join"))
	app.ExpectText("Write a name.")
	app.Fill(telatest.ByRole("textbox", "Name"), "Ana")
	app.Press("Enter")
	app.ExpectText("Online")
	id := app.URL()[len("/b/"):]

	ben := connect(t, id, "Ben")
	waitFor(t, "Ben is online", online(ben))
	app.ExpectText("Ben")
	app.Click(telatest.ByRole("button", "Add a note"))
	app.ExpectText("note A note by Ana")
	waitFor(t, "Ben has Ana's note", func() bool { return len(ben.Items()) == 1 })
	must(t, ben.Do(set(SetText, Item{ID: ben.Items()[0].ID, Text: "Ben was here"})))
	app.ExpectText("Ben was here")
	app.Click(telatest.ByRole("button", "Undo"))
	app.ExpectNoText("Ben was here")
	app.Click(telatest.ByRole("button", "Redo"))
	app.ExpectText("Ben was here")
	agree(t, h, id, ben)
}
