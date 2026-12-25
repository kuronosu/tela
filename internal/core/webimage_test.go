package core

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/orient"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/headless"
)

func plainImage(w, h int, c color.NRGBA) *image.NRGBA {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(m.Pix); i += 4 {
		m.Pix[i], m.Pix[i+1], m.Pix[i+2], m.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	return m
}

func pngOf(t *testing.T, m image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// slowBrowser stands for a browser whose decoder answers when the test says so,
// with an error or as Go.
func slowBrowser(t *testing.T) (answer chan error) {
	t.Helper()
	resetAssets()
	answer = make(chan error)
	browserDecode = func(data []byte, _ string, _, _ int, turn orient.Turn) (*gfx.Image, error) {
		if err := <-answer; err != nil {
			return nil, err
		}
		img, err := decodeImage(data)
		if err != nil {
			return nil, err
		}
		return gfx.NewTurnedImage(img, turn), nil
	}
	t.Cleanup(func() { browserDecode = nil; resetAssets() })
	return answer
}

func (x *winHarness) awaitImages() {
	x.t.Helper()
	waitFor(x.t, "the images are here", func() bool { x.drain(); return x.h.Tree().imagesAwaited == 0 })
	x.drain()
}

// An image that a browser decodes has its size at once and its pixels later, in
// an Img, a background and a mask, and the first frame waits for it.
func TestBrowserImage(t *testing.T) {
	red := pngOf(t, plainImage(300, 260, color.NRGBA{R: 255, A: 255}))
	for _, c := range []struct {
		name string
		node func() Node
	}{
		{"img", func() Node { return img(Key("i"), Class("block"), SrcBytes(red)) }},
		{"path", func() Node { return img(Key("i"), Class("block"), SrcPath("red.png")) }},
		{"background", func() Node { return div(Key("i"), Class("w-[300px] h-[260px] bg-[url(/red.png)]")) }},
	} {
		for _, late := range []bool{false, true} {
			for _, fail := range []error{nil, errors.New("not today")} {
				answer := slowBrowser(t)
				RegisterAssets(fstest.MapFS{"red.png": {Data: red}})
				b := headless.New(headless.Options{Size: platform.Size{W: 400, H: 300}})
				h, err := NewHost(b, Options{Root: div(c.node(), div(Key("after"), Class("h-2")))})
				if err != nil {
					t.Fatal(err)
				}
				x := &winHarness{t: t, b: b, h: h}
				x.drain()
				if n := h.Presents(); n != 0 {
					t.Errorf("%s: %d frames before the image, want none", c.name, n)
				}
				tr := h.Tree()
				if y := tr.elemBounds(keyed(tr, "after")).Y0; y != 260 {
					t.Errorf("%s: what comes after is at %v before the image, want 260", c.name, y)
				}
				if late {
					h.main.fontsLate = true // as after fontHold
					h.Window().RequestFrame()
					x.drain()
					if n := h.Presents(); n != 1 {
						t.Errorf("%s: %d frames when the wait is over, want 1", c.name, n)
					}
				}
				answer <- fail
				x.awaitImages()
				if got := h.main.fb.RGBAAt(150, 130); got != (color.RGBA{R: 255, A: 255}) {
					t.Errorf("%s, late %v, the browser's error %v: the pixel is %v, want red", c.name, late, fail, got)
				}
				if n := mediaDecodes(); n != 1 {
					t.Errorf("%s: %d decodes, want 1", c.name, n)
				}
				h.stopTimer()
			}
		}
	}
}

// What is not decoded later: a small image, and any in a tree without a window,
// also one that a window waits for.
func TestBrowserImageNow(t *testing.T) {
	answer := slowBrowser(t)
	red, small := pngOf(t, plainImage(300, 260, color.NRGBA{R: 255, A: 255})), pngOf(t, plainImage(20, 20, color.NRGBA{R: 255, A: 255}))
	b := headless.New(headless.Options{Size: platform.Size{W: 400, H: 300}})
	h, err := NewHost(b, Options{Root: div(img(SrcBytes(small)))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.stopTimer)
	x := &winHarness{t: t, b: b, h: h}
	x.drain()
	if h.Presents() != 1 {
		t.Error("the first frame waits for a small image")
	}
	h2, err := NewHost(headless.New(headless.Options{}), Options{Root: img(Key("i"), SrcBytes(red))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h2.stopTimer)
	if h2.Tree().imagesAwaited != 1 {
		t.Error("the window does not wait for a large image")
	}
	tr := newTestTree(t, 400, 300, img(Key("i"), SrcBytes(red)), nil)
	tr.Frame()
	if keyed(tr, "i").box.img == nil {
		t.Error("a tree without a window has no image")
	}
	answer <- nil
}

// An image that nobody can decode is reported, and takes no room.
func TestBrowserImageBroken(t *testing.T) {
	answer := slowBrowser(t)
	bad := pngOf(t, plainImage(300, 260, color.NRGBA{R: 255, A: 255}))
	bad[len(bad)-30] ^= 0xff
	b := headless.New(headless.Options{Size: platform.Size{W: 400, H: 300}})
	h, err := NewHost(b, Options{Root: img(Key("i"), SrcBytes(bad))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.stopTimer)
	var log []string
	h.Tree().log = func(s string) { log = append(log, s) }
	x := &winHarness{t: t, b: b, h: h}
	x.drain()
	answer <- nil
	x.awaitImages()
	if w := h.Tree().elemBounds(keyed(h.Tree(), "i")).Height(); w != 0 {
		t.Errorf("the image is %v high, want 0", w)
	}
	if s := strings.Join(log, "\n"); !strings.Contains(s, "the image cannot be decoded") {
		t.Errorf("the log is %q", s)
	}
}

// A browser is given what it decodes as Go does: no Exif data, by which it would
// turn the image.
func TestForBrowser(t *testing.T) {
	m := plainImage(300, 260, color.NRGBA{R: 255, A: 255})
	var j bytes.Buffer
	if err := jpeg.Encode(&j, m, nil); err != nil {
		t.Fatal(err)
	}
	exif := append([]byte{0xff, 0xd8, 0xff, 0xe1, 0, 10}, "Exif\x00\x00xx"...)
	turned := append(exif, j.Bytes()[2:]...)
	if mime, given, w, h := forBrowser(turned); mime != "image/jpeg" || w != 300 || h != 260 || !bytes.Equal(given, j.Bytes()) {
		t.Errorf("a JPEG with Exif data: %s, %dx%d, without it: %v", mime, w, h, bytes.Equal(given, j.Bytes()))
	}
	p := pngOf(t, m)
	if mime, given, _, _ := forBrowser(p); mime != "image/png" || !bytes.Equal(given, p) {
		t.Errorf("a PNG: %q", mime)
	}
	chunk := binary.BigEndian.AppendUint32(nil, 0)
	chunk = append(append(chunk, "eXIf"...), 0, 0, 0, 0)
	if mime, _, _, _ := forBrowser(append(append(p[:33:33], chunk...), p[33:]...)); mime != "" {
		t.Errorf("a PNG with Exif data: %q, want Go's", mime)
	}
	for cut := range min(len(p), 80) { // no panic
		forBrowser(p[:cut])
		forBrowser(turned[:cut])
	}
}

// An image that takes the place of another one, or of none, has the room of its
// own size.
func TestImageChangesSize(t *testing.T) {
	big, small := pngOf(t, plainImage(300, 260, color.NRGBA{A: 255})), pngOf(t, plainImage(30, 20, color.NRGBA{A: 255}))
	for _, class := range []string{"", "block", "block w-10"} {
		var set Setter[[]byte]
		tr := newTestTree(t, 400, 300, Component(func() Node {
			data, s := UseState(big)
			set = s
			return div(Class("flex flex-col items-start"), div(img(Key("i"), Class(class), SrcBytes(data))), div(Key("after"), Class("h-2")))
		}), nil)
		tr.Frame()
		for _, data := range [][]byte{small, big, []byte("no image"), small} {
			set.Set(data)
			tr.Frame()
			got := tr.elemBounds(keyed(tr, "i"))
			fresh := newTestTree(t, 400, 300, div(Class("flex flex-col items-start"), div(img(Key("i"), Class(class), SrcBytes(data)))), nil)
			fresh.Frame()
			if want := fresh.elemBounds(keyed(fresh, "i")); got != want {
				t.Errorf("%q: an image of %d bytes is in %v, want %v", class, len(data), got, want)
			}
		}
	}
}
