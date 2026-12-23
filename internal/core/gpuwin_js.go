package core

import (
	"errors"
	"os"
	"syscall/js"
	"time"

	"github.com/kuronosu/tela/internal/gfx/gpu"
	"github.com/kuronosu/tela/internal/platform"
)

// The GPU of a browser (ADR-354; gpuhost.go has the design).

// gpuWait is how long the first frame waits for the browser's device, where
// the page did not ask for it early. One that comes later takes over then.
const gpuWait = 400 * time.Millisecond

// A device lost (the browser's GPU process restarted, the system changed
// GPUs) is replaced by a new one after gpuReopen, gpuReopens times: a page
// stays open for days, and what fails that often would go on failing.
const (
	gpuReopen  = time.Second
	gpuReopens = 3
)

// gpuOpening is the device prefetchGPU asked for, until a Host takes it.
var gpuOpening *gpu.Opening

// gpuLosses counts the devices the page lost.
var gpuLosses int

// prefetchGPU asks the browser for its device, whose shaders it compiles
// beside the program's start.
func prefetchGPU() {
	if r := os.Getenv(EnvRenderer); r != "cpu" {
		gpuOpening = gpu.Start(gpu.Config{HardwareOnly: r != "gpu"})
	}
}

// startGPU opens the GPU and calls done with it on the UI thread: before it
// returns, or when the browser took longer, later.
func (h *Host) startGPU(cfg gpu.Config, done func(*GPU, error)) {
	o := gpuOpening
	if gpuOpening = nil; o == nil {
		o = gpu.Start(cfg)
	}
	type opened struct {
		g   *GPU
		err error
	}
	open := func() opened {
		g := &GPU{own: true}
		dev, err := o.Wait(func(err error) {
			h.tree.enqueue(update{post: func() {
				if h.gpu.g == g {
					h.lostGPU(err)
				}
			}})
		})
		if err != nil {
			return opened{nil, err}
		}
		g.dev = dev
		return opened{g, nil}
	}
	if o.Ready() {
		r := open()
		done(r.g, r.err)
		return
	}
	ch := make(chan opened, 1)
	go func() { ch <- open() }()
	if gpuLosses == 0 {
		select {
		case r := <-ch:
			done(r.g, r.err)
			return
		case <-time.After(gpuWait):
		}
	}
	go func() {
		r := <-ch
		h.tree.enqueue(update{post: func() {
			if done(r.g, r.err); h.gpu.g == nil {
				return
			}
			for _, v := range h.views {
				v.stale = true // drawn by the CPU rasterizer
				v.win.RequestFrame()
			}
		}})
	}()
}

// goneGPU runs after a device was lost, by err, and reports whether another
// one will be opened.
func (h *Host) goneGPU(err error) bool {
	gpuLosses++
	if gpuLosses > gpuReopens || h.ended || errors.Is(err, gpu.ErrUnavailable) {
		return false
	}
	time.AfterFunc(gpuReopen, func() { h.tree.enqueue(update{post: h.openGPU}) })
	return true
}

// surfacePresenter is a window that takes frames from the GPU.
type surfacePresenter = platform.CanvasPresenter

// GPUWindowSurface presents the frames of a GPUSurface on the canvas of a
// window of a page. Every present is whole, since a canvas keeps nothing
// between two, and none waits.
type GPUWindowSurface struct {
	g   *GPU
	win platform.CanvasPresenter
	// canvas is the window's while it has one of the GPU's.
	canvas *gpu.Canvas
	// Stats describe the presents.
	Stats gpu.SwapchainStats
}

// NewGPUWindowSurface returns the presenter of a window drawn by g. It
// takes the window's canvas at its first Present.
func NewGPUWindowSurface(g *GPU, win platform.CanvasPresenter) *GPUWindowSurface {
	return &GPUWindowSurface{g: g, win: win}
}

// Ready reports that the window can be presented without its frame being
// read back: always.
func (c *GPUWindowSurface) Ready() (ok bool, why string, expected bool) { return true, "", true }

// Owed reports that the window asks for a present although nothing changed.
func (c *GPUWindowSurface) Owed() bool { return c.canvas != nil && c.win.CanvasLacks() }

// Present shows the frame s holds.
func (c *GPUWindowSurface) Present(s *GPUSurface, _ Damage, _ bool) (GPUPresent, error) {
	if s.target == nil {
		return 0, errors.New("gpu: a canvas presents a surface that holds no frame")
	}
	if c.canvas == nil {
		err := c.win.TakeCanvas(func(canvas js.Value) (func(), error) {
			var err error
			c.canvas, err = gpu.NewCanvas(c.g.dev, canvas)
			return c.Close, err
		})
		if err != nil {
			return 0, c.g.note(err)
		}
		c.Stats.Created++
	}
	size := s.target.Size()
	c.Stats.Images, c.Stats.Pixels = 1, size.X*size.Y
	if err := c.canvas.Present(s.target); err != nil {
		return 0, c.g.note(err)
	}
	c.Stats.Shown++
	c.win.CanvasPresented()
	return GPUPresentShown, nil
}

// Release does nothing: a hidden window's canvas keeps what it shows, and
// a Present of the window takes it away (Close).
func (c *GPUWindowSurface) Release() {}

// Close ends the canvas's use.
func (c *GPUWindowSurface) Close() {
	if c.canvas != nil {
		c.canvas.Close()
		c.canvas = nil
	}
}
