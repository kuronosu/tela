//go:build linux

package wayland

import (
	"image"
	"slices"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/xcursor"
	"github.com/kuronosu/tela/internal/platform/internal/xcursor/xcursortest"
	"github.com/kuronosu/tela/internal/platform/wayland/protocols"
)

// Colors of the test theme's cursors (cursorTheme).
const (
	arrowColor = 0xff000001
	textColor  = 0xff000002
	waitColor  = 0xff000003 // and the next one
)

// setCursorTheme makes a theme with an arrow and a text cursor of 24 and 48,
// and a wait cursor with two frames, the user's.
func setCursorTheme(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	still := func(color uint32) []byte {
		return xcursortest.File(
			xcursortest.Image{Nominal: 24, Width: 25, Height: 24, HotX: 4, HotY: 6, Color: color},
			xcursortest.Image{Nominal: 48, Width: 49, Height: 48, HotX: 8, HotY: 12, Color: color})
	}
	xcursortest.Theme(t, dir, "test", "", map[string][]byte{
		"left_ptr": still(arrowColor),
		"text":     still(textColor),
		"watch": xcursortest.File(
			xcursortest.Image{Nominal: 24, Width: 24, Height: 24, HotX: 4, HotY: 6, Delay: 20, Color: waitColor},
			xcursortest.Image{Nominal: 24, Width: 24, Height: 24, HotX: 5, HotY: 6, Delay: 30, Color: waitColor + 1}),
	})
	t.Setenv("XCURSOR_PATH", dir)
	t.Setenv("XCURSOR_THEME", "test")
	t.Setenv("XCURSOR_SIZE", "")
}

func withoutShapes(globals []fakeGlobal) []fakeGlobal {
	return slices.DeleteFunc(globals, func(g fakeGlobal) bool { return g.iface == "wp_cursor_shape_manager_v1" })
}

// cursorRig is a window with a buffer on a compositor without cursor shapes.
type cursorRig struct {
	*harness
	w               *Window
	ptr, win, shows uint32 // shows: the cursor's surface, once it shows one
}

func newCursorRig(t *testing.T, globals []fakeGlobal) *cursorRig {
	t.Helper()
	h := newHarness(t, withoutShapes(globals))
	w := openWindow(t, h, platform.WindowOptions{}, 200, 100, 1)
	expect[platform.ConfigureEvent](h)
	expect[platform.FrameEvent](h)
	h.ui(func() { w.Present(solid(w, 0, 0, 0), nil) })
	h.fc.until("wl_surface.commit")
	return &cursorRig{harness: h, w: w, ptr: h.fc.id("wl_pointer"), win: h.fc.id("wl_surface")}
}

func (r *cursorRig) enter(serial uint32) {
	r.fc.sendRaw(cat(event(r.ptr, 0, serial, r.win, 10.5, 20.25), event(r.ptr, 5)))
}

// want reads the requests up to the cursor's commit, and checks that it shows
// an image of the color in a buffer of the size and scale (0: no change of it)
// with set_cursor(serial, hot); serial 0 is for no set_cursor.
func (r *cursorRig) want(serial uint32, hot image.Point, color uint32, size image.Point, scale int32) []freq {
	r.t.Helper()
	rs := r.fc.waitReq(func(q freq) bool { return q.is("wl_surface.commit") && q.id != r.win })
	r.shows = rs[len(rs)-1].id
	set, i := find(rs, "wl_pointer.set_cursor")
	switch {
	case (i >= 0) != (serial != 0):
		r.t.Errorf("%v: set_cursor with serial %d wanted", rs, serial)
	case i >= 0 && (set.u(0) != serial || set.u(1) != r.shows || set.i(2) != int32(hot.X) || set.i(3) != int32(hot.Y)):
		r.t.Errorf("%v, want serial %d, surface %d and hotspot %v", set, serial, r.shows, hot)
	}
	at, i := find(rs, "wl_surface.attach")
	if i < 0 {
		r.t.Fatalf("no buffer in %v", rs)
	}
	b := r.fc.buffer(at.u(0))
	if b.w != int32(size.X) || b.h != int32(size.Y) || b.format != uint32(protocols.WlShmFormatArgb8888) {
		r.t.Errorf("buffer %+v, want %v in ARGB", b, size)
	}
	if got := ne.Uint32(r.fc.pixels(at.u(0))); got != color {
		r.t.Errorf("pixel %#x, want %#x", got, color)
	}
	if q, i := find(rs, "wl_surface.set_buffer_scale"); (i >= 0) != (scale != 0) || i >= 0 && q.i(0) != scale {
		r.t.Errorf("%v: want the buffer scale %d", rs, scale)
	}
	if q, i := find(rs, "wl_surface.damage_buffer"); i < 0 || q.i(2) != b.w || q.i(3) != b.h {
		r.t.Errorf("damage %v", q)
	}
	return rs
}

