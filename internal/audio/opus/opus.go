// Package opus decodes Ogg Opus (RFC 7845) over github.com/pion/opus
// (ADR-338), whose types are not in its API.
//
// This package adds what that decoder, of single packets of one or two
// channels, does not have: the header with its pre-skip and gain, streams of
// more channels, and the concealment of what cannot be decoded. The
// container is package ogg's. Samples come at 48 kHz whatever the rate of
// the original was, as the format says.
package opus

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"

	"github.com/kuronosu/tela/internal/audio/ogg"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

const (
	rate      = 48000
	maxFrames = rate * 120 / 1000 // of a packet
	// warmup is what is decoded before the target of a seek for the state of
	// the decoder to converge. RFC 7845, 4.6, asks for 80 ms at least; with
	// twice that a hybrid stream comes about 18 times closer.
	warmup = rate * 160 / 1000
)

var errHeader = fmt.Errorf("opus: %w: the headers are damaged", pcm.ErrFormat)

// NewDecoder returns a decoder of an Ogg Opus stream. It reads the headers,
// and if r is an io.Seeker, the end of the source, for the length.
//
// Channels are of the mapping families 0 (mono and stereo), 1 (up to 7.1)
// and 255 (up to 8 without positions, given in their order).
//
// After a seek the samples are not bit for bit the ones that decoding from
// the start gives there: the decoder has 160 ms to come close to its state.
func NewDecoder(r io.Reader) (pcm.Decoder, error) {
	d, err := ogg.NewDecoder(r, new(stream))
	if err != nil {
		return nil, err
	}
	return d, nil
}

// NewStream returns a decoder of the packets of an Opus stream that is not in
// Ogg, such as a track of a Matroska or MP4 file (package video): its
// identification header (OpusHead) goes to Header(0, ...) and a comment
// header (OpusTags) to Header(1, ...), and then each packet to Duration and
// Decode. It does not drop the pre-skip, which the container's times say.
func NewStream() ogg.Stream { return new(stream) }

// stream is the ogg.Stream of Opus: several streams of one or two channels
// in every packet.
type stream struct {
	channels int
	skip     int
	gain     float32
	tags     pcm.Tags

	parts []part
	// from says where every channel comes from, in pcm's order.
	from [pcm.MaxChannels]source
	buf  []float32
	// packet is the copy of one with several parts, which undelimit changes.
	packet []byte
}

// part is one of the streams that a packet has. dec is nil for one that no
// channel uses.
type part struct {
	channels int
	dec      *decoder
}

type source struct {
	part    int // -1: silence
	channel int
}

func (d *stream) Codec() ogg.Codec { return ogg.Opus }

// Header implements ogg.Stream.
func (d *stream) Header(i int, packet []byte) (done bool, err error) {
	if i == 0 {
		return false, d.readHead(packet)
	}
	if len(packet) < 8 || string(packet[:8]) != "OpusTags" {
		return false, errHeader
	}
	d.tags = ogg.Comments(packet[8:])
	return true, nil
}

// readHead reads the identification header (RFC 7845, 5.1).
func (d *stream) readHead(h []byte) error {
	if len(h) < 19 || string(h[:8]) != "OpusHead" {
		return errHeader
	}
	if h[8]&0xf0 != 0 {
		return fmt.Errorf("opus: %w: version %d of the header", pcm.ErrUnsupported, h[8])
	}
	*d = stream{
		channels: int(h[9]),
		skip:     int(binary.LittleEndian.Uint16(h[10:])),
		gain:     float32(math.Pow(10, float64(int16(binary.LittleEndian.Uint16(h[16:])))/256/20)),
	}
	if d.channels == 0 {
		return errHeader
	}
	if err := d.Info().Format.Check(); err != nil {
		return err
	}
	parts, coupled := 1, d.channels-1
	mapping := []byte{0, 1}
	family := h[18]
	switch family {
	case 0:
		if d.channels > 2 {
			return errHeader
		}
	case 1, 255:
		if len(h) < 21+d.channels {
			return errHeader
		}
		parts, coupled = int(h[19]), int(h[20])
		mapping = h[21:]
		if parts == 0 || coupled > parts || parts+coupled > 255 {
			return errHeader
		}
	default:
		return fmt.Errorf("opus: %w: channel mapping family %d", pcm.ErrUnsupported, family)
	}

	d.parts = make([]part, parts)
	for i := range d.parts {
		d.parts[i].channels = 1
		if i < coupled {
			d.parts[i].channels = 2
		}
	}
	order := ogg.ChannelOrder(d.channels)
	for c := range d.channels {
		m := mapping[c]
		if family == 1 {
			m = mapping[order[c]]
		}
		switch n := int(m); {
		case m == 255:
			d.from[c].part = -1
			continue
		case n >= parts+coupled:
			return errHeader
		case n < 2*coupled:
			d.from[c] = source{n / 2, n % 2}
		default:
			d.from[c] = source{n - coupled, 0}
		}
		if p := &d.parts[d.from[c].part]; p.dec == nil {
			p.dec = newDecoder(p.channels)
		}
	}
	d.buf = make([]float32, 2*maxFrames)
	return nil
}

// Info implements ogg.Stream.
func (d *stream) Info() ogg.Info {
	return ogg.Info{
		Format:    pcm.Format{Rate: rate, Channels: d.channels},
		Tags:      d.tags,
		Skip:      d.skip,
		Warmup:    warmup,
		MaxFrames: maxFrames,
	}
}

// Duration implements ogg.Stream.
func (d *stream) Duration(packet []byte, prev int) (frames, state int) {
	if frames = duration(packet); frames == 0 {
		return 0, prev
	}
	return frames, 1
}

// Decode implements ogg.Stream.
func (d *stream) Decode(dst []float32, packet []byte) {
	if len(dst) == 0 {
		return
	}
	if len(d.parts) > 1 {
		d.packet = append(d.packet[:0], packet...)
		packet = d.packet
	}
	d.parted(dst, func(i int) (p []byte) {
		if i == len(d.parts)-1 {
			return packet
		}
		p, packet = undelimit(packet)
		return p
	})
}

// Lost implements ogg.Stream.
func (d *stream) Lost(dst []float32) {
	if len(dst) > 0 {
		d.parted(dst, func(int) []byte { return nil })
	}
}

// parted decodes the packet of every part, which next returns, into the
// channels of dst.
func (d *stream) parted(dst []float32, next func(i int) []byte) {
	frames := len(dst) / d.channels
	for i := range d.parts {
		p := &d.parts[i]
		packet := next(i)
		if p.dec == nil {
			continue
		}
		buf := d.buf[:frames*p.channels]
		p.dec.decode(buf, packet)
		for c := range d.channels {
			if d.from[c].part != i {
				continue
			}
			for k, s := d.from[c].channel, c; k < len(buf); k, s = k+p.channels, s+d.channels {
				dst[s] = buf[k] * d.gain
			}
		}
	}
	for c := range d.channels {
		if d.from[c].part < 0 {
			for s := c; s < len(dst); s += d.channels {
				dst[s] = 0
			}
		}
	}
}

// Reset implements ogg.Stream.
func (d *stream) Reset() {
	for _, p := range d.parts {
		if p.dec != nil {
			p.dec.reset()
		}
	}
}
