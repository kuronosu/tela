package core

import "github.com/kuronosu/tela/internal/platform"

// Online reports whether the computer has a network, true where the system does
// not tell (platform.NetworkDesktop). UI thread.
func (d Desktop) Online() bool {
	n, ok := d.Services().(platform.NetworkDesktop)
	return !ok || n.Online()
}

// WatchNetwork calls f, on the UI thread, when Online changes, until stop is
// called. UI thread.
func (d Desktop) WatchNetwork(f func(online bool)) (stop func()) {
	n, ok := d.Services().(platform.NetworkDesktop)
	if !ok {
		return func() {}
	}
	return n.WatchNetwork(f)
}
