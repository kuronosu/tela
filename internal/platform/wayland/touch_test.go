//go:build linux

package wayland

import (
	"slices"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/wayland/protocols"
)

// Event opcodes of wl_touch.
const (
	touchDown = iota
	touchUp
	touchMotion
	touchFrame
	touchCancel
)

const allButKeys = uint32(protocols.WlSeatCapabilityPointer | protocols.WlSeatCapabilityTouch)

// touchGlobals are the standard ones with a touch screen on the seat.
func touchGlobals() []fakeGlobal {
	g := standardGlobals(1)
	seat := slices.IndexFunc(g, func(g fakeGlobal) bool { return g.iface == "wl_seat" })
	g[seat].onBind = func(fc *fakeComp, id uint32) { fc.send(id, 0, allButKeys) }
	return g
}

func expectTouch(t *testing.T, h *harness, a platform.PointerAction, x, y float32) platform.PointerEvent {
	t.Helper()
	e := expect[platform.PointerEvent](h)
	want := platform.PointerEvent{Action: a, Kind: platform.PointerTouch, ID: e.ID, Pos: platform.Point{X: x, Y: y}, Time: e.Time}
	if a == platform.PointerDown || a == platform.PointerMove {
		want.Buttons = platform.ButtonPrimary.Mask()
	}
	if a == platform.PointerDown || a == platform.PointerUp {
		want.Button = platform.ButtonPrimary
	}
	if e != want {
		t.Errorf("got %+v, want %+v", e, want)
	}
	return e
}

func TestTouch(t *testing.T) {
	h := newHarness(t, touchGlobals())
	w := openWindow(t, h, platform.WindowOptions{}, 200, 100, 1)
	expect[platform.ConfigureEvent](h)
	expect[platform.FrameEvent](h)
	touch, surface, seat := h.fc.id("wl_touch"), h.fc.id("wl_surface"), h.fc.id("wl_seat")

	// Two fingers. Nothing arrives before the frame, and a frame's moves
	// are one for each finger.
	h.fc.send(touch, touchDown, uint32(30), uint32(0), surface, int32(0), 10.5, 20.25)
	h.noEvent(20 * time.Millisecond)
	h.fc.send(touch, touchFrame)
	first := expectTouch(t, h, platform.PointerDown, 10.5, 20.25)
	h.fc.sendRaw(cat(
		event(touch, touchDown, uint32(31), uint32(0), surface, int32(1), 60.0, 20.0), event(touch, touchFrame)))
	second := expectTouch(t, h, platform.PointerDown, 60, 20)
	if first.ID == second.ID {
		t.Errorf("both fingers have the ID %d", first.ID)
	}
	h.fc.sendRaw(cat(
		event(touch, touchMotion, uint32(1), int32(0), 11.0, 21.0), event(touch, touchMotion, uint32(1), int32(1), 61.0, 21.0),
		event(touch, touchMotion, uint32(2), int32(0), 12.0, 22.0), event(touch, touchMotion, uint32(2), int32(1), -5.0, 300.0),
		event(touch, touchFrame)))
	if e := expectTouch(t, h, platform.PointerMove, 12, 22); e.ID != first.ID {
		t.Errorf("the first finger is now %d", e.ID)
	}
	if e := expectTouch(t, h, platform.PointerMove, -5, 300); e.ID != second.ID {
		t.Errorf("the second finger is now %d", e.ID)
	}
	h.fc.sendRaw(cat(event(touch, touchUp, uint32(32), uint32(3), int32(0)), event(touch, touchFrame)))
	if e := expectTouch(t, h, platform.PointerUp, 12, 22); e.ID != first.ID {
		t.Errorf("finger %d went up, want the first", e.ID)
	}
	h.ui(func() {
		if s := h.b.seats[0]; s.serial != 32 || h.b.lastSerial != 32 {
			t.Errorf("the serial for the clipboard and activation is %d, %d; want the touch's 32", s.serial, h.b.lastSerial)
		}
	})

	// A gesture of the compositor takes the other one: no frame follows, and
	// its up is nobody's.
	h.fc.send(touch, touchCancel)
	if e := expectTouch(t, h, platform.PointerCancel, -5, 300); e.ID != second.ID {
		t.Errorf("finger %d was cancelled, want the second", e.ID)
	}
	h.fc.sendRaw(cat(event(touch, touchUp, uint32(33), uint32(4), int32(1)), event(touch, touchFrame)))
	h.noEvent(20 * time.Millisecond)

	// The capability goes with a finger down, and comes back.
	h.fc.sendRaw(cat(event(touch, touchDown, uint32(34), uint32(0), surface, int32(0), 1.0, 2.0), event(touch, touchFrame)))
	if e := expectTouch(t, h, platform.PointerDown, 1, 2); e.ID == first.ID || e.ID == second.ID {
		t.Errorf("a finger got the ID %d of one before it", e.ID)
	}
	h.fc.send(seat, 0, uint32(protocols.WlSeatCapabilityPointer))
	expectTouch(t, h, platform.PointerCancel, 1, 2)
	h.fc.until("wl_touch.release")
	h.fc.send(seat, 0, allButKeys)
	h.fc.until("wl_seat.get_touch")
	touch = h.fc.id("wl_touch")

	// A finger that is down when its window hides or closes.
	h.ui(func() { w.Present(solid(w, 0, 0, 0), nil) })
	h.fc.sendRaw(cat(event(touch, touchDown, uint32(35), uint32(0), surface, int32(0), 3.0, 4.0), event(touch, touchFrame)))
	expectTouch(t, h, platform.PointerDown, 3, 4)
	h.ui(func() { w.SetVisible(false) })
	for {
		if e, ok := h.event().ev.(platform.PointerEvent); ok {
			if e.Action != platform.PointerCancel {
				t.Errorf("hiding the window gave %+v, want a cancel", e)
			}
			break
		}
	}
	h.ui(func() { w.Close() })
	h.fc.sendRaw(cat(event(touch, touchMotion, uint32(5), int32(0), 5.0, 5.0), event(touch, touchUp, uint32(36), uint32(5), int32(0)), event(touch, touchFrame)))
	h.noEvent(20 * time.Millisecond)
}

