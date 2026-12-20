// Package av1 registers the AV1 decoder of Tela's video (ADR-341):
//
//	import _ "github.com/kuronosu/tela/video/av1"
//
// after which the player makes a decoder for an AV1
// track. The package has no API of its own, and no type of the library is in
// it.
//
// The decoder is github.com/gen2brain/gav1d (BSD-2-Clause), a port of dav1d in
// pure Go with Go assembly for amd64, arm64 and riscv64; building with
// -tags noasm gives pure Go. The version is pinned at v0.4.1 and checked
// against the test vectors of libaom (below).
//
// # What it gives
//
// 4:2:0, 4:2:2, 4:4:4 and monochrome (no chroma planes), in 8, 10 and 12 bits,
// in the studio or the full range, with the matrix of the sequence header's
// CICP matrix coefficients (BT.709; BT.470 BG, BT.601 and SMPTE 240M as BT.601;
// BT.2020; identity, which is RGB, and the unspecified as MatrixUnspecified).
// Film grain is applied. The frames have the size of the decoded frame (after
// the super-resolution); the "render size" is a hint that dav1d does not apply
// either, and a player takes the display size from the container. The planes
// are the library's, with no copy, until Frame.Done gives them back; above 8
// bits the samples are 16 bits, native endian.
//
// The track's CodecPrivate (an av1C record, in a Matroska or MP4 file) carries
// the sequence header: when the first key frame has none, the decoder gives
// it to the library before it, and again after a Reset, which makes the
// library forget it. A stream of spatial layers (L2T1 and the like)
// gives the highest layer of each temporal unit, as libaom does; the lower
// layers are dropped, and the operating point is the first of the stream.
//
// Frames are decoded in flight on several goroutines (the library's
// FrameThreads), so the first frames come out of Decode after a few packets,
// as many as are in flight, and Flush returns the rest; Reset drops them. The
// goroutines of the tiles of a frame are half of GOMAXPROCS, at most 8, and
// the frames in flight about the square root of that, as the library's own
// default: 1080p with 4 tile columns scales to 3.8x at 4 tile threads with 3
// frames in flight and no further (measured below). Errors wrap
// media.ErrFormat (the data is wrong) or media.ErrUnsupported.
//
// # Measured
//
// On an Intel Core i5-10400 (6 cores, 12 threads), linux/amd64, Go 1.27, with
// 150 frames of 1080p at about 5 Mbit/s with 4 tile columns (ffmpeg, libaom,
// mandelbrot source):
//
//	frames per second          asm    noasm
//	GOMAXPROCS=1                52      8
//	GOMAXPROCS=12 (6 threads)  192     29
//
// (the library alone, with 4 tile threads and 3 frames in flight, 197 with
// asm; ffmpeg with libdav1d, 101 on one thread and 373 on 12.) The pure Go
// build is 6 times slower than the assembly on one thread: with -tags noasm
// 1080p AV1 plays in real time only on several cores. A binary that imports the
// package grows by 647 KB (369 KB with noasm) over examples/hello, built with
// -trimpath -ldflags="-s -w", 16.1 MB. 23 vectors of libaom decode with the md5
// of every frame (TestVectors, from the user's cache): the extreme quantizers
// in 8 and 10 bits, sizes from 16x16 to 226x226, intra only, frame size changes
// with scaled references (sizeup, sizedown), motion vectors, scalable streams
// of 2 spatial and 2 temporal layers, film grain in 8 and 10 bits and
// monochrome.
package av1

import (
	"fmt"

	"github.com/gen2brain/gav1d/av1"

	"github.com/kuronosu/tela/internal/video/codec"
	"github.com/kuronosu/tela/internal/video/media"
)

func init() { media.Register(media.AV1, New) }

// maxThreads bounds the goroutines of the tiles of a frame and the frames in
// flight.
const maxThreads = 8

// New makes the AV1 decoder of a track. The track's CodecPrivate, an av1C
// record, carries the sequence header; the decoder gives it to the library
// before the first key frame that lacks one, as an MP4 may leave it out, and
// before the first after each Reset.
func New(t media.Track) (media.Decoder, error) {
	if t.Codec != media.AV1 {
		return nil, fmt.Errorf("video/av1: %w: the track is %v", media.ErrUnsupported, t.Codec)
	}
	n := codec.Threads(maxThreads)
	d := &decoder{d: av1.Decoder{Threads: n, FrameThreads: frameThreads(n)}}
	d.depth = max(d.d.FrameThreads, 1)
	if len(t.CodecPrivate) > 4 && t.CodecPrivate[0] == 0x81 { // marker and version of av1C
		d.config = t.CodecPrivate[4:]
		d.sendConfig = true
	}
	return d, nil
}

// frameThreads is how many frames decode at once for n threads: about the
// square root, as the library's own default, because the threads of the
// tiles of a frame and those of the frames multiply.
func frameThreads(n int) int {
	f := 1
	for f*f < n {
		f++
	}
	return f
}

type decoder struct {
	d      av1.Decoder
	depth  int // the frames sent whose picture is not taken yet, at most
	queued int
	config []byte // the sequence header of the av1C
	// sendConfig is whether the next key frame needs config before it when
	// it has no sequence header of its own: the first one, and the first
	// after a Reset, whose Flush drops the library's.
	sendConfig bool
	pts        codec.PTS // the flag is whether the unit has a spatial layer above the first
	// held is the last picture of a unit with spatial layers, until the next
	// picture says it is the highest of its unit.
	held    *media.Frame
	heldSeq int
	closed  bool
}

