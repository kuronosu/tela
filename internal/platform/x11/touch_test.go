//go:build linux

package x11

import (
	"bytes"
	"errors"
	"image"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/x11/internal/xgb"
	"github.com/kuronosu/tela/internal/platform/x11/internal/xgb/xproto"
)

const (
	aMouse       = 10
	aTouchpad    = 16
	aTouchscreen = 20
)

func withTouch(b *Backend) {
	b.xi = xiState{extension: extension{present: true, opcode: xiOpcode}, ok: true, devices: map[uint16]*xiDevice{
		aMouse:       {id: aMouse, axes: []*scrollAxis{{number: 3, increment: 120, valid: true}}},
		aTouchpad:    {id: aTouchpad},
		aTouchscreen: {id: aTouchscreen, touchscreen: true},
	}}
}

// touchEv is a touch event of win as a server sends it, with the window at
// (100, 100) on the screen. The first finger has the pointer.
func touchEv(win xproto.Window, evtype uint16, touch uint32, x, y float64) xgb.Event {
	v := xiEv{evtype: evtype, source: aTouchscreen, detail: touch, x: x, y: y, win: win}
	if touch == 1 {
		v.flags = xiTouchEmulatingPointer
	}
	return atRoot(v)
}

func atRoot(v xiEv) xgb.Event {
	e := v.bytes()
	putFP1616(e[32:], v.x+100)
	putFP1616(e[36:], v.y+100)
	return e
}

func enterFrom(source uint16, x, y float64, mode byte) xgb.Event {
	e := xiCrossing(xiEnter, x, y, mode, xproto.NotifyDetailNonlinear, nil, 0)
	e[16] = byte(source)
	return e
}

