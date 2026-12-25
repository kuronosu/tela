package planes

import (
	"encoding/binary"
	"sync"

	"github.com/kuronosu/tela/internal/video/media"
)

// Raw is a 4:2:0 picture in the memory of a system, that of a decoder or a camera: the
// luma, and the chroma in one plane of pairs (NV12, P010) or in two (I420). A Stride
// is the distance between rows in bytes.
type Raw struct {
	// Depth is 8, or 10 for samples of 16 bits, little-endian, whose value is
	// in the 10 high bits.
	Depth                     int
	Y, U, V                   []byte // V is nil when U has the pairs
	YStride, UStride, VStride int
	left, top                 int
}

// Crop leaves out the columns and the rows before a place, of which only the
// even ones have chroma samples of their own.
func (r Raw) Crop(left, top int) Raw {
	r.left, r.top = left&^1, top&^1
	return r
}

// Copy fills m, whose size is set, with a copy of the picture in the memory of
// the pool, which m.Release gives back. It reports false for planes that are
// too small.
func (r Raw) Copy(m *media.Frame, pool *Pool) bool {
	size := 1
	if r.Depth > 8 {
		size = 2
	}
	w, h := m.Width, m.Height
	cw, ch := (w+1)/2, (h+1)/2
	pairs := 2
	if r.V != nil {
		pairs = 1
	}
	y, ok := part(r.Y, r.YStride, size*r.left, r.top, size*w, h)
	u, ok2 := part(r.U, r.UStride, size*pairs*r.left/2, r.top/2, size*pairs*cw, ch)
	v, ok3 := []byte(nil), true
	if r.V != nil {
		v, ok3 = part(r.V, r.VStride, size*r.left/2, r.top/2, size*cw, ch)
	}
	if !ok || !ok2 || !ok3 || r.Depth > 8 && r.V != nil {
		return false
	}
	buf := pool.Get(size * (w*h + 2*cw*ch))
	out := [3][]byte{buf[:size*w*h], buf[size*w*h : size*(w*h+cw*ch)], buf[size*(w*h+cw*ch):]}
	m.Chroma, m.BitDepth, m.Planes, m.Stride = media.Chroma420, r.Depth, out, [3]int{size * w, size * cw, size * cw}
	m.Release = func() { pool.Put(buf) }
	for i := range h {
		dst, src := out[0][i*size*w:(i+1)*size*w], y[i*r.YStride:]
		if size == 1 {
			copy(dst, src)
		} else {
			shift10(dst, src)
		}
	}
	for i := range ch {
		row := i * size * cw
		du, dv, src := out[1][row:row+size*cw], out[2][row:row+size*cw], u[i*r.UStride:]
		switch {
		case r.V != nil:
			copy(du, src)
			copy(dv, v[i*r.VStride:])
		case size == 1:
			Split(du, dv, src)
		default:
			split10(du, dv, src)
		}
	}
	return true
}

// part is the plane from a place on, which has rows of n bytes.
func part(b []byte, stride, left, top, n, rows int) ([]byte, bool) {
	if n <= 0 || rows <= 0 || stride < left+n || stride*(top+rows-1)+left+n > len(b) {
		return nil, false
	}
	return b[stride*top+left:], true
}

// shift10 puts the value of the samples of src in the low bits.
func shift10(dst, src []byte) {
	i := 0
	for ; i+8 <= len(dst); i += 8 {
		binary.LittleEndian.PutUint64(dst[i:], binary.LittleEndian.Uint64(src[i:])>>6&0x03ff03ff03ff03ff)
	}
	for ; i < len(dst); i += 2 {
		binary.LittleEndian.PutUint16(dst[i:], binary.LittleEndian.Uint16(src[i:])>>6)
	}
}

// split10 is Split and shift10.
func split10(u, v, uv []byte) {
	i := 0
	for ; i+4 <= len(u); i += 4 {
		x := binary.LittleEndian.Uint64(uv[2*i:]) >> 6 & 0x03ff03ff03ff03ff
		binary.LittleEndian.PutUint32(u[i:], uint32(x&0xffff|x>>16&0xffff0000))
		binary.LittleEndian.PutUint32(v[i:], uint32(x>>16&0xffff|x>>32&0xffff0000))
	}
	for ; i < len(u); i += 2 {
		binary.LittleEndian.PutUint16(u[i:], binary.LittleEndian.Uint16(uv[2*i:])>>6)
		binary.LittleEndian.PutUint16(v[i:], binary.LittleEndian.Uint16(uv[2*i+2:])>>6)
	}
}

// spare is how many buffers a Pool keeps: the frames that a player holds.
const spare = 12

// Pool is the memory of a decoder's frames, which come back from any
// goroutine. All of them have one size, but for a stream that changes it.
type Pool struct {
	mu   sync.Mutex
	free [][]byte
}

// Get returns n bytes, whatever they are.
func (p *Pool) Get(n int) []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	if k := len(p.free) - 1; k >= 0 {
		b := p.free[k]
		p.free[k] = nil
		p.free = p.free[:k]
		if len(b) == n {
			return b
		}
		p.free = nil
	}
	return make([]byte, n)
}

// Put takes back what Get gave.
func (p *Pool) Put(b []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.free) < spare {
		p.free = append(p.free, b)
	}
}
