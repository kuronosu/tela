// Package sysdec is what the drivers of the systems' decoders of video have in common
// (ADR-398, ADR-415), so that a driver only decodes: it reads the parameters of a track,
// gives its packets as the system wants them, puts the frames in the order they are shown
// with their times, and starts again after a failure.
//
// VP8, VP9 and AV1 have no parameter sets and their frames are in order: a driver gets
// the packets of an MP4 of them, whatever the file is, and is made again when a key frame
// has other parameters (Stream).
//
// It imports nothing of a system. The AAC of a system is package aac's.
package sysdec

import (
	"bytes"
	"container/heap"
	"errors"
	"fmt"
	"time"

	"github.com/kuronosu/tela/internal/video/codec"
	"github.com/kuronosu/tela/internal/video/head"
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
	// and a system that needs the sets takes them, or the box, from Stream. It is
	// nothing to VP8, VP9 and AV1.
	AnnexB bool
	// AnyPixels is whether it may decode VP9 and AV1 of other pixels than 4:2:0 in 8 or
	// 10 bits, which is all that Open is asked for without it.
	AnyPixels bool
	// Sorted is whether the pictures come out in the order they are shown. If they
	// come out in that of the packets, they wait here for those that go before.
	Sorted bool
	// FromKey is whether, once it starts at a key frame of H.264 that is no IDR, a picture
	// shown before that one stops it, for it may need others from before. It gets none.
	FromKey bool
	// AnyStart is whether it takes a stream of VP9 that starts at a frame that is no key
	// frame but refers to no other (head.Starts), and leaves out those that lack one.
	AnyStart bool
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
//
// That of H.264 and H.265 is what the file says, for as long as it plays: the packets
// may have others (nal.Params.Update).
//
// That of VP8, VP9 and AV1 is what the key frames say: before one with another size,
// depth, chroma, range or sequence header, the decoder that there is gives what it has
// (Flush), is closed, and Open is asked for another. The first one, which is all that
// tells whether the system plays a file (media.Platform.Supports), is of what the file
// says, which may be little: 4:2:0 in 8 bits, with no Box for AV1. It gets no packet
// if the first key frame says something else. So one that costs much is better made with
// the first packet, or with the Box.
type Stream struct {
	// Params are the size, the depth, the chroma (head.C440 besides those of H.264) and
	// the range, and of VP9 and AV1 the profile, the level and the tier. The Sets,
	// LengthSize, Reorder, Left and Top are of H.264 and H.265 alone.
	//
	// The frames after a key frame of VP9 and AV1 may be smaller or larger than it, and
	// one of AV1 smaller than its stream: the size of a Picture is what the system says
	// that it is, or what head.VP9Sizes does.
	nal.Params
	Codec media.Codec
	// Box is the avcC or hvcC box of the track, as the file has it, or the vpcC or av1C
	// that an MP4 would have, whatever the file is. VP8 has none, and AV1 has none until
	// a key frame if the file does not say it.
	Box    []byte
	Second bool // the first decoder failed (Driver.Second)
}

// Codec is a decoder of the system. It is used by one goroutine at a time, but not
// always the same.
type Codec interface {
	// Decode takes a packet, and returns the pictures that are ready, of any packet.
	// After an error the codec is closed.
	// The first packet, and the next one after Flush and Reset, is a key frame, or what
	// Driver.AnyStart says.
	//
	// at is the time of the packet in units of 100 ns, from a start of its own: no
	// other has the same, and they are in the order the pictures are shown, for the
	// systems that sort them (some sort only the times, and give the first of them to
	// the first picture).
	//
	// data is, for H.264 and H.265, as Driver.AnnexB says. For the others it is that of
	// an MP4: a frame of VP8; one of VP9, or a superframe, of which one is shown; or a
	// temporal unit of AV1, without its delimiter, and with the sequence header at each
	// key frame though the file has it apart. A packet may give no picture, of a
	// frame that others need (head.Shown), and gives one at most.
	Decode(at int64, data []byte) ([]Picture, error)
	// Flush returns the pictures that are left. Afterwards, as after Reset, the
	// packet of H.264 and H.265 comes with the parameter sets.
	Flush() ([]Picture, error)
	// Reset drops all that it has.
	Reset() error
	Close()
}

// Picture is what came of the packet of a time: a frame without its PTS, matrix and
// range, which are known here. Those that the codec gives are for a stream that does not
// say them.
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
	file := Stream{Codec: t.Codec, Box: t.CodecPrivate}
	units := false
	switch t.Codec {
	case media.H264, media.HEVC:
		if len(t.CodecPrivate) == 0 {
			return nil, media.ErrPlatform{Why: fmt.Sprintf("the file does not say the parameters of its %v track", t.Codec)}
		}
		var err error
		if file.Params, err = nal.Parse(t); err != nil {
			return nil, err
		}
		units = true
	case media.VP8, media.VP9, media.AV1:
		file.Params = head.Parse(t)
		file.Box = file.box(t.CodecPrivate, file.sequence())
	default:
		return nil, media.ErrPlatform{Why: fmt.Sprintf("%s has no decoder for %v", media.Here(), t.Codec)}
	}
	d := &decoder{Driver: p.Driver, units: units, file: file, now: file, params: file.Params, from: start, key: true, waiting: map[int64]waiting{}}
	if file.Width <= 0 || file.Height <= 0 {
		return nil, media.ErrPlatform{Why: fmt.Sprintf("the file does not say the size of its %v track", t.Codec)}
	}
	if units {
		d.now.Params, d.now.Box = file.Whole(file.Codec, file.Box)
	}
	if err := d.open(); err != nil && !d.gone(err) {
		var no media.ErrPlatform
		if !errors.As(err, &no) {
			no.Why = fmt.Sprintf("%s has no decoder for %v of %dx%d in %d bits (%v)", media.Here(), t.Codec, file.Width, file.Height, file.BitDepth, err)
		}
		return nil, no
	}
	return d, nil
}

