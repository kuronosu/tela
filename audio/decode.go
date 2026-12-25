package audio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"sync"
	"time"

	"github.com/kuronosu/tela/internal/audio/flac"
	"github.com/kuronosu/tela/internal/audio/id3"
	"github.com/kuronosu/tela/internal/audio/mp3"
	"github.com/kuronosu/tela/internal/audio/ogg"
	"github.com/kuronosu/tela/internal/audio/opus"
	"github.com/kuronosu/tela/internal/audio/pcm"
	"github.com/kuronosu/tela/internal/audio/system"
	"github.com/kuronosu/tela/internal/audio/vorbis"
	"github.com/kuronosu/tela/internal/audio/wav"
)

// Format is the shape of a stream of samples: Rate, the frames per second, and
// Channels, the samples per frame, 1 to 8. A frame is one sample of every
// channel. Its Duration method converts a number of frames to a time, and
// Frames a time to a number of frames.
//
// Samples are float32, interleaved, from -1 to 1. The channels are in the
// order of WAV files: front left, front right, center, LFE, back left, back
// right, side left, side right; one is mono and two are stereo.
type Format = pcm.Format

// Tags are what a recording says about itself: Title, Artist, Album, Track (0
// if unknown) and Cover, the encoded image of its front cover (nil if there is
// none, and for an .m4a), which h.SrcBytes shows.
type Tags = pcm.Tags

// Decoder reads the samples of a sound: WAV, FLAC, MP3 (and MPEG Layers I and
// II), Ogg Vorbis and Ogg Opus, and AAC where the system decodes it. [Open] and
// [NewDecoder] make one. It is for drawing a waveform, converting a file or mixing
// sounds in an [Output]; a player decodes by itself ([UsePlayer]).
//
// It is used by one goroutine at a time.
type Decoder struct {
	d      pcm.Decoder
	closer io.Closer
	once   sync.Once
	closed error
	err    error // for the next Read
}

// Open opens the sound of a source. Close the decoder when you are done.
//
//	d, err := audio.Open(audio.File(path))
//	if err != nil {
//	    return err
//	}
//	defer d.Close()
func Open(src Source) (*Decoder, error) {
	ctx, cancel := context.WithCancel(context.Background())
	d, err := openSource(ctx, system.None, src)
	if err != nil {
		cancel()
		return nil, err
	}
	c := d.closer
	d.closer = closerFunc(func() error {
		defer cancel()
		return c.Close()
	})
	return d, nil
}

type closerFunc func() error

func (f closerFunc) Close() error { return f() }

// openSource opens src, whose name its errors have.
func openSource(ctx context.Context, sys *system.System, src Source) (*Decoder, error) {
	if m := src.maker; m != nil {
		d, c, err := m.Open(ctx, src, func() (io.ReadCloser, error) {
			r, err := src.open(ctx, sys)
			if err != nil {
				return nil, fmt.Errorf("%s: opening %v: %w", m.Name, src, err)
			}
			return r, nil
		}, src.streamed())
		if err != nil {
			return nil, err
		}
		return &Decoder{d: d, closer: c}, nil
	}
	r, err := src.open(ctx, sys)
	if err != nil {
		return nil, fmt.Errorf("audio: opening %v: %w", src, err)
	}
	d, err := newDecoder(r)
	if err != nil {
		r.Close()
		return nil, fmt.Errorf("audio: reading %v: %w", src, err)
	}
	return &Decoder{d: d, closer: closerFunc(func() error {
		closeDecoder(d)
		return r.Close()
	})}, nil
}

// closeDecoder ends a decoder that has something to end: that of the system or the browser.
func closeDecoder(d pcm.Decoder) {
	if c, ok := d.(io.Closer); ok {
		c.Close()
	}
}

// NewDecoder reads the start of r and returns a decoder of its samples, whose
// format it recognizes by the content. An r that is an io.Seeker gives a
// decoder that seeks and knows its length; any other is read forward, without
// reading ahead more than it needs. Closing the decoder does not close r.
//
// The error wraps [ErrFormat] when r is not a sound, and [ErrUnsupported] when
// it is one that this package does not decode, such as AAC where the system does
// not.
func NewDecoder(r io.Reader) (*Decoder, error) {
	d, err := newDecoder(r)
	if err != nil {
		return nil, fmt.Errorf("audio: %w", err)
	}
	return &Decoder{d: d, closer: closerFunc(func() error { closeDecoder(d); return nil })}, nil
}

