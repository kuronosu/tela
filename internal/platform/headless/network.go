package headless

import (
	"slices"

	"github.com/kuronosu/tela/internal/platform"
)

var _ platform.NetworkDesktop = desktop{}

// networkState is the fake network, guarded by b.mu.
type networkState struct {
	offline  bool // SetOnline(false)
	watchers []*func(bool)
}

// Online reports what SetOnline said, true at first.
func (d desktop) Online() bool {
	d.b.mu.Lock()
	defer d.b.mu.Unlock()
	return !d.b.desktop.network.offline
}

// WatchNetwork: see platform.NetworkDesktop.
func (d desktop) WatchNetwork(f func(online bool)) (stop func()) {
	d.b.mu.Lock()
	defer d.b.mu.Unlock()
	n := &d.b.desktop.network
	n.watchers = append(n.watchers, &f)
	return func() {
		d.b.mu.Lock()
		defer d.b.mu.Unlock()
		n.watchers = slices.DeleteFunc(n.watchers, func(x *func(bool)) bool { return x == &f })
	}
}

// SetOnline plays the network going away (false) or coming back. Safe from any
// goroutine.
func (b *Backend) SetOnline(online bool) {
	b.mu.Lock()
	n := &b.desktop.network
	if n.offline == !online {
		b.mu.Unlock()
		return
	}
	n.offline = !online
	b.loop.Post(func() {
		b.mu.Lock()
		watchers := slices.Clone(n.watchers)
		b.mu.Unlock()
		for _, f := range watchers {
			(*f)(online)
		}
	})
	b.mu.Unlock()
	b.signal()
}
