package main

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/core"
)

// moving skips the check where the system asks for no motion.
func (t *T) moving() {
	if t.reduced() {
		t.skipf("the system asks for no motion")
	}
}

func (t *T) reduced() bool {
	var reduced atomic.Bool
	t.show(tela.C(func() tela.Node {
		reduced.Store(tela.UseReducedMotion())
		return nil
	}))
	return reduced.Load()
}

// poke touches an element and does not wait for what that starts to end.
func (t *T) poke(spec string) { t.finger(1, t.at(spec)).up() }

// passes reads a value that moves until it is at its end, and wants to have
// seen it on the way there.
func (t *T) passes(what string, from, to float32, read func() float32) {
	lo, hi := min(from, to), max(from, to)
	edge := (hi - lo) / 20
	last, seen := from, 0
	t.wait(what+" ends", func() bool {
		v := read()
		if v != last && v > lo+edge && v < hi-edge {
			last, seen = v, seen+1
		}
		return v > to-1 && v < to+1
	})
	if seen < 2 {
		t.errorf("%s went from %.0f to %.0f through %d values in between", what, from, to, seen)
	}
}

// redAt is the top left corner of what is pure red on the screen.
func (t *T) redAt() (x, y float32) {
	x, y = -1, -1
	t.ui(func(h *core.Host) {
		img := h.FramePixels(h.Window())
		if img == nil {
			return
		}
		s := float32(h.Window().Metrics().Scale)
		b := img.Bounds()
		left, top := b.Max.X, b.Max.Y
		for py := b.Min.Y; py < b.Max.Y; py++ {
			for px := b.Min.X; px < b.Max.X; px++ {
				if near(img.RGBAAt(px, py), rgb(0xff0000), 8) {
					left, top = min(left, px), min(top, py)
				}
			}
		}
		if left < b.Max.X {
			x, y = float32(left)/s, float32(top)/s
		}
	})
	return x, y
}

// fades waits until the pixel in the middle of a box, black or white, is a
// gray on its way to the other.
func (t *T) fades(what string, b box) {
	t.wait(what, func() bool {
		c := t.pixel(b.X+b.W/2, b.Y+b.H/2)
		return c.R > 25 && c.R < 230
	})
}

