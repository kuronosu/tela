//go:build linux

package freedesktop

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// fakeNetwork is a NetworkMonitor portal or a NetworkManager.
type fakeNetwork struct {
	conn  *dbus.Conn
	state atomic.Uint32 // the portal's: 1 with a network
	slow  atomic.Int64  // before an answer
	fail  atomic.Bool
}

func (n *fakeNetwork) read() (uint32, *dbus.Error) {
	time.Sleep(time.Duration(n.slow.Load()))
	if n.fail.Load() {
		return 0, dbus.NewError("org.freedesktop.portal.Error.NotAllowed", []any{"no network for this app"})
	}
	return n.state.Load(), nil
}

func startNetworkMonitor(t *testing.T, addr string, state uint32) *fakeNetwork {
	t.Helper()
	n := &fakeNetwork{conn: connect(t, addr)}
	n.state.Store(state)
	if err := n.conn.ExportMethodTable(map[string]any{
		"GetAvailable": func() (bool, *dbus.Error) { v, err := n.read(); return v == 1, err },
	}, portalPath, ifaceNetworkMonitor); err != nil {
		t.Fatal(err)
	}
	if err := n.conn.ExportMethodTable(map[string]any{
		"Get": func(iface, name string) (dbus.Variant, *dbus.Error) {
			if iface == ifaceNetworkMonitor {
				return dbus.MakeVariant(uint32(3)), nil
			}
			return dbus.Variant{}, dbus.NewError("org.freedesktop.DBus.Error.UnknownProperty", nil)
		},
	}, portalPath, propsIface); err != nil {
		t.Fatal(err)
	}
	own(t, n.conn, portalName)
	return n
}

func startNetworkManager(t *testing.T, addr string, state uint32) *fakeNetwork {
	t.Helper()
	n := &fakeNetwork{conn: connect(t, addr)}
	n.state.Store(state)
	if err := n.conn.ExportMethodTable(map[string]any{
		"Get": func(iface, name string) (dbus.Variant, *dbus.Error) {
			v, err := n.read()
			return dbus.MakeVariant(v), err
		},
	}, networkManagerPath, propsIface); err != nil {
		t.Fatal(err)
	}
	own(t, n.conn, networkManagerName)
	return n
}

// connections counts those on the bus, with its own.
func (n *fakeNetwork) connections(t *testing.T) (count int) {
	t.Helper()
	var names []string
	if err := n.conn.BusObject().Call(busIface+".ListNames", 0).Store(&names); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if strings.HasPrefix(name, ":") {
			count++
		}
	}
	return count
}

func (n *fakeNetwork) portal(online uint32) {
	n.state.Store(online)
	n.conn.Emit(portalPath, ifaceNetworkMonitor+".changed")
}

func (n *fakeNetwork) manager(state uint32) {
	n.state.Store(state)
	n.conn.Emit(networkManagerPath, networkManagerName+".StateChanged", state)
}

// network asks and watches; hears waits for the next news.
func (h *harness) watchNetwork() (hears func(what string, want bool), stop func()) {
	var news []bool
	stop = h.d.WatchNetwork(func(online bool) { news = append(news, online) })
	return func(what string, want bool) {
		h.t.Helper()
		h.pump(what, func() bool { return len(news) > 0 })
		if news[0] != want || h.d.Online() != want {
			h.t.Errorf("%s: told %v, Online() = %v", what, news[0], h.d.Online())
		}
		news = news[1:]
	}, stop
}

func TestNetworkPortal(t *testing.T) {
	addr := privateBus(t)
	n := startNetworkMonitor(t, addr, 0)
	n.slow.Store(int64(200 * time.Millisecond))
	h := newHarness(t, addr)
	start := time.Now()
	if !h.d.Online() {
		t.Error("not true before the answer")
	}
	hears, stop := h.watchNetwork()
	if took := time.Since(start); took > 150*time.Millisecond {
		t.Errorf("the UI thread waited %v", took)
	}
	hears("offline at first", false)
	n.slow.Store(0)
	n.portal(1)
	hears("back", true)
	n.portal(1) // nothing new
	n.portal(0)
	hears("away", false)

	// The portal starts again.
	n.conn.Close()
	hears("without the portal", true)
	n = startNetworkMonitor(t, addr, 0)
	hears("the new portal", false)

	stop()
	n.portal(1)
	h.pump("the last news", h.d.Online)
	// Without a connection it asks nothing more. The questions are not counted: one
	// from just before Close may still be on its way.
	if n.connections(t) < 2 {
		t.Error("it follows the network without a connection")
	}
	h.d.Close()
	eventually(t, "its connections to leave the bus", func() bool { return n.connections(t) == 1 })
}

func TestNetworkManager(t *testing.T) {
	session, system := privateBus(t), privateBus(t)
	portal := startNetworkMonitor(t, session, 1)
	portal.fail.Store(true) // a sandbox without the network's permission
	n := startNetworkManager(t, system, 20)
	h := newHarness(t, session)
	h.d.opts.SystemAddress = system
	hears, _ := h.watchNetwork()
	hears("disconnected", false)
	n.manager(70)
	hears("connected", true)
	n.manager(50) // no route out
	hears("only local", false)
	n.manager(0)
	hears("unknown", true)
	n.manager(20)
	hears("disconnected again", false)
	n.conn.Close()
	hears("without NetworkManager", true)
}

func TestNetworkMissing(t *testing.T) {
	h := newHarness(t, privateBus(t))
	h.d.WatchNetwork(func(online bool) { t.Errorf("told %v", online) })
	time.Sleep(100 * time.Millisecond)
	h.d.Dispatch()
	for _, f := range h.posted {
		f()
	}
	if !h.d.Online() {
		t.Error("offline because nobody tells")
	}
}
