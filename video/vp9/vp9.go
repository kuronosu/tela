// Package vp9 registers the VP9 decoder of Tela's video:
//
//	import _ "github.com/kuronosu/tela/video/vp9"
//
// after which the player plays VP9 tracks. The package has no API of its own.
//
// The decoder is github.com/gen2brain/vpx (BSD-3-Clause), a port of libvpx in
// pure Go with Go assembly for amd64, arm64 and riscv64; building with
// -tags noasm gives pure Go. It decodes all four profiles: 4:2:0, 4:2:2,
// 4:4:0 and 4:4:4, in 8, 10 and 12 bits, in the studio or the full range,
// with BT.601, BT.709 or BT.2020 colors. A stream in sRGB decodes, but shows
// wrong colors. See package codecs for the size and the speed.
package vp9

import (
	"fmt"

	"github.com/gen2brain/vpx/vp9"

	"github.com/kuronosu/tela/internal/video/codec"
	"github.com/kuronosu/tela/internal/video/media"
)

func init() { media.Register(media.VP9, New) }

// maxThreads is the most goroutines that decode one frame.
const maxThreads = 4

// New makes the VP9 decoder of a track. It needs nothing from the track (its
// vpcC says what the first frame says too).
func New(t media.Track) (media.Decoder, error) {
	if t.Codec != media.VP9 {
		return nil, fmt.Errorf("video/vp9: %w: the track is %v", media.ErrUnsupported, t.Codec)
	}
	return &decoder{d: vp9.Decoder{Threads: codec.Threads(maxThreads)}}, nil
}

type decoder struct {
	d      vp9.Decoder
	pts    codec.PTS
	closed bool
}

func (d *decoder) Decode(p media.Packet) ([]media.Frame, error) {
	if d.closed {
		return nil, codec.ErrClosed
	}
	d.pts.Push(p.PTS, false)
	if err := d.d.Send(p.Data); err != nil {
		return nil, codec.Wrap("vp9", err, vp9.ErrUnsupported)
	}
	var out []media.Frame
	for {
		pic, _ := d.d.Receive()
		if pic == nil {
			return out, nil
		}
		out = append(out, d.frame(pic))
	}
}

// Flush returns nothing: a VP9 frame is shown when it is decoded.
func (d *decoder) Flush() ([]media.Frame, error) {
	if d.closed {
		return nil, codec.ErrClosed
	}
	return nil, nil
}

func (d *decoder) Reset() {
	if !d.closed {
		d.d.Flush()
		d.pts.Reset()
	}
}

func (d *decoder) Close() error {
	d.Reset()
	d.closed = true
	return nil
}

func (d *decoder) frame(p *vp9.Picture) media.Frame {
	pts, _ := d.pts.At(p.Seq)
	f := media.Frame{
		Width: p.Width, Height: p.Height,
		BitDepth:  p.BitDepth,
		Planes:    p.Data,
		Stride:    p.Stride,
		FullRange: p.FullRange,
		PTS:       pts,
		Release:   p.Release,
	}
	switch p.Layout {
	case 422:
		f.Chroma = media.Chroma422
	case 440:
		f.Chroma = media.Chroma440
	case 444:
		f.Chroma = media.Chroma444
	default:
		f.Chroma = media.Chroma420
	}
	switch p.ColorSpace {
	case vp9.ColorSpaceBT601, vp9.ColorSpaceSMPTE170, vp9.ColorSpaceSMPTE240:
		f.Matrix = media.MatrixBT601
	case vp9.ColorSpaceBT709:
		f.Matrix = media.MatrixBT709
	case vp9.ColorSpaceBT2020:
		f.Matrix = media.MatrixBT2020
	}
	return f
}
