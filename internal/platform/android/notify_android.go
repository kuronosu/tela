//go:build android && cgobindings

package android

import "C"

import (
	"fmt"
	"os"
	"strings"
	"unicode/utf16"
	"unsafe"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/notes"
)

// Notifications (Notes.java) go in one channel with the name of the app, which
// the user can turn off or silence in the settings. Android 13 and later ask the
// user the first time that the app notifies. A click and an action bring the app
// to the front. One that an earlier process left there only opens the app.

// Notify: see platform.Desktop.
func (d desktop) Notify(n platform.Notification) (platform.NotificationID, error) {
	platform.CheckNotification(n)
	b := d.b
	id, ok := b.notes.Next()
	if !ok {
		return 0, fmt.Errorf("android: Notify: the user does not allow the notifications of this app, or it does not declare Services.Notifications in its tela.App: %w", platform.ErrUnsupported)
	}
	icon := ""
	if len(n.Icon) > 0 {
		icon, _ = notes.WriteIcon(n) // without it, better than nothing
	}
	parts := []string{"note", notes.Identifier(b.noted, id), n.Title, n.Body, icon}
	for _, a := range n.Actions {
		parts = append(parts, a.ID, a.Label)
	}
	b.notes.Post(id, func() { host.request(request(parts...)) }, func() {
		if icon != "" {
			_ = os.Remove(icon)
		}
	})
	return id, nil
}

// CloseNotification: see platform.Desktop.
func (d desktop) CloseNotification(id platform.NotificationID) error {
	if d.b.notes.Close(id) {
		host.request(request("unnote", notes.Identifier(d.b.noted, id)))
	}
	return nil
}

func (b *Backend) askNotes(again bool) {
	how := "0"
	if again {
		how = "1"
	}
	host.request(request("ask", how))
}

// Java_dev_telaui_Shim_noteAnswer has a notes.Answer.
//
//export Java_dev_telaui_Shim_noteAnswer
func Java_dev_telaui_Shim_noteAnswer(env, class unsafe.Pointer, answer int32) {
	host.post(func(b *Backend) { b.notes.Answer(notes.Answer(answer)) })
}

// What became of a notification. Keep in step with Notes.java.
const (
	noteClicked = iota
	noteAction
	noteClosed
	noteFailed
	noteOff // the user does not allow them any more
)

// Java_dev_telaui_Shim_noted has, in the units before, the identifier of the
// notification and the action, apart by NUL.
//
//export Java_dev_telaui_Shim_noted
func Java_dev_telaui_Shim_noted(env, class unsafe.Pointer, how int32) {
	ident, action, _ := strings.Cut(string(utf16.Decode(host.taken16())), "\x00")
	host.post(func(b *Backend) {
		id, ok := notes.ID(b.noted, ident)
		if !ok {
			return // an earlier process's
		}
		switch how {
		case noteClicked:
			b.notes.Told(platform.NotificationEvent{ID: id, Kind: platform.NotificationActivated})
		case noteAction:
			b.notes.Told(platform.NotificationEvent{ID: id, Kind: platform.NotificationActionInvoked, Action: action})
		case noteClosed:
			b.notes.Told(platform.NotificationEvent{ID: id, Kind: platform.NotificationClosed})
		default:
			b.notes.Failed(id, how == noteOff)
		}
	})
}
