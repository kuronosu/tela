//go:build darwin

package cocoa

import (
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/platform"
)

// TestSetUnsaved reads the mark of the window back, and closes a window that
// has it. An app that stays open answers a quit as before.
func TestSetUnsaved(t *testing.T) {
	b := newBackend(t)
	asked := 0
	desktopRun(t, b, 20*time.Second, func(w *Window) {
		edited := func(w *Window, want bool) {
			t.Helper()
			if got := darwin.SendBool(w.ns, darwin.Sel("isDocumentEdited")); got != want {
				t.Errorf("isDocumentEdited = %t, want %t", got, want)
			}
		}
		edited(w, false)
		for _, unsaved := range []bool{false, true, true, false, false, true} {
			w.SetUnsaved(unsaved)
			edited(w, unsaved)
		}
		other, err := b.NewWindow(platform.WindowOptions{Title: "tela unsaved", Size: platform.Size{W: 120, H: 80}})
		if err != nil {
			t.Errorf("NewWindow: %v", err)
			return
		}
		o := other.(*Window)
		o.SetUnsaved(true)
		edited(o, true)
		o.Close()
		if o.saved != nil {
			t.Error("a closed window still holds the termination of the process")
		}
		o.SetUnsaved(false)
		o.SetUnsaved(true)
		if o.saved != nil {
			t.Error("SetUnsaved(true) on a closed window did something")
		}
		edited(w, true)
		b.onMain(func() { darwin.Send(app.ns, qsel.terminate, darwin.ID(0)) })
	}, func(_ *Window, e platform.Event) bool {
		if _, ok := e.(platform.QuitRequestedEvent); ok {
			asked++
			return false
		}
		return b.menus.quit.last != 0
	})
	if asked != 1 || b.menus.quit.last != quitDeclined {
		t.Errorf("the quit request reached the app %d times and was %v; want once and declined", asked, b.menus.quit.last)
	}
}
