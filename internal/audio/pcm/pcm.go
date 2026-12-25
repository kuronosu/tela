// Package pcm holds what the decoders, the encoders, the devices and the
// player of Tela's audio share (ADR-338): the format of a stream of samples
// and the interfaces of what reads and writes one.
//
// Samples are float32, interleaved, nominally from -1 to 1. A decoder never
// clips: samples above full scale (a lossy codec's overshoots, float WAV)
// pass as they are, and the device clips. A frame is one sample of every
// channel; lengths and positions count frames.
//
// Channels are in WAVE order (SMPTE): front left, front right, center, LFE,
// back left, back right, side left, side right. Decoders of codecs with
// another order (Vorbis, Opus, FLAC's few differences) remap to it. One
// channel is mono, two are stereo.
package pcm

import (
	"errors"
	"fmt"
	"io"
	"math"
	"time"
)

// MaxChannels is the most channels a [Format] has.
const MaxChannels = 8

// Format is the shape of a stream of samples.
type Format struct {
	// Rate is the number of frames per second.
	Rate int
	// Channels is the number of samples per frame, 1 to [MaxChannels].
	Channels int
}

// Check returns an error unless f can be played: 1 to [MaxChannels]
// channels at 1,000 to 768,000 Hz.
func (f Format) Check() error {
	if f.Channels < 1 || f.Channels > MaxChannels {
		return fmt.Errorf("%w: %d channels (1 to %d)", ErrUnsupported, f.Channels, MaxChannels)
	}
	if f.Rate < 1000 || f.Rate > 768000 {
		return fmt.Errorf("%w: a rate of %d Hz (1000 to 768000)", ErrUnsupported, f.Rate)
	}
	return nil
}

// Duration returns how long frames last, rounded down to a nanosecond. What
// is longer than a [time.Duration] can say, which only a damaged file claims
// to be, is the longest one.
func (f Format) Duration(frames int64) time.Duration {
	if f.Rate <= 0 {
		return 0
	}
	r := int64(f.Rate)
	if frames/r >= int64(math.MaxInt64/time.Second) {
		return math.MaxInt64
	}
	return time.Duration(frames/r)*time.Second + time.Duration(frames%r)*time.Second/time.Duration(r)
}

// Frames returns how many whole frames d holds.
func (f Format) Frames(d time.Duration) int64 {
	r := int64(f.Rate)
	return int64(d/time.Second)*r + int64(d%time.Second)*r/int64(time.Second)
}

var (
	// ErrFormat is wrapped by the errors of data that is not of the codec
	// or is damaged past what can be decoded.
	ErrFormat = errors.New("not valid audio data")
	// ErrUnsupported is wrapped by the errors of valid data that uses a
	// feature the decoder does not have, and of a format nothing can play.
	ErrUnsupported = errors.New("unsupported audio")
	// ErrNotSeekable is returned by Decoder.SeekFrame when the source is not an
	// io.Seeker (a network stream).
	ErrNotSeekable = errors.New("the source cannot seek")
)

// Decoder reads a stream of samples from an encoded source. It is used by
// one goroutine at a time.
//
// The constructors of the codecs take an io.Reader. One that is also an
// io.Seeker gives a decoder that seeks and knows its length; any other one
// is read forward only, once, without reading ahead more than it needs.
type Decoder interface {
	// Format is the format of the samples. It does not change during the
	// stream: a source whose format changes (chained Ogg streams) is
	// converted or ends there with an error that wraps [ErrUnsupported].
	Format() Format
	// Read decodes into dst, whose length is a multiple of the channels,
	// and returns the number of frames written, which may be fewer than
	// fit. At the end it returns 0 and io.EOF; n > 0 comes with a nil
	// error. Damaged parts are concealed or skipped where the codec can
	// go on after them, and are an error otherwise. It does not allocate
	// once the stream is under way.
	Read(dst []float32) (n int, err error)
	// Length is the number of frames of the whole stream, or -1 when it is
	// not known (a stream that cannot seek and does not say).
	Length() int64
	// SeekFrame goes to a frame, counted from the start, exactly: the next Read
	// returns the very samples that decoding from the start gives there
	// (but for the state a lossy codec rebuilds over its warm-up frames,
	// which it decodes and drops). Past the end, the next Read returns
	// io.EOF. It returns [ErrNotSeekable] for a source that cannot.
	SeekFrame(frame int64) error
	// Tags is what the stream says about itself, read when it is opened. A
	// chained Ogg stream says it again in each of its links: it is that of the
	// samples that Read gave last.
	Tags() Tags
}

// Tags describe a recording. The zero value says nothing.
type Tags struct {
	Title, Artist, Album string
	// Track is the number in the album, 0 if unknown.
	Track int
	// Cover is the encoded image (JPEG, PNG) of its front cover, or of
	// another picture if it has no front one, nil if there is none.
	Cover []byte
}

// Encoder writes a stream of samples to an encoded file.
type Encoder interface {
	// Write encodes samples, interleaved, a multiple of the channels.
	// Values beyond -1 and 1 are clipped in an integer format.
	Write(samples []float32) error
	// Close writes what is left and the sizes of the header, when the
	// destination is an io.Seeker. It does not close the destination.
	Close() error
}

// Extent returns r as an io.Seeker, with the position it is at, which the
// call leaves as it was, and how many bytes follow. s is nil if r cannot seek,
// which an *os.File may not either: a pipe has a Seek that fails.
func Extent(r io.Reader) (s io.Seeker, base, size int64, err error) {
	s, ok := r.(io.Seeker)
	if !ok {
		return nil, 0, 0, nil
	}
	base, err = s.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, 0, 0, nil
	}
	end, err := s.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, 0, 0, nil
	}
	if _, err := s.Seek(base, io.SeekStart); err != nil {
		return nil, 0, 0, err
	}
	return s, base, max(0, end-base), nil
}

// Patcher returns w as an io.Seeker, with the position it is at, for an
// encoder that goes back to its header. s is nil if w cannot seek, as in
// [Extent].
func Patcher(w io.Writer) (s io.Seeker, base int64) {
	s, ok := w.(io.Seeker)
	if !ok {
		return nil, 0
	}
	base, err := s.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, 0
	}
	return s, base
}

// Quantize rounds x, scaled, to an integer and clips it to lo..hi. What is not
// a number is 0.
func Quantize(x, scale float32, lo, hi int32) int32 {
	v := x * scale
	if v != v {
		return 0
	}
	if v >= float32(hi) {
		return hi
	}
	if v <= float32(lo) {
		return lo
	}
	return int32(math.Round(float64(v)))
}

// Latin1 decodes a text in ISO 8859-1, the encoding of the tags that do not
// say theirs.
func Latin1(b []byte) string {
	r := make([]rune, len(b)) // every byte is a rune
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}
