package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	"github.com/kuronosu/tela/examples/notes/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/router"
)

// Notes is the whole app: the main window's content and, declared inside
// it, the tray icon and the Preferences window. Look is the platform whose
// conventions the app follows: the arrangement of the (plain) title bars,
// the Mica glass of Preferences on Windows and the Cmd key on macOS. The
// zero value is the platform the app runs on (Windows, GNOME or macOS), and
// the tests name one so the goldens match on every OS. Overview
// starts with no note open (a library that has never been used starts with
// the welcome note open).
type Notes struct {
	Look     kit.Variant
	Overview bool
	// Server is the server the notes sync with; the zero value runs the demo
	// server (demo.go) while the app runs.
	Server serverInfo
	// Preview shows the screen with the welcome notes of a library in memory,
	// which no file backs: what `tela snapshot` draws, since the folders it
	// would read are the developer's.
	Preview bool
}

func (n Notes) Build() tela.Node {
	// The Toaster is the context of kit.UseToast, for the errors.
	return kit.Toaster{Children: screen(n)}
}

// welcomeID is the welcome note, which a library of the first run opens.
const welcomeID = 1

// screen is the content of the main window: it opens the library off the UI
// thread (tela.UseAsync), and shows the workspace once it is read.
type screen struct {
	Look     kit.Variant
	Overview bool
	Server   serverInfo
	Preview  bool
}

func (s screen) Build() tela.Node {
	win := tela.UseWindow()
	preview := win.IsZero() || s.Preview
	// A first run has nothing to read, and shows at once (freshLibrary);
	// a library on disk is read off the UI thread.
	fresh := tela.UseOnce(func() *library { return freshLibrary(preview) })
	read := tela.UseAsync(func(ctx context.Context) (library, error) {
		if fresh != nil {
			return library{}, nil
		}
		l, err := loadLibrary(preview)
		if err == nil && ctx.Err() != nil {
			l.store.Close() // nobody will use it
		}
		return l, err
	})
	lib := read
	if fresh != nil {
		lib = tela.Async[library]{Data: *fresh}
	}
	bar := kit.TitleBar{Variant: kit.Plain, Look: s.Look, Class: "bg-sidebar",
		Leading: Span(Class("flex size-6 items-center justify-center rounded-md bg-primary text-primary-foreground"),
			Icon(icons.NotebookPen, Class("size-3.5"))),
		TitleContent: Span(Class("font-semibold tracking-tight"), Text("Notes"))}
	switch {
	case lib.Err != nil:
		return Div(Class("flex h-screen flex-col"), bar,
			Div(Class("flex min-h-0 flex-1 flex-col items-center justify-center gap-3 px-10 text-center"),
				H2(Class("text-lg font-semibold tracking-tight"), Text("Your notes could not be opened")),
				P(Class("max-w-md text-[0.8125rem] leading-5 text-muted-foreground"), Text(lib.Err.Error())),
				kit.Button{OnClick: lib.Reload, Text: "Try again"}))
	case lib.Data.store == nil:
		return Div(Class("flex h-screen flex-col"), bar,
			Div(Class("flex flex-1 items-center justify-center text-[0.8125rem] text-muted-foreground"), Text("Opening your notes…")))
	}
	// The place the app opens at: the note that was open, and on the first
	// run the welcome note (the overview in a preview of it).
	start := place{Filter: viewAll}
	switch {
	case lib.Data.data.Fresh && !s.Overview:
		start.ID = welcomeID
	case !lib.Data.data.Fresh:
		start.ID = lib.Data.data.Selected
	}
	return router.Router{Initial: start.String(), Children: workspace{Look: s.Look, Server: s.Server, Lib: lib.Data, Preview: s.Preview}}
}

// workspace is the library on the screen: the rail, the panes, the dialogs, and
// what the system shows of the app. It makes the states, and gives each part the
// ones it uses. It lives inside the router, which holds where the user is
// (route.go).
type workspace struct {
	Look    kit.Variant
	Server  serverInfo
	Lib     library
	Preview bool
}

