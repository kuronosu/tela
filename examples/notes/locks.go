package main

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	"github.com/kuronosu/tela/kit"
)

// locks is what the app does with locked notes (lock.go has how they are
// encrypted). The keyring can ask the user to unlock it and wait, so the key is
// read off the UI thread, in a goroutine that gives the outcome back with
// tela.Post.
type locks struct {
	book notebook
	keys *tela.Value[keyring]
	// trash is the file of a note that was just locked, which a dialog offers
	// to move to the Trash (zero: no dialog). noTrash is true once the desktop
	// said it cannot move a file there (ErrUnsupported): the dialog then only
	// says where the file is.
	trash   *tela.Value[trashOffer]
	noTrash *tela.Value[bool]
	toast   kit.ToastHandle
}

func useLocks(book notebook) locks {
	return locks{book: book, keys: tela.UseValue(keyring{}),
		trash: tela.UseValue(trashOffer{}), noTrash: tela.UseValue(false), toast: kit.UseToast()}
}

// keyring is what the app knows of the system keyring.
type keyring struct {
	Busy    bool // it is being asked: a second request does not start
	Missing bool // the desktop has none
	KeyGone bool // it has no key for the locked notes
}

// Hint is why notes cannot be locked, or "".
func (k keyring) Hint() string {
	if k.Missing {
		return noKeyringTip
	}
	return ""
}

// setKeys changes what the app knows of the keyring.
func (l locks) setKeys(f func(*keyring)) {
	l.keys.Update(func(k keyring) keyring { f(&k); return k })
}

// lockAll forgets the content of every unlocked note.
func (l locks) lockAll() {
	l.book.vault.clear()
	l.book.vaultChanged()
}

// toggleLock is the lock button and the first item of a card's lock menu: it
// locks a note (the first time making the key), locks an unlocked one again, and
// unlocks a locked one.
func (l locks) toggleLock(id int) {
	n, ok := find(l.book.stored(), id)
	switch {
	case !ok:
	case n.Locked && l.book.vault.isOpen(id):
		l.book.vault.lock(id)
		l.book.vaultChanged()
	case n.Locked:
		l.askKey(false, func(key []byte) { l.unlock(id, key) })
	default:
		// Only the first lock makes a key: with locked notes in the
		// library and no key, a new one would not open them.
		l.askKey(!hasLocked(l.book.stored()), func(key []byte) { l.lock(id, key) })
	}
}

// removeLock stores an unlocked note in the clear again.
func (l locks) removeLock(id int) {
	c, ok := l.book.vault.open[id]
	if !ok {
		return
	}
	l.book.change(func(ns []Note) []Note {
		return edit(ns, id, func(x *Note) { *x = plainForm(*x, c) })
	})
	l.book.vault.lock(id)
	l.book.vaultChanged()
}

// askKey reads the key in a goroutine (making one when create) and gives it to
// use on the UI thread. What went wrong is told to the user.
func (l locks) askKey(create bool, use func(key []byte)) {
	if l.keys.Latest().Busy {
		return
	}
	l.setKeys(func(k *keyring) { k.Busy = true })
	key := l.book.vault.key
	go func() {
		var err error
		if key == nil {
			key, err = fetchKey(create)
		}
		tela.Post(func() {
			l.setKeys(func(k *keyring) { k.Busy = false })
			if err != nil {
				l.keyringProblem(err)
				return
			}
			use(key)
		})
	}()
}

// keyringProblem tells the user why the keyring did not help.
func (l locks) keyringProblem(err error) {
	switch {
	case errors.Is(err, desktop.ErrSecretCanceled):
		// The user dismissed the prompt: nothing to report but that
		// nothing happened.
		l.toast.Show("The keyring stayed locked", kit.ToastDescription("Nothing changed."))
	case errors.Is(err, desktop.ErrSecretNotFound):
		l.setKeys(func(k *keyring) { k.KeyGone = true })
		l.toast.Error("The key for your locked notes is gone",
			kit.ToastDescription("Their encrypted text is still in your library, but it cannot be read without that key. Nothing was deleted."))
	case errors.Is(err, desktop.ErrUnsupported):
		l.setKeys(func(k *keyring) { k.Missing = true })
		l.toast.Error("This desktop has no system keyring", kit.ToastDescription(noKeyringHint))
	default:
		l.toast.Error("Could not use the keyring", kit.ToastDescription(err.Error()))
	}
}

