// Package vp8 registers the VP8 decoder of Tela's video:
//
//	import _ "github.com/kuronosu/tela/video/vp8"
//
// after which the player plays VP8 tracks. The package has no API of its own.
//
// The decoder is github.com/gen2brain/vpx (BSD-3-Clause), a port of libvpx in
// pure Go with Go assembly for amd64, arm64 and riscv64; building with
// -tags noasm gives pure Go. It decodes what VP8 has: 4:2:0 in 8 bits,
// studio range, BT.601. See package codecs for the size and the speed.
package vp8

import (
	"fmt"

	"github.com/gen2brain/vpx/vp8"

	"github.com/kuronosu/tela/internal/video/codec"
	"github.com/kuronosu/tela/internal/video/media"
)

func init() { media.Register(media.VP8, New) }

// maxThreads is the most frames in flight.
const maxThreads = 4

// New makes the VP8 decoder of a track. It needs nothing from the track: the
// stream's key frames say the size.
func New(t media.Track) (media.Decoder, error) {
	if t.Codec != media.VP8 {
		return nil, fmt.Errorf("video/vp8: %w: the track is %v", media.ErrUnsupported, t.Codec)
	}
	d := &decoder{}
	d.reset()
	return d, nil
}

type decoder struct {
	v      *vp8.Video
	pts    codec.PTS
	closed bool
}

func (d *decoder) reset() {
	d.v = &vp8.Video{Threads: codec.Threads(maxThreads)}
	d.pts = codec.PTS{}
}

func (d *decoder) Decode(p media.Packet) ([]media.Frame, error) {
	if d.closed {
		return nil, codec.ErrClosed
	}
	d.pts.Push(p.PTS, false)
	pics, err := d.v.Decode(p.Data)
	return d.frames(pics), codec.Wrap("vp8", err, vp8.ErrUnsupported)
}

func (d *decoder) Flush() ([]media.Frame, error) {
	if d.closed {
		return nil, codec.ErrClosed
	}
	pics, err := d.v.Flush()
	return d.frames(pics), codec.Wrap("vp8", err, vp8.ErrUnsupported)
}

// Reset waits for the frames in flight, drops them and starts the stream
// over: the library's decoder has no reset, and a new one costs nothing
// until the first frame.
func (d *decoder) Reset() {
	if d.closed {
		return
	}
	pics, _ := d.v.Flush()
	for _, f := range pics {
		f.Release()
	}
	d.reset()
}

func (d *decoder) Close() error {
	if !d.closed {
		d.Reset()
		d.closed = true
		d.v = nil
	}
	return nil
}

func (d *decoder) frames(pics []*vp8.Frame) []media.Frame {
	if len(pics) == 0 {
		return nil
	}
	out := make([]media.Frame, len(pics))
	for i, f := range pics {
		pts, _ := d.pts.At(f.Seq)
		out[i] = media.Frame{
			Width: f.Width, Height: f.Height,
			Chroma:   media.Chroma420,
			BitDepth: 8,
			Planes:   [3][]byte{f.Y, f.U, f.V},
			Stride:   [3]int{f.YStride, f.UVStride, f.UVStride},
			Matrix:   media.MatrixBT601,
			PTS:      pts,
			Release:  f.Release,
		}
	}
	return out
}
