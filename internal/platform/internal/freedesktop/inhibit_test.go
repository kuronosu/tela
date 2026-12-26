//go:build linux

package freedesktop

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/platform"
)

// fakeInhibitor is a portal with Inhibit, or an org.freedesktop.ScreenSaver, on
// a private bus. It releases what a client that left held, as they do.
type fakeInhibitor struct {
	conn *dbus.Conn

	mu      sync.Mutex
	refuse  uint32        // flags the portal's backend does not take
	silent  bool          // the backend does not answer
	slow    time.Duration // before the reply
	asked   []uint32      // the flags of each call
	reasons []string
	apps    []string          // registered with the portal
	held    map[string]uint32 // what holds (a handle, or client#cookie): the flags
	cookie  uint32
}

func newInhibitor(t *testing.T, addr string) *fakeInhibitor {
	t.Helper()
	p := &fakeInhibitor{conn: connect(t, addr), held: map[string]uint32{}}
	left := make(chan *dbus.Signal, 16)
	p.conn.Signal(left)
	if err := p.conn.AddMatchSignal(dbus.WithMatchInterface(busIface), dbus.WithMatchMember("NameOwnerChanged")); err != nil {
		t.Fatal(err)
	}
	go func() {
		for s := range left {
			if s.Name == busIface+".NameOwnerChanged" && s.Body[2] == "" {
				who := s.Body[0].(string)
				p.set(func() {
					for k := range p.held {
						if strings.HasPrefix(k, string(requestPath(who, ""))) || strings.HasPrefix(k, who+"#") {
							delete(p.held, k)
						}
					}
				})
			}
		}
	}()
	return p
}

func startInhibit(t *testing.T, addr string) *fakeInhibitor {
	t.Helper()
	p := newInhibitor(t, addr)
	if err := p.conn.ExportMethodTable(map[string]any{
		"Inhibit": func(sender dbus.Sender, _ string, flags uint32, o map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
			token, _ := o["handle_token"].Value().(string)
			reason, _ := o["reason"].Value().(string)
			handle := requestPath(string(sender), token)
			p.mu.Lock()
			slow := p.slow
			p.mu.Unlock()
			time.Sleep(slow)
			if err := p.conn.ExportMethodTable(map[string]any{
				"Close": func() *dbus.Error { p.set(func() { delete(p.held, string(handle)) }); return nil },
			}, handle, ifaceRequest); err != nil {
				return "", dbus.MakeFailedError(err)
			}
			p.set(func() {
				p.asked, p.reasons = append(p.asked, flags), append(p.reasons, reason)
				code := uint32(2)
				if flags&p.refuse == 0 {
					code = 0
					p.held[string(handle)] = flags
				}
				if !p.silent {
					p.conn.Emit(handle, ifaceRequest+".Response", code, map[string]dbus.Variant{}) // before the reply
				}
			})
			return handle, nil
		},
	}, portalPath, ifaceInhibit); err != nil {
		t.Fatal(err)
	}
	if err := p.conn.ExportMethodTable(map[string]any{
		"Get": func(iface, name string) (dbus.Variant, *dbus.Error) {
			if iface == ifaceInhibit && name == "version" {
				return dbus.MakeVariant(uint32(3)), nil
			}
			return dbus.Variant{}, dbus.NewError("org.freedesktop.DBus.Error.UnknownProperty", nil)
		},
	}, portalPath, propsIface); err != nil {
		t.Fatal(err)
	}
	if err := p.conn.ExportMethodTable(map[string]any{
		"Register": func(app string, _ map[string]dbus.Variant) *dbus.Error {
			p.set(func() { p.apps = append(p.apps, app) })
			if app == "org.example.Unknown" {
				return dbus.NewError("org.freedesktop.portal.Error.Failed", []any{"App info not found"})
			}
			return nil
		},
	}, portalPath, ifaceRegistry); err != nil {
		t.Fatal(err)
	}
	own(t, p.conn, portalName)
	return p
}

