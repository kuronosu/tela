// Package convert makes a media.Frame of a picture as the system of a computer
// gives it: NV12, YUYV, UYVY or I420, or a JPEG file, in memory of the system's
// that it wants back at once, and an image of one in RGB. The drivers of cameras
// share it (ADR-409).
//
// This runs for every frame, so what is only moved is moved 8 bytes at a time and
// into memory that is used again: a [Pool]'s.
package convert

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"sync"

	"github.com/kuronosu/tela/internal/orient"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/planes"
)

// Format is how the samples of a picture are in memory.
type Format uint8

// The formats, from the cheapest to convert to the dearest.
const (
	I420  Format = iota // Y, Cb and Cr apart, 4:2:0
	NV12                // Y, and Cb and Cr in pairs, 4:2:0
	YUYV                // Y Cb Y Cr, 4:2:2; YUY2 in Windows, yuvs in macOS
	UYVY                // Cb Y Cr Y, 4:2:2; 2vuy in macOS
	RGBx                // R G B and a byte of nothing: of Pool.RGBA, not of Frame
	BGRx                // B G R and a byte of nothing, as RGBx
	BGR                 // B G R, as RGBx; RGB24 in Windows
	MJPEG               // a JPEG file for each picture
	H264                // of a Mode only: the system decodes it
)

func (f Format) String() string {
	switch f {
	case I420:
		return "I420"
	case NV12:
		return "NV12"
	case YUYV:
		return "YUYV"
	case UYVY:
		return "UYVY"
	case RGBx:
		return "RGBx"
	case BGRx:
		return "BGRx"
	case BGR:
		return "BGR"
	case MJPEG:
		return "MJPEG"
	case H264:
		return "H264"
	}
	return "unknown"
}

// RGB tells whether the pictures are for Pool.RGBA, and not for Frame.
func (f Format) RGB() bool { return f == RGBx || f == BGRx || f == BGR }

// pixel is the bytes of a pixel in RGB.
func (f Format) pixel() int {
	if f == BGR {
		return 3
	}
	return 4
}

// Picture is a picture in the memory of the system.
type Picture struct {
	Format        Format
	Width, Height int
	// Planes are those of the format, and Stride the bytes from a row of each to
	// the next. MJPEG has the file in the first, and no stride. The formats of one
	// plane may have a negative one: then the first row in memory is the last of the
	// picture.
	Planes [3][]byte
	Stride [3]int
	// Matrix and FullRange are those of the samples. MJPEG has always JPEG's:
	// BT.601 in its full range.
	Matrix    media.Matrix
	FullRange bool
	// Turn makes the picture upright, if the sensor is not in its place.
	Turn orient.Turn
}

// SetPlanes finds the planes in mem, where they follow each other without a gap
// and the first has rows of stride bytes, 0 for rows without padding.
func (p *Picture) SetPlanes(mem []byte, stride int) {
	p.Planes, p.Stride = [3][]byte{mem}, [3]int{stride}
	if stride == 0 && (p.Format == YUYV || p.Format == UYVY) {
		p.Stride[0] = 2 * ((p.Width + 1) &^ 1)
	} else if stride == 0 && p.Format.RGB() {
		p.Stride[0] = p.Format.pixel() * p.Width
	} else if stride == 0 {
		p.Stride[0] = p.Width
	}
	next := func(i, stride, h int) {
		n := max(0, min(len(mem), p.Stride[i-1]*h))
		p.Planes[i-1], mem = mem[:n], mem[n:]
		p.Planes[i], p.Stride[i] = mem, stride
	}
	switch p.Format {
	case NV12:
		next(1, p.Stride[0], p.Height)
	case I420:
		next(1, (p.Stride[0]+1)/2, p.Height)
		next(2, p.Stride[1], (p.Height+1)/2)
	}
}

// errShort is a picture that ends before its last sample, as one that was cut
// on its way.
var errShort = errors.New("the picture is cut")

// spare is how many buffers a Pool keeps for its next frames: those that the
// screen, a reader and the last picture hold.
const spare = 4

