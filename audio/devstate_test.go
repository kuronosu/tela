//go:build teladev

package audio_test

import (
	"math"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/audio"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/telatest"
)

// A reload of tela dev goes on with what plays (ADR-113, ADR-309). Run with go
// test -tags teladev -run DevState ./audio/.

// reload closes the app and mounts root with its state.
func reload(t *testing.T, app *telatest.App, root tela.Component) *telatest.App {
	t.Helper()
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
	return telatest.Mount(t, root)
}

func TestDevStateOfAPlayer(t *testing.T) {
	var p *audio.Player
	long, other := encoded(t, audio.WAV, mono, sine(4*time.Second, 440)), encoded(t, audio.WAV, mono, sine(time.Second, 440))
	src := audio.Bytes(long)
	view := func() tela.Node {
		p = audio.UsePlayer(src, audio.Autoplay(true))
		return P(TextFn(func() string { return p.Tags.Get().Title }))
	}
	root := tela.C(view)
	app := telatest.Mount(t, root)
	p.SetVolume(0.25)
	p.SetMuted(true)
	app.Advance(time.Second)

	at := p.CurrentTime.Get()
	app = reload(t, app, root)
	app.Pending()
	if now := p.CurrentTime.Get(); now < at || now > at+0.1 || p.Paused.Get() || p.Volume.Get() != 0.25 || !p.Muted.Get() {
		t.Errorf("after a reload: at %v (from %v), paused %v, volume %v, muted %v", now, at, p.Paused.Get(), p.Volume.Get(), p.Muted.Get())
	}
	app.Advance(500 * time.Millisecond)
	if now := p.CurrentTime.Get(); now < at+0.45 || p.Duration.Get() != 4 {
		t.Errorf("it does not go on: at %v of %v", now, p.Duration.Get())
	}

	// Paused, in spite of Autoplay.
	p.Pause()
	p.Seek(3)
	app.Pending()
	app = reload(t, app, root)
	app.Advance(200 * time.Millisecond)
	if p.CurrentTime.Get() != 3 || !p.Paused.Get() {
		t.Errorf("a paused player: at %v, paused %v", p.CurrentTime.Get(), p.Paused.Get())
	}
	app.ExpectIdle()

	// Ended.
	p.Seek(3.9)
	p.Play()
	app.Advance(300 * time.Millisecond)
	app = reload(t, app, root)
	app.Pending()
	if !p.Ended.Get() || math.Abs(p.CurrentTime.Get()-4) > 1e-6 {
		t.Errorf("an ended player: ended %v at %v", p.Ended.Get(), p.CurrentTime.Get())
	}

	// Another source: only the volume stays.
	src = audio.Bytes(other)
	app = reload(t, app, root)
	app.Pending()
	if p.Ended.Get() || p.Paused.Get() || p.Duration.Get() != 1 || p.CurrentTime.Get() > 0.1 || p.Volume.Get() != 0.25 {
		t.Errorf("another source: ended %v, paused %v, at %v of %v, volume %v", p.Ended.Get(), p.Paused.Get(), p.CurrentTime.Get(), p.Duration.Get(), p.Volume.Get())
	}

	// A player that failed has nothing to say about its error.
	src = audio.File("there is no such file.ogg")
	app = reload(t, app, root)
	app.Pending()
	if p.Err.Get() == nil {
		t.Error("no error")
	}
	reload(t, app, root)
}
