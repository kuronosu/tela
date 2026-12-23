//go:build js

// Package web is the browser backend (GOOS=js), so far a scaffold over the
// headless loop: a canvas, the pointer, the wheel and the keyboard (ADR-350).
package web

import (
	"image"
	"syscall/js"
	"time"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/headless"
)

type Backend struct {
	*headless.Backend
	wins map[platform.Window]*Window
}
type Window struct {
	*headless.Window
	canvas, ctx js.Value
	present     time.Duration
}

func size() platform.Size {
	g := js.Global()
	return platform.Size{W: float32(g.Get("innerWidth").Float()), H: float32(g.Get("innerHeight").Float())}
}
func dpr() float64 { return js.Global().Get("devicePixelRatio").Float() }

func New() (platform.Backend, error) {
	s := platform.SystemSettings{DarkMode: js.Global().Call("matchMedia", "(prefers-color-scheme: dark)").Get("matches").Bool()}
	return &Backend{headless.New(headless.Options{RealTime: true, Scale: dpr(), Settings: s}), map[platform.Window]*Window{}}, nil
}
func (b *Backend) Name() string { return "web" }
func (b *Backend) NewWindow(o platform.WindowOptions) (platform.Window, error) {
	o.Size = size()
	hw, err := b.Backend.NewWindow(o)
	if err != nil {
		return nil, err
	}
	c := js.Global().Get("document").Call("querySelector", "canvas")
	w := &Window{Window: hw.(*headless.Window), canvas: c, ctx: c.Call("getContext", "2d")}
	b.wins[hw] = w
	w.listen()
	return w, nil
}
func (b *Backend) Run(h platform.Handler) error {
	js.Global().Set("telaFrames", js.Global().Get("Array").New())
	return b.Backend.Run(platform.HandlerFunc(func(w platform.Window, e platform.Event) {
		var ww *Window
		if w != nil {
			ww = b.wins[w]
			w = ww
		}
		_, frame := e.(platform.FrameEvent)
		t := time.Now()
		if frame {
			ww.present = 0
		}
		h.HandleEvent(w, e)
		if frame {
			a := js.Global().Get("Array").New(time.Since(t).Seconds()*1000, ww.present.Seconds()*1000)
			js.Global().Get("telaFrames").Call("push", a)
		}
	}))
}
func (w *Window) Present(fb *image.RGBA, damage []image.Rectangle) error {
	t := time.Now()
	n := w.Window.Presents()
	if err := w.Window.Present(fb, damage); err != nil || w.Window.Presents() == n {
		return err
	}
	if w.canvas.Get("width").Int() != fb.Rect.Dx() || w.canvas.Get("height").Int() != fb.Rect.Dy() {
		w.canvas.Set("width", fb.Rect.Dx())
		w.canvas.Set("height", fb.Rect.Dy())
	}
	for _, r := range w.Window.Damage() {
		row := r.Dx() * 4
		buf := make([]byte, row*r.Dy())
		for y := 0; y < r.Dy(); y++ {
			copy(buf[y*row:(y+1)*row], fb.Pix[fb.PixOffset(r.Min.X, r.Min.Y+y):])
		}
		a := js.Global().Get("Uint8ClampedArray").New(len(buf))
		js.CopyBytesToJS(a, buf)
		w.ctx.Call("putImageData", js.Global().Get("ImageData").New(a, r.Dx(), r.Dy()), r.Min.X, r.Min.Y)
	}
	w.present += time.Since(t)
	return nil
}
func (w *Window) SetCursor(c platform.Cursor) {
	w.Window.SetCursor(c)
	w.canvas.Get("style").Set("cursor", c.String())
}
func (w *Window) SetTitle(t string) {
	w.Window.SetTitle(t)
	js.Global().Get("document").Set("title", t)
}

func mods(e js.Value) (m platform.Modifiers) {
	for k, v := range map[string]platform.Modifiers{"shiftKey": platform.ModShift, "ctrlKey": platform.ModCtrl, "altKey": platform.ModAlt, "metaKey": platform.ModSuper} {
		if e.Get(k).Bool() {
			m |= v
		}
	}
	return
}
func (w *Window) listen() {
	on := func(t js.Value, name string, f func(js.Value)) {
		t.Call("addEventListener", name, js.FuncOf(func(_ js.Value, a []js.Value) any { f(a[0]); return nil }), map[string]any{"passive": false})
	}
	btn := []platform.PointerButton{platform.ButtonPrimary, platform.ButtonMiddle, platform.ButtonSecondary}
	pos := func(e js.Value) platform.Point {
		return platform.Point{X: float32(e.Get("offsetX").Float()), Y: float32(e.Get("offsetY").Float())}
	}
	for name, act := range map[string]platform.PointerAction{"pointermove": platform.PointerMove, "pointerenter": platform.PointerEnter, "pointerleave": platform.PointerLeave, "pointerdown": platform.PointerDown, "pointerup": platform.PointerUp} {
		on(w.canvas, name, func(e js.Value) {
			ev := platform.PointerEvent{Action: act, Pos: pos(e), Mods: mods(e)}
			for i, b := range []platform.PointerButton{platform.ButtonPrimary, platform.ButtonSecondary, platform.ButtonMiddle} {
				if e.Get("buttons").Int()&(1<<i) != 0 {
					ev.Buttons |= b.Mask()
				}
			}
			if act == platform.PointerDown || act == platform.PointerUp {
				if b := e.Get("button").Int(); b >= 0 && b < 3 {
					ev.Button = btn[b]
				}
			}
			w.Inject(ev)
		})
	}
	on(w.canvas, "wheel", func(e js.Value) {
		e.Call("preventDefault")
		w.Inject(platform.ScrollEvent{Pos: pos(e), Delta: platform.Point{X: float32(e.Get("deltaX").Float()), Y: float32(e.Get("deltaY").Float())}, Mods: mods(e)})
	})
	held := map[string]bool{}
	g := js.Global()
	on(g, "keydown", func(e js.Value) {
		code := e.Get("code").String()
		c, _ := platform.ParseKeyCode(code)
		k := e.Get("key").String()
		ev := platform.KeyEvent{Action: platform.KeyPress, Code: c, Key: platform.Key(k), Mods: mods(e), Repeat: held[code]}
		if utf8.RuneCountInString(k) == 1 {
			ev.Text = k
		}
		held[code] = true
		e.Call("preventDefault")
		w.Inject(ev)
	})
	on(g, "keyup", func(e js.Value) {
		code := e.Get("code").String()
		if !held[code] {
			return
		}
		delete(held, code)
		c, _ := platform.ParseKeyCode(code)
		w.Inject(platform.KeyEvent{Action: platform.KeyRelease, Code: c, Key: platform.Key(e.Get("key").String()), Mods: mods(e)})
	})
	on(g, "resize", func(js.Value) { w.SetScale(dpr()); w.Resize(size()) })
	w.Window.SetFocused(true)
}
