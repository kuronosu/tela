//go:build linux

package freedesktop

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/assoc"
)

// fakeNotePortal is an XDG Desktop Portal with the Notification interface.
type fakeNotePortal struct {
	conn *dbus.Conn

	mu      sync.Mutex
	refuse  bool                   // AddNotification fails
	senders map[dbus.Sender]string // the app ID each connection registered
	notes   []portalNote
	removed []string
}

type portalNote struct {
	App, ID string
	Data    map[string]dbus.Variant
}

func startNotePortal(t *testing.T, addr string, registry bool) *fakeNotePortal {
	t.Helper()
	p := &fakeNotePortal{conn: connect(t, addr), senders: map[dbus.Sender]string{}}
	export := func(methods map[string]any, iface string) {
		if err := p.conn.ExportMethodTable(methods, portalPath, iface); err != nil {
			t.Fatal(err)
		}
	}
	if registry {
		export(map[string]any{"Register": func(sender dbus.Sender, id string, _ map[string]dbus.Variant) *dbus.Error {
			p.mu.Lock()
			defer p.mu.Unlock()
			if id == "dev.telaui.NoEntry" {
				return dbus.NewError("org.freedesktop.portal.Error.Failed", []any{"App info not found"})
			}
			p.senders[sender] = id
			return nil
		}}, ifaceRegistry)
	}
	export(map[string]any{"Get": func(iface, name string) (dbus.Variant, *dbus.Error) {
		if iface == ifaceNotification && name == "version" {
			return dbus.MakeVariant(uint32(1)), nil
		}
		return dbus.Variant{}, dbus.NewError("org.freedesktop.DBus.Error.UnknownProperty", []any{iface})
	}}, propsIface)
	export(map[string]any{
		"AddNotification": func(sender dbus.Sender, id string, data map[string]dbus.Variant) *dbus.Error {
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.refuse {
				return dbus.NewError("org.freedesktop.portal.Error.NotAllowed", []any{"refused"})
			}
			p.notes = append(p.notes, portalNote{p.senders[sender], id, data})
			return nil
		},
		"RemoveNotification": func(id string) *dbus.Error {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.removed = append(p.removed, id)
			return nil
		},
	}, ifaceNotification)
	own(t, p.conn, portalName)
	return p
}

func (p *fakeNotePortal) all() ([]portalNote, []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]portalNote(nil), p.notes...), append([]string(nil), p.removed...)
}

// click calls the app as the portal does for an action of a notification.
func (p *fakeNotePortal) click(app, action string, target dbus.Variant) *dbus.Call {
	return p.conn.Object(app, busNamePath(app)).Go(ifaceApplication+".ActivateAction", 0, make(chan *dbus.Call, 1),
		strings.TrimPrefix(action, "app."), []dbus.Variant{target},
		map[string]dbus.Variant{"activation-token": dbus.MakeVariant("tok")})
}

// serviceBus is a private bus that can start the apps ids (each start does
// nothing: the test plays the app), whose service files are installed.
func serviceBus(t *testing.T, ids ...string) string {
	t.Helper()
	dirs := assoc.LinuxDirs{DataHome: t.TempDir()}
	services := map[string]string{}
	for _, id := range ids {
		services[id] = "/bin/true"
		installService(t, filepath.Join(dirs.DataHome, "dbus-1", "services"), id)
	}
	old := surfaceDirs
	surfaceDirs = func() assoc.LinuxDirs { return dirs }
	t.Cleanup(func() { surfaceDirs = old })
	return privateBusWith(t, services)
}

