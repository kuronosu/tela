//go:build linux

package wayland

import (
	"slices"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/wayland/protocols"
)

// lockRig is a window with the keyboard and the pointer, at 10.5,20.25, on a
// compositor that can lock it.
type lockRig struct {
	*harness
	w                *Window
	ptr, kb, surface uint32
}

func lockGlobalList() []fakeGlobal {
	return append(keyboardGlobals(),
		fakeGlobal{iface: "zwp_pointer_constraints_v1", version: 1},
		fakeGlobal{iface: "zwp_relative_pointer_manager_v1", version: 1})
}

func newLockRig(t *testing.T, globals []fakeGlobal) *lockRig {
	t.Helper()
	h := newHarness(t, globals)
	kb, w := kbSetup(t, h, "us", 0, 0)
	h.ui(func() { w.Present(solid(w, 0, 0, 0), nil) })
	h.fc.until("wl_surface.commit")
	r := &lockRig{harness: h, w: w, kb: kb, ptr: h.fc.id("wl_pointer"), surface: h.fc.id("wl_surface")}
	r.pointer(0, uint32(77), r.surface, 10.5, 20.25) // enter
	r.fc.until("wp_cursor_shape_device_v1.set_shape")
	r.wantPointer(platform.PointerEnter, platform.Point{}, 0)
	return r
}

// pointer sends an event of wl_pointer and its frame.
func (r *lockRig) pointer(opcode uint16, args ...any) {
	r.fc.sendRaw(cat(event(r.ptr, opcode, args...), event(r.ptr, 5)))
}

// relative is a relative_motion with the unaccelerated distance x,y.
func (r *lockRig) relative(x, y float64) []byte {
	return event(r.fc.id("zwp_relative_pointer_v1"), 0, uint32(0), uint32(1000), 9*x, 9*y, x, y)
}

func (r *lockRig) wantPointer(a platform.PointerAction, motion platform.Point, buttons platform.Buttons) {
	r.t.Helper()
	e := expect[platform.PointerEvent](r.harness)
	if e.Action != a || e.Motion != motion || e.Buttons != buttons || e.Pos != (platform.Point{X: 10.5, Y: 20.25}) {
		r.t.Errorf("got %+v, want %v with motion %v and buttons %b at 10.5,20.25", e, a, motion, buttons)
	}
}

func (r *lockRig) wantLock(locked bool) {
	r.t.Helper()
	if e := expect[platform.PointerLockEvent](r.harness); e.Locked != locked {
		r.t.Errorf("%+v, want Locked %v", e, locked)
	}
}

// ask asks for the lock and returns the id of the zwp_locked_pointer_v1.
func (r *lockRig) ask() uint32 {
	r.t.Helper()
	r.ui(r.w.LockPointer)
	rs := r.fc.until("zwp_pointer_constraints_v1.lock_pointer")
	if _, i := find(rs, "zwp_relative_pointer_manager_v1.get_relative_pointer"); i < 0 {
		r.t.Errorf("no relative pointer before the lock: %v", names(rs))
	}
	q := rs[len(rs)-1]
	if q.u(1) != r.surface || q.u(2) != r.ptr || q.u(3) != 0 || q.u(4) != uint32(protocols.ZwpPointerConstraintsV1LifetimeOneshot) {
		r.t.Errorf("%v", q)
	}
	return q.u(0)
}

// lock takes the lock and checks that the cursor goes.
func (r *lockRig) lock() uint32 {
	r.t.Helper()
	id := r.ask()
	r.fc.send(id, 0) // locked
	r.wantLock(true)
	r.wantHidden(77)
	return id
}

func (r *lockRig) wantHidden(serial uint32) {
	r.t.Helper()
	rs := r.fc.until("wl_pointer.set_cursor")
	if q := rs[len(rs)-1]; q.u(0) != serial || q.u(1) != 0 {
		r.t.Errorf("%v, want no surface with serial %d", q, serial)
	}
}