func startScreenSaver(t *testing.T, addr string) *fakeInhibitor {
	t.Helper()
	p := newInhibitor(t, addr)
	key := func(sender dbus.Sender, cookie uint32) string { return string(sender) + "#" + string(rune('0'+cookie)) }
	if err := p.conn.ExportMethodTable(map[string]any{
		"Inhibit": func(sender dbus.Sender, app, reason string) (uint32, *dbus.Error) {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.cookie++
			p.held[key(sender, p.cookie)] = inhibitIdle
			p.reasons = append(p.reasons, app+": "+reason)
			return p.cookie, nil
		},
		"UnInhibit": func(sender dbus.Sender, cookie uint32) *dbus.Error {
			p.set(func() { delete(p.held, key(sender, cookie)) })
			return nil
		},
	}, screenSaverPath, screenSaverName); err != nil {
		t.Fatal(err)
	}
	own(t, p.conn, screenSaverName)
	return p
}

func (p *fakeInhibitor) set(f func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	f()
}

// holds waits until the service holds exactly flags; none for nothing.
func (p *fakeInhibitor) holds(t *testing.T, what string, flags ...uint32) {
	t.Helper()
	eventually(t, what, func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		if len(p.held) != len(flags) {
			return false
		}
		for _, f := range p.held {
			if f != flags[0] {
				return false
			}
		}
		return true
	})
}

// awake is KeepAwake with the late failure given to a pointer.
func (h *harness) keepAwake(on bool) *error {
	h.t.Helper()
	failed := new(error)
	if err := h.d.KeepAwake(on, "", func(err error) {
		if *failed != nil {
			h.t.Error("failed is called twice")
		}
		*failed = err
	}); err != nil {
		h.t.Fatalf("KeepAwake(%t): %v", on, err)
	}
	return failed
}

func TestKeepAwakePortal(t *testing.T) {
	addr := privateBus(t)
	p, s := startInhibit(t, addr), startScreenSaver(t, addr)
	h := newHarness(t, addr)
	h.d.SetStrings(platform.Strings{platform.StringAwakeReason: "La pantalla sigue encendida"})
	h.keepAwake(false) // nothing to turn off
	h.keepAwake(true)
	h.keepAwake(true)
	p.holds(t, "idle and suspend", inhibitIdle|inhibitSuspend)
	s.holds(t, "nothing at the screen saver")
	p.set(func() {
		if len(p.asked) != 1 || p.reasons[0] != "La pantalla sigue encendida" {
			t.Errorf("asked %v, %q", p.asked, p.reasons)
		}
	})
	h.keepAwake(false)
	p.holds(t, "the release")
	if err := h.d.KeepAwake(true, "A film", nil); err != nil {
		t.Fatal(err)
	}
	p.holds(t, "the second", inhibitIdle|inhibitSuspend)
	h.d.Close()
	p.holds(t, "the end with the app")
	if err := h.d.KeepAwake(false, "", nil); err != nil {
		t.Error(err)
	}
	if err := h.d.KeepAwake(true, "", nil); !errors.Is(err, platform.ErrUnsupported) {
		t.Errorf("after Close: %v", err)
	}
}

// TestKeepAwakeOnlyIdle: a backend that takes no more than idle, as
// xdg-desktop-portal-gtk without GNOME.
func TestKeepAwakeOnlyIdle(t *testing.T) {
	addr := privateBus(t)
	p := startInhibit(t, addr)
	p.set(func() { p.refuse = inhibitSuspend | inhibitLogout })
	h := newHarness(t, addr)
	h.keepAwake(true)
	p.holds(t, "idle", inhibitIdle)
	h.keepAwake(false)
	p.holds(t, "the release")
}