// Pool is the memory of the frames of a stream. Its zero value is ready, and it is
// safe from any goroutine.
type Pool struct {
	mu     sync.Mutex
	free   []*buffer
	turned planes.Pool
}

// buffer is the memory of a frame. Its release is made once, so that a frame
// allocates nothing.
type buffer struct {
	mem     []byte
	release func()
}

func (p *Pool) get(n int) *buffer {
	p.mu.Lock()
	defer p.mu.Unlock()
	if k := len(p.free) - 1; k >= 0 {
		b := p.free[k]
		p.free = p.free[:k]
		if len(b.mem) == n {
			return b
		}
		p.free = nil // of another size
	}
	b := &buffer{mem: make([]byte, n)}
	b.release = func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if len(p.free) < spare {
			p.free = append(p.free, b)
		}
	}
	return b
}

// Frame returns p in memory of its own, which its Release gives back to the pool:
// nothing of p is read after it. A picture that is cut is an error.
func (pool *Pool) Frame(p *Picture) (media.Frame, error) {
	m, err := pool.frame(p)
	if err == nil {
		planes.Turn(&m, p.Turn, &pool.turned)
	}
	return m, err
}

func (pool *Pool) frame(p *Picture) (media.Frame, error) {
	if p.Format == MJPEG {
		return decode(p)
	}
	w, h := p.Width, p.Height
	if w <= 0 || h <= 0 {
		return media.Frame{}, fmt.Errorf("a picture of %dx%d", w, h)
	}
	m := media.Frame{Width: w, Height: h, BitDepth: 8, Matrix: p.Matrix, FullRange: p.FullRange}
	cw, ch := (w+1)/2, h
	src := [3]struct{ w, h int }{{4 * cw, h}} // the bytes of a row, and the rows
	switch p.Format {
	case NV12:
		ch = (h + 1) / 2
		src[0].w, src[1].w, src[1].h = w, 2*cw, ch
	case I420:
		ch = (h + 1) / 2
		src[0].w, src[1].w, src[1].h = w, cw, ch
		src[2] = src[1]
	case YUYV, UYVY:
		m.Chroma = media.Chroma422
	default:
		return m, fmt.Errorf("pictures of the format %d", p.Format)
	}
	stride, top := p.Stride, 0 // the first row of a packed format
	if stride[0] < 0 && m.Chroma == media.Chroma422 {
		stride[0] = -stride[0]
		top = stride[0] * (h - 1)
	}
	for i, s := range src {
		if s.h > 0 && (stride[i] < s.w || len(p.Planes[i]) < stride[i]*(s.h-1)+s.w) {
			return m, errShort
		}
	}
	b := pool.get(w*h + 2*cw*ch)
	y, u, v := b.mem[:w*h], b.mem[w*h:][:cw*ch], b.mem[w*h+cw*ch:]
	switch p.Format {
	case NV12:
		rows(y, p.Planes[0], w, p.Stride[0], h)
		for r := range ch {
			planes.Split(u[r*cw:][:cw], v[r*cw:][:cw], p.Planes[1][r*p.Stride[1]:])
		}
	case I420:
		rows(y, p.Planes[0], w, p.Stride[0], h)
		rows(u, p.Planes[1], cw, p.Stride[1], ch)
		rows(v, p.Planes[2], cw, p.Stride[2], ch)
	default:
		for r := range h {
			unpack(y[r*w:][:w], u[r*cw:][:cw], v[r*cw:][:cw], p.Planes[0][top+r*p.Stride[0]:][:4*cw], p.Format == UYVY)
		}
	}
	m.Planes, m.Stride = [3][]byte{y, u, v}, [3]int{w, cw, cw}
	m.Release = b.release
	return m, nil
}

