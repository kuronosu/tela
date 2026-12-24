package main

import (
	"errors"
	"fmt"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	"github.com/kuronosu/tela/kit"
)

// shell is the app on the desktop: its window and Preferences, the tray, the
// ways it starts and how it quits.
//
// A hidden window still builds and runs its effects (it only draws nothing), so
// the tray's handlers change the state as usual and its menu follows the window
// (notesTray).
type shell struct {
	book  notebook
	files files
	win   tela.WindowHandle
	toast kit.ToastHandle

	prefsOpen *tela.Value[bool]
	noTray    *tela.Value[bool]          // the desktop has none
	quick     *tela.Value[quickNoteInfo] // what the OS said of the global shortcut

	keepInTray bool // closing the window hides it
}

func useShell(book notebook, files files, prefs Prefs) shell {
	s := shell{
		book: book, files: files, win: tela.UseWindow(), toast: kit.UseToast(),
		prefsOpen: tela.UseValue(false), noTray: tela.UseValue(false), quick: tela.UseValue(quickNoteInfo{}),
		keepInTray: prefs.KeepInTray,
	}
	s.useSystem(prefs.RegisterLinks)
	return s
}

// useSystem has what the system asks of the app: launches, links, closing and
// quitting.
func (s shell) useSystem(wantLinks bool) {
	// Every start of the program is a launch: its own, and the ones that a
	// second process hands over before it exits (desktop.SingleInstance).
	// The window is raised by SingleInstance.
	desktop.UseLaunch(s.launched)
	// Notes makes itself the handler of tela-notes: links (never the default)
	// when it starts, and when the user turns the setting on again
	// (link.go).
	tela.UseEffectDo(func() { registerAtStart(wantLinks) }, wantLinks)
	// The app's tasks, in the jump list of the taskbar, the Dock menu or the
	// launcher's menu: "New note" starts Notes (or reaches the running one)
	// with the link that makes a note. Not in a snapshot, and a desktop that
	// has none says so with an error, which is no problem here.
	live := !s.win.IsZero()
	tela.UseEffectDo(func() {
		if live {
			go desktop.SetTasks([]desktop.Task{{Title: "New note", Args: []string{"tela-notes://new"}, Description: "Start a new note"}})
		}
	}, live)
	// Closing the main window: keep running in the tray, or quit after
	// asking. The screen answers the request itself (tela.UseCloseRequest),
	// since the answer depends on its state; before it mounts, closing
	// quits (no App.OnClose).
	tela.UseCloseRequest(func(e tela.CloseRequestEvent) {
		e.PreventDefault()
		if s.inTray() {
			e.Window.Hide()
			return
		}
		s.askAndQuit(e.Window)
	})
	// Quitting (Cmd+Q, the Dock's Quit, the app menu's Quit) quits for
	// real, also with "keep running in the tray" on, with the same
	// question. A hidden window is shown first, so that the question has a
	// window.
	tela.UseQuitRequest(func(e tela.QuitRequestEvent) {
		e.PreventDefault()
		if len(dirty(s.book.notes())) > 0 {
			s.showMain()
		}
		s.askAndQuit(s.win)
	})
}

// launched is a start of the program: files open as notes, and tela-notes:
// links make or show a note (link.go).
func (s shell) launched(l desktop.Launch) {
	// Started by the desktop at login, a program that keeps running in the
	// tray stays there: the window is not shown.
	if staysInTray(l, s.inTray()) {
		s.win.Hide()
	}
	if files := l.Files(); len(files) > 0 {
		s.files.openPaths(files, true)
	}
	for _, raw := range l.URLs() {
		k, err := parseLink(raw)
		switch {
		case errors.Is(err, errNotOurs):
		case err != nil:
			s.toast.Error("Could not open the link", kit.ToastDescription(err.Error()))
		case k.Action == "new":
			s.book.addText(k.Title, k.Text)
		default:
			s.book.follow(k.ID)
		}
	}
}

// inTray reports whether the app goes on in the tray with no window.
func (s shell) inTray() bool { return s.keepInTray && !s.noTray.Latest() }

// trayFailed is told that there is no tray: closing the window quits.
func (s shell) trayFailed() { s.noTray.Set(true) }

func (s shell) quickNoteStatus(e desktop.ShortcutStatusEvent) { s.quick.Set(infoOf(e)) }

func (s shell) closePrefs() { s.prefsOpen.Set(false) }

func (s shell) showMain() {
	s.win.Show()
	s.win.Focus()
}

func (s shell) showPrefs() {
	s.showMain()
	s.prefsOpen.Set(true)
}

// newNote makes one from outside the window: the tray, the global shortcut.
func (s shell) newNote() {
	s.showMain()
	s.book.newNote()
}

// toggleMain reads the window's state when it runs, so two quick clicks act on
// what the window is, not on what the last build saw.
func (s shell) toggleMain() {
	if st := s.win.State(); st.Hidden || st.Minimized {
		s.showMain()
	} else {
		s.win.Hide()
	}
}

// askAndQuit quits after asking about the notes that changed since they were
// saved. w is the window the question is a sheet of.
func (s shell) askAndQuit(w tela.WindowHandle) {
	unsaved := dirty(s.book.notes())
	if len(unsaved) == 0 {
		tela.Quit()
		return
	}
	text := fmt.Sprintf("Save %q to a file before quitting?", unsaved[0].Heading())
	if len(unsaved) > 1 {
		text = fmt.Sprintf("Save %q and %d more notes to files before quitting?", unsaved[0].Heading(), len(unsaved)-1)
	}
	err := desktop.ShowMessage(desktop.Message{
		Kind: desktop.MessageQuestion, Title: "Unsaved changes", Buttons: desktop.ButtonsYesNoCancel, Parent: w,
		Text: text + "\n\nIf you choose No, the changes stay in your library as drafts.",
	}, func(a desktop.Answer) {
		switch a {
		case desktop.AnswerYes:
			saveAll(unsaved, s.files.saveNote, func(ok bool) {
				if ok {
					tela.Quit()
				}
			})
		case desktop.AnswerNo:
			tela.Quit()
		}
		// Cancel keeps the app running.
	})
	if err != nil {
		tela.Quit() // no message box to ask with; the drafts are kept
	}
}

// staysInTray reports whether a launch leaves the window hidden: the desktop
// started the program at login (Launch.AtLogin, which only the start launch
// has) and it keeps running in the tray, where the user wants it until they
// ask for it. A start the user made shows the window.
func staysInTray(l desktop.Launch, keepInTray bool) bool { return l.AtLogin && keepInTray }