func TestKeepAwakeScreenSaver(t *testing.T) {
	addr := privateBus(t)
	s := startScreenSaver(t, addr)
	h := newHarness(t, addr)
	h.keepAwake(true)
	s.holds(t, "the screen saver", inhibitIdle)
	s.set(func() {
		if s.reasons[0] != "tela-test: The app keeps the screen on" {
			t.Errorf("%q", s.reasons)
		}
	})
	h.keepAwake(false)
	s.holds(t, "the release")

	// A portal that refuses everything.
	p := startInhibit(t, addr)
	p.set(func() { p.refuse = ^uint32(0) })
	h.keepAwake(true)
	s.holds(t, "the screen saver behind a portal", inhibitIdle)
	p.holds(t, "nothing at the portal")
}

func TestKeepAwakeMissing(t *testing.T) {
	addr := privateBus(t)
	h := newHarness(t, addr)
	failed := h.keepAwake(true)
	h.pump("the failure", func() bool { return *failed != nil })
	if !errors.Is(*failed, platform.ErrUnsupported) {
		t.Error(*failed)
	}
	// Turned off before the answer: nobody is told. The bus is asked again.
	failed = h.keepAwake(true)
	h.keepAwake(false)
	again := h.keepAwake(true)
	h.pump("the third", func() bool { return *again != nil })
	if *failed != nil {
		t.Errorf("told after it was turned off: %v", *failed)
	}

	// The backend's own way.
	var calls []bool
	way := func(on bool) error { calls = append(calls, on); return nil }
	if err := h.d.KeepAwakeOr(true, "", func(err error) { t.Error(err) }, way); err != nil {
		t.Fatal(err)
	}
	h.pump("the own way", func() bool { return len(calls) == 1 })
	if err := h.d.KeepAwakeOr(false, "", nil, way); err != nil || len(calls) != 2 || !calls[0] || calls[1] {
		t.Errorf("%v, %v", calls, err)
	}

	// Without a bus the answer is known at once.
	h.d.opts.Address = ""
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	if err := h.d.KeepAwake(true, "", nil); !errors.Is(err, platform.ErrUnsupported) {
		t.Errorf("without a bus: %v", err)
	}
	if err := h.d.KeepAwakeOr(true, "", nil, way); err != nil || len(calls) != 3 {
		t.Errorf("without a bus, the own way: %v, %v", calls, err)
	}
}

// TestKeepAwakeSlow: a service that takes its time holds nothing up, and what
// it takes too late is released.
func TestKeepAwakeSlow(t *testing.T) {
	addr := privateBus(t)
	p := startInhibit(t, addr)
	p.set(func() { p.slow = 300 * time.Millisecond })
	h := newHarness(t, addr)
	start := time.Now()
	h.keepAwake(true)
	time.Sleep(50 * time.Millisecond) // it asks
	h.keepAwake(false)
	if took := time.Since(start); took > 250*time.Millisecond {
		t.Errorf("the UI thread waited %v", took)
	}
	eventually(t, "the call", func() (ok bool) { p.set(func() { ok = len(p.asked) > 0 }); return ok })
	p.holds(t, "the release of a late answer")
}

// TestKeepAwakeServiceGone: the portal, then the bus, go away.
func TestKeepAwakeServiceGone(t *testing.T) {
	addr := privateBus(t)
	p := startInhibit(t, addr)
	h := newHarness(t, addr)
	h.d.inhibitRetry = 50 * time.Millisecond
	failed := h.keepAwake(true)
	p.holds(t, "the portal", inhibitIdle|inhibitSuspend)
	p.conn.Close()
	p = startInhibit(t, addr) // it started again
	p.holds(t, "the new portal", inhibitIdle|inhibitSuspend)

	// The service behind it started again.
	s := startScreenSaver(t, addr)
	eventually(t, "being asked again", func() (ok bool) { p.set(func() { ok = len(p.asked) == 2 }); return ok })
	p.holds(t, "the portal again", inhibitIdle|inhibitSuspend)
	s.conn.Close()

	p.conn.Close()
	h.pump("the failure", func() bool { return *failed != nil })
	if !errors.Is(*failed, platform.ErrUnsupported) {
		t.Error(*failed)
	}
}

