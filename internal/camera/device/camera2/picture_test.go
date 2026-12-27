package camera2

import (
	"errors"
	"testing"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/planes"
)

// The three layouts that phones have give the same picture.
func TestPicture(t *testing.T) {
	const w, h, stride = 8, 4, 12
	y := make([]byte, stride*h)
	for i := range y {
		y[i] = byte(i)
	}
	cb := func(x, y int) byte { return byte(100 + 10*y + x) }
	cr := func(x, y int) byte { return byte(200 + 10*y + x) }
	base := picture{width: w, height: h, y: y, yStride: stride, stride: stride}
	nv12, nv21, i420 := base, base, base
	nv12.chroma, nv12.step, nv12.v = make([]byte, stride*h/2), 2, 1
	nv21.chroma, nv21.step, nv21.u = make([]byte, stride*h/2), 2, 1
	i420.step, i420.uv = 1, [2][]byte{make([]byte, stride*h/2), make([]byte, stride*h/2)}
	for y := range h / 2 {
		for x := range w / 2 {
			at := y * stride
			nv12.chroma[at+2*x], nv12.chroma[at+2*x+1] = cb(x, y), cr(x, y)
			nv21.chroma[at+2*x+1], nv21.chroma[at+2*x] = cb(x, y), cr(x, y)
			i420.uv[0][at+x], i420.uv[1][at+x] = cb(x, y), cr(x, y)
		}
	}
	for what, p := range map[string]*picture{"NV12": &nv12, "NV21": &nv21, "I420": &i420} {
		var m media.Frame
		if err := p.copy(&m, new(planes.Pool), 1); err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		// The last row is the first column.
		if m.Width != h || m.Height != w || m.Planes[0][0] != y[stride*(h-1)] ||
			m.Planes[1][0] != cb(0, 1) || m.Planes[2][0] != cr(0, 1) || m.Planes[1][m.Stride[1]+1] != cb(1, 0) {
			t.Errorf("%s: %dx%d, first samples %d %d %d", what, m.Width, m.Height, m.Planes[0][0], m.Planes[1][0], m.Planes[2][0])
		}
	}
	nv12.v = 5
	if err := nv12.copy(new(media.Frame), new(planes.Pool), 0); err == nil {
		t.Error("a layout that nobody has")
	}
	i420.height = 40
	if err := i420.copy(new(media.Frame), new(planes.Pool), 0); err == nil {
		t.Error("planes that are too small")
	}
}

func TestSpace(t *testing.T) {
	for s, want := range map[int32]struct {
		m    media.Matrix
		full bool
	}{
		0:         {media.MatrixBT601, true},
		0x101:     {media.MatrixBT601, true},  // HAL_DATASPACE_JFIF
		0x102:     {media.MatrixBT601, false}, // HAL_DATASPACE_BT601_625
		146931712: {media.MatrixBT601, true},  // ADATASPACE_JFIF
		281149440: {media.MatrixBT601, false}, // ADATASPACE_BT601_625
		142671872: {media.MatrixBT709, true},  // ADATASPACE_SRGB
		298188800: {media.MatrixBT2020, false},
	} {
		if m, full := space(s); m != want.m || full != want.full {
			t.Errorf("%#x: %v, full %t; want %v, %t", s, m, full, want.m, want.full)
		}
	}
}

func TestErrors(t *testing.T) {
	for _, c := range []struct{ got, want error }{
		{problem("open", codeInUse), device.ErrInUse}, {problem("open", codeNotAllowed), device.ErrPermission},
		{problem("open", codeDisabled), device.ErrPermission}, {problem("open", codeNoCamera), device.ErrNoCamera},
		{failure(errorInUse), device.ErrInUse}, {failure(errorDisabled), device.ErrPermission},
	} {
		if !errors.Is(c.got, c.want) {
			t.Errorf("%v is not %v", c.got, c.want)
		}
	}
	if err := failure(4); errors.Is(err, device.ErrInUse) || errors.Is(err, device.ErrPermission) {
		t.Errorf("a device that failed: %v", err)
	}
	if n := name(device.Back, 0) + ", " + name(device.Front, 1); n != "Back camera, Front camera 2" {
		t.Error(n)
	}
}
