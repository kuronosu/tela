package desktop

import (
	"fmt"
	"image"
	"strconv"

	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/platform"
)

// Notification is a desktop notification: a toast in the OS's
// notification area.
type Notification struct {
	// Title is the notification's summary line; required.
	Title string
	// Body is the text below it; may be empty.
	Body string
	// Icon is the notification's image, the same picture at one or more
	// sizes; empty uses the app's icon. A browser does not show it.
	Icon []image.Image
	// Actions are buttons on the notification. Windows before 10 1809 shows
	// none, and later Windows the first five; a browser shows them only for a
	// site of tela build -web -offline, two in Chromium's. Keep every action
	// reachable from the app too.
	Actions []NotificationAction
	// OnClick runs when the user clicks the notification itself, while the
	// process that showed it runs.
	OnClick func()
	// Open is a link of the app that says what the notification is about,
	// such as "notes:open?id=3". When the user clicks the notification after
	// the process that showed it ended, the app starts, or its running
	// instance gets the click, and the link arrives in [UseLaunch] as a
	// [Launch] with the source [LaunchNotification]. Without an OnClick it
	// arrives there while the process runs too, so an app can have one path
	// for every click. Empty: a click after the process ended says nothing
	// to the app. See [Notify] for the links it takes and the desktops that
	// keep it.
	Open string
	// OnClose runs when the notification goes away without OnClick or an
	// action: the user dismissed it, or it expired, as far as the OS
	// reports it (not after [ShownNotification].Close). On Linux a
	// notification with an OnClose ends with the process, and its Open too:
	// the desktops do not report the end of one that stays.
	OnClose func()
}

// NotificationAction is a button of a notification.
type NotificationAction struct {
	// Label is the button's text.
	Label string
	// OnClick runs when the user clicks the button, while the process that
	// showed the notification runs.
	OnClick func()
	// Open is the button's link, as [Notification].Open is the
	// notification's: a button without one does not use the notification's.
	Open string
}

// ShownNotification is a notification on screen, returned by [Notify].
// The zero value is no notification.
type ShownNotification struct {
	d  core.Desktop
	id platform.NotificationID
}

// IsZero reports whether n is the zero ShownNotification.
func (n ShownNotification) IsZero() bool { return n.id == 0 }

// Close withdraws the notification; its callbacks are not called any
// more. Closing one that is gone does nothing. UI thread.
func (n ShownNotification) Close() error {
	if n.id == 0 || n.d.Ended() {
		return nil
	}
	notificationsOf(n.d).forget(n.id)
	return wrap("Close", n.d.Services().CloseNotification(n.id))
}

// Notify shows a desktop notification. Its callbacks run on the UI
// thread, so they may set state; clicking the notification usually brings
// the app forward:
//
//	win := tela.UseWindow()
//	...
//	desktop.Notify(desktop.Notification{
//	    Title:   "Export finished",
//	    Body:    "notes.pdf was saved in Documents.",
//	    OnClick: func() { win.Show() },
//	    Actions: []desktop.NotificationAction{
//	        {Label: "Open", OnClick: func() { tela.OpenPath(pdf) }},
//	    },
//	})
//
// Call it on the UI thread (a handler, an effect; from a goroutine, wrap
// it in tela.Post). The error says the notification could not be shown:
// no running app, or no notification service (errors.Is(err,
// [ErrUnsupported])), where the app should show the news itself. Tests
// read the notifications with telatest's App.Notifications and click them
// with App.ClickNotification. macOS shows notifications only for an app
// bundle (tela build, tela run): outside one the error wraps
// [ErrUnsupported].
//
// A phone asks the user the first time that the app calls it, and Notify returns
// meanwhile. When the answer is no, OnClose runs, and later calls wrap
// [ErrUnsupported]. A click and an action open the app. It has to run: a phone
// stops an app soon after the user leaves it.
//
// The callbacks live as long as the process, but a notification may stay
// longer. Its Open is what a click then says, to the app started for it or
// to the one that runs:
//
//	desktop.Notify(desktop.Notification{
//	    Title: "Reminder: call Ana",
//	    Open:  "notes:open?id=" + url.QueryEscape(id),
//	})
//	...
//	desktop.UseLaunch(func(l desktop.Launch) {
//	    for _, u := range l.URLs() { openLink(u) }
//	})
//
// Open is a URL with a scheme (not file:) of at most 512 bytes without
// control characters; Notify returns an error for another. The scheme needs
// no registration. The link comes back from outside the process, where
// another program can send one too: check what it names, as with every link,
// and never do because of it what cannot be undone.
//
// On Windows (10 1809 and later) the toasts stay in the Action Center, and
// on macOS in Notification Center: a click starts the app when it is not
// running (Launch.AtStart is set then). The process Windows starts so gets
// "-ToastActivated" from COM, which may add "-Embedding", and Tela removes
// both from os.Args before main runs, so an app that parses its flags never
// sees them.
//
// On Linux the desktop keeps a notification with a link after the process
// ended, and a click starts the app, when the app is installed: by a package of
// tela package (deb, flatpak), or by [RegisterApp], as an AppImage does. It
// needs an app ID with a period ("com.example.notes"), xdg-desktop-portal 1.19
// or a sandbox, and no OnClose. Another notification reaches only the process
// that showed it.
//
// In a browser a click outlives the page in a site built with
// tela build -web -offline, whose service worker shows the notifications: it
// opens the app, or goes to another of its pages, with Open. In any other site,
// and under tela dev -web, clicks end with the page: Open arrives there while it
// runs, and a later click does nothing.
//
// On phones a click reaches only the process that showed the notification: Open
// arrives there while it runs, and a later click only opens the app.
func Notify(n Notification) (ShownNotification, error) {
	if n.Title == "" {
		panic("desktop.Notify: the Notification has no Title; give it a short summary, such as desktop.Notification{Title: \"Export finished\", Body: \"notes.pdf was saved.\"}")
	}
	pn := platformNotification(n)
	if err := checkLinks(pn); err != nil {
		return ShownNotification{}, err
	}
	d, err := running("Notify")
	if err != nil {
		return ShownNotification{}, err
	}
	id, err := d.Services().Notify(pn)
	if err != nil {
		return ShownNotification{}, wrap("Notify", err)
	}
	n.Icon = nil // shown keeps the callbacks, for ever where the OS never says that it closed
	notificationsOf(d).shown[id] = n
	return ShownNotification{d: d, id: id}, nil
}

