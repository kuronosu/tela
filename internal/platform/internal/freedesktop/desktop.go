//go:build linux

package freedesktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/platform"
)

// Options configures a Desktop. Wake, Post and Event are required.
type Options struct {
	// AppID identifies the app to the services until SetAppID changes it:
	// the GlobalShortcuts portal's registration, the notifications' app
	// name and desktop-entry hint, the tray items' Id and Title. ""
	// means platform.DefaultAppID().
	AppID string
	// Wake unblocks the backend's wait so that its loop calls Dispatch.
	// It is called from godbus goroutines, must not block, and may
	// coalesce.
	Wake func()
	// Post queues a callback to run on the UI thread from the loop's next
	// delivery pass (internal/loop Loop.Post). Called from Dispatch only.
	Post func(func())
	// Event queues an app-scoped event (NotificationEvent, TrayEvent) for
	// the handler (internal/loop Loop.Enqueue with a nil window). Called
	// from Dispatch only.
	Event func(platform.Event)
	// Parent returns the XDG Desktop Portal parent window identifier of a
	// window ("x11:<hex XID>"), or "" when there is none. It is the
	// synchronous form of Prepare, used when Prepare is nil, and gives no
	// activation tokens. nil means "" for every window.
	Parent func(platform.Window) string
	// Prepare, when set, gets what a portal request needs before it is
	// sent, where that takes a compositor round trip (Wayland): the parent
	// window identifier of w ("wayland:<exported handle>"; "" when w is
	// nil or has none) and, when token is true, an XDG activation token
	// for the application the request opens ("" for none), which the
	// portal passes on so that it may take the focus. It calls done
	// exactly once on the UI thread, before it returns or later (never
	// from another goroutine). The request waits for it: nothing is sent
	// until done runs.
	Prepare func(w platform.Window, token bool, done func(parent, token string))
	// Focused returns the app's focused window, or nil: the parent of the
	// portal requests the app makes without a window (BindShortcuts of
	// the GlobalShortcuts portal, whose dialog asks the user). nil means
	// no parent. UI thread.
	Focused func() platform.Window
	// Address is the D-Bus address of the session bus. "" means the
	// session's: $DBUS_SESSION_BUS_ADDRESS, else $XDG_RUNTIME_DIR/bus (the
	// bus is never autolaunched). Tests point it at a private bus.
	Address string
	// SystemAddress is the D-Bus address of the system bus. "" means
	// $DBUS_SYSTEM_BUS_ADDRESS, else its usual socket. Tests point it at a
	// private bus.
	SystemAddress string
	// Opener is the command OpenURI and OpenPath run with the target as
	// its only argument when there is no portal. "" means xdg-open.
	Opener string
	// Now is the backend's clock (platform.Backend.Now), which stamps
	// ShortcutEvents. It is called from godbus goroutines. nil stamps 0.
	Now func() time.Duration
	// Getenv reads the environment variable XDG_CURRENT_DESKTOP, which
	// chooses between GNOME's and KDE's font settings, once in New. nil
	// means os.Getenv; tests set it.
	Getenv func(key string) string
}

// D-Bus names used by the services.
const (
	portalName = "org.freedesktop.portal.Desktop"
	portalPath = dbus.ObjectPath("/org/freedesktop/portal/desktop")

	ifaceOpenURI     = "org.freedesktop.portal.OpenURI"
	ifaceFileChooser = "org.freedesktop.portal.FileChooser"
	ifaceRequest     = "org.freedesktop.portal.Request"

	notificationsName  = "org.freedesktop.Notifications"
	notificationsPath  = dbus.ObjectPath("/org/freedesktop/Notifications")
	notificationsIface = "org.freedesktop.Notifications"

	watcherName  = "org.kde.StatusNotifierWatcher"
	watcherPath  = dbus.ObjectPath("/StatusNotifierWatcher")
	watcherIface = "org.kde.StatusNotifierWatcher"

	busIface = "org.freedesktop.DBus"
)

