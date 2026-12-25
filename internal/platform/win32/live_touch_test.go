//go:build windows

package win32

import (
	"flag"
	"fmt"
	"image"
	"image/color"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/kuronosu/tela/internal/platform"
)

var (
	procInitializeTouchInjection = user32.NewProc("InitializeTouchInjection")
	procInjectTouchInput         = user32.NewProc("InjectTouchInput")
)

// pointerTouchInfo is POINTER_TOUCH_INFO.
type pointerTouchInfo struct {
	pointerInfo
	touchFlags, touchMask uint32
	contact, contactRaw   rect
	orientation, pressure uint32
}

const (
	touchDown   = 0x00010000 | 0x2 | pointerInContact // DOWN | INRANGE | INCONTACT
	touchUpdate = 0x00020000 | 0x2 | pointerInContact
	touchUp     = 0x00040000
)

func injectTouch(flags uint32, at ...image.Point) error {
	in := make([]pointerTouchInfo, len(at))
	for i, p := range at {
		in[i].pointerType, in[i].id, in[i].flags = ptTouch, uint32(i), flags
		in[i].pixel = point{int32(p.X), int32(p.Y)}
	}
	if r, _, e := procInjectTouchInput.Call(uintptr(len(in)), uintptr(unsafe.Pointer(&in[0]))); r == 0 {
		return fmt.Errorf("InjectTouchInput(%#x, %v): %w", flags, at, e)
	}
	return nil
}