// A finger on the title bar and on the borders of a window that draws them.
func TestTouchCaption(t *testing.T) {
	h := newHarness(t, touchGlobals())
	presentFrames(h)
	w, _ := openCtl(t, h, platform.WindowOptions{Frameless: true}, 300, 200, 1, protocols.XdgToplevelStateActivated)
	expect[platform.ConfigureEvent](h)
	expectState(t, h, platform.WindowState{ClientSideDecorations: true})
	expect[platform.FocusEvent](h)
	expect[platform.FrameEvent](h)
	h.fc.until("wl_surface.commit")
	h.ui(func() {
		w.SetHitRegions([]platform.HitRegion{
			{Kind: platform.HitCaption, Rect: platform.Rect{W: 300, H: 30}},
			{Kind: platform.HitClose, Rect: platform.Rect{X: 270, W: 30, H: 30}},
		})
	})
	touch, surface, seat := h.fc.id("wl_touch"), h.fc.id("wl_surface"), h.fc.id("wl_seat")
	down := func(serial, ms uint32, id int32, x, y float64) {
		h.fc.sendRaw(cat(event(touch, touchDown, serial, ms, surface, id, x, y), event(touch, touchFrame)))
	}
	move := func(id int32, x, y float64) {
		h.fc.sendRaw(cat(event(touch, touchMotion, uint32(0), id, x, y), event(touch, touchFrame)))
	}
	up := func(serial uint32, id int32) {
		h.fc.sendRaw(cat(event(touch, touchUp, serial, uint32(0), id), event(touch, touchFrame)))
	}
	last := func(name string) freq {
		t.Helper()
		r := h.fc.until(name)
		return r[len(r)-1]
	}

	down(11, 0, 0, 298, 100)
	if r := last("xdg_toplevel.resize"); r.u(0) != seat || r.u(1) != 11 || r.u(2) != uint32(protocols.XdgToplevelResizeEdgeRight) {
		t.Errorf("resize = %v", r)
	}
	move(0, 250, 100)
	up(12, 0)
	h.noEvent(20 * time.Millisecond)

	down(20, 0, 0, 100, 12)
	move(0, 103, 12)
	h.fc.quiet(20*time.Millisecond, "xdg_toplevel.move")
	move(0, 120, 12)
	if r := last("xdg_toplevel.move"); r.u(0) != seat || r.u(1) != 20 {
		t.Errorf("move = %v, want the down's serial 20", r)
	}
	h.fc.send(touch, touchCancel) // as compositors do when they take it
	h.noEvent(20 * time.Millisecond)

	// Two fingers at once are not a double tap; two taps are.
	down(30, 0, 0, 100, 12)
	down(31, 0, 1, 120, 12)
	up(32, 0)
	up(33, 1)
	if e := expect[platform.CaptionClickEvent](h); e.Pos != (platform.Point{X: 100, Y: 12}) {
		t.Errorf("caption click at %v", e.Pos)
	}
	h.noEvent(20 * time.Millisecond)
	h.fc.quiet(0, "xdg_toplevel.set_maximized")
	down(34, 0, 0, 100, 12)
	up(35, 0)
	down(36, 0, 0, 130, 20)
	up(37, 0)
	last("xdg_toplevel.set_maximized")
	expect[platform.CaptionClickEvent](h)

	down(40, 0, 0, 285, 12) // the close button is the app's
	expectTouch(t, h, platform.PointerDown, 285, 12)
	up(41, 0)
	expectTouch(t, h, platform.PointerUp, 285, 12)
	h.noEvent(20 * time.Millisecond)
}

