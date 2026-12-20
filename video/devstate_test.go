//go:build teladev

package video_test

import (
	"testing"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/telatest"
	"github.com/kuronosu/tela/video"
)

// A reload of tela dev goes on where the video was (ADR-113, ADR-309). Run
// with go test -tags teladev -run DevState ./video/.
func TestDevStateOfAPlayer(t *testing.T) {
	var p *video.Player
	view := func() tela.Node {
		p = video.UsePlayer(video.File(webm), video.Autoplay(true))
		return Div(p.View(Class("w-[64px]")))
	}
	root := tela.C(view)
	app := telatest.Mount(t, root, telatest.Size(200, 100))
	app.Advance(1250 * time.Millisecond)
	at := p.CurrentTime.Get()

	var data []byte
	done := false
	core.CaptureAppDevState(func(d []byte, rep core.DevStateReport, err error) {
		if err != nil {
			t.Errorf("CaptureAppDevState: %v", err)
		}
		for _, r := range rep.Reset {
			if !r.Silent {
				t.Errorf("a slot resets with a warning: %s #%d of %s: %s", r.Hook, r.Index, r.Component, r.Reason)
			}
		}
		data, done = d, true
	})
	app.WaitFor("the dev state", func() bool { return done })
	app.Close()
	core.SetDevSeed(data)
	app = telatest.Mount(t, root, telatest.Size(200, 100))
	app.Pending()
	if now := p.CurrentTime.Get(); now < at || now > at+0.1 || p.Paused.Get() {
		t.Errorf("after a reload: at %v (from %v), paused %v", now, at, p.Paused.Get())
	}
	c := &clip{Player: p, app: app}
	c.expectFrame(t, "after a reload", p.Time())
	app.Advance(300 * time.Millisecond)
	c.expectFrame(t, "going on after a reload", p.Time())
}