func platformNotification(n Notification) platform.Notification {
	pn := platform.Notification{Title: n.Title, Body: n.Body, Icon: n.Icon, Open: n.Open, WantClosed: n.OnClose != nil}
	for i, a := range n.Actions {
		if a.Label == "" {
			panic(fmt.Sprintf("desktop.Notify: Actions[%d] has no Label; an action is a button with a text", i))
		}
		pn.Actions = append(pn.Actions, platform.NotificationAction{ID: strconv.Itoa(i + 1), Label: a.Label, Open: a.Open})
	}
	return pn
}

// checkLinks returns the error of the first link of n that cannot be one.
func checkLinks(n platform.Notification) error {
	links := []string{n.Open}
	for _, a := range n.Actions {
		links = append(links, a.Open)
	}
	for _, l := range links {
		if l == "" {
			continue
		}
		if err := platform.CheckNotificationLink(l); err != nil {
			return wrap("Notify", err)
		}
	}
	return nil
}

// notifications holds the callbacks of the notifications an app shows,
// until they close.
type notifications struct {
	d     core.Desktop
	shown map[platform.NotificationID]Notification
}

type notificationsKey struct{}

// notificationsOf returns the app's notifications, listening to their
// events from the first use on.
func notificationsOf(d core.Desktop) *notifications {
	return d.Local(notificationsKey{}, func() any {
		ns := &notifications{d: d, shown: map[platform.NotificationID]Notification{}}
		d.Listen(ns.event)
		return ns
	}).(*notifications)
}

func (ns *notifications) forget(id platform.NotificationID) { delete(ns.shown, id) }

// event runs the callback of a notification event. A click or an action
// ends the notification for the app (the OS closes it), so its OnClose
// does not follow.
func (ns *notifications) event(e platform.Event) {
	ne, ok := e.(platform.NotificationEvent)
	if !ok || ne.Earlier {
		// A click on an earlier run's toast without a link (Windows,
		// ADR-297): its callbacks went with that process, and its ID may
		// be one of this run's.
		return
	}
	n, ok := ns.shown[ne.ID]
	if !ok {
		return
	}
	delete(ns.shown, ne.ID)
	switch ne.Kind {
	case platform.NotificationActivated:
		ns.clicked(n.OnClick, n.Open)
	case platform.NotificationActionInvoked:
		if i, err := strconv.Atoi(ne.Action); err == nil && i >= 1 && i <= len(n.Actions) {
			ns.clicked(n.Actions[i-1].OnClick, n.Actions[i-1].Open)
		}
	case platform.NotificationClosed:
		if n.OnClose != nil {
			n.OnClose()
		}
	}
}

// clicked runs the handler of a click, or without one gives the link to
// UseLaunch as the click on an earlier process's notification does (and to
// SingleInstance, which raises the window).
func (ns *notifications) clicked(f func(), link string) {
	if f != nil {
		f()
		return
	}
	if le, ok := platform.NotificationLaunch(link, false); ok {
		ns.d.Deliver(le)
	}
}
