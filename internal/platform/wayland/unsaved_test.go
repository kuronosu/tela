//go:build linux

package wayland

import (
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

// TestUnsavedEndsWithWindow: a window that closes with unsaved changes holds no
// logout any more, and one that is closed holds none.
func TestUnsavedEndsWithWindow(t *testing.T) {
	h, w, _ := mappedCtl(t, ctlGlobals(), platform.WindowOptions{})
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	ended := 0
	h.ui(func() {
		w.SetUnsaved(true)
		saved := w.saved
		if saved == nil {
			t.Error("nothing ends it")
			return
		}
		w.saved = func() { ended++; saved() }
		w.Close()
		w.SetUnsaved(true)
		if ended != 1 || w.saved != nil {
			t.Errorf("ended %d times; a closed window has unsaved changes: %v", ended, w.saved != nil)
		}
	})
}
