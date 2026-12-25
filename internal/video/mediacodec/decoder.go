// Package mediacodec decodes with the codecs of an Android device, through the
// AMediaCodec of its NDK (ADR-387): H.264, H.265 and AAC, which Tela has no
// decoder for, and VP9 and AV1 where the chip decodes them, before Tela's own.
// Importing it on Android makes it the media.Platform and the codec of package
// aac; elsewhere it is only what its tests need, all but the calls of the NDK.
package mediacodec

import (
	"errors"
	"fmt"
	"time"

	"github.com/kuronosu/tela/internal/video/codec"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/nal"
	"github.com/kuronosu/tela/internal/video/planes"
)

// field is a value of an AMediaFormat: an int32, a string or bytes.
type field struct {
	key   string
	value any
}

// system is the NDK. The tests have one of their own.
type system interface {
	// open makes the decoder of a name, or the one that the device prefers for a
	// MIME type, or fails with errNone, and starts it.
	open(name, mime string, format []field) (device, error)
}

// device is an AMediaCodec that was started, used from one goroutine at a time.
type device interface {
	name() string
	// input returns a buffer for a packet, waiting for one; i is -1 for none.
	input(wait time.Duration) (i int, b []byte, err error)
	queue(i, n int, at int64, flags uint32) error
	// output returns the next output, waiting for it.
	output(wait time.Duration) (output, error)
	release(i int) error
	// layout is that of the pictures, and sound that of the samples: their
	// rate, their channels and their "pcm-encoding".
	layout() layout
	sound() (rate, channels, encoding int)
	flush() error
	close()
}

// output is what a codec gives.
type output struct {
	i     int // the buffer to release, or -1 for none yet
	b     []byte
	at    int64 // microseconds
	flags uint32
	// format is whether the format of the next ones is another.
	format bool
}

const (
	flagConfig = 2 // AMEDIACODEC_BUFFER_FLAG_CODEC_CONFIG
	flagEnd    = 4 // AMEDIACODEC_BUFFER_FLAG_END_OF_STREAM
)

// errNone is that the device has no decoder.
var errNone = errors.New("there is none")

// status is a media_status_t that is not AMEDIA_OK.
type status struct {
	call string
	code int
}

const (
	insufficient = 1100 // AMEDIACODEC_ERROR_INSUFFICIENT_RESOURCE
	reclaimed    = 1101 // AMEDIACODEC_ERROR_RECLAIMED
)

func (e *status) Error() string {
	switch e.code {
	case insufficient:
		return e.call + ": the device has no codec free"
	case reclaimed:
		return e.call + ": the system took the codec for another app"
	}
	return fmt.Sprintf("%s: media_status_t %d", e.call, e.code)
}

// gone reports whether the system took the codec, or has none free: it is to be
// made again, and the packet is not to blame.
func gone(err error) bool {
	var s *status
	return errors.As(err, &s) && (s.code == insufficient || s.code == reclaimed)
}

// limit is how long a codec may do nothing before it is taken for stuck. It is
// a variable for the tests.
var limit = 10 * time.Second

// poll is how long a wait of a codec's for one of its two sides is, before the
// other one is looked at.
const poll = 10 * time.Millisecond

// feed gives a packet to a codec, whose outputs it takes meanwhile, so that it
// has room. fill copies the packet to a buffer and returns its length, or false
// if it does not fit.
func feed(d device, at int64, flags uint32, fill func([]byte) (int, bool), take func(output) error) error {
	start := time.Now()
	for {
		// What is ready first: the codec may have no room for the packet until
		// it gives it out.
		if err := drain(d, 0, take); err != nil {
			return err
		}
		i, b, err := d.input(poll)
		if err != nil {
			return err
		}
		if i >= 0 {
			n, ok := fill(b)
			if !ok {
				// The buffer goes back empty.
				if err := d.queue(i, 0, at, 0); err != nil {
					return err
				}
				return fmt.Errorf("a packet that does not fit in the %d bytes of the codec's buffer", len(b))
			}
			if err := d.queue(i, n, at, flags); err != nil {
				return err
			}
			return drain(d, 0, take)
		}
		if time.Since(start) > limit {
			return errors.New("it does not answer")
		}
	}
}