// TestLiveTouch touches a window of its own with injected fingers: taps, slides,
// two fingers, a long press, the caption, an edge, a window button and a drag.
// It takes the input of the desktop for about 15 seconds, so it runs only when
// -run names it:
//
//	set TELA_LIVE=1
//	win32.test.exe -test.run TestLiveTouch -test.v
func TestLiveTouch(t *testing.T) {
	if os.Getenv("TELA_LIVE") != "1" || !strings.Contains(flag.Lookup("test.run").Value.String(), "TestLiveTouch") {
		t.Skip("set TELA_LIVE=1 and name it with -run: it touches this desktop")
	}
	if inWine() {
		t.Skip("Wine has no touch injection")
	}
	const feedbackDefault = 1
	if r, _, e := procInitializeTouchInjection.Call(2, feedbackDefault); r == 0 {
		t.Fatalf("InitializeTouchInjection: %v", e)
	}
	var old point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&old)))
	t.Cleanup(func() { procSetCursorPos.Call(uintptr(int(old.x)), uintptr(int(old.y))) })

	b := liveBackend(t)
	var w *Window
	var mu sync.Mutex
	var log []string
	add := func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		// A run of the same moves is one.
		if s := fmt.Sprintf(format, args...); len(log) == 0 || log[len(log)-1] != s {
			log = append(log, s)
		}
	}
	take := func() string {
		time.Sleep(600 * time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		s := strings.Join(log, "; ")
		log = nil
		return s
	}
	var drag atomic.Bool
	at := func(x, y float64) image.Point { return screenAt(w, x, y) }

	script := func() {
		defer b.Quit()
		failed := false
		touch := func(flags uint32, p ...image.Point) {
			if failed {
				return
			}
			if err := injectTouch(flags, p...); err != nil {
				t.Error(err)
				failed = true
			}
			time.Sleep(15 * time.Millisecond)
		}
		// slide moves fingers from their places by d, after resting.
		slide := func(rest time.Duration, d image.Point, from ...image.Point) {
			touch(touchDown, from...)
			for range int(rest / (15 * time.Millisecond)) {
				touch(touchUpdate, from...)
			}
			to := make([]image.Point, len(from))
			for i := 1; i <= 20; i++ {
				for j, p := range from {
					to[j] = p.Add(d.Mul(i).Div(20))
				}
				touch(touchUpdate, to...)
			}
			touch(touchUp, to...)
		}
		tap := func(p image.Point) {
			touch(touchDown, p)
			for range 3 {
				touch(touchUpdate, p)
			}
			touch(touchUp, p)
		}
		check := func(what, want string) {
			got := strings.TrimPrefix(take(), "mouse move; ")
			t.Logf("%s: %s", what, got)
			if got != want {
				t.Errorf("%s: want %s", what, want)
			}
		}
		contains := func(what, want string) {
			got := take()
			t.Logf("%s: %s", what, got)
			if !strings.Contains(got, want) || strings.Contains(got, "down") {
				t.Errorf("%s: want %s, and no press", what, want)
			}
		}
		// The mouse rests on the window: Windows says so again, unmarked, as a
		// finger comes down, or just before, when it changes nothing.
		m := at(300, 300)
		procSetCursorPos.Call(uintptr(m.X), uintptr(m.Y))
		take()
		tap(at(200, 200))
		check("tap", "touch down; touch up")
		slide(0, image.Pt(0, -80), at(200, 250))
		check("slide", "touch down; touch move; touch up")
		slide(1200*time.Millisecond, image.Point{}, at(200, 200))
		check("long press", "touch down; touch up")
		slide(0, image.Pt(60, 0), at(200, 200), at(300, 200))
		check("two fingers", "touch down; touch move; touch up")
		tap(at(580, 20))
		check("window button", "touch down; touch up")
		tap(at(200, 20))
		check("tap on the caption", "caption click")
		slide(0, image.Pt(80, 60), at(200, 20))
		contains("drag of the caption", "position")
		slide(0, image.Pt(40, 40), at(638, 478))
		contains("resize from the corner", "size")
		p := at(200, 20)
		tap(p)
		time.Sleep(60 * time.Millisecond)
		tap(p)
		contains("double tap on the caption", "maximized")
		p = at(200, 20)
		time.Sleep(600 * time.Millisecond)
		tap(p)
		time.Sleep(60 * time.Millisecond)
		tap(p)
		contains("double tap again", "restored")
		drag.Store(true)
		slide(100*time.Millisecond, image.Pt(150, 60), at(200, 200))
		check("drag", "touch down; touch cancel; drag enter; drop x; done")
		if r, _, _ := procGetAsyncKeyState.Call(1 /* VK_LBUTTON */); int16(r) < 0 {
			t.Error("the mouse button is still down after the drag")
		}
		drag.Store(false)
		tap(at(200, 200))
		check("tap after the drag", "touch down; touch up")
	}

	deadline := time.AfterFunc(50*time.Second, func() {
		t.Error("the script did not finish")
		b.Quit()
	})
	defer deadline.Stop()
	pw, err := b.NewWindow(platform.WindowOptions{Title: "tela touch", Size: platform.Size{W: 640, H: 480}, Frameless: true, AlwaysOnTop: true,
		HasPosition: true, Position: image.Pt(20, 40)}) // it ends 780 px from the left: a small remote session has room
	if err != nil {
		t.Fatal(err)
	}
	w = pw.(*Window)
	w.SetHitRegions([]platform.HitRegion{
		{Kind: platform.HitCaption, Rect: platform.Rect{W: 560, H: 40}},
		{Kind: platform.HitClose, Rect: platform.Rect{X: 560, W: 40, H: 40}},
	})
	started := false
	var state platform.WindowState
	err = b.Run(platform.HandlerFunc(func(_ platform.Window, e platform.Event) {
		switch e := e.(type) {
		case platform.FrameEvent:
			presentSolid(t, w, color.RGBA{0x30, 0x60, 0x90, 0xff})
			if !started {
				started = true
				time.AfterFunc(time.Second, script)
			}
		case platform.PointerEvent:
			kind := "touch"
			if e.Kind == platform.PointerMouse {
				kind = "mouse"
			}
			add("%s %s", kind, strings.Fields(strings.TrimPrefix(describePointer(e), "mouse "))[0])
			if e.Kind == platform.PointerTouch && e.Action == platform.PointerDown && drag.Load() {
				if err := w.StartDrag(platform.DragOptions{Data: platform.TextData("x"), Allowed: platform.DropCopy}); err != nil {
					t.Errorf("StartDrag: %v", err)
				}
			}
		case platform.CaptionClickEvent:
			add("caption click")
		case platform.ConfigureEvent:
			add("size")
		case platform.WindowStateEvent:
			switch s := e.State; {
			case s.Maximized && !state.Maximized:
				add("maximized")
			case !s.Maximized && state.Maximized:
				add("restored")
			case s.Position != state.Position:
				add("position")
			}
			state = e.State
		case platform.DragEvent:
			switch e.Action {
			case platform.DragEnter:
				add("drag enter")
				w.SetDropEffect(platform.DropCopy, platform.MIMEText)
			case platform.DragDrop:
				text, _ := e.Data.Get(platform.MIMEText)
				add("drop %s", text)
			}
		case platform.DragDoneEvent:
			add("done")
		}
	}))
	if err != nil {
		t.Error(err)
	}
}
