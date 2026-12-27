//go:build cgobindings

package uikit

import (
	"fmt"
	"os"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/notes"
)

// Notifications and the number on the icon are the UNUserNotificationCenter's,
// as on the Mac (package cocoa). iOS asks the user the first time that the app
// notifies, or shows a number. A click and an action bring the app to the
// front. One that an earlier process left there only opens the app.

// noteCenter is the notifications' part of the backend.
type noteCenter struct {
	notes.State
	center     objc.ID // the shared UNUserNotificationCenter, 0 before the first use
	prefix     string  // of the names of this run
	categories map[string]objc.ID
	badge      int
}

func noteClass() (objc.ID, error) {
	return lateClass("TelaNotes", "UNUserNotificationCenterDelegate", []objc.MethodDef{
		{Cmd: sel("userNotificationCenter:didReceiveNotificationResponse:withCompletionHandler:"), Fn: func(_ objc.ID, _ objc.SEL, _, response objc.ID, done objc.Block) {
			action := goString(send(response, "actionIdentifier"))
			name := goString(send(send(send(response, "notification"), "request"), "identifier"))
			app.onMain(func() {
				if id, ok := notes.ID(app.notes.prefix, name); ok {
					app.notes.Told(notes.Event(id, action))
				}
			})
			done.Invoke()
		}},
		// Without it iOS hides those of the app that is in front.
		{Cmd: sel("userNotificationCenter:willPresentNotification:withCompletionHandler:"), Fn: func(_ objc.ID, _ objc.SEL, _, _ objc.ID, done objc.Block) {
			const sound, list, banner = 1 << 1, 1 << 3, 1 << 4 // UNNotificationPresentationOptions
			done.Invoke(uint(sound | list | banner))
		}},
	})
}

// startNotes gets the center.
func (b *Backend) startNotes(what string) error {
	n := &b.notes
	if n.center != 0 {
		return nil
	}
	if _, err := purego.Dlopen(frameworks+"UserNotifications.framework/UserNotifications", purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
		return fmt.Errorf("uikit: %s: %w (%w)", what, platform.ErrUnsupported, err)
	}
	c, err := noteClass()
	if err != nil {
		return fmt.Errorf("uikit: %s: %w", what, err)
	}
	center := send(class("UNUserNotificationCenter"), "currentNotificationCenter")
	if center == 0 {
		return fmt.Errorf("uikit: %s: no UNUserNotificationCenter: %w", what, platform.ErrUnsupported)
	}
	n.center = send(center, "retain")
	n.prefix = fmt.Sprintf("tela.%d.", b.start.UnixNano())
	n.categories = map[string]objc.ID{}
	n.State = notes.State{Ask: b.askNotes, Event: func(e platform.NotificationEvent) {
		b.loop.Enqueue(nil, e)
		b.signal()
	}}
	send(center, "setDelegate:", send(c, "new")) // the center does not keep it
	return nil
}

// askNotes asks the user, or, once they answered, only the system.
func (b *Backend) askNotes(bool) {
	const badge, sound, alert = 1 << 0, 1 << 1, 1 << 2                      // UNAuthorizationOptions
	answered := objc.NewBlock(func(_ objc.Block, granted bool, _ objc.ID) { // in another thread
		b.onMain(func() {
			if granted {
				b.notes.Answer(notes.Allowed)
			} else {
				b.notes.Answer(notes.Refused)
			}
		})
	})
	send(b.notes.center, "requestAuthorizationWithOptions:completionHandler:", uint(badge|sound|alert), answered)
	answered.Release()
}

func errNotesOff(what string) error {
	return fmt.Errorf("uikit: %s: the user does not allow the notifications of this app: %w", what, platform.ErrUnsupported)
}

// Notify: see platform.Desktop.
func (d desktop) Notify(n platform.Notification) (platform.NotificationID, error) {
	platform.CheckNotification(n)
	b := d.b
	if err := b.startNotes("Notify"); err != nil {
		return 0, err
	}
	id, ok := b.notes.Next()
	if !ok {
		return 0, errNotesOff("Notify")
	}
	request, icon := b.noteRequest(id, n)
	b.notes.Post(id, func() { b.addNote(id, request, icon) }, func() {
		send(request, "release")
		if icon != "" {
			_ = os.Remove(icon)
		}
	})
	return id, nil
}

