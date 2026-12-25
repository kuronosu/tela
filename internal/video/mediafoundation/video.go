package mediafoundation

import (
	"errors"
	"fmt"

	"github.com/kuronosu/tela/internal/video/head"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/planes"
	"github.com/kuronosu/tela/internal/video/sysdec"
)

// maxVP9 is the largest side of a picture that the decoder of VP9 gives. It takes the
// packets of larger ones, says nothing, and gives none.
const maxVP9 = 16384

// newVideo returns the decoders of video of a system.
func newVideo(open func(sysdec.Stream) (transform, error)) sysdec.Driver {
	return sysdec.Driver{AnnexB: true, Sorted: true, Open: func(s sysdec.Stream) (sysdec.Codec, error) {
		if s.Codec == media.H264 && s.BitDepth != 8 {
			return nil, media.ErrPlatform{Why: fmt.Sprintf("Windows has no decoder for H.264 of %d bits", s.BitDepth)}
		}
		if s.Codec == media.VP9 && max(s.Width, s.Height) > maxVP9 {
			return nil, media.ErrPlatform{Why: fmt.Sprintf("Windows has no decoder for VP9 of more than %d pixels a side", maxVP9)}
		}
		t, err := open(s)
		if err != nil {
			return nil, refusal(s.Codec, err)
		}
		return &video{t: t, stream: s}, nil
	}}
}

// video is a sysdec.Codec.
type video struct {
	t      transform
	stream sysdec.Stream
	pool   planes.Pool
	last   int64 // the time of the last packet
}

func (v *video) Decode(at int64, data []byte) (out []sysdec.Picture, err error) {
	v.last = at
	err = feed(v.t, data, at, v.into(&out))
	if c := v.stream.Codec; err == nil && len(out) == 0 && (c == media.VP8 || c == media.VP9) && head.Shown(c, data) {
		err = errNone
	}
	return out, err
}

func (v *video) Flush() (out []sysdec.Picture, err error) {
	err = finish(v.t, v.into(&out))
	return out, err
}

func (v *video) Reset() error { return v.t.restart() }
func (v *video) Close()       { v.t.close() }

// into returns what copies the pictures to out.
func (v *video) into(out *[]sysdec.Picture) func(output) error {
	return func(o output) error {
		at, err := o.at()
		if err != nil {
			return err
		}
		mem, pitch, top, err := o.lock()
		if err != nil {
			return err
		}
		if at == 0 && v.stream.Codec == media.VP8 {
			// Windows' decoder loses the time of the first picture of a size. It keeps
			// none for later, so that it is of the last packet.
			at = v.last
		}
		p := sysdec.Picture{At: at}
		f := v.t.format()
		if v.stream.Codec == media.H264 {
			// Of a file with a crop at the left or the top, Windows' decoder says where
			// the visible part is, and copies as much from the corner of the picture, with
			// nothing in the rest. What there is is shown, some pixels off.
			f.visible.left, f.visible.top = 0, 0
		}
		raw, shown, err := f.picture(mem, pitch, top, v.crop(f))
		if err != nil {
			return err
		}
		p.Width, p.Height = shown.width, shown.height
		if !raw.Copy(&p.Frame, &v.pool) {
			return errSmall
		}
		*out = append(*out, p)
		return nil
	}
}

// crop is the part to show of pictures whose format does not say it: that of the
// parameters of the file, if it is of pictures of this size.
func (v *video) crop(f format) area {
	p := v.stream.Params
	if w, h := f.width-p.Left-p.Width, f.height-p.Top-p.Height; w >= 0 && h >= 0 && w < 64 && h < 64 {
		return area{p.Left, p.Top, p.Width, p.Height}
	}
	return area{0, 0, f.width, f.height}
}

// errNone is the failure of the decoder of VP8 and VP9, which keeps no picture for later
// and says nothing of a packet that it cannot decode.
var errNone = errors.New("no picture came of a frame")

var errSmall = errors.New("a picture that is larger than its memory")

// picture finds the planes of a picture in its memory, as output.lock returns it, and
// the part of it to show, which is crop if the format does not say it.
func (f format) picture(mem []byte, pitch, top int, crop area) (raw planes.Raw, shown area, err error) {
	if pitch == 0 {
		pitch = f.stride
	}
	size := 1
	if f.depth > 8 {
		size = 2
	}
	if pitch == 0 {
		pitch = f.width * size
	}
	shown = f.visible
	if shown.width <= 0 || shown.height <= 0 {
		shown = crop
	}
	if shown.left < 0 || shown.top < 0 || shown.left+shown.width > f.width || shown.top+shown.height > f.height {
		return raw, shown, errors.New("the visible part of a picture is not in it")
	}
	chroma := top + pitch*f.height
	if pitch < 0 || top < 0 || chroma > len(mem) { // no decoder gives them from the bottom up
		return raw, shown, errSmall
	}
	raw = planes.Raw{Depth: f.depth, Y: mem[top:chroma], U: mem[chroma:], YStride: pitch, UStride: pitch}
	return raw.Crop(shown.left, shown.top), shown, nil
}