func (s workspace) Build() tela.Node {
	here, prefs := placeOf(router.UseLocation()), usePrefs()
	useAppearance(prefs)
	book := useNotebook(s.Lib, here)
	files := useFiles(book, prefs.NotifyOnSave)
	locks := useLocks(book)
	shell := useShell(book, files, prefs)
	drop := useDrop(files.dropped)
	open, hasOpen := find(book.seen(), here.ID)

	return quickNoteCtx.Provider(shell.quick.Get(), Div(Class("flex h-screen flex-col"), shortcuts(book, files, shell), drop.Props,
		// The global shortcut that makes a note from any application, and
		// raises the window to show it.
		If(prefs.QuickNote, tela.Component(desktop.GlobalShortcut{
			ID: quickNoteID, Keys: quickNoteKeys, Description: "Make a note in Notes",
			OnPress: shell.newNote, OnStatus: shell.quickNoteStatus,
		})),
		lockGuard{locks},
		// The app's menu bar, where the platform has one (appmenu.go).
		appMenu{Book: book, Files: files, Shell: shell, HasNote: hasOpen},
		notesTray{shell},
		deleteDialog{book},
		trashDialogs{locks},
		preferencesWindow{Shell: shell, Look: s.Look},
		kit.TitleBar{
			Variant: kit.Plain,
			Look:    s.Look,
			Class:   "bg-sidebar",
			Leading: Span(Class("flex size-6 items-center justify-center rounded-md bg-primary text-primary-foreground"),
				Icon(icons.NotebookPen, Class("size-3.5"))),
			TitleContent: Span(Class("font-semibold tracking-tight"), Text("Notes")),
			Trailing: Fragment(
				tool("Open", icons.FolderOpen, files.openFile),
				saveTool(hasOpen && open.Locked, files.save),
			),
		},
		// Narrower than 45 rem (the window's smallest width, or a small one
		// with large text) the panes are one over the other, and scroll.
		Div(Class("flex min-h-0 flex-1 max-[45rem]:flex-col max-[45rem]:overflow-y-auto"),
			Rail{Book: book, Filter: here.Filter, OnPrefs: shell.showPrefs,
				Account: account{Book: book, Server: s.Server, Preview: s.Preview},
				Notice:  If(updatesOn(), updateCheck{})},
			Div(Class("relative flex min-w-0 flex-1 rounded-ss-xl border-s border-t border-border bg-background max-[45rem]:flex-none max-[45rem]:flex-col max-[45rem]:rounded-none max-[45rem]:border-s-0"),
				panes{Book: book, Files: files, Locks: locks, Here: here, Prefs: prefs},
				If(drop.Over, dropOverlay{})),
		),
	))
}

// shortcuts are the keys of the window. On macOS most of them are items of the
// menu bar, which take them first (appmenu.go).
func shortcuts(book notebook, files files, shell shell) tela.Prop {
	return OnKeyDown(func(e tela.KeyboardEvent) {
		if !e.CmdOrCtrl() || e.Alt {
			return
		}
		key := strings.ToLower(string(e.Key))
		if e.Shift {
			key = "shift+" + key
		}
		switch key {
		case "shift+e":
			files.export(book.here.ID)
		case "shift+d":
			// Not Delete or Ctrl+Backspace, which edit the text of the field
			// that has the focus.
			book.deleteOpen()
		case "p":
			files.print(book.here.ID)
		case "s":
			files.save()
		case "o":
			files.openFile()
		case "n":
			book.newNote()
		case ",":
			shell.showPrefs()
		case "w":
			// As the window's close button does: it hides the window with
			// "keep running in the tray" on, and else asks and quits.
			shell.win.Close()
		case "1", "2", "3":
			book.choose([]filter{viewAll, viewPinned, viewUnsaved}[key[0]-'1'])
		default:
			return
		}
		e.PreventDefault()
	})
}

