//go:build js || (telagpu && ios)

package core

import (
	"errors"
	"os"
	"time"

	"github.com/kuronosu/tela/internal/gfx/gpu"
)

// A GPU that takes long to open (gpuhost.go has the design): the browser's,
// which answers later (ADR-354), and a phone's, whose shaders are compiled
// when it opens (ADR-382).

// gpuWait is how long the first frame waits for the device. One that comes
// later takes over then.
const gpuWait = 400 * time.Millisecond

// A device lost (the browser's GPU process restarted, the system changed
// GPUs, a phone's GPU stopped a program's work) is replaced by a new one after
// gpuReopen, gpuReopens times: a page and a phone's app stay open for days,
// and what fails that often would go on failing.
const (
	gpuReopen  = time.Second
	gpuReopens = 3
)

// gpuOpening is the device prefetchGPU asked for, until a Host takes it.
var gpuOpening *gpu.Opening

// gpuLosses counts the devices the program lost.
var gpuLosses int

// prefetchGPU asks for the device, whose shaders compile beside the program's
// start.
func prefetchGPU() {
	if r := os.Getenv(EnvRenderer); r != "cpu" {
		gpuOpening = gpu.Start(gpu.Config{HardwareOnly: r != "gpu"})
	}
}

// startGPU opens the GPU and calls done with it on the UI thread: before it
// returns, or when the device took longer, later.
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
