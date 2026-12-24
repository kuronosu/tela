//go:build linux

package wayland

import (
	"errors"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// TestIdleInhibitors: without a bus, KeepAwake gives every window an idle
// inhibitor, those that open later too.
func TestIdleInhibitors(t *testing.T) {
	h, w, _ := mappedCtl(t, ctlGlobals("zwp_idle_inhibit_manager_v1"), platform.WindowOptions{})
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	const create, destroy = "zwp_idle_inhibit_manager_v1.create_inhibitor", "zwp_idle_inhibitor_v1.destroy"
	h.fc.quiet(30*time.Millisecond, create)
	awake := func(on bool) {
		t.Helper()
		h.ui(func() {
			if err := h.b.Desktop().(platform.AwakeDesktop).KeepAwake(on, "", nil); err != nil {
				t.Errorf("KeepAwake(%t): %v", on, err)
			}
		})
	}
	awake(true)
	if r, _ := find(h.fc.until(create), create); r.u(1) != h.fc.id("wl_surface") {
		t.Errorf("create_inhibitor = %v, want the window's surface", r)
	}
	var second platform.Window
	h.ui(func() { second, _ = h.b.NewWindow(platform.WindowOptions{Hidden: true}) })
	h.fc.until(create)
	h.ui(second.Close)
	reqs := h.fc.until("wl_surface.destroy")
	if _, i := find(reqs, destroy); i < 0 {
		t.Errorf("closing %v keeps the inhibitor", names(reqs))
	}
	awake(false)
	h.fc.until(destroy)
	h.ui(func() { second, _ = h.b.NewWindow(platform.WindowOptions{Hidden: true}) })
	h.fc.quiet(30*time.Millisecond, create)
	awake(true)
	h.fc.until(create)
	h.fc.until(create)
	awake(false)
	_ = w
}

func TestKeepAwakeWithoutIdleInhibit(t *testing.T) {
	h, _, _ := mappedCtl(t, ctlGlobals(), platform.WindowOptions{})
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	h.ui(func() {
		if err := h.b.Desktop().(platform.AwakeDesktop).KeepAwake(true, "", nil); !errors.Is(err, platform.ErrUnsupported) {
			t.Errorf("KeepAwake = %v, want ErrUnsupported", err)
		}
	})
}