// wantReleased checks that both objects go and the cursor is back as shape.
func (r *lockRig) wantReleased(serial uint32, shape platform.Cursor) {
	r.t.Helper()
	rs := r.fc.until("wp_cursor_shape_device_v1.set_shape")
	for _, name := range []string{"zwp_locked_pointer_v1.destroy", "zwp_relative_pointer_v1.destroy"} {
		if _, i := find(rs, name); i < 0 {
			r.t.Errorf("no %s in %v", name, names(rs))
		}
	}
	if q := rs[len(rs)-1]; q.u(0) != serial || q.u(1) != uint32(cursorShape(shape)) {
		r.t.Errorf("%v, want shape %d with serial %d", q, cursorShape(shape), serial)
	}
}

func TestPointerLock(t *testing.T) {
	r := newLockRig(t, lockGlobalList())
	id := r.ask()
	r.ui(r.w.LockPointer) // asked for: nothing, or the fake complains
	r.fc.sendRaw(r.relative(5, 5))
	r.pointer(2, uint32(100), 10.5, 20.25) // the pointer still moves
	r.wantPointer(platform.PointerMove, platform.Point{}, 0)
	r.fc.send(id, 0)
	r.wantLock(true)
	r.wantHidden(77)
	r.ui(r.w.LockPointer)

	// The motions of a frame are one event; what a button follows comes before.
	r.fc.sendRaw(cat(r.relative(1.5, -2), r.relative(2, .5), event(r.ptr, 5)))
	r.wantPointer(platform.PointerMove, platform.Point{X: 3.5, Y: -1.5}, 0)
	primary := platform.ButtonPrimary.Mask()
	r.fc.sendRaw(cat(r.relative(1, 0), event(r.ptr, 3, uint32(80), uint32(100), uint32(btnLeft), uint32(1)), r.relative(0, 1), event(r.ptr, 5)))
	r.wantPointer(platform.PointerMove, platform.Point{X: 1}, 0)
	r.wantPointer(platform.PointerDown, platform.Point{}, primary)
	r.wantPointer(platform.PointerMove, platform.Point{Y: 1}, primary)
	// Without a frame, at the end of what was read; a zero one says nothing.
	r.fc.sendRaw(cat(r.relative(0, 0), r.relative(4, 4)))
	r.wantPointer(platform.PointerMove, platform.Point{X: 4, Y: 4}, primary)
	r.pointer(3, uint32(81), uint32(100), uint32(btnLeft), uint32(0))
	r.wantPointer(platform.PointerUp, platform.Point{}, 0)
	r.fc.sendRaw(cat(event(r.ptr, 9, uint32(0), int32(120)), event(r.ptr, 4, uint32(100), uint32(0), 15.), event(r.ptr, 5)))
	if e := expect[platform.ScrollEvent](r.harness); e.Steps.Y != 1 || e.Delta.Y != 15 || e.Pos != (platform.Point{X: 10.5, Y: 20.25}) {
		t.Errorf("scroll %+v", e)
	}

	// The cursor stays hidden, also with the serial of a new enter; neither
	// that nor a motion reaches the app.
	r.ui(func() { r.w.SetCursor(platform.CursorPointer) })
	r.wantHidden(77)
	r.pointer(0, uint32(90), r.surface, 50., 50.)
	r.wantHidden(90)
	r.pointer(2, uint32(100), 60., 60.)
	r.noEvent(20 * time.Millisecond)

	r.ui(r.w.UnlockPointer)
	r.ui(r.w.UnlockPointer)
	r.wantReleased(90, platform.CursorPointer)
	r.noEvent(20 * time.Millisecond) // no event for our own unlock
	r.pointer(1, uint32(91), r.surface)
	r.wantPointer(platform.PointerLeave, platform.Point{}, 0)
}

func TestPointerLockRefused(t *testing.T) {
	refused := func(r *lockRig) {
		r.t.Helper()
		r.ui(r.w.LockPointer)
		r.wantLock(false)
		if r.w.lock != nil {
			r.t.Error("a lock after the refusal")
		}
	}
	t.Run("no global", func(t *testing.T) {
		for i := range 2 {
			g := lockGlobalList()
			refused(newLockRig(t, slices.Delete(g, len(g)-1-i, len(g)-i)))
		}
	})
	t.Run("no focus", func(t *testing.T) {
		r := newLockRig(t, lockGlobalList())
		r.fc.send(r.kb, kbLeave, uint32(80), r.surface)
		expect[platform.FocusEvent](r.harness)
		refused(r)
	})
	t.Run("no pointer", func(t *testing.T) {
		r := newLockRig(t, lockGlobalList())
		r.pointer(1, uint32(80), r.surface)
		r.wantPointer(platform.PointerLeave, platform.Point{}, 0)
		refused(r)
	})
}

