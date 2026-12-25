//go:build windows

package win32

import (
	"fmt"
	"image/color"
	"os"
	"slices"
	"testing"
	"time"
	"unsafe"

	"github.com/kuronosu/tela/internal/platform"
)

// Live tests of the pointer lock. TestLivePointerLock injects nothing: it
// takes the pointer for moments and checks that every way out gives it back.
// TestLivePointerLockMotion moves the mouse with SendInput, under Wine only.

var procGetRegisteredRawInputDevices = user32.NewProc("GetRegisteredRawInputDevices")

func requireLiveLock(t *testing.T) {
	t.Helper()
	if os.Getenv("TELA_LIVE") != "1" {
		t.Skip("set TELA_LIVE=1 to lock the pointer of this desktop")
	}
}

func cursorClip() rect {
	var r rect
	procGetClipCursor.Call(uintptr(unsafe.Pointer(&r)))
	return r
}

// rawMouseTarget returns the window that gets the process' raw mouse input,
// or 0.
func rawMouseTarget() uintptr {
	var d [8]rawInputDevice
	n := uint32(len(d))
	r, _, _ := procGetRegisteredRawInputDevices.Call(uintptr(unsafe.Pointer(&d[0])), uintptr(unsafe.Pointer(&n)), unsafe.Sizeof(d[0]))
	for i := range int(int32(r)) {
		if d[i].usagePage == hidPageGeneric && d[i].usage == hidUsageMouse {
			return d[i].target
		}
	}
	return 0
}

// checkHeld and checkFree compare the state of the system with that of a lock
// and of none.
func checkHeld(t *testing.T, w *Window) {
	t.Helper()
	c := cursorClip()
	remote := metric(smRemoteSession) != 0
	if single := c.width() == 1 && c.height() == 1; single == remote || !clipIsOurs(c.image(), w.lock.clip) {
		t.Errorf("clip = %v (remote session: %v), want %v", c, remote, w.lock.clip)
	}
	var p point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	if windowFromPoint(p) != w.hwnd {
		t.Errorf("the pointer is held at %v, which is not over the window", p)
	}
	if got := rawMouseTarget(); got != w.hwnd {
		t.Errorf("raw mouse input goes to %#x, want the window %#x", got, w.hwnd)
	}
	if h, _, _ := procGetCursor.Call(); h != w.b.lockCursor(remote) {
		t.Errorf("cursor = %#x, want the lock's %#x", h, w.b.lockCursor(remote))
	}
}

func checkFree(t *testing.T, free rect, from point) {
	t.Helper()
	if c := cursorClip(); c != free {
		t.Errorf("clip = %v, want %v as before the lock", c, free)
	}
	if got := rawMouseTarget(); got != 0 {
		t.Errorf("raw mouse input still goes to %#x", got)
	}
	var p point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	if p != from {
		t.Errorf("pointer at %v, want %v as before the lock", p, from)
	}
}

