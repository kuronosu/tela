package mediacodec

import (
	"errors"

	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/planes"
	"github.com/kuronosu/tela/internal/video/sysdec"
)

var mimes = map[media.Codec]string{
	media.H264: "video/avc", media.HEVC: "video/hevc",
	media.VP8: "video/x-vnd.on2.vp8", media.VP9: "video/x-vnd.on2.vp9", media.AV1: "video/av01",
}

// fallbacks are the decoders of software that every device has with Android 10
// or later. The one that the device prefers for a type may not take a stream,
// such as one that is too small for the chip, and tells only at its first
// packets: the NDK does not tell the profiles of a codec, such as that of 10
// bits, before API 36. That of AV1 has another name in the later ones.
var fallbacks = map[media.Codec]string{
	media.H264: "c2.android.avc.decoder", media.HEVC: "c2.android.hevc.decoder",
	media.VP8: "c2.android.vp8.decoder", media.VP9: "c2.android.vp9.decoder",
}

// driver returns the decoders of video of a system.
func driver(sys system) sysdec.Driver {
	return sysdec.Driver{
		AnnexB: true, Sorted: true, Gone: gone,
		Second: func(c media.Codec) bool { return fallbacks[c] != "" },
		Open:   func(s sysdec.Stream) (sysdec.Codec, error) { return openVideo(sys, s) },
	}
}

// video is a sysdec.Codec over a codec, which gives the pictures in the order they
// are shown. Their planes are copied.
type video struct {
	d      device
	stream sysdec.Stream
	ended  bool // it needs a flush before the next packet
	pool   planes.Pool
	layout layout
	known  bool // the layout is of this codec
	// times are those of the packets whose pictures did not come, for sysdec, by those
	// that the codec has, in microseconds.
	times map[int64]int64
}

// openVideo makes the codec that the device prefers for a stream, or that of fallbacks.
func openVideo(sys system, s sysdec.Stream) (sysdec.Codec, error) {
	format := []field{
		{"mime", mimes[s.Codec]}, {"width", int32(s.Width)}, {"height", int32(s.Height)},
		// A packet of a stream that has them half as large as its pictures.
		{"max-input-size", int32(max(s.Width*s.Height*3/4, 256<<10))},
	}
	format = append(format, csd(s)...)
	colors := []int32{flexible}
	if s.BitDepth > 8 {
		// A codec that does not have P010 gives 8 bits.
		colors = []int32{p010, flexible}
	}
	try := func(name string) (d device, err error) {
		for _, c := range colors {
			if d, err = sys.open(name, mimes[s.Codec], append(format[:len(format):len(format)], field{"color-format", c})); err == nil || gone(err) {
				return d, err
			}
		}
		return nil, err
	}
	name := ""
	if s.Second {
		name = fallbacks[s.Codec]
	}
	d, err := try(name)
	if other := fallbacks[s.Codec]; err != nil && !gone(err) && other != name {
		if second, e := try(other); e == nil {
			d, err = second, nil
		}
	}
	if err != nil {
		return nil, err
	}
	return &video{d: d, stream: s, times: map[int64]int64{}}, nil
}

// csd are the parameters as MediaCodec wants them: those of H.265 together, and
// of H.264 the SPS and the PPS apart.
func csd(s sysdec.Stream) []field {
	if len(s.Sets) == 0 {
		return nil // they are in the packets, or it is of another codec
	}
	var first, second []byte
	for _, set := range s.Sets {
		to := &first
		if s.Codec == media.H264 && set[0]&31 != 7 {
			to = &second
		}
		*to = append(append(*to, 0, 0, 0, 1), set...)
	}
	if s.Codec == media.HEVC {
		return []field{{"csd-0", first}}
	}
	return []field{{"csd-0", first}, {"csd-1", second}}
}

func (v *video) Decode(at int64, data []byte) (out []sysdec.Picture, err error) {
	if v.ended {
		if err := v.d.flush(); err != nil {
			return nil, err
		}
		clear(v.times)
		v.ended = false
	}
	us := at / 10
	for {
		if _, taken := v.times[us]; !taken {
			break
		}
		us++
	}
	v.times[us] = at
	err = feed(v.d, us, 0, func(b []byte) (int, bool) { return copy(b, data), len(data) <= len(b) }, func(o output) error { return v.take(&out, o) })
	if err == errEnd { // which nobody told it of
		err = errors.New("it ended before the stream")
	}
	return out, err
}

// block is what the buffer of a codec that does not say the crop may add to a picture. One
// of VP8, VP9 or AV1 that is larger than its key frame by as much has a size of its own.
const block = 64

// take copies the picture of an output.
func (v *video) take(out *[]sysdec.Picture, o output) error {
	if o.format || !v.known {
		v.layout, v.known = v.d.layout(), true
	}
	if o.i < 0 || len(o.b) == 0 || o.flags&flagConfig != 0 {
		return nil
	}
	at, ok := v.packet(o.at)
	if !ok {
		return nil
	}
	p := sysdec.Picture{At: at}
	p.Width, p.Height = v.stream.Width, v.stream.Height
	if w, h := v.layout.size(); v.stream.Codec != media.H264 && v.stream.Codec != media.HEVC && (w >= p.Width+block || h >= p.Height+block) {
		p.Width, p.Height = w, h
	}
	if err := v.layout.picture(&p.Frame, o.b, &v.pool); err != nil {
		return err
	}
	*out = append(*out, p)
	return nil
}

// packet returns the time for sysdec of the packet of a picture, which has its time, or
// one within a millisecond if the codec rounds them. Those before it do not come any
// more.
func (v *video) packet(us int64) (at int64, ok bool) {
	near := int64(1000)
	for t, a := range v.times {
		if off := max(t-us, us-t); off <= near {
			near, at, ok = off, a, true
		}
	}
	for t, a := range v.times {
		if ok && a <= at {
			delete(v.times, t)
		}
	}
	return at, ok
}

func (v *video) Flush() (out []sysdec.Picture, err error) {
	v.ended = true
	err = finish(v.d, func(o output) error { return v.take(&out, o) })
	return out, err
}

// Reset leaves the flush for the next packet.
func (v *video) Reset() error {
	v.ended = true
	return nil
}

func (v *video) Close() { v.d.close() }
