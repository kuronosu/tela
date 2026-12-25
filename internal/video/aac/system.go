//go:build !js

package aac

import (
	"errors"
	"fmt"
	"time"

	"github.com/kuronosu/tela/internal/video/media"
)

// system makes the decoders of the system, nil where Tela uses none.
var system func(Params) (Codec, error)

// SetSystem gives the decoders of the system, from an init. An error of f is why
// there is none: a media.ErrPlatform as it is, which may say what to do about it.
func SetSystem(f func(Params) (Codec, error)) { system = f }

// openCodec makes the Codec of a track.
func openCodec(t media.Track) (Codec, config, error) {
	if system == nil {
		return nil, config{}, media.ErrUnsupported
	}
	c, err := parseConfig(t.CodecPrivate)
	if err != nil {
		return nil, c, err
	}
	p := Params{Config: t.CodecPrivate, Object: c.object, Rate: c.rate, Channels: c.channels, CoreRate: c.coreRate}
	if p.Channels == 0 {
		p.Channels = max(t.Channels, 1)
	}
	d, err := system(p)
	if err != nil {
		var no media.ErrPlatform
		if !errors.As(err, &no) {
			no.Why = fmt.Sprintf("%s has no decoder for %s of %d channels at %d Hz (%v)", media.Here(), name(c.object), p.Channels, p.Rate, err)
		}
		return nil, c, no
	}
	return d, c, nil
}

// name is that of an audio object type.
func name(object int) string {
	switch object {
	case 2:
		return "AAC"
	case 5, 29:
		return "HE-AAC"
	case 42:
		return "xHE-AAC"
	}
	return fmt.Sprintf("AAC of type %d", object)
}

// Check returns nil when there is a decoder for the track, and else why not.
func Check(t media.Track) error {
	c, _, err := openCodec(t)
	if err == nil {
		c.Close()
	}
	return err
}

// New makes the decoder of a track.
func New(t media.Track) (Decoder, error) {
	c, conf, err := openCodec(t)
	if err != nil {
		return nil, err
	}
	return &decoder{track: t, config: conf, c: c}, nil
}

// failures is how many packets in a row may fail until the track is taken for
// damaged.
const failures = 16

// decoder is a Decoder over a Codec. It gives the samples their times: those of
// a packet are the ones that come after those of the packets before it, at its
// time, whenever the Codec gives them.
type decoder struct {
	track  media.Track
	config config
	c      Codec // nil after a failure, until the next packet

	times []time.Duration // of the packets whose samples did not all come
	given int             // how many frames of the first one did
	lost  int             // the packets that failed since the last sound

	closed bool
}

func (d *decoder) Decode(p media.Packet) ([]Block, error) {
	if d.closed || len(p.Data) == 0 {
		return nil, nil
	}
	if d.c == nil {
		c, _, err := openCodec(d.track)
		if err != nil {
			return d.failed(err)
		}
		d.c = c
	}
	d.times = append(d.times, p.PTS)
	samples, err := d.c.Decode(p.Data)
	blocks := d.blocks(samples)
	if err != nil {
		_, err = d.failed(err)
	}
	return blocks, err
}

// failed goes on with another Codec, for the system may have taken this one,
// and what it had is silence.
func (d *decoder) failed(err error) ([]Block, error) {
	if d.c != nil {
		d.c.Close()
		d.c = nil
	}
	d.times, d.given = d.times[:0], 0
	if d.lost++; d.lost > failures {
		return nil, fmt.Errorf("%w: the AAC decoder of %s: %w", media.ErrFormat, media.Here(), err)
	}
	return nil, nil
}

// blocks gives the samples their times.
func (d *decoder) blocks(samples []float32) (out []Block) {
	if len(samples) == 0 {
		return nil
	}
	d.lost = 0
	rate, channels := d.c.Format()
	// The replication of HE-AAC doubles the rate and the frames.
	each := max(frame*rate/d.config.coreRate, 1)
	for len(samples) >= channels && len(d.times) > 0 {
		n := min(each-d.given, len(samples)/channels)
		out = append(out, Block{
			At:   d.times[0] + time.Duration(d.given)*time.Second/time.Duration(rate),
			Rate: rate, Channels: channels, Samples: append([]float32(nil), samples[:n*channels]...),
		})
		samples = samples[n*channels:]
		if d.given += n; d.given >= each {
			d.times, d.given = d.times[1:], 0
		}
	}
	return out
}

func (d *decoder) Flush() ([]Block, error) {
	if d.c == nil {
		return nil, nil
	}
	samples, err := d.c.Flush()
	blocks := d.blocks(samples)
	if err != nil {
		_, err = d.failed(err)
	}
	d.times, d.given = d.times[:0], 0
	return blocks, err
}

func (d *decoder) Reset() {
	d.times, d.given, d.lost = d.times[:0], 0, 0
	if d.c != nil {
		d.c.Reset()
	}
}

func (d *decoder) Close() error {
	if d.c != nil {
		d.c.Close()
		d.c = nil
	}
	d.closed = true
	return nil
}

// hasWhole is whether there is a decoder of whole files, which only a browser
// needs.
const hasWhole = false

type whole struct {
	rate, channels int
	length         int64
}

func decodeWhole([]byte, int) (*whole, error) { return nil, media.ErrUnsupported }
func (*whole) read([]float32, int64) error    { return media.ErrUnsupported }
