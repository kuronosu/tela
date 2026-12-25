package planes

import (
	"encoding/binary"
	"fmt"
	"testing"

	"github.com/kuronosu/tela/internal/video/media"
)

// Every layout gives the same samples, whatever its strides and what it leaves
// out, also with sizes that are odd.
func TestCopy(t *testing.T) {
	luma := func(x, y int) int { return (7*x + 13*y) & 255 }
	cb := func(x, y int) int { return (3*x + 5*y + 1) & 255 }
	cr := func(x, y int) int { return (11*x + 2*y + 100) & 255 }
	for _, c := range []struct{ w, h, left, top int }{{32, 6, 0, 0}, {19, 5, 0, 0}, {17, 3, 4, 2}, {1, 1, 0, 0}} {
		for _, kind := range []string{"NV12", "I420", "P010"} {
			size, depth := 1, 8
			if kind == "P010" {
				size, depth = 2, 10
			}
			put := func(b []byte, i, v int) {
				if size == 1 {
					b[i] = byte(v)
				} else {
					binary.LittleEndian.PutUint16(b[i:], uint16(v*4+1)<<6|0x3f) // what is in the low bits is not of the sample
				}
			}
			W, H := c.left+c.w+9, c.top+c.h+4
			r := Raw{Depth: depth, YStride: size*W + 6, UStride: size*W + 8, VStride: size*W + 10}
			r.Y, r.U = make([]byte, r.YStride*H), make([]byte, r.UStride*H)
			if kind == "I420" {
				r.V = make([]byte, r.VStride*H)
			}
			for y := range H {
				for x := range W {
					put(r.Y, y*r.YStride+x*size, luma(x-c.left, y-c.top))
				}
			}
			for y := range H / 2 {
				for x := range W / 2 {
					u, v := cb(x-c.left/2, y-c.top/2), cr(x-c.left/2, y-c.top/2)
					if kind == "I420" {
						r.U[y*r.UStride+x], r.V[y*r.VStride+x] = byte(u), byte(v)
					} else {
						put(r.U, y*r.UStride+2*x*size, u)
						put(r.U, y*r.UStride+(2*x+1)*size, v)
					}
				}
			}
			m := media.Frame{Width: c.w, Height: c.h}
			var pool Pool
			if !r.Crop(c.left, c.top).Copy(&m, &pool) || m.BitDepth != depth {
				t.Fatalf("%s %+v: no copy", kind, c)
			}
			at := func(p, x, y int) int {
				b := m.Planes[p][y*m.Stride[p]+x*size:]
				if size == 1 {
					return int(b[0])
				}
				return int(binary.LittleEndian.Uint16(b))
			}
			want := func(v int) int {
				if size == 1 {
					return v
				}
				return 4*v + 1
			}
			bad := ""
			for y := range c.h {
				for x := range c.w {
					if at(0, x, y) != want(luma(x, y)) || at(1, x/2, y/2) != want(cb(x/2, y/2)) || at(2, x/2, y/2) != want(cr(x/2, y/2)) {
						bad = fmt.Sprintf("the pixel %d,%d is %d %d %d", x, y, at(0, x, y), at(1, x/2, y/2), at(2, x/2, y/2))
					}
				}
			}
			if bad != "" {
				t.Errorf("%s %+v: %s", kind, c, bad)
			}
			m.Release()
			if len(pool.free) != 1 {
				t.Error("its memory did not come back")
			}
			short := r
			short.U = short.U[:short.UStride*(c.top/2+(c.h+1)/2-1)] // without its last row
			if short.Crop(c.left, c.top).Copy(&m, &pool) {
				t.Errorf("%s %+v: a copy of a plane that is cut", kind, c)
			}
		}
	}
}

// 1080p, the size that a player has to copy at every frame.
func BenchmarkCopy(b *testing.B) {
	const w, h, stride = 1920, 1080, 2048
	for _, depth := range []int{8, 10} {
		size := (depth + 7) / 8
		r := Raw{Depth: depth, Y: make([]byte, size*stride*h), U: make([]byte, size*stride*h/2), YStride: size * stride, UStride: size * stride}
		b.Run(fmt.Sprint(depth), func(b *testing.B) {
			var pool Pool
			for b.Loop() {
				m := media.Frame{Width: w, Height: h}
				r.Copy(&m, &pool)
				m.Release()
			}
		})
	}
}
