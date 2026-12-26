//go:build linux

package freedesktop

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/assoc"
)

// Single instance (ADR-209, ADR-210) over the session bus.
//
// The first process of an app owns a well-known bus name derived from
// the app ID (instanceBusName), requested with DBUS_NAME_FLAG_DO_NOT_QUEUE
// on a connection of its own, which it keeps until Close (when Run
// returns) or until it exits; the bus then releases the name. Before
// requesting the name it exports, at the name's object path ("/" and the
// name with '.' as '/' and '-' as '_', as org.freedesktop.Application
// specifies):
//
//   - dev.telaui.Instance.Launch(as args, s dir, s token): a launch
//     forwarded by a second process, delivered as a LaunchEvent
//     (LaunchForwarded).
//   - org.freedesktop.Application (Activate, Open, ActivateAction), so
//     the desktop's own launchers reach the running instance too: a
//     .desktop file with DBusActivatable=true, and tools such as
//     "gapplication launch". Activate is a LaunchEvent without
//     arguments, Open one whose Args are the URIs (file: URIs as local
//     paths, like a command line), both LaunchOpened (the desktop, not a
//     process of the app, asks) and with the platform_data's
//     activation-token (or desktop-startup-id) as Token. The only action
//     is the click on a notification (notifyportal.go); ActivateAction of
//     another is an error. With the app's D-Bus service file, which the
//     packages and desktop.RegisterApp write (package assoc), the bus starts
//     the app for these calls.
//
// An app that is not a single instance takes the name too when it has a service
// file (SetAppID), and the bus calls it instead of starting another process.
//
// The call that started the process (D-Bus activation) has AtStart: the bus
// holds it until the name has an owner, and activationFence tells it from
// the calls that come later.
//
// A second process finds the name taken, calls Launch on its owner with
// its own platform.Launch (the caller gives CurrentLaunch, whose Token is
// XDG_ACTIVATION_TOKEN or DESKTOP_STARTUP_ID), closes its connection and
// returns false. When the owner exits between the two steps, the second
// process tries to take the name again.

const (
	ifaceInstance    = "dev.telaui.Instance"
	ifaceApplication = "org.freedesktop.Application"
)

// instanceState holds the claims of a Desktop. UI thread only.
type instanceState struct {
	conns map[string]*dbus.Conn // app ID to the connection owning its name
}

// ClaimInstance makes this process the single instance of appID (see the
// comment at the top of the file). Without a session bus it returns an
// ErrUnsupported error, and the app runs on its own.
func (d *Desktop) ClaimInstance(appID string, launch platform.Launch) (bool, error) {
	platform.CheckAppID("ClaimInstance", appID)
	if d.isClosed() {
		return false, errClosed
	}
	name := instanceBusName(appID)
	for range 3 {
		conn, err := d.ownInstance(appID)
		if err != nil {
			return false, fmt.Errorf("freedesktop: ClaimInstance: %w", err)
		}
		if conn == nil {
			return true, nil
		}
		err = forwardLaunch(conn, name, busNamePath(name), launch)
		conn.Close()
		if err == nil {
			return false, nil
		}
		if !ownerGone(err) {
			return false, fmt.Errorf("freedesktop: ClaimInstance: the running instance of %s (bus name %s) did not take the launch: %w", appID, name, err)
		}
	}
	return false, fmt.Errorf("freedesktop: ClaimInstance: the owner of the bus name %s keeps going away", name)
}

// ownInstance takes the bus name of appID, unless this process has it. When
// another process has it, ownInstance returns the connection that asked, to call
// that process with, and the caller closes it. UI thread.
func (d *Desktop) ownInstance(appID string) (taken *dbus.Conn, err error) {
	if d.instances.conns[appID] != nil {
		return nil, nil
	}
	name := instanceBusName(appID)
	fence := &activationFence{}
	conn, err := d.dial(dbus.WithIncomingInterceptor(fence.incoming))
	if err != nil {
		return nil, err
	}
	if err := d.exportInstance(conn, busNamePath(name), fence); err != nil {
		conn.Close()
		return nil, fmt.Errorf("cannot export the launch method: %w", err)
	}
	reply, err := requestName(conn, name)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("cannot request the bus name %s: %w", name, err)
	}
	if reply != dbus.RequestNameReplyPrimaryOwner && reply != dbus.RequestNameReplyAlreadyOwner {
		return conn, nil
	}
	if d.instances.conns == nil {
		d.instances.conns = map[string]*dbus.Conn{}
	}
	d.instances.conns[appID] = conn
	fence.raise(conn)
	return nil, nil
}

// answersClicks reports whether the clicks on the app's portal notifications
// come to this process: it has the app's bus name, or could take it.
func (d *Desktop) answersClicks(appID string) bool {
	conn, err := d.ownInstance(appID)
	if conn != nil {
		conn.Close()
	}
	return conn == nil && err == nil
}

