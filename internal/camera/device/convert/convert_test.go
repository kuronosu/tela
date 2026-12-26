package convert

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/kuronosu/tela/internal/orient"
	"github.com/kuronosu/tela/internal/video/media"
)

// source is a picture of random samples with padded rows, and its planes, taken
// apart one byte at a time.
func source(f Format, w, h, pad int) (p Picture, want [3][]byte) {
	r := rand.New(rand.NewPCG(1, 2))
	cw := (w + 1) / 2
	p = Picture{Format: f, Width: w, Height: h}
	stride, rows := w+pad, h
	switch f {
	case YUYV, UYVY:
		stride = 4*cw + pad
	case NV12, I420:
		stride = 2*cw + pad
		rows = h + (h+1)/2
	}
	mem := make([]byte, stride*rows)
	for i := range mem {
		mem[i] = byte(r.Uint32())
	}
	at := func(i, y, x int) []byte { return append(want[i], mem[y*stride+x]) }
	for y := range h {
		for x := range w {
			switch f {
			case YUYV:
				want[0] = at(0, y, 2*x)
			case UYVY:
				want[0] = at(0, y, 2*x+1)
			default:
				want[0] = at(0, y, x)
			}
		}
	}
	ch := h
	if f == NV12 || f == I420 {
		ch = (h + 1) / 2
	}
	for y := range ch {
		for x := range cw {
			switch f {
			case YUYV:
				want[1], want[2] = at(1, y, 4*x+1), at(2, y, 4*x+3)
			case UYVY:
				want[1], want[2] = at(1, y, 4*x), at(2, y, 4*x+2)
			case NV12:
				want[1], want[2] = at(1, h+y, 2*x), at(2, h+y, 2*x+1)
			case I420:
				c := (stride + 1) / 2
				want[1] = append(want[1], mem[h*stride+y*c+x])
				want[2] = append(want[2], mem[h*stride+ch*c+y*c+x])
			}
		}
	}
	p.SetPlanes(mem, stride)
	return p, want
}

func TestFrame(t *testing.T) {
	var pool Pool
	for _, f := range []Format{I420, NV12, YUYV, UYVY} {
		for _, size := range [][3]int{{64, 4, 0}, {64, 4, 32}, {38, 5, 0}, {37, 5, 6}, {2, 2, 0}, {1, 1, 0}, {15, 3, 2}, {1280, 720, 0}} {
			w, h := size[0], size[1]
			p, want := source(f, w, h, size[2])
			p.Matrix, p.FullRange = media.MatrixBT709, true
			m, err := pool.Frame(&p)
			if err != nil {
				t.Errorf("%v %v: %v", f, size, err)
				continue
			}
			chroma := media.Chroma420
			if f == YUYV || f == UYVY {
				chroma = media.Chroma422
			}
			if m.Width != w || m.Height != h || m.Chroma != chroma || m.BitDepth != 8 || m.Matrix != media.MatrixBT709 || !m.FullRange {
				t.Errorf("%v %v: %dx%d, %v, %d bits, %v", f, size, m.Width, m.Height, m.Chroma, m.BitDepth, m.Matrix)
			}
			for i := range want {
				if !bytes.Equal(m.Planes[i], want[i]) || m.Stride[i] != len(want[i])/max(1, len(want[i])/[]int{w, (w + 1) / 2, (w + 1) / 2}[i]) {
					t.Errorf("%v %v: plane %d is wrong", f, size, i)
				}
			}
			m.Done()

			// Cut in its last sample, and in rows that are too short.
			last := len(p.Planes) - 1
			for p.Planes[last] == nil {
				last--
			}
			whole := p.Planes[last]
			need := len(whole) - size[2]
			if f == I420 {
				need = p.Stride[2]*((h+1)/2-1) + (w+1)/2
			}
			p.Planes[last] = whole[:need-1]
			if _, err := pool.Frame(&p); err == nil {
				t.Errorf("%v %v: a cut picture is whole", f, size)
			}
			p.Planes[last] = whole
			if p.Stride[0] = w - 1; f == YUYV || f == UYVY {
				p.Stride[0] = 2*w - 1
			}
			if _, err := pool.Frame(&p); err == nil {
				t.Errorf("%v %v: a stride of %d", f, size, p.Stride[0])
			}
		}
	}
	for _, p := range []Picture{{Format: YUYV}, {Format: 99, Width: 2, Height: 2}} {
		if _, err := pool.Frame(&p); err == nil {
			t.Errorf("%+v", p)
		}
	}
}