// The portal starts again while it is asked: before its reply, and between that
// and the answer of its backend.
func TestInhibitServiceGoneWhileAsked(t *testing.T) {
	for name, set := range map[string]func(p *fakeInhibitor){
		"before the reply":  func(p *fakeInhibitor) { p.slow = time.Second },
		"before the answer": func(p *fakeInhibitor) { p.silent = true },
	} {
		t.Run(name, func(t *testing.T) {
			addr := privateBus(t)
			p := startInhibit(t, addr)
			p.set(func() { set(p) })
			h := newHarness(t, addr)
			h.d.inhibitRetry = 50 * time.Millisecond
			failed := h.keepAwake(true)
			eventually(t, "being asked", func() (ok bool) { p.set(func() { ok = len(p.apps) == 1 }); return ok })
			time.Sleep(50 * time.Millisecond)
			p.conn.Close()
			p = startInhibit(t, addr)
			p.holds(t, "the new portal", inhibitIdle|inhibitSuspend)
			if h.quiet("the failure"); *failed != nil {
				t.Error(*failed)
			}
		})
	}
}

// TestInhibitNamesTheApp: the portal learns the app ID first, and an app that it
// does not know is held for all the same.
func TestInhibitNamesTheApp(t *testing.T) {
	addr := privateBus(t)
	p := startInhibit(t, addr)
	h := newHarness(t, addr)
	for _, id := range []string{"org.example.Known", "org.example.Unknown"} {
		h.d.SetAppID(id)
		if err := h.d.KeepAwake(true, "", nil); err != nil {
			t.Fatal(err)
		}
		p.holds(t, id, inhibitIdle|inhibitSuspend)
		p.set(func() {
			if n := len(p.apps); n == 0 || p.apps[n-1] != id {
				t.Errorf("registered %q, want %q last", p.apps, id)
			}
		})
		_ = h.d.KeepAwake(false, "", nil)
		p.holds(t, "the release")
	}
}

// TestUnsaved: a logout is held while a window has unsaved changes.
func TestUnsaved(t *testing.T) {
	addr := privateBus(t)
	p, s := startInhibit(t, addr), startScreenSaver(t, addr)
	h := newHarness(t, addr)
	one, two := &struct{ platform.Window }{}, &struct{ platform.Window }{}
	h.d.SetUnsaved(one, false)
	h.d.SetUnsaved(one, true)
	h.d.SetUnsaved(two, true)
	h.d.SetUnsaved(two, true)
	p.holds(t, "the logout", inhibitLogout)
	h.d.SetUnsaved(one, false)
	time.Sleep(30 * time.Millisecond)
	p.holds(t, "the logout for the other window", inhibitLogout)
	p.set(func() {
		if len(p.asked) != 1 || p.reasons[0] != "There are unsaved changes" {
			t.Errorf("asked %v, %q", p.asked, p.reasons)
		}
	})
	h.d.SetUnsaved(two, false)
	p.holds(t, "the release")

	// A desktop that holds none: the screen saver has nothing to do with it,
	// and the next change asks again.
	p.set(func() { p.refuse = inhibitLogout })
	h.d.SetUnsaved(one, true)
	h.pump("the refusal", func() bool { return h.d.unsaved.end == nil })
	s.holds(t, "nothing at the screen saver")
	h.d.SetUnsaved(one, false)
	p.set(func() { p.refuse = 0 })
	h.d.SetUnsaved(one, true)
	p.holds(t, "the logout again", inhibitLogout)
	h.d.Close()
	p.holds(t, "the end with the app")
	h.d.SetUnsaved(one, false)
	h.d.SetUnsaved(one, true)
}
