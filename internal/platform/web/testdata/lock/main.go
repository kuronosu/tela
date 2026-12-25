// Command lock is the program with which live_test.go locks the mouse. It has a
// text field, asks for the lock at a click and at ask(), gives it back at the
// key u, and writes its events in the page's array `log`.
package main

import (
	"fmt"
	"syscall/js"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/web"
)

type handler struct{ w platform.Window }

func (h handler) HandleEvent(_ platform.Window, e platform.Event) {
	lock := h.w.(platform.PointerLockWindow)
	switch e := e.(type) {
	case platform.PointerLockEvent:
		log("lock %v", e.Locked)
	case platform.FocusEvent:
		log("focus %v", e.Focused)
	case platform.WakeEvent:
		lock.LockPointer()
	case platform.KeyEvent:
		if e.Action == platform.KeyPress {
			log("key %s", e.Key)
			if e.Key == "u" {
				lock.UnlockPointer()
			}
		}
	case platform.ScrollEvent:
		log("wheel %g,%g by %g", e.Pos.X, e.Pos.Y, e.Steps.Y)
	case platform.PointerEvent:
		log("%s %g,%g by %g,%g", [...]string{"move", "enter", "leave", "down", "up", "cancel"}[e.Action], e.Pos.X, e.Pos.Y, e.Motion.X, e.Motion.Y)
		if e.Action == platform.PointerDown && e.Button == platform.ButtonPrimary {
			lock.LockPointer()
		}
	}
}

func log(format string, args ...any) {
	js.Global().Get("log").Call("push", fmt.Sprintf(format, args...))
}

func main() {
	js.Global().Set("log", js.Global().Get("Array").New())
	b, err := web.New()
	if err != nil {
		panic(err)
	}
	w, err := b.NewWindow(platform.WindowOptions{Title: "Lock", Size: platform.Size{W: 400, H: 300}})
	if err != nil {
		panic(err)
	}
	w.SetTextInput(&platform.TextInputState{})
	js.Global().Set("ask", js.FuncOf(func(js.Value, []js.Value) any { b.Wake(); return nil }))
	if err := b.Run(handler{w}); err != nil {
		panic(err)
	}
}