// activationFence tells which calls came with the process's start: those
// that D-Bus held until the app had its name. The bus sends them as it gives
// the name, before it reads the connection's next message, so they are the
// ones that arrive before the reply to a call made right after the claim
// (raise). It needs no DBUS_STARTER_ADDRESS, which a bus that starts
// services through systemd does not set and the children of a service
// inherit.
//
// incoming runs on the connection's reader, in the order of the bus; the
// methods run later, each on a goroutine of its own, and ask atStart.
type activationFence struct {
	mu             sync.Mutex
	raised, passed bool
	held           map[heldCall]bool
}

// heldCall identifies a method call of the bus.
type heldCall struct {
	sender string
	serial uint32
}

func callOf(msg *dbus.Message) heldCall {
	sender, _ := msg.Headers[dbus.FieldSender].Value().(string)
	return heldCall{sender, msg.Serial()}
}

// incoming sees every message before it is handled.
func (f *activationFence) incoming(msg *dbus.Message) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch msg.Type {
	case dbus.TypeMethodCall:
		if iface, _ := msg.Headers[dbus.FieldInterface].Value().(string); !f.passed && iface == ifaceApplication {
			if f.held == nil {
				f.held = map[heldCall]bool{}
			}
			f.held[callOf(msg)] = true
		}
	case dbus.TypeMethodReply, dbus.TypeError:
		// The claim has no other call left to be answered.
		if f.raised {
			f.passed = true
		}
	}
}

// raise asks the bus anything, without waiting for it: its answer ends the
// start. Called once the name is owned.
func (f *activationFence) raise(conn *dbus.Conn) {
	f.mu.Lock()
	f.raised = true
	f.mu.Unlock()
	conn.BusObject().Go(busIface+".GetId", 0, make(chan *dbus.Call, 1))
}

// atStart reports, once, whether msg came with the start.
func (f *activationFence) atStart(msg *dbus.Message) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := callOf(msg)
	held := f.held[c]
	delete(f.held, c)
	return held
}

// closeInstances releases the bus names. UI thread, from Close.
func (d *Desktop) closeInstances() {
	for id, conn := range d.instances.conns {
		conn.Close()
		delete(d.instances.conns, id)
	}
}

// requestName asks for name without queueing, with a timeout.
func requestName(conn *dbus.Conn, name string) (dbus.RequestNameReply, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var r uint32
	err := conn.BusObject().CallWithContext(ctx, busIface+".RequestName", 0, name, uint32(dbus.NameFlagDoNotQueue)).Store(&r)
	return dbus.RequestNameReply(r), err
}

// forwardLaunch calls Launch on the instance that owns name.
func forwardLaunch(conn *dbus.Conn, name string, path dbus.ObjectPath, l platform.Launch) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	args := l.Args
	if args == nil {
		args = []string{}
	}
	return conn.Object(name, path).CallWithContext(ctx, ifaceInstance+".Launch", 0, args, l.Dir, l.Token).Err
}

// ownerGone reports whether a call failed because nobody owns the name
// any more.
func ownerGone(err error) bool {
	var derr dbus.Error
	if errors.As(err, &derr) {
		return derr.Name == "org.freedesktop.DBus.Error.ServiceUnknown" || derr.Name == "org.freedesktop.DBus.Error.NameHasNoOwner"
	}
	return false
}

// exportInstance exports the Launch method and org.freedesktop.Application
// at path; incoming calls run on godbus goroutines and queue LaunchEvents.
func (d *Desktop) exportInstance(conn *dbus.Conn, path dbus.ObjectPath, fence *activationFence) error {
	launch := func(l platform.Launch, src platform.LaunchSource, atStart bool) {
		if len(l.Args) == 0 {
			l.Args = nil
		}
		d.push(item{ev: platform.LaunchEvent{Launch: l, Source: src, AtStart: atStart}})
	}
	if err := conn.ExportMethodTable(map[string]any{
		"Launch": func(args []string, dir, token string) *dbus.Error {
			launch(platform.Launch{Args: args, Dir: dir, Token: token}, platform.LaunchForwarded, false)
			return nil
		},
	}, path, ifaceInstance); err != nil {
		return err
	}
	if err := conn.ExportMethodTable(map[string]any{
		"Activate": func(msg dbus.Message, data map[string]dbus.Variant) *dbus.Error {
			launch(platform.Launch{Token: platformDataToken(data)}, platform.LaunchOpened, fence.atStart(&msg))
			return nil
		},
		"Open": func(msg dbus.Message, uris []string, data map[string]dbus.Variant) *dbus.Error {
			args := make([]string, len(uris))
			for i, u := range uris {
				args[i] = u
				if p, err := uriPath(u); err == nil {
					args[i] = p
				}
			}
			launch(platform.Launch{Args: args, Token: platformDataToken(data)}, platform.LaunchOpened, fence.atStart(&msg))
			return nil
		},
		"ActivateAction": func(msg dbus.Message, action string, params []dbus.Variant, data map[string]dbus.Variant) *dbus.Error {
			if action == noteAction {
				d.onPortalClick(params, platformDataToken(data), fence.atStart(&msg))
				return nil
			}
			return dbus.NewError("org.freedesktop.DBus.Error.NotSupported", []any{fmt.Sprintf("the app has no action %q", action)})
		},
	}, path, ifaceApplication); err != nil {
		return err
	}
	return exportIntrospection(conn, path, instanceIntrospection(path))
}

