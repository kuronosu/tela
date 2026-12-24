//go:build linux

package x11

import "github.com/kuronosu/tela/internal/platform"

// The optional services of contract v22 (ADR-375), those of freedesktop:
// desktop has only the methods of platform.Desktop of what it wraps.

var _ platform.AwakeDesktop = desktop{}

// KeepAwake: see platform.AwakeDesktop.
func (d desktop) KeepAwake(on bool, reason string, failed func(error)) error {
	return d.b.desktop.KeepAwake(on, reason, failed)
}

var _ platform.NetworkDesktop = desktop{}

// Online: see platform.NetworkDesktop.
func (d desktop) Online() bool { return d.b.desktop.Online() }

// WatchNetwork: see platform.NetworkDesktop.
func (d desktop) WatchNetwork(f func(online bool)) (stop func()) {
	return d.b.desktop.WatchNetwork(f)
}

var _ platform.BadgeDesktop = desktop{}

// SetBadge: see platform.BadgeDesktop.
func (d desktop) SetBadge(app platform.HandlerApp, n int) error {
	return d.b.desktop.SetBadge(app, n)
}