func TestTouch(t *testing.T) {
	g := newRig(t)
	withTouch(g.b)
	w := fakeWindow(g.b, 7, image.Pt(400, 300), platform.WindowOptions{Size: platform.Size{W: 400, H: 300}})
	g.feed()
	g.present(w)
	g.feed()
	touch := func(evtype uint16, id uint32, x, y float64) xgb.Event { return touchEv(7, evtype, id, x, y) }
	emulated := func(evtype uint16, detail uint32, x, y float64) xgb.Event {
		return atRoot(xiEv{evtype: evtype, source: aTouchscreen, detail: detail, flags: xiPointerEmulated, x: x, y: y})
	}

	// The server moves the cursor in with the first finger, and makes a
	// pointer of it: the app hears of the finger alone.
	g.expect("one finger", "pointer down 10,20 btn=1 held=1 mods=0 touch 1; pointer move 14,20 btn=0 held=1 mods=0 touch 1; pointer up 14,20 btn=1 held=0 mods=0 touch 1", "",
		enterFrom(aTouchscreen, 10, 20, xproto.NotifyModeNormal),
		emulated(xiMotion, 0, 10, 20), emulated(xiButtonPress, 1, 10, 20), touch(xiTouchBegin, 1, 10, 20),
		emulated(xiMotion, 0, 12, 20), touch(xiTouchUpdate, 1, 12, 20), touch(xiTouchUpdate, 1, 14, 20),
		emulated(xiButtonRelease, 1, 14, 20), touch(xiTouchEnd, 1, 14, 20))
	// The mouse, when it moves, is over the window; the first button that the
	// server says is held is the finger's.
	g.expect("the mouse beside a finger",
		"pointer down 10,20 btn=1 held=1 mods=0 touch 1; pointer enter 50,50 btn=0 held=0 mods=0; pointer move 51,50 btn=0 held=0 mods=0", "",
		touch(xiTouchBegin, 1, 10, 20),
		xiEv{evtype: xiMotion, source: aMouse, x: 50, y: 50, buttons: []int{1}}.bytes(),
		xiEv{evtype: xiMotion, source: aMouse, x: 51, y: 50, buttons: []int{1}}.bytes())
	g.b.cancelTouch(w)
	g.expect("the end of a finger that was cancelled", "pointer cancel 10,20 btn=0 held=0 mods=0 touch 1", "", touch(xiTouchUpdate, 1, 11, 20), touch(xiTouchEnd, 1, 11, 20))
	g.expect("the mouse's own press", "pointer down 51,50 btn=1 held=1 mods=0; pointer up 51,50 btn=1 held=0 mods=0", "",
		xiEv{evtype: xiButtonPress, source: aMouse, detail: 1, x: 51, y: 50}.bytes(),
		xiEv{evtype: xiButtonRelease, source: aMouse, detail: 1, x: 51, y: 50, buttons: []int{1}}.bytes())
	g.expect("the wheel's own emulated events", "scroll 0,0.5 at 51,50", "",
		xiEv{evtype: xiMotion, source: aMouse, x: 51, y: 50, valuators: map[int]float64{3: 0}}.bytes(), // where it is
		xiEv{evtype: xiMotion, source: aMouse, flags: xiPointerEmulated, x: 51, y: 50, valuators: map[int]float64{3: 60}}.bytes(),
		xiEv{evtype: xiButtonPress, source: aMouse, detail: 5, flags: xiPointerEmulated, x: 51, y: 50}.bytes())
	g.expect("a touchpad's touches", "", "", atRoot(xiEv{evtype: xiTouchBegin, source: aTouchpad, detail: 9, x: 5, y: 5}))

	// The finger drives the server's pointer again, which has no touch class.
	g.expect("a tap after the mouse", "pointer down 10,20 btn=1 held=1 mods=0 touch 1; pointer up 10,20 btn=1 held=0 mods=0 touch 1", "",
		deviceChanged(aTouchscreen, buttonClass(), valuatorClass(0, 0), valuatorClass(1, 0)),
		touch(xiTouchBegin, 1, 10, 20), touch(xiTouchEnd, 1, 10, 20))

	// One that is plugged in, or enabled again: its enter comes before its touch.
	g.b.xi.query = func(id uint16) ([]*xiDevice, error) { return []*xiDevice{{id: id, touchscreen: true}}, nil }
	g.expect("the first tap of a new touch screen", "pointer down 10,20 btn=1 held=1 mods=0 touch 1; pointer up 10,20 btn=1 held=0 mods=0 touch 1", "",
		hierarchyChanged(aTouchscreen), enterFrom(aTouchscreen, 10, 20, xproto.NotifyModeNormal),
		touch(xiTouchBegin, 1, 10, 20), touch(xiTouchEnd, 1, 10, 20))

	// Two fingers that move together, one move for each.
	g.expect("two fingers", "pointer down 10,20 btn=1 held=1 mods=0 touch 1; pointer down 60,20 btn=1 held=1 mods=0 touch 2; "+
		"pointer move 12,20 btn=0 held=1 mods=0 touch 1; pointer move 58,20 btn=0 held=1 mods=0 touch 2", "",
		touch(xiTouchBegin, 1, 10, 20), touch(xiTouchBegin, 2, 60, 20),
		touch(xiTouchUpdate, 1, 11, 20), touch(xiTouchUpdate, 2, 59, 20), touch(xiTouchUpdate, 1, 12, 20), touch(xiTouchUpdate, 2, 58, 20))
	w.SetVisible(false)
	if got, _ := g.feed(); got != "pointer cancel 12,20 btn=0 held=0 mods=0 touch 1; pointer cancel 58,20 btn=0 held=0 mods=0 touch 2" {
		t.Errorf("hiding the window gave %s", got)
	}

	// While the pointer is locked the lock's grab has the fingers.
	g.b.lock = pointerLock{w: w, on: true}
	g.expect("locked", "pointer down 10,20 btn=1 held=1 mods=0 touch 1", "allow touch=1 win=7 dev=2 mode=6", touch(xiTouchBegin, 1, 10, 20))
	if got, want := xiAllowTouchRequest(xiOpcode, 7, 2, 0x01020304, xiRejectTouch),
		[]byte{xiOpcode, 53, 5, 0, 0, 0, 0, 0, 2, 0, 7, 0, 4, 3, 2, 1, 7, 0, 0, 0}; !bytes.Equal(got, want) {
		t.Errorf("XIAllowEvents = % x\nwant % x", got, want)
	}
}

// A device is a touch screen by its class in XIQueryDevice.
func TestTouchDevices(t *testing.T) {
	class := func(mode byte) []byte { return []byte{xiTouchClass, 0, 2, 0, aTouchscreen, 0, mode, 10} }
	devs := parseXIDevices(queryDeviceReply(
		devSpec{aTouchscreen, "ELAN Touchscreen", [][]byte{buttonClass(), valuatorClass(0, 0), class(xiDirectTouch)}},
		devSpec{aTouchpad, "SynPS/2 Synaptics TouchPad", [][]byte{class(2)}}))
	if len(devs) != 2 || !devs[0].touchscreen || devs[1].touchscreen {
		t.Fatalf("devices %+v", devs)
	}
}