// instanceIntrospection returns the introspection data of the object at
// path: what introspect.NewIntrospectable would write, without
// encoding/xml's encoder.
func instanceIntrospection(path dbus.ObjectPath) string {
	return `<!DOCTYPE node PUBLIC "-//freedesktop//DTD D-BUS Object Introspection 1.0//EN"
	 "http://www.freedesktop.org/standards/dbus/1.0/introspect.dtd"><node name="` + string(path) + `">` +
		`<interface name="org.freedesktop.DBus.Introspectable">` +
		`<method name="Introspect"><arg name="out" type="s" direction="out"></arg></method></interface>` +
		`<interface name="` + ifaceInstance + `">` +
		`<method name="Launch"><arg name="args" type="as" direction="in"></arg><arg name="dir" type="s" direction="in"></arg>` +
		`<arg name="token" type="s" direction="in"></arg></method></interface>` +
		`<interface name="` + ifaceApplication + `">` +
		`<method name="Activate"><arg name="platform_data" type="a{sv}" direction="in"></arg></method>` +
		`<method name="Open"><arg name="uris" type="as" direction="in"></arg>` +
		`<arg name="platform_data" type="a{sv}" direction="in"></arg></method>` +
		`<method name="ActivateAction"><arg name="action_name" type="s" direction="in"></arg>` +
		`<arg name="parameter" type="av" direction="in"></arg><arg name="platform_data" type="a{sv}" direction="in"></arg></method></interface>` +
		`<interface name="org.freedesktop.DBus.Peer"><method name="Ping"></method>` +
		`<method name="GetMachineId"><arg name="machine_uuid" type="s" direction="out"></arg></method></interface></node>`
}

// exportIntrospection answers org.freedesktop.DBus.Introspectable at path
// with xml. Every object is exported with ExportMethodTable and never with
// conn.Export, which finds methods by reflection: the linker then keeps every
// exported method of the program, 5.5 MB in each app that imports package
// desktop (TestNoReflectMethod of examples/kit).
func exportIntrospection(conn *dbus.Conn, path dbus.ObjectPath, xml string) error {
	return conn.ExportMethodTable(map[string]any{
		"Introspect": func() (string, *dbus.Error) { return xml, nil },
	}, path, "org.freedesktop.DBus.Introspectable")
}

// platformDataToken returns the activation token of an
// org.freedesktop.Application call's platform_data.
func platformDataToken(data map[string]dbus.Variant) string {
	for _, k := range [...]string{"activation-token", "desktop-startup-id"} {
		if t, ok := data[k].Value().(string); ok && t != "" {
			return t
		}
	}
	return ""
}

// instanceBusName returns the well-known bus name of an app ID: the ID
// itself when it is a valid bus name (reverse DNS, "com.example.Notes"),
// else a name derived from it deterministically:
//
//	dev.telaui.Instance.h<8 hex digits>_<sanitized ID>
//
// where the hex digits are the first four bytes of the SHA-256 of the ID
// (so IDs that sanitize alike still differ) and the sanitized ID is the
// ID's bytes with every byte other than an ASCII letter, digit or '_'
// replaced by '_', cut to 200 bytes ("notes" gives
// "dev.telaui.Instance.h<hash>_notes").
func instanceBusName(appID string) string {
	if assoc.ValidBusName(appID) {
		return appID
	}
	sum := sha256.Sum256([]byte(appID))
	var b strings.Builder
	b.WriteString("dev.telaui.Instance.h")
	b.WriteString(hex.EncodeToString(sum[:4]))
	b.WriteByte('_')
	for i := 0; i < len(appID) && i < 200; i++ {
		c := appID[i]
		if isBusNameChar(c) && c != '-' {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func isBusNameChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-'
}

// busNamePath is the object path of a bus name, as
// org.freedesktop.Application specifies: "/" and the name with '.' as
// '/' and '-' as '_' ("/com/example/Notes").
func busNamePath(name string) dbus.ObjectPath {
	return dbus.ObjectPath("/" + strings.NewReplacer(".", "/", "-", "_").Replace(name))
}

// closeIntegration ends the phase-13 services: the shortcut session and
// the instance claims. UI thread, from Close.
func (d *Desktop) closeIntegration() {
	d.closeShortcuts()
	d.closeInstances()
}
