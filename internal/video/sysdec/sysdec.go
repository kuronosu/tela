// Package sysdec is what the drivers of the systems' decoders of H.264 and H.265
// have in common (ADR-415), so that a driver only decodes: it reads the parameters
// of a track, gives its packets as the system wants them, puts the frames in the
// order they are shown with their times, and starts again after a failure.
//
// It imports nothing of a system. The AAC of a system is package aac's.
package sysdec

import (
	"container/heap"
	"errors"
	"fmt"
	"time"

	"github.com/kuronosu/tela/internal/video/codec"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/nal"
)

// Driver is the decoders of a system.
type Driver struct {
	// Open makes the decoder of a stream, on the goroutine that asks for it. Its
	// error is why there is none: a media.ErrPlatform as it is, which may say what
	// to do about it.
	Open func(Stream) (Codec, error)
	// AnnexB is whether the system wants a start code before each NAL unit, and the
	// parameter sets with the first packet. Without it packets are as in the file,
	// and a system that needs the sets takes them, or the box, from Stream.
	AnnexB bool
	// Sorted is whether the pictures come out in the order they are shown. If they
	// come out in that of the packets, they wait here for those that go before.
	Sorted bool
	// Gone reports whether an error is that the system took the decoder back, or has
	// none for now: it is asked for again until it is there. It may be nil.
	Gone func(error) bool
}

// Stream is what a decoder is made for.
type Stream struct {
	nal.Params
	Codec media.Codec
	Box   []byte // the avcC or hvcC box of the track
}

// Codec is a decoder of the system. It is used by one goroutine at a time, but not
// always the same.
type Codec interface {
	// Decode takes the packet of a number, and returns the pictures that are ready,
	// of any packet. After an error the codec is closed.
	Decode(id int64, data []byte) ([]Picture, error)
	// Flush returns the pictures that are left. Afterwards, as after Reset, the
	// next packet is a key frame, with the parameter sets.
	Flush() ([]Picture, error)
	// Reset drops all that it has.
	Reset() error
	Close()
}

// Picture is what came of the packet of a number: a frame without its time, and
// without its matrix and range, which are those of the stream.
type Picture struct {
	ID int64
	media.Frame
}

// Platform returns the driver as what package media takes.
func (d Driver) Platform() media.Platform { return platform{d} }

type platform struct{ Driver }

// Supports implements media.Platform. It makes a decoder: nothing else tells
// whether the system has one for the size and the profile.
func (p platform) Supports(t media.Track) error {
	d, err := p.New(t)
	if err != nil {
		return err
	}
	return d.Close()
}

// New implements media.Platform.
func (p platform) New(t media.Track) (media.Decoder, error) {
	if t.Codec != media.H264 && t.Codec != media.HEVC {
		return nil, media.ErrPlatform{Why: fmt.Sprintf("this computer has no decoder for %v", t.Codec)}
	}
	if len(t.CodecPrivate) == 0 {
		return nil, media.ErrPlatform{Why: fmt.Sprintf("the file does not say the parameters of its %v track", t.Codec)}
	}
	params, err := nal.Parse(t)
	if err != nil {
		return nil, err
	}
	d := &decoder{Driver: p.Driver, codec: t.Codec, box: t.CodecPrivate, params: params, key: true, waiting: map[int64]waiting{}}
	switch {
	case params.Chroma != 1 || params.BitDepth != 8 && params.BitDepth != 10:
		return nil, media.ErrPlatform{Why: fmt.Sprintf("this computer has no decoder for %v but in 4:2:0 of 8 or 10 bits", t.Codec)}
	case params.Width <= 0 || params.Height <= 0:
		return nil, media.ErrPlatform{Why: fmt.Sprintf("the file does not say the size of its %v track", t.Codec)}
	}
	if err := d.open(); err != nil && !d.gone(err) {
		var no media.ErrPlatform
		if !errors.As(err, &no) {
			no.Why = fmt.Sprintf("this computer has no decoder for %v of %dx%d in %d bits (%v)", t.Codec, params.Width, params.Height, params.BitDepth, err)
		}
		return nil, no
	}
	return d, nil
}

// decoder is a media.Decoder over a Codec.
//
// A Codec that failed is not used again. The decoder makes another at the next key
// frame, and says whether to go back to the one before (media.ErrLost,
// codec.Losses).
type decoder struct {
	Driver
	codec  media.Codec
	box    []byte
	params nal.Params // of the last packet
	c      Codec      // nil after a failure, until the next key frame
	key    bool       // the next packet has to be a key frame
	// leading is whether the packets may be of pictures from before the key frame
	// that it started at (nal.Skipped).
	leading bool
	closed  bool
	losses  codec.Losses
	data    []byte

	last    int64 // the number of the last packet
	waiting map[int64]waiting
	ready   frames
}

