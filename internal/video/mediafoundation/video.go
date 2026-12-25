package mediafoundation

import (
	"errors"
	"fmt"

	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/planes"
	"github.com/kuronosu/tela/internal/video/sysdec"
)

// newVideo returns the decoders of video of a system.
func newVideo(open func(sysdec.Stream) (transform, error)) sysdec.Driver {
	return sysdec.Driver{AnnexB: true, Sorted: true, Open: func(s sysdec.Stream) (sysdec.Codec, error) {
		if s.Codec != media.H264 && s.Codec != media.HEVC {
			return nil, media.ErrPlatform{Why: fmt.Sprintf("this computer has no decoder for %v", s.Codec)}
		}
		if s.Codec == media.H264 && s.BitDepth != 8 {
			return nil, media.ErrPlatform{Why: fmt.Sprintf("Windows has no decoder for H.264 of %d bits", s.BitDepth)}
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
}

func (v *video) Decode(at int64, data []byte) (out []sysdec.Picture, err error) {
	err = feed(v.t, data, at, v.into(&out))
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
