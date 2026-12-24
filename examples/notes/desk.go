package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/router"
)

// desk is the state of the main window and what the app does with it. The
// model (model.go, sync.go) knows the rules of the notes, the desk keeps them
// and talks with the store, the system and the user, and the views (screen.go)
// read its Values and call its methods. What it does with files is in files.go,
// and with locked notes in locks.go.
//
// The methods run on the UI thread and read with Latest, which has the changes
// that are on their way; a build reads with Get.
type desk struct {
	store *store
	lib   *tela.Value[libState]
	query *tela.Value[string] // the search
	// confirming is the note the delete dialog asks about (0: none).
	confirming *tela.Value[int]
	prefsOpen  *tela.Value[bool]
	trayOK     *tela.Value[bool]
	// quick is what the OS said about the global shortcut, for Preferences.
	quick *tela.Value[quickNoteInfo]

	// The locked notes: vault holds the key and the content of the notes that
	// are unlocked, and unlocked counts its changes, for the builds that show
	// them (seen).
	vault    *vault
	unlocked *tela.Value[int]
	keys     *tela.Value[keyring]
	// trash is the file of a note that was just locked, which a dialog offers
	// to move to the Trash (zero: no dialog). noTrash is true once the desktop
	// said it cannot move a file there (ErrUnsupported): the dialog then only
	// says where the file is.
	trash   *tela.Value[trashOffer]
	noTrash *tela.Value[bool]

	// issued is the last ID that was given to a note (newID).
	issued int

	win   tela.WindowHandle
	toast kit.ToastHandle

	// Of the last build, for the methods. A build that shows one of them gets
	// it as a prop: nothing builds again when a field changes.
	nav   router.Navigator
	here  place
	prefs Prefs
}

// useDesk makes the desk of a library for the component that calls it, which
// tells it where the user is and what they prefer.
func useDesk(from library, here place, prefs Prefs) *desk {
	mod := useCmdName()
	lib := tela.UseValue(tela.UseOnce(func() libState {
		ns := from.data.Notes
		if from.data.Fresh { // the first run has the welcome notes
			ns = withSyncFields(welcomeNotes(now(), mod), now())
		}
		return libState{Notes: ns, Tombs: from.data.Tombs}
	}))
	query, confirming := tela.UseValue(""), tela.UseValue(0)
	prefsOpen, trayOK, quick := tela.UseValue(false), tela.UseValue(true), tela.UseValue(quickNoteInfo{})
	unlocked, keys := tela.UseValue(0), tela.UseValue(keyring{})
	trash, noTrash := tela.UseValue(trashOffer{}), tela.UseValue(false)
	win, toast, nav := tela.UseWindow(), kit.UseToast(), router.UseNavigate()
	d := tela.UseOnce(func() *desk {
		return &desk{
			store: from.store, lib: lib, query: query, confirming: confirming,
			prefsOpen: prefsOpen, trayOK: trayOK, quick: quick,
			vault: &vault{}, unlocked: unlocked, keys: keys, trash: trash, noTrash: noTrash,
		}
	})
	d.win, d.toast, d.nav, d.here, d.prefs = win, toast, nav, here, prefs

	d.useStore(from.data)
	d.useSystem()
	return d
}

// useStore writes the library when it changes, and closes it at the end.
func (d *desk) useStore(read loaded) {
	// The store writes what changed a moment after it changed, off the UI
	// thread (store.go): the library, and the note that is open.
	st, selected := d.lib.Get(), d.here.ID
	tela.UseEffectDo(func() {
		if st.Rev == 0 && selected == read.Selected && !read.Fresh {
			return // what was just read
		}
		d.store.Put(snapshot{Notes: st.Notes, Tombs: st.Tombs, Selected: selected})
	}, st.Rev, selected)

	tela.UseMount(func() func() {
		// A library of an earlier build may hold a locked note with the
		// path of its file in the clear: drop it (lock.go).
		if _, found := detachLocked(d.stored()); found {
			d.change(func(ns []Note) []Note {
				out, _ := detachLocked(ns)
				return out
			})
		}
		if read.Corrupt {
			d.toast.Error("Your notes could not be read",
				kit.ToastDescription("The unreadable file was kept next to the library, with .corrupt added to its name."))
		}
		// A write that fails is told once the UI thread has it; the next
		// change tries again with everything that was not written.
		d.store.OnError(func(err error) {
			tela.Post(func() {
				d.toast.Error("Your notes could not be saved", kit.ToastDescription(err.Error()))
			})
		})
		return func() {
			d.store.OnError(nil)
			d.store.Close() // writes what is queued
		}
	})
}

