package main

import (
	"fmt"
	"slices"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/router"
)

// notebook is the state of the notes: what they are, which ones show, and what
// can be done with them. The rules are in the model (model.go, sync.go); the
// notebook keeps the notes, writes them to the store and tells the user.
//
// Files, locks and the window are states of their own, made on this one:
// files.go, locks.go and shell.go.
type notebook struct {
	store *store
	lib   *tela.Value[libState]
	query *tela.Value[string] // the search
	// deleting is the note the delete dialog asks about (0: none).
	deleting *tela.Value[int]

	// vault holds the key and the content of the locked notes that are
	// unlocked (lock.go), and unlocked counts its changes, for the builds that
	// show them (seen).
	vault    *vault
	unlocked *tela.Value[int]

	issued *tela.Ref[int] // the last ID that was given to a note (newID)

	here  place // where the user is
	nav   router.Navigator
	toast kit.ToastHandle
}

// useNotebook opens the library that was read, at a place of the app.
func useNotebook(from library, here place) notebook {
	mod := useCmdName()
	b := notebook{
		store: from.store,
		lib: tela.UseValue(tela.UseOnce(func() libState {
			ns := from.data.Notes
			if from.data.Fresh { // the first run has the welcome notes
				ns = withSyncFields(welcomeNotes(now(), mod), now())
			}
			return libState{Notes: ns, Tombs: from.data.Tombs}
		})),
		query:    tela.UseValue(""),
		deleting: tela.UseValue(0),
		vault:    tela.UseOnce(func() *vault { return &vault{} }),
		unlocked: tela.UseValue(0),
		issued:   tela.UseRef(0),
		here:     here,
		nav:      router.UseNavigate(),
		toast:    kit.UseToast(),
	}
	b.useStore(from.data)
	return b
}

// useStore writes the library when it changes, and closes it at the end.
func (b notebook) useStore(read loaded) {
	// The store writes what changed a moment after it changed, off the UI
	// thread (store.go): the library, and the note that is open.
	st, selected := b.lib.Get(), b.here.ID
	tela.UseEffectDo(func() {
		if st.Rev == 0 && selected == read.Selected && !read.Fresh {
			return // what was just read
		}
		b.store.Put(snapshot{Notes: st.Notes, Tombs: st.Tombs, Selected: selected})
	}, st.Rev, selected)

	tela.UseMount(func() func() {
		// A library of an earlier build may hold a locked note with the
		// path of its file in the clear: drop it (lock.go).
		if _, found := detachLocked(b.stored()); found {
			b.change(func(ns []Note) []Note {
				out, _ := detachLocked(ns)
				return out
			})
		}
		if read.Corrupt {
			b.toast.Error("Your notes could not be read",
				kit.ToastDescription("The unreadable file was kept next to the library, with .corrupt added to its name."))
		}
		// A write that fails is told once the UI thread has it; the next
		// change tries again with everything that was not written.
		b.store.OnError(func(err error) {
			tela.Post(func() {
				b.toast.Error("Your notes could not be saved", kit.ToastDescription(err.Error()))
			})
		})
		return func() {
			b.store.OnError(nil)
			b.store.Close() // writes what is queued
		}
	})
}

// --- Reading: seen in a build, the others in an action -------------------

// seen returns the notes as the screen shows them, with the content of the
// ones that are unlocked, and subscribes the component that builds.
func (b notebook) seen() []Note {
	b.unlocked.Get()
	return b.vault.views(b.lib.Get().Notes)
}

// notes is seen for the methods.
func (b notebook) notes() []Note { return b.vault.views(b.stored()) }

// stored returns the notes as the library has them: the content of a locked
// one is sealed, unlocked or not.
func (b notebook) stored() []Note { return b.lib.Latest().Notes }

// openNote returns the note that is open.
func (b notebook) openNote() (Note, bool) { return find(b.notes(), b.here.ID) }

