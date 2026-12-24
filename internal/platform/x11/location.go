//go:build linux

package x11

import "github.com/kuronosu/tela/internal/platform"

var _ platform.Locator = desktop{}

// FollowLocation: see platform.Locator. desktop has only the methods of
// platform.Desktop of what it wraps.
func (d desktop) FollowLocation(precise bool, f func(platform.Location, error)) (stop func()) {
	return d.b.desktop.FollowLocation(precise, f)
}
