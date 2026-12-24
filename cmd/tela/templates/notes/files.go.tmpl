package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/kuronosu/tela/desktop"
	"github.com/kuronosu/tela/kit"
)

// What the desk does with text files: opening them as notes and saving notes
// to them. A note keeps the path of its file. (Print and Export are in
// print.go.)

// openPaths makes notes of the text files at paths, as Open does: one already
// open selects its note, and a file that cannot be used says why, without
// stopping the others. Unless anyFile (the user chose or named the files), only
// .txt and .md files are taken.
func (d *desk) openPaths(paths []string, anyFile bool) {
	in := importFiles(d.notes(), paths, d.inPlace(), d.newID, anyFile)
	if len(in.Fresh) > 0 {
		d.change(func(ns []Note) []Note { return append(slices.Clone(ns), in.Fresh...) })
		for _, n := range in.Fresh {
			addRecent(n.Path)
		}
	}
	if n, ok := find(d.notes(), in.Open); ok {
		d.reveal(n)
	}
	if len(in.Problems) > 0 {
		p := in.Problems[0]
		reason := p.Reason
		if more := len(in.Problems) - 1; more > 0 {
			reason += fmt.Sprintf(" %s more could not be opened either.", plural(more, "file"))
		}
		d.toast.Error("Could not open "+p.Name, kit.ToastDescription(reason))
	}
	if len(in.Fresh) > 1 {
		d.toast.Show("Opened " + plural(len(in.Fresh), "note"))
	}
}

// openFile asks for a text file and reads it into a note; a file that is
// already open in a note just selects it.
func (d *desk) openFile() {
	err := desktop.OpenFile(func(path string, err error) {
		switch {
		case err != nil:
			d.toast.Error("Could not open the file", kit.ToastDescription(err.Error()))
		case path != "": // "" is canceled
			d.openPaths([]string{path}, true)
		}
	}, desktop.Title("Open a note"), desktop.Filter("Text", "*.txt", "*.md"), desktop.Parent(d.win))
	if err != nil {
		dialogError(d.toast, "open", err)
	}
}

// save saves the open note.
func (d *desk) save() {
	n, ok := d.openNote()
	switch {
	case !ok:
	case n.Locked:
		// The Save button is off for a locked note; Ctrl+S says why.
		d.toast.Show(lockedSaveTitle, kit.ToastDescription(lockedSaveHint))
	default:
		d.saveNote(n, func(bool) {})
	}
}

// saveNote writes n to its file, asking where first when it has none, and then
// tells done whether it was saved (not when the dialog was canceled or the file
// could not be written).
func (d *desk) saveNote(n Note, done func(saved bool)) {
	if n.Locked {
		// Never in a file: see lock.go. (Quitting never asks about a
		// locked note, which is never Dirty.)
		done(false)
		return
	}
	if n.Path != "" {
		done(d.writeNote(n, n.Path))
		return
	}
	err := desktop.SaveFile(func(path string, err error) {
		switch {
		case err != nil:
			d.toast.Error("Could not save the note", kit.ToastDescription(err.Error()))
			done(false)
		case path == "":
			done(false) // canceled
		default:
			done(d.writeNote(n, path))
		}
	}, desktop.Title("Save the note"), desktop.DefaultName(n.FileName()), desktop.Filter("Text", "*.txt", "*.md"), desktop.Parent(d.win))
	if err != nil {
		dialogError(d.toast, "save", err)
		done(false)
	}
}

// writeNote writes the text of n to path, which is its file from now on.
func (d *desk) writeNote(n Note, path string) bool {
	name := filepath.Base(path)
	if err := writeTextFile(path, n.Text); err != nil {
		d.toast.Error("Could not save "+name, kit.ToastDescription(err.Error()))
		return false
	}
	d.change(func(ns []Note) []Note { return edit(ns, n.ID, func(x *Note) { x.Path = path }) })
	d.patch(n.ID, false, func(x *Note) { x.Saved = n.Text })
	addRecent(path)
	if d.prefs.NotifyOnSave {
		// A desktop without notifications gets the toast.
		if _, err := desktop.Notify(desktop.Notification{Title: "Saved " + name, Body: path}); err != nil {
			d.toast.Success("Saved " + name)
		}
	}
	return true
}

// saveAll saves the notes one after the other (each may ask for a file
// name) and tells done whether all were saved.
func saveAll(ns []Note, save func(Note, func(bool)), done func(ok bool)) {
	if len(ns) == 0 {
		done(true)
		return
	}
	save(ns[0], func(ok bool) {
		if !ok {
			done(false)
			return
		}
		saveAll(ns[1:], save, done)
	})
}

// lockedSaveTitle and lockedSaveHint are why a locked note is not saved to
// a file: the tooltip of the Save button says both, the toast of Ctrl+S
// has the first as its title.
const (
	lockedSaveTitle = "Locked notes stay in your library."
	lockedSaveHint  = "Remove the lock to save to a file."
)

// dialogError tells why a file dialog did not open. A Linux desktop without
// the XDG Desktop Portal (a minimal session, a container) has no file
// dialogs at all: say what to install instead of the error.
func dialogError(toast kit.ToastHandle, what string, err error) {
	if errors.Is(err, desktop.ErrUnsupported) {
		toast.Error("This desktop has no file dialogs", kit.ToastDescription(
			"Install xdg-desktop-portal and a backend such as xdg-desktop-portal-gtk, then start Notes again."))
		return
	}
	toast.Error("Could not show the "+what+" dialog", kit.ToastDescription(err.Error()))
}

// addRecent adds a file to the app's recent documents (the jump list, the
// Dock menu, the desktop's Recent list). The call writes a file, the
// registry or asks D-Bus, so it runs off the UI thread; a desktop that has
// no such list answers with an error, which does not matter here.
func addRecent(path string) {
	if path != "" {
		go desktop.AddRecentDocument(path)
	}
}
