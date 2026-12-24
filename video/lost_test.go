package video

import (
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