// useSystem has what the system asks of the app: launches, links, closing and
// quitting.
func (d *desk) useSystem() {
	// Every start of the program is a launch: its own, and the ones that a
	// second process hands over before it exits (desktop.SingleInstance).
	// The window is raised by SingleInstance.
	desktop.UseLaunch(d.launched)
	// Notes makes itself the handler of tela-notes: links (never the default)
	// when it starts, and when the user turns the setting on again
	// (link.go).
	wantLinks := d.prefs.RegisterLinks
	tela.UseEffectDo(func() { registerAtStart(wantLinks) }, wantLinks)
	// The app's tasks, in the jump list of the taskbar, the Dock menu or the
	// launcher's menu: "New note" starts Notes (or reaches the running one)
	// with the link that makes a note. Not in a snapshot, and a desktop that
	// has none says so with an error, which is no problem here.
	live := !d.win.IsZero()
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
		if d.prefs.KeepInTray && d.trayOK.Latest() {
			e.Window.Hide()
			return
		}
		d.askAndQuit(e.Window)
	})
	// Quitting (Cmd+Q, the Dock's Quit, the app menu's Quit) quits for
	// real, also with "keep running in the tray" on, with the same
	// question. A hidden window is shown first, so that the question has a
	// window.
	tela.UseQuitRequest(func(e tela.QuitRequestEvent) {
		e.PreventDefault()
		if len(dirty(d.notes())) > 0 {
			d.showMain()
		}
		d.askAndQuit(d.win)
	})
}

// --- Reading ---------------------------------------------------------

// seen returns the notes as the screen shows them, with the content of the
// ones that are unlocked, and subscribes the component that builds.
func (d *desk) seen() []Note {
	d.unlocked.Get()
	return d.vault.views(d.lib.Get().Notes)
}

// notes is seen for the methods.
func (d *desk) notes() []Note { return d.vault.views(d.stored()) }

// stored returns the notes as the library has them: the content of a locked
// one is sealed, unlocked or not.
func (d *desk) stored() []Note { return d.lib.Latest().Notes }

// openNote returns the note that is open.
func (d *desk) openNote() (Note, bool) { return find(d.notes(), d.here.ID) }

// --- Going to a note -------------------------------------------------

// choose shows the overview of a filter: no note is open.
func (d *desk) choose(f filter) { d.nav.To(place{f, 0}.String()) }

// selectNote opens a note of the list.
func (d *desk) selectNote(id int) { d.nav.To(place{d.here.Filter, id}.String()) }

// reveal opens a note, and when the list would not have it (a filter or a
// search that does not match it) goes back to all the notes.
func (d *desk) reveal(n Note) {
	f := d.here.Filter
	if !f.Match(n) || !matchesQuery(n, d.query.Latest()) {
		f = viewAll
		d.query.Set("")
	}
	d.nav.To(place{f, n.ID}.String())
}

// follow opens the note with an ID that came in a link.
func (d *desk) follow(id int) {
	if n, ok := find(d.notes(), id); ok {
		d.reveal(n)
		return
	}
	d.noNote(fmt.Sprint(id))
}

func (d *desk) noNote(ref string) {
	d.toast.Error("There is no note "+ref, kit.ToastDescription("The link is for a note that is not in this library."))
}