// A finger on the title bar and on the borders of a window that draws them.
func TestTouchCaption(t *testing.T) {
	g := newRig(t)
	withTouch(g.b)
	w := fakeWindow(g.b, 9, image.Pt(400, 300), platform.WindowOptions{Size: platform.Size{W: 400, H: 300}, Frameless: true})
	g.feed()
	g.present(w)
	g.feed()
	w.SetHitRegions([]platform.HitRegion{
		{Kind: platform.HitCaption, Rect: platform.Rect{W: 400, H: 32}},
		{Kind: platform.HitClose, Rect: platform.Rect{X: 360, W: 40, H: 32}},
	})
	touch := func(evtype uint16, id uint32, x, y float64) xgb.Event { return touchEv(9, evtype, id, x, y) }

	g.expect("on the caption", "", "", touch(xiTouchBegin, 1, 50, 16), touch(xiTouchUpdate, 1, 54, 19))
	// The window follows the finger, once for each batch of events, without the
	// window manager. No ConfigureNotify comes: it stays at (100, 100).
	g.expect("past the threshold", "", "configure win=9 x=112 y=104", touch(xiTouchUpdate, 1, 60, 20), touch(xiTouchUpdate, 1, 62, 20))
	g.expect("the end", "", "configure win=9 x=120 y=104", touch(xiTouchUpdate, 1, 64, 20), touch(xiTouchEnd, 1, 70, 20))
	g.expect("a finger without the pointer", "", "configure win=9 x=130 y=100", touch(xiTouchBegin, 2, 50, 16), touch(xiTouchUpdate, 2, 80, 16))
	g.expect("its end where it was", "", "", touch(xiTouchEnd, 2, 80, 16))
	g.expect("a tap", "caption click 52,17", "", touch(xiTouchBegin, 1, 52, 17), touch(xiTouchEnd, 1, 52, 17))
	g.expect("a double tap", "", "msg _NET_WM_STATE win=9 [1 _NET_WM_STATE_MAXIMIZED_VERT _NET_WM_STATE_MAXIMIZED_HORZ 1]",
		touch(xiTouchBegin, 1, 80, 20), touch(xiTouchEnd, 1, 80, 20))
	g.expect("two fingers", "caption click 52,17", "",
		touch(xiTouchBegin, 1, 52, 17), touch(xiTouchBegin, 2, 80, 17), touch(xiTouchEnd, 1, 52, 17), touch(xiTouchEnd, 2, 80, 17))
	g.expect("the close button", "pointer down 370,16 btn=1 held=1 mods=0 touch 1; pointer up 370,16 btn=1 held=0 mods=0 touch 1", "",
		touch(xiTouchBegin, 1, 370, 16), touch(xiTouchEnd, 1, 370, 16))
	// The opposite edges stay, and the size keeps its limits.
	for _, tc := range []struct {
		name     string
		from, to image.Point
		want     string
	}{
		{"the left", image.Pt(2, 150), image.Pt(12, 160), "x=110 y=100 w=390 h=300"},
		{"the right", image.Pt(398, 150), image.Pt(388, 160), "x=100 y=100 w=390 h=300"},
		{"the bottom right", image.Pt(398, 298), image.Pt(408, 308), "x=100 y=100 w=410 h=310"},
		{"the top left past the floor", image.Pt(2, 2), image.Pt(900, 900), "x=468 y=368 w=32 h=32"},
	} {
		g.expect(tc.name, "", "configure win=9 "+tc.want, touch(xiTouchBegin, 1, float64(tc.from.X), float64(tc.from.Y)), touch(xiTouchUpdate, 1, float64(tc.to.X), float64(tc.to.Y)))
		g.b.dropFinger(g.b.touch.fingers[0])
	}
	w.SetMinSize(platform.Size{W: 60})
	g.sent("SetMinSize after a resize", "prop WM_NORMAL_HINTS win=9 = min=60x1 gravity=10")

	// A maximized window is restored, and its title bar stays under the finger.
	a := &g.b.atoms
	g.f.set(9, a.netWMState, uint32(a.netWMStateMaxVert), uint32(a.netWMStateMaxHorz))
	g.feed(xproto.PropertyNotifyEvent{Window: 9, Atom: a.netWMState}, xproto.ConfigureNotifyEvent{Event: 9, Window: 9, Width: 800, Height: 600})
	w.SetHitRegions([]platform.HitRegion{{Kind: platform.HitCaption, Rect: platform.Rect{W: 800, H: 32}}})
	const restore = "msg _NET_WM_STATE win=9 [0 _NET_WM_STATE_MAXIMIZED_VERT _NET_WM_STATE_MAXIMIZED_HORZ 1]"
	g.expect("maximized", "", restore, touch(xiTouchBegin, 1, 600, 16), touch(xiTouchUpdate, 1, 600, 40), touch(xiTouchUpdate, 1, 600, 50))
	g.f.set(9, a.netWMState)
	g.feed(xproto.PropertyNotifyEvent{Window: 9, Atom: a.netWMState}, xproto.ConfigureNotifyEvent{Event: 9, Window: 9, Width: 400, Height: 300})
	g.expect("restored", "", "configure win=9 x=400 y=144", touch(xiTouchUpdate, 1, 600, 60))
}

