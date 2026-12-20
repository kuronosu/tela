package video

import (
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/audio/link"
	"github.com/kuronosu/tela/telatest"
)

// An unmounted player leaves nothing: no goroutine, no stream, no member of
// the audio system, no frame held; and a seek while it plays holds the sound
// until its frame is shown, without waiting for gateLimit.
func TestUnmountEndsEverything(t *testing.T) {
	var p *Player
	var show tela.Setter[bool]
	inner := func() tela.Node {
		p = UsePlayer(File("testdata/ramp-vp9-opus.webm"), Loop(true))
		return p.View(h.Class("w-[64px]"))
	}
	app := telatest.Mount(t, tela.C(func() tela.Node {
		on, set := tela.UseState(true)
		show = set
		if !on {
			return h.Div()
		}
		return tela.C(inner)
	}))
	before := gateTimeouts.Load()
	p.Play()
	app.Advance(500 * time.Millisecond)
	p.Seek(1.45)
	app.Advance(800 * time.Millisecond) // and around the loop
	if n := gateTimeouts.Load() - before; n != 0 {
		t.Errorf("%d seeks waited for their frame until gateLimit", n)
	}
	sys := link.System(p.sound)
	show.Set(false)
	app.Pending()
	if p.e.work.Alive() || p.e.r != nil {
		t.Errorf("the engine is alive (%v) or holds its video (%v)", p.e.work.Alive(), p.e.r != nil)
	}
	if m := sys.Members(); len(m) != 0 {
		t.Errorf("%d members of the audio system are left", len(m))
	}
	for _, s := range app.Audio().Sounds() {
		if s.Playing {
			t.Errorf("the sound %q still plays", s.Name)
		}
	}
	app.ExpectReleases(0)
	app.ExpectIdle()
}
