//go:build android && cgobindings

package android

import "C"

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf16"
	"unsafe"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/userfiles"
)

// The dialogs are the system's document picker, over the app as an activity of
// its own (Documents.java). It gives documents, which have an address and no
// path, so the app gets the path of a file in a private folder (userfiles):
//
//   - Of a document that the user opens, a copy with its name.
//   - Of one that the user makes with SaveFile, an empty place. Each time the
//     app closes a file that it wrote there, or renames one to it, the document
//     gets what it has (saved_linux.go), as in a browser (ADR-353). A failure
//     then is only in the log: the app wrote its file and went on.
//
// The answer finds the program when the Activity was made again meanwhile. When
// Android ended the process, the program that asked is gone too.

// dialog is the one that has not answered.
type dialog struct {
	id   int32 // of the last one; an answer may come late
	what string
	dir  string // where the Activity copies the documents, as 0, 1, 2...
	done func(paths []string, err error)
}

// ask shows a dialog in the place of the one before, if it did not answer.
// parts are those of the request after the id and the folder.
func (b *Backend) ask(what, kind string, done func([]string, error), parts ...string) error {
	dir, err := b.copies.Folder()
	if err != nil {
		return fmt.Errorf("android: %s: %w", what, err)
	}
	b.answer(b.dialog.id, nil, nil)
	b.dialog = dialog{id: b.dialog.id + 1, what: what, dir: dir, done: done}
	host.request(request(append([]string{kind, strconv.Itoa(int(b.dialog.id)), dir}, parts...)...))
	return nil
}

// OpenFiles: see platform.Desktop. A dialog here has no title or folder to
// start in, and shows the types of all the filters together.
func (d desktop) OpenFiles(opts platform.FileDialogOptions, done func([]string, error)) error {
	_ = d.UnsupportedDesktop.OpenFiles(opts, done) // checks
	multiple := "0"
	if opts.Multiple {
		multiple = "1"
	}
	return d.b.ask("OpenFiles", "pick", done, append([]string{multiple}, userfiles.Types(opts.Filters)...)...)
}

// SaveFile: see platform.Desktop, and above.
func (d desktop) SaveFile(opts platform.FileDialogOptions, done func(string, error)) error {
	_ = d.UnsupportedDesktop.SaveFile(opts, done) // checks
	return d.b.ask("SaveFile", "create", func(paths []string, err error) {
		if len(paths) == 0 {
			done("", err)
			return
		}
		done(paths[0], err)
	}, userfiles.SaveName(opts))
}

// PickFolder: see platform.Desktop. Android gives the address of a folder, and
// its documents one by one, but no path to list or to write in.
func (d desktop) PickFolder(opts platform.FileDialogOptions, done func(string, error)) error {
	_ = d.UnsupportedDesktop.PickFolder(opts, done) // checks
	return fmt.Errorf("android: PickFolder: a folder of the user has no path here; use OpenFiles or SaveFile: %w", platform.ErrUnsupported)
}

// answer ends the dialog id.
func (b *Backend) answer(id int32, paths []string, err error) {
	if done := b.dialog.done; done != nil && id == b.dialog.id {
		b.dialog.done = nil
		b.loop.Post(func() { done(paths, err) })
	}
}

// How a dialog ended. Keep in step with Documents.java.
const (
	pickCanceled = iota
	pickChosen   // the units before are the names of the documents, apart by NUL
	pickFailed   // they are why
)

// Java_dev_telaui_Shim_picked is the end of the file dialog id.
//
//export Java_dev_telaui_Shim_picked
func Java_dev_telaui_Shim_picked(env, class unsafe.Pointer, id, how int32) {
	text := string(utf16.Decode(host.taken16()))
	host.post(func(b *Backend) { b.picked(id, how, text) })
}

func (b *Backend) picked(id, how int32, text string) {
	d := &b.dialog
	if d.done == nil || id != d.id {
		return
	}
	var paths []string
	var err error
	switch names := strings.Split(text, "\x00"); {
	case how == pickFailed:
		err = errors.New(text)
	case how != pickChosen:
	case d.what == "SaveFile":
		path := filepath.Join(d.dir, userfiles.Name(names[0]))
		paths = []string{path}
		err = b.saved.follow(path, func() { host.request(request("write", strconv.Itoa(int(id)), path)) })
	default:
		paths, err = userfiles.Rename(d.dir, names)
	}
	if err != nil {
		_ = os.RemoveAll(d.dir)
		paths, err = nil, fmt.Errorf("android: %s: %w", d.what, err)
	}
	b.answer(id, paths, err)
}
