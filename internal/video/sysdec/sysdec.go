// Package sysdec is what the drivers of the systems' decoders of H.264 and H.265
// have in common (ADR-415), so that a driver only decodes: it reads the parameters
// of a track, gives its packets as the system wants them, puts the frames in the
// order they are shown with their times, and starts again after a failure. Those of
// phones decode VP9 and AV1 with it too, where the chip does (ADR-398).
//
// It imports nothing of a system. The AAC of a system is package aac's.
package sysdec

import (
	"container/heap"
	"errors"
	"fmt"
	"slices"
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
	// Also are the codecs that it has besides H.264 and H.265: VP9 and AV1, whose
	// packets go as they are. Open refuses them where the chip does not decode them,
	// for Tela's decoders are behind.
	Also []media.Codec
	// Second is for a system that takes a stream and tells only at its packets that it
	// does not decode it: whether it has another decoder for a codec, for when the first
	// one fails for good. Open then gets a Stream with Second set. A stream of which
	// nothing was decoded is a media.ErrPlatform there. It is nil elsewhere.
	Second func(media.Codec) bool
	// Gone reports whether an error is that the system took the decoder back, or has
	// none for now: it is asked for again until it is there. It may be nil.
	Gone func(error) bool
}

// Stream is what a decoder is made for.
type Stream struct {
	nal.Params // of the box: the first packet may have others
	Codec      media.Codec
	Box        []byte  // the avcC or hvcC box of the track, and what one of VP9 or AV1 says
	FrameRate  float64 // that of the track, 0 if it does not say
	Second     bool    // the first decoder failed (Driver.Second)
}

// units reports whether the packets of a codec are of NAL units.
func units(c media.Codec) bool { return c == media.H264 || c == media.HEVC }

// Codec is a decoder of the system. It is used by one goroutine at a time, but not
// always the same.
type Codec interface {
	// Decode takes a packet, and returns the pictures that are ready, of any packet.
	// After an error the codec is closed.
	//
	// at is the time of the packet in units of 100 ns, from a start of its own: no
	// other has the same, and they are in the order the pictures are shown, for the
	// systems that sort them (some sort only the times, and give the first of them to
	// the first picture).
	Decode(at int64, data []byte) ([]Picture, error)
	// Flush returns the pictures that are left. Afterwards, as after Reset, the
	// next packet is a key frame, with the parameter sets.
	Flush() ([]Picture, error)
	// Reset drops all that it has.
	Reset() error
	Close()
}

// Picture is what came of the packet of a time: a frame without its PTS, which is known
// here, as are the matrix and the range that an H.264 or H.265 stream says. Those that
// the codec gives are for the rest.
type Picture struct {
	At int64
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
	if !units(t.Codec) && !slices.Contains(p.Also, t.Codec) {
		return nil, media.ErrPlatform{Why: fmt.Sprintf("%s has no decoder for %v", media.Here(), t.Codec)}
	}
	if units(t.Codec) && len(t.CodecPrivate) == 0 {
		return nil, media.ErrPlatform{Why: fmt.Sprintf("the file does not say the parameters of its %v track", t.Codec)}
	}
	params, err := parameters(t)
	if err != nil {
		return nil, err
	}
	d := &decoder{Driver: p.Driver, codec: t.Codec, params: params, from: start, key: true, waiting: map[int64]waiting{},
		file: Stream{Params: params, Codec: t.Codec, Box: t.CodecPrivate, FrameRate: t.FrameRate}}
	switch {
	case params.Chroma != 1 || params.BitDepth != 8 && params.BitDepth != 10:
		return nil, media.ErrPlatform{Why: fmt.Sprintf("%s has no decoder for %v but in 4:2:0 of 8 or 10 bits", media.Here(), t.Codec)}
	case params.Width <= 0 || params.Height <= 0:
		return nil, media.ErrPlatform{Why: fmt.Sprintf("the file does not say the size of its %v track", t.Codec)}
	}
	if err := d.open(); err != nil && !d.gone(err) {
		var no media.ErrPlatform
		if !errors.As(err, &no) {
			no.Why = fmt.Sprintf("%s has no decoder for %v of %dx%d in %d bits (%v)", media.Here(), t.Codec, params.Width, params.Height, params.BitDepth, err)
		}
		return nil, no
	}
	return d, nil
}

