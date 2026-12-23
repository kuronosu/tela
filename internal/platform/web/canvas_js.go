package web

import (
	"image"
	"syscall/js"

	"github.com/kuronosu/tela/internal/platform"
)

// presenter shows frames on a canvas. A canvas gives one kind of context
// for its life, so a presenter owns the canvas it was made with, and a
// window that changes presenters replaces the canvas (Window.setPresenter).
type presenter interface {
	// present shows the rectangles of fb, whose size the canvas takes
	// (clearing it, when it changes: rects are then the whole frame).
	present(fb *image.RGBA, rects []image.Rectangle) error
	release()
}

// taken is the presenter of a canvas that the GPU renderer draws on
// (platform.CanvasPresenter), where nothing can present a framebuffer.
type taken struct{ gone func() }

func (t *taken) present(*image.RGBA, []image.Rectangle) error { return platform.ErrUnsupported }

func (t *taken) release() {
	if t.gone != nil {
		t.gone()
	}
}

// canvas2D presents with putImageData.
//
// The pixels are copied twice before the browser has them: out of the
// program's memory (a JavaScript call cannot be given a view of it, which
// growing the memory would detach) and into the canvas. The staging array
// holds a band of rows and not a frame, 64 times smaller at a 4K size. A
// rectangle narrower than half the frame is packed first, so that each costs
// a few calls however tall it is; a wider one goes in whole rows, of which
// the canvas takes the part that changed.
type canvas2D struct {
	canvas js.Value
	ctx    js.Value
	size   image.Point
	st     *staging
	ls     listeners
}

// staging is the memory through which frames go to JavaScript, one for the
// backend.
type staging struct {
	array js.Value // Uint8Array over the buffer
	clamp js.Value // Uint8ClampedArray over it, what ImageData takes
	size  int
	pack  []byte
	// full is the ImageData over the start of the buffer last used, of
	// the size fullW x fullH.
	full         js.Value
	fullW, fullH int
}

// stagingBytes is the size of the staging array: 1 MB keeps the copies in
// the processor's cache. In Chromium a whole frame takes 1.4 ms at 1440x900
// and 5.8 at 2880x1800, and 2.2 and 8.5 with an array of the frame's size.
// The context's willReadFrequently changes neither.
const stagingBytes = 1 << 20

// newCanvas2D presents on canvas. blank is called when the browser gives the
// canvas back empty: it takes the contexts away with its GPU process, a driver
// that starts again or little memory, and an opaque canvas is black then.
func newCanvas2D(canvas js.Value, st *staging, blank func()) *canvas2D {
	// An opaque canvas spares the compositor the blending.
	c := &canvas2D{canvas: canvas, st: st, ctx: canvas.Call("getContext", "2d", props("alpha", false))}
	c.ls.on(canvas, "contextrestored", func(js.Value) { blank() })
	return c
}

func (c *canvas2D) release() { c.ls.release() }

func (c *canvas2D) present(fb *image.RGBA, rects []image.Rectangle) error {
	if size := fb.Rect.Size(); size != c.size {
		c.canvas.Set("width", size.X)
		c.canvas.Set("height", size.Y)
		c.size = size
	}
	if !c.ctx.Truthy() {
		return platform.ErrUnavailable
	}
	return try(func() {
		for _, r := range rects {
			c.st.put(c.ctx, fb, r)
		}
	})
}

// put copies the rectangle r of fb to the 2D context ctx, in bands.
func (s *staging) put(ctx js.Value, fb *image.RGBA, r image.Rectangle) {
	in := r // what the canvas takes of the rows that are copied
	if 2*r.Dx() > fb.Rect.Dx() {
		r.Min.X, r.Max.X = fb.Rect.Min.X, fb.Rect.Max.X
	}
	row := r.Dx() * 4
	if need := max(stagingBytes, row); s.size < need {
		buf := global.Get("ArrayBuffer").New(need)
		s.array, s.clamp = global.Get("Uint8Array").New(buf), global.Get("Uint8ClampedArray").New(buf)
		s.size, s.fullW = need, 0
	}
	rows := s.size / row
	for y := r.Min.Y; y < r.Max.Y; y += rows {
		n := min(rows, r.Max.Y-y)
		at := fb.PixOffset(r.Min.X, y)
		src := fb.Pix[at:]
		if row == fb.Stride {
			src = src[:n*row]
		} else {
			if cap(s.pack) < n*row {
				s.pack = make([]byte, s.size)
			}
			dst := s.pack[:n*row]
			for i := range n {
				copy(dst[i*row:(i+1)*row], src[i*fb.Stride:])
			}
			src = dst
		}
		js.CopyBytesToJS(s.array, src)
		if s.fullW != r.Dx() || s.fullH != n {
			s.full = global.Get("ImageData").New(s.clamp.Call("subarray", 0, n*row), r.Dx(), n)
			s.fullW, s.fullH = r.Dx(), n
		}
		if in == r {
			ctx.Call("putImageData", s.full, r.Min.X, y)
		} else {
			ctx.Call("putImageData", s.full, r.Min.X, y, in.Min.X-r.Min.X, 0, in.Dx(), n)
		}
	}
}