// errEnd ends a drain at the end of the stream.
var errEnd = errors.New("the end")

// drain takes the outputs that are ready, and waits for the first one.
func drain(d device, wait time.Duration, take func(output) error) error {
	for {
		o, err := d.output(wait)
		if err != nil {
			return err
		}
		wait = 0
		if o.i < 0 && !o.format {
			return nil
		}
		err = take(o)
		if o.i >= 0 {
			if e := d.release(o.i); err == nil {
				err = e
			}
		}
		if err != nil {
			return err
		}
		if o.flags&flagEnd != 0 {
			return errEnd
		}
	}
}

// finish tells a codec of the end and takes the rest. It has to be flushed
// before it takes anything else.
func finish(d device, take func(output) error) error {
	err := feed(d, 0, flagEnd, func([]byte) (int, bool) { return 0, true }, take)
	last := time.Now()
	for err == nil {
		if time.Since(last) > limit {
			return errors.New("it does not answer")
		}
		err = drain(d, poll, func(o output) error { last = time.Now(); return take(o) })
	}
	if err == errEnd {
		return nil
	}
	return err
}

// ---- Video ----

var mimes = map[media.Codec]string{
	media.H264: "video/avc", media.HEVC: "video/hevc", media.VP9: "video/x-vnd.on2.vp9", media.AV1: "video/av01",
}

// fallbacks are the decoders of software that every device has with Android 10
// or later. The one that the device prefers for a type may not take a stream,
// such as one that is too small for the chip, and tells only at its first
// packets.
var fallbacks = map[media.Codec]string{media.H264: "c2.android.avc.decoder", media.HEVC: "c2.android.hevc.decoder"}

// platform is the media.Platform.
type platform struct{ sys system }

// Supports implements media.Platform. It makes a codec: the NDK has nothing else
// that tells whether the size and the profile are those of a decoder.
func (p platform) Supports(t media.Track) error {
	d, err := p.newDecoder(t)
	if err != nil {
		return err
	}
	return d.Close()
}

// New implements media.Platform.
func (p platform) New(t media.Track) (media.Decoder, error) {
	d, err := p.newDecoder(t)
	if err != nil {
		return nil, err
	}
	return d, nil
}

func (p platform) newDecoder(t media.Track) (*decoder, error) {
	mime := mimes[t.Codec]
	if mime == "" {
		return nil, media.ErrPlatform{Why: fmt.Sprintf("this device has no decoder for %v", t.Codec)}
	}
	d := &decoder{sys: p.sys, track: t, mime: mime, key: true, times: map[int64]time.Duration{}}
	d.params = nal.Params{Width: t.Width, Height: t.Height, BitDepth: 8, Chroma: 1}
	switch t.Codec {
	case media.H264, media.HEVC:
		if len(t.CodecPrivate) == 0 {
			return nil, media.ErrPlatform{Why: fmt.Sprintf("the file does not say the parameters of its %v track", t.Codec)}
		}
		var err error
		if d.params, err = nal.Parse(t); err != nil {
			return nil, err
		}
		for _, s := range d.params.Sets {
			d.sets = append(append(d.sets, 0, 0, 0, 1), s...)
		}
	case media.AV1:
		if c := t.CodecPrivate; len(c) >= 4 && c[2]&0x40 != 0 {
			d.params.BitDepth = 10
		}
	}
	if d.params.Chroma != 1 || d.params.BitDepth != 8 && d.params.BitDepth != 10 {
		return nil, media.ErrPlatform{Why: fmt.Sprintf("this device has no decoder for %v but in 4:2:0 of 8 or 10 bits", t.Codec)}
	}
	if d.params.Width <= 0 || d.params.Height <= 0 {
		return nil, media.ErrPlatform{Why: fmt.Sprintf("the file does not say the size of its %v track", t.Codec)}
	}
	if err := d.open(); err != nil && !gone(err) {
		var no media.ErrPlatform
		if errors.As(err, &no) {
			return nil, err
		}
		return nil, media.ErrPlatform{Why: fmt.Sprintf("this device has no decoder for %v of %dx%d in %d bits (%v)",
			t.Codec, d.params.Width, d.params.Height, d.params.BitDepth, err)}
	}
	return d, nil
}

