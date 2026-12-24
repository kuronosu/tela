package win32

import (
	"unsafe"

	"github.com/kuronosu/tela/internal/platform"
)

// Unsaved changes (platform contract v22, ADR-375): a window that has some
// refuses the end of the session (WM_QUERYENDSESSION), with the reason that
// ShutdownBlockReasonCreate gave Windows before (Vista). Windows then shows the
// app and the reason, and lets the user go back or shut down anyway: nothing is
// held against their will, nor when the system must end (ENDSESSION_CRITICAL),
// where it does not mind the answer.
//
// Windows lets only a program with a window that shows hold it, so one that is
// hidden in the notification area does not. A window without unsaved changes
// answers as DefWindowProc does, that the session may end.

const wmQueryEndSession = 0x0011

var _ platform.UnsavedWindow = (*Window)(nil)

// SetUnsaved: see platform.UnsavedWindow.
func (w *Window) SetUnsaved(unsaved bool) {
	if w.Closed() || unsaved == w.unsaved {
		return // the reason went with the window
	}
	w.unsaved = unsaved
	if !unsaved {
		user32.NewProc("ShutdownBlockReasonDestroy").Call(w.hwnd)
		return
	}
	// Without a reason, if it fails, Windows names the app only.
	reason := w.b.desk.strings.Get(platform.StringUnsavedReason, "There are unsaved changes")
	user32.NewProc("ShutdownBlockReasonCreate").Call(w.hwnd, uintptr(unsafe.Pointer(utf16(reason))))
}
