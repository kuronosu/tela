// Package vp8 registers the VP8 decoder of Tela's video (ADR-341):
//
//	import _ "github.com/kuronosu/tela/video/vp8"
//
// after which the player makes a decoder for a VP8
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
// Frames in 4:2:0, 8 bits, studio range and BT.601 (RFC 6386 has no other),
// in the order of the packets (VP8 does not reorder), of the size that the
// last key frame says; a key frame may change it, and the upscaling hint of
// the header is not applied, as libvpx does not. The planes are the
// library's own, at its padded strides and with no copy, until Frame.Done
// gives them back. A stream that starts with an inter frame is an error until
// the first key frame.
//
// Several frames are in flight on several goroutines (the library's Video
// type), so Decode returns the frames that are done and the first of them come
// after a few packets; Flush returns the rest. Reset waits for the frames in
// flight and drops them. The goroutines are half of GOMAXPROCS, at most 4: a
// player decodes while the app draws and the sound plays, and 1080p scales to
// about 2.7x at 4 (measured below), no further for what a screen needs.
// Errors wrap media.ErrFormat (the data is wrong) or media.ErrUnsupported.
//
// # Measured
//
// On an Intel Core i5-10400 (6 cores, 12 threads), linux/amd64, Go 1.27, with
// 150 frames of 1080p at about 5 Mbit/s (ffmpeg, libvpx, mandelbrot source):
//
//	frames per second          asm    noasm
//	GOMAXPROCS=1               132     41
//	GOMAXPROCS=12 (4 threads)  524    176
//
// (the library alone, with 12 threads, 824 with asm; ffmpeg's libvpx-based
// decoder, 221 on one thread and 761 on 12.) A binary that imports the
// package grows by 94 KB (37 KB with noasm) over examples/hello, built with
// -trimpath -ldflags="-s -w", 16.1 MB. The 18 vectors "vp80-00-comprehensive"
// of libvpx decode with the md5 of every frame (TestVectors, from the user's
// cache).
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