// motionChecks are of transitions, animations and the pace of their frames.
var motionChecks = []check{
	{name: "a transition passes through", run: func(t *T) {
		t.moving()
		t.show(tela.C(func() tela.Node {
			wide, set := tela.UseState(false)
			w := "w-[40px]"
			if wide {
				w = "w-[240px]"
			}
			return stack(Div(TestID("bar"), Class("h-10 bg-black transition-all duration-500 ease-linear", w)),
				plain("go", tela.Toggle(set)))
		}))
		about(t, "at first", t.box("#bar").W, 40)
		t.poke("#go")
		t.passes("the width", 40, 240, func() float32 { return t.box("#bar").W })
		t.frame()
		about(t, "at the end", t.box("#bar").W, 240)
	}},
	{name: "starting: fades an element in", run: func(t *T) {
		t.moving()
		t.show(tela.C(func() tela.Node {
			on, set := tela.UseState(false)
			return stack(plain("go", tela.Toggle(set)),
				Div(TestID("frame"), Class("w-24 h-24"),
					If(on, Div(Class("w-24 h-24 bg-black transition-opacity duration-500 ease-linear starting:opacity-0")))))
		}))
		b := t.box("#frame")
		t.poke("#go")
		t.fades("a gray on the way in", b)
		t.frame()
		t.painted("#frame", 0.5, 0.5, rgb(0x000000))
	}},
	{name: "a spring, a tween and Animate", run: func(t *T) {
		t.moving()
		var values atomic.Pointer[[3]*tela.Value[float32]]
		t.show(tela.C(func() tela.Node {
			to, set := tela.UseState(float32(0))
			spring := tela.UseSpring(to, tela.Stiffness(200), tela.Damping(20))
			tween := tela.UseTween(to, tela.Duration(400*time.Millisecond))
			free := tela.UseValue(float32(0))
			values.Store(&[3]*tela.Value[float32]{spring, tween, free})
			dot := func(v *tela.Value[float32]) tela.Node {
				return Div(Class("w-10 h-10 rounded-full bg-black"), Style(tela.TranslateFn(func() (float32, float32) { return v.Get(), 0 })))
			}
			return stack(dot(spring), dot(tween), dot(free), plain("go", func() {
				set.Set(200)
				tela.Animate(free, 200)
			}))
		}))
		t.poke("#go")
		var seen [3]bool
		var got [3]float32
		t.wait("all three arrive", func() bool {
			t.ui(func(*core.Host) {
				for i, v := range values.Load() {
					got[i] = v.Latest()
				}
			})
			for i, v := range got {
				seen[i] = seen[i] || v > 5 && v < 195
			}
			return got == [3]float32{200, 200, 200}
		})
		for i, name := range []string{"UseSpring", "UseTween", "Animate"} {
			if !seen[i] {
				t.errorf("%s jumped to its end", name)
			}
		}
	}},
	{name: "Exit keeps an element while it fades", run: func(t *T) {
		t.moving()
		var gone atomic.Bool
		child := func() tela.Node {
			tela.UseMount(func() func() { return func() { gone.Store(true) } })
			return nil
		}
		t.show(tela.C(func() tela.Node {
			on, set := tela.UseState(true)
			return stack(plain("hide", func() { set.Set(false) }),
				Div(TestID("frame"), Class("w-24 h-24"), Presence(If(on,
					Div(Key("box"), Class("w-24 h-24 bg-black transition-opacity duration-500 ease-linear"), Exit("opacity-0"), tela.C(child))))))
		}))
		b := t.box("#frame")
		t.painted("#frame", 0.5, 0.5, rgb(0x000000))
		t.poke("#hide")
		t.fades("a gray on the way out", b)
		if gone.Load() {
			t.errorf("it unmounted before its exit ended")
		}
		t.wait("it unmounts", gone.Load)
		t.frame()
		t.painted("#frame", 0.5, 0.5, rgb(0xffffff))
	}},
	{name: "UsePresence waits for done", run: func(t *T) {
		var leaving, gone atomic.Bool
		var done atomic.Pointer[func()]
		child := func() tela.Node {
			present, d := tela.UsePresence()
			leaving.Store(!present)
			done.Store(&d)
			tela.UseMount(func() func() { return func() { gone.Store(true) } })
			return Div(Class("w-24 h-24 bg-black"))
		}
		t.show(tela.C(func() tela.Node {
			on, set := tela.UseState(true)
			return stack(plain("hide", func() { set.Set(false) }),
				Div(TestID("frame"), Class("w-24 h-24"), Presence(If(on, tela.C(child, Key("box"))))))
		}))
		t.tap("#hide")
		t.wait("it is told that it leaves", leaving.Load)
		if gone.Load() {
			t.errorf("it unmounted before it called done")
		}
		t.painted("#frame", 0.5, 0.5, rgb(0x000000))
		(*done.Load())()
		t.wait("it unmounts after done", gone.Load)
		t.frame()
		t.painted("#frame", 0.5, 0.5, rgb(0xffffff))
	}},
	{name: "AnimateLayout moves a box", run: func(t *T) {
		t.moving()
		t.show(tela.C(func() tela.Node {
			end, set := tela.UseState(false)
			side := "justify-start"
			if end {
				side = "justify-end"
			}
			return stack(Div(Class("flex w-[300px]", side), Div(Class("w-[40px] h-[40px] bg-[#ff0000] duration-1000 ease-linear"), AnimateLayout())),
				plain("go", tela.Toggle(set)))
		}))
		from, _ := t.redAt()
		t.poke("#go")
		t.passes("the box", from, from+260, func() float32 { x, _ := t.redAt(); return x })
	}},
	{name: "LayoutID carries a box across", run: func(t *T) {
		t.moving()
		t.show(tela.C(func() tela.Node {
			down, set := tela.UseState(false)
			pill := func(on bool) tela.Node {
				return Div(Class("h-[80px]"), If(on, Div(Class("w-[40px] h-[40px] bg-[#ff0000] duration-1000 ease-linear"), LayoutID("pill"))))
			}
			return Div(Class("p-4 flex flex-col"), pill(!down), Div(Class("ms-[160px]"), pill(down)), plain("go", tela.Toggle(set)))
		}))
		x, y := t.redAt()
		t.poke("#go")
		t.passes("the box", y, y+80, func() float32 { _, now := t.redAt(); return now })
		t.frame()
		now, _ := t.redAt()
		about(t, "across", now-x, 160)
	}},
	{name: "animate-spin turns", run: func(t *T) {
		t.moving()
		t.show(Div(Class("p-10"), Div(TestID("frame"), Class("w-24 h-24"),
			Div(Class("w-24 h-24 animate-spin"), Div(Class("h-12 bg-[#ff0000]"))))))
		b := t.box("#frame")
		top := func() uint8 { return t.pixel(b.X+b.W/2, b.Y+b.H/4).G }
		t.wait("the red half goes down", func() bool { return top() > 200 })
		t.wait("the red half comes back", func() bool { return top() < 50 })
	}},
	{name: "reduced motion is told", run: func(t *T) {
		t.notef("UseReducedMotion is %t", t.reduced())
	}},
	{name: "an animation keeps the frame pace", run: func(t *T) {
		t.moving()
		var value atomic.Pointer[tela.Value[float32]]
		var refresh atomic.Int64
		var known atomic.Bool
		t.show(tela.C(func() tela.Node {
			v := tela.UseValue(float32(0))
			value.Store(v)
			// A texture is what tells an app the refresh interval of its window.
			tex := tela.UseTexture()
			tela.UseGo(func(ctx context.Context) {
				if ft, err := tex.NextFrame(ctx); err == nil {
					refresh.Store(int64(ft.Refresh))
					known.Store(true)
				}
			}, tela.Once)
			return stack(Texture(tex, Class("w-4 h-4")),
				Div(Class("w-20 h-20 bg-[#ff0000]"), Style(tela.TranslateFn(func() (float32, float32) { return v.Get(), 0 }))))
		}))
		t.wait("a frame of the texture", known.Load)
		interval := time.Duration(refresh.Load())
		if interval == 0 {
			interval = time.Second / 60
			t.notef("the window's refresh is unknown, 60 Hz is assumed")
		}
		var start, shown time.Duration
		var first, last int
		t.ui(func(h *core.Host) { start, first = h.Now(), h.Presents() })
		tela.Animate(value.Load(), 300, tela.Duration(time.Second), tela.Ease("linear"))
		last, shown = first, start
		var longest, took time.Duration
		t.wait("the animation ends", func() (end bool) {
			t.ui(func(h *core.Host) {
				now := h.Now()
				if n := h.Presents(); n != last {
					longest = max(longest, now-shown)
					last, shown = n, now
				}
				took, end = now-start, value.Load().Latest() == 300
			})
			return end
		})
		rate, want := float64(last-first)/took.Seconds(), 1/interval.Seconds()
		t.notef("%.0f frames a second of %.0f, %d in %v, at most %v apart",
			rate, want, last-first, took.Round(time.Millisecond), longest.Round(time.Millisecond))
		if rate < want/2 {
			t.errorf("fewer than half the frames of the display")
		}
	}},
}
