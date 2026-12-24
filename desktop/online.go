package desktop

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/core"
)

// UseOnline reports whether the computer has a network, and builds the component
// again when that changes, as the web's navigator.onLine and its events:
//
//	if !desktop.UseOnline() {
//	    return Banner("You are offline. What you write is kept here.")
//	}
//
// False is certain; true is not: the network may not reach the internet, or the
// server may be down. So use it to say why something fails or to wait, and find
// out with a request. It is true where the system does not tell, as Windows for
// now, and in a picture of the app (tela snapshot). On Linux and macOS it is false
// without a route out of the computer's own network; on Linux, where the desktop
// portal or NetworkManager tells, it is true for a moment at first. package web's
// queries that failed or are out of date ask again by themselves when the network
// is back. Tests change it with telatest's App.SetOnline.
func UseOnline() bool {
	w := tela.UseWindow()
	online, set := tela.UseState(tela.UseOnce(func() bool {
		d, ok := core.DesktopOf(w)
		return !ok || d.Online()
	}))
	tela.UseMount(func() func() {
		d, ok := core.DesktopOf(w)
		if !ok {
			return nil
		}
		set.Set(d.Online())
		return d.WatchNetwork(set.Set)
	})
	return online
}