// openLink follows a link of the preview: another note (by its number or its
// title, "notes:3" or "3"), a tela-notes: link, or else the web page or file
// the link names, in the system's application.
func (d *desk) openLink(href string) {
	if ref := noteRef(href); ref != "" {
		if n, ok := findRef(d.notes(), ref); ok {
			d.reveal(n)
		} else {
			d.noNote(ref)
		}
		return
	}
	if k, err := parseLink(href); err == nil && k.Action == "open" {
		d.follow(k.ID)
		return
	}
	if err := tela.OpenURL(href); err != nil {
		d.toast.Error("Could not open the link", kit.ToastDescription(err.Error()))
	}
}

// copyLink puts the link of a note on the clipboard.
func (d *desk) copyLink(id int) {
	if err := desktop.WriteClipboardText(fmt.Sprintf("tela-notes://open?id=%d", id)); err != nil {
		d.toast.Error("Could not copy the link", kit.ToastDescription(err.Error()))
		return
	}
	d.toast.Show("Link copied")
}

// launched is a start of the program: files open as notes, and tela-notes:
// links make or show a note (link.go).
func (d *desk) launched(l desktop.Launch) {
	// Started by the desktop at login, a program that keeps running in the
	// tray stays there: the window is not shown.
	if staysInTray(l, d.prefs.KeepInTray && d.trayOK.Latest()) {
		d.win.Hide()
	}
	if files := l.Files(); len(files) > 0 {
		d.openPaths(files, true)
	}
	for _, raw := range l.URLs() {
		k, err := parseLink(raw)
		switch {
		case errors.Is(err, errNotOurs):
		case err != nil:
			d.toast.Error("Could not open the link", kit.ToastDescription(err.Error()))
		case k.Action == "new":
			d.addText(k.Title, k.Text)
		default:
			d.follow(k.ID)
		}
	}
}

// --- Changing notes --------------------------------------------------

// change is an edit of the user: f takes the notes to the notes, and the sync
// fields follow (track). Rev counts every change, which the store follows;
// Edits counts the ones the server has to learn of.
//
// It sets what it computed from Latest: track makes identifiers, so it runs
// once, while the function of an Update can run again. Nothing changes the
// library in between, as only the UI thread does.
func (d *desk) change(f func([]Note) []Note) {
	st := d.lib.Latest()
	st.Notes, st.Tombs = track(st.Notes, f(st.Notes), st.Tombs, now())
	st.Rev++
	if pending(st.Notes, st.Tombs) > 0 {
		st.Edits++
	}
	d.lib.Set(st)
}

// synced puts the outcome of a sync in the library (applySync): not an edit,
// so no sync follows it.
func (d *desk) synced(res syncResult) { d.lib.Set(applySync(d.lib.Latest(), res, d.newID)) }

// snapshot returns the library as it is now, for a sync to read.
func (d *desk) snapshot() snapshot {
	st := d.lib.Latest()
	return snapshot{Notes: st.Notes, Tombs: st.Tombs}
}

// newID is an ID that no note has, nor any that was given before it and is
// still on its way into the library.
func (d *desk) newID() int {
	d.issued = max(nextID(d.stored()), d.issued+1)
	return d.issued
}

// inPlace is a note without an ID for the place the user is in: in the folder,
// or pinned, that the rail has chosen.
func (d *desk) inPlace() Note {
	n := Note{Modified: now()}
	switch f := d.here.Filter; {
	case f.Kind == kindFolder:
		n.Folder = f.Name
	case f == viewPinned:
		n.Pinned = true
	}
	return n
}

func (d *desk) newNote() { d.addText("", "") }

// addText makes a note of text, that came from outside (dropped, or in a link)
// or is still to be typed: it is not in a file.
func (d *desk) addText(title, text string) {
	n := d.inPlace()
	n.ID, n.Title, n.Text = d.newID(), title, text
	d.change(func(ns []Note) []Note { return append(slices.Clone(ns), n) })
	d.reveal(n)
}