func installService(t *testing.T, dir, id string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, id+".service"), assoc.DBusService(id, "/bin/true"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPortalNotification(t *testing.T) {
	const id = "dev.telaui.PortalNotes"
	addr := serviceBus(t, id)
	p, server := startNotePortal(t, addr, true), startNotifier(t, addr, "actions")
	h := newHarness(t, addr)
	h.d.SetAppID(id)
	show := func(n platform.Notification) (platform.NotificationID, portalNote) {
		t.Helper()
		before, _ := p.all()
		nid, err := h.d.Notify(n)
		if err != nil {
			t.Fatal(err)
		}
		eventually(t, "the portal's notification", func() bool { now, _ := p.all(); return len(now) == len(before)+1 })
		now, _ := p.all()
		return nid, now[len(before)]
	}

	nid, got := show(platform.Notification{Title: "Call Ana", Body: "at < 5", Open: "notes:open?id=a b", Icon: []image.Image{image.NewNRGBA(image.Rect(0, 0, 16, 16)), image.NewNRGBA(image.Rect(0, 0, 256, 256))},
		Actions: []platform.NotificationAction{{ID: "7", Label: "Snooze", Open: "notes:snooze"}, {ID: "8", Label: "Skip"}}})
	if got.App != id || got.Data["title"].Value() != "Call Ana" || got.Data["body"].Value() != "at < 5" {
		t.Errorf("notification of %q: %v", got.App, got.Data)
	}
	var icon struct {
		Kind string
		Data dbus.Variant
	}
	if err := dbus.Store([]any{got.Data["icon"].Value()}, &icon); err != nil || icon.Kind != "bytes" {
		t.Errorf("icon %v, %v", got.Data["icon"], err)
	} else if img, err := png.Decode(bytes.NewReader(icon.Data.Value().([]byte))); err != nil || img.Bounds().Dx() != 256 {
		t.Errorf("icon: %v", err)
	}
	action, target := got.Data["default-action"].Value().(string), got.Data["default-action-target"]
	if !strings.HasPrefix(action, "app.") {
		t.Errorf("default-action %q is not the app's", action)
	}

	// A click while this process runs is its own, with the window's token.
	p.click(id, action, target)
	if e := h.event("the click"); e != (platform.NotificationEvent{ID: nid, Kind: platform.NotificationActivated}) {
		t.Errorf("event %+v", e)
	}
	if tok := h.d.TakeActivationToken(); tok != "tok" {
		t.Errorf("token %q", tok)
	}

	// A picture that the portal refuses does not cost the link.
	nid, got = show(platform.Notification{Title: "Again", Icon: []image.Image{image.NewNRGBA(image.Rect(0, 0, 1024, 1024))}, Actions: []platform.NotificationAction{{ID: "7", Label: "Snooze", Open: "notes:snooze"}}})
	if _, ok := got.Data["icon"]; ok {
		t.Error("an icon of 1024 px was sent")
	}
	buttons := got.Data["buttons"].Value().([]map[string]dbus.Variant)
	if len(buttons) != 1 || buttons[0]["label"].Value() != "Snooze" {
		t.Fatalf("buttons %v", buttons)
	}
	p.click(id, buttons[0]["action"].Value().(string), buttons[0]["target"])
	if e := h.event("the button"); e != (platform.NotificationEvent{ID: nid, Kind: platform.NotificationActionInvoked, Action: "7"}) {
		t.Errorf("event %+v", e)
	}

	// One that the app closed is withdrawn, and its click says nothing.
	nid, got = show(platform.Notification{Title: "Closed", Open: "notes:x"})
	if err := h.d.CloseNotification(nid); err != nil {
		t.Fatal(err)
	}
	eventually(t, "RemoveNotification", func() bool { _, r := p.all(); return reflect.DeepEqual(r, []string{got.ID}) })
	if err := (<-p.click(id, action, got.Data["default-action-target"]).Done).Err; err != nil {
		t.Errorf("a late click: %v", err)
	}
	h.d.Dispatch()
	if len(h.events) != 0 {
		t.Errorf("events %+v", h.events)
	}
	if n := server.all(); len(n) != 0 {
		t.Errorf("the notification server got %+v", n)
	}
}

// What cannot outlive the process, or would lose its OnClose, goes to the
// notification server as before.
func TestNotificationsNotForThePortal(t *testing.T) {
	const id = "dev.telaui.PortalNotes"
	link := platform.Notification{Title: "x", Open: "notes:x"}
	for _, tc := range []struct {
		name     string
		app      string
		n        platform.Notification
		registry bool
		taken    bool
	}{
		{"no link", id, platform.Notification{Title: "x", Actions: []platform.NotificationAction{{ID: "1", Label: "A"}}}, true, false},
		{"OnClose", id, platform.Notification{Title: "x", Open: "notes:x", WantClosed: true}, true, false},
		{"no service file", "dev.telaui.GoRun", link, true, false},
		{"no bus name", "notes", link, true, false},
		{"refused by the Registry", "dev.telaui.NoEntry", link, true, false},
		{"a portal without the Registry", id, link, false, false},
		{"another process has the name", id, link, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			addr := serviceBus(t, id, "dev.telaui.NoEntry")
			p, server := startNotePortal(t, addr, tc.registry), startNotifier(t, addr, "actions")
			if tc.taken {
				own(t, connect(t, addr), id)
			}
			h := newHarness(t, addr)
			h.d.SetAppID(tc.app)
			nid, err := h.d.Notify(tc.n)
			if err != nil {
				t.Fatal(err)
			}
			eventually(t, "the server's notification", func() bool { return len(server.all()) == 1 })
			if n, _ := p.all(); len(n) != 0 {
				t.Errorf("the portal got %+v", n)
			}
			// The reply gives the server's ID, which its signals carry.
			eventually(t, "the reply", func() bool {
				h.d.mu.Lock()
				defer h.d.mu.Unlock()
				return len(h.d.byServer) == 1
			})
			server.emit("NotificationClosed", server.all()[0].ID, uint32(2))
			if e := h.event("NotificationClosed"); e != (platform.NotificationEvent{ID: nid, Kind: platform.NotificationClosed}) {
				t.Errorf("event %+v", e)
			}
		})
	}
}

