package video

import (
	"os"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/audio/link"
	"github.com/kuronosu/tela/telatest"
)

const ramp = "testdata/ramp-vp9-opus.webm"

// mountPlayer mounts a player of src, whose view shows its frames.
func mountPlayer(t *testing.T, src Source, opts ...PlayerOption) (*Player, *telatest.App) {
	t.Helper()
	var p *Player
	app := telatest.Mount(t, tela.C(func() tela.Node {
		p = UsePlayer(src, opts...)
		return p.View(h.Class("w-[64px]"))
	}))
	app.Pending()
	return p, app
}

// reelOf returns what the engine's reel holds, under its lock.
func reelOf[T any](p *Player, f func(r *reel) T) T {
	p.e.fm.Lock()
	defer p.e.fm.Unlock()
	return f(p.e.r)
}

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

// Play after an error opens the source again, its frames too: the file was
// not there when the player mounted.
func TestPlayAfterAnErrorOpensTheFrames(t *testing.T) {
	data, err := os.ReadFile(ramp)
	if err != nil {
		t.Fatal(err)
	}
	path := t.TempDir() + "/late.webm"
	p, app := mountPlayer(t, File(path))
	if p.Err.Get() == nil {
		t.Fatal("no error for a file that is not there")
	}
	if !reelOf(p, func(r *reel) bool { return r != nil && r.none && r.dmx == nil && r.closer == nil }) {
		t.Error("the engine holds what it could not open")
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	p.Play()
	app.Advance(600 * time.Millisecond)
	app.Pending()
	if p.Err.Get() != nil || p.Paused.Get() || p.VideoWidth.Latest() != 64 {
		t.Fatalf("played again: error %v, paused %v, VideoWidth %d", p.Err.Get(), p.Paused.Get(), p.VideoWidth.Latest())
	}
	if got := reelOf(p, func(r *reel) time.Duration { return r.showing }); got < 500*time.Millisecond || got > 600*time.Millisecond {
		t.Errorf("at %v the frame of %v is shown", p.Time(), got)
	}
}

// A file without a picture that Tela plays (H.264) leaves nothing open for
// the frames.
func TestNoPictureHoldsNothing(t *testing.T) {
	p, _ := mountPlayer(t, File("testdata/h264.mp4"))
	if !reelOf(p, func(r *reel) bool { return r != nil && r.none && r.dmx == nil && r.closer == nil && r.dec == nil }) {
		t.Error("the engine holds the file of a video it does not show")
	}
}