// RGBA returns p, which is in RGB, as opaque pixels in memory of its own, which
// release gives back to the pool: nothing of p is read after it. A picture that is cut
// is an error.
func (pool *Pool) RGBA(p *Picture) (img *image.RGBA, release func(), err error) {
	w, h, stride, top := p.Width, p.Height, p.Stride[0], 0
	if w <= 0 || h <= 0 || !p.Format.RGB() {
		return nil, nil, fmt.Errorf("a picture of %dx%d of the format %v", w, h, p.Format)
	}
	if stride < 0 {
		stride = -stride
		top = stride * (h - 1)
	}
	src, n := p.Planes[0], p.Format.pixel()*w
	if stride < n || len(src) < stride*(h-1)+n {
		return nil, nil, errShort
	}
	b := pool.get(4 * w * h)
	for r := range h {
		dst, row := b.mem[4*w*r:][:4*w], src[top+r*p.Stride[0]:][:n]
		if p.Format == BGR {
			expand(dst, row)
		} else {
			opaque(dst, row, p.Format == BGRx)
		}
	}
	if p.Turn != (orient.Turn{}) {
		upright := pool.get(4 * w * h)
		tw, th := p.Turn.Size(w, h)
		p.Turn.Copy(upright.mem, 4*tw, b.mem, 4*w, w, h, 4)
		b.release()
		b, w, h = upright, tw, th
	}
	return &image.RGBA{Pix: b.mem, Stride: 4 * w, Rect: image.Rect(0, 0, w, h)}, b.release, nil
}

// expand copies a row of BGR.
func expand(dst, src []byte) {
	for len(src) >= 3 && len(dst) >= 4 {
		dst[0], dst[1], dst[2], dst[3] = src[2], src[1], src[0], 0xff
		dst, src = dst[4:], src[3:]
	}
}

// opaque copies a row of pixels, and changes its blue for its red if swap is set.
func opaque(dst, src []byte, swap bool) {
	const (
		alpha = 0xff000000ff000000
		green = 0x0000ff000000ff00
		low   = 0x000000ff000000ff
	)
	n := len(src) / 8
	for i := range n {
		a := binary.LittleEndian.Uint64(src[8*i : 8*i+8])
		if swap {
			a = a&green | a>>16&low | a&low<<16
		}
		binary.LittleEndian.PutUint64(dst[8*i:8*i+8], a|alpha)
	}
	if s := src[8*n:]; len(s) == 4 { // an odd width
		d := dst[8*n:][:4]
		d[0], d[1], d[2], d[3] = s[0], s[1], s[2], 0xff
		if swap {
			d[0], d[2] = d[2], d[0]
		}
	}
}

// rows copies h rows of w bytes, which are together in dst.
func rows(dst, src []byte, w, stride, h int) {
	if stride == w {
		copy(dst[:w*h], src)
		return
	}
	for r := range h {
		copy(dst[r*w:][:w], src[r*stride:])
	}
}

// unpack takes a row of Y Cb Y Cr apart, or of Cb Y Cr Y.
func unpack(y, u, v, src []byte, chromaFirst bool) {
	const (
		lanes = 0x00ff00ff00ff00ff
		pairs = 0x0000ffff0000ffff
		ends  = 0x000000ff000000ff
	)
	n := min(len(u)/2, len(y)/4)
	for i := range n {
		// The slices with both ends spare a check each, and the constant shifts two
		// instructions.
		a := binary.LittleEndian.Uint64(src[8*i : 8*i+8])
		if chromaFirst {
			a = a>>8&lanes | a&lanes<<8
		}
		p := a & lanes
		p = (p | p>>8) & pairs
		binary.LittleEndian.PutUint32(y[4*i:4*i+4], uint32(p|p>>16))
		p = a >> 8 & ends
		binary.LittleEndian.PutUint16(u[2*i:2*i+2], uint16(p|p>>24))
		p = a >> 24 & ends
		binary.LittleEndian.PutUint16(v[2*i:2*i+2], uint16(p|p>>24))
	}
	luma, chroma := 0, 1
	if chromaFirst {
		luma, chroma = 1, 0
	}
	for i := 2 * n; i < len(u); i++ {
		s := src[4*i:][:4]
		u[i], v[i] = s[chroma], s[chroma+2]
		y[2*i] = s[luma]
		if 2*i+1 < len(y) { // an odd width has no last one
			y[2*i+1] = s[luma+2]
		}
	}
}
