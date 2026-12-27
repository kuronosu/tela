package video

import (
	"bytes"
	"errors"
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

// refuser is a platform that takes a track and tells at its packets that it does not
// decode it, as Android does with HEVC of 10 bits.
type refuser struct {
	no    atomic.Bool
	tries atomic.Int64
}

func (b *refuser) Supports(media.Track) error             { return nil }
func (b *refuser) New(media.Track) (media.Decoder, error) { return &refusingDecoder{b: b}, nil }

// refusingDecoder gives gray pictures while its platform does not refuse: from the start,
// ten a second, in the order of the packets.
type refusingDecoder struct {
	b     *refuser
	tries int
	n     time.Duration
}

func (d *refusingDecoder) Reset()                        { d.n = 0 }
func (d *refusingDecoder) Close() error                  { return nil }
func (d *refusingDecoder) Flush() ([]media.Frame, error) { return nil, nil }
func (d *refusingDecoder) Decode(p media.Packet) ([]media.Frame, error) {
	if !d.b.no.Load() {
		y := bytes.Repeat([]byte{128}, 64*48)
		d.n++
		return []media.Frame{{Width: 64, Height: 48, Chroma: media.Chroma420, BitDepth: 8, PTS: (d.n - 1) * 100 * time.Millisecond,
			Planes: [3][]byte{y, y[:32*24], y[:32*24]}, Stride: [3]int{64, 32, 32}}}, nil
	}
	d.b.tries.Add(1)
	if d.tries++; d.tries < 4 { // two decoders, twice each
		return nil, media.ErrLost
	}
	return nil, media.ErrPlatform{Why: "it has no decoder for it"}
}

// A system that turns out not to decode a video is an error of the player, once, and
// Play tries again. After a frame it is only a warning: a part of the file is of
// something else.
func TestRefusedAtItsPackets(t *testing.T) {
	defer media.SetPlatform(nil)
	for _, plays := range []bool{false, true} {
		b := &refuser{}
		b.no.Store(true)
		media.SetPlatform(b)
		var p *Player
		var told []error
		app := telatest.MountFunc(t, func() tela.Node {
			p = UsePlayer(File("testdata/h264.mp4"), Autoplay(plays), OnError(func(err error) { told = append(told, err) }))
			return p.View()
		}, telatest.NoSettle()) // the tries of a load wait for the clock
		until := func(what string, ok func() bool) {
			for start := time.Now(); !ok(); time.Sleep(time.Millisecond) {
				if app.Advance(20 * time.Millisecond); time.Since(start) > 5*time.Second {
					t.Fatalf("autoplay %v: %s: not in 5 s", plays, what)
				}
			}
		}
		until("an error", func() bool { return p.Err.Get() != nil })
		for range 50 { // and nothing is tried after it
			app.Advance(20 * time.Millisecond)
			time.Sleep(time.Millisecond)
		}
		err := p.Err.Get()
		const why = "video: testdata/h264.mp4: unsupported: H.264 is not supported: it has no decoder for it (convert it, as with ffmpeg -c:v libvpx-vp9 -c:a libopus out.webm)"
		if !errors.Is(err, ErrUnsupported) || err.Error() != why {
			t.Errorf("autoplay %v: the error is %v\nwant %s", plays, err, why)
		}
		if len(told) != 1 || !p.Paused.Get() {
			t.Errorf("autoplay %v: OnError was called %d times, paused %v", plays, len(told), p.Paused.Get())
		}
		// The 4 of one, and of another if the sound loaded after them.
		first := b.tries.Load()
		if first != 4 && first != 8 {
			t.Errorf("autoplay %v: %d tries", plays, first)
		}
		if !reelOf(p, func(r *reel) bool { return r != nil && r.none && r.dmx == nil && r.closer == nil && r.dec == nil }) {
			t.Errorf("autoplay %v: the engine holds what it does not show", plays)
		}
		if w := app.Pending(); len(w) != 0 {
			t.Errorf("autoplay %v: %v is still loading", plays, w)
		}

		p.Play()
		until("another error", func() bool { return len(told) == 2 })
		if n := b.tries.Load() - first; n != 4 && n != 8 || len(told) != 2 || p.Err.Get() == nil {
			t.Errorf("played again: %d tries, %d errors, now %v", n, len(told), p.Err.Get())
		}

		b.no.Store(false)
		p.Play()
		until("the frames, where there is a decoder", func() bool {
			return reelOf(p, func(r *reel) bool { return r != nil && r.showing >= 300*time.Millisecond })
		})
		if p.Err.Get() != nil || p.Paused.Get() {
			t.Errorf("played where there is one: error %v, paused %v", p.Err.Get(), p.Paused.Get())
		}
		b.no.Store(true)
		app.Advance(100 * time.Millisecond)
		if p.Err.Get() != nil {
			t.Errorf("after some frames: %v", p.Err.Get())
		}
	}
}
