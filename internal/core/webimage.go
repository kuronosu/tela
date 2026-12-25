package core

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/webp"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/orient"
)

// Images that a browser decodes (ADR-374).
//
// A browser's program has one thread, which decodes a photo of 4 megapixels in
// 100 ms and draws nothing meanwhile. The browser does it on its own threads. So
// a large image in a window is an asset without pixels at first (imageWait): it
// has its size, from the header, so the layout is the final one, and paints
// nothing. The asset with the pixels takes its place in the cache and in what
// shows it. The window's first frame waits for its images as for its fonts
// (awaitsFonts).
//
// Small images are not worth a frame without them, and a tree without a window
// (a print, the page that a server makes) is drawn at once: both are decoded
// here, and so is what the browser cannot decode as Go does.

// browserDecode decodes an image of w x h, turns it, and blocks: nil where there is
// no browser.
var browserDecode func(data []byte, mime string, w, h int, turn orient.Turn) (*gfx.Image, error)

// laterPixels is the least that a browser decodes: 256 x 256 take 4 ms here.
const laterPixels = 1 << 16

// imageWait is what an asset without its pixels waits for. assets.mu guards what
// changes.
type imageWait struct {
	w, h int
	data []byte
	name string // before the error

	key  any // in the cache, nil for none
	gen  uint64
	done bool
	to   *imageAsset
	err  error
	then []func()
}

// decodeLater returns the asset of an image that the browser decodes, or nil
// for one to decode here.
func decodeLater(data []byte, name string) *imageAsset {
	if browserDecode == nil {
		return nil
	}
	mime, given, w, h := forBrowser(data)
	if mime == "" || w*h < laterPixels {
		return nil
	}
	turn := orient.OfImage(data)
	a := &imageAsset{cost: 4 * w * h, wait: &imageWait{data: data, name: "the image "}}
	a.wait.w, a.wait.h = turn.Size(w, h)
	if name != "" {
		a.wait.name = fmt.Sprintf("image %q ", name)
	}
	decode := browserDecode
	go func() {
		img, err := decode(given, mime, w, h, turn)
		if err != nil {
			a.decodeNow() // which has the error to tell, if it is the image's
			return
		}
		a.arrived(rasterAsset(img), nil)
	}()
	return a
}

// decodeNow decodes the image here, unless it is decoded.
func (a *imageAsset) decodeNow() (*imageAsset, error) {
	w := a.wait
	assets.mu.Lock()
	done, data := w.done, w.data
	assets.mu.Unlock()
	if !done {
		if img, err := decodeUpright(data); err != nil {
			a.arrived(nil, fmt.Errorf("%scannot be decoded: %v", w.name, err))
		} else {
			a.arrived(rasterAsset(img), nil)
		}
	}
	return w.to, w.err
}

// arrived puts what was decoded in the place of a. From any goroutine; the first
// one counts.
func (a *imageAsset) arrived(to *imageAsset, err error) {
	w := a.wait
	assets.mu.Lock()
	if w.done {
		assets.mu.Unlock()
		return
	}
	w.done, w.to, w.err, w.data = true, to, err, nil
	if s := assets.slots[w.key]; w.key != nil && s != nil && s.weak.Value() == a {
		if a.kept {
			assets.unlink(a)
		}
		delete(assets.slots, w.key)
		_, _ = assets.store(w.key, to, err, w.gen)
	}
	then := w.then
	w.then = nil
	assets.mu.Unlock()
	for _, f := range then {
		f()
	}
}

// awaitImage calls then on the UI thread once a's image is decoded, or could not
// be.
func (t *Tree) awaitImage(a *imageAsset, then func(to *imageAsset, err error)) {
	w := a.wait
	t.imagesAwaited++
	post := func() {
		t.enqueue(update{post: func() {
			t.imagesAwaited--
			then(w.to, w.err)
			t.dirty() // the first frame may wait for it
		}})
	}
	assets.mu.Lock()
	done := w.done
	if !done {
		w.then = append(w.then, post)
	}
	assets.mu.Unlock()
	if done {
		post()
	}
}

// bgImage returns the image of a background or a mask that is being painted, for
// a, which has no pixels; nil if it has none yet: then everything is painted
// again when it has. A box's inputs do not tell that a url() has another image.
func (t *Tree) bgImage(a *imageAsset) *imageAsset {
	if t.wv == nil {
		to, _ := a.decodeNow()
		return to
	}
	if !t.bgAwaited[a] {
		if t.bgAwaited == nil {
			t.bgAwaited = map[*imageAsset]bool{}
		}
		t.bgAwaited[a] = true
		t.awaitImage(a, func(to *imageAsset, _ error) {
			delete(t.bgAwaited, a)
			t.bgHere = append(t.bgHere, to)
			t.lay.needFull = true
			t.requestRepaint()
		})
	}
	return nil
}

// forBrowser returns the type of an image that a browser decodes to the pixels
// that Go does, what to give it, and its size; mime is "" for any other. A JPEG goes
// without its Exif data, and a PNG or a WebP that has it does not go: Tela says how
// an image is turned (orient.OfImage), not each browser.
func forBrowser(data []byte) (mime string, given []byte, w, h int) {
	var conf image.Config
	var err error
	r := bytes.NewReader(data)
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		mime = "image/png"
		for at := 8; ; { // the chunks before the pixels
			if len(data)-at < 12 {
				return "", nil, 0, 0
			}
			kind := string(data[at+4 : at+8])
			if kind == "IDAT" {
				break
			}
			if kind == "eXIf" || kind == "acTL" { // Exif, or moving
				return "", nil, 0, 0
			}
			n := int64(binary.BigEndian.Uint32(data[at:])) + 12
			if n > int64(len(data)-at) {
				return "", nil, 0, 0
			}
			at += int(n)
		}
		conf, err = png.DecodeConfig(r)
	case bytes.HasPrefix(data, []byte{0xff, 0xd8}):
		mime = "image/jpeg"
		conf, err = jpeg.DecodeConfig(r)
		data = withoutExif(data)
	case len(data) >= 21 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		mime = "image/webp"
		if string(data[12:16]) == "VP8X" && data[20]&(0x08|0x02) != 0 { // Exif, or moving
			return "", nil, 0, 0
		}
		conf, err = webp.DecodeConfig(r)
	}
	if mime == "" || err != nil || conf.ColorModel == color.CMYKModel || conf.Width <= 0 || conf.Height <= 0 {
		return "", nil, 0, 0
	}
	return mime, data, conf.Width, conf.Height
}

// withoutExif returns a JPEG without its Exif segments, or as it is.
func withoutExif(data []byte) []byte {
	out := data
	for at := 2; at+4 <= len(out) && out[at] == 0xff; {
		m := out[at+1]
		if m == 0xff { // fill
			at++
			continue
		}
		if m == 0xda || m < 0xc0 || m >= 0xd0 && m <= 0xd9 {
			break // the pixels, or not a segment
		}
		end := at + 2 + int(binary.BigEndian.Uint16(out[at+2:]))
		if end > len(out) {
			break
		}
		if m == 0xe1 && bytes.HasPrefix(out[at+4:end], []byte("Exif\x00")) {
			out = append(out[:at:at], out[end:]...)
			continue
		}
		at = end
	}
	return out
}
