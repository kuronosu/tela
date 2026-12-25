//go:build cgobindings

package uikit

import (
	"fmt"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/corelocation"
)

var _ platform.Locator = desktop{}

// FollowLocation: see platform.Locator. iOS asks for the location while the app
// is in use, and gives it only then: without the background mode for it the app
// does not run in the background.
func (d desktop) FollowLocation(precise bool, f func(platform.Location, error)) (stop func()) {
	if err := darwin.Load(); err != nil {
		f(platform.Location{}, fmt.Errorf("uikit: FollowLocation: %w: %w", err, platform.ErrUnsupported))
		return func() {}
	}
	b := d.b
	return corelocation.Follow(&corelocation.Host{
		Texts: corelocation.Texts{
			Name:     "uikit",
			Settings: "Settings, Privacy & Security, Location Services",
			NoKey: "its Info.plist has no " + corelocation.Key + ", without which iOS does not answer; " +
				"build it with LOCATION=\"why the app needs the location\"",
		},
		Owner: b, Main: b.onMain, Guard: func(f func()) { f() },
		Release: func(all ...darwin.ID) {
			b.onMain(func() {
				for _, o := range all {
					darwin.Release(o)
				}
			})
		},
	}, precise, f)
}
