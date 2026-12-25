package core

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"syscall/js"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/orient"
)

// The browser decodes to Go's pixels, nearly for a JPEG, and holds the page's
// thread for a few ms at a time. TestLiveBrowserImage runs it.
func TestInBrowserDecode(t *testing.T) {
	const w, h = 2000, 1500
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			o := m.PixOffset(x, y)
			m.Pix[o], m.Pix[o+1], m.Pix[o+2], m.Pix[o+3] = byte(x*255/w), byte(y*255/h), byte((x+y)*255/(w+h)), 255
		}
	}
	var opaque, clear, photo bytes.Buffer
	png.Encode(&opaque, m)
	jpeg.Encode(&photo, m, &jpeg.Options{Quality: 95})
	for i := 3; i < len(m.Pix); i += 4 {
		m.Pix[i] = byte(i / 4 % w * 255 / w)
	}
	png.Encode(&clear, m)

	type test struct {
		name string
		data []byte
		off  int // the most a channel may differ
	}
	tests := []test{{"png", opaque.Bytes(), 0}, {"png with alpha", clear.Bytes(), 1}, {"jpeg", photo.Bytes(), 4}}
	for o := byte(2); o <= 8; o++ {
		tests = append(tests, test{fmt.Sprint("jpeg of orientation ", o), withExif(photo.Bytes(), o), 4})
	}
	for _, c := range tests {
		t0 := time.Now()
		want, err := decodeUpright(c.data)
		if err != nil {
			t.Fatal(err)
		}
		here := time.Since(t0)

		mime, given, iw, ih := forBrowser(c.data)
		if mime == "" || iw != w || ih != h {
			t.Fatalf("%s: not for the browser: %q, %dx%d", c.name, mime, iw, ih)
		}
		stop, held := make(chan struct{}), make(chan time.Duration)
		go func() { // the longest that the page's thread was held
			turn := js.Global().Get("MessageChannel").New()
			next := make(chan struct{}, 1)
			on := js.FuncOf(func(js.Value, []js.Value) any { next <- struct{}{}; return nil })
			turn.Get("port1").Set("onmessage", on)
			longest := time.Duration(0)
			for {
				from := time.Now()
				turn.Get("port2").Call("postMessage", 0)
				<-next
				longest = max(longest, time.Since(from))
				select {
				case <-stop:
					held <- longest
					return
				default:
				}
			}
		}()
		t0 = time.Now()
		got, err := browserDecode(given, mime, w, h, orient.OfImage(c.data))
		all := time.Since(t0)
		stop <- struct{}{}
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		t.Logf("%s: Go %v; the browser %v, holding the page %v at most", c.name, here, all, <-held)
		if got.Width() != want.Width() || got.Height() != want.Height() {
			t.Fatalf("%s: %dx%d, want %dx%d", c.name, got.Width(), got.Height(), want.Width(), want.Height())
		}
		worst := 0
		for i, v := range got.Pix() {
			worst = max(worst, int(v)-int(want.Pix()[i]), int(want.Pix()[i])-int(v))
		}
		if worst > c.off {
			t.Errorf("%s: a pixel is %d off Go's, want %d at most", c.name, worst, c.off)
		}
	}
	if _, err := browserDecode([]byte("\x89PNG\r\n\x1a\nxx"), "image/png", 9, 9, orient.Turn{}); err == nil {
		t.Error("a broken image has no error")
	}
}