// decoder is a media.Decoder over a codec, which gives the frames in the order
// they are shown. Decode gives it a packet and returns the frames that it has
// ready by then, whose planes it copies.
type decoder struct {
	sys    system
	track  media.Track
	mime   string
	params nal.Params
	sets   []byte // the parameter sets, each after a start code
	soft   bool   // the decoder is the one of fallbacks, for the other failed
	d      device // nil after a failure, until the next key frame
	key    bool   // the next packet has to be a key frame
	// leading is whether the packets may be of pictures from before the key
	// frame that it started at (nal.Skipped).
	leading bool
	dirty   bool // it has packets, or was told of the end: it needs a flush
	closed  bool
	worked  bool // it gave a frame, some time
	losses  codec.Losses
	pool    planes.Pool
	layout  layout
	known   bool // the layout is of this codec
	times   map[int64]time.Duration
	last    time.Duration // of the last packet
	data    []byte
}

// open makes the codec.
func (d *decoder) open() error {
	w, h := d.params.Width, d.params.Height
	format := []field{
		{"mime", d.mime}, {"width", int32(w)}, {"height", int32(h)},
		// A packet of a stream that has them half as large as its pictures.
		{"max-input-size", int32(max(w*h*3/4, 256<<10))},
	}
	if len(d.sets) > 0 {
		format = append(format, d.csd()...)
	}
	colors := []int32{flexible}
	if d.params.BitDepth > 8 {
		// A codec that does not have P010 gives 8 bits.
		colors = []int32{p010, flexible}
	}
	try := func() (err error) {
		name := ""
		if d.soft {
			name = fallbacks[d.track.Codec]
		}
		for _, c := range colors {
			if d.d, err = d.sys.open(name, d.mime, append(format[:len(format):len(format)], field{"color-format", c})); err == nil || gone(err) {
				return err
			}
		}
		return err
	}
	err := try()
	if err != nil && !gone(err) && d.fallBack() {
		if try() == nil {
			err = nil
		}
	}
	if err != nil {
		d.d = nil
		return err
	}
	if v := d.track.Codec; (v == media.VP9 || v == media.AV1) && software(d.d.name()) {
		name := d.d.name()
		d.d.close()
		d.d = nil
		return media.ErrPlatform{Why: fmt.Sprintf("this device has no hardware decoder for %v (%s is of software)", v, name)}
	}
	d.known, d.dirty = false, false
	return nil
}

// fallBack changes to the other decoder, if there is one.
func (d *decoder) fallBack() bool {
	if d.soft || fallbacks[d.track.Codec] == "" {
		return false
	}
	d.soft = true
	return true
}

// csd are the parameters as MediaCodec wants them: those of H.265 together, and
// of H.264 the SPS and the PPS apart.
func (d *decoder) csd() []field {
	if d.track.Codec == media.HEVC {
		return []field{{"csd-0", d.sets}}
	}
	var sps, pps []byte
	for _, s := range d.params.Sets {
		to := &pps
		if s[0]&31 == 7 {
			to = &sps
		}
		*to = append(append(*to, 0, 0, 0, 1), s...)
	}
	return []field{{"csd-0", sps}, {"csd-1", pps}}
}

// offset keeps the times above 0, which is what the codecs expect: the first
// frames of an MP4 may be before it. ExoPlayer has the same.
const offset = 1_000_000_000_000

