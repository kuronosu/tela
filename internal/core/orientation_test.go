package core

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"testing"
	"testing/fstest"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/headless"
)

// withExif returns a JPEG or a PNG with an Exif orientation.
func withExif(data []byte, o byte) []byte {
	tiff := append([]byte("MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00"), o, 0, 0, 0, 0, 0, 0)
	if data[0] == 0xff {
		s := append([]byte{0xff, 0xd8, 0xff, 0xe1, 0, byte(8 + len(tiff))}, "Exif\x00\x00"...)
		return append(append(s, tiff...), data[2:]...)
	}
	c := append([]byte{0, 0, 0, byte(len(tiff))}, "eXIf"...)
	c = append(c, tiff...)
	c = binary.BigEndian.AppendUint32(c, crc32.ChecksumIEEE(c[4:]))
	return append(append(data[:33:33], c...), data[33:]...)
}

// corners is a picture whose quarters are red, green, blue and yellow.
func corners(w, h int) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for i, c := range []color.RGBA{{R: 255, A: 255}, {G: 255, A: 255}, {B: 255, A: 255}, {R: 255, G: 255, A: 255}} {
		x, y := i%2*w/2, i/2*h/2
		draw.Draw(m, image.Rect(x, y, x+w/2, y+h/2), image.NewUniform(c), image.Point{}, draw.Src)
	}
	return m
}

// quarters names the colors of the quarters of m in r.
func quarters(m *image.RGBA, r image.Rectangle) string {
	s := ""
	for i := range 4 {
		c := m.RGBAAt(r.Min.X+(1+2*(i%2))*r.Dx()/4, r.Min.Y+(1+2*(i/2))*r.Dy()/4)
		switch {
		case c.R > 200 && c.G > 200 && c.B < 50:
			s += "Y"
		case c.R > 200 && c.G < 50 && c.B < 50:
			s += "R"
		case c.G > 200 && c.R < 50 && c.B < 50:
			s += "G"
		case c.B > 200 && c.R < 50 && c.G < 50:
			s += "B"
		default:
			s += "?"
		}
	}
	return s
}

// The quarters of a picture for each Exif orientation, as Chromium 159 shows them.
var exifQuarters = []string{1: "RGBY", "GRYB", "YBGR", "BYRG", "RBGY", "BRYG", "YGBR", "GYRB"}

// A photo is shown as its Exif data says, in an Img and in a background, and has
// the size that it is shown with (ADR-423).
func TestExifOrientation(t *testing.T) {
	const w, h = 64, 32
	var j bytes.Buffer
	if err := jpeg.Encode(&j, corners(w, h), &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	for name, plain := range map[string][]byte{"JPEG": j.Bytes(), "PNG": pngOf(t, corners(w, h))} {
		for o := 1; o <= 8; o++ {
			want, iw, ih := exifQuarters[o], w, h
			if o >= 5 {
				iw, ih = h, w
			}
			resetAssets()
			t.Cleanup(resetAssets)
			RegisterAssets(fstest.MapFS{"photo": {Data: withExif(plain, byte(o))}})
			tr := newTestTree(t, 200, 100, div(Class("flex items-start"),
				img(Key("img"), SrcPath("photo")),
				div(Key("bg"), Class("size-16 bg-[url(photo)] bg-no-repeat")),
			), nil)
			fb := image.NewRGBA(image.Rect(0, 0, 200, 100))
			dl, _ := tr.Frame()
			raster.NewRenderer().Render(fb, dl, raster.Options{})
			b := tr.elemBounds(keyed(tr, "img"))
			if b.Width() != float32(iw) || b.Height() != float32(ih) {
				t.Errorf("%s of orientation %d: an Img of %vx%v, want %dx%d", name, o, b.Width(), b.Height(), iw, ih)
			}
			if got := quarters(fb, image.Rect(0, 0, iw, ih)); got != want {
				t.Errorf("%s of orientation %d: an Img shows %s, want %s", name, o, got, want)
			}
			if got := quarters(fb, image.Rect(iw, 0, 2*iw, ih)); got != want {
				t.Errorf("%s of orientation %d: a background shows %s, want %s", name, o, got, want)
			}
		}
	}
}

// So is one that the browser decodes, whose size is known before.
func TestBrowserImageTurned(t *testing.T) {
	var j bytes.Buffer
	if err := jpeg.Encode(&j, corners(400, 200), &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	for o := 1; o <= 8; o++ {
		r := image.Rect(0, 0, 400, 200)
		if o >= 5 {
			r = image.Rect(0, 0, 200, 400)
		}
		answer := slowBrowser(t)
		b := headless.New(headless.Options{Size: platform.Size{W: 400, H: 400}})
		h, err := NewHost(b, Options{Root: img(Key("i"), Class("block"), SrcBytes(withExif(j.Bytes(), byte(o))))})
		if err != nil {
			t.Fatal(err)
		}
		x := &winHarness{t: t, b: b, h: h}
		x.drain()
		if got, want := h.Tree().elemBounds(keyed(h.Tree(), "i")), (gfx.Rect{X1: float32(r.Max.X), Y1: float32(r.Max.Y)}); got != want {
			t.Errorf("orientation %d: %v before its pixels, want %v", o, got, want)
		}
		answer <- nil
		x.awaitImages()
		if got := quarters(h.main.fb, r); got != exifQuarters[o] {
			t.Errorf("orientation %d: it shows %s, want %s", o, got, exifQuarters[o])
		}
		h.stopTimer()
	}
}