// --- Going to a note -------------------------------------------------

// choose shows the overview of a filter: no note is open.
func (b notebook) choose(f filter) { b.nav.To(place{f, 0}.String()) }

// selectNote opens a note of the list.
func (b notebook) selectNote(id int) { b.nav.To(place{b.here.Filter, id}.String()) }

// reveal opens a note, and when the list would not have it (a filter or a
// search that does not match it) goes back to all the notes.
func (b notebook) reveal(n Note) {
	f := b.here.Filter
	if !f.Match(n) || !matchesQuery(n, b.query.Latest()) {
		f = viewAll
		b.query.Set("")
	}
	b.nav.To(place{f, n.ID}.String())
}

// follow opens the note with an ID that came in a link.
func (b notebook) follow(id int) {
	if n, ok := find(b.notes(), id); ok {
		b.reveal(n)
		return
	}
	b.noNote(fmt.Sprint(id))
}

func (b notebook) noNote(ref string) {
	b.toast.Error("There is no note "+ref, kit.ToastDescription("The link is for a note that is not in this library."))
}

// openLink follows a link of the preview: another note (by its number or its
// title, "notes:3" or "3"), a tela-notes: link, or else the web page or file
// the link names, in the system's application.
func (b notebook) openLink(href string) {
	if ref := noteRef(href); ref != "" {
		if n, ok := findRef(b.notes(), ref); ok {
			b.reveal(n)
		} else {
			b.noNote(ref)
		}
		return
	}
	if k, err := parseLink(href); err == nil && k.Action == "open" {
		b.follow(k.ID)
		return
	}
	if err := tela.OpenURL(href); err != nil {
		b.toast.Error("Could not open the link", kit.ToastDescription(err.Error()))
	}
}

// copyLink puts the link of a note on the clipboard.
func (b notebook) copyLink(id int) {
	if err := desktop.WriteClipboardText(fmt.Sprintf("tela-notes://open?id=%d", id)); err != nil {
		b.toast.Error("Could not copy the link", kit.ToastDescription(err.Error()))
		return
	}
	b.toast.Show("Link copied")
}

// --- Changing notes --------------------------------------------------

// change is an edit of the user: f takes the notes to the notes, and the sync
// fields follow (track). Rev counts every change, which the store follows;
// Edits counts the ones the server has to learn of.
//
// It sets what it computed from Latest: track makes identifiers, so it runs
// once, while the function of an Update can run again. Nothing changes the
// library in between, as only the UI thread does.
func (b notebook) change(f func([]Note) []Note) {
	st := b.lib.Latest()
	st.Notes, st.Tombs = track(st.Notes, f(st.Notes), st.Tombs, now())
	st.Rev++
	if pending(st.Notes, st.Tombs) > 0 {
		st.Edits++
	}
	b.lib.Set(st)
}

// synced puts the outcome of a sync in the library (applySync): not an edit,
// so no sync follows it.
func (b notebook) synced(res syncResult) { b.lib.Set(applySync(b.lib.Latest(), res, b.newID)) }

// snapshot returns the library as it is now, for a sync to read.
func (b notebook) snapshot() snapshot {
	st := b.lib.Latest()
	return snapshot{Notes: st.Notes, Tombs: st.Tombs}
}

// newID is an ID that no note has, nor any that was given before it and is
// still on its way into the library.
func (b notebook) newID() int {
	b.issued.Current = max(nextID(b.stored()), b.issued.Current+1)
	return b.issued.Current
}

// inPlace is a note without an ID for the place the user is in: in the folder,
// or pinned, that the rail has chosen.
func (b notebook) inPlace() Note {
	n := Note{Modified: now()}
	switch f := b.here.Filter; {
	case f.Kind == kindFolder:
		n.Folder = f.Name
	case f == viewPinned:
		n.Pinned = true
	}
	return n
}

func (b notebook) newNote() { b.addText("", "") }

