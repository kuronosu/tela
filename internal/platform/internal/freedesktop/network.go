//go:build linux

package freedesktop

import (
	"context"
	"fmt"
	"os"
	"slices"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/platform"
)

// Whether there is a network (ADR-375): the portal's NetworkMonitor, else
// NetworkManager on the system bus, else nobody tells and it is true.
//
// The first question starts a goroutine with a connection of its own, which
// lasts as long as the Desktop: it is not waited for, so the first answer is
// true, and the watchers hear of another. An app that does not ask has neither.
//
// The portal answers with GLib's GNetworkMonitor: false without a default route.
// NetworkManager's State is read so that it says the same. Neither service is
// started to be asked again.

const (
	ifaceNetworkMonitor = "org.freedesktop.portal.NetworkMonitor"

	networkManagerName = "org.freedesktop.NetworkManager"
	networkManagerPath = dbus.ObjectPath("/org/freedesktop/NetworkManager")

	// NetworkManager's states: 0 is unknown, and from connected_site on there
	// is a default route.
	nmStateUnknown       = uint32(0)
	nmStateConnectedSite = uint32(60)
)

// networkState is what the UI thread knows of the network.
type networkState struct {
	started  bool
	offline  bool
	watchers []*func(bool)
}

var _ platform.NetworkDesktop = (*Desktop)(nil)

// Online: see platform.NetworkDesktop.
func (d *Desktop) Online() bool {
	if !d.network.started && !d.isClosed() {
		d.network.started = true
		go d.followNetwork()
	}
	return !d.network.offline
}

// WatchNetwork: see platform.NetworkDesktop.
func (d *Desktop) WatchNetwork(f func(online bool)) (stop func()) {
	d.Online()
	n := &d.network
	n.watchers = append(n.watchers, &f)
	return func() {
		n.watchers = slices.DeleteFunc(n.watchers, func(x *func(bool)) bool { return x == &f })
	}
}

// setOnline has the UI thread know, and its watchers when it is news. Any
// goroutine.
func (d *Desktop) setOnline(online bool) {
	d.push(item{fn: func() {
		n := &d.network
		if online == !n.offline {
			return
		}
		n.offline = !online
		for _, f := range slices.Clone(n.watchers) {
			if slices.Contains(n.watchers, f) {
				(*f)(online)
			}
		}
	}})
}

// followNetwork follows the first service that tells. Its goroutine.
func (d *Desktop) followNetwork() {
	defer d.setOnline(true) // nobody tells (any more)
	if conn, err := d.dial(); err == nil {
		var activatable map[string]bool
		var versions map[string]uint32
		// Version 1 had other methods.
		if v, err := portalVersion(conn, ifaceNetworkMonitor, &activatable, &versions); err == nil && v >= 2 &&
			d.followOnline(conn, portalName, portalPath, ifaceNetworkMonitor, "changed", portalOnline) {
			return
		}
		conn.Close()
	}
	if conn, err := dbus.Connect(d.systemAddress()); err == nil {
		d.followOnline(conn, networkManagerName, networkManagerPath, networkManagerName, "StateChanged", networkManagerOnline)
		conn.Close()
	}
}

// systemAddress returns the system bus's address.
func (d *Desktop) systemAddress() string {
	if d.opts.SystemAddress != "" {
		return d.opts.SystemAddress
	}
	if a := os.Getenv("DBUS_SYSTEM_BUS_ADDRESS"); a != "" {
		return a
	}
	return "unix:path=/run/dbus/system_bus_socket"
}

// followOnline asks service whether there is a network, and again each time
// that it signals or comes to the bus, until the Desktop or the connection,
// which it closes, ends. It reports whether the service told.
func (d *Desktop) followOnline(conn *dbus.Conn, service string, path dbus.ObjectPath, iface, signal string, ask func(context.Context, *dbus.Conn) (bool, error)) bool {
	signals := make(chan *dbus.Signal, 64)
	conn.Signal(signals)
	for _, m := range [][]dbus.MatchOption{
		{dbus.WithMatchObjectPath(path), dbus.WithMatchInterface(iface), dbus.WithMatchMember(signal)},
		{dbus.WithMatchInterface(busIface), dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, service)},
	} {
		if addMatch(conn, m...) != nil {
			return false
		}
	}
	online := func() (bool, error) {
		ctx, cancel := context.WithTimeout(d.life, callTimeout)
		defer cancel()
		return ask(ctx, conn)
	}
	on, err := online()
	if err != nil {
		return false
	}
	defer conn.Close()
	for {
		d.setOnline(on)
		select {
		case <-d.life.Done():
			return true
		case _, ok := <-signals:
			if !ok {
				return true
			}
			if on, err = online(); err != nil {
				on = true // it left the bus
			}
		}
	}
}

func portalOnline(ctx context.Context, conn *dbus.Conn) (online bool, err error) {
	err = conn.Object(portalName, portalPath).CallWithContext(ctx, ifaceNetworkMonitor+".GetAvailable", dbus.FlagNoAutoStart).Store(&online)
	return online, err
}

func networkManagerOnline(ctx context.Context, conn *dbus.Conn) (bool, error) {
	var v dbus.Variant
	if err := conn.Object(networkManagerName, networkManagerPath).CallWithContext(ctx, propsIface+".Get", dbus.FlagNoAutoStart, networkManagerName, "State").Store(&v); err != nil {
		return false, err
	}
	state, ok := v.Value().(uint32)
	if !ok {
		return false, fmt.Errorf("freedesktop: NetworkManager's State is a %v", v.Signature())
	}
	return state == nmStateUnknown || state >= nmStateConnectedSite, nil
}
