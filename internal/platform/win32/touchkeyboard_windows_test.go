package win32

import (
	"fmt"
	"image/color"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// TestTouchKeyboard checks when the touch keyboard is asked for and let go.
func TestTouchKeyboard(t *testing.T) {
	touch := newFakeTouch(t)
	b := liveBackend(t)
	calls := make(chan string, 8)
	old, delay := setTouchKeyboard, touchKeyboardDelay
	touchKeyboardDelay = 20 * time.Millisecond
	setTouchKeyboard = func(hwnd uintptr, show bool) { calls <- fmt.Sprint(hwnd, show) }
	t.Cleanup(func() { setTouchKeyboard, touchKeyboardDelay = old, delay })

	nw, err := b.NewWindow(platform.WindowOptions{Title: "tela touch keyboard", Size: platform.Size{W: 300, H: 200}})
	if err != nil {
		t.Fatal(err)
	}
	w := nw.(*Window)
	w.focused = true
	field := &platform.TextInputState{Purpose: platform.TextPurposePassword}
	expect := func(what, want string) {
		t.Helper()
		w.syncIME() // as after a delivery pass
		got := ""
		select {
		case got = <-calls:
		case <-time.After(touchKeyboardDelay + 100*time.Millisecond):
		}
		if got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	shown, hidden := fmt.Sprint(w.hwnd, true), fmt.Sprint(w.hwnd, false)
	finger := func(msg uint32, x, y float64, flags uint32) {
		wp, lp := touch.set(ptTouch, 5, screenAt(w, x, y), flags, uintptr(flags))
		sendMessage(w.hwnd, msg, wp, lp)
	}
	tap := func(toX float64) {
		finger(wmPointerDown, 20, 20, pointerInContact|pointerPrimary)
		finger(wmPointerUp, toX, 20, 0)
	}
	const pen = touchSignature &^ 0x80

	w.SetTextInput(field)
	expect("a field without a press", "")
	w.mousePress(wmLButtonDown, 0)
	w.mousePress(wmLButtonUp, 0)
	expect("a click", "")
	tap(20)
	expect("a tap", shown)
	expect("nothing new", "")
	tap(20)
	expect("another tap", shown)
	tap(120)
	expect("a scroll", "")
	w.SetTextInput(nil)
	w.SetTextInput(field)
	expect("another field", shown)
	w.mousePress(wmLButtonDown, 0)
	expect("a click in the field", "")
	w.setFocused(false)
	expect("the window without the focus", hidden)
	w.setFocused(true)
	expect("the focus back, after a click", "")
	w.mousePress(wmLButtonDown, pen)
	w.mousePress(wmLButtonUp, pen)
	expect("a pen", shown)
	w.SetTextInput(nil)
	expect("no field", hidden)
	tap(20)
	expect("a tap without a field", "")
	w.SetTextInput(field)
	w.Close()
	expect("a closed window", "")
}

// TestLiveTouchKeyboard asks Windows for its touch keyboard, and hides it. What
// it answers depends on the machine and its settings.
func TestLiveTouchKeyboard(t *testing.T) {
	requireLiveShell(t)
	b := liveBackend(t)
	runLive(t, b, func() {
		if _, err := b.NewWindow(platform.WindowOptions{Title: "tela touch keyboard", Size: platform.Size{W: 300, H: 200}}); err != nil {
			t.Fatal(err)
		}
	}, func(nw platform.Window, e platform.Event) {
		if _, ok := e.(platform.FrameEvent); !ok {
			return
		}
		w := nw.(*Window)
		presentSolid(t, w, color.RGBA{255, 255, 255, 255})
		go func() {
			defer b.Quit()
			for _, show := range []bool{true, false} {
				time.Sleep(time.Second)
				err := onRoThread(0, func() error {
					ok, err := callInputPane(w.hwnd, show)
					t.Logf("show %v: %v", show, ok)
					return err
				})
				if err != nil {
					t.Error(err)
				}
			}
		}()
	})
}