func (r *cursorRig) set(c platform.Cursor) { r.t.Helper(); r.ui(func() { r.w.SetCursor(c) }) }

func (r *cursorRig) wantHidden(serial uint32) {
	r.t.Helper()
	rs := r.fc.until("wl_pointer.set_cursor")
	if q := rs[len(rs)-1]; q.u(0) != serial || q.u(1) != 0 {
		r.t.Errorf("%v, want no surface with serial %d", q, serial)
	}
}

func TestThemeCursor(t *testing.T) {
	setCursorTheme(t)
	r := newCursorRig(t, standardGlobals(1))
	small, hot := image.Pt(25, 24), image.Pt(4, 6)
	r.enter(77)
	made := r.want(77, hot, arrowColor, small, 0)
	r.set(platform.CursorText)
	made = append(made, r.want(77, hot, textColor, small, 0)...)

	// Known already, also for one that the theme does not have.
	r.set(platform.CursorDefault)
	again := r.want(77, hot, arrowColor, small, 0)
	r.set(platform.CursorZoomIn)
	again = append(again, r.want(77, hot, arrowColor, small, 0)...)
	r.set(platform.CursorNone)
	r.wantHidden(77)
	r.enter(80)
	r.wantHidden(80)
	r.set(platform.CursorText)
	again = append(again, r.want(80, hot, textColor, small, 0)...)
	if q, i := find(again, "wl_shm.create_pool"); i >= 0 {
		t.Errorf("a cursor was read again: %v", q)
	}

	// Another scale of the cursor's surface: the image for it, its size a
	// multiple of the scale.
	r.fc.send(r.shows, 2, int32(2))
	made = append(made, r.want(80, hot, textColor, image.Pt(50, 48), 2)...)
	// Without an image for it, the nearest, whose scale it keeps.
	r.fc.send(r.shows, 2, int32(3))
	made = append(made, r.want(80, hot, textColor, image.Pt(50, 48), 0)...)
	r.fc.send(r.shows, 2, int32(1))
	r.want(80, hot, textColor, small, 1)

	// A scale while it is hidden shows nothing.
	r.set(platform.CursorNone)
	r.wantHidden(80)
	r.fc.send(r.shows, 2, int32(2))
	if rs := r.fc.quiet(30*time.Millisecond, "wl_pointer.set_cursor"); len(rs) > 0 {
		t.Errorf("%v while hidden", rs)
	}

	var buffers []uint32
	for _, q := range made {
		if q.is("wl_shm_pool.create_buffer") {
			buffers = append(buffers, q.u(0))
		}
	}
	if len(buffers) < 4 {
		t.Errorf("buffers %v", buffers)
	}
	r.b.Quit()
	surface := false
	for q := range r.fc.reqs {
		switch {
		case q.is("wl_buffer.destroy"):
			buffers = slices.DeleteFunc(buffers, func(id uint32) bool { return id == q.id })
		case q.is("wl_surface.destroy"):
			surface = surface || q.id == r.shows
		}
	}
	if len(buffers) > 0 || !surface {
		t.Errorf("at the end buffers %v are left, the surface is destroyed: %v", buffers, surface)
	}
}

// Before wl_compositor 6 the scale is that of the outputs under the cursor.
func TestThemeCursorOutputs(t *testing.T) {
	setCursorTheme(t)
	globals := standardGlobals(1)
	globals[0].version = 5
	other := globals[4]
	other.onBind = func(fc *fakeComp, id uint32) {
		fc.send(id, 3, int32(2))
		fc.send(id, 2)
	}
	r := newCursorRig(t, append(globals, other))
	var one, two uint32
	r.ui(func() { one, two = r.b.outputs[0].wl.ID(), r.b.outputs[1].wl.ID() })
	small, large, hot := image.Pt(25, 24), image.Pt(50, 48), image.Pt(4, 6)
	// The window's scale, the largest of the outputs, until the cursor is on one.
	r.enter(77)
	r.want(77, hot, arrowColor, large, 2)
	r.fc.send(r.shows, 0, one)
	r.want(77, hot, arrowColor, small, 1)
	r.fc.sendRaw(cat(event(r.shows, 0, two), event(r.shows, 1, one)))
	r.want(77, hot, arrowColor, large, 2)
	r.fc.sendRaw(cat(event(two, 3, int32(1)), event(two, 2)))
	r.want(77, hot, arrowColor, small, 1)
	r.fc.send(r.fc.id("wl_registry"), 1, uint32(len(r.fc.globals))) // two goes
	r.ui(func() {
		if n := len(r.b.seats[0].cursor.outputs); n != 0 {
			t.Errorf("the cursor is on %d outputs", n)
		}
	})
}

