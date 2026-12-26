package planes

import (
	"testing"

	"github.com/kuronosu/tela/internal/orient"
	"github.com/kuronosu/tela/internal/video/media"
)

// Every layout and depth is turned plane by plane, whatever its strides, and the
// decoder gets its memory back.
func TestTurn(t *testing.T) {
	quarter, half := orient.Turn{Swap: true, FlipX: true}, orient.Turn{FlipX: true, FlipY: true}
	for _, c := range []struct {
		chroma, turned media.Chroma
		cw, ch, n      int
	}{
		{media.Chroma420, media.Chroma420, 10, 6, 3},
		{media.Chroma422, media.Chroma440, 10, 11, 3},
		{media.Chroma440, media.Chroma422, 19, 6, 3},
		{media.Chroma444, media.Chroma444, 19, 11, 3},
		{media.ChromaMono, media.ChromaMono, 0, 0, 1},
		{media.RGBA, media.RGBA, 0, 0, 1},
	} {
		for _, depth := range []int{8, 10} {
			for _, turn := range []orient.Turn{{}, quarter, half} {
				size := (depth + 7) / 8
				if c.chroma == media.RGBA {
					size = 4
				}
				back := 0
				f := media.Frame{Width: 19, Height: 11, Chroma: c.chroma, BitDepth: depth, PTS: 7, FullRange: true, Release: func() { back++ }}
				sizes := [3][2]int{{19, 11}, {c.cw, c.ch}, {c.cw, c.ch}}
				for i := range c.n {
					w, h := sizes[i][0], sizes[i][1]
					f.Stride[i] = size*w + 4
					f.Planes[i] = make([]byte, f.Stride[i]*h)
					for j := range f.Planes[i] {
						f.Planes[i][j] = byte(j*31 + i)
					}
				}
				from := f
				var pool Pool
				Turn(&f, turn, &pool)
				if turn == (orient.Turn{}) {
					if back != 0 || &f.Planes[0][0] != &from.Planes[0][0] {
						t.Error("a frame that is not turned is another")
					}
					continue
				}
				w, h := turn.Size(19, 11)
				want := c.chroma
				if turn.Swap {
					want = c.turned
				}
				if back != 1 || f.Width != w || f.Height != h || f.Chroma != want || f.PTS != 7 || !f.FullRange || f.BitDepth != depth {
					t.Fatalf("%d in %d bits turned by %+v: %dx%d, %d, given back %d times", c.chroma, depth, turn, f.Width, f.Height, f.Chroma, back)
				}
				for i := range c.n {
					sw, sh := sizes[i][0], sizes[i][1]
					tw, th := turn.Size(sw, sh)
					plane := make([]byte, size*tw*th)
					turn.Copy(plane, size*tw, from.Planes[i], from.Stride[i], sw, sh, size)
					if f.Stride[i] != size*tw || string(f.Planes[i]) != string(plane) {
						t.Errorf("%d in %d bits turned by %+v: plane %d is another", c.chroma, depth, turn, i)
					}
				}
				f.Done()
				if len(pool.free) != 1 {
					t.Error("the pool does not get its memory back")
				}
			}
		}
	}
	// One that says more than it has.
	f := media.Frame{Width: 64, Height: 64, BitDepth: 8, Chroma: media.ChromaMono, Planes: [3][]byte{make([]byte, 100)}, Stride: [3]int{64}}
	Turn(&f, quarter, new(Pool))
	if len(f.Planes[0]) != 100 {
		t.Error("a frame with too little is turned")
	}
}