// A drag that starts from a finger: the grab gets the pointer that the server
// makes of it, as core events.
func TestTouchDragSource(t *testing.T) {
	g := sourceRig(t)
	g.releaseButton()
	g.x.mask = xproto.KeyButMaskButton1
	withTouch(g.b)
	opts := platform.DragOptions{Data: dragData, Allowed: platform.DropCopy}
	g.feed(touchEv(7, xiTouchBegin, 2, 30, 20))
	if err := g.w.StartDrag(opts); !errors.Is(err, platform.ErrNoGrab) {
		t.Errorf("StartDrag from the finger without the pointer = %v", err)
	}
	g.feed(touchEv(7, xiTouchEnd, 2, 30, 20))
	srv := g.b.srv.(*fakeServer)
	srv.take()
	g.feed(touchEv(7, xiTouchBegin, 1, 30, 20))
	if err := g.w.StartDrag(opts); err != nil {
		t.Fatal(err)
	}
	if got, want := srv.take(), "allow touch=1 win=7 dev=2 mode=7"; got != want {
		t.Errorf("StartDrag sent %s, want %s", got, want)
	}
	if got, want := g.pass(), "pointer cancel; pointer leave; drag enter 30,20 [text/plain;charset=utf-8 image/png] allowed=copy mods=0 app"; got != want {
		t.Errorf("StartDrag gave %s\nwant %s", got, want)
	}
	g.feed(touchEv(7, xiTouchEnd, 1, 30, 20)) // of the rejected touch
	g.w.SetDropEffect(platform.DropCopy, platform.MIMEText)
	g.motion(140, 80)
	if got := g.releaseButton() + "; " + g.pass(); !strings.HasSuffix(got, "; done copy") {
		t.Errorf("the drop gave %s", got)
	}
}

// A drag takes the queued events of its own pointer alone: the end of another
// finger in the same batch is the app's.
func TestTouchBesideADrag(t *testing.T) {
	opts := platform.DragOptions{Data: dragData, Allowed: platform.DropCopy}
	const drag = "; pointer cancel; pointer leave; drag enter 30,20 [text/plain;charset=utf-8 image/png] allowed=copy mods=0 app"
	for _, tc := range []struct {
		name  string
		mouse bool // the drag is its, else the first finger's
		queue []xgb.Event
		want  string
	}{
		{"of a finger", false, []xgb.Event{touchEv(7, xiTouchEnd, 2, 80, 20), touchEv(7, xiTouchUpdate, 1, 40, 20)}, "pointer up" + drag},
		{"of a finger that moved before", false, []xgb.Event{touchEv(7, xiTouchUpdate, 1, 40, 20), touchEv(7, xiTouchEnd, 2, 80, 20)}, "pointer up" + drag},
		{"of the mouse", true, []xgb.Event{touchEv(7, xiTouchEnd, 2, 80, 20)}, "pointer up" + drag},
	} {
		g := sourceRig(t)
		withTouch(g.b)
		if !tc.mouse {
			g.releaseButton()
			g.x.mask = xproto.KeyButMaskButton1
			g.feed(touchEv(7, xiTouchBegin, 1, 30, 20))
		}
		g.feed(touchEv(7, xiTouchBegin, 2, 80, 20))
		for _, e := range tc.queue {
			g.b.translate(xevent{ev: e})
		}
		if err := g.w.StartDrag(opts); err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
		if got := g.pass(); got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.name, got, tc.want)
		}
	}
}