// newDecoder turns a panic of a decoder, which only damaged data can cause,
// into an error: a file must not end an app.
func newDecoder(r io.Reader) (d pcm.Decoder, err error) {
	defer recovered(&err)
	open, r, err := recognize(r)
	if err != nil {
		return nil, err
	}
	return open(r)
}

func recovered(err *error) {
	if p := recover(); p != nil {
		*err = fmt.Errorf("%w: the decoder failed: %v", pcm.ErrFormat, p)
	}
}

// probe reads the start of a source to see what it is, and goes back.
type probe struct {
	r     io.Reader
	s     io.Seeker // nil if it cannot go back
	start int64
	read  []byte // what was read, without s
}

func newProbe(r io.Reader) *probe {
	p := &probe{r: r}
	if s, ok := r.(io.Seeker); ok {
		at, err := s.Seek(0, io.SeekCurrent)
		if err == nil {
			p.s, p.start = s, at
		} else {
			p.r = struct{ io.Reader }{r} // a pipe, for all that it is an *os.File
		}
	}
	return p
}

// Read implements io.Reader.
func (p *probe) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if p.s == nil {
		p.read = append(p.read, b[:n]...)
	}
	return n, err
}

// head returns the next bytes, 16 or the ones there are.
func (p *probe) head() ([]byte, error) {
	b := make([]byte, 16)
	n, err := io.ReadFull(p, b)
	if err == io.EOF || err == io.ErrUnexpectedEOF {
		err = nil
	}
	return b[:n], err
}

// skip goes to off bytes after the start, which is after what was read.
func (p *probe) skip(off int64) (err error) {
	if p.s != nil {
		_, err = p.s.Seek(p.start+off, io.SeekStart)
		return err
	}
	if _, err = io.CopyN(io.Discard, p, off-int64(len(p.read))); err == io.EOF {
		err = nil
	}
	return err
}

// again returns the source from off bytes after the start, which is in what
// was read; with more, what is read of it can be read again.
func (p *probe) again(off int64, more bool) (io.Reader, error) {
	if p.s != nil {
		_, err := p.s.Seek(p.start+off, io.SeekStart)
		return p.r, err
	}
	rest := io.Reader(p)
	if !more {
		rest = p.r
	}
	return io.MultiReader(bytes.NewReader(bytes.Clone(p.read[min(off, int64(len(p.read))):])), rest), nil
}

// maxTag is the largest ID3 tag that is kept in memory to see what is after
// it, when the source cannot go back.
const maxTag = 16 << 20

// recognize returns the constructor of the decoder of r and what to give it:
// r at its start, or what stands for it.
func recognize(r io.Reader) (open func(io.Reader) (pcm.Decoder, error), from io.Reader, err error) {
	p := newProbe(r)
	head, err := p.head()
	if err != nil {
		return nil, nil, err
	}
	if len(head) == 0 {
		return nil, nil, fmt.Errorf("%w: there is no data", pcm.ErrFormat)
	}
	// A tag may be before the data of any codec, though only MP3 reads it.
	tag := int64(id3.Size(head))
	if tag > 0 && (p.s != nil || tag <= maxTag) {
		if err := p.skip(tag); err != nil {
			return nil, nil, err
		}
		if head, err = p.head(); err != nil {
			return nil, nil, err
		}
	} else if tag > 0 {
		head = nil
	}
	has := func(off int, magic string) bool {
		return len(head) >= off && bytes.HasPrefix(head[off:], []byte(magic))
	}
	switch {
	case has(0, "RIFF"), has(0, "RF64"), has(0, "BW64"):
		open = wav.NewDecoder
	case has(0, "fLaC"):
		open = flac.NewDecoder
	case has(0, "OggS"):
		if from, err = p.again(tag, true); err != nil {
			return nil, nil, err
		}
		codec, err := ogg.Identify(from)
		if err != nil {
			return nil, nil, err
		}
		switch codec {
		case ogg.Vorbis:
			open = vorbis.NewDecoder
		case ogg.Opus:
			open = opus.NewDecoder
		default:
			return nil, nil, fmt.Errorf("%w: an Ogg file of %v; convert it to Opus, Vorbis or FLAC", pcm.ErrUnsupported, codec)
		}
	default:
		if openAAC != nil && isAAC(head, has) {
			open = openAAC
			break
		}
		if err := foreign(head, has); err != nil {
			return nil, nil, err
		}
		// It has no magic number: the decoder looks for its frames.
		open, tag = newMP3, 0
	}
	from, err = p.again(tag, false)
	return open, from, err
}

