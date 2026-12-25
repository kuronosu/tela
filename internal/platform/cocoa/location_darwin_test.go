//go:build darwin

package cocoa

import (
	"errors"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// TestLocationWithoutKey: a test binary has no Info.plist, so the answer is an
// error at once, and nobody is asked.
func TestLocationWithoutKey(t *testing.T) {
	b := newBackend(t)
	d := b.Desktop().(platform.Locator)
	follow := func(want error) {
		t.Helper()
		var got []error
		stop := d.FollowLocation(true, func(l platform.Location, err error) {
			if l != (platform.Location{}) {
				t.Errorf("got the location %+v", l)
			}
			got = append(got, err)
		})
		stop()
		stop()
		if len(got) != 1 || !errors.Is(got[0], want) {
			t.Errorf("FollowLocation answered %v, want one %v", got, want)
		}
	}
	follow(platform.ErrUnsupported) // from this goroutine, before Run
	desktopRun(t, b, 20*time.Second, func(*Window) { follow(platform.ErrUnsupported) },
		func(*Window, platform.Event) bool { return true })
	if b.desk.locationEnd != nil {
		t.Error("a location manager was made")
	}
	follow(errClosed)
}
