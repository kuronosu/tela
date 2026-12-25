// Package orient turns pictures by quarters and mirrors them: a photo as its
// Exif data asks, a frame of a video as its file does (ADR-423).
//
// It imports nothing from Tela, so gfx and the packages of video share it.
package orient

import (
	"encoding/binary"
	"math/bits"
)

// Turn says how a picture is turned: Swap exchanges its rows and its columns,
// so that the first row is the first column, and then FlipX mirrors the result
// from left to right and FlipY from top to bottom. The zero Turn does nothing. A
// quarter clockwise is {Swap, FlipX}, and one counterclockwise {Swap, FlipY}.
type Turn struct{ Swap, FlipX, FlipY bool }

// Size returns the size that a picture of w x h has once it is turned.
func (t Turn) Size(w, h int) (int, int) {
	if t.Swap {
		return h, w
	}
	return w, h
}

// Then is the turn of t and then of u.
func (t Turn) Then(u Turn) Turn {
	if u.Swap {
		t = Turn{!t.Swap, t.FlipY, t.FlipX}
	}
	return Turn{t.Swap, t.FlipX != u.FlipX, t.FlipY != u.FlipY}
}

// tile is the side, in samples, of the squares in which rows and columns are
// exchanged, for the cache.
const tile = 64

// Copy writes a plane of w x h samples of size bytes (1, 2 or 4), turned, to
// dst. ds and ss are the bytes from a row to the next; dst has the rows of
// Size(w, h).
//
// A 1920x1080 frame of 4:2:0 at 8 bits, its three planes, takes 1.5 ms on one
// core of an i5-10400, and 4 ms in WebAssembly (BenchmarkCopy).
func (t Turn) Copy(dst []byte, ds int, src []byte, ss, w, h, size int) {
	t.CopyRows(dst, ds, src, ss, w, h, size, 0, h)
}

// CopyRows is Copy for the rows y0 to y1-1 of the picture, of h: src starts at
// the first of them.
func (t Turn) CopyRows(dst []byte, ds int, src []byte, ss, w, h, size, y0, y1 int) {
	if w <= 0 || y1 <= y0 {
		return
	}
	if t.Swap {
		for y := y0; y < y1; y += tile {
			for x := 0; x < w; x += tile {
				t.swap(dst, ds, src[(y-y0)*ss:], ss, w, h, size, x, y, min(x+tile, w), min(y+tile, y1))
			}
		}
		return
	}
	n := w * size
	for y := y0; y < y1; y++ {
		to := y
		if t.FlipY {
			to = h - 1 - y
		}
		d, s := dst[to*ds:to*ds+n], src[(y-y0)*ss:(y-y0)*ss+n]
		if t.FlipX {
			reverse(d, s, size)
		} else {
			copy(d, s)
		}
	}
}

// reverse writes the samples of s to d from the last to the first.
func reverse(d, s []byte, size int) {
	n := len(s)
	d = d[:n]
	i := 0
	switch size {
	case 1:
		for ; i+8 <= n; i += 8 {
			binary.LittleEndian.PutUint64(d[n-8-i:], bits.ReverseBytes64(binary.LittleEndian.Uint64(s[i:])))
		}
		for ; i < n; i++ {
			d[n-1-i] = s[i]
		}
	case 2:
		const m = 0x00ff00ff00ff00ff
		for ; i+8 <= n; i += 8 {
			v := bits.ReverseBytes64(binary.LittleEndian.Uint64(s[i:]))
			binary.LittleEndian.PutUint64(d[n-8-i:], v>>8&m|v&m<<8)
		}
		for ; i+2 <= n; i += 2 {
			binary.LittleEndian.PutUint16(d[n-2-i:], binary.LittleEndian.Uint16(s[i:]))
		}
	default:
		for ; i+4 <= n; i += 4 {
			binary.LittleEndian.PutUint32(d[n-4-i:], binary.LittleEndian.Uint32(s[i:]))
		}
	}
}