// panes are two routes: a note, with the list of its filter beside it, and
// everything else, the overview. The screen a navigation leaves exits through
// Presence (router.Routes).
type panes struct {
	Book  notebook
	Files files
	Locks locks
	Here  place
	Prefs Prefs
}

func (p panes) Build() tela.Node {
	view, setView := desktop.UseSetting(keyEditorView, viewEdit)
	all, query, keys := p.Book.seen(), p.Book.query.Get(), p.Locks.keys.Get()
	shown := visible(all, p.Here.Filter, query)

	card := Card{Book: p.Book, Files: p.Files, Locks: p.Locks, Keys: keys} // what every card has
	overview := tela.Node(Overview{Filter: p.Here.Filter, Query: query, Notes: shown, Card: card})
	note := overview
	if n, ok := find(all, p.Here.ID); ok {
		note = Fragment(
			List{Filter: p.Here.Filter, Query: query, Notes: shown, Current: n.ID, Previews: p.Prefs.ShowPreviews, Card: card},
			// The editor is new for a note that is unlocked or locked, so
			// its fields start in the right place.
			tela.WithKey(Editor{Book: p.Book, Files: p.Files, Locks: p.Locks, Note: n, Prefs: p.Prefs, Folders: folders(all), Keys: keys, View: view, OnView: setView.Set},
				editorKey{n.ID, n.Hidden()}),
		)
	}
	return router.Routes(
		router.Route{Path: "/notes/:id", Element: note},
		router.Route{Path: "*", Element: overview},
	)
}

// account is the sign-in and the sync of the library (account.go).
type account struct {
	Book    notebook
	Server  serverInfo
	Preview bool
}

func (a account) Build() tela.Node {
	st := a.Book.lib.Get()
	return accountPanel{
		Server: a.Server, Edits: st.Edits, Pending: pending(st.Notes, st.Tombs),
		Snapshot: a.Book.snapshot, Apply: a.Book.synced, Preview: a.Preview,
	}
}

// deleteDialog asks before deleting a note that has something to lose.
type deleteDialog struct{ book notebook }

func (x deleteDialog) Build() tela.Node {
	id := x.book.deleting.Get()
	n, _ := find(x.book.seen(), id)
	return kit.AlertDialog{
		Open: new(id != 0), OnOpenChange: func(open bool) {
			if !open {
				x.book.keep()
			}
		},
		Title:       fmt.Sprintf("Delete %q?", n.Heading()),
		Description: deleteWarning(n),
		Cancel:      "Keep", Action: "Delete", Destructive: true,
		OnAction: func() { x.book.deleteNote(n) },
	}
}

// trashDialogs come after locking a note that had a file: move the file to the
// Trash? Only on the user's word, and never deleting it. On a desktop that
// cannot move it, the other one says where the file is.
type trashDialogs struct{ locks locks }

func (x trashDialogs) Build() tela.Node {
	l := x.locks
	offer, noTrash := l.trash.Get(), l.noTrash.Get()
	onOpenChange := func(open bool) {
		if !open {
			l.keepFile()
		}
	}
	return Fragment(
		kit.AlertDialog{
			Open: new(offer.Path != "" && !noTrash), OnOpenChange: onOpenChange,
			Title:       "Move the file to the Trash?",
			Description: offer.question(),
			Cancel:      "Keep file", Action: "Move to Trash", Destructive: true,
			OnAction: func() { l.trashFile(offer) },
		},
		kit.Dialog{
			Open: new(offer.Path != "" && noTrash), OnOpenChange: onOpenChange,
			Title:       "The file still holds the text",
			Description: offer.notice(),
			HideClose:   true,
			Footer: Div(Class("flex justify-end"),
				kit.Button{Text: "OK", OnClick: l.keepFile}),
		},
	)
}

// preferencesWindow is the second window, which exists while it is open
// (prefs.go).
type preferencesWindow struct {
	Shell shell
	Look  kit.Variant
}