// lock seals the note with the key.
func (l locks) lock(id int, key []byte) {
	n, ok := find(l.book.stored(), id)
	if !ok || n.Locked {
		return
	}
	sealed, err := seal(key, id, content{n.Title, n.Text, n.Saved})
	if err != nil {
		l.toast.Error("Could not lock the note", kit.ToastDescription(err.Error()))
		return
	}
	l.setKeys(func(k *keyring) { k.KeyGone = false })
	// lockedForm detaches the note from its file, whose name could say what
	// the note is about; the file itself still has the text, so the user is
	// asked about it.
	l.book.change(func(ns []Note) []Note {
		return edit(ns, id, func(x *Note) { *x = lockedForm(*x, sealed) })
	})
	if n.Path != "" {
		l.trash.Set(trashOffer{Path: n.Path, Heading: n.Heading()})
	}
}

// unlock decrypts the note with the key and keeps it unlocked.
func (l locks) unlock(id int, key []byte) {
	n, ok := find(l.book.stored(), id)
	if !ok || !n.Locked {
		return
	}
	c, err := unseal(key, id, n.Sealed)
	if err != nil {
		l.toast.Error("Could not unlock the note", kit.ToastDescription(err.Error()+". Its encrypted text is still in your library."))
		return
	}
	l.setKeys(func(k *keyring) { k.KeyGone = false })
	l.book.vault.unlock(id, key, c)
	l.book.vaultChanged()
}

// keepFile closes the dialogs about the file.
func (l locks) keepFile() { l.trash.Set(trashOffer{}) }

// trashFile moves the file of a note that was locked to the Trash, as the user
// asked in the dialog. desktop.MoveToTrash blocks, so it runs in a goroutine
// that gives the outcome back with tela.Post. It never deletes: a desktop that
// cannot move the file to the Trash leaves it, and the dialog says where it is.
func (l locks) trashFile(o trashOffer) {
	name, folder := splitPath(o.Path)
	go func() {
		err := desktop.MoveToTrash(o.Path)
		tela.Post(func() {
			switch {
			case err == nil:
				l.toast.Show("Moved "+name+" to the Trash", kit.ToastDescription("You can restore it from there."))
			case errors.Is(err, desktop.ErrUnsupported):
				l.noTrash.Set(true)
				l.trash.Set(o)
			case errors.Is(err, fs.ErrNotExist):
				l.toast.Show(name+" was already gone", kit.ToastDescription("There is no file "+name+" in "+folder+" any more."))
			default:
				l.toast.Error("Could not move "+name+" to the Trash",
					kit.ToastDescription(err.Error()+". The file is still in "+folder+"."))
			}
		})
	}()
}

// trashOffer is a file the trash dialog asks about: the file of a note
// that was just locked (Path), and what the note is called (Heading).
type trashOffer struct{ Path, Heading string }

// question is the text of the dialog that offers to move the file to the
// Trash.
func (o trashOffer) question() string {
	name, folder := splitPath(o.Path)
	return fmt.Sprintf("%q is locked in your library and no longer tied to a file. The file %s, in %s, still holds its text unencrypted.", o.Heading, name, folder)
}

// notice is the text of the dialog on a desktop that cannot move the file
// to the Trash.
func (o trashOffer) notice() string {
	name, folder := splitPath(o.Path)
	return fmt.Sprintf("%q is locked in your library, but this desktop cannot move its file to the Trash. The file %s, in %s, still holds its text unencrypted: delete it yourself if you no longer need it.", o.Heading, name, folder)
}

// splitPath returns the name of a file and its folder, as the path writes
// them: at its last slash or backslash, without cleaning, so a path shows
// the same on every OS.
func splitPath(path string) (name, folder string) {
	i := strings.LastIndexAny(path, `/\`)
	if i < 0 {
		return path, "."
	}
	folder = path[:i]
	if folder == "" || strings.HasSuffix(folder, ":") {
		folder = path[:i+1] // "/" and "C:\"
	}
	return path[i+1:], folder
}

// noKeyringTip is the short form of it, for tooltips.
const noKeyringTip = "Locked notes need a system keyring, and this desktop has none."

// noKeyringHint is why locked notes are not available on a desktop with no
// system keyring.
const noKeyringHint = "Locked notes keep their key in the system keyring (GNOME Keyring, KWallet or the Windows Credential Manager), and this desktop has none."