// sequence is the sequence header of the Box of an AV1 stream, nil if it has none.
func (s Stream) sequence() []byte {
	if s.Codec != media.AV1 || len(s.Box) < 4 {
		return nil
	}
	return head.Sequence(s.Box[4:])
}

// box is the Box of a stream of VP8, VP9 or AV1 whose file has another, which it is if
// it says the same. seq is the sequence header of AV1.
func (s Stream) box(file, seq []byte) []byte {
	switch {
	case s.Codec == media.VP8 || s.Codec == media.AV1 && seq == nil:
		return nil
	case s.Codec == media.AV1 && bytes.Equal(seq, Stream{Codec: s.Codec, Box: file}.sequence()):
		return file
	}
	return head.Box(s.Codec, s.Params, file, seq)
}

// decoder is a media.Decoder over a Codec.
//
// A Codec that failed is not used again. The decoder makes another at the next key
// frame, and says whether to go back to the one before (media.ErrLost,
// codec.Losses).
type decoder struct {
	Driver
	units  bool       // the packets are of NAL units: H.264 or H.265
	file   Stream     // what the file says
	now    Stream     // what c is made for: file, if units, but whole (nal.Params.Whole)
	params nal.Params // of the last packet
	c      Codec      // nil after a failure, until the next key frame
	key    bool       // the next packet has to be a key frame
	// leading is whether the packets may be of pictures from before the key frame
	// that it started at (nal.Skipped).
	leading bool
	first   time.Duration // the Place of that key frame
	closed  bool
	second  bool // the first decoder of Driver.Second failed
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
	if !d.units { // their times may be the same, of one that is not shown and the next
		at = max(at, d.most+1)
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
	s := d.now
	s.Second = d.second
	if plain := s.Chroma == 1 && (s.BitDepth == 8 || s.BitDepth == 10); !plain && (d.units || !d.AnyPixels) {
		return media.ErrPlatform{Why: fmt.Sprintf("%s has no decoder for %v but in 4:2:0 of 8 or 10 bits", media.Here(), s.Codec)}
	}
	c, err := d.Open(s)
	if err == nil {
		d.c = c
	}
	return err
}

func (d *decoder) Decode(p media.Packet) ([]media.Frame, error) {
	if d.closed {
		return nil, codec.ErrClosed
	}
	if d.key && !p.Key && !(d.AnyStart && head.Starts(d.file.Codec, p.Data)) || len(p.Data) == 0 {
		return nil, nil
	}
	var before []media.Frame
	if p.Key && d.astray {
		var err error
		if before, err = d.Flush(); err != nil {
			return before, err
		}
	}
	if !d.units {
		p.Place = p.DTS // not every container of theirs says the other
		data, more, err := d.follow(p)
		before, p.Data = append(before, more...), data
		if err != nil {
			return before, err
		}
	}
	d.last = p.Place
	if p.Key && d.units {
		if d.key {
			d.params = d.file.Params // the ones it starts with
		}
		d.params = d.params.Update(d.file.Codec, p.Data)
		p.Data = nal.Whole(d.file.Codec, p.Data, d.params.LengthSize)
		d.leading, d.first = d.key, p.Place
	} else if d.leading && (d.FromKey && d.file.Codec == media.H264 && p.Place < d.first || d.file.Codec == media.HEVC && nal.Skipped(p.Data, d.params.LengthSize)) {
		return nil, nil
	}
	if d.c == nil {
		if err := d.open(); err != nil {
			return d.failure(before, err)
		}
	}
	data := p.Data
	if d.AnnexB && d.units {
		d.data = d.data[:0]
		if d.key {
			for _, s := range d.now.Sets {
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

// follow returns the data of a packet of VP8, VP9 or AV1 for the codec. At a key frame it
// reads the parameters, and ends the codec if it is of others: the frames are those that
// it had.
//
// A header that is damaged is left for the system to find.
func (d *decoder) follow(p media.Packet) (data []byte, before []media.Frame, err error) {
	data = p.Data
	if d.file.Codec == media.AV1 {
		data = head.Undelimited(data)
	}
	if !p.Key {
		return data, nil, nil
	}
	next := d.file
	var seq []byte
	if next.Codec == media.AV1 {
		if seq = head.Sequence(data); seq == nil {
			if d.key { // the one it starts with
				seq = d.file.sequence()
			} else {
				seq = d.now.sequence()
			}
			data = append(bytes.Clone(seq), data...)
		}
	}
	params, ok := head.Key(next.Codec, next.Params, data, seq)
	if !ok {
		return data, nil, nil
	}
	next.Params = params
	next.Box = next.box(d.file.Box, seq)
	if d.c != nil && (params.Width != d.now.Width || params.Height != d.now.Height || !bytes.Equal(next.Box, d.now.Box)) {
		if before, err = d.Flush(); err != nil {
			return nil, before, err
		}
		d.shut()
	}
	d.now, d.params = next, params
	return data, before, nil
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
	if d.units && w.params.Left+w.params.Top > 0 {
		cut(&p.Frame, w.params)
	}
	return append(out, p.Frame)
}

// cut leaves of a whole picture, which is in 4:2:0, the part that p says.
func cut(f *media.Frame, p nal.Params) {
	if f.Width < p.Left+p.Width || f.Height < p.Top+p.Height {
		return
	}
	f.Width, f.Height = p.Width, p.Height
	size := 1
	if f.BitDepth > 8 {
		size = 2
	}
	left, top, w, h := size*p.Left, p.Top, size*p.Width, p.Height
	for i, plane := range f.Planes {
		if i == 1 { // what is cut is odd only of a stream without colors
			left, top, w, h = size*(p.Left/2), top/2, size*((p.Width+1)/2), (h+1)/2
		}
		stride := f.Stride[i]
		for y := range h {
			copy(plane[y*stride:], plane[(y+top)*stride+left:][:w])
		}
	}
}

// failure ends the codec, which failed at the last packet.
func (d *decoder) failure(out []media.Frame, err error) ([]media.Frame, error) {
	d.drop()
	d.shut()
	kind := media.ErrFormat
	// One of VP8, VP9 and AV1 may turn out to be of what the system does not decode, at a
	// key frame. Another try is of no use, and Tela's own decoder may be there (package
	// media).
	never := !d.units && errors.As(err, new(media.ErrPlatform))
	switch {
	case never:
	case d.losses.Failed(d.last, d.gone(err)):
		kind = media.ErrLost
	case d.Second == nil:
	case !d.second && d.Second(d.file.Codec):
		d.second, kind = true, media.ErrLost
	case !d.worked:
		return out, media.ErrPlatform{Why: fmt.Sprintf("%s decodes nothing of the %v track of %dx%d in %d bits (%v)",
			media.Here(), d.file.Codec, d.params.Width, d.params.Height, d.params.BitDepth, err)}
	}
	return out, fmt.Errorf("%w: the %v decoder of %s: %w", kind, d.file.Codec, media.Here(), err)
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