func (d *decoder) Decode(p media.Packet) ([]media.Frame, error) {
	if d.closed {
		return nil, codec.ErrClosed
	}
	if d.key && !p.Key || len(p.Data) == 0 {
		return nil, nil
	}
	if d.d == nil {
		if err := d.open(); err != nil {
			return d.failure(nil, p.PTS, err)
		}
	}
	switch {
	case p.Key:
		d.leading = d.key
	case d.leading && d.track.Codec == media.HEVC && nal.Skipped(p.Data, d.params.LengthSize):
		return nil, nil
	}
	if d.key && d.dirty {
		if err := d.d.flush(); err != nil {
			return d.failure(nil, p.PTS, err)
		}
		clear(d.times)
	}
	data := p.Data
	if d.sets != nil {
		d.data = d.data[:0]
		if d.key {
			// A flush soon after the start loses those of the format.
			d.data = append(d.data, d.sets...)
		}
		var ok bool
		if d.data, ok = nal.AnnexB(d.data, p.Data, d.params.LengthSize); !ok {
			return d.failure(nil, p.PTS, errors.New("a packet with NAL units that do not add up"))
		}
		data = d.data
	}
	d.key, d.dirty, d.last = false, true, p.PTS
	at := offset + p.PTS.Microseconds()
	d.times[at] = p.PTS
	var frames []media.Frame
	err := feed(d.d, at, 0, func(b []byte) (int, bool) { return copy(b, data), len(data) <= len(b) }, func(o output) error { return d.take(&frames, o) })
	if err == errEnd { // which nobody told it of
		err = errors.New("it ended before the stream")
	}
	if err != nil {
		return d.failure(frames, p.PTS, err)
	}
	return frames, nil
}

// take copies the picture of an output.
func (d *decoder) take(frames *[]media.Frame, o output) error {
	if o.format || !d.known {
		d.layout, d.known = d.d.layout(), true
	}
	if o.i < 0 || len(o.b) == 0 || o.flags&flagConfig != 0 {
		return nil
	}
	pts, ok := d.times[o.at]
	if !ok {
		pts = time.Duration(o.at-offset) * time.Microsecond
	}
	for at, t := range d.times { // of packets that gave nothing too
		if t <= pts {
			delete(d.times, at)
		}
	}
	m := media.Frame{Width: d.params.Width, Height: d.params.Height, Matrix: d.params.Matrix, FullRange: d.params.FullRange, PTS: pts}
	if err := d.layout.picture(&m, o.b, &d.pool); err != nil {
		return err
	}
	d.losses.Frame(pts)
	d.worked = true
	*frames = append(*frames, m)
	return nil
}

func (d *decoder) Flush() ([]media.Frame, error) {
	if d.closed {
		return nil, codec.ErrClosed
	}
	if d.key {
		return nil, nil
	}
	var frames []media.Frame
	d.key = true
	if err := finish(d.d, func(o output) error { return d.take(&frames, o) }); err != nil {
		return d.failure(frames, d.last, err)
	}
	return frames, nil
}

// failure ends the codec, which failed at the packet of a time.
func (d *decoder) failure(frames []media.Frame, at time.Duration, err error) ([]media.Frame, error) {
	d.shut()
	kind := media.ErrFormat
	switch {
	case d.losses.Failed(at, gone(err)) || d.fallBack():
		kind = media.ErrLost
	case !d.worked:
		// The NDK does not tell the profiles of a codec, such as that of 10
		// bits, before API 36: it takes the stream and fails at its packets.
		return frames, media.ErrPlatform{Why: fmt.Sprintf("this device decodes nothing of the %v track of %dx%d in %d bits (%v)",
			d.track.Codec, d.params.Width, d.params.Height, d.params.BitDepth, err)}
	}
	return frames, fmt.Errorf("%w: the %v decoder of this device: %w", kind, d.track.Codec, err)
}

func (d *decoder) shut() {
	if d.d != nil {
		d.d.close()
		d.d = nil
	}
	clear(d.times)
	d.key = true
}

// Reset implements media.Decoder: the next packet flushes the codec.
func (d *decoder) Reset() { d.key = true }

func (d *decoder) Close() error {
	d.shut()
	d.closed = true
	return nil
}
