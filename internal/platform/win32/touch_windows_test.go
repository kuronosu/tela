//go:build windows

package win32

import (
	"fmt"
	"image"
	"image/color"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/kuronosu/tela/internal/platform"
)

var procSetMessageExtraInfo = user32.NewProc("SetMessageExtraInfo")

func TestPointerInfoSize(t *testing.T) {
	want := uintptr(96)
	if unsafe.Sizeof(uintptr(0)) == 4 {
		want = 88
	}
	if got := unsafe.Sizeof(pointerInfo{}); got != want {
		t.Errorf("POINTER_INFO has %d bytes, want %d", got, want)
	}
}

// fakeTouch stands for the touch screen: what Windows would answer of the
// fingers whose messages a test sends.
type fakeTouch struct {
	mu      sync.Mutex
	pointer map[uint32]pointerInfo
	frame   uint32
}

func newFakeTouch(t *testing.T) *fakeTouch {
	f := &fakeTouch{pointer: map[uint32]pointerInfo{}}
	old := readPointers
	readPointers = func(id uint32, _ bool, buf []pointerInfo) int {
		f.mu.Lock()
		defer f.mu.Unlock()
		in, ok := f.pointer[id]
		if !ok {
			return 0
		}
		buf[0] = in
		return 1
	}
	t.Cleanup(func() { readPointers = old })
	return f
}

// set puts the finger id at p on the screen, and returns the parameters of its
// message. hi is the high word of wParam: flags, or a hit-test code.
func (f *fakeTouch) set(kind, id uint32, p image.Point, flags uint32, hi uintptr) (wparam, lparam uintptr) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.frame++
	at := point{int32(p.X), int32(p.Y)}
	f.pointer[id] = pointerInfo{pointerType: kind, id: id, frame: f.frame, flags: flags, pixel: at, pixelRaw: at}
	return uintptr(id) | hi<<16, screenLParam(p)
}

func describePointer(e platform.PointerEvent) string {
	name := map[platform.PointerAction]string{platform.PointerMove: "move", platform.PointerDown: "down", platform.PointerUp: "up",
		platform.PointerEnter: "enter", platform.PointerLeave: "leave", platform.PointerCancel: "cancel"}[e.Action]
	if e.Kind == platform.PointerTouch {
		return fmt.Sprintf("%s %d %.0f,%.0f", name, e.ID, e.Pos.X, e.Pos.Y)
	}
	return "mouse " + name
}

