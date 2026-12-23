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
// A screen shows it with a hook, [UseQuery] or [UseMutation], and anything else
// calls it: notes, err := ListNotes.Call(ctx, Filter{}).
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
// [ListenAndServe], or [Handler] for a server of your own, serves the functions
// and what "tela build -web" wrote ([Site]). It is safe before it is configured:
// other origins, oversized requests, panics and slow clients are taken care of.
// Who may call what is the app's to say, with [Sessions] and [Use].
//
// # Tests
//
// A function whose handler the test has just works. [WithFakes] answers in
// place of a server, for one app, so that parallel tests do not meet.
package web