// callTimeout bounds the synchronous calls made on the UI thread
// (presence checks, adding match rules, reading a portal version). The
// first portal call may start the portal through D-Bus activation, which
// takes longer than a bus daemon round trip.
const callTimeout = 5 * time.Second

// Desktop is the platform.Desktop of the Linux backends. Create it with
// New; the backend calls Dispatch on every loop iteration and Close when
// Run returns.
type Desktop struct {
	opts Options

	// UI thread only.
	pre            *prefetch         // the settings read taken from PrefetchSettings, until it ends (prefetch.go)
	conn           *dbus.Conn        // the session bus; nil until first use
	activatable    map[string]bool   // ListActivatableNames, read once per connection
	versions       map[string]uint32 // portal interface versions (0: missing)
	caps           map[string]bool   // notification server capabilities; nil until read
	notifyMatched  bool              // the Notifications match rule is installed
	watcherMatched bool              // the watcher NameOwnerChanged rule is installed
	tokens         uint64            // portal request handle tokens
	lastNote       platform.NotificationID
	lastTray       platform.TrayID
	media          *mediaPlayer // the media session's player (mpris.go), nil without one
	strings        platform.Strings
	awake          *awake        // KeepAwake (inhibit.go), nil while it is off
	inhibitRetry   time.Duration // the constant, but in tests
	network        networkState
	unsaved        unsavedState // unsaved.go

	// mu guards what godbus goroutines touch too.
	mu       sync.Mutex
	closed   bool
	inbox    []item
	requests map[dbus.ObjectPath]*request
	notes    map[platform.NotificationID]*note
	byServer map[uint32]platform.NotificationID
	trays    map[platform.TrayID]*tray
	token    string    // the latest activation token
	tokenAt  time.Time // when it arrived
	// lastAsync is the latest failure reportAsync reported.
	lastAsync error

	// idMu guards id, the app ID (Options.AppID, then SetAppID), which
	// the shortcut worker and godbus goroutines read (appid.go).
	idMu sync.Mutex
	id   string

	// life is done when Close was called (location.go).
	life context.Context
	end  context.CancelFunc

	// kdeFonts prefers KDE's font settings to GNOME's: the desktop is
	// KDE (settings.go). Set by New, then only read.
	kdeFonts bool

	// Phase 13 (settings.go, shortcuts.go, instance.go).
	settings  settingsState
	shortcuts shortcutService
	instances instanceState

	portalNotes portalNotes // notifyportal.go
}

// item is a unit of work for the UI thread: a callback or an app-scoped
// event.
type item struct {
	fn func()
	ev platform.Event
	// ok, when set, tells at the delivery whether ev still holds.
	ok func() bool
}

var _ platform.Desktop = (*Desktop)(nil)

// New returns the desktop services. It does no I/O: the session bus is
// connected on the first call that needs it.
func New(opts Options) *Desktop {
	if opts.Wake == nil || opts.Post == nil || opts.Event == nil {
		panic("freedesktop: Options.Wake, Post and Event are required")
	}
	if opts.AppID == "" {
		opts.AppID = platform.DefaultAppID()
	}
	getenv := opts.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	d := &Desktop{
		opts:     opts,
		kdeFonts: isKDE(getenv("XDG_CURRENT_DESKTOP")),
		id:       opts.AppID,
		requests: map[dbus.ObjectPath]*request{},
		notes:    map[platform.NotificationID]*note{},
		byServer: map[uint32]platform.NotificationID{},
		trays:    map[platform.TrayID]*tray{},

		inhibitRetry: inhibitRetry,
	}
	d.life, d.end = context.WithCancel(context.Background())
	d.pre = takePrefetch(d) // prefetch.go: a settings read started before
	return d
}

// push queues work for the UI thread and wakes the loop. Safe from any
// goroutine; dropped after Close.
func (d *Desktop) push(it item) {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	d.inbox = append(d.inbox, it)
	d.mu.Unlock()
	d.opts.Wake()
}