// parameters are those that the box of a track says.
func parameters(t media.Track) (nal.Params, error) {
	if units(t.Codec) {
		return nal.Parse(t)
	}
	p := nal.Params{Width: t.Width, Height: t.Height, BitDepth: 8, Chroma: 1}
	if box := t.CodecPrivate; t.Codec == media.AV1 && len(box) >= 4 { // AV1 ISO Media File Format Binding, 2.3
		switch box[2] & 0x60 {
		case 0x60:
			p.BitDepth = 12
		case 0x40:
			p.BitDepth = 10
		}
	}
	return p, nil
}

// decoder is a media.Decoder over a Codec.
//
// A Codec that failed is not used again. The decoder makes another at the next key
// frame, and says whether to go back to the one before (media.ErrLost,
// codec.Losses).
type decoder struct {
	Driver
	codec  media.Codec
	file   Stream     // as the box says
	params nal.Params // of the last packet
	c      Codec      // nil after a failure, until the next key frame
	key    bool       // the next packet has to be a key frame
	// leading is whether the packets may be of pictures from before the key frame
	// that it started at (nal.Skipped).
	leading bool
	closed  bool
	worked  bool // it gave a frame, some time
	losses  codec.Losses
	data    []byte

	last       time.Duration // the Place of the last packet
	from, most int64         // the time of a Place of 0, and the last one there was
	shown      int64         // the time of the last picture
	astray     bool          // the times of the pictures are not theirs any more (show)
	waiting    map[int64]waiting
	ready      pictures
}

// waiting is a packet whose picture did not come.
type waiting struct {
	pts, place time.Duration
	params     nal.Params
}

// gap is what goes between the pictures of a file whose times go back, as the parts of
// an edit do, for those that come after a key frame and are shown before it: 2 s.
const gap = 2e7

// start keeps the times above 0, which is where some systems expect them: the first
// packets of a file may be before it.
const start = 1 << 40

// place returns the time of a packet for the codec.
func (d *decoder) place(p media.Packet) int64 {
	at := int64(p.Place/100) + d.from
	if p.Key && at <= d.most { // a key frame comes after all that is before it in the file
		d.from += d.most + gap - at
		at = d.most + gap
	}
	for {
		if _, taken := d.waiting[at]; !taken {
			break
		}
		at++
	}
	d.most = max(d.most, at)
	return at
}

func (d *decoder) gone(err error) bool { return d.Gone != nil && d.Gone(err) }

