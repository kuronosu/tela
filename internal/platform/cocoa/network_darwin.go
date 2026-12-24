//go:build darwin

package cocoa

import (
	"slices"
	"sync"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/platform"
)

// Whether there is a network (ADR-375): SystemConfiguration's reachability of
// 0.0.0.0, which is what the routes of the system say. Nothing is sent, and
// asking does not wait: the flags of an address, unlike those of a name, come
// from the process's own evaluator (SCNetworkReachability.c of configd). So the
// first answer is the right one, and the changes come to the main run loop.
//
// The first question starts it, and it lasts as long as the backend.

// networkWatch is what the main thread knows of the network.
type networkWatch struct {
	b        *Backend
	target   uintptr // SCNetworkReachabilityRef (+1), or 0: nobody tells
	offline  bool
	watchers []*func(bool)
}

var _ platform.NetworkDesktop = desktop{}

// networkCallback returns the SCNetworkReachabilityCallBack, whose info is the
// backend's id. Not a sync.OnceValue, which every app would link.
func networkCallback() uintptr {
	networkCall.once.Do(func() {
		networkCall.fn = darwin.NewCallback(func(_ uintptr, flags uint32, info uintptr) {
			if b := backendFor(info); b != nil && b.desk.network != nil {
				b.guard(func() { b.desk.network.changed(flags) })
			}
		})
	})
	return networkCall.fn
}

var networkCall struct {
	once sync.Once
	fn   uintptr
}

// Online: see platform.NetworkDesktop.
func (d desktop) Online() bool {
	n := d.b.desk.network
	if n == nil {
		if d.b.closed {
			return true
		}
		n = d.b.followNetwork()
	}
	return !n.offline
}

// WatchNetwork: see platform.NetworkDesktop.
func (d desktop) WatchNetwork(f func(online bool)) (stop func()) {
	d.Online()
	n := d.b.desk.network
	if n == nil {
		return func() {} // Run returned
	}
	n.watchers = append(n.watchers, &f)
	return func() {
		n.watchers = slices.DeleteFunc(n.watchers, func(x *func(bool)) bool { return x == &f })
	}
}

// followNetwork starts to follow the network. Without the framework it is
// always there.
func (b *Backend) followNetwork() *networkWatch {
	n := &networkWatch{b: b}
	b.desk.network = n
	if darwin.LoadSystemConfiguration() != nil {
		return n
	}
	if n.target = darwin.SCNetworkReachabilityCreate(); n.target == 0 {
		return n
	}
	b.desk.networkEnd = n.end
	if darwin.SCNetworkReachabilitySetCallback(n.target, networkCallback(), &darwin.SCNetworkReachabilityContext{Info: b.id}) {
		darwin.SCNetworkReachabilityScheduleWithRunLoop(n.target, b.runLoop, darwin.CFRunLoopCommonModes)
	}
	// After it is scheduled, so that no change is lost between the two.
	flags := new(uint32)
	if darwin.SCNetworkReachabilityGetFlags(n.target, flags) {
		n.offline = !onlineFlags(*flags)
	}
	return n
}

// changed has the watchers know, from a delivery pass, when it is news.
func (n *networkWatch) changed(flags uint32) {
	offline := !onlineFlags(flags)
	n.b.answer(func() {
		if offline == n.offline {
			return
		}
		n.offline = offline
		for _, f := range slices.Clone(n.watchers) {
			if slices.Contains(n.watchers, f) {
				(*f)(!offline)
			}
		}
	})
}

func (n *networkWatch) end() {
	n.b.desk.networkEnd = nil
	darwin.SCNetworkReachabilityUnscheduleFromRunLoop(n.target, n.b.runLoop, darwin.CFRunLoopCommonModes)
	darwin.SCNetworkReachabilitySetCallback(n.target, 0, nil)
	darwin.CFRelease(n.target)
	n.target = 0
}
