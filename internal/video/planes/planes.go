// Package planes makes the planes of a media.Frame: a copy of those in the
// memory of a system's decoder (Raw), and a view of those that a browser copied
// a VideoFrame to, a decoder's (webcodecs) or a camera's
// (internal/camera/device/webcam).
package planes

import (
	"encoding/binary"

	"github.com/kuronosu/tela/internal/video/media"
)

// Format is a VideoPixelFormat that has the planes of a media.Frame.
type Format struct {
	Chroma media.Chroma
	Depth  int
	nv12   bool // the chroma samples of both planes together
}

// Formats are those that a media.Frame can have, by their name.
var Formats = map[string]Format{
	"I420":    {media.Chroma420, 8, false},
	"I422":    {media.Chroma422, 8, false},
	"I444":    {media.Chroma444, 8, false},
	"NV12":    {media.Chroma420, 8, true},
	"I420P10": {media.Chroma420, 10, false},
	"I422P10": {media.Chroma422, 10, false},
	"I444P10": {media.Chroma444, 10, false},
	"I420P12": {media.Chroma420, 12, false},
	"I422P12": {media.Chroma422, 12, false},
	"I444P12": {media.Chroma444, 12, false},
}

// RGBA is the format to ask of a browser for a frame that is in none of Formats:
// Firefox on Linux gives those of every codec as BGRX.
var RGBA = Format{media.RGBA, 8, false}

// Plane is where a plane is in the memory that a frame was copied to.
type Plane struct{ Offset, Stride int }

// Size is the size of the chroma planes, in samples.
func (f Format) Size(w, h int) (cw, ch int) {
	switch f.Chroma {
	case media.Chroma444:
		return w, h
	case media.Chroma422:
		return (w + 1) / 2, h
	}
	return (w + 1) / 2, (h + 1) / 2
}

// Extra is how much memory after the copy of a frame SetPlanes needs.
func (f Format) Extra(w, h int) int {
	if !f.nv12 {
		return 0
	}
	cw, ch := f.Size(w, h)
	return 2 * cw * ch
}

// SetPlanes gives m, whose size is set, the planes that a frame of n bytes has
// in buf, which has f.Extra more bytes: the two chroma planes of NV12 go there.
// It reports false for a layout outside buf.
func (f Format) SetPlanes(m *media.Frame, buf []byte, n int, at []Plane) bool {
	m.Chroma, m.BitDepth = f.Chroma, f.Depth
	bytes := 1
	if f.Depth > 8 {
		bytes = 2
	}
	cw, ch := f.Size(m.Width, m.Height)
	take := func(i, w, h int) []byte {
		if i >= len(at) || at[i].Stride < w || at[i].Offset < 0 {
			return nil
		}
		end := at[i].Offset + at[i].Stride*(h-1) + w
		if h <= 0 || w <= 0 || end > n {
			return nil
		}
		return buf[at[i].Offset:end]
	}
	if f.Chroma == media.RGBA {
		bytes = 4
	}
	y := take(0, m.Width*bytes, m.Height)
	if y == nil {
		return false
	}
	m.Planes[0], m.Stride[0] = y, at[0].Stride
	if f.Chroma == media.RGBA {
		return true
	}
	if f.nv12 {
		uv := take(1, 2*cw, ch)
		if uv == nil || len(buf) < n+2*cw*ch {
			return false
		}
		u, v := buf[n:n+cw*ch], buf[n+cw*ch:n+2*cw*ch]
		for r := range ch {
			Split(u[r*cw:(r+1)*cw], v[r*cw:(r+1)*cw], uv[r*at[1].Stride:])
		}
		m.Planes[1], m.Planes[2], m.Stride[1], m.Stride[2] = u, v, cw, cw
		return true
	}
	for i := 1; i < 3; i++ {
		c := take(i, cw*bytes, ch)
		if c == nil {
			return false
		}
		m.Planes[i], m.Stride[i] = c, at[i].Stride
	}
	return true
}

// Split takes the pairs of uv, the chroma of NV12, apart into u and v, which have
// the same length.
func Split(u, v, uv []byte) {
	i := 0
	for ; i+4 <= len(u); i += 4 {
		x := binary.LittleEndian.Uint64(uv[2*i:])
		binary.LittleEndian.PutUint32(u[i:], even(x))
		binary.LittleEndian.PutUint32(v[i:], even(x>>8))
	}
	for ; i < len(u); i++ {
		u[i], v[i] = uv[2*i], uv[2*i+1]
	}
}

// even packs the even bytes of x.
func even(x uint64) uint32 {
	x &= 0x00ff00ff00ff00ff
	x = (x | x>>8) & 0x0000ffff0000ffff
	return uint32(x | x>>16)
}

// MatrixOf is the matrix of a VideoColorSpace.
func MatrixOf(name string) media.Matrix {
	switch name {
	case "bt709":
		return media.MatrixBT709
	case "bt470bg", "smpte170m":
		return media.MatrixBT601
	case "bt2020-ncl":
		return media.MatrixBT2020
	}
	return media.MatrixUnspecified
}
