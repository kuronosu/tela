//go:build linux

package wayland

import (
	"slices"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// A touchpad's pinch is the wheel with Ctrl, at the pointer, and Ctrl is not
// held after it.
func TestPinch(t *testing.T) {
	seat := slices.IndexFunc(standardGlobals(1), func(g fakeGlobal) bool { return g.iface == "wl_seat" })
	for _, tc := range []struct {
		name string
		at   int // where the compositor lists the gestures: before the seat or after
	}{{"after the seat", seat + 1}, {"before the seat", seat}} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, slices.Insert(standardGlobals(1), tc.at, fakeGlobal{iface: "zwp_pointer_gestures_v1", version: 3}))
			w := openWindow(t, h, platform.WindowOptions{}, 200, 100, 1)
			expect[platform.ConfigureEvent](h)
			expect[platform.FrameEvent](h)
			h.ui(func() { w.Present(solid(w, 0, 0, 0), nil) })
			h.fc.until("wl_surface.commit")
			ptr, surface, pinch := h.fc.id("wl_pointer"), h.fc.id("wl_surface"), h.fc.id("zwp_pointer_gesture_pinch_v1")
			h.fc.send(ptr, 0, uint32(77), surface, 10.5, 20.25) // enter
			h.fc.send(ptr, 5)                                   // frame
			expect[platform.PointerEvent](h)

			h.fc.send(pinch, 1, uint32(999), 0., 0., 3., 0.)                  // an update of no pinch
			h.fc.send(pinch, 0, uint32(78), uint32(1000), surface, uint32(2)) // begin
			h.fc.send(pinch, 1, uint32(1001), 0., 0., 1., 0.)                 // the fingers moved together
			h.fc.send(pinch, 1, uint32(1002), 4., 1., 1.5, 3.)
			h.fc.send(pinch, 1, uint32(1003), 0., 0., .75, 0.)
			h.fc.send(pinch, 2, uint32(79), uint32(1004), int32(0)) // end
			h.fc.send(pinch, 1, uint32(1005), 0., 0., 2., 0.)
			for _, want := range []float32{-40.546513, 69.314720} { // -100 ln 1.5, 100 ln 2
				e := expect[platform.ScrollEvent](h)
				if d := e.Delta.Y - want; d*d > 1e-6 || e.Delta.X != 0 || e.Steps != (platform.Point{}) || e.Phase != platform.ScrollPhaseNone ||
					e.Mods != platform.ModCtrl || e.Pos != (platform.Point{X: 10.5, Y: 20.25}) {
					t.Errorf("the pinch gave %+v, want Ctrl and %v", e, want)
				}
			}
			h.fc.send(ptr, 2, uint32(1006), 11.0, 21.0) // motion
			h.fc.send(ptr, 5)
			if e := expect[platform.PointerEvent](h); e.Mods != 0 {
				t.Errorf("after the pinch: %+v", e)
			}
			h.noEvent(20 * time.Millisecond)
		})
	}
}
