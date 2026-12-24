package camera

import (
	"image"
	"image/color"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/telatest"
)

// yuv is a white picture whose planes have rows with padding.
func yuv(w, h int, release func()) device.Frame {
	m := media.Frame{Width: w, Height: h, BitDepth: 8, Matrix: media.MatrixBT709, Release: release}
	for i := range m.Planes {
		ph, v := h, byte(235)
		if i > 0 {
			ph, v = (h+1)/2, 128
		}
		m.Stride[i] = w + 8
		m.Planes[i] = make([]byte, (w+8)*ph)
		for j := range m.Planes[i] {
			m.Planes[i][j] = v
		}
	}
	return device.Frame{Frame: m}
}

// TestDropped is the promise of OnFrame and of the memory: while it reads one
// picture the others are dropped, and none but the last ones is held.
func TestDropped(t *testing.T) {
	var c *Camera
	hold, reading := make(chan bool), make(chan int, 100)
	app := telatest.MountFunc(t, func() tela.Node {
		c = UseCamera(StartClosed(), OnFrame(func(f *Frame) { reading <- f.Width; <-hold }))
		return c.View()
	})
	c.mu.Lock()
	gen := c.gen
	c.mu.Unlock()
	var held atomic.Int32
	give := func(w int) {
		held.Add(1)
		c.frame(gen, yuv(w, 10, func() { held.Add(-1) }))
	}
	give(20)
	if w := <-reading; w != 20 {
		t.Fatalf("it reads %d", w)
	}
	for i := range 50 {
		give(30 + i)
	}
	if len(reading) != 0 {
		t.Error("it reads two at a time")
	}
	// The one it reads, the last, and those of the texture.
	atMost := func(n int32) {
		t.Helper()
		for start := time.Now(); held.Load() > n; time.Sleep(time.Millisecond) {
			if time.Since(start) > 5*time.Second {
				t.Fatalf("%d pictures are held", held.Load())
			}
		}
	}
	atMost(5)
	hold <- true
	for start := time.Now(); ; time.Sleep(time.Millisecond) {
		c.mu.Lock()
		busy := c.reading
		c.mu.Unlock()
		if !busy {
			break
		}
		if time.Since(start) > 5*time.Second {
			t.Fatal("it still reads")
		}
	}
	give(90)
	if w := <-reading; w != 90 {
		t.Errorf("then it reads %d, not the next one", w)
	}
	hold <- true
	c.Close()
	app.Close()
	atMost(0)
	give(91) // a late one, of a camera that was closed
	atMost(0)
}

func TestPlanes(t *testing.T) {
	p := &picture{Frame: yuv(21, 11, nil)}
	f := &Frame{Width: 21, Height: 11, p: p}
	if g := f.Gray(); g.GrayAt(20, 10).Y != 235 || &g.Pix[0] != &p.Planes[0][0] {
		t.Errorf("gray %d, or a copy", g.GrayAt(20, 10).Y)
	}
	img := f.Image()
	if img.Rect != image.Rect(0, 0, 21, 11) || img.RGBAAt(20, 10) != (color.RGBA{255, 255, 255, 255}) {
		t.Errorf("%v, %v", img.Rect, img.RGBAAt(20, 10))
	}
}
