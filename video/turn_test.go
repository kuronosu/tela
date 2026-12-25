package video_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"os"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
	"github.com/kuronosu/tela/video"
)

// turns are matrices of an MP4's track (a, b, c, d), and where the pixel at x, y of
// the turned picture, of w x h, is in the one that was filmed.
var turns = []struct {
	name   string
	matrix [4]int32
	turned bool // the sides are exchanged
	from   func(x, y, w, h int) (int, int)
}{
	{"upright", [4]int32{1, 0, 0, 1}, false, func(x, y, w, h int) (int, int) { return x, y }},
	{"90", [4]int32{0, 1, -1, 0}, true, func(x, y, w, h int) (int, int) { return y, w - 1 - x }},
	{"180", [4]int32{-1, 0, 0, -1}, false, func(x, y, w, h int) (int, int) { return w - 1 - x, h - 1 - y }},
	{"270", [4]int32{0, -1, 1, 0}, true, func(x, y, w, h int) (int, int) { return h - 1 - y, x }},
	{"mirrored", [4]int32{-1, 0, 0, 1}, false, func(x, y, w, h int) (int, int) { return w - 1 - x, y }},
	{"mirrored and 90", [4]int32{0, 1, 1, 0}, true, func(x, y, w, h int) (int, int) { return y, x }},
}

// withMatrix writes the matrix of the first track of an MP4.
func withMatrix(t testing.TB, data []byte, m [4]int32) []byte {
	t.Helper()
	at := bytes.Index(data, []byte("tkhd"))
	if at < 0 || data[at+4] != 0 {
		t.Fatal("no track header of version 0")
	}
	data = bytes.Clone(data)
	for i, v := range [9]int32{m[0] << 16, m[1] << 16, 0, m[2] << 16, m[3] << 16, 0, 0, 0, 1 << 30} {
		binary.BigEndian.PutUint32(data[at+44+4*i:], uint32(v))
	}
	return data
}

// shot plays data to at and returns the picture, pixel for pixel, and the size that
// the player says.
func shot(t testing.TB, data []byte, at time.Duration) (*image.RGBA, image.Point) {
	t.Helper()
	var p *video.Player
	app := telatest.Mount(t, tela.C(func() tela.Node {
		p = video.UsePlayer(video.Bytes(data), video.Muted(true))
		return Div(Class("flex items-start"), p.View(Class(fmt.Sprintf("w-[%dpx]", p.VideoWidth.Get()))))
	}), telatest.Size(200, 200))
	p.Play()
	app.Advance(at)
	p.Pause()
	app.Advance(50 * time.Millisecond)
	if err := p.Err.Get(); err != nil {
		t.Fatal(err)
	}
	size := image.Pt(p.VideoWidth.Get(), p.VideoHeight.Get())
	return app.Screenshot(), size
}

// expectTurned plays an MP4 with every matrix: the player says the size of the
// turned picture and shows it (ADR-423).
func expectTurned(t *testing.T, data []byte, at time.Duration) {
	upright, size := shot(t, withMatrix(t, data, turns[0].matrix), at)
	for _, c := range turns {
		t.Run(c.name, func(t *testing.T) {
			got, s := shot(t, withMatrix(t, data, c.matrix), at)
			want := size
			if c.turned {
				want = image.Pt(size.Y, size.X)
			}
			if s != want {
				t.Fatalf("a video of %v, want %v", s, want)
			}
			for y := range s.Y {
				for x := range s.X {
					fx, fy := c.from(x, y, s.X, s.Y)
					if g, w := got.RGBAAt(x, y), upright.RGBAAt(fx, fy); g != w {
						t.Fatalf("the pixel %d, %d is %v, want %v, that at %d, %d", x, y, g, w, fx, fy)
					}
				}
			}
		})
	}
}

func TestTurned(t *testing.T) {
	data, err := os.ReadFile("../internal/video/container/mp4/testdata/av1-opus.mp4") // a test pattern
	if err != nil {
		t.Fatal(err)
	}
	expectTurned(t, data, 450*time.Millisecond)
}