func (d *decoder) Decode(p media.Packet) ([]media.Frame, error) {
	if d.closed {
		return nil, codec.ErrClosed
	}
	data := p.Data
	if len(data) == 0 {
		return nil, fmt.Errorf("video/av1: %w: an empty packet", media.ErrFormat)
	}
	if d.sendConfig && p.Key {
		if !hasSequenceHeader(data) {
			data = append(append([]byte(nil), d.config...), data...)
		}
		d.sendConfig = false
	}
	layers := spatialLayers(data)
	d.pts.Push(p.PTS, layers > 1)
	d.queued += layers
	if err := d.d.Send(data); err != nil {
		// The send has not queued a picture; the frames in flight are still
		// good and come with Flush or the next calls.
		d.queued -= layers
		return nil, codec.Wrap("av1", err, av1.ErrFrameTooLarge)
	}
	return d.take(d.depth)
}

// take receives pictures while more than keep are in flight, or all of them
// for a negative keep.
func (d *decoder) take(keep int) ([]media.Frame, error) {
	var out []media.Frame
	for d.queued > keep {
		pic, err := d.d.Receive()
		if pic == nil {
			if err != nil { // a frame that failed to decode
				d.queued--
				return out, codec.Wrap("av1", err, av1.ErrFrameTooLarge)
			}
			d.queued = 0 // nothing is queued: a unit that shows no picture
			break
		}
		d.queued = max(d.queued-1, 0)
		out = d.add(out, pic)
		if err != nil {
			return out, codec.Wrap("av1", err, av1.ErrFrameTooLarge)
		}
	}
	return out, nil
}

func (d *decoder) Flush() ([]media.Frame, error) {
	if d.closed {
		return nil, codec.ErrClosed
	}
	out, err := d.take(-1)
	if d.held != nil {
		out = append(out, *d.held)
		d.held = nil
	}
	return out, err
}

// add appends the frame of a picture to out. A stream with spatial layers
// gives a picture per layer in each unit; a player shows the highest, as
// libaom does, so the pictures of such a unit wait until the next one
// shows whether they are the last.
func (d *decoder) add(out []media.Frame, pic *av1.Picture) []media.Frame {
	f, layered := d.frame(pic)
	if d.held != nil {
		if d.heldSeq == pic.Seq {
			d.held.Done() // a lower layer of the same unit
		} else {
			out = append(out, *d.held)
		}
		d.held = nil
	}
	if layered {
		d.held, d.heldSeq = &f, pic.Seq
		return out
	}
	return append(out, f)
}

func (d *decoder) Reset() {
	if d.closed {
		return
	}
	d.d.Flush()
	if d.held != nil {
		d.held.Done()
		d.held = nil
	}
	d.queued = 0
	d.pts.Reset()
	d.sendConfig = d.config != nil
}

func (d *decoder) Close() error {
	d.Reset()
	d.closed = true
	return nil
}

func (d *decoder) frame(p *av1.Picture) (media.Frame, bool) {
	pts, layered := d.pts.At(p.Seq)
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
	case av1.LayoutI400:
		f.Chroma = media.ChromaMono
		f.Planes[1], f.Planes[2] = nil, nil
		f.Stride[1], f.Stride[2] = 0, 0
	case av1.LayoutI422:
		f.Chroma = media.Chroma422
	case av1.LayoutI444:
		f.Chroma = media.Chroma444
	default:
		f.Chroma = media.Chroma420
	}
	// The matrix coefficients of ITU-T H.273. 0 (identity, RGB), 2
	// (unspecified) and the rest stay unspecified.
	switch p.MatrixCoeffs {
	case 1:
		f.Matrix = media.MatrixBT709
	case 5, 6, 7: // BT.470 BG, BT.601, SMPTE 240M
		f.Matrix = media.MatrixBT601
	case 9, 10:
		f.Matrix = media.MatrixBT2020
	}
	return f, layered
}

// hasSequenceHeader is whether the temporal unit has a sequence header OBU.
// It says true for data it cannot walk, to leave the error to the decoder.
func hasSequenceHeader(data []byte) bool {
	for len(data) > 0 {
		h := data[0]
		typ := h >> 3 & 15
		n := 1
		if h&4 != 0 { // extension
			n++
		}
		if h&2 == 0 { // no size: the OBU takes the rest
			return typ == 1
		}
		size, shift := 0, 0
		for {
			if n >= len(data) || shift > 28 {
				return true
			}
			b := data[n]
			n++
			size |= int(b&0x7f) << shift
			shift += 7
			if b&0x80 == 0 {
				break
			}
		}
		if typ == 1 {
			return true
		}
		if size > len(data)-n {
			return true
		}
		data = data[n+size:]
	}
	return false
}

// spatialLayers is the number of spatial layers of a temporal unit, the
// highest spatial_id of the extension headers of its OBUs plus one.
func spatialLayers(data []byte) int {
	layers := 1
	for len(data) > 0 {
		h := data[0]
		n := 1
		if h&4 != 0 { // extension: temporal_id (3), spatial_id (2)
			if len(data) < 2 {
				return layers
			}
			layers = max(layers, int(data[1]>>3&3)+1)
			n++
		}
		if h&2 == 0 {
			return layers
		}
		size, shift := 0, 0
		for {
			if n >= len(data) || shift > 28 {
				return layers
			}
			b := data[n]
			n++
			size |= int(b&0x7f) << shift
			shift += 7
			if b&0x80 == 0 {
				break
			}
		}
		if size > len(data)-n {
			return layers
		}
		data = data[n+size:]
	}
	return layers
}
