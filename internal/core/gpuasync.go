//go:build js || (!telacpu && ios)

package core

import (
	"os"
	"time"

	"github.com/kuronosu/tela/internal/gfx/gpu"
)

// A GPU that takes long to open (gpuhost.go has the design): the browser's,
// which answers later (ADR-354), and a phone's, whose shaders are compiled
// when it opens (ADR-395).

// gpuWait is how long the first frame waits for the device. One that comes
// later takes over then.
const gpuWait = 400 * time.Millisecond

// gpuOpening is the device prefetchGPU asked for, until a Host takes it.
var gpuOpening *gpu.Opening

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
	if h.gpu.losses == 0 {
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
			if done(r.g, r.err); h.gpu.g != nil {
				h.takeOverGPU()
			}
		}})
	}()
}

// gpuStart is empty: gpu.Opening is the device being opened, and startGPU
// waits for it.
type gpuStart struct{}

func (h *Host) dropGPUStart() {}