func TestThemeCursorAnimated(t *testing.T) {
	setCursorTheme(t)
	r := newCursorRig(t, standardGlobals(1))
	size := image.Pt(24, 24)
	r.ui(func() { r.w.SetCursor(platform.CursorWait) })
	r.enter(77)
	r.want(77, image.Pt(4, 6), waitColor, size, 0)
	r.want(77, image.Pt(5, 6), waitColor+1, size, 0)
	r.want(77, image.Pt(4, 6), waitColor, size, 0)

	idle := func(what string) {
		t.Helper()
		r.fc.quiet(30*time.Millisecond, "")
		var at int
		r.ui(func() {
			at = r.b.iterations
			if _, ok := r.b.cursorDeadline(); ok {
				t.Errorf("%s: a frame is due", what)
			}
		})
		if rs := r.fc.quiet(80*time.Millisecond, "wl_surface.commit"); len(rs) > 0 {
			t.Errorf("%s: %v", what, rs)
		}
		r.ui(func() {
			if n := r.b.iterations - at; n > 3 {
				t.Errorf("%s: %d passes of the loop", what, n)
			}
		})
	}
	r.fc.sendRaw(cat(event(r.ptr, 1, uint32(78), r.win), event(r.ptr, 5)))
	idle("after the pointer left")
	r.enter(79)
	r.want(79, image.Pt(4, 6), waitColor, size, 0)
	r.set(platform.CursorNone)
	idle("hidden")
	r.set(platform.CursorDefault)
	r.want(79, image.Pt(4, 6), arrowColor, image.Pt(25, 24), 0)
	idle("without frames")
}

func TestThemeCursorPointerLock(t *testing.T) {
	setCursorTheme(t)
	h := newHarness(t, withoutShapes(lockGlobalList()))
	_, w := kbSetup(t, h, "us", 0, 0)
	h.ui(func() { w.Present(solid(w, 0, 0, 0), nil) })
	h.fc.until("wl_surface.commit")
	r := &cursorRig{harness: h, w: w, ptr: h.fc.id("wl_pointer"), win: h.fc.id("wl_surface")}
	r.enter(77)
	r.want(77, image.Pt(4, 6), arrowColor, image.Pt(25, 24), 0)
	r.ui(w.LockPointer)
	rs := r.fc.until("zwp_pointer_constraints_v1.lock_pointer")
	r.fc.send(rs[len(rs)-1].u(0), 0) // locked
	r.wantHidden(77)
	r.set(platform.CursorText)
	r.wantHidden(77)
	r.ui(w.UnlockPointer)
	r.want(77, image.Pt(4, 6), textColor, image.Pt(25, 24), 0)
}

// Without a theme the cursor is the compositor's, and is not hidden.
func TestThemeCursorMissing(t *testing.T) {
	t.Setenv("XCURSOR_PATH", t.TempDir())
	r := newCursorRig(t, standardGlobals(1))
	r.enter(77)
	r.set(platform.CursorText)
	r.set(platform.CursorNone)
	if rs := r.fc.quiet(50*time.Millisecond, "wl_pointer.set_cursor"); len(rs) > 0 {
		t.Errorf("%v", rs)
	}
}

func TestPlaceCursor(t *testing.T) {
	for _, tc := range []struct {
		nominal, side, scale int
		want                 int32 // buffer scale
		size                 int
	}{
		{24, 24, 1, 1, 24},
		{48, 48, 2, 2, 48},
		{48, 49, 2, 2, 50},
		{24, 24, 2, 1, 24}, // only a small one: made larger, not half its size
		{32, 32, 2, 1, 32},
		{64, 64, 3, 3, 66},
		{96, 96, 1, 1, 96}, // only a large one
		{0, 24, 1, 1, 24},
	} {
		f := placeCursor(xcursor.Image{Nominal: tc.nominal, Width: tc.side, Height: tc.side, HotX: tc.side, HotY: 1}, 24, tc.scale)
		if f.scale != tc.want || f.size != image.Pt(tc.size, tc.size) || f.hot != image.Pt(tc.side/int(tc.want), 1/int(tc.want)) {
			t.Errorf("%+v: %+v", tc, f)
		}
	}
}
