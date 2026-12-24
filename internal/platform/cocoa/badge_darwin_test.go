//go:build darwin

package cocoa

import (
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/platform"
)

// TestSetBadge reads the label of the Dock tile back.
func TestSetBadge(t *testing.T) {
	b := newBackend(t)
	d := b.Desktop().(platform.BadgeDesktop)
	id := platform.HandlerApp{ID: "dev.telaui.test", Name: "Tela test"}
	desktopRun(t, b, 20*time.Second, func(*Window) {
		if dockTile() == 0 {
			t.Error("NSApp has no dockTile")
		}
		for _, c := range []struct {
			n    int
			want string
		}{{3, "3"}, {1000, "99+"}, {0, ""}, {7, "7"}, {0, ""}} {
			if err := d.SetBadge(id, c.n); err != nil {
				t.Errorf("SetBadge(%d): %v", c.n, err)
			}
			if got := darwin.GoString(darwin.Send(dockTile(), darwin.Sel("badgeLabel"))); got != c.want {
				t.Errorf("SetBadge(%d): the label is %q, want %q", c.n, got, c.want)
			}
		}
		mustPanic(t, "SetBadge(-1)", func() { _ = d.SetBadge(id, -1) })
	}, func(*Window, platform.Event) bool { return true })
	onMain(func() {
		if err := d.SetBadge(id, 1); err == nil {
			t.Error("SetBadge after Run = nil, want an error")
		}
	})
}
