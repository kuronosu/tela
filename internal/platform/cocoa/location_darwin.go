//go:build darwin

package cocoa

import (
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/corelocation"
)

// The device's position (ADR-371, ADR-375) is package corelocation's.

var _ platform.Locator = desktop{}

// FollowLocation: see platform.Locator.
func (d desktop) FollowLocation(precise bool, f func(platform.Location, error)) (stop func()) {
	b := d.b
	b.mu.Lock()
	stopped := b.stopped
	b.mu.Unlock()
	if stopped {
		f(platform.Location{}, errClosed)
		return func() {}
	}
	return corelocation.Follow(b.locationHost(), precise, f)
}

func (b *Backend) locationHost() *corelocation.Host {
	return &corelocation.Host{
		Texts: corelocation.Texts{
			Name:     "cocoa",
			Settings: "System Settings, Privacy & Security, Location Services",
			NoKey: "the program has no " + corelocation.Key + " in an Info.plist, without which macOS does not answer; " +
				"declare Services: tela.Services{Location: \"why the app needs it\"} in the tela.App, and start the bundle that tela run, tela build or tela package makes",
		},
		Owner: b, Main: b.onMain, Guard: b.guard, Release: b.releaseLater,
		Began: func() { b.desk.locationEnd = func() { corelocation.End(b) } },
	}
}
