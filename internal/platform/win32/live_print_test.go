//go:build windows

package win32

import (
	"fmt"
	"image"
	"image/color"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// TestLivePrintCancel opens the real PrintDlgExW on a window and presses
// its Cancel: the request answers a zero result with no error, after the
// call, and Render is never called. Printing for real needs a printer
// and someone to look at the paper; it is a live check (ADR-327).
func TestLivePrintCancel(t *testing.T) {
	requireLiveShell(t)
	b := liveBackend(t)
	var (
		started, rendered, answered atomic.Bool
		result                      = platform.PrintResult{Printed: true}
		printErr                    error
		driverErr                   atomic.Value
	)
	fail := func(format string, args ...any) {
		driverErr.CompareAndSwap(nil, fmt.Sprintf(format, args...))
		b.Quit()
	}
	job := platform.PrintJob{
		Title: "tela live print", PDF: []byte("%PDF-1.7\n%%EOF\n"), Pages: 3,
		PageSize: platform.PrintSize{W: 595.28, H: 841.89},
		Render: func(int, float64, *image.RGBA) error {
			rendered.Store(true)
			return nil
		},
	}
	runLive(t, b, openWindow(t, b), func(w platform.Window, e platform.Event) {
		if _, ok := e.(platform.FrameEvent); !ok {
			return
		}
		presentSolid(t, w, color.RGBA{G: 128, A: 255})
		if started.Swap(true) {
			return
		}
		job.Parent = w
		err := b.Desktop().Print(job, func(r platform.PrintResult, err error) {
			answered.Store(true)
			result, printErr = r, err
			b.Quit()
		})
		if err != nil {
			fail("Print: %v", err)
			return
		}
		if answered.Load() {
			fail("Print answered inside the call")
		}
		go func() {
			// The dialog's title is localized: any dialog box of the
			// process's, the only one open, is it.
			dlg := waitWindow("#32770", "")
			if dlg == 0 {
				fail("the print dialog did not open")
				return
			}
			// Cancel is lost on a dialog that is still being made.
			if !waitVisible(dlg) {
				fail("the print dialog did not show")
				return
			}
			postMessage(dlg, wmCommand, idCancel, 0)
		}()
	})
	if s, ok := driverErr.Load().(string); ok {
		t.Fatal(s)
	}
	if !answered.Load() {
		t.Fatal("Print never answered")
	}
	if result != (platform.PrintResult{}) || printErr != nil {
		t.Errorf("canceled Print = %+v, %v; want a zero result, nil", result, printErr)
	}
	if rendered.Load() {
		t.Error("Render was called for a canceled job")
	}
}

// waitVisible waits for window h to show.
func waitVisible(h uintptr) bool {
	for deadline := time.Now().Add(dialogTime); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if r, _, _ := procIsWindowVisible.Call(h); r != 0 {
			return true
		}
	}
	return false
}
