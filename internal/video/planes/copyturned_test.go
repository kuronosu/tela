package planes

import (
	"testing"

	"github.com/kuronosu/tela/internal/video/media"
)

// Each layout and turn puts every sample where it goes, whatever the strides.
func TestCopyTurned(t *testing.T) {
	const w, h = 70, 38 // more than one square of turn, and not a whole number of them
	for _, pairs := range []bool{true, false} {
		r := Raw{Depth: 8, YStride: w + 5, UStride: w + 7, VStride: w/2 + 3}
		r.Y = make([]byte, r.YStride*h)
		r.U = make([]byte, r.UStride*h/2)
		if !pairs {
			r.V = make([]byte, r.VStride*h/2)
		}
		luma := func(x, y int) byte { return byte(7*x + 13*y) }
		cb := func(x, y int) byte { return byte(3*x + 5*y + 1) }
		cr := func(x, y int) byte { return byte(11*x + 2*y + 100) }
		for y := range h {
			for x := range w {
				r.Y[y*r.YStride+x] = luma(x, y)
			}
		}
		for y := range h / 2 {
			for x := range w / 2 {
				if pairs {
					r.U[y*r.UStride+2*x], r.U[y*r.UStride+2*x+1] = cb(x, y), cr(x, y)
				} else {
					r.U[y*r.UStride+x], r.V[y*r.VStride+x] = cb(x, y), cr(x, y)
				}
			}
		}
		for quarters := range 4 {
			var pool Pool
			m := media.Frame{Width: w, Height: h}
			if !r.CopyTurned(&m, &pool, quarters) {
				t.Fatalf("pairs %t, %d quarters: no copy", pairs, quarters)
			}
			wantW, wantH := w, h
			if quarters%2 == 1 {
				wantW, wantH = h, w
			}
			if m.Width != wantW || m.Height != wantH || m.Chroma != media.Chroma420 || m.BitDepth != 8 {
				t.Fatalf("pairs %t, %d quarters: %dx%d, want %dx%d", pairs, quarters, m.Width, m.Height, wantW, wantH)
			}
			for i, from := range []func(x, y int) byte{luma, cb, cr} {
				pw, ph := w, h
				if i > 0 {
					pw, ph = w/2, h/2
				}
				bad := 0
				for y := range ph {
					for x := range pw {
						dx, dy := x, y
						switch quarters {
						case 1: // the top row goes to the right column
							dx, dy = ph-1-y, x
						case 2:
							dx, dy = pw-1-x, ph-1-y
						case 3:
							dx, dy = y, pw-1-x
						}
						if m.Planes[i][dy*m.Stride[i]+dx] != from(x, y) {
							bad++
						}
					}
				}
				if bad > 0 {
					t.Errorf("pairs %t, %d quarters, plane %d: %d samples are not in their place", pairs, quarters, i, bad)
				}
			}
			m.Release()
			short := r
			short.Y = short.Y[:len(short.Y)-r.YStride]
			if short.CopyTurned(&m, &pool, quarters) {
				t.Errorf("%d quarters: a copy of a plane that is cut", quarters)
			}
			m = media.Frame{Width: w, Height: h}
		}
	}
}

// 720p, what a phone's camera gives 30 times a second.
func BenchmarkCopyTurned(b *testing.B) {
	const w, h, stride = 1280, 720, 1344
	r := Raw{Depth: 8, Y: make([]byte, stride*h), U: make([]byte, stride*h/2), YStride: stride, UStride: stride}
	var pool Pool
	for b.Loop() {
		m := media.Frame{Width: w, Height: h}
		r.CopyTurned(&m, &pool, 1)
		m.Release()
	}
}