// An unlock before the answer, which may be on its way, leaves nothing; another
// lock may follow at once.
func TestPointerUnlockBeforeTheAnswer(t *testing.T) {
	r := newLockRig(t, lockGlobalList())
	id := r.ask()
	r.ui(func() {
		r.fc.send(id, 0) // before the requests of this call go out
		r.w.UnlockPointer()
		r.w.LockPointer()
	})
	q := r.fc.until("zwp_pointer_constraints_v1.lock_pointer")
	r.fc.send(q[len(q)-1].u(0), 0)
	r.wantLock(true)
	r.noEvent(20 * time.Millisecond)
}

// What ends the lock, and in which order the app hears of it.
func TestPointerLockEnds(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  func(r *lockRig, id uint32)
		want func(r *lockRig)
	}{
		{"the compositor", func(r *lockRig, id uint32) { r.fc.send(id, 1) }, nil},
		{"the keyboard", func(r *lockRig, id uint32) {
			r.fc.sendRaw(cat(event(r.kb, kbLeave, uint32(80), r.surface), event(id, 1)))
		}, func(r *lockRig) {
			if e := expect[platform.FocusEvent](r.harness); e.Focused {
				r.t.Errorf("%+v", e)
			}
		}},
		{"the pointer", func(r *lockRig, id uint32) {
			r.fc.sendRaw(cat(event(r.ptr, 1, uint32(80), r.surface), event(r.ptr, 5), event(id, 1)))
		}, func(r *lockRig) { r.wantPointer(platform.PointerLeave, platform.Point{}, 0) }},
		{"the seat has no pointer", func(r *lockRig, id uint32) {
			r.fc.send(r.fc.id("wl_seat"), 0, uint32(protocols.WlSeatCapabilityKeyboard))
		}, func(r *lockRig) { r.wantPointer(platform.PointerLeave, platform.Point{}, 0) }},
		{"the global", func(r *lockRig, id uint32) {
			i := slices.IndexFunc(r.fc.globals, func(g fakeGlobal) bool { return g.iface == "zwp_pointer_constraints_v1" })
			r.fc.send(r.fc.id("wl_registry"), 1, uint32(i+1))
		}, func(r *lockRig) {
			r.ui(r.w.LockPointer)
			r.wantLock(false)
		}},
		{"hidden", func(r *lockRig, id uint32) { r.ui(func() { r.w.SetVisible(false) }) }, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newLockRig(t, lockGlobalList())
			id := r.lock()
			tc.end(r, id)
			r.wantLock(false)
			r.wantReleased(77, platform.CursorDefault)
			if tc.want != nil {
				tc.want(r)
			}
			r.noEvent(20 * time.Millisecond)
		})
	}
	t.Run("closed", func(t *testing.T) { // the fake checks the order
		r := newLockRig(t, lockGlobalList())
		r.lock()
		r.ui(r.w.Close)
		r.wantReleased(77, platform.CursorDefault)
		r.fc.until("wl_surface.destroy")
		r.noEvent(20 * time.Millisecond)
	})
}

// The pointer may be locked over a caption: a press there is the app's.
func TestPointerLockOverACaption(t *testing.T) {
	r := newLockRig(t, lockGlobalList())
	r.ui(func() {
		r.w.SetHitRegions([]platform.HitRegion{{Rect: platform.Rect{W: 200, H: 100}, Kind: platform.HitCaption}})
	})
	r.lock()
	r.pointer(3, uint32(80), uint32(100), uint32(btnLeft), uint32(1))
	r.wantPointer(platform.PointerDown, platform.Point{}, platform.ButtonPrimary.Mask())
}
