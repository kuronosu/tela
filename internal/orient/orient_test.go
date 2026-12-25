package orient

import (
	"bytes"
	"fmt"
	"testing"
)

var turns = []Turn{
	{}, {FlipX: true}, {FlipX: true, FlipY: true}, {FlipY: true},
	{Swap: true}, {Swap: true, FlipX: true}, {Swap: true, FlipX: true, FlipY: true}, {Swap: true, FlipY: true},
}

// slow is what a turn says, a sample at a time, packed.
func slow(t Turn, src []byte, ss, w, h, size int) []byte {
	tw, th := t.Size(w, h)
	out := make([]byte, 0, tw*th*size)
	for y := range th {
		for x := range tw {
			sx, sy := x, y
			if t.FlipX {
				sx = tw - 1 - x
			}
			if t.FlipY {
				sy = th - 1 - y
			}
			if t.Swap {
				sx, sy = sy, sx
			}
			out = append(out, src[sy*ss+sx*size:sy*ss+(sx+1)*size]...)
		}
	}
	return out
}

func noise(n int) []byte {
	b, v := make([]byte, n), uint32(1)
	for i := range b {
		v = v*1664525 + 1013904223
		b[i] = byte(v >> 24)
	}
	return b
}

func TestCopy(t *testing.T) {
	for _, size := range []int{1, 2, 4} {
		for _, d := range [][2]int{{1, 1}, {7, 3}, {8, 8}, {3, 130}, {200, 65}, {77, 141}} {
			w, h := d[0], d[1]
			ss := w*size + 5
			src := noise(ss*h - 5) // nothing after the last row
			for _, turn := range turns {
				want := slow(turn, src, ss, w, h, size)
				tw, th := turn.Size(w, h)
				ds := tw*size + 3
				for _, band := range []int{h, 16, 5} {
					dst := bytes.Repeat([]byte{0xa5}, ds*th-3)
					for y := 0; y < h; y += band {
						turn.CopyRows(dst, ds, src[y*ss:], ss, w, h, size, y, min(y+band, h))
					}
					var got []byte
					for y := range th {
						got = append(got, dst[y*ds:y*ds+tw*size]...)
						if y+1 < th && !bytes.Equal(dst[y*ds+tw*size:(y+1)*ds], []byte{0xa5, 0xa5, 0xa5}) {
							t.Fatalf("%dx%d of %d bytes, %+v: it writes past a row", w, h, size, turn)
						}
					}
					if !bytes.Equal(got, want) {
						t.Fatalf("%dx%d of %d bytes, %+v, in bands of %d: wrong samples", w, h, size, turn, band)
					}
				}
			}
		}
	}
}

func TestThen(t *testing.T) {
	const w, h = 3, 2
	src := noise(w * h)
	for _, a := range turns {
		for _, b := range turns {
			aw, ah := a.Size(w, h)
			want := slow(b, slow(a, src, w, w, h, 1), aw, aw, ah, 1)
			if got := slow(a.Then(b), src, w, w, h, 1); !bytes.Equal(got, want) {
				t.Errorf("%+v and then %+v is not %+v", a, b, a.Then(b))
			}
		}
	}
}

func BenchmarkCopy(b *testing.B) {
	for _, s := range [][3]int{{1920, 1080, 1}, {3840, 2160, 1}, {3840, 2160, 2}} {
		w, h, size := s[0], s[1], s[2]
		src, dst := noise(w*h*size), make([]byte, w*h*size)
		for _, turn := range []Turn{{}, {FlipX: true, FlipY: true}, {Swap: true, FlipX: true}, {Swap: true, FlipY: true}} {
			b.Run(fmt.Sprintf("%dx%dx%d/%+v", w, h, size, turn), func(b *testing.B) {
				tw, _ := turn.Size(w, h)
				for b.Loop() { // the planes of 4:2:0
					turn.Copy(dst, tw*size, src, w*size, w, h, size)
					turn.Copy(dst, tw/2*size, src, w/2*size, w/2, h/2, size)
					turn.Copy(dst, tw/2*size, src, w/2*size, w/2, h/2, size)
				}
			})
		}
	}
}
