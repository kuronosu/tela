// Package vp9 registers the VP9 decoder of Tela's video (ADR-341):
//
//	import _ "github.com/kuronosu/tela/video/vp9"
//
// after which the player makes a decoder for a VP9
// track. The package has no API of its own, and no type of the library is in
// it.
//
// The decoder is github.com/gen2brain/vpx (BSD-3-Clause), a port of libvpx in
// pure Go with Go assembly for amd64, arm64 and riscv64; building with
// -tags noasm gives pure Go. The version is pinned at v0.4.1 and checked
// against the test vectors of libvpx (below).
//
// # What it gives
//
// All four profiles: 4:2:0, 4:2:2, 4:4:0 and 4:4:4, in 8, 10 and 12 bits, in
// the studio or the full range, with the matrix of the stream's color space
// (BT.601, BT.709, BT.2020; SMPTE 170M and 240M as BT.601; sRGB, which is RGB
// in 4:4:4, and the unknown as MatrixUnspecified). Frames have the size of the
// decoded frame, and it changes with the frames that resize (the reference
// frames are scaled by the decoder); the "render size" of the header is an
// aspect hint that libvpx does not apply either, and a player takes the
// display size from the container. A hidden frame, a frame shown twice and a
// superframe are as the stream says. The planes are the library's, with no
// copy, until Frame.Done gives them back; above 8 bits the samples are 16 bits,
// native endian.
//
// The frames come out of Decode as they are decoded (Flush has none to
// return). The goroutines of a frame (its tile columns and rows) are half of
// GOMAXPROCS, at most 4: a player decodes while the app draws and the sound
// plays, and 1080p with 4 tile columns scales to 2.4x at 4 goroutines and no
// further (measured below). An error leaves the decoder waiting for the next
// key frame; errors wrap media.ErrFormat (the data is wrong) or
// media.ErrUnsupported.
//
// # Measured
//
// On an Intel Core i5-10400 (6 cores, 12 threads), linux/amd64, Go 1.27, with
// 150 frames of 1080p at about 5 Mbit/s with 4 tile columns (ffmpeg, libvpx,
// mandelbrot source):
//
//	frames per second          asm    noasm
//	GOMAXPROCS=1                73     29
//	GOMAXPROCS=12 (4 threads)  175     80
//
// (the library alone, with 12 threads, 184 with asm; ffmpeg's decoder, 170 on
// one thread and 527 on 12.) A binary that imports the package grows by
// 135 KB (61 KB with noasm) over examples/hello, built with -trimpath
// -ldflags="-s -w", 16.1 MB. 24 vectors of libvpx decode with the md5 of every
// frame (TestVectors, from the user's cache): sizes from 8x8 to 1080p and odd
// ones, the extreme quantizers, 4x4 tiles, intra-only frames, a frame shown
// again, big superframes, reference scaling (largescaling, the resize ones,
// the stream of 3 spatial layers), 4:2:2, 4:4:0 and 4:4:4, and 10 and 12 bits.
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
