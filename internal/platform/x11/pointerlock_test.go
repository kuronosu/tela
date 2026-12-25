//go:build linux

package x11

import (
	"testing"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/x11/internal/xgb"
	"github.com/kuronosu/tela/internal/platform/x11/internal/xgb/xproto"
)

// lockRig is the window 7 of a backend at scale 2, 300x200 physical pixels, with
// the keyboard and the pointer, which is at 20,40.
type lockRig struct {
	t    *testing.T
	b    *Backend
	x    *fakeX
	w    *Window
	feed func(...xgb.Event) string
}

func newLockRig(t *testing.T, core bool) *lockRig {
	b, feed, _ := xiBackend(t)
	if core {
		b.xi = xiState{}
	}
	r := &lockRig{t: t, b: b, x: newFakeX(b), w: b.windows[7], feed: feed}
	r.x.pointer.X, r.x.pointer.Y = 20, 40
	r.w.mapped = true
	r.want("focus", feed(xproto.FocusInEvent{Event: 7}, r.enter(20, 40)), "focus true; pointer enter 10,20 btn=0 held=0 mods=0")
	r.x.take()
	return r
}

func (r *lockRig) enter(x, y int16) xgb.Event {
	if !r.b.xi.ok {
		return xproto.EnterNotifyEvent{Event: 7, EventX: x, EventY: y, Detail: xproto.NotifyDetailNonlinear}
	}
	return xiCrossing(xiEnter, float64(x), float64(y), 0, xproto.NotifyDetailNonlinear, nil, 0)
}

func (r *lockRig) leave(x, y int16, mode byte) xgb.Event {
	return xiCrossing(xiLeave, float64(x), float64(y), mode, xproto.NotifyDetailNonlinear, nil, 0)
}

func (r *lockRig) motion(x, y float64) xgb.Event {
	if !r.b.xi.ok {
		return xproto.MotionNotifyEvent{Event: 7, EventX: int16(x), EventY: int16(y)}
	}
	return xiEv{evtype: xiMotion, source: 12, x: x, y: y}.bytes()
}

// fence is the message that the backend sent last, back from the server.
func (r *lockRig) fence() xgb.Event {
	return clientMsg(7, r.b.atoms.telaFence, r.b.lock.fence)
}

func (r *lockRig) want(what, got, want string) {
	r.t.Helper()
	if got != want {
		r.t.Errorf("%s:\n got %s\nwant %s", what, got, want)
	}
}

// lock takes the lock and lets its fence pass.
func (r *lockRig) lock() {
	r.t.Helper()
	r.w.LockPointer()
	r.want("lock", r.feed(r.fence()), "locked true")
	r.x.take()
}

// rawMotion is an XI_RawMotion: the values of the valuators 0 and up, whose
// accelerated ones are nine times those.
func rawMotion(source uint16, values ...float64) xgb.RawEvent {
	n := len(values)
	e := genericEvent(xiRawMotion, 36+16*n)
	le.PutUint16(e[20:], source)
	le.PutUint16(e[22:], 1)
	e[32] = byte(1<<n - 1)
	for i, v := range values {
		putFP3232(e[36+8*i:], 9*v)
		putFP3232(e[36+8*(n+i):], v)
	}
	return e
}

