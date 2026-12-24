//go:build teladev

package camera_test

import (
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/camera"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/telatest"
)

// A reload of tela dev opens again the camera that was open, and leaves closed the
// one that the app closed.
func TestDevReload(t *testing.T) {
	for _, on := range []bool{true, false} {
		var c *camera.Camera
		opts := []camera.Option{camera.StartClosed()}
		if !on {
			opts = nil
		}
		root := tela.C(func() tela.Node { c = camera.UseCamera(opts...); return c.View() })
		app := telatest.Mount(t, root)
		if on {
			c.Open()
		} else {
			c.Close()
		}
		app.Camera().On()
		var data []byte
		done := false
		core.CaptureAppDevState(func(d []byte, rep core.DevStateReport, err error) {
			if err != nil {
				t.Errorf("CaptureAppDevState: %v", err)
			}
			for _, r := range rep.Reset {
				if !r.Silent {
					t.Errorf("a slot resets with a warning: %s: %s", r.Hook, r.Reason)
				}
			}
			data, done = d, true
		})
		app.WaitFor("the dev state", func() bool { return done })
		app.Close()
		core.SetDevSeed(data)
		app = telatest.Mount(t, root)
		if n := len(app.Camera().On()); (n == 1) != on {
			t.Errorf("open %v before the reload: %d are on after it", on, n)
		}
		app.Close()
	}
}
