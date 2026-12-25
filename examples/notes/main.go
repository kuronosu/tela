// Command notes is a notes app with the desktop around it: native dialogs, a
// second window, a tray icon, settings, a global shortcut, one instance with
// deep links, drag and drop, the keyring, a SQLite library, sign-in and sync,
// Markdown, printing, and packages with updates.
//
// The window has a title bar of its own and three panes. The rail has the
// views, the folders, the #tags written in the notes and the account; choosing
// one shows an overview of cards; a card opens the note beside the list of the
// same filter. Its look is stone in the light scheme and graphite in the dark
// one, with one amber accent that Preferences can change.
//
// Where things are:
//
//   - The model, which knows nothing of the screen: model.go; preview.go (tasks
//     and links in Markdown); lock.go (notes encrypted with a key of the
//     keyring); store.go and library.go (the SQLite database).
//   - The states, and what can be done with each: notebook.go (the notes),
//     files.go, locks.go, and shell.go (the window, the tray, quitting).
//   - The views, which read them and call them: screen.go, which makes the
//     states, rail.go, list.go, editor.go, and prefs.go, the second window.
//     Where the user is: route.go.
//   - What comes from outside: drop.go and intake.go (files and text), link.go
//     and links.go (tela-notes: links, file types, one instance).
//   - An account and sync: account.go, sync.go, and demo.go, the server that
//     runs in the process when none is given (-server or NOTES_SERVER).
//   - Printing and PDF: print.go. The menu bar of macOS: appmenu.go. Updates:
//     updates.go.
//
// Notes are stored in the library as you type. The question when quitting is
// about files: whether to write the notes that changed since their last Save,
// or to leave them as drafts in the library.
//
// Run it from this folder with go run . (on a Mac, tela run ., because
// notifications, links and file types belong to an app bundle). Notes registers
// its links and its global shortcut only from a built program: go build -o
// notes . and run that one.
package main

import (
	"os"
	"strings"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	"github.com/kuronosu/tela/kit"
)

var theme = themeFor(accents[0].Name)

// App is the main window; `tela snapshot` and the tests read it too. main
// wraps it in desktop.PersistApp, which loads the saved placement from
// disk, so reading App itself touches nothing.
var App = kit.App(tela.App{
	Title: "Notes",
	AppID: "dev.telaui.notes",
	// The declaration, which tela package writes into the
	// packages; Run ignores it. The scheme and the file type are the ones
	// Notes registers itself at run time (link.go: notesScheme and
	// markdownType), so an install from a package already offers them.
	Publisher:   "Tela",
	Description: "Plain-text notes with folders, tags and locked notes",
	Category:    "Office",
	Schemes:     []string{"tela-notes"},
	FileTypes:   []tela.FileType{{Ext: ".md", MIME: "text/markdown", Description: "Markdown document"}},
	Services: tela.Services{
		Network:         true, // the update check (updates.go), in packaged builds
		Notifications:   true, // "Saved" (desktop.Notify)
		Secrets:         true, // the key of the locked notes (lock.go)
		GlobalShortcuts: true, // Quick note
	},
	Width:     960,
	Height:    640,
	MinWidth:  720,
	MinHeight: 400,
	// The title bar is the app's own; on macOS the OS keeps its traffic
	// lights over it (kit.TitleBar leaves room for them), elsewhere this is
	// Frameless.
	TitleBarOverlay: true,
	Icon:            appIcon(),
	Theme:           &theme,
	RootClass:       "overflow-hidden",
	// What closing the window and quitting the app do depends on state:
	// the screen answers them (tela.UseCloseRequest, UseQuitRequest).
	Root: Notes{},
})

// Previews are the screens, for `tela snapshot --preview "3 Preferences"
// --size 540x440 .` in this folder.
var Previews = tela.Previews{
	"1 Notes":       {Root: Notes{Preview: true}},
	"2 Overview":    {Root: Notes{Overview: true, Preview: true}},
	"3 Preferences": {Root: Preferences{}},
}

func main() {
	desktop.SetAppID(App.AppID) // before RegisterApp, which names the entry after it
	registerApp()
	autoRegister.Store(true) // register the tela-notes: scheme at start (never in tests or snapshots)
	app := App
	app.Root = Notes{Server: serverFromArgs()} // none: the demo server of the account panel
	tela.Main(desktop.SingleInstance(withAppearance(desktop.PersistApp(app))))
	closeStores() // writes what is still queued
}

// serverFromArgs reads the sync server: -server URL (or -server=URL, or
// NOTES_SERVER) and -client-id ID (NOTES_CLIENT_ID, "tela-notes" by default).
// The flags are taken out of os.Args, so that they are not mistaken for
// something to open (desktop.Launch reads the rest). The flag package would
// refuse the arguments the OS and the launchers add.
func serverFromArgs() serverInfo {
	info := serverInfo{URL: os.Getenv("NOTES_SERVER"), ClientID: os.Getenv("NOTES_CLIENT_ID")}
	rest := []string{os.Args[0]}
	for args := os.Args[1:]; len(args) > 0; args = args[1:] {
		name, value, hasValue := strings.Cut(strings.TrimLeft(args[0], "-"), "=")
		isFlag := strings.HasPrefix(args[0], "-") && (name == "server" || name == "client-id")
		if !isFlag {
			rest = append(rest, args[0])
			continue
		}
		if !hasValue && len(args) > 1 {
			value, args = args[1], args[1:]
		}
		if name == "server" {
			info.URL = value
		} else {
			info.ClientID = value
		}
	}
	os.Args = rest
	info.URL = strings.TrimRight(info.URL, "/")
	if info.ClientID == "" {
		info.ClientID = "tela-notes"
	}
	return info
}