func (w preferencesWindow) Build() tela.Node {
	if !w.Shell.prefsOpen.Get() {
		return nil
	}
	return desktop.SavedWindow{
		Key: "preferences",
		Window: tela.Window{
			Title: "Preferences", Width: 540, Height: 440, MinWidth: 460, MinHeight: 340,
			Icon: appIcon(),
			// On Windows 11 the window is Mica: the root keeps 60% of
			// its background so the material shows through (a root
			// with no background would leave a white window where
			// Mica is missing: Windows 10). Elsewhere the backdrop is
			// ignored and the root is opaque.
			Backdrop:  tela.BackdropMica,
			RootClass: glass(w.Look, "bg-background", "bg-background/60") + " text-foreground",
			OnClose:   w.Shell.closePrefs,
			Root:      Preferences{Look: w.Look},
		},
	}
}

// editorKey is the key of the editor: a note, and whether its content is
// hidden by a lock.
type editorKey struct {
	ID     int
	Hidden bool
}

// lockGuard locks the notes again when the window is hidden (to the tray):
// the content of an unlocked note does not stay in memory for as long as
// the app runs in the background. It is a component of its own so that only
// it builds again when the window's state changes.
type lockGuard struct{ locks locks }

func (g lockGuard) Build() tela.Node {
	hidden := tela.UseWindow().State().Hidden
	tela.UseEffectDo(func() {
		if hidden {
			g.locks.lockAll()
		}
	}, hidden)
	return nil
}

// deleteWarning is what the delete dialog says about a note: its file stays
// on disk, and its changes are lost.
func deleteWarning(n Note) string {
	var parts []string
	if n.Path != "" {
		parts = append(parts, "The file "+n.Path+" is not deleted: only the note leaves your library.")
	}
	if n.Dirty() {
		parts = append(parts, "Its changes, which are not saved to a file, are lost.")
	}
	return strings.Join(parts, " ")
}

// notesTray is the tray icon. A click toggles the main window, and the
// menu's second item follows it: "Show Notes" while the window is hidden
// or minimized, "Hide Notes" while it is shown. It is a component of its
// own so that only it builds again when the window's state changes (the
// state includes the focus, which changes often).
type notesTray struct{ shell shell }

func (t notesTray) Build() tela.Node {
	st := tela.UseWindow().State()
	toggle := "Hide Notes"
	if st.Hidden || st.Minimized {
		toggle = "Show Notes"
	}
	return desktop.Tray{
		Icon: appIcon(), Tooltip: "Notes",
		OnClick: t.shell.toggleMain,
		OnError: func(error) { t.shell.trayFailed() },
		Menu: []desktop.MenuItem{
			{Label: "New note", OnSelect: t.shell.newNote},
			{Label: toggle, OnSelect: t.shell.toggleMain},
			{Label: "Preferences…", OnSelect: t.shell.showPrefs},
			{Separator: true},
			{Label: "Quit", OnSelect: tela.Quit},
		},
	}
}

// saveTool is the Save button of the title bar. While a locked note is open
// it is off, and its tooltip says why: like the lock button without a
// keyring, it is disabled for assistive technologies but not inert, so the
// tooltip still opens.
func saveTool(locked bool, onClick func()) tela.Node {
	if !locked {
		return tool("Save", icons.Save, onClick)
	}
	return kit.Tooltip{
		Trigger: kit.Button{Variant: kit.Ghost, Size: kit.IconSm, Icon: icons.Save, AriaLabel: "Save",
			Props: AriaDisabled(true), Class: "opacity-50"},
		Text:      lockedSaveTitle + " " + lockedSaveHint,
		Placement: "bottom",
	}
}

// tool is an icon button of the title bar with a tooltip.
func tool(label string, icon tela.Icon, onClick func()) tela.Node {
	return kit.Tooltip{
		Trigger: kit.Button{Variant: kit.Ghost, Size: kit.IconSm, Icon: icon, AriaLabel: label, OnClick: onClick},
		Text:    label, Placement: "bottom",
	}
}
