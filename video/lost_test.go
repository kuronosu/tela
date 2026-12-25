package video

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/telatest"
	"github.com/kuronosu/tela/video/vp9"
)

// flaky is a platform whose decoder loses its references at its nth packet,
// and drops what comes before the next key frame.
type flaky struct{ n int }

func (f *flaky) Supports(media.Track) error { return nil }
func (f *flaky) New(t media.Track) (media.Decoder, error) {
	d, err := vp9.New(t)
	return &flakyDecoder{Decoder: d, f: f}, err
}

type flakyDecoder struct {
	media.Decoder
	f    *flaky
	lost bool
}

func (d *flakyDecoder) Decode(p media.Packet) ([]media.Frame, error) {
	d.f.n--
	if d.f.n == 0 {
		d.lost = true
		return nil, media.ErrLost
	}
	if d.lost && !p.Key {
		return nil, nil
	}
	d.lost = false
	return d.Decoder.Decode(p)
}

// A decoder that lost its references (a browser takes back that of a hidden
// page) goes back to the key frame before the clock: the frame of the time is
// on screen, without waiting for the next key frame.
func TestLostDecoder(t *testing.T) {
	media.OwnFirst(false)
	defer media.OwnFirst(true)
	defer media.SetPlatform(nil)
	for n := 3; n <= 14; n++ {
		media.SetPlatform(&flaky{n: n})
		var p *Player
		app := telatest.MountFunc(t, func() tela.Node {
			p = UsePlayer(File(ramp))
			return p.View()
		})
		p.Play()
		for range 8 {
			app.Advance(100 * time.Millisecond)
			at := reelOf(p, func(r *reel) time.Duration { return r.showing })
			if late := p.Time() - at; late > 100*time.Millisecond || late < -lead {
				t.Errorf("lost at packet %d: the frame of %v at %v", n, at, p.Time())
			}
		}
		if p.e.warned["decoding 1"] {
			t.Errorf("lost at packet %d: a warning", n)
		}
	}
}

// absent is a platform that gives no frames while it is away.
type absent struct {
	away  atomic.Bool
	tries atomic.Int64
}

func (b *absent) Supports(media.Track) error { return nil }
func (b *absent) New(t media.Track) (media.Decoder, error) {
	d, err := vp9.New(t)
	return &awayDecoder{Decoder: d, b: b}, err
}

type awayDecoder struct {
	media.Decoder
	b *absent
}

func (d *awayDecoder) Decode(p media.Packet) ([]media.Frame, error) {
	if d.b.away.Load() {
		d.b.tries.Add(1)
		return nil, media.ErrLost
	}
	return d.Decoder.Decode(p)
}

// While the system gives no decoder the player asks for it now and then, and
// not all the time, and the frame of the clock is back soon after it does,
// also of a player that is paused.
func TestDecoderAway(t *testing.T) {
	media.OwnFirst(false)
	defer media.OwnFirst(true)
	defer media.SetPlatform(nil)
	for _, paused := range []bool{false, true} {
		b := &absent{}
		media.SetPlatform(b)
		var p *Player
		app := telatest.MountFunc(t, func() tela.Node {
			p = UsePlayer(File(ramp))
			return p.View()
		})
		p.Play()
		for range 3 {
			app.Advance(100 * time.Millisecond)
		}
		b.away.Store(true)
		if paused {
			p.Pause()
			p.Seek(0.2)
		}
		for range 5 {
			app.Advance(100 * time.Millisecond)
		}
		if n := b.tries.Load(); n < 1 || n > 12 {
			t.Errorf("paused %v: it asked %d times in half a second", paused, n)
		}
		b.away.Store(false)
		for range 11 {
			app.Advance(100 * time.Millisecond)
		}
		at := reelOf(p, func(r *reel) time.Duration { return r.showing })
		if late := p.Time() - at; late > 110*time.Millisecond || late < -lead {
			t.Errorf("paused %v: the frame of %v at %v", paused, at, p.Time())
		}
	}
}

// taken is a platform whose decoder is lost at the packet of a time, every time.
type taken struct {
	at    time.Duration
	tries atomic.Int64
}

func (b *taken) Supports(media.Track) error { return nil }
func (b *taken) New(t media.Track) (media.Decoder, error) {
	d, err := vp9.New(t)
	return &takenDecoder{Decoder: d, b: b}, err
}

type takenDecoder struct {
	media.Decoder
	b *taken
}

func (d *takenDecoder) Decode(p media.Packet) ([]media.Frame, error) {
	if p.PTS == d.b.at && d.b.tries.Add(1) < 1000 { // no test goes on for ever
		return nil, media.ErrLost
	}
	return d.Decoder.Decode(p)
}

// A decoder that gives frames and is lost at the same packet every time is tried now
// and then, and the player pauses and ends meanwhile.
func TestLostAtTheSamePacket(t *testing.T) {
	media.OwnFirst(false)
	defer media.OwnFirst(true)
	defer media.SetPlatform(nil)
	b := &taken{at: 200 * time.Millisecond}
	media.SetPlatform(b)
	var p *Player
	app := telatest.MountFunc(t, func() tela.Node {
		p = UsePlayer(File(ramp))
		return p.View()
	})
	p.Play()
	for range 10 {
		app.Advance(100 * time.Millisecond)
	}
	n := b.tries.Load()
	if n < 3 || n > 10 {
		t.Errorf("%d tries in a second", n)
	}
	if at := reelOf(p, func(r *reel) time.Duration { return r.showing }); at < 100*time.Millisecond || at >= b.at {
		t.Errorf("the frame of %v is on screen, want the last one before it", at)
	}
	p.Pause()
	app.Advance(time.Second)
	app.ExpectIdle()
	if more := b.tries.Load() - n; more > 3 {
		t.Errorf("%d tries of a paused player that shows a frame", more)
	}
}