func TestPointerLock(t *testing.T) {
	r := newLockRig(t, false)
	r.w.LockPointer()
	r.w.LockPointer()
	r.want("requests", r.x.take(), "lock win=7 device=2; warp win=7 150,100; msg _TELA_FENCE to=7 win=7 [1 0 0 0 0]")
	// What the server sent before the grab, and the warp's own event.
	r.want("before the fence", r.feed(r.motion(30, 50), r.motion(150, 100), r.fence()), "locked true")

	// Raw motions add up; the scroll valuators in one are XI_Motion's.
	r.want("motion", r.feed(rawMotion(12, 1.5, -2), r.motion(152, 97), rawMotion(12, 2, .5, 120)),
		"pointer move 10,20 btn=0 held=0 mods=0 motion 3.5,-1.5")
	press := xiEv{evtype: xiButtonPress, source: 12, detail: 1, x: 152, y: 97}.bytes()
	release := xiEv{evtype: xiButtonRelease, source: 12, detail: 1, x: 152, y: 97, buttons: []int{1}}.bytes()
	r.want("buttons", r.feed(press, rawMotion(12, 1, 0), release, rawMotion(12, 0, 1)), lines(
		"pointer down 10,20 btn=1 held=1 mods=0",
		"pointer move 10,20 btn=0 held=1 mods=0 motion 1,0",
		"pointer up 10,20 btn=1 held=0 mods=0",
		"pointer move 10,20 btn=0 held=0 mods=0 motion 0,1"))
	r.want("wheels", r.feed(
		xiEv{evtype: xiMotion, source: 10, x: 152, y: 97, valuators: map[int]float64{3: 1120}}.bytes(),
		xiEv{evtype: xiButtonPress, source: 12, detail: 4, x: 152, y: 97}.bytes()),
		"scroll 0,1 at 10,20; scroll 0,-1 at 10,20")

	// Far from the middle it is warped back, once until the warp's event.
	r.x.take()
	r.want("far", r.feed(r.motion(230, 100), r.motion(240, 100)), "")
	r.want("recentering", r.x.take(), "warp win=7 150,100")
	r.feed(r.motion(150, 100), r.motion(150, 10))
	r.want("recentering again", r.x.take(), "warp win=7 150,100")

	r.w.UnlockPointer()
	r.w.UnlockPointer()
	r.want("release", r.x.take(), "warp win=7 20,40; unlock device=2; msg _TELA_FENCE to=7 win=7 [2 0 0 0 0]")
	r.want("what was on its way", r.feed(rawMotion(12, 5, 5), r.motion(160, 100), r.motion(20, 40), r.fence()), "")
	r.want("after", r.feed(r.motion(22, 40)), "pointer move 11,20 btn=0 held=0 mods=0")
}

// Without XInput2 the motion is the distance between positions, but the warps'.
func TestPointerLockCore(t *testing.T) {
	r := newLockRig(t, true)
	r.w.LockPointer()
	r.want("requests", r.x.take(), "lock win=7 device=0; warp win=7 150,100; msg _TELA_FENCE to=7 win=7 [1 0 0 0 0]")
	r.want("before the fence", r.feed(r.motion(30, 50), r.motion(150, 100), r.fence()), "locked true")
	r.want("motion", r.feed(r.motion(152, 100), r.motion(150, 104)), "pointer move 10,20 btn=0 held=0 mods=0 motion 0,2")
	// 80 to the right, 10 more on their way when the warp was asked for, and 4
	// after it.
	r.want("recentering", r.feed(r.motion(230, 104), r.motion(240, 104), r.motion(150, 100), r.motion(154, 100)),
		"pointer move 10,20 btn=0 held=0 mods=0 motion 47,0")
	r.want("one warp", r.x.take(), "warp win=7 150,100")
	r.w.UnlockPointer()
	r.want("release", r.x.take(), "warp win=7 20,40; unlock device=0; msg _TELA_FENCE to=7 win=7 [2 0 0 0 0]")
	r.want("after", r.feed(r.motion(154, 100), r.motion(20, 40), r.fence(), r.motion(22, 40)), "pointer move 11,20 btn=0 held=0 mods=0")
}

// The raw values of an absolute device are positions in its own range.
func TestPointerLockAbsoluteDevice(t *testing.T) {
	r := newLockRig(t, false)
	class := func(n uint16, value float64) []byte {
		c := valuatorClass(n, value)
		putFP3232(c[20:], 1000) // max
		c[40] = xiModeAbsolute
		return c
	}
	devs := parseXIDevices(queryDeviceReply(devSpec{20, "QEMU USB Tablet", [][]byte{class(0, 500), class(1, 400)}}))
	r.b.xi.devices[20] = devs[0]
	r.b.screen = &xproto.ScreenInfo{WidthInPixels: 2000, HeightInPixels: 1000}
	r.lock()
	r.want("the first is where it is", r.feed(rawMotion(20, 100, 100)), "")
	r.want("then the distance", r.feed(rawMotion(20, 110, 100)), "pointer move 10,20 btn=0 held=0 mods=0 motion 10,0")
	r.want("with an axis alone", r.feed(rawMotion(20, 104)), "pointer move 10,20 btn=0 held=0 mods=0 motion -6,0")
}