func (d *decoder) open() error {
	c, err := d.Open(d.file)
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
	var before []media.Frame
	if p.Key && d.astray {
		var err error
		if before, err = d.Flush(); err != nil {
			return before, err
		}
	}
	d.last = p.Place
	if p.Key {
		if d.key {
			d.params = d.file.Params // the ones it starts with
		}
		if units(d.codec) {
			d.params = d.params.Update(d.codec, p.Data)
		}
		d.leading = d.key
	} else if d.leading && d.codec == media.HEVC && nal.Skipped(p.Data, d.params.LengthSize) {
		return nil, nil
	}
	if d.c == nil {
		if err := d.open(); err != nil {
			return d.failure(before, err)
		}
	}
	data := p.Data
	if d.AnnexB && units(d.codec) {
		d.data = d.data[:0]
		if d.key {
			for _, s := range d.params.Sets {
				d.data = append(append(d.data, 0, 0, 0, 1), s...)
			}
		}
		var ok bool
		if d.data, ok = nal.AnnexB(d.data, p.Data, d.params.LengthSize); !ok {
			return d.failure(before, errors.New("a packet with NAL units that do not add up"))
		}
		data = d.data
	}
	d.key = false
	at := d.place(p)
	d.waiting[at] = waiting{p.PTS, p.Place, d.params}
	pictures, err := d.c.Decode(at, data)
	frames := append(before, d.sort(pictures, d.params.Reorder)...)
	if err != nil {
		return d.failure(frames, err)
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
	pictures, err := d.c.Flush()
	frames := d.sort(pictures, 0)
	clear(d.waiting)
	if d.astray {
		d.shut()
	}
	d.astray, d.shown = false, 0
	if err != nil {
		return d.failure(frames, err)
	}
	return frames, nil
}

// sort returns the frames that are ready, with their times: all the pictures, or, if
// they come out in the order of the packets, all but the last so many.
func (d *decoder) sort(came []Picture, but int) (out []media.Frame) {
	if d.Sorted {
		for _, p := range came {
			out = d.show(out, p)
		}
		return out
	}
	for _, p := range came {
		heap.Push(&d.ready, p)
	}
	for len(d.ready) > but {
		out = d.show(out, heap.Pop(&d.ready).(Picture))
	}
	return out
}

// show appends the frame of a picture.
//
// Times that go back in a system that sorts them are of one that lost the count, as that
// of HEVC of Windows does after some damage, for ever: another one goes on at the next
// key frame.
func (d *decoder) show(out []media.Frame, p Picture) []media.Frame {
	if p.At < d.shown {
		d.astray = d.astray || d.Sorted
	}
	d.shown = p.At
	w, ok := d.waiting[p.At]
	if !ok { // one more of the same packet, or one after its place
		p.Done()
		return out
	}
	for at := range d.waiting { // those before it do not come any more
		if at <= p.At {
			delete(d.waiting, at)
		}
	}
	d.losses.Frame(w.place)
	d.worked = true
	p.PTS, p.FullRange = w.pts, p.FullRange || w.params.FullRange
	if w.params.Matrix != media.MatrixUnspecified {
		p.Matrix = w.params.Matrix
	}
	return append(out, p.Frame)
}

// failure ends the codec, which failed at the last packet.
func (d *decoder) failure(out []media.Frame, err error) ([]media.Frame, error) {
	d.drop()
	d.shut()
	kind := media.ErrFormat
	switch {
	case d.losses.Failed(d.last, d.gone(err)):
		kind = media.ErrLost
	case d.Second == nil:
	case !d.file.Second && d.Second(d.codec):
		d.file.Second, kind = true, media.ErrLost
	case !d.worked:
		return out, media.ErrPlatform{Why: fmt.Sprintf("%s decodes nothing of the %v track of %dx%d in %d bits (%v)",
			media.Here(), d.codec, d.params.Width, d.params.Height, d.params.BitDepth, err)}
	}
	return out, fmt.Errorf("%w: the %v decoder of %s: %w", kind, d.codec, media.Here(), err)
}

// drop forgets the packets whose pictures did not come, and those that wait.
func (d *decoder) drop() {
	clear(d.waiting)
	for i := range d.ready {
		d.ready[i].Done()
	}
	d.ready, d.key = nil, true
	d.from, d.most = start, 0
	d.astray, d.shown = false, 0
}

func (d *decoder) shut() {
	if d.c != nil {
		d.c.Close()
		d.c = nil
	}
}

func (d *decoder) Reset() {
	// One that has nothing is as new.
	if d.astray || d.c != nil && !d.key && d.c.Reset() != nil {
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

// pictures is a heap of them by their time.
type pictures []Picture

func (h pictures) Len() int           { return len(h) }
func (h pictures) Less(i, j int) bool { return h[i].At < h[j].At }
func (h pictures) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *pictures) Push(x any)        { *h = append(*h, x.(Picture)) }
func (h *pictures) Pop() any {
	old := *h
	p := old[len(old)-1]
	old[len(old)-1] = Picture{}
	*h = old[:len(old)-1]
	return p
}
