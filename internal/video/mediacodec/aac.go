package mediacodec

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	"github.com/kuronosu/tela/internal/video/aac"
)

const (
	pcm16    = 2 // AudioFormat.ENCODING_PCM_16BIT, that of a codec that does not say
	pcmFloat = 4 // ENCODING_PCM_FLOAT
)

// sound is an aac.Codec over a codec, which has the channels in the order of
// Android, that of WAV files.
type sound struct {
	d              device
	n              int64 // the packets given
	ended, known   bool
	rate, channels int
	encoding       int
	out            []float32
}

// openSound makes the codec of a track.
func openSound(sys system, p aac.Params) (aac.Codec, error) {
	d, err := sys.open("", "audio/mp4a-latm", []field{
		{"mime", "audio/mp4a-latm"}, {"sample-rate", int32(p.Rate)}, {"channel-count", int32(p.Channels)},
		{"max-input-size", int32(8 << 10)}, // a frame has 6144 bits a channel at most
		{"csd-0", p.Config},
	})
	if err != nil {
		return nil, err
	}
	return &sound{d: d}, nil
}

func (s *sound) Format() (rate, channels int) { return s.rate, s.channels }

func (s *sound) Decode(packet []byte) ([]float32, error) {
	s.out = s.out[:0]
	if s.ended {
		if err := s.d.flush(); err != nil {
			return nil, err
		}
		s.ended = false
	}
	s.n++
	// The times are only in order: package aac has its own.
	err := feed(s.d, s.n*10_000, 0, func(b []byte) (int, bool) { return copy(b, packet), len(packet) <= len(b) }, s.take)
	if err == errEnd {
		err = errors.New("it ended before the stream")
	}
	return s.out, err
}

func (s *sound) Flush() ([]float32, error) {
	s.out = s.out[:0]
	if s.ended || s.n == 0 {
		return nil, nil
	}
	s.ended = true
	err := finish(s.d, s.take)
	return s.out, err
}

func (s *sound) take(o output) error {
	if o.format || !s.known {
		rate, channels, encoding := s.d.sound()
		if rate <= 0 || channels <= 0 {
			return errors.New("samples without a format")
		}
		if len(s.out) > 0 && (rate != s.rate || channels != s.channels) {
			return errors.New("a format that changes")
		}
		s.rate, s.channels, s.encoding, s.known = rate, channels, encoding, true
	}
	if o.i < 0 || o.flags&flagConfig != 0 {
		return nil
	}
	switch s.encoding {
	case 0, pcm16:
		for b := o.b; len(b) >= 2; b = b[2:] {
			s.out = append(s.out, float32(int16(binary.LittleEndian.Uint16(b)))/(1<<15))
		}
	case pcmFloat:
		for b := o.b; len(b) >= 4; b = b[4:] {
			s.out = append(s.out, math.Float32frombits(binary.LittleEndian.Uint32(b)))
		}
	default:
		return fmt.Errorf("samples of the encoding %d", s.encoding)
	}
	return nil
}

func (s *sound) Reset() {
	if s.n > 0 {
		s.ended = true // the next packet flushes it
	}
}

func (s *sound) Close() { s.d.close() }
