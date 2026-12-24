package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	"github.com/kuronosu/tela/kit"
)

// files is what the app does with text files: opening them as notes, and saving
// notes to them. A note keeps the path of its file. Print and Export are in
// print.go.
type files struct {
	book   notebook
	win    tela.WindowHandle // what the dialogs are modal to
	toast  kit.ToastHandle
	notify bool // the desktop tells of each save
}

func useFiles(book notebook, notify bool) files {
	return files{book: book, win: tela.UseWindow(), toast: kit.UseToast(), notify: notify}
}

// openPaths makes notes of the text files at paths, as Open does: one already
// open selects its note, and a file that cannot be used says why, without
// stopping the others. Unless anyFile (the user chose or named the files), only
// .txt and .md files are taken.
func (f files) openPaths(paths []string, anyFile bool) {
	in := importFiles(f.book.notes(), paths, f.book.inPlace(), f.book.newID, anyFile)
	if len(in.Fresh) > 0 {
		f.book.change(func(ns []Note) []Note { return append(slices.Clone(ns), in.Fresh...) })
		for _, n := range in.Fresh {
			addRecent(n.Path)
		}
	}
	if n, ok := find(f.book.notes(), in.Open); ok {
		f.book.reveal(n)
	}
	if len(in.Problems) > 0 {
		p := in.Problems[0]
		reason := p.Reason
		if more := len(in.Problems) - 1; more > 0 {
			reason += fmt.Sprintf(" %s more could not be opened either.", plural(more, "file"))
		}
		f.toast.Error("Could not open "+p.Name, kit.ToastDescription(reason))
	}
	if len(in.Fresh) > 1 {
		f.toast.Show("Opened " + plural(len(in.Fresh), "note"))
	}
}

// dropped is a drop of files or text on the window (drop.go).
func (f files) dropped(dt *tela.DataTransfer) {
	if files := dt.Files(); len(files) > 0 {
		f.openPaths(files, false)
	} else if text := dt.Text(); strings.TrimSpace(text) != "" {
		f.book.addText("", text)
	}
}

// openFile asks for a text file and reads it into a note; a file that is
// already open in a note just selects it.
func (f files) openFile() {
	err := desktop.OpenFile(func(path string, err error) {
		switch {
		case err != nil:
			f.toast.Error("Could not open the file", kit.ToastDescription(err.Error()))
		case path != "": // "" is canceled
			f.openPaths([]string{path}, true)
		}
	}, desktop.Title("Open a note"), desktop.Filter("Text", "*.txt", "*.md"), desktop.Parent(f.win))
	if err != nil {
		dialogError(f.toast, "open", err)
	}
}

// save saves the open note.
func (f files) save() {
	n, ok := f.book.openNote()
	switch {
	case !ok:
	case n.Locked:
		// The Save button is off for a locked note; Ctrl+S says why.
		f.toast.Show(lockedSaveTitle, kit.ToastDescription(lockedSaveHint))
	default:
		f.saveNote(n, func(bool) {})
	}
}

// saveNote writes n to its file, asking where first when it has none, and then
// tells done whether it was saved (not when the dialog was canceled or the file
// could not be written).
func (f files) saveNote(n Note, done func(saved bool)) {
	if n.Locked {
		// Never in a file: see lock.go. (Quitting never asks about a
		// locked note, which is never Dirty.)
		done(false)
		return
	}
	if n.Path != "" {
		done(f.writeNote(n, n.Path))
		return
	}
	err := desktop.SaveFile(func(path string, err error) {
		switch {
		case err != nil:
			f.toast.Error("Could not save the note", kit.ToastDescription(err.Error()))
			done(false)
		case path == "":
			done(false) // canceled
		default:
			done(f.writeNote(n, path))
		}
	}, desktop.Title("Save the note"), desktop.DefaultName(n.FileName()), desktop.Filter("Text", "*.txt", "*.md"), desktop.Parent(f.win))
	if err != nil {
		dialogError(f.toast, "save", err)
		done(false)
	}
}

// writeNote writes the text of n to path, which is its file from now on.
func (f files) writeNote(n Note, path string) bool {
	name := filepath.Base(path)
	if err := writeTextFile(path, n.Text); err != nil {
		f.toast.Error("Could not save "+name, kit.ToastDescription(err.Error()))
		return false
	}
	f.book.change(func(ns []Note) []Note { return edit(ns, n.ID, func(x *Note) { x.Path = path }) })
	f.book.patch(n.ID, false, func(x *Note) { x.Saved = n.Text })
	addRecent(path)
	if f.notify {
		// A desktop without notifications gets the toast.
		if _, err := desktop.Notify(desktop.Notification{Title: "Saved " + name, Body: path}); err != nil {
			f.toast.Success("Saved " + name)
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
