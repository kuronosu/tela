//go:build linux

package freedesktop

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/platform"
)

// What the app holds of the session (ADR-375): the screen on (KeepAwake), and a
// logout (unsaved.go).
//
// Each has a connection and a goroutine of its own, so that the UI thread waits
// for no bus and that an app without them has neither. It ends with the
// request's Close or UnInhibit; closing the connection ends it too, as it does
// when the process dies: the portal and the ScreenSaver services watch for that.
//
// What the services do:
//
//   - The portal answers the call before its backend, and the Request's Response
//     tells what the backend said: 0 for held. A user's setting may forbid it
//     to the app, and then nothing comes.
//   - xdg-desktop-portal-gtk, the backend of GNOME and of most wlroots
//     desktops, asks GNOME's session, which refuses an empty reason. Without
//     GNOME it asks org.freedesktop.ScreenSaver, and refuses all but idle: so
//     idle is asked for alone when it is refused with suspend.
//   - sway's portals.conf turns the portal's Inhibit off, for programs to use
//     Wayland's idle-inhibit, which KeepAwakeOr's own is for.
//   - GNOME, KDE, hypridle and others own org.freedesktop.ScreenSaver.

const (
	ifaceInhibit = "org.freedesktop.portal.Inhibit"

	screenSaverName = "org.freedesktop.ScreenSaver"
	screenSaverPath = dbus.ObjectPath("/org/freedesktop/ScreenSaver")
)

// The portal's flags.
const (
	inhibitLogout  = uint32(1)
	inhibitSuspend = uint32(4)
	inhibitIdle    = uint32(8)
)

// inhibitRetry is the first wait before asking again when the service that held
// went away (it was updated, or the desktop's shell restarted); it doubles, up
// to inhibitRetries waits in a row.
const (
	inhibitRetry   = time.Second
	inhibitRetries = 5
)

// errLeft is of a service that left the bus while it was asked: it may have
// started again, as one that held.
var errLeft = unsupported("the service left the session bus before it answered")

// awake is a KeepAwake in force. UI thread.
type awake struct {
	end func()
	// own is the backend's way (KeepAwakeOr) once it does it, nil before.
	own func(on bool) error
}

var _ platform.AwakeDesktop = (*Desktop)(nil)

// KeepAwake: see platform.AwakeDesktop.
func (d *Desktop) KeepAwake(on bool, reason string, failed func(error)) error {
	return d.KeepAwakeOr(on, reason, failed, nil)
}

// KeepAwakeOr is KeepAwake with the backend's own way of doing it, if it is not
// nil, for a session where no service on the bus does. UI thread.
func (d *Desktop) KeepAwakeOr(on bool, reason string, failed func(error), own func(on bool) error) error {
	switch a := d.awake; {
	case on == (a != nil):
		return nil
	case !on:
		d.awake = nil
		a.end()
		if a.own != nil {
			_ = a.own(false)
		}
		return nil
	case d.isClosed():
		return errClosed
	}
	a := &awake{end: func() {}}
	useOwn := func(err error) error {
		if own == nil {
			return err
		}
		if e := own(true); e != nil {
			return fmt.Errorf("%w; %w", err, e)
		}
		a.own = own
		return nil
	}
	if d.address() == "" {
		if err := useOwn(unsupported("no D-Bus session bus")); err != nil {
			return err
		}
		d.awake = a
		return nil
	}
	if reason == "" {
		reason = d.strings.Get(platform.StringAwakeReason, "The app keeps the screen on")
	}
	d.awake = a
	a.end = d.inhibit([]uint32{inhibitIdle | inhibitSuspend, inhibitIdle}, true, reason, func(err error) {
		if d.awake != a {
			return // turned off meanwhile
		}
		if err = useOwn(err); err == nil {
			return
		}
		d.awake = nil
		if failed != nil {
			failed(err)
		}
	})
	return nil
}