// TestFingerMessages sends a window the messages of fingers, and the mouse
// messages that Windows makes of them.
func TestFingerMessages(t *testing.T) {
	touch := newFakeTouch(t)
	b := liveBackend(t)
	var w *Window
	var got []string // the UI thread's
	started := false
	steps := make(chan func())

	// script runs beside the UI thread, which does each step in a pass of
	// its own.
	script := func() {
		defer b.Quit()
		ui := func(step func()) {
			done := make(chan struct{})
			go func() { steps <- func() { defer close(done); step() } }()
			for {
				b.Wake()
				select {
				case <-done:
					return
				case <-time.After(20 * time.Millisecond):
				case <-t.Context().Done():
					return
				}
			}
		}
		// expect compares what the app got of the fingers, or of the mouse too.
		expect := func(what string, mouse bool, step func(), want ...string) {
			t.Helper()
			ui(func() { got = nil; step() })
			ui(func() {
				if !mouse {
					got = slices.DeleteFunc(got, func(s string) bool { return strings.HasPrefix(s, "mouse") })
				}
				if !slices.Equal(got, want) {
					t.Errorf("%s: %q, want %q", what, got, want)
				}
			})
		}
		finger := func(msg, id uint32, x, y float64, flags uint32, hi uintptr) {
			wp, lp := touch.set(ptTouch, id, screenAt(w, x, y), flags, hi)
			sendMessage(w.hwnd, msg, wp, lp)
		}
		client := func(msg, id uint32, x, y float64) {
			flags := uint32(pointerInContact)
			if msg == wmPointerUp {
				flags = 0
			}
			finger(msg, id, x, y, flags, uintptr(flags))
		}
		hit := func(x, y float64) uintptr {
			return sendMessage(w.hwnd, wmNCHitTest, 0, screenLParam(screenAt(w, x, y)))
		}

		expect("a finger", false, func() {
			client(wmPointerDown, 5, 100, 100)
			client(wmPointerUpdate, 5, 110, 120)
			client(wmPointerUp, 5, 110, 120)
		}, "down 5 100,100", "move 5 110,120", "up 5 110,120")
		expect("the close button", false, func() {
			finger(wmNCPointerDown, 6, 360, 16, pointerInContact, hit(360, 16))
			finger(wmNCPointerUp, 6, 361, 16, 0, hit(361, 16))
		}, "down 6 360,16", "up 6 361,16")
		expect("the caption", false, func() {
			finger(wmNCPointerDown, 7, 100, 16, pointerInContact, hit(100, 16))
			if f := w.touch.finger(7); f == nil || !f.system {
				t.Errorf("hit %d: the finger on the caption is %+v", hit(100, 16), f)
			}
			finger(wmNCPointerUp, 7, 100, 16, 0, hit(100, 16))
		})

		lp := func(x, y float64) uintptr { return screenLParam(screenAt(w, x, y).Sub(clientOrigin(w.hwnd))) }
		expect("the mouse messages of a finger", true, func() {
			procSetMessageExtraInfo.Call(touchSignature)
			defer procSetMessageExtraInfo.Call(0)
			for _, msg := range []uint32{wmMouseMove, wmLButtonDown, wmMouseMove, wmLButtonUp} {
				sendMessage(w.hwnd, msg, 0, lp(50, 100))
			}
			sendMessage(w.hwnd, wmNCMouseMove, htCaption, screenLParam(screenAt(w, 50, 16)))
			sendMessage(w.hwnd, wmNCLButtonDown, htClose, screenLParam(screenAt(w, 360, 16)))
			if w.ptr.inside || w.ptr.held != 0 {
				t.Error("they moved the mouse")
			}
		})
		expect("the cursor where the finger left it, then the mouse", true, func() {
			p := screenAt(w, 50, 100)
			b.fingerCursor = fingerCursor{true, point{int32(p.X), int32(p.Y)}}
			sendMessage(w.hwnd, wmMouseMove, 0, lp(50, 100))
			if w.ptr.inside {
				t.Error("the mouse entered with the finger's cursor")
			}
			// A press keeps the mouse there: the real one is elsewhere.
			sendMessage(w.hwnd, wmLButtonDown, mkLButton, lp(60, 100))
			sendMessage(w.hwnd, wmLButtonUp, 0, lp(60, 100))
		}, "mouse enter", "mouse down", "mouse up")
		ui(func() {
			// A pen is the mouse that DefWindowProc makes of it.
			wp, lp := touch.set(ptTouch+1, 9, screenAt(w, 100, 100), pointerInContact, pointerInContact)
			if w.onPointer(wmPointerDown, wp, lp) {
				t.Error("a pen was taken for a finger")
			}
		})

		for i, tc := range []struct {
			what string
			take func(id uint32)
		}{
			{"capture", func(id uint32) { sendMessage(w.hwnd, wmPointerCaptureChanged, uintptr(id), 0) }},
			{"a menu", func(uint32) { b.freePointers() }},
			{"a modal child", func(uint32) {
				c, err := b.NewWindow(platform.WindowOptions{Size: platform.Size{W: 100, H: 80}, Parent: w, Modal: true, Hidden: true})
				if err != nil {
					t.Error(err)
					return
				}
				c.(*Window).setBlocking(true)
				c.Close()
			}},
			{"hiding", func(uint32) { w.SetVisible(false) }},
		} {
			id := uint32(10 + i)
			expect(tc.what, false, func() { client(wmPointerDown, id, 100, 100) }, fmt.Sprintf("down %d 100,100", id))
			expect(tc.what, false, func() {
				tc.take(id)
				client(wmPointerUpdate, id, 120, 100)
				client(wmPointerUp, id, 120, 100)
			}, fmt.Sprintf("cancel %d 100,100", id))
		}
	}

	runLive(t, b, func() {
		// Where the real mouse is not.
		var p point
		procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
		pos := image.Pt(20, 100)
		if int(p.x) < metric(0)/2 { // SM_CXSCREEN
			pos.X += metric(0) / 2
		}
		pw, err := b.NewWindow(platform.WindowOptions{Title: "fingers", Size: platform.Size{W: 400, H: 300}, Frameless: true, HasPosition: true, Position: pos})
		if err != nil {
			t.Fatal(err)
		}
		w = pw.(*Window)
		w.SetHitRegions([]platform.HitRegion{
			{Kind: platform.HitCaption, Rect: platform.Rect{W: 400, H: 32}},
			{Kind: platform.HitClose, Rect: platform.Rect{X: 340, W: 40, H: 32}},
		})
	}, func(ew platform.Window, e platform.Event) {
		switch e := e.(type) {
		case platform.PointerEvent:
			got = append(got, describePointer(e))
		case platform.FrameEvent:
			presentSolid(t, ew, color.RGBA{0x30, 0x60, 0x90, 0xff})
			if !started {
				started = true
				go script()
			}
		case platform.WakeEvent:
			select {
			case step := <-steps:
				step()
			default:
			}
		}
	})
}
