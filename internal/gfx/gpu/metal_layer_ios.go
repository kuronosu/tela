//go:build !telacpu

package gpu

import (
	"errors"
	"fmt"
	"image"
	"time"

	"github.com/kuronosu/tela/internal/metal"
)

// Presenting a target on a CAMetalLayer (ADR-395). The layer has three
// drawables, textures that its nextDrawable lends and Core Animation shows,
// and nothing of what one held is there the next time: every present draws
// the whole target into one.
//
// nextDrawable waits for a drawable when none is free, for a second. So
// another goroutine asks, and the UI thread waits for it a little: a drawable
// that comes later is the next present's.
//
// A drawable shows as soon as the GPU is done with it, on its own. The first
// one, and the first of another size, show with the transaction of Core
// Animation that adds the layer or changes its frame, so that the window
// never shows one without the other.

const (
	// drawableWait is how long a present waits for a drawable, and
	// drawableFirst how long one does that shows with a transaction, for
	// which the layer has to make them.
	drawableWait  = 3 * time.Millisecond
	drawableFirst = 20 * time.Millisecond
	// drawablePatience is how long presents may find none before they fail.
	drawablePatience = 3 * time.Second
	drawables        = 3
)

// Layer presents targets on a CAMetalLayer. It belongs to the UI thread.
type Layer struct {
	d     *metalDevice
	layer metal.ID
	size  image.Point // of the drawables asked for from now on
	// together: the next present shows with the transaction, and asked: the
	// layer knows.
	together, asked bool
	// waiting: a goroutine waits for a drawable, which it sends to ready.
	waiting bool
	ready   chan metal.ID
	since   time.Time // when presents began to find none
	// Stats describe the presents. GPU is the time of the last submission
	// known to be done.
	Stats SwapchainStats
}

// NewLayer makes the CAMetalLayer at layer one that dev presents on.
func NewLayer(dev Device, layer uintptr) (*Layer, error) {
	d, ok := dev.(*metalDevice)
	if !ok {
		return nil, errors.New("gpu: the device presents on no layer")
	}
	if err := d.usable(); err != nil {
		return nil, err
	}
	l := &Layer{d: d, layer: metal.ID(layer).Retain(), ready: make(chan metal.ID, 1)}
	metal.Autoreleased(func() { metal.ConfigureLayer(l.layer, d.dev) })
	l.Stats.Images, l.Stats.Created = drawables, 1
	return l, nil
}

// Present shows what was drawn into t so far. SwapchainRetry says that no
// drawable was free, and SwapchainHidden that the program is in the
// background.
func (l *Layer) Present(t Target) (res SwapchainResult, err error) {
	w := t.(*metalTarget)
	if err := w.usable(); err != nil {
		return 0, err
	}
	d := l.d
	if d.suspended {
		l.Stats.Hidden++
		return SwapchainHidden, nil
	}
	start := time.Now()
	metal.Autoreleased(func() { res, err = l.present(w) })
	l.Stats.Time, l.Stats.GPU = time.Since(start), time.Duration(d.took.Load())
	return res, err
}

func (l *Layer) present(t *metalTarget) (SwapchainResult, error) {
	d := l.d
	// What this frame may have to wait for comes before its drawable.
	if err := d.reap(metalFlight - 1); err != nil {
		return 0, err
	}
	drawable := l.take(t.Size())
	if drawable == 0 {
		// The GPU goes on with the frame meanwhile.
		if err := d.submit(); err != nil {
			return 0, err
		}
		if l.since.IsZero() {
			l.since = time.Now()
		} else if time.Since(l.since) > drawablePatience {
			return 0, fmt.Errorf("gpu: the window's layer gave no drawable for %v", drawablePatience)
		}
		l.Stats.Retried++
		return SwapchainRetry, nil
	}
	defer drawable.Release()
	l.since = time.Time{}

	tex, width, height := metal.DrawableTexture(drawable)
	d.into(metalTexture{id: tex, w: width, h: height, format: metal.BGRA8Unorm}, metal.LoadDontCare, [4]float64{})
	d.use(metalShow, [3]metalTexture{t.surf})
	metal.Draw(d.enc, metal.Triangle, 3)
	d.end()
	cmd := d.commands().Retain()
	defer cmd.Release()
	if !l.asked {
		metal.PresentAfter(cmd, drawable)
	}
	if err := d.submit(); err != nil {
		return 0, err
	}
	if l.asked {
		metal.WaitScheduled(cmd)
		metal.Present(drawable)
		l.together = false
	}
	l.Stats.Shown++
	l.Stats.Pixels = width * height
	return SwapchainShown, nil
}

// take returns a drawable of a size, the caller's, or 0.
func (l *Layer) take(size image.Point) metal.ID {
	if l.size != size {
		if l.waiting {
			// One of the size before: the layer changes once it is here.
			dr, ok := l.receive(drawableWait)
			if !ok {
				return 0
			}
			dr.Release()
		}
		l.size, l.together = size, true
		metal.SetDrawableSize(l.layer, size.X, size.Y)
	}
	if !l.waiting {
		if l.asked != l.together {
			l.asked = l.together
			metal.SetPresentsWithTransaction(l.layer, l.asked)
		}
		l.waiting = true
		layer, ready := l.layer.Retain(), l.ready
		go metal.Autoreleased(func() {
			dr := metal.NewDrawable(layer)
			layer.Release()
			ready <- dr
		})
	}
	most := drawableWait
	if l.together && l.since.IsZero() {
		most = drawableFirst
	}
	dr, _ := l.receive(most)
	if dr != 0 {
		if _, w, h := metal.DrawableTexture(dr); w != size.X || h != size.Y {
			dr.Release()
			return 0
		}
	}
	return dr
}

// receive returns the drawable waited for, 0 when the layer gave up; ok is
// false when it is not here in time.
func (l *Layer) receive(most time.Duration) (dr metal.ID, ok bool) {
	t := time.NewTimer(most)
	defer t.Stop()
	select {
	case dr = <-l.ready:
		l.waiting = false
		return dr, true
	case <-t.C:
		return 0, false
	}
}

// Suspend keeps the GPU from getting more work while the program is in the
// background, where iOS allows none, after it finished what it has; with on
// false it goes on.
func (l *Layer) Suspend(on bool) {
	if l.d != nil {
		metal.Autoreleased(func() { l.d.suspend(on) })
		l.since = time.Time{}
	}
}

// Close ends the layer's use. It shows what it does until its window takes
// it away.
func (l *Layer) Close() {
	if l.d == nil {
		return
	}
	if l.waiting {
		go func() { (<-l.ready).Release() }()
	}
	l.layer.Release()
	l.d = nil
}