// A negative stride is a picture from the bottom up, in a packed format.
func TestBottomUp(t *testing.T) {
	for _, f := range []Format{YUYV, UYVY, NV12, I420} {
		for _, pad := range []int{0, 6} {
			p, want := source(f, 38, 5, pad)
			mem, stride := p.Planes[0], p.Stride[0]
			flipped := make([]byte, 0, len(mem))
			for y := range 5 {
				if len(mem) >= stride*5 {
					flipped = append(flipped, mem[stride*(4-y):][:stride]...)
				}
			}
			p.SetPlanes(flipped[:max(0, len(flipped)-pad)], -stride)
			m, err := new(Pool).Frame(&p)
			if f == NV12 || f == I420 {
				if err == nil {
					t.Errorf("%v from the bottom up", f)
				}
				continue
			}
			if err != nil {
				t.Errorf("%v: %v", f, err)
				continue
			}
			for i := range want {
				if !bytes.Equal(m.Planes[i], want[i]) {
					t.Errorf("%v with a padding of %d: plane %d is wrong", f, pad, i)
				}
			}
			p.Planes[0] = p.Planes[0][:len(p.Planes[0])-1]
			if _, err := new(Pool).Frame(&p); err == nil {
				t.Errorf("%v: a cut picture is whole", f)
			}
		}
	}
}

// What the memory holds is less than a picture: no plane leaves it.
func TestRGBA(t *testing.T) {
	var pool Pool
	for _, f := range []Format{RGBx, BGRx, BGR} {
		for _, w := range []int{1, 2, 5, 8} {
			for _, pad := range []int{0, 12} {
				const h = 3
				n := f.pixel()
				stride := n*w + pad
				mem, want := make([]byte, stride*h), []byte(nil)
				for i := range mem {
					mem[i] = byte(7*i + 1)
				}
				for y := range h {
					for x := range w {
						s := mem[y*stride+n*x:]
						if f != RGBx {
							want = append(want, s[2], s[1], s[0], 255)
						} else {
							want = append(want, s[0], s[1], s[2], 255)
						}
					}
				}
				p := Picture{Format: f, Width: w, Height: h}
				p.SetPlanes(mem, pad*stride/max(pad, 1)) // 0 without padding
				img, release, err := pool.RGBA(&p)
				if err != nil {
					t.Fatalf("%v %d+%d: %v", f, w, pad, err)
				}
				if img.Rect != image.Rect(0, 0, w, h) || !bytes.Equal(img.Pix, want) {
					t.Errorf("%v %d+%d: %v\n%v, want\n%v", f, w, pad, img.Rect, img.Pix, want)
				}
				release()
				// From the last row to the first.
				p.SetPlanes(mem, -stride)
				if img, _, err = pool.RGBA(&p); err != nil || !bytes.Equal(img.Pix[:4*w], want[4*w*(h-1):]) {
					t.Errorf("%v %d+%d upside down: %v", f, w, pad, err)
				}
				p.SetPlanes(mem[:len(mem)-pad-1], stride)
				if _, _, err := pool.RGBA(&p); err == nil {
					t.Errorf("%v %d+%d: one that is cut was read", f, w, pad)
				}
			}
		}
	}
	p := Picture{Format: NV12, Width: 2, Height: 2}
	if _, _, err := pool.RGBA(&p); err == nil {
		t.Error("NV12 was read as RGB")
	}
	p.Format = RGBx
	p.SetPlanes(make([]byte, 16), 0)
	if _, err := pool.Frame(&p); err == nil {
		t.Error("RGBx was read as planes")
	}
}