// Dispatch moves the answers and events that arrived since the last call to
// the loop (Options.Post and Options.Event), in arrival order. UI thread;
// the backend calls it on every iteration before its delivery pass.
func (d *Desktop) Dispatch() {
	d.kickShortcuts()
	d.mu.Lock()
	items := d.inbox
	d.inbox = nil
	d.mu.Unlock()
	for _, it := range items {
		if it.fn != nil {
			d.opts.Post(it.fn)
		} else if it.ok == nil || it.ok() {
			d.opts.Event(it.ev)
		}
	}
}

// Close removes the tray icons, ends the media session and closes the D-Bus connections. Pending
// dialog callbacks are never called. Later calls return
// platform.ErrUnsupported. UI thread; idempotent.
func (d *Desktop) Close() {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	d.closed = true
	d.inbox = nil
	clear(d.requests)
	trays := d.trays
	d.trays = map[platform.TrayID]*tray{}
	d.mu.Unlock()
	d.end()
	for _, t := range trays {
		t.close()
	}
	if d.media != nil {
		d.media.close()
		d.media = nil
	}
	d.closeIntegration()
	d.closePortalNotes()
	if d.pre != nil {
		d.pre.abandon() // prefetch.go: its connection closes when it ends
		d.pre = nil
	}
	if d.conn != nil {
		d.conn.Close()
		d.conn = nil
	}
}

// activationTokenLifetime is how long a token from the notification
// server or the tray host stays usable: it answers the click that came
// with it, which the app handles at once. An older token is dropped
// rather than given to a later, unrelated activation.
const activationTokenLifetime = 10 * time.Second

// TakeActivationToken returns the XDG activation token the notification
// server or the tray host sent last (with an action, or with an
// activation), and forgets it; "" if there is none or it is older than
// activationTokenLifetime. The Wayland backend's Activate uses it in
// place of a token of its own, so that a window raised in answer to a
// click on a notification is granted the focus. UI thread.
func (d *Desktop) TakeActivationToken() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.token
	if time.Since(d.tokenAt) > activationTokenLifetime {
		t = ""
	}
	d.token = ""
	return t
}

func (d *Desktop) setActivationToken(t string) {
	d.mu.Lock()
	d.token, d.tokenAt = t, time.Now()
	d.mu.Unlock()
}

func (d *Desktop) isClosed() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.closed
}

var errClosed = fmt.Errorf("freedesktop: the event loop has ended: %w", platform.ErrUnsupported)

// address returns the session bus address, or "" when there is none.
func (d *Desktop) address() string {
	if d.opts.Address != "" {
		return d.opts.Address
	}
	return sessionAddress()
}

// sessionAddress finds the session bus like godbus does, without its
// autolaunch fallback (which runs dbus-launch and starts a bus) and without
// setting the environment.
func sessionAddress() string {
	if a := os.Getenv("DBUS_SESSION_BUS_ADDRESS"); a != "" && a != "autolaunch:" {
		return a
	}
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = fmt.Sprintf("/run/user/%d", os.Getuid())
	}
	p := filepath.Join(dir, "bus")
	if fi, err := os.Stat(p); err == nil && fi.Mode()&os.ModeSocket != 0 {
		return "unix:path=" + dbus.EscapeBusAddressValue(p)
	}
	return ""
}

// dial opens a new connection to the session bus (the main one or a
// tray's). A missing bus is ErrUnsupported.
func (d *Desktop) dial(opts ...dbus.ConnOption) (*dbus.Conn, error) {
	addr := d.address()
	if addr == "" {
		return nil, fmt.Errorf("freedesktop: no D-Bus session bus (DBUS_SESSION_BUS_ADDRESS is not set): %w", platform.ErrUnsupported)
	}
	conn, err := dbus.Connect(addr, opts...)
	if err != nil {
		return nil, fmt.Errorf("freedesktop: cannot connect to the D-Bus session bus (%v): %w", err, platform.ErrUnsupported)
	}
	return conn, nil
}

