//go:build linux

package freedesktop

import (
	"errors"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/platform"
)

// fakeLocation is a Location portal on a private bus.
type fakeLocation struct {
	conn *dbus.Conn

	mu       sync.Mutex
	off      bool   // the administrator turned the location off
	response uint32 // of Start
	silent   bool   // the user has not answered
	accuracy uint32
	parent   string
	session  dbus.ObjectPath
	gone     map[string]bool // the clients that left
	client   string
}

func startLocation(t *testing.T, addr string) *fakeLocation {
	t.Helper()
	p := &fakeLocation{conn: connect(t, addr), gone: map[string]bool{}}
	if err := p.conn.ExportMethodTable(map[string]any{
		"CreateSession": func(sender dbus.Sender, o map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.off {
				return "", dbus.NewError("org.freedesktop.portal.Error.NotAllowed", []any{"Location services disabled"})
			}
			token, _ := o["session_handle_token"].Value().(string)
			p.accuracy, _ = o["accuracy"].Value().(uint32)
			p.client = string(sender)
			p.session = "/org/freedesktop/portal/desktop/session/x/" + dbus.ObjectPath(token)
			return p.session, nil
		},
		"Start": func(sender dbus.Sender, _ dbus.ObjectPath, parent string, o map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
			token, _ := o["handle_token"].Value().(string)
			handle := requestPath(string(sender), token)
			p.mu.Lock()
			defer p.mu.Unlock()
			p.parent = parent
			if !p.silent {
				p.conn.Emit(handle, ifaceRequest+".Response", p.response, map[string]dbus.Variant{}) // before the reply
				if p.response == 0 {
					p.conn.Emit(portalPath, ifaceLocation+".LocationUpdated", p.session, geoclue(4.711, -math.MaxFloat64, -1, -1))
				}
			}
			return handle, nil
		},
	}, portalPath, ifaceLocation); err != nil {
		t.Fatal(err)
	}
	if err := p.conn.ExportMethodTable(map[string]any{
		"Get": func(iface, name string) (dbus.Variant, *dbus.Error) {
			if iface == ifaceLocation && name == "version" {
				return dbus.MakeVariant(uint32(1)), nil
			}
			return dbus.Variant{}, dbus.NewError("org.freedesktop.DBus.Error.UnknownProperty", nil)
		},
	}, portalPath, propsIface); err != nil {
		t.Fatal(err)
	}
	left := make(chan *dbus.Signal, 16)
	p.conn.Signal(left)
	if err := p.conn.AddMatchSignal(dbus.WithMatchInterface(busIface), dbus.WithMatchMember("NameOwnerChanged")); err != nil {
		t.Fatal(err)
	}
	go func() {
		for s := range left {
			if s.Name == busIface+".NameOwnerChanged" && s.Body[2] == "" {
				p.mu.Lock()
				p.gone[s.Body[0].(string)] = true
				p.mu.Unlock()
			}
		}
	}()
	own(t, p.conn, portalName)
	return p
}

// geoclue is a position as GeoClue has it.
func geoclue(latitude, altitude, speed, heading float64) map[string]dbus.Variant {
	return map[string]dbus.Variant{
		"Latitude": dbus.MakeVariant(latitude), "Longitude": dbus.MakeVariant(-74.0721), "Accuracy": dbus.MakeVariant(20.0),
		"Altitude": dbus.MakeVariant(altitude), "Speed": dbus.MakeVariant(speed), "Heading": dbus.MakeVariant(heading),
		"Description": dbus.MakeVariant(""), "Timestamp": dbus.MakeVariant(struct{ S, U uint64 }{1766500000, 250000}),
	}
}

func (p *fakeLocation) set(f func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	f()
}

func (p *fakeLocation) left() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.gone[p.client]
}

type located struct {
	l   platform.Location
	err error
}

