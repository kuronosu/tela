//go:build linux

package freedesktop

import (
	"errors"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/platform"
)

func TestBadge(t *testing.T) {
	addr := privateBus(t)
	dock := connect(t, addr)
	signals := make(chan *dbus.Signal, 16)
	dock.Signal(signals)
	if err := dock.AddMatchSignal(dbus.WithMatchInterface(ifaceLauncherEntry)); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, addr)
	app := platform.HandlerApp{ID: "org.example.Mail", Name: "Mail"}
	for _, n := range []int{3, 0} {
		if err := h.d.SetBadge(app, n); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the signal", func() bool {
			select {
			case s := <-signals:
				var uri string
				var values map[string]dbus.Variant
				if s.Name != ifaceLauncherEntry+".Update" {
					return false // NameAcquired
				}
				if dbus.Store(s.Body, &uri, &values) != nil || uri != "application://org.example.Mail.desktop" ||
					values["count"].Value() != int64(n) || values["count-visible"].Value() != (n > 0) {
					t.Errorf("SetBadge(%d) sends %v", n, s)
				}
				return true
			default:
				return false
			}
		})
	}
	h.d.Close()
	if err := h.d.SetBadge(app, 1); !errors.Is(err, platform.ErrUnsupported) {
		t.Errorf("after Close: %v", err)
	}
	none := newHarness(t, "unix:path=/nonexistent/bus")
	if err := none.d.SetBadge(app, 1); !errors.Is(err, platform.ErrUnsupported) {
		t.Errorf("without a bus: %v", err)
	}
}