// patch changes the content of a note (its Title, Text and Saved). A locked
// note that is unlocked is changed in the vault and sealed again for the
// library; touch dates the change now.
func (d *desk) patch(id int, touch bool, f func(*Note)) {
	if d.vault.isOpen(id) {
		sealed, err := d.vault.change(id, f)
		if err != nil {
			d.toast.Error("Could not encrypt the note", kit.ToastDescription(err.Error()))
			return
		}
		at := now()
		d.change(func(ns []Note) []Note {
			return edit(ns, id, func(n *Note) {
				n.Sealed = sealed
				if touch {
					n.Modified = at
				}
			})
		})
		d.vaultChanged()
		return
	}
	if n, ok := find(d.stored(), id); ok && n.Locked {
		return // locked: there is no content to change
	}
	if touch {
		d.change(func(ns []Note) []Note { return editContent(ns, id, f) })
	} else {
		d.change(func(ns []Note) []Note { return edit(ns, id, f) })
	}
}

func (d *desk) setTitle(id int, title string) { d.patch(id, true, func(n *Note) { n.Title = title }) }
func (d *desk) setText(id int, text string)   { d.patch(id, true, func(n *Note) { n.Text = text }) }

func (d *desk) setFolder(id int, name string) {
	d.change(func(ns []Note) []Note {
		name := folderNamed(ns, name)
		return edit(ns, id, func(n *Note) { n.Folder = name })
	})
}

func (d *desk) togglePin(id int) {
	d.change(func(ns []Note) []Note { return edit(ns, id, func(n *Note) { n.Pinned = !n.Pinned }) })
}

// askDelete deletes a note at once, unless it has changes that are not in a
// file or it is tied to one: then the dialog asks first.
func (d *desk) askDelete(id int) {
	n, ok := find(d.notes(), id)
	switch {
	case !ok:
	case n.Dirty() || n.Path != "":
		d.confirming.Set(id)
	default:
		d.deleteNote(n)
	}
}

func (d *desk) deleteOpen() { d.askDelete(d.here.ID) }

// deleteNote removes a note from the library, selects the next one of the list
// (or the one before it, or none: the overview) when it was the open one, and
// offers to undo it in a toast.
func (d *desk) deleteNote(n Note) {
	name, list := n.Heading(), d.here.Filter
	if stored, ok := find(d.stored(), n.ID); ok {
		n = stored // the locked form: an undo never brings the content back in the clear
	}
	shown := visible(d.notes(), list, d.query.Latest())
	d.vault.lock(n.ID)
	wasOpen := n.ID == d.here.ID
	if wasOpen {
		// The deleted note's place in the history is the next one's (0, the
		// overview, when there is none).
		next, _ := neighbor(shown, n.ID)
		d.nav.Replace(place{list, next.ID}.String())
	}
	d.change(func(ns []Note) []Note { return without(ns, n.ID) })
	d.toast.Show("Deleted "+name, kit.ToastAction("Undo", func() {
		d.change(func(ns []Note) []Note { return append(slices.Clone(ns), n) })
		if wasOpen {
			d.nav.To(place{list, n.ID}.String())
		}
	}))
}

// --- The window ------------------------------------------------------
//
// A hidden window still builds and runs its effects (it only draws nothing), so
// the tray's handlers change the state as usual and its menu follows the window
// (notesTray).

func (d *desk) showMain() {
	d.win.Show()
	d.win.Focus()
}

func (d *desk) showPrefs() {
	d.showMain()
	d.prefsOpen.Set(true)
}

// showNew is newNote from outside the window: the tray, the global shortcut.
func (d *desk) showNew() {
	d.showMain()
	d.newNote()
}

// toggleMain reads the window's state when it runs, so two quick clicks act on
// what the window is, not on what the last build saw.
func (d *desk) toggleMain() {
	if st := d.win.State(); st.Hidden || st.Minimized {
		d.showMain()
	} else {
		d.win.Hide()
	}
}

// askAndQuit quits after asking about the notes that changed since they were
// saved. w is the window the question is a sheet of.
func (d *desk) askAndQuit(w tela.WindowHandle) {
	unsaved := dirty(d.notes())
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
			saveAll(unsaved, d.saveNote, func(ok bool) {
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

// dropped is a drop of files or text on the window (drop.go).
func (d *desk) dropped(dt *tela.DataTransfer) {
	if files := dt.Files(); len(files) > 0 {
		d.openPaths(files, false)
	} else if text := dt.Text(); strings.TrimSpace(text) != "" {
		d.addText("", text)
	}
}