// bus returns the main connection, connecting on first use (and again if
// the bus went away). UI thread.
func (d *Desktop) bus() (*dbus.Conn, error) {
	if d.isClosed() {
		return nil, errClosed
	}
	if d.pre != nil {
		// The settings read that started before the Desktop (prefetch.go)
		// has the session bus's connection: wait for it to end (its calls
		// are bounded by callTimeout, as the UI thread's own would be)
		// and take it over.
		<-d.pre.done
		d.adopt()
	}
	if d.conn != nil && d.conn.Connected() {
		return d.conn, nil
	}
	if d.conn != nil {
		d.conn.Close()
		d.conn = nil
	}
	conn, err := d.dial()
	if err != nil {
		return nil, err
	}
	d.useConn(conn, nil, nil)
	return conn, nil
}

// useConn makes conn the main connection, with what is known of its bus
// (the caches of has and portal; nil: nothing yet), and handles its
// signals. UI thread.
func (d *Desktop) useConn(conn *dbus.Conn, activatable map[string]bool, versions map[string]uint32) {
	d.conn = conn
	d.activatable, d.versions, d.caps = activatable, versions, nil
	d.notifyMatched, d.watcherMatched = false, false
	ch := make(chan *dbus.Signal, 64)
	conn.Signal(ch)
	go d.signals(conn, ch)
}

// signals handles the signals of the main connection until it closes
// (godbus closes ch then).
func (d *Desktop) signals(conn *dbus.Conn, ch chan *dbus.Signal) {
	for s := range ch {
		switch s.Name {
		case ifaceRequest + ".Response":
			d.onResponse(conn, s)
		case notificationsIface + ".ActionInvoked":
			d.onAction(s)
		case notificationsIface + ".NotificationClosed":
			d.onClosed(s)
		case notificationsIface + ".ActivationToken":
			d.onActivationToken(s)
		case busIface + ".NameOwnerChanged":
			d.onNameOwnerChanged(s)
		}
	}
}

// has reports whether a service is on the bus or can be started by it.
// UI thread.
func (d *Desktop) has(conn *dbus.Conn, name string) bool {
	return hasName(conn, name, &d.activatable)
}

// hasName reports whether a service is on the bus or can be started by
// it. *activatable caches the bus's ListActivatableNames (nil: not read
// yet). Any goroutine that owns *activatable.
func hasName(conn *dbus.Conn, name string, activatable *map[string]bool) bool {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var owned bool
	if err := conn.BusObject().CallWithContext(ctx, busIface+".NameHasOwner", 0, name).Store(&owned); err == nil && owned {
		return true
	}
	names, err := activatableNames(ctx, conn, activatable)
	return err == nil && names[name]
}

// activatableNames returns the services that the bus can start, read once in
// *activatable (an error is not kept: the next call reads them again).
func activatableNames(ctx context.Context, conn *dbus.Conn, activatable *map[string]bool) (map[string]bool, error) {
	if *activatable == nil {
		var names []string
		if err := conn.BusObject().CallWithContext(ctx, busIface+".ListActivatableNames", 0).Store(&names); err != nil {
			return nil, err
		}
		m := map[string]bool{}
		for _, n := range names {
			m[n] = true
		}
		*activatable = m
	}
	return *activatable, nil
}

// portal returns the main connection and the version of the portal
// interface iface, or an ErrUnsupported error when the portal or the
// interface is missing. A version is read once per connection. UI thread.
func (d *Desktop) portal(iface string) (*dbus.Conn, uint32, error) {
	conn, err := d.bus()
	if err != nil {
		return nil, 0, err
	}
	v, err := portalVersion(conn, iface, &d.activatable, &d.versions)
	if err != nil {
		return nil, 0, err
	}
	return conn, v, nil
}