// follow follows the position; next waits for the next answer.
func (h *harness) follow(precise bool) (next func() located, stop func()) {
	ch := make(chan located, 16)
	stop = h.d.FollowLocation(precise, func(l platform.Location, err error) {
		ch <- located{l, err}
		h.d.opts.Wake()
	})
	return func() (r located) {
		h.t.Helper()
		h.pump("a position", func() bool {
			select {
			case r = <-ch:
				return true
			default:
				return false
			}
		})
		return r
	}, stop
}

func TestLocation(t *testing.T) {
	addr := privateBus(t)
	p := startLocation(t, addr)
	h := newHarness(t, addr)
	h.d.opts.Focused = func() platform.Window { return struct{ platform.Window }{} }

	next, stop := h.follow(true)
	want := platform.Location{Latitude: 4.711, Longitude: -74.0721, Accuracy: 20, Time: time.Unix(1766500000, 250000000)}
	if r := next(); r.err != nil || r.l != want {
		t.Errorf("first: %+v, %v; want %+v", r.l, r.err, want)
	}
	p.set(func() {
		if p.accuracy != 5 || p.parent != "x11:2a" {
			t.Errorf("accuracy %d, parent %q", p.accuracy, p.parent)
		}
		p.conn.Emit(portalPath, ifaceLocation+".LocationUpdated", dbus.ObjectPath("/another/session"), geoclue(1, 1, 1, 1))
		p.conn.Emit(portalPath, ifaceLocation+".LocationUpdated", p.session, geoclue(-4.5, 0, 0, 90))
	})
	want.Latitude, want.HasAltitude, want.HasSpeed, want.Heading, want.HasHeading = -4.5, true, true, 90, true
	if r := next(); r.err != nil || r.l != want {
		t.Errorf("moved: %+v, %v; want %+v", r.l, r.err, want)
	}
	stop()
	eventually(t, "the client to leave, which ends the session", p.left)

	// The session ends by itself.
	next, _ = h.follow(false)
	next()
	p.set(func() {
		if p.accuracy != 3 {
			t.Errorf("approximate: accuracy %d", p.accuracy)
		}
		p.conn.Emit(p.session, ifaceSession+".Closed", map[string]dbus.Variant{})
	})
	if r := next(); !errors.Is(r.err, platform.ErrLocationUnavailable) {
		t.Errorf("a closed session: %+v", r)
	}

	for _, c := range []struct {
		response uint32
		off      bool
		want     error
	}{{1, false, platform.ErrLocationDenied}, {2, false, platform.ErrLocationUnavailable}, {0, true, platform.ErrLocationDenied}} {
		p.set(func() { p.response, p.off = c.response, c.off })
		next, _ := h.follow(true)
		if r := next(); !errors.Is(r.err, c.want) {
			t.Errorf("response %d, off %t: %v, want %v", c.response, c.off, r.err, c.want)
		}
	}

	// The app ends before the user answers.
	p.set(func() { p.response, p.off, p.silent, p.parent = 0, false, true, "" })
	h.follow(true)
	asked := func() (ok bool) { p.set(func() { ok = p.parent != "" }); return ok }
	for end := time.Now().Add(10 * time.Second); !asked() && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		h.d.Dispatch()
		for _, fn := range h.posted {
			fn()
		}
		h.posted = nil
	}
	if !asked() || p.left() {
		t.Error("the user is not asked")
	}
	h.d.Close()
	eventually(t, "the client to leave with the app", p.left)
	next, _ = h.follow(true)
	if r := next(); !errors.Is(r.err, platform.ErrUnsupported) {
		t.Errorf("after Close: %v", r.err)
	}
}

func TestLocationMissing(t *testing.T) {
	addr := privateBus(t)
	h := newHarness(t, addr)
	next, _ := h.follow(true)
	if r := next(); !errors.Is(r.err, platform.ErrUnsupported) {
		t.Errorf("without a portal: %v", r.err)
	}
	startPortal(t, addr, 3) // one without the interface
	next, _ = h.follow(true)
	if r := next(); !errors.Is(r.err, platform.ErrUnsupported) {
		t.Errorf("without the interface: %v", r.err)
	}
}