// waiting is a packet whose picture did not come.
type waiting struct {
	pts    time.Duration
	params nal.Params
}

func (d *decoder) gone(err error) bool { return d.Gone != nil && d.Gone(err) }

func (d *decoder) open() error {
	c, err := d.Open(Stream{Params: d.params, Codec: d.codec, Box: d.box})
	if err == nil {
		d.c = c
	}
	return err
}

func (d *decoder) Decode(p media.Packet) ([]media.Frame, error) {
	if d.closed {
		return nil, codec.ErrClosed
	}
	if d.key && !p.Key || len(p.Data) == 0 {
		return nil, nil
	}
	if p.Key {
		d.params = d.params.Update(d.codec, p.Data)
		d.leading = d.key
	} else if d.leading && d.codec == media.HEVC && nal.Skipped(p.Data, d.params.LengthSize) {
		return nil, nil
	}
	if d.c == nil {
		if err := d.open(); err != nil {
			return d.failure(nil, p.PTS, err)
		}
	}
	data := p.Data
	if d.AnnexB {
		d.data = d.data[:0]
		if d.key {
			for _, s := range d.params.Sets {
				d.data = append(append(d.data, 0, 0, 0, 1), s...)
			}
		}
		var ok bool
		if d.data, ok = nal.AnnexB(d.data, p.Data, d.params.LengthSize); !ok {
			return d.failure(nil, p.PTS, errors.New("a packet with NAL units that do not add up"))
		}
		data = d.data
	}
	d.key = false
	d.last++
	d.waiting[d.last] = waiting{p.PTS, d.params}
	pictures, err := d.c.Decode(d.last, data)
	frames := d.sort(pictures, d.params.Reorder)
	if err != nil {
		return d.failure(frames, p.PTS, err)
	}
	return frames, nil
}

func (d *decoder) Flush() ([]media.Frame, error) {
	if d.closed {
		return nil, codec.ErrClosed
	}
	if d.key {
		return nil, nil
	}
	d.key = true
	at := d.waiting[d.last].pts
	pictures, err := d.c.Flush()
	frames := d.sort(pictures, 0)
	clear(d.waiting)
	if err != nil {
		return d.failure(frames, at, err)
	}
	return frames, nil
}

// sort gives the pictures their times and returns the frames that are ready, all
// but the last so many if they come out in the order of the packets.
func (d *decoder) sort(pictures []Picture, but int) (out []media.Frame) {
	for _, p := range pictures {
		w, ok := d.waiting[p.ID]
		if !ok { // one shown twice, or before others that were
			p.Done()
			continue
		}
		delete(d.waiting, p.ID)
		p.PTS, p.Matrix, p.FullRange = w.pts, w.params.Matrix, w.params.FullRange
		if d.Sorted {
			out = append(out, p.Frame)
			continue
		}
		heap.Push(&d.ready, p.Frame)
	}
	for len(d.ready) > but {
		out = append(out, heap.Pop(&d.ready).(media.Frame))
	}
	for _, f := range out {
		d.losses.Frame(f.PTS)
		// Those of before that are missing do not come any more.
		for id, w := range d.waiting {
			if w.pts < f.PTS {
				delete(d.waiting, id)
			}
		}
	}
	return out
}

// failure ends the codec, which failed at the packet of a time.
func (d *decoder) failure(out []media.Frame, at time.Duration, err error) ([]media.Frame, error) {
	d.drop()
	d.shut()
	kind := media.ErrFormat
	if d.losses.Failed(at, d.gone(err)) {
		kind = media.ErrLost
	}
	return out, fmt.Errorf("%w: the %v decoder of this computer: %w", kind, d.codec, err)
}

// drop forgets the packets whose pictures did not come, and those that wait.
func (d *decoder) drop() {
	clear(d.waiting)
	for i := range d.ready {
		d.ready[i].Done()
	}
	d.ready, d.key = nil, true
}

func (d *decoder) shut() {
	if d.c != nil {
		d.c.Close()
		d.c = nil
	}
}

func (d *decoder) Reset() {
	// One that has nothing is as new.
	if d.c != nil && !d.key && d.c.Reset() != nil {
		d.shut()
	}
	d.drop()
}

func (d *decoder) Close() error {
	d.drop()
	d.shut()
	d.closed = true
	return nil
}

// frames is a heap of them by their time.
type frames []media.Frame

func (h frames) Len() int           { return len(h) }
func (h frames) Less(i, j int) bool { return h[i].PTS < h[j].PTS }
func (h frames) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *frames) Push(x any)        { *h = append(*h, x.(media.Frame)) }
func (h *frames) Pop() any {
	old := *h
	f := old[len(old)-1]
	old[len(old)-1] = media.Frame{}
	*h = old[:len(old)-1]
	return f
}
