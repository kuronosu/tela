// Package web makes one app out of a client and a server: functions that the
// screens call and the server runs, the hooks that show their answers, and the
// server of the app itself.
//
// A function is declared once, in a file that both sides have:
//
//	// notes.go
//	var ListNotes = web.Query[Filter, []Note]("notes.list")    // reads
//	var AddNote = web.Mutation[NewNote, Note]("notes.add")     // changes something
//	var NoteChanges = web.Stream[web.None, Change]("notes.changes") // goes on
//	var Cursors = web.Socket[NoteID, Point, Cursor]("notes.cursors") // goes on, both ways
//
// and answered in one that the browser's program does not have, so that neither
// the code nor what it imports is in it:
//
//	//go:build !js
//
//	// notes_server.go
//	func init() {
//	    ListNotes.Handle(func(ctx context.Context, f Filter) ([]Note, error) {
//	        return db.Notes(ctx, f.Folder)
//	    })
//	}
//
// A screen shows it with a hook, [UseQuery], [UseMutation] or [UseStream], and
// anything else calls it: notes, err := ListNotes(ctx, Filter{}).
//
// # Where a call goes
//
//   - In a browser, to the server the page came from.
//   - In a program that has the handler, straight to it, with no server between:
//     a desktop app with its own backend, a test.
//   - After [SetServer], to that server: a desktop client.
//
// The screens do not know which. A value goes through the same encoding on every
// way, so what works in one works in all: JSON, with the struct tags and rules of
// encoding/json, exported fields only. So do errors: one that a handler makes
// with [Errorf] arrives whole, and any other as [Internal], with its text in the
// server's log and not in the answer.
//
// # The server
//
// All of it is one package main, whose main function calls [Main]: the app in a
// browser, the server in the program that "tela build -web" makes, and else a
// window. "tela dev -web" runs both sides, and "tela new -template web" makes a
// small one. [Handler] is the server for a program of your own.
//
// It is safe before it is configured ([Configure]): other origins, oversized
// requests, panics and slow clients are taken care of. Who may call what is the
// app's to say, with [Sessions] and [Use].
//
// # Pages
//
// The server makes the page of each address as HTML ([Pages]), with the answers
// of its UseQuery calls. The program starts with those answers, without asking
// again, and a page that needs no program is sent without one: a form of
// [SubmitTo] does not. [Head] says what a page is: its title, its status, how long
// it may be kept.
//
// # Tests
//
// A function whose handler the test has just works. [WithFakes] answers in
// place of a server, for one app, so that parallel tests do not meet, and
// telatest.OpenPage asks a Handler for a page.
package web