// A drag that starts from a finger has the serial of its down.
func TestTouchDragSource(t *testing.T) {
	h := newHarness(t, append(touchGlobals(), fakeGlobal{iface: "wl_data_device_manager", version: 3}))
	started := make(chan error, 1)
	h.onEvent = func(w platform.Window, e platform.Event) {
		if pe, ok := e.(platform.PointerEvent); ok && pe.Action == platform.PointerDown {
			started <- w.StartDrag(platform.DragOptions{Data: platform.Data{{Type: platform.MIMEText, Bytes: []byte("drag")}}, Allowed: platform.DropCopy})
		}
	}
	openWindow(t, h, platform.WindowOptions{}, 100, 100, 1)
	expect[platform.ConfigureEvent](h)
	expect[platform.FrameEvent](h)
	ptr, touch, surface := h.fc.id("wl_pointer"), h.fc.id("wl_touch"), h.fc.id("wl_surface")

	// The mouse rests on the window meanwhile, and stays.
	h.fc.sendRaw(cat(event(ptr, ptrEnter, uint32(30), surface, 5.0, 5.0), event(ptr, ptrFrame)))
	expect[platform.PointerEvent](h)
	h.fc.sendRaw(cat(
		event(touch, touchDown, uint32(31), uint32(0), surface, int32(0), 50.0, 50.0), event(touch, touchFrame),
		// Motion queued behind the down: the drag takes it.
		event(touch, touchMotion, uint32(1), int32(0), 60.0, 50.0), event(touch, touchFrame)))
	if err := <-started; err != nil {
		t.Fatalf("StartDrag = %v", err)
	}
	down := expectTouch(t, h, platform.PointerDown, 50, 50)
	if e := expectTouch(t, h, platform.PointerCancel, 60, 50); e.ID != down.ID {
		t.Errorf("finger %d was cancelled, want %d", e.ID, down.ID)
	}
	if r := h.fc.until("wl_data_device.start_drag"); r[len(r)-1].u(1) != surface || r[len(r)-1].u(3) != 31 {
		t.Errorf("start_drag = %v, want the surface %d and the down's serial 31", r[len(r)-1], surface)
	}
	h.fc.sendRaw(cat(event(touch, touchUp, uint32(32), uint32(2), int32(0)), event(touch, touchFrame)))
	h.noEvent(20 * time.Millisecond)
	src := h.fc.id("wl_data_source")
	h.fc.sendRaw(cat(event(src, dsAction, actCopy), event(src, dsDropPerfomed), event(src, dsDndFinished)))
	if e := expect[platform.DragDoneEvent](h); e.Effect != platform.DropCopy {
		t.Errorf("the drag gave %v, want a copy", e.Effect)
	}
	h.fc.sendRaw(cat(event(ptr, ptrMotion, uint32(3), 6.0, 6.0), event(ptr, ptrFrame)))
	if e := expect[platform.PointerEvent](h); e.Action != platform.PointerMove || e.Kind != platform.PointerMouse {
		t.Errorf("the mouse gave %+v, want a move", e)
	}
}