// addText makes a note of text, that came from outside (dropped, or in a link)
// or is still to be typed: it is not in a file.
func (b notebook) addText(title, text string) {
	n := b.inPlace()
	n.ID, n.Title, n.Text = b.newID(), title, text
	b.change(func(ns []Note) []Note { return append(slices.Clone(ns), n) })
	b.reveal(n)
}

// patch changes the content of a note (its Title, Text and Saved). A locked
// note that is unlocked is changed in the vault and sealed again for the
// library; touch dates the change now.
func (b notebook) patch(id int, touch bool, f func(*Note)) {
	if b.vault.isOpen(id) {
		sealed, err := b.vault.change(id, f)
		if err != nil {
			b.toast.Error("Could not encrypt the note", kit.ToastDescription(err.Error()))
			return
		}
		at := now()
		b.change(func(ns []Note) []Note {
			return edit(ns, id, func(n *Note) {
				n.Sealed = sealed
				if touch {
					n.Modified = at
				}
			})
		})
		b.vaultChanged()
		return
	}
	if n, ok := find(b.stored(), id); ok && n.Locked {
		return // locked: there is no content to change
	}
	if touch {
		b.change(func(ns []Note) []Note { return editContent(ns, id, f) })
	} else {
		b.change(func(ns []Note) []Note { return edit(ns, id, f) })
	}
}

func (b notebook) setTitle(id int, title string) {
	b.patch(id, true, func(n *Note) { n.Title = title })
}
func (b notebook) setText(id int, text string) { b.patch(id, true, func(n *Note) { n.Text = text }) }

func (b notebook) setFolder(id int, name string) {
	b.change(func(ns []Note) []Note {
		name := folderNamed(ns, name)
		return edit(ns, id, func(n *Note) { n.Folder = name })
	})
}

func (b notebook) togglePin(id int) {
	b.change(func(ns []Note) []Note { return edit(ns, id, func(n *Note) { n.Pinned = !n.Pinned }) })
}

// askDelete deletes a note at once, unless it has changes that are not in a
// file or it is tied to one: then the dialog asks first.
func (b notebook) askDelete(id int) {
	n, ok := find(b.notes(), id)
	switch {
	case !ok:
	case n.Dirty() || n.Path != "":
		b.deleting.Set(id)
	default:
		b.deleteNote(n)
	}
}

func (b notebook) deleteOpen() { b.askDelete(b.here.ID) }

// keep closes the delete dialog.
func (b notebook) keep() { b.deleting.Set(0) }

// search changes which notes show.
func (b notebook) search(query string) { b.query.Set(query) }

// deleteNote removes a note from the library, selects the next one of the list
// (or the one before it, or none: the overview) when it was the open one, and
// offers to undo it in a toast.
func (b notebook) deleteNote(n Note) {
	name, list := n.Heading(), b.here.Filter
	if stored, ok := find(b.stored(), n.ID); ok {
		n = stored // the locked form: an undo never brings the content back in the clear
	}
	shown := visible(b.notes(), list, b.query.Latest())
	b.vault.lock(n.ID)
	wasOpen := n.ID == b.here.ID
	if wasOpen {
		// The deleted note's place in the history is the next one's (0, the
		// overview, when there is none).
		next, _ := neighbor(shown, n.ID)
		b.nav.Replace(place{list, next.ID}.String())
	}
	b.change(func(ns []Note) []Note { return without(ns, n.ID) })
	b.toast.Show("Deleted "+name, kit.ToastAction("Undo", func() {
		b.change(func(ns []Note) []Note { return append(slices.Clone(ns), n) })
		if wasOpen {
			b.nav.To(place{list, n.ID}.String())
		}
	}))
}

// vaultChanged builds again what shows the notes, after a change of the vault.
func (b notebook) vaultChanged() { b.unlocked.Update(func(n int) int { return n + 1 }) }