// portalVersion returns the version of the portal interface iface, or an
// ErrUnsupported error when the portal or the interface is missing.
// *versions caches the versions read (0: missing), *activatable the bus's
// activatable names (hasName). Any goroutine that owns both maps.
func portalVersion(conn *dbus.Conn, iface string, activatable *map[string]bool, versions *map[string]uint32) (uint32, error) {
	v, ok := (*versions)[iface]
	if !ok {
		if !hasName(conn, portalName, activatable) {
			return 0, fmt.Errorf("freedesktop: no XDG desktop portal (%s) on the session bus: %w", portalName, platform.ErrUnsupported)
		}
		ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
		defer cancel()
		var variant dbus.Variant
		err := conn.Object(portalName, portalPath).CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, iface, "version").Store(&variant)
		var derr dbus.Error
		switch {
		case err == nil:
			v, _ = variant.Value().(uint32)
		case errors.As(err, &derr) && missingInterface[derr.Name]:
			v = 0 // the portal answered: it has no such interface
		default: // no answer, or the portal is not running after all
			return 0, fmt.Errorf("freedesktop: the XDG desktop portal does not answer (%v): %w", err, platform.ErrUnsupported)
		}
		if *versions == nil {
			*versions = map[string]uint32{}
		}
		(*versions)[iface] = v
	}
	if v == 0 {
		return 0, fmt.Errorf("freedesktop: the XDG desktop portal has no %s interface (install a portal backend that provides it, such as xdg-desktop-portal-gtk): %w", iface, platform.ErrUnsupported)
	}
	return v, nil
}

// missingInterface lists the errors with which a portal answers a version
// read for an interface it does not implement (xdg-desktop-portal exports
// only the interfaces some installed backend provides).
var missingInterface = map[string]bool{
	"org.freedesktop.DBus.Error.UnknownInterface": true,
	"org.freedesktop.DBus.Error.UnknownProperty":  true,
	"org.freedesktop.DBus.Error.InvalidArgs":      true,
	"org.freedesktop.DBus.Error.UnknownMethod":    true,
	"org.freedesktop.DBus.Error.UnknownObject":    true,
}

// addMatch installs a match rule on conn, with a timeout.
func addMatch(conn *dbus.Conn, opts ...dbus.MatchOption) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return conn.AddMatchSignalContext(ctx, opts...)
}

// parentID returns the portal parent window identifier of w from
// Options.Parent.
func (d *Desktop) parentID(w platform.Window) string {
	if w == nil || d.opts.Parent == nil {
		return ""
	}
	return d.opts.Parent(w)
}

// prepare gets the identifiers of a portal request about w
// (Options.Prepare, else Options.Parent and no token) and calls done with
// them on the UI thread, at once or later. UI thread.
func (d *Desktop) prepare(w platform.Window, token bool, done func(parent, token string)) {
	if d.opts.Prepare != nil {
		d.opts.Prepare(w, token, done)
		return
	}
	done(d.parentID(w), "")
}

// prepared runs send with the identifiers of a portal request about w
// (prepare) unless the Desktop was closed meanwhile; closed is then
// called instead, if not nil, to release what the request holds. An error
// from send is returned when the identifiers came at once (X11; Wayland
// with a handle already exported), so a synchronous failure stays
// synchronous; a later one goes to fail through the loop, like any
// answer. UI thread.
func (d *Desktop) prepared(w platform.Window, token bool, send func(parent, token string) error, fail func(error), closed func()) error {
	waiting := false
	var now error
	d.prepare(w, token, func(parent, tok string) {
		if d.isClosed() {
			// A pending answer is never delivered after Close.
			if closed != nil {
				closed()
			}
			return
		}
		err := send(parent, tok)
		switch {
		case err == nil:
		case !waiting:
			now = err
		case fail != nil:
			d.push(item{fn: func() { fail(err) }})
		}
	})
	waiting = true
	return now
}

// unsupported returns an ErrUnsupported error with a message.
func unsupported(format string, args ...any) error {
	return fmt.Errorf("freedesktop: "+format+": %w", append(args, platform.ErrUnsupported)...)
}

// MessageBox checks its arguments and returns ErrUnsupported: the portal
// has no message box, so package desktop draws one.
func (d *Desktop) MessageBox(opts platform.MessageBoxOptions, done func(platform.MessageAnswer, error)) error {
	return platform.UnsupportedDesktop{}.MessageBox(opts, done)
}