// noteRequest returns the UNNotificationRequest (+1), and the file of its
// picture.
func (b *Backend) noteRequest(id platform.NotificationID, n platform.Notification) (request objc.ID, icon string) {
	content := send(send(send(class("UNMutableNotificationContent"), "alloc"), "init"), "autorelease")
	send(content, "setTitle:", nsString(n.Title))
	send(content, "setBody:", nsString(n.Body))
	send(content, "setSound:", send(class("UNNotificationSound"), "defaultSound"))
	send(content, "setCategoryIdentifier:", nsString(b.noteCategory(n.Actions)))
	if len(n.Icon) > 0 {
		if path, err := notes.WriteIcon(n); err == nil {
			a := send(class("UNNotificationAttachment"), "attachmentWithIdentifier:URL:options:error:", nsString("icon"), fileURL(path), objc.ID(0), objc.ID(0))
			if a != 0 {
				send(content, "setAttachments:", nsArray(a))
				icon = path
			} else {
				_ = os.Remove(path)
			}
		}
	}
	return send(send(class("UNNotificationRequest"), "requestWithIdentifier:content:trigger:",
		nsString(notes.Identifier(b.notes.prefix, id)), content, objc.ID(0)), "retain"), icon
}

// noteCategory returns the category of the actions, which the center knows
// from the first time. All of them tell of a dismissal.
func (b *Backend) noteCategory(actions []platform.NotificationAction) string {
	n := &b.notes
	id := notes.Category(actions)
	if n.categories[id] != 0 {
		return id
	}
	const foreground, tellDismissal = 1 << 2, 1 << 0
	list := nsArray()
	for _, a := range actions {
		send(list, "addObject:", send(class("UNNotificationAction"), "actionWithIdentifier:title:options:", nsString(a.ID), nsString(a.Label), uint(foreground)))
	}
	n.categories[id] = send(send(class("UNNotificationCategory"), "categoryWithIdentifier:actions:intentIdentifiers:options:",
		nsString(id), list, nsArray(), uint(tellDismissal)), "retain")
	all := nsArray()
	for _, c := range n.categories {
		send(all, "addObject:", c)
	}
	send(n.center, "setNotificationCategories:", send(class("NSSet"), "setWithArray:", all))
	return id
}

func (b *Backend) addNote(id platform.NotificationID, request objc.ID, icon string) {
	added := objc.NewBlock(func(_ objc.Block, nserr objc.ID) { // in another thread
		if icon != "" {
			_ = os.Remove(icon) // the center moved it, or refused it
		}
		if nserr != 0 {
			const notAllowed = 1 // UNErrorCodeNotificationsNotAllowed
			off := goString(send(nserr, "domain")) == "UNErrorDomain" && objc.Send[int](nserr, sel("code")) == notAllowed
			fmt.Println("uikit: a notification is not shown:", goString(send(nserr, "localizedDescription")))
			b.onMain(func() { b.notes.Failed(id, off) })
		}
	})
	send(b.notes.center, "addNotificationRequest:withCompletionHandler:", request, added)
	added.Release()
	send(request, "release")
}

// CloseNotification: see platform.Desktop.
func (d desktop) CloseNotification(id platform.NotificationID) error {
	n := &d.b.notes
	if n.Close(id) {
		names := nsArray(nsString(notes.Identifier(n.prefix, id)))
		send(n.center, "removePendingNotificationRequestsWithIdentifiers:", names)
		send(n.center, "removeDeliveredNotificationsWithIdentifiers:", names)
	}
	return nil
}

var _ platform.BadgeDesktop = desktop{}

// SetBadge: see platform.BadgeDesktop. It needs the permission of the
// notifications, except to take the number away. It stays when the app ends.
func (d desktop) SetBadge(_ platform.HandlerApp, n int) error {
	platform.CheckBadge(n)
	b := d.b
	if err := b.startNotes("SetBadge"); err != nil {
		return err
	}
	b.notes.badge = n
	show := func() {
		if c := b.notes.center; objc.Send[bool](c, sel("respondsToSelector:"), sel("setBadgeCount:withCompletionHandler:")) {
			send(c, "setBadgeCount:withCompletionHandler:", b.notes.badge, objc.ID(0))
			return
		}
		send(application(), "setApplicationIconBadgeNumber:", b.notes.badge) // iOS 15
	}
	switch {
	case n == 0:
		show()
	case b.notes.Off():
		return errNotesOff("SetBadge")
	default:
		b.notes.Post(0, show, func() {})
	}
	return nil
}