func TestTurn(t *testing.T) {
	var pool Pool
	quarter := orient.Turn{Swap: true, FlipX: true} // clockwise
	p := Picture{Format: RGBx, Width: 3, Height: 2, Turn: quarter}
	p.SetPlanes([]byte{1, 0, 0, 0, 2, 0, 0, 0, 3, 0, 0, 0, 4, 0, 0, 0, 5, 0, 0, 0, 6, 0, 0, 0}, 0)
	img, _, err := pool.RGBA(&p)
	if err != nil {
		t.Fatal(err)
	}
	var got []byte
	for i := 0; i < len(img.Pix); i += 4 {
		got = append(got, img.Pix[i])
	}
	if want := []byte{4, 1, 5, 2, 6, 3}; img.Rect != image.Rect(0, 0, 2, 3) || !bytes.Equal(got, want) {
		t.Errorf("%v %v, want %v", img.Rect, got, want)
	}
	p = Picture{Format: NV12, Width: 4, Height: 2, Turn: quarter}
	p.SetPlanes([]byte{1, 2, 3, 4, 5, 6, 7, 8, 10, 11, 20, 21}, 0)
	m, err := pool.Frame(&p)
	if err != nil {
		t.Fatal(err)
	}
	if m.Width != 2 || m.Height != 4 || !bytes.Equal(m.Planes[0], []byte{5, 1, 6, 2, 7, 3, 8, 4}) || !bytes.Equal(m.Planes[1], []byte{10, 20}) || !bytes.Equal(m.Planes[2], []byte{11, 21}) {
		t.Errorf("%dx%d %v", m.Width, m.Height, m.Planes)
	}
}

func TestSetPlanesShort(t *testing.T) {
	for _, f := range []Format{I420, NV12, YUYV, UYVY, MJPEG} {
		for n := range 40 {
			p := Picture{Format: f, Width: 6, Height: 4}
			p.SetPlanes(make([]byte, n), 0)
			_, err := new(Pool).Frame(&p)
			if full := map[Format]int{I420: 36, NV12: 36, YUYV: 48, UYVY: 48, MJPEG: 99}[f]; (err == nil) != (n >= full) {
				t.Errorf("%v of %d bytes: %v", f, n, err)
			}
		}
	}
}

// A frame's memory is used again after its release, and not before.
func TestPool(t *testing.T) {
	var pool Pool
	p, _ := source(YUYV, 64, 8, 0)
	a, _ := pool.Frame(&p)
	b, _ := pool.Frame(&p)
	if &a.Planes[0][0] == &b.Planes[0][0] {
		t.Fatal("two frames have the same memory")
	}
	was := &a.Planes[0][0]
	a.Done()
	c, _ := pool.Frame(&p)
	if &c.Planes[0][0] != was {
		t.Error("the memory of a released frame is not used again")
	}
	c.Done()
	for _, f := range []Format{I420, NV12, YUYV, UYVY} {
		p, _ := source(f, 64, 8, 0)
		if n := testing.AllocsPerRun(20, func() {
			m, _ := pool.Frame(&p)
			m.Done()
		}); n != 0 {
			t.Errorf("%v: %v allocations a frame", f, n)
		}
	}
}

// photo is a picture with detail, as a camera's has.
func photo(w, h int) *image.YCbCr {
	img := image.NewYCbCr(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio422)
	r := rand.New(rand.NewPCG(3, 4))
	for y := range h {
		for x := range w {
			v := 128 + 60*math.Sin(float64(x)/9)*math.Cos(float64(y)/13) + 20*math.Sin(float64(x*y)/3000) + float64(r.IntN(9))
			img.Y[img.YOffset(x, y)] = byte(v)
			img.Cb[img.COffset(x, y)] = byte(128 + 50*math.Sin(float64(x)/60))
			img.Cr[img.COffset(x, y)] = byte(128 + 50*math.Cos(float64(y)/40))
		}
	}
	return img
}