// newMP3 is the last decoder to be tried: if it finds nothing the data is of
// no codec.
func newMP3(r io.Reader) (pcm.Decoder, error) {
	d, err := mp3.NewDecoder(r)
	if errors.Is(err, pcm.ErrFormat) {
		return nil, fmt.Errorf("%w: it is not WAV, FLAC, MP3, Ogg Vorbis or Ogg Opus", pcm.ErrFormat)
	}
	return d, err
}

// isAAC reports whether the data is an MP4 file or ADTS frames.
func isAAC(head []byte, has func(off int, magic string) bool) bool {
	return has(4, "ftyp") || len(head) > 1 && head[0] == 0xff && head[1]&0xf6 == 0xf0
}

const convert = "convert it to Opus, MP3 or FLAC"

// foreign returns the error of data of a format that is known not to be
// decoded, nil for any other.
func foreign(head []byte, has func(off int, magic string) bool) error {
	switch {
	case isAAC(head, has):
		return fmt.Errorf("%w: AAC, or another codec in an MP4 file, which Tela does not decode; %s", pcm.ErrUnsupported, convert)
	case has(0, "\x30\x26\xb2\x75"):
		return fmt.Errorf("%w: Windows Media Audio; %s", pcm.ErrUnsupported, convert)
	case has(0, "FORM") && (has(8, "AIFF") || has(8, "AIFC")):
		return fmt.Errorf("%w: AIFF; %s", pcm.ErrUnsupported, convert)
	case has(0, "\x1a\x45\xdf\xa3"):
		return fmt.Errorf("%w: Matroska or WebM; %s", pcm.ErrUnsupported, convert)
	case has(0, "MThd"):
		return fmt.Errorf("%w: MIDI, which is notes and not sound; render it to a file first", pcm.ErrUnsupported)
	case has(0, "#EXTM3U"), has(0, "[playlist]"):
		return fmt.Errorf("%w: a playlist; open one of the addresses in it", pcm.ErrUnsupported)
	case has(0, "<"):
		return fmt.Errorf("%w: a page or document in HTML or XML, such as the error page of a server; check the address", pcm.ErrFormat)
	}
	return nil
}

// Format is the format of the samples.
func (d *Decoder) Format() Format { return d.d.Format() }

// Tags is what the recording says about itself. A chained Ogg stream has several,
// one after another: they are those of what Read gave last.
func (d *Decoder) Tags() Tags { return d.d.Tags() }

// Duration is how long the whole sound lasts, in seconds; +Inf if it is not
// known: a stream that does not end, or does not say it.
func (d *Decoder) Duration() float64 {
	n := d.d.Length()
	if n < 0 {
		return math.Inf(1)
	}
	return float64(n) / float64(d.Format().Rate)
}

// Read fills samples, whose length is a multiple of the channels, and returns
// how many frames it wrote: fewer than fit only at the end, after which it
// returns 0 and io.EOF, or before an error, which the next call returns.
func (d *Decoder) Read(samples []float32) (frames int, err error) {
	ch := d.Format().Channels
	if len(samples)%ch != 0 {
		return 0, fmt.Errorf("audio: Decoder.Read: %d samples are not whole frames of %d channels", len(samples), ch)
	}
	if err, d.err = d.err, nil; err != nil {
		return 0, err
	}
	for frames*ch < len(samples) {
		n, err := d.read(samples[frames*ch:])
		frames += n
		if err != nil {
			if frames > 0 {
				d.err = err
				return frames, nil
			}
			return 0, err
		}
	}
	return frames, nil
}

// read decodes the next frames, as many as come at once.
func (d *Decoder) read(samples []float32) (frames int, err error) {
	defer recovered(&err)
	return d.d.Read(samples)
}

// Seek goes to a time, from the start, exactly: the next Read gives the
// samples from there. One before the start is the start, and past the end Read
// returns io.EOF. A source that is read once, forward, returns
// [ErrNotSeekable].
func (d *Decoder) Seek(t time.Duration) error {
	return d.seekFrame(d.Format().Frames(max(t, 0)))
}

func (d *Decoder) seekFrame(frame int64) (err error) {
	d.err = nil
	defer recovered(&err)
	return d.d.SeekFrame(frame)
}

// Close closes the source of a decoder made by [Open].
func (d *Decoder) Close() error {
	d.once.Do(func() {
		d.closed = d.closer.Close()
	})
	return d.closed
}
