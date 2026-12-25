//go:build !js

package aac

import (
	"fmt"
	"time"

	"github.com/kuronosu/tela/internal/video/media"
)

// Codec is a decoder of the system for a track of AAC (audiotoolbox,
// mediacodec). It is used by one goroutine at a time.
//
// It gives the samples of every packet, in order: it may keep some for later,
// but it does not leave out those of its first packets, which come before the
// sound (the delay of the encoder) and which the times of the file place before
// the start.
type Codec interface {
	// Decode takes a packet and returns the samples that are ready,
	// interleaved, in the order of WAV files, and valid until the next call.
	Decode(packet []byte) ([]float32, error)
	// Flush returns the rest, after which it is as new.
	Flush() ([]float32, error)
	Reset()
	// Format is that of the samples, once there are some.
	Format() (rate, channels int)
	Close()
}

// Params are those of a track.
type Params struct {
	Config []byte // an AudioSpecificConfig
	// Object is the audio object type: 2 is AAC-LC, 5 and 29 are HE-AAC.
	Object         int
	Rate, Channels int // of the sound, as far as the file says
}

// system makes the decoders of the system, nil where Tela uses none.
var system func(Params) (Codec, error)

// SetSystem gives the decoders of the system, from an init. Their errors say
// what is missing.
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
	p := Params{Config: t.CodecPrivate, Object: c.object, Rate: c.rate, Channels: c.channels}
	if p.Channels == 0 {
		p.Channels = max(t.Channels, 1)
	}
	d, err := system(p)
	if err != nil {
		return nil, c, media.ErrPlatform{Why: fmt.Sprintf("this device has no decoder for %s (%v)", name(c.object), err)}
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
		return nil, fmt.Errorf("%w: the AAC decoder of this device: %w", media.ErrFormat, err)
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