func encode(t testing.TB, img image.Image) []byte {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// segment returns where the segment of a marker is in a JPEG file.
func segment(t testing.TB, data []byte, marker byte) (from, to int) {
	for i := 2; i+4 <= len(data) && data[i] == 0xff; {
		n := i + 2 + int(data[i+2])<<8 + int(data[i+3])
		if data[i+1] == marker {
			return i, n
		}
		i = n
	}
	t.Fatalf("no segment %#x", marker)
	return 0, 0
}

func TestMJPEG(t *testing.T) {
	const w, h = 120, 50
	data := encode(t, photo(w, h))
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	want := img.(*image.YCbCr)
	from, to := segment(t, data, 0xc4)
	if !bytes.Equal(data[from:to], start[2:]) {
		t.Error("the Huffman tables are not those of the standard, which package jpeg writes")
	}
	bare := append(bytes.Clone(data[:from]), data[to:]...)
	noEnd := data[:len(data)-2]
	try := func(d []byte) (media.Frame, error) {
		return new(Pool).Frame(&Picture{Format: MJPEG, Width: w, Height: h, Planes: [3][]byte{d}})
	}
	for name, d := range map[string][]byte{
		"as it is": data, "without tables": bare, "without its end": noEnd, "zeros for its end": append(bytes.Clone(noEnd), make([]byte, 999)...),
		"rubbish after it": append(bytes.Clone(data), "\xff\xc4rubbish\xff\xd8"...),
	} {
		m, err := try(d)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if m.Width != w || m.Height != h || m.Chroma != media.Chroma420 || !m.FullRange || m.Matrix != media.MatrixBT601 || m.BitDepth != 8 {
			t.Errorf("%s: %dx%d %v %v %v", name, m.Width, m.Height, m.Chroma, m.FullRange, m.Matrix)
		}
		if !bytes.Equal(m.Planes[0], want.Y) || !bytes.Equal(m.Planes[1], want.Cb) || !bytes.Equal(m.Planes[2], want.Cr) || m.Stride != [3]int{want.YStride, want.CStride, want.CStride} {
			t.Errorf("%s: other samples", name)
		}
		m.Done()
	}
	for n := range len(data) - 4 { // cut anywhere before its last samples
		if _, err := try(data[:n]); err == nil {
			t.Errorf("cut after %d of %d bytes, it is whole", n, len(data))
		}
	}
	// A header that says 40000x50.
	big := bytes.Clone(data)
	sof, _ := segment(t, big, 0xc0)
	big[sof+7], big[sof+8] = 40000>>8, 40000&0xff
	if _, err := try(big); err == nil {
		t.Error("a picture of 40000x50 from a camera of 120x50")
	}

	gray := image.NewGray(image.Rect(0, 0, w, h))
	gray.SetGray(3, 3, color.Gray{200})
	if m, err := try(encode(t, gray)); err != nil || m.Chroma != media.ChromaMono || m.Planes[1] != nil {
		t.Errorf("a gray one: %v, %v", m.Chroma, err)
	}
}

func BenchmarkFrame(b *testing.B) {
	for _, f := range []Format{I420, NV12, YUYV, UYVY} {
		b.Run(f.String(), func(b *testing.B) {
			p, _ := source(f, 1280, 720, 0)
			var pool Pool
			b.ReportAllocs()
			for b.Loop() {
				m, _ := pool.Frame(&p)
				m.Done()
			}
		})
	}
	b.Run("MJPEG", func(b *testing.B) {
		data := encode(b, photo(1280, 720))
		b.Logf("%d bytes", len(data))
		p := Picture{Format: MJPEG, Width: 1280, Height: 720, Planes: [3][]byte{data}}
		var pool Pool
		b.ReportAllocs()
		for b.Loop() {
			if _, err := pool.Frame(&p); err != nil {
				b.Fatal(err)
			}
		}
	})
}