// swap writes the samples x0 to x1-1 of the rows y0 to y1-1 to their columns;
// src starts at the row y0.
func (t Turn) swap(dst []byte, ds int, src []byte, ss, w, h, size, x0, y0, x1, y1 int) {
	// The row of dst of the column x, and its column of the row y.
	row := func(x int) int {
		if t.FlipY {
			x = w - 1 - x
		}
		return x * ds
	}
	col := func(y int) int {
		if t.FlipX {
			y = h - 1 - y
		}
		return y * size
	}
	// Squares of n x n samples, a uint64 for each row.
	n, x2, y2 := 0, x0, y0
	if size < 4 {
		n = 8 / size
		x2, y2 = x1-(x1-x0)%n, y1-(y1-y0)%n
	}
	step := ds
	if t.FlipY {
		step = -ds
	}
	for y := y0; y < y2; y += n {
		var r [8]int // the rows of src, in the order of the columns of dst
		for i := range n {
			k := y - y0 + i
			if t.FlipX {
				k = y - y0 + n - 1 - i
			}
			r[i] = k * ss
		}
		c := min(col(y), col(y+n-1))
		for x := x0; x < x2; x += n {
			at := row(x) + c
			if size == 1 {
				swap8(dst, at, step, src, x, &r)
			} else {
				swap4(dst, at, step, src, 2*x, &r)
			}
		}
	}
	rest := func(x0, y0b, x1, y1 int) {
		for y := y0b; y < y1; y++ {
			s, c := src[(y-y0)*ss:], col(y)
			for x := x0; x < x1; x++ {
				d := row(x) + c
				switch size {
				case 1:
					dst[d] = s[x]
				case 2:
					binary.LittleEndian.PutUint16(dst[d:], binary.LittleEndian.Uint16(s[2*x:]))
				default:
					binary.LittleEndian.PutUint32(dst[d:], binary.LittleEndian.Uint32(s[4*x:]))
				}
			}
		}
	}
	rest(x2, y0, x1, y2)
	rest(x0, y2, x1, y1)
}

// swap8 exchanges the rows and the columns of 8 x 8 bytes: those at x of the
// rows r of src go to the rows of dst from at on, step apart.
func swap8(dst []byte, at, step int, src []byte, x int, r *[8]int) {
	const (
		m1 = 0x00ff00ff00ff00ff
		m2 = 0x0000ffff0000ffff
	)
	le := binary.LittleEndian
	a0, a1, a2, a3 := le.Uint64(src[r[0]+x:]), le.Uint64(src[r[1]+x:]), le.Uint64(src[r[2]+x:]), le.Uint64(src[r[3]+x:])
	a4, a5, a6, a7 := le.Uint64(src[r[4]+x:]), le.Uint64(src[r[5]+x:]), le.Uint64(src[r[6]+x:]), le.Uint64(src[r[7]+x:])

	a0, a1 = a0&m1|a1&m1<<8, a0>>8&m1|a1&^m1
	a2, a3 = a2&m1|a3&m1<<8, a2>>8&m1|a3&^m1
	a4, a5 = a4&m1|a5&m1<<8, a4>>8&m1|a5&^m1
	a6, a7 = a6&m1|a7&m1<<8, a6>>8&m1|a7&^m1

	a0, a2 = a0&m2|a2&m2<<16, a0>>16&m2|a2&^m2
	a1, a3 = a1&m2|a3&m2<<16, a1>>16&m2|a3&^m2
	a4, a6 = a4&m2|a6&m2<<16, a4>>16&m2|a6&^m2
	a5, a7 = a5&m2|a7&m2<<16, a5>>16&m2|a7&^m2

	le.PutUint64(dst[at:], a0&0xffffffff|a4<<32)
	le.PutUint64(dst[at+step:], a1&0xffffffff|a5<<32)
	le.PutUint64(dst[at+2*step:], a2&0xffffffff|a6<<32)
	le.PutUint64(dst[at+3*step:], a3&0xffffffff|a7<<32)
	le.PutUint64(dst[at+4*step:], a0>>32|a4>>32<<32)
	le.PutUint64(dst[at+5*step:], a1>>32|a5>>32<<32)
	le.PutUint64(dst[at+6*step:], a2>>32|a6>>32<<32)
	le.PutUint64(dst[at+7*step:], a3>>32|a7>>32<<32)
}

// swap4 is swap8 for 4 x 4 samples of two bytes.
func swap4(dst []byte, at, step int, src []byte, x int, r *[8]int) {
	const m = 0x0000ffff0000ffff
	le := binary.LittleEndian
	a0, a1, a2, a3 := le.Uint64(src[r[0]+x:]), le.Uint64(src[r[1]+x:]), le.Uint64(src[r[2]+x:]), le.Uint64(src[r[3]+x:])
	a0, a1 = a0&m|a1&m<<16, a0>>16&m|a1&^m
	a2, a3 = a2&m|a3&m<<16, a2>>16&m|a3&^m
	le.PutUint64(dst[at:], a0&0xffffffff|a2<<32)
	le.PutUint64(dst[at+step:], a1&0xffffffff|a3<<32)
	le.PutUint64(dst[at+2*step:], a0>>32|a2>>32<<32)
	le.PutUint64(dst[at+3*step:], a1>>32|a3>>32<<32)
}