func TestPortalRefusesNotification(t *testing.T) {
	const id = "dev.telaui.PortalNotes"
	addr := serviceBus(t, id)
	p, server := startNotePortal(t, addr, true), startNotifier(t, addr, "actions")
	p.mu.Lock()
	p.refuse = true
	p.mu.Unlock()
	h := newHarness(t, addr)
	h.d.SetAppID(id)
	nid, err := h.d.Notify(platform.Notification{Title: "x", Open: "notes:x"})
	if err != nil {
		t.Fatal(err)
	}
	h.pump("the portal's refusal", func() bool {
		h.d.mu.Lock()
		defer h.d.mu.Unlock()
		return h.d.notes[nid] != nil && !h.d.notes[nid].portal
	})
	eventually(t, "the server's notification", func() bool { return len(server.all()) == 1 })
	eventually(t, "the reply", func() bool {
		h.d.mu.Lock()
		defer h.d.mu.Unlock()
		return len(h.d.byServer) == 1
	})
	server.emit("ActionInvoked", server.all()[0].ID, "default")
	if e := h.event("the click"); e != (platform.NotificationEvent{ID: nid, Kind: platform.NotificationActivated}) {
		t.Errorf("event %+v", e)
	}
}

// A click on a notification of a process that ended starts the app and gives
// it the link, single instance or not; one that runs gets it too.
func TestPortalClickAfterTheProcess(t *testing.T) {
	const id = "dev.telaui.PortalNotes"
	for _, single := range []bool{false, true} {
		addr := serviceBus(t, id)
		p := startNotePortal(t, addr, true)
		target := func(link string) dbus.Variant { return dbus.MakeVariant("0123456789abcdef 1 0 " + link) }
		first := p.click(id, noteAction, target("notes:open?id=a b"))
		if err := p.conn.BusObject().Call(busIface+".GetId", 0).Err; err != nil {
			t.Fatal(err)
		}

		h := newHarness(t, addr)
		h.d.SetAppID(id)
		if single {
			if primary, err := h.d.ClaimInstance(id, platform.Launch{}); err != nil || !primary {
				t.Fatalf("ClaimInstance = %v, %v", primary, err)
			}
		}
		if err := (<-first.Done).Err; err != nil {
			t.Fatalf("the click that starts the app: %v", err)
		}
		for _, bad := range []dbus.Variant{target(""), target("file:///etc/passwd"), dbus.MakeVariant("x"), dbus.MakeVariant(uint32(1))} {
			if err := (<-p.click(id, noteAction, bad).Done).Err; err != nil {
				t.Errorf("click with %v: %v", bad, err)
			}
		}
		if err := (<-p.click(id, noteAction, target("notes:later")).Done).Err; err != nil {
			t.Fatal(err)
		}
		dir, _ := os.Getwd()
		for _, want := range []platform.LaunchEvent{
			{Launch: platform.Launch{Args: []string{"notes:open?id=a b"}, Dir: dir, Token: "tok"}, Source: platform.LaunchNotification, AtStart: true},
			{Launch: platform.Launch{Args: []string{"notes:later"}, Dir: dir, Token: "tok"}, Source: platform.LaunchNotification},
		} {
			if e := h.event("a click"); !reflect.DeepEqual(e, want) {
				t.Errorf("single %v: event = %+v, want %+v", single, e, want)
			}
		}
	}
}

// RegisterApp may write the service file once the app runs: the bus and the
// list of what it starts are read again.
func TestServiceFileOfARunningApp(t *testing.T) {
	const id = "dev.telaui.Later"
	addr := serviceBus(t)
	p := startNotePortal(t, addr, true)
	h := newHarness(t, addr)
	h.d.SetAppID(id)
	if h.d.startsApp(id) {
		t.Fatal("the bus starts an app without a service file")
	}
	path, _, _ := strings.Cut(strings.TrimPrefix(addr, "unix:path="), ",")
	installService(t, filepath.Dir(path), id)
	installService(t, filepath.Join(surfaceDirs().DataHome, "dbus-1", "services"), id)
	if _, err := h.d.Notify(platform.Notification{Title: "x", Open: "notes:x"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the portal's notification", func() bool { n, _ := p.all(); return len(n) == 1 })
}
