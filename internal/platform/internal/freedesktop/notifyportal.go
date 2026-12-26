//go:build linux

package freedesktop

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"image/png"
	"strconv"
	"strings"
	"sync"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/assoc"
)

// Notifications that outlive the process (ADR-432), through
// org.freedesktop.portal.Notification.
//
// GNOME Shell drops the notifications of org.freedesktop.Notifications when the
// connection that sent them closes, and Plasma sends their clicks to nobody.
// Those of the portal belong to the app, and a click on an action "app.x" is a
// call to ActivateAction of org.freedesktop.Application at the app's bus name:
// the process that owns the name gets it, or D-Bus starts the app for it. Each
// action carries as its target the run and the notification it belongs to and
// its link, so a click reaches the callbacks of the process that showed it, and
// the link any other.
//
// The portal never tells that a notification closed, so it has only those that
// lose more without it: with a link, and without an OnClose
// (Notification.WantClosed). It also needs all of this, or the notification goes
// the usual way, as a program started with go run always does:
//
//   - a service file of the app's ID, so that the bus can start it;
//   - the bus name, which another process of an app that is not a single
//     instance may have: the clicks would go there;
//   - the app's ID known to the portal, which a program outside a sandbox tells
//     it with the Registry (1.19 and later, with the desktop entry). An older
//     portal guesses it, and a click with a wrong one goes nowhere.

const (
	ifaceNotification = "org.freedesktop.portal.Notification"
	// noteAction is the action of the app that the clicks activate.
	noteAction = "notification"
	// portalIconMax is the largest side of a picture that
	// xdg-desktop-portal-validate-icon takes in a notification.
	portalIconMax = 512
)

// portalNotes is the connection of the portal's notifications. UI thread.
type portalNotes struct {
	conn     *dbus.Conn
	id       string // the app ID that conn registered
	reloaded string // the app ID for which the bus read its service files again
}

// noteRun tells this process's notifications from those of the others.
var noteRun = sync.OnceValue(func() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
})

// outlives reports whether n has a use after the process ended.
func outlives(n platform.Notification) bool {
	if n.WantClosed {
		return false
	}
	for _, a := range n.Actions {
		if a.Open != "" {
			return true
		}
	}
	return n.Open != ""
}

// notePortal returns the connection to send the app's notifications to the
// portal with, or nil when they cannot outlive the process. UI thread.
func (d *Desktop) notePortal() *dbus.Conn {
	id := d.appID()
	if !assoc.ValidBusName(id) || !d.startsApp(id) || !d.answersClicks(id) {
		return nil
	}
	p := &d.portalNotes
	if p.conn != nil && p.conn.Connected() && p.id == id {
		return p.conn
	}
	if _, _, err := d.portal(ifaceNotification); err != nil {
		return nil
	}
	// A connection of its own: the Registry takes no ID from one that already
	// called the portal, as the main one did for the settings.
	conn, err := d.dial()
	if err != nil {
		return nil
	}
	if known, err := registerApp(conn, id); err != nil || !known {
		conn.Close()
		return nil
	}
	d.closePortalNotes()
	p.conn, p.id = conn, id
	return conn
}

func (d *Desktop) closePortalNotes() {
	if d.portalNotes.conn != nil {
		d.portalNotes.conn.Close()
		d.portalNotes.conn = nil
	}
}

// startsApp reports whether the bus can start the app id. A bus that does not
// know the service file yet (RegisterApp has just made the first one, in a
// folder that the bus did not watch) is told to look again, once.
func (d *Desktop) startsApp(id string) bool {
	conn, err := d.bus()
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	if names, err := activatableNames(ctx, conn, &d.activatable); err != nil || names[id] {
		return err == nil
	}
	if d.portalNotes.reloaded == id || !assoc.DBusServiceInstalled(surfaceDirs(), id) {
		return false
	}
	d.portalNotes.reloaded = id
	if conn.BusObject().CallWithContext(ctx, busIface+".ReloadConfig", 0).Err != nil {
		return false
	}
	d.activatable = nil
	names, _ := activatableNames(ctx, conn, &d.activatable)
	return names[id]
}

