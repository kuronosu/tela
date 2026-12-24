package web

import (
	"syscall/js"

	"github.com/kuronosu/tela/internal/platform"
)

var _ platform.NetworkDesktop = (*desktop)(nil)

// Online: see platform.NetworkDesktop.
func (d *desktop) Online() bool {
	v := global.Get("navigator").Get("onLine")
	return v.Type() != js.TypeBoolean || v.Bool()
}

// WatchNetwork: see platform.NetworkDesktop.
func (d *desktop) WatchNetwork(f func(online bool)) (stop func()) {
	var ls listeners
	stopped := false
	for _, event := range []string{"online", "offline"} {
		ls.on(global, event, func(js.Value) {
			d.b.loop.Post(func() {
				if !stopped {
					f(event == "online")
				}
			})
			d.b.pump()
		})
	}
	return func() {
		stopped = true
		ls.release()
	}
}
