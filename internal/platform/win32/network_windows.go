package win32

import (
	"slices"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/kuronosu/tela/internal/platform"
)

// Whether there is a network (platform contract v22, ADR-375): whether a route
// leads out of the computer's own network, as on Linux (GNetworkMonitor's
// default route). The IP Helper API tells it, on every Windows that Tela runs
// on: NotifyRouteChange2 and NotifyIpInterfaceChange say that something
// changed, and GetBestInterfaceEx, which sends nothing, looks for a route in
// the kernel's table.
//
// The others are worse for the question:
//
//   - GetNetworkConnectivityHint (Windows 10 2004) adds what Windows' probes
//     of Microsoft's servers found: a network whose firewall stops them looks
//     like one with no way out.
//   - INetworkListManager asks a service in another process, which the UI
//     thread would wait for.
//   - NotifyAddrChange knows of IPv4 only, and of addresses, not routes.
//
// The first question starts it; an app that does not ask has no subscription.

// wmTelaNetwork is posted to the message-only window when the routes changed.
const wmTelaNetwork = 0x8000 + 0x45

// networkState follows the routes, on the UI thread.
type networkState struct {
	b        *Backend
	dll      *windows.LazyDLL
	online   bool
	told     bool // what the watchers know
	watchers []*func(bool)
	inbox    uiInbox[struct{}]
	handles  []uintptr
	id       uintptr // its key in networkStates
}

// networkStates gives the callback, on a thread of Windows', the state it is
// for: a number and not a Go pointer.
var networkStates struct {
	sync.Mutex
	callback uintptr
	m        map[uintptr]*networkState
	last     uintptr
}

var _ platform.NetworkDesktop = desktop{}

// Online: see platform.NetworkDesktop. The first answer is already the
// system's.
func (d desktop) Online() bool {
	n := d.b.followNetwork()
	return n == nil || n.online
}

// WatchNetwork: see platform.NetworkDesktop.
func (d desktop) WatchNetwork(f func(online bool)) (stop func()) {
	n := d.b.followNetwork()
	if n == nil {
		return func() {}
	}
	n.watchers = append(n.watchers, &f)
	return func() {
		n.watchers = slices.DeleteFunc(n.watchers, func(x *func(bool)) bool { return x == &f })
	}
}

// followNetwork starts following the routes the first time; nil after Run.
func (b *Backend) followNetwork() *networkState {
	desk := &b.desk
	n, _ := desk.network.(*networkState)
	if n != nil || b.closed {
		return n
	}
	n = &networkState{b: b, dll: windows.NewLazySystemDLL("iphlpapi.dll")}
	n.inbox.hwnd, n.inbox.msg = b.msgHwnd, wmTelaNetwork
	networkStates.Lock()
	if networkStates.m == nil {
		networkStates.m = map[uintptr]*networkState{}
		networkStates.callback = syscall.NewCallback(networkCallback)
	}
	networkStates.last++
	n.id = networkStates.last
	networkStates.m[n.id] = n
	callback := networkStates.callback
	networkStates.Unlock()
	desk.network, desk.networkChanged, desk.networkEnd = n, n.changed, n.end
	for _, name := range []string{"NotifyRouteChange2", "NotifyIpInterfaceChange"} {
		const (
			unspec = 0 // AF_UNSPEC: IPv4 and IPv6
			first  = 0 // FALSE: no notification of how it is now
		)
		var h uintptr
		if p := n.dll.NewProc(name); available(p) {
			if e, _, _ := p.Call(unspec, callback, n.id, first, uintptr(unsafe.Pointer(&h))); e == 0 && h != 0 {
				n.handles = append(n.handles, h)
			}
		}
	}
	n.online = n.read() // after the subscription, so that no change is lost
	n.told = n.online
	return n
}

// changed reads the routes again. UI thread.
func (n *networkState) changed() {
	n.inbox.take()
	n.set(n.read())
}

// set has the watchers know what is news, in the next pass.
func (n *networkState) set(online bool) {
	if online == n.online {
		return
	}
	n.online = online
	n.b.answer(func() {
		if n.told == n.online {
			return // it changed back meanwhile
		}
		n.told = n.online
		for _, f := range slices.Clone(n.watchers) {
			if slices.Contains(n.watchers, f) {
				(*f)(n.told)
			}
		}
	})
	n.b.notify()
}

// end stops following. CancelMibChangeNotify2 waits for a callback that runs,
// which waits for nobody.
func (n *networkState) end() {
	n.inbox.close()
	cancel := n.dll.NewProc("CancelMibChangeNotify2")
	for _, h := range n.handles {
		cancel.Call(h)
	}
	networkStates.Lock()
	delete(networkStates.m, n.id)
	networkStates.Unlock()
	n.handles, n.watchers = nil, nil
	d := &n.b.desk
	d.network, d.networkChanged, d.networkEnd = nil, nil, nil
}

// networkCallback is PIPFORWARD_CHANGE_CALLBACK and
// PIPINTERFACE_CHANGE_CALLBACK, on a thread of Windows': (context, row, kind of
// change).
func networkCallback(id, _, _ uintptr) uintptr {
	networkStates.Lock()
	n := networkStates.m[id]
	networkStates.Unlock()
	if n != nil {
		n.inbox.push(struct{}{})
	}
	return 0
}

// read asks through which interface a packet to an address that no
// network has (RFC 5737, RFC 3849) would leave. Only a default route, or as
// wide a one of a VPN, leads there.
func (n *networkState) read() bool {
	best := n.dll.NewProc("GetBestInterfaceEx")
	if !available(best) {
		return true
	}
	v4 := windows.RawSockaddrInet4{Family: windows.AF_INET, Addr: [4]byte{192, 0, 2, 1}}
	v6 := windows.RawSockaddrInet6{Family: windows.AF_INET6, Addr: [16]byte{0x20, 0x01, 0x0d, 0xb8, 15: 1}}
	var index uint32
	e4, _, _ := best.Call(uintptr(unsafe.Pointer(&v4)), uintptr(unsafe.Pointer(&index)))
	e6, _, _ := best.Call(uintptr(unsafe.Pointer(&v6)), uintptr(unsafe.Pointer(&index)))
	return routesOnline(syscall.Errno(e4), syscall.Errno(e6))
}
