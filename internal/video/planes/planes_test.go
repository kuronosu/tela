package planes

import (
	"bytes"
	"testing"

	"github.com/kuronosu/tela/internal/video/media"
)

func TestPlanes(t *testing.T) {
	const w, h = 19, 5 // chroma of 10 by 3
	f := Formats["NV12"]
	n := 32*h + 32*3
	buf := make([]byte, n+f.Extra(w, h))
	for i := range n {
		buf[i] = byte(i)
	}
	m := media.Frame{Width: w, Height: h}
	if !f.SetPlanes(&m, buf, n, []Plane{{0, 32}, {32 * h, 32}}) {
		t.Fatal("no planes")
	}
	var u, v []byte
	for r := range 3 {
		for x := range 10 {
			at := 32*h + 32*r + 2*x
			u, v = append(u, byte(at)), append(v, byte(at+1))
		}
	}
	if !bytes.Equal(m.Planes[1], u) || !bytes.Equal(m.Planes[2], v) || m.Stride != [3]int{32, 10, 10} || m.Chroma != media.Chroma420 {
		t.Errorf("strides %v\n%v\n%v", m.Stride, m.Planes[1], m.Planes[2])
	}

	f = Formats["I422P10"]
	buf = make([]byte, 2*(w*h+2*10*h))
	at := []Plane{{0, 2 * w}, {2 * w * h, 20}, {2*w*h + 20*h, 20}}
	m = media.Frame{Width: w, Height: h}
	if !f.SetPlanes(&m, buf, len(buf), at) || m.BitDepth != 10 || len(m.Planes[2]) != 20*h {
		t.Errorf("I422P10: %d bits, %d bytes", m.BitDepth, len(m.Planes[2]))
	}
	for _, bad := range [][]Plane{nil, at[:2], {{0, w}, at[1], at[2]}, {at[0], at[1], {at[2].Offset + 1, 20}}, {{-1, 2 * w}, at[1], at[2]}} {
		if f.SetPlanes(&m, buf, len(buf), bad) {
			t.Errorf("planes at %v", bad)
		}
	}
}
