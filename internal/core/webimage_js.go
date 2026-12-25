package core

import (
	"errors"
	"fmt"
	"sync"
	"syscall/js"
	"time"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/orient"
)

func init() { browserDecode = decodeInBrowser }

// decodeInBrowser decodes an image with createImageBitmap, which every page has,
// secure or not, and takes its pixels from a canvas some rows at a time, so that
// the page's thread is not held for more than 2 or 3 ms. The canvas turns them.
func decodeInBrowser(data []byte, mime string, w, h int, turn orient.Turn) (img *gfx.Image, err error) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(js.Error)
			if !ok {
				panic(r)
			}
			img, err = nil, e
		}
	}()
	if !canvasTells() {
		return nil, errors.New("the browser does not tell the pixels of a canvas")
	}
	g := js.Global()
	src := g.Get("Uint8Array").New(len(data))
	js.CopyBytesToJS(src, data)
	bitmap, err := settled(g.Call("createImageBitmap",
		g.Get("Blob").New([]any{src}, map[string]any{"type": mime}), map[string]any{"colorSpaceConversion": "none"}))
	if err != nil {
		return nil, err
	}
	defer bitmap.Call("close")
	if bw, bh := bitmap.Get("width").Int(), bitmap.Get("height").Int(); bw != w || bh != h {
		return nil, fmt.Errorf("the browser decodes %dx%d of %dx%d", bw, bh, w, h)
	}
	tw, th := turn.Size(w, h)
	rows := min(max(150_000/tw, 1), th)
	c := canvas2D(tw, rows)
	c.Set("imageSmoothingEnabled", false)
	m := canvasTurn(turn, tw, th)
	// A message comes sooner than a timer, also in a tab that is not shown.
	channel := g.Get("MessageChannel").New()
	next := make(chan struct{}, 1)
	on := js.FuncOf(func(js.Value, []js.Value) any { next <- struct{}{}; return nil })
	defer on.Release()
	channel.Get("port1").Set("onmessage", on)
	defer channel.Get("port1").Call("close")

	pix, opaque := make([]byte, 4*tw*th), true
	for y := 0; y < th; y += rows {
		n := min(rows, th-y)
		c.Call("setTransform", 1, 0, 0, 1, 0, 0)
		c.Call("clearRect", 0, 0, tw, rows)
		// The part of the bitmap that these rows show.
		at := y
		if turn.FlipY {
			at = th - y - n
		}
		sx, sy, sw, sh := 0, at, w, n
		if turn.Swap {
			sx, sy, sw, sh = at, 0, n, h
		}
		c.Call("setTransform", m[0], m[1], m[2], m[3], m[4], m[5]-y)
		c.Call("drawImage", bitmap, sx, sy, sw, sh, sx, sy, sw, sh)
		part := pix[4*tw*y : 4*tw*(y+n)]
		if js.CopyBytesToGo(part, c.Call("getImageData", 0, 0, tw, n).Get("data")) != len(part) {
			return nil, errors.New("pixels are missing")
		}
		opaque = premultiply(part) && opaque
		channel.Get("port2").Call("postMessage", 0)
		<-next
	}
	return gfx.NewImageNoCopy(tw, th, pix, opaque), nil
}

// canvasTurn is the matrix of a canvas that turns a picture to one of w x h.
func canvasTurn(t orient.Turn, w, h int) (m [6]int) {
	x, y := 1, 1
	if t.FlipX {
		x, m[4] = -1, w
	}
	if t.FlipY {
		y, m[5] = -1, h
	}
	if t.Swap {
		m[1], m[2] = y, x
	} else {
		m[0], m[3] = x, y
	}
	return m
}

// premultiply does it to pixels, and reports whether they are all opaque.
func premultiply(pix []byte) (opaque bool) {
	opaque = true
	for i := 0; i+3 < len(pix); i += 4 {
		if a := uint32(pix[i+3]); a != 255 {
			opaque = false
			for j := i; j < i+3; j++ {
				pix[j] = uint8((uint32(pix[j])*a + 127) / 255)
			}
		}
	}
	return opaque
}

func canvas2D(w, h int) js.Value {
	return js.Global().Get("OffscreenCanvas").New(w, h).Call("getContext", "2d", map[string]any{"willReadFrequently": true})
}

// canvasTells reports whether a canvas gives the pixels that it has: against
// those who would know a browser by them, some give others.
var canvasTells = sync.OnceValue(func() bool {
	c := canvas2D(16, 16)
	var put, got [1024]byte
	for i := range 256 {
		put[4*i], put[4*i+1], put[4*i+2], put[4*i+3] = byte(i), byte(255-i), byte(i/2), 255
	}
	m := c.Call("createImageData", 16, 16)
	js.CopyBytesToJS(m.Get("data"), put[:])
	c.Call("putImageData", m, 0, 0)
	js.CopyBytesToGo(got[:], c.Call("getImageData", 0, 0, 16, 16).Get("data"))
	return got == put
})

// settled waits for a promise, not forever.
func settled(p js.Value) (js.Value, error) {
	type answer struct {
		v   js.Value
		err error
	}
	c := make(chan answer, 2)
	var yes, no js.Func
	end := func() { yes.Release(); no.Release() }
	yes = js.FuncOf(func(_ js.Value, a []js.Value) any { end(); c <- answer{v: a[0]}; return nil })
	no = js.FuncOf(func(_ js.Value, a []js.Value) any { end(); c <- answer{err: js.Error{Value: a[0]}}; return nil })
	p.Call("then", yes, no)
	select {
	case a := <-c:
		return a.v, a.err
	case <-time.After(20 * time.Second):
		return js.Undefined(), errors.New("the browser does not answer")
	}
}
