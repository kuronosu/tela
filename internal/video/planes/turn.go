package planes

import (
	"github.com/kuronosu/tela/internal/orient"
	"github.com/kuronosu/tela/internal/video/media"
)

// Turn puts in f its picture turned by t, in the memory of the pool, and gives
// the other one back to its decoder. A frame whose planes are too short for its
// size stays as it is.
//
// The planes are turned, on the goroutine that decodes, and not the drawing, on
// that of the UI. A 1080p frame of 4:2:0 takes 1.5 ms (4 ms in a browser) and one of
// 2160p 7.5 (orient's BenchmarkCopy). A GPU would draw it turned for nothing, but
// the CPU rasterizer takes 3 to 12 ms more for the first, and 17 to 80 for the other.
//
// The chroma of an odd side is one sample of the luma off once it is mirrored.
func Turn(f *media.Frame, t orient.Turn, pool *Pool) {
	if t == (orient.Turn{}) {
		return
	}
	size, n := 1, 3
	if f.BitDepth > 8 {
		size = 2
	}
	switch f.Chroma {
	case media.ChromaMono:
		n = 1
	case media.RGBA:
		size, n = 4, 1
	}
	var w, h [3]int
	total := 0
	for i := range n {
		w[i], h[i] = f.Width, f.Height
		if i > 0 && (f.Chroma == media.Chroma420 || f.Chroma == media.Chroma422) {
			w[i] = (w[i] + 1) / 2
		}
		if i > 0 && (f.Chroma == media.Chroma420 || f.Chroma == media.Chroma440) {
			h[i] = (h[i] + 1) / 2
		}
		if _, ok := part(f.Planes[i], f.Stride[i], 0, 0, size*w[i], h[i]); !ok {
			return
		}
		total += size * w[i] * h[i]
	}
	buf := pool.Get(total)
	m := *f
	m.Planes, m.Stride = [3][]byte{}, [3]int{}
	at := 0
	for i := range n {
		tw, _ := t.Size(w[i], h[i])
		end := at + size*w[i]*h[i]
		m.Planes[i], m.Stride[i] = buf[at:end:end], size*tw
		t.Copy(m.Planes[i], m.Stride[i], f.Planes[i], f.Stride[i], w[i], h[i], size)
		at = end
	}
	m.Width, m.Height = t.Size(f.Width, f.Height)
	if t.Swap {
		switch f.Chroma {
		case media.Chroma422:
			m.Chroma = media.Chroma440
		case media.Chroma440:
			m.Chroma = media.Chroma422
		}
	}
	f.Done()
	m.Release = func() { pool.Put(buf) }
	*f = m
}