func TestLivePointerLock(t *testing.T) {
	requireLiveLock(t)
	type live struct {
		b *Backend
		w *Window
	}
	child := func(modal bool) func(*testing.T, live) {
		return func(t *testing.T, l live) {
			_, err := l.b.NewWindow(platform.WindowOptions{Title: "other", Size: platform.Size{W: 200, H: 100}, Parent: l.w, Modal: modal})
			if err != nil {
				t.Error(err)
			}
		}
	}
	for _, tc := range []struct {
		name string
		opts platform.WindowOptions
		out  func(*testing.T, live)
		done func()
		want []string // the events from the lock on
	}{
		{name: "unlock", out: func(_ *testing.T, l live) { l.w.UnlockPointer() }, want: []string{"locked"}},
		{name: "frameless", opts: platform.WindowOptions{Frameless: true}, out: func(_ *testing.T, l live) { l.w.UnlockPointer() }, want: []string{"locked"}},
		{name: "transparent", opts: platform.WindowOptions{Frameless: true, Transparent: true}, out: func(_ *testing.T, l live) { l.w.UnlockPointer() }, want: []string{"locked"}},
		{name: "focus", out: child(false), want: []string{"locked", "unlocked", "blur"}},
		{name: "modal", out: child(true), want: []string{"locked", "unlocked", "blur"}},
		{name: "hide", out: func(_ *testing.T, l live) { l.w.SetVisible(false) }, want: []string{"locked", "unlocked", "blur"}},
		{name: "minimize", out: func(_ *testing.T, l live) { l.w.Minimize() }, want: []string{"locked", "unlocked", "blur"}},
		{name: "size loop", out: func(_ *testing.T, l live) { sendMessage(l.w.hwnd, wmEnterSizeMove, 0, 0) }, want: []string{"locked", "unlocked"}},
		{name: "popup menu", out: func(t *testing.T, l live) {
			err := l.w.PopupMenu(platform.Point{X: 10, Y: 10}, []platform.MenuItem{{ID: 1, Label: "One"}}, func(platform.MenuItemID, error) {})
			if err != nil {
				t.Error(err)
			}
		}, done: func() { procEndMenu.Call() }, want: []string{"locked", "unlocked"}},
		{name: "close", out: func(_ *testing.T, l live) { l.w.Close() }, want: []string{"locked"}},
		{name: "quit", out: func(_ *testing.T, l live) { l.b.Quit() }, want: []string{"locked"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := liveBackend(t)
			free := cursorClip()
			var from point
			procGetCursorPos.Call(uintptr(unsafe.Pointer(&from)))
			var w *Window
			var got []string
			refused, locked, checked := false, false, false
			finish := func() {
				checked = true
				checkFree(t, free, from)
				if tc.done != nil {
					tc.done()
				}
				b.Quit()
			}
			runLive(t, b, func() {
				opts := tc.opts
				opts.Title, opts.Size = "pointer lock", platform.Size{W: 400, H: 300}
				pw, err := b.NewWindow(opts)
				if err != nil {
					t.Fatal(err)
				}
				w = pw.(*Window)
				w.LockPointer() // without the focus: refused
				if w.ptr.locked {
					t.Error("a window without the focus got the lock")
				}
				time.AfterFunc(5*time.Second, b.Wake)
			}, func(ew platform.Window, e platform.Event) {
				if _, ok := e.(platform.WakeEvent); ok {
					if !locked {
						t.Errorf("no lock within 5 s: %v, %v", got, foregroundError(w.hwnd))
						b.Quit()
						return
					}
					finish()
					return
				}
				if _, ok := e.(platform.FrameEvent); ok {
					presentSolid(t, ew, color.RGBA{0x30, 0x60, 0x90, 0xff}) // the first one shows the window
				}
				if ew != platform.Window(w) {
					return
				}
				switch e := e.(type) {
				case platform.FocusEvent:
					if !e.Focused {
						got = append(got, "blur")
						return
					}
					if locked || !refused {
						return
					}
					w.LockPointer()
					w.LockPointer() // nothing more
					if len(got) != 0 {
						t.Error("the answer came inside LockPointer")
					}
				case platform.PointerLockEvent:
					if !refused {
						refused = true
						if e.Locked {
							t.Error("granted without the focus")
						}
						checkFree(t, free, from)
						return
					}
					if !e.Locked {
						got = append(got, "unlocked")
						return
					}
					got, locked = append(got, "locked"), true
					checkHeld(t, w)
					w.SetCursor(platform.CursorText) // remembered, not shown
					checkHeld(t, w)
					w.SetPosition(w.State().Position.Add(w.client.Div(10)))
					checkHeld(t, w) // it follows the window
					tc.out(t, live{b, w})
					time.AfterFunc(500*time.Millisecond, b.Wake)
				case platform.PointerEvent:
					if locked && w.ptr.locked {
						t.Errorf("%v at %v during the lock with a mouse at rest", e.Action, e.Pos)
					}
				}
			})
			if !checked {
				checkFree(t, free, from)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("events = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestLivePointerLockPanic: a handler that panics leaves no lock behind.
func TestLivePointerLockPanic(t *testing.T) {
	requireLiveLock(t)
	b := liveBackend(t)
	free := cursorClip()
	var from point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&from)))
	defer func() {
		if r := recover(); r != "bug" {
			t.Errorf("Run panicked with %v, want the handler's", r)
		}
		checkFree(t, free, from)
	}()
	runLive(t, b, func() {
		if _, err := b.NewWindow(platform.WindowOptions{Size: platform.Size{W: 300, H: 200}}); err != nil {
			t.Fatal(err)
		}
	}, func(ew platform.Window, e platform.Event) {
		switch e := e.(type) {
		case platform.FrameEvent:
			presentSolid(t, ew, color.RGBA{0, 0, 0, 0xff})
		case platform.FocusEvent:
			ew.(*Window).LockPointer()
		case platform.PointerLockEvent:
			if e.Locked {
				panic("bug")
			}
		}
	})
}

// TestLivePointerLockMotion moves, presses and turns the wheel of a locked
// mouse. Wine only: it takes the mouse of the desktop.
func TestLivePointerLockMotion(t *testing.T) {
	requireLiveLock(t)
	if !inWine() {
		t.Skip("it injects mouse input, which only a desktop of its own under Wine takes")
	}
	const (
		wheel = 0x0800 // MOUSEEVENTF_WHEEL
		fast  = 2000
	)
	inject := func(ms ...mouseInput) {
		for _, m := range ms {
			in := mouseInputRec{typ: inputMouse, mi: m}
			procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
		}
	}
	b := liveBackend(t)
	var w *Window
	var got []string
	var pos, sum platform.Point
	step, moves := 0, 0
	runLive(t, b, func() {
		pw, err := b.NewWindow(platform.WindowOptions{Size: platform.Size{W: 400, H: 300}, FixedSize: true})
		if err != nil {
			t.Fatal(err)
		}
		w = pw.(*Window)
	}, func(ew platform.Window, e platform.Event) {
		switch e := e.(type) {
		case platform.FrameEvent:
			presentSolid(t, ew, color.RGBA{0, 0, 0, 0xff})
			if step == 0 {
				step = 1
				p := screenAt(w, 50, 60)
				procSetCursorPos.Call(uintptr(p.X), uintptr(p.Y))
				time.AfterFunc(300*time.Millisecond, b.Wake)
			}
		case platform.PointerLockEvent:
			if !e.Locked {
				t.Fatalf("the lock was refused or ended: %v", foregroundError(w.hwnd))
			}
			pos = w.ptr.pos
			// Wine doubles what SendInput moves by more than 6.
			inject(mouseInput{dx: 3, dy: -2, flags: mouseeventfMove},
				mouseInput{flags: mouseeventfLeftDown},
				mouseInput{dx: -6, dy: 4, flags: mouseeventfMove},
				mouseInput{flags: mouseeventfLeftUp},
				mouseInput{data: 120, flags: wheel})
			time.AfterFunc(300*time.Millisecond, b.Wake)
		case platform.WakeEvent:
			step++
			switch step {
			case 2:
				got = nil
				w.LockPointer()
			case 3:
				want := []string{"move 3,-2 0", "down 0,0 1", "move -6,4 1", "up 0,0 0", "wheel"}
				if !slices.Equal(got, want) {
					t.Errorf("events = %q, want %q", got, want)
				}
				checkHeld(t, w)
				sum, moves = platform.Point{}, 0
				for range fast {
					inject(mouseInput{dx: 1, dy: 2, flags: mouseeventfMove})
				}
				time.AfterFunc(time.Second, b.Wake)
			case 4:
				if sum != (platform.Point{X: fast, Y: 2 * fast}) {
					t.Errorf("%d fast moves add up to %v, want %d,%d", fast, sum, fast, 2*fast)
				}
				t.Logf("%d reports came in %d events", fast, moves)
				got = nil
				w.UnlockPointer()
				time.AfterFunc(300*time.Millisecond, b.Wake)
			case 5:
				p := screenAt(w, 80, 90)
				procSetCursorPos.Call(uintptr(p.X), uintptr(p.Y))
				time.AfterFunc(300*time.Millisecond, b.Wake)
			case 6:
				// The hover goes on: no second enter, and moves without a Motion.
				if len(got) == 0 || slices.ContainsFunc(got, func(s string) bool { return s != "move 0,0 0" }) {
					t.Errorf("after the lock: %q, want moves", got)
				}
				b.Quit()
			}
		case platform.PointerEvent:
			name := map[platform.PointerAction]string{platform.PointerMove: "move", platform.PointerDown: "down", platform.PointerUp: "up",
				platform.PointerEnter: "enter", platform.PointerLeave: "leave", platform.PointerCancel: "cancel"}[e.Action]
			got = append(got, fmt.Sprintf("%s %v,%v %d", name, e.Motion.X, e.Motion.Y, e.Buttons))
			moves++
			sum.X, sum.Y = sum.X+e.Motion.X, sum.Y+e.Motion.Y
			if w.ptr.locked && e.Pos != pos {
				t.Errorf("%s at %v, want %v, where the lock began", name, e.Pos, pos)
			}
		case platform.ScrollEvent:
			got = append(got, "wheel")
			if e.Pos != pos {
				t.Errorf("wheel at %v, want %v", e.Pos, pos)
			}
		}
	})
}