// A drag takes the queued events of its own pointer alone: the up of another
// finger, read with the event that starts the drag, is the app's.
func TestTouchBesideADrag(t *testing.T) {
	for _, mouse := range []bool{false, true} {
		h := newHarness(t, append(touchGlobals(), fakeGlobal{iface: "wl_data_device_manager", version: 3}))
		started := make(chan error, 1)
		h.onEvent = func(w platform.Window, e platform.Event) {
			if pe, ok := e.(platform.PointerEvent); ok && pe.Action == platform.PointerMove {
				started <- w.StartDrag(platform.DragOptions{Data: platform.Data{{Type: platform.MIMEText, Bytes: []byte("drag")}}, Allowed: platform.DropCopy})
			}
		}
		openWindow(t, h, platform.WindowOptions{}, 100, 100, 1)
		expect[platform.ConfigureEvent](h)
		expect[platform.FrameEvent](h)
		ptr, touch, surface := h.fc.id("wl_pointer"), h.fc.id("wl_touch"), h.fc.id("wl_surface")
		h.fc.sendRaw(cat(event(touch, touchDown, uint32(31), uint32(0), surface, int32(1), 80.0, 50.0), event(touch, touchFrame)))
		other := expectTouch(t, h, platform.PointerDown, 80, 50)
		var move []byte
		if mouse {
			h.fc.sendRaw(cat(event(ptr, ptrEnter, uint32(32), surface, 5.0, 5.0),
				event(ptr, ptrButton, uint32(33), uint32(1), uint32(btnLeft), uint32(1)), event(ptr, ptrFrame)))
			expect[platform.PointerEvent](h)
			expect[platform.PointerEvent](h)
			move = cat(event(ptr, ptrMotion, uint32(2), 20.0, 5.0), event(ptr, ptrFrame))
		} else {
			h.fc.sendRaw(cat(event(touch, touchDown, uint32(32), uint32(0), surface, int32(0), 50.0, 50.0), event(touch, touchFrame)))
			expectTouch(t, h, platform.PointerDown, 50, 50)
			move = cat(event(touch, touchMotion, uint32(2), int32(0), 60.0, 50.0), event(touch, touchFrame))
		}
		h.fc.sendRaw(cat(move, event(touch, touchUp, uint32(34), uint32(3), int32(1)), event(touch, touchFrame)))
		if err := <-started; err != nil {
			t.Fatalf("StartDrag = %v", err)
		}
		expect[platform.PointerEvent](h) // the move
		if e := expectTouch(t, h, platform.PointerUp, 80, 50); e.ID != other.ID {
			t.Errorf("finger %d went up, want %d", e.ID, other.ID)
		}
		if e := expect[platform.PointerEvent](h); e.Action != platform.PointerCancel || (e.Kind == platform.PointerMouse) != mouse {
			t.Errorf("the pointer of the drag gave %+v, want a cancel", e)
		}
	}
}

// What the user points with is what the seats have, also when it changes.
func TestPointerDevices(t *testing.T) {
	h := newHarness(t, touchGlobals())
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	h.start()
	seat := h.fc.id("wl_seat")
	h.ui(func() {
		if p := h.b.Settings().Pointers; p != platform.PointersFineAndCoarse {
			t.Errorf("a pointer and a touch screen: %d", p)
		}
	})
	for _, tc := range []struct {
		caps uint32
		want platform.PointerDevices
	}{
		{uint32(protocols.WlSeatCapabilityTouch), platform.PointersCoarse},
		{0, platform.PointersFine},
		{allButKeys, platform.PointersFineAndCoarse},
		{uint32(protocols.WlSeatCapabilityPointer), platform.PointersFine},
	} {
		h.fc.send(seat, 0, tc.caps)
		if e := expect[platform.SettingsEvent](h); e.Settings.Pointers != tc.want {
			t.Errorf("capabilities %d: %d, want %d", tc.caps, e.Settings.Pointers, tc.want)
		}
	}
}