// inhibit holds the first of flags that the portal takes, or else, with
// screenSaver, asks org.freedesktop.ScreenSaver, until end is called or the
// Desktop closes. lost runs on the UI thread, once, when nothing holds it (any
// more).
func (d *Desktop) inhibit(flags []uint32, screenSaver bool, reason string, lost func(error)) (end func()) {
	ctx, cancel := context.WithCancel(d.life)
	app := d.appID()
	go func() {
		defer cancel()
		for wait, tries, ever := d.inhibitRetry, 0, false; ; wait *= 2 {
			held, err := d.hold(ctx, app, flags, screenSaver, reason)
			switch {
			case held:
				wait, tries, ever = d.inhibitRetry, 0, true
			case errors.Is(err, errLeft):
				ever = true
			}
			if ctx.Err() != nil {
				return
			}
			if tries++; !ever || tries > inhibitRetries {
				d.push(item{fn: func() { lost(err) }})
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
		}
	}()
	return cancel
}

// hold asks for the inhibition, and returns once it is over: because ctx is
// done, or with why it is not held, and whether it was.
func (d *Desktop) hold(ctx context.Context, app string, flags []uint32, screenSaver bool, reason string) (held bool, err error) {
	conn, err := d.dial()
	if err != nil {
		return false, err
	}
	defer conn.Close()
	i := &inhibitor{conn: conn, ctx: ctx, signals: make(chan *dbus.Signal, 64)}
	conn.Signal(i.signals)
	if screenSaver {
		if err := i.follow(screenSaverName); err != nil {
			return false, unsupported("cannot follow %s (%v)", screenSaverName, err)
		}
	}
	// So that GNOME can name the app, which has to come before any other call to
	// the portal. Without a desktop entry it is refused, and the app has no name.
	_ = registerHostApp(conn, app)
	service, err := i.portal(flags, reason)
	if screenSaver && (err != nil || i.silent) && ctx.Err() == nil {
		// Both, when the portal did not say that it does: one more does no harm.
		if e := i.screenSaver(app, reason); e == nil {
			service, err = screenSaverName, nil
		} else if err != nil {
			err = fmt.Errorf("%w; %w", err, e)
		}
	}
	defer i.release()
	if err != nil {
		return false, err
	}
	for {
		select {
		case <-ctx.Done():
			return true, nil
		case s, ok := <-i.signals:
			switch {
			case !ok:
				return true, unsupported("the D-Bus connection closed")
			case s.Name != busIface+".NameOwnerChanged" || len(s.Body) != 3:
			case s.Body[0] == service && s.Body[2] == "":
				return true, unsupported("%s left the session bus", service)
			case s.Body[0] == screenSaverName && s.Body[2] != "":
				// A new one does not know what the portal's backend asked of
				// the old: the desktop's shell, or hypridle, started again.
				return true, unsupported("%s started again", screenSaverName)
			}
		}
	}
}

// inhibitor is one attempt to hold an inhibition, of its goroutine. Its calls
// end by themselves (callTimeout) and not with ctx: a service that answers late
// did hold it, which release ends.
type inhibitor struct {
	conn    *dbus.Conn
	ctx     context.Context
	signals chan *dbus.Signal
	silent  bool // the portal took the call, and its backend did not answer
	undo    []func()
}

// noReply is the error of the bus for a call whose service left without an
// answer.
const noReply = "org.freedesktop.DBus.Error.NoReply"

func (i *inhibitor) release() {
	for _, f := range i.undo {
		f()
	}
}

func (i *inhibitor) call(name string, path dbus.ObjectPath, method string, args ...any) *dbus.Call {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return i.conn.Object(name, path).CallWithContext(ctx, method, 0, args...)
}

// follow has the signals tell when service leaves the bus.
func (i *inhibitor) follow(service string) error {
	return addMatch(i.conn, dbus.WithMatchInterface(busIface), dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, service))
}

// portal asks the portal for the first of flags that it takes.
func (i *inhibitor) portal(flags []uint32, reason string) (service string, err error) {
	var activatable map[string]bool
	var versions map[string]uint32
	if _, err := portalVersion(i.conn, ifaceInhibit, &activatable, &versions); err != nil {
		return "", err
	}
	// Before the calls: the answer may come before the reply.
	err = addMatch(i.conn, dbus.WithMatchInterface(ifaceRequest), dbus.WithMatchMember("Response"))
	if err == nil {
		err = i.follow(portalName)
	}
	if err != nil {
		return "", unsupported("cannot subscribe to the portal's signals (%v)", err)
	}
	for n, f := range flags {
		if err = i.ctx.Err(); err != nil {
			break
		}
		if err = i.request(f, fmt.Sprintf("tela_inhibit%d", n), reason); err == nil {
			return portalName, nil
		}
		if err == errLeft {
			break
		}
	}
	return "", err
}

// request makes one call of the portal's Inhibit and waits for its answer.
func (i *inhibitor) request(flags uint32, token, reason string) error {
	var handle dbus.ObjectPath
	if err := i.call(portalName, portalPath, ifaceInhibit+".Inhibit", "", flags, map[string]dbus.Variant{
		"handle_token": dbus.MakeVariant(token),
		"reason":       dbus.MakeVariant(reason),
	}).Store(&handle); err != nil {
		if de, ok := errors.AsType[dbus.Error](err); ok && de.Name == noReply {
			return errLeft
		}
		return unsupported("the portal's Inhibit failed (%v)", err)
	}
	end := func() { i.call(portalName, handle, ifaceRequest+".Close") }
	late := time.NewTimer(callTimeout)
	defer late.Stop()
	for {
		select {
		case <-i.ctx.Done():
			i.undo = append(i.undo, end)
			return nil
		case <-late.C:
			i.silent = true
			i.undo = append(i.undo, end)
			return nil
		case s, ok := <-i.signals:
			if !ok {
				return unsupported("the D-Bus connection closed")
			}
			if s.Name == busIface+".NameOwnerChanged" && len(s.Body) == 3 && s.Body[0] == portalName && s.Body[2] == "" {
				return errLeft
			}
			if s.Name != ifaceRequest+".Response" || s.Path != handle {
				continue
			}
			var code uint32
			var results map[string]dbus.Variant
			if dbus.Store(s.Body, &code, &results) != nil || code != 0 {
				return unsupported("the desktop refused to inhibit (flags %d, portal response %d)", flags, code)
			}
			i.undo = append(i.undo, end)
			return nil
		}
	}
}

// screenSaver asks org.freedesktop.ScreenSaver.
func (i *inhibitor) screenSaver(app, reason string) error {
	var activatable map[string]bool
	if !hasName(i.conn, screenSaverName, &activatable) {
		return unsupported("no %s on the session bus", screenSaverName)
	}
	var cookie uint32
	if err := i.call(screenSaverName, screenSaverPath, screenSaverName+".Inhibit", app, reason).Store(&cookie); err != nil {
		var de dbus.Error
		if errors.As(err, &de) {
			return unsupported("%s refused (%v)", screenSaverName, err)
		}
		return unsupported("%s does not answer (%v)", screenSaverName, err)
	}
	i.undo = append(i.undo, func() { i.call(screenSaverName, screenSaverPath, screenSaverName+".UnInhibit", cookie) })
	return nil
}