// notifyPortal sends n to the portal; when the portal refuses it, it goes to
// the notification server. UI thread.
func (d *Desktop) notifyPortal(conn *dbus.Conn, n platform.Notification) platform.NotificationID {
	d.lastNote++
	id := d.lastNote
	nt := &note{portal: true}
	action := dbus.MakeVariant("app." + noteAction)
	target := func(button int, link string) dbus.Variant { // 0: the notification itself
		return dbus.MakeVariant(fmt.Sprintf("%s %d %d %s", noteRun(), id, button, link))
	}
	msg := map[string]dbus.Variant{
		"title":                 dbus.MakeVariant(n.Title),
		"body":                  dbus.MakeVariant(n.Body),
		"default-action":        action,
		"default-action-target": target(0, n.Open),
	}
	var buttons []map[string]dbus.Variant
	for i, a := range n.Actions {
		nt.actions = append(nt.actions, a.ID)
		buttons = append(buttons, map[string]dbus.Variant{
			"label": dbus.MakeVariant(a.Label), "action": action, "target": target(i+1, a.Open),
		})
	}
	if buttons != nil {
		msg["buttons"] = dbus.MakeVariant(buttons)
	}
	if len(n.Icon) > 0 {
		var b bytes.Buffer
		icon := platform.PickIcon(n.Icon, notificationIconSide)
		// The portal refuses a notification whose picture is larger.
		if max(icon.Bounds().Dx(), icon.Bounds().Dy()) <= portalIconMax && png.Encode(&b, icon) == nil {
			// Version 2 prefers a sealed descriptor, and takes these too, the
			// only ones of version 1 (xdg-desktop-portal-gtk, Plasma).
			msg["icon"] = dbus.MakeVariant(struct {
				Kind string
				Data dbus.Variant
			}{"bytes", dbus.MakeVariant(b.Bytes())})
		}
	}
	d.mu.Lock()
	d.notes[id] = nt
	d.mu.Unlock()
	ch := make(chan *dbus.Call, 1)
	conn.Object(portalName, portalPath).Go(ifaceNotification+".AddNotification", 0, ch, portalNoteID(id), msg)
	go func() {
		if c := <-ch; c.Err != nil {
			d.push(item{fn: func() { d.portalRefused(id, n) }})
		}
	}()
	return id
}

// portalNoteID is the portal's name of a notification, which no other run of
// the app may use: the same name replaces the notification.
func portalNoteID(id platform.NotificationID) string { return fmt.Sprintf("%s-%d", noteRun(), id) }

// portalRefused shows the notification id with the notification server, unless
// the app closed it meanwhile. UI thread.
func (d *Desktop) portalRefused(id platform.NotificationID, n platform.Notification) {
	d.mu.Lock()
	open := d.notes[id] != nil
	delete(d.notes, id)
	d.mu.Unlock()
	if open {
		_ = d.notifyServer(id, n)
	}
}

// onPortalClick handles the ActivateAction of a click, with the target that
// notifyPortal made. Any program can call it: a run is a secret of its process, and
// NotificationLaunch checks the link. godbus goroutine.
func (d *Desktop) onPortalClick(params []dbus.Variant, token string, atStart bool) {
	if len(params) == 0 {
		return
	}
	target, _ := params[0].Value().(string)
	f := strings.SplitN(target, " ", 4)
	if len(f) != 4 {
		return
	}
	n, err1 := strconv.ParseUint(f[1], 10, 32)
	action, err2 := strconv.Atoi(f[2])
	if err1 != nil || err2 != nil || action < 0 {
		return
	}
	id := platform.NotificationID(n)
	if token != "" {
		d.setActivationToken(token)
	}
	if f[0] != noteRun() {
		// Without a link there is nothing to say: the app started, or runs.
		if le, ok := platform.NotificationLaunch(f[3], atStart); ok {
			le.Launch.Token = token
			d.push(item{ev: le})
		}
		return
	}
	d.mu.Lock()
	nt := d.notes[id]
	if nt == nil || action > len(nt.actions) {
		d.mu.Unlock()
		return // closed by the app
	}
	delete(d.notes, id)
	d.mu.Unlock()
	ev := platform.NotificationEvent{ID: id, Kind: platform.NotificationActivated}
	if action > 0 {
		ev.Kind, ev.Action = platform.NotificationActionInvoked, nt.actions[action-1]
	}
	d.push(item{ev: ev})
}
