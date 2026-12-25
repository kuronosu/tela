//go:build windows

package win32

import (
	"image/color"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// TestLiveShare asks a person to send two files and a folder to a program
// with the share sheet, and look at what arrives, then to close a second sheet,
// of a text and a link (TELA_LIVE=1 TELA_LIVE_CLICK=1).
func TestLiveShare(t *testing.T) {
	if os.Getenv("TELA_LIVE_CLICK") != "1" {
		t.Skip("set TELA_LIVE_CLICK=1 (with TELA_LIVE=1), send the files of the first sheet and close the second, within 3 minutes")
	}
	requireLiveShell(t)
	b := liveBackend(t)
	dir := t.TempDir()
	files := []string{filepath.Join(dir, "año.txt"), filepath.Join(dir, "two.txt"), filepath.Join(dir, "folder")}
	for _, p := range files[:2] {
		if err := os.WriteFile(p, []byte("shared by "+filepath.Base(p)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(files[2], 0o700); err != nil {
		t.Fatal(err)
	}
	timer := time.AfterFunc(3*time.Minute, b.Quit)
	defer timer.Stop()
	openWindow(t, b)()
	var started atomic.Bool
	var outcomes []bool
	var share func(s platform.Share)
	share = func(s platform.Share) {
		err := b.Desktop().(platform.ShareDesktop).Share(s, func(shared bool, err error) {
			if err != nil {
				t.Errorf("%s: %v", s.Title, err)
			}
			if outcomes = append(outcomes, shared); len(outcomes) == 1 {
				share(platform.Share{Parent: s.Parent, Title: "Close this sheet", Text: "A text", URL: "https://telaui.dev"})
				return
			}
			b.Quit()
		})
		if err != nil {
			t.Errorf("%s: %v", s.Title, err)
			b.Quit()
		}
	}
	err := b.Run(platform.HandlerFunc(func(w platform.Window, e platform.Event) {
		if _, ok := e.(platform.FrameEvent); ok {
			presentSolid(t, w, color.RGBA{G: 128, B: 128, A: 255})
			if !started.Swap(true) {
				share(platform.Share{Parent: w, Title: "Send these files to a program", Files: files})
			}
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	if len(outcomes) != 2 || !outcomes[0] || outcomes[1] {
		t.Errorf("shared: %v, want [true false]", outcomes)
	}
}