func TestPointerLockRefused(t *testing.T) {
	for name, set := range map[string]func(r *lockRig){
		"another client's grab": func(r *lockRig) { r.x.noPointer = true },
		"no focus":              func(r *lockRig) { r.w.focused = false },
		"not mapped":            func(r *lockRig) { r.w.mapped = false },
		"iconified":             func(r *lockRig) { r.w.osUnmapped = true },
	} {
		t.Run(name, func(t *testing.T) {
			r := newLockRig(t, false)
			set(r)
			r.w.LockPointer()
			r.want("events", r.feed(), "locked false")
			r.want("requests", r.x.take(), "")
			r.want("after", r.feed(r.motion(22, 40)), "pointer move 11,20 btn=0 held=0 mods=0")
		})
	}
}

// What ends the lock, and in which order the app hears of it.
func TestPointerLockEnds(t *testing.T) {
	const release = "warp win=7 20,40; unlock device=2; msg _TELA_FENCE to=7 win=7 [2 0 0 0 0]"
	for _, tc := range []struct {
		name string
		end  func(r *lockRig) string
		want string
	}{
		{"focus", func(r *lockRig) string {
			return r.feed(xproto.FocusOutEvent{Event: 7, Mode: xproto.NotifyModeWhileGrabbed})
		}, "locked false; focus false"},
		{"iconified", func(r *lockRig) string { return r.feed(xproto.UnmapNotifyEvent{Event: 7, Window: 7}) }, "locked false"},
		{"hidden", func(r *lockRig) string { r.w.SetVisible(false); return r.feed() }, "locked false"},
		{"another grab", func(r *lockRig) string { return r.feed(r.leave(100, 100, xproto.NotifyModeGrab)) },
			"locked false; pointer leave 50,50 btn=0 held=0 mods=0"},
		{"closed", func(r *lockRig) string { r.w.Close(); return r.feed() }, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newLockRig(t, false)
			r.lock()
			r.want("events", tc.end(r), tc.want)
			r.want("requests", r.x.take(), release)
		})
	}
	// A global shortcut's grab of the keyboard is not a loss of the focus.
	r := newLockRig(t, false)
	r.lock()
	r.want("a grab of the keyboard", r.feed(xproto.FocusOutEvent{Event: 7, Mode: xproto.NotifyModeGrab},
		xproto.FocusInEvent{Event: 7, Mode: xproto.NotifyModeUngrab}), "")
	if !r.b.lock.on {
		t.Error("a shortcut's grab of the keyboard ended the lock")
	}
}

// A leave from before the grab is told once the lock ends, and an unlock before
// the answer's delivery leaves nothing.
func TestPointerLockOldEvents(t *testing.T) {
	r := newLockRig(t, false)
	r.w.LockPointer()
	r.want("under the lock", r.feed(r.leave(-2, 40, 0), r.fence()), "locked true")
	r.w.UnlockPointer()
	r.want("after it", r.feed(r.fence()), "pointer leave -1,20 btn=0 held=0 mods=0")
	r.feed(r.enter(20, 40))

	r.x.take()
	r.w.LockPointer()
	r.w.UnlockPointer()
	r.want("at once", r.feed(r.motion(150, 100), r.motion(20, 40), r.fence(), r.motion(22, 40)),
		"locked true; pointer move 11,20 btn=0 held=0 mods=0")
}

// The pointer may be locked over a caption: a press there is the app's.
func TestPointerLockOverACaption(t *testing.T) {
	r := newLockRig(t, false)
	r.w.SetHitRegions([]platform.HitRegion{{Rect: platform.Rect{W: 150, H: 100}, Kind: platform.HitCaption}})
	r.lock()
	r.want("press", r.feed(xiEv{evtype: xiButtonPress, source: 12, detail: 1, x: 150, y: 100}.bytes()),
		"pointer down 10,20 btn=1 held=1 mods=0")
}

func TestPointerLockRequest(t *testing.T) {
	got := xiGrabDeviceRequest(xiOpcode, 7, 9, 2, 1<<xiMotion)
	want := []byte{xiOpcode, 51, 7, 0, 7, 0, 0, 0, 0, 0, 0, 0, 9, 0, 0, 0, 2, 0, 1, 1, 0, 0, 1, 0, 64, 0, 0, 0}
	if string(got) != string(want) {
		t.Errorf("XIGrabDevice = % x\nwant % x", got, want)
	}
}
