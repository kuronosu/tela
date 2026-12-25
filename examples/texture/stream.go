package main

import (
	"context"
	"errors"
	"math"
	"runtime"
	"sync"
	"time"

	"github.com/kuronosu/tela"
)

const (
	// frameLimit is the largest width and height of a frame that a texture
	// imports.
	frameLimit = 1 << 14
	// frameLeast is the smallest the scene is drawn at.
	frameLeast = 16
)

// frameSize returns the size of the frames for a texture that is shown at
// size: percent of it, at least frameLeast and at most limit.
func frameSize(size tela.TextureSize, percent, limit int) (w, h int) {
	fw, fh := float64(size.Width), float64(size.Height)
	k := max(float64(percent)/100, frameLeast/min(fw, fh))
	k = min(k, float64(limit)/max(fw, fh)) // the same shape
	side := func(f float64) int { return min(max(int(math.Round(f*k)), frameLeast), limit) }
	return side(fw), side(fh)
}

// stream draws the scene until ctx is done or the texture is closed: a frame
// for each frame of the window, and none while paused, unless the scene, the
// size or the camera changes. NextFrame blocks while the texture is out of
// sight, so there is no timer, and nothing runs at rest.
func stream(ctx context.Context, tex *tela.Texture, in *tela.GameInput, ctl *controls, mode Mode, report func(Status)) {
	ft, err := tex.NextFrame(ctx) // the window is open: its device is known
	if err != nil {
		return
	}
	dev := tex.Device() // before Vulkan: see tela.Texture
	p, note := openPainter(tex, dev, mode)
	defer func() { go p.close() }() // it waits for Tela
	// use makes another painter draw from now on. The frame on screen is
	// the old one's, which closes when it is replaced.
	use := func(next painter, why string) {
		go p.close()
		p, note = next, why
	}
	m := newMeter(tex)
	var last time.Time // of the frame before, zero after a rest
	for {
		moving := ctl.advance(ft.Time)
		turning := ctl.steer(in.Read(), sinceFrame(last, ft.Time))
		last = ft.Time
		size, pic := tex.Size(), ctl.picture()
		var w, h int
		if size.Width > 0 {
			w, h = frameSize(size, pic.percent, p.limit())
			u := sceneAt(pic.scene, ctl.now(), ctl.camera(), w, h)
			start := time.Now()
			err := p.paint(ctx, &u)
			switch {
			case err == nil:
			case ctx.Err() != nil || errors.Is(err, tela.ErrTextureClosed):
				return
			case p.about() == softwareName:
				report(Status{Note: err.Error()})
				return
			default:
				use(newSoftware(tex), softwareNote(err))
				continue
			}
			took := time.Since(start)
			m.frame(ft, took)
			if runtime.GOMAXPROCS(0) == 1 && p.about() == softwareName {
				// The window draws, and in a browser the page answers, on
				// the processor that this took: leave them as much time.
				time.Sleep(took)
			}
		}
		rest := !moving && !turning
		if m.due(ft.Time) || rest {
			// Tela may have opened its GPU, or lost it and drawn with the CPU
			// since.
			if now := tex.Device(); now.Name != dev.Name || now.GPU != dev.GPU || now.UUID != dev.UUID {
				dev = now
				next, why := openPainter(tex, dev, mode)
				use(next, why)
				continue
			}
			report(m.status(dev, p, note, size, w, h, ft, moving))
		}
		if rest {
			for !ctl.playing() && tex.Size() == size && ctl.picture() == pic && !ctl.steer(in.Read(), sinceFrame(time.Time{}, ft.Time)) {
				if !ctl.wait(ctx, in, p) {
					return
				}
			}
			last = time.Time{}
		}
		if ft, err = tex.NextFrame(ctx); err != nil {
			return
		}
	}
}

// sinceFrame returns the time that keys move the camera for in the frame at t.
func sinceFrame(last, t time.Time) time.Duration {
	if last.IsZero() {
		return time.Second / 60
	}
	return min(max(t.Sub(last), time.Millisecond), 100*time.Millisecond)
}

// controls is what the window tells the loop, the scene's clock and the
// cameras. Safe from any goroutine.
type controls struct {
	mu     sync.Mutex
	paused bool
	speed  float64
	pic    picture
	at     time.Duration // the scene's clock
	last   time.Time     // the time of the frame it was advanced to
	wake   chan struct{} // what a paused loop waits for: something changed

	cams [len(scenes)]camera
}

// picture is what to draw: a scene, in percent of the size it is shown at.
type picture struct {
	scene   Scene
	percent int
}

func newControls(at time.Duration, pic picture) *controls {
	return &controls{speed: 1, at: at, pic: pic, wake: make(chan struct{}, 1)}
}

// set pauses or plays, at a speed.
func (c *controls) set(paused bool, speed float64) {
	c.mu.Lock()
	c.paused, c.speed = paused, speed
	c.mu.Unlock()
	c.changed()
}

// show changes what to draw.
func (c *controls) show(pic picture) {
	c.mu.Lock()
	c.pic = pic
	c.mu.Unlock()
	c.changed()
}

func (c *controls) picture() picture {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pic
}

// changed makes a paused loop look at whether it should draw.
func (c *controls) changed() {
	select {
	case c.wake <- struct{}{}:
	default: // it will
	}
}

// wait blocks until changed is called, there is input to read, or Tela lets go of
// a buffer of p's, for p to free it if it is of no use any more; it reports false
// when ctx is done.
func (c *controls) wait(ctx context.Context, in *tela.GameInput, p painter) bool {
	inputCtx, stop := context.WithCancel(ctx)
	input := make(chan struct{})
	go func() {
		defer close(input)
		in.Wait(inputCtx)
	}()
	defer func() {
		stop()
		<-input // one Wait at a time
	}()
	select {
	case <-input:
		return ctx.Err() == nil
	case <-c.wake:
		return true
	case <-p.returned():
		p.trim()
		return true
	case <-ctx.Done():
		return false
	}
}

// advance moves the clock to the frame at t, and reports whether it moves.
func (c *controls) advance(t time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.paused && !c.last.IsZero() {
		// The time out of sight, or paused, is not the scene's.
		dt := min(max(t.Sub(c.last), 0), 100*time.Millisecond)
		c.at += time.Duration(float64(dt) * c.speed)
	}
	c.last = t
	return !c.paused
}

func (c *controls) playing() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.paused
}

func (c *controls) camera() camera {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cams[c.pic.scene]
}

func (c *controls) now() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}
