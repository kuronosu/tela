//go:build !telacpu

package core

import (
	"errors"

	"github.com/kuronosu/tela/internal/gfx/gpu"
	"github.com/kuronosu/tela/internal/platform"
)

// A phone's window drawn by its GPU (ADR-395; gpuhost.go has the design).

// surfacePresenter is a window that takes frames from the GPU.
type surfacePresenter = platform.LayerPresenter

// GPUWindowSurface presents the frames of a GPUSurface on a layer of a
// window. Every present is whole, since a layer's drawable keeps nothing of
// the frame before.
type GPUWindowSurface struct {
	g   *GPU
	win platform.LayerPresenter
	// layer is the window's while it has one of the GPU's.
	layer *gpu.Layer
	// Stats describe the presents.
	Stats gpu.SwapchainStats
}

// NewGPUWindowSurface returns the presenter of a window drawn by g. It
// takes a layer at its first Present.
func NewGPUWindowSurface(g *GPU, win platform.LayerPresenter) *GPUWindowSurface {
	return &GPUWindowSurface{g: g, win: win}
}

// Ready reports that the window can be presented without its frame being
// read back: always.
func (c *GPUWindowSurface) Ready() (ok bool, why string, expected bool) { return true, "", true }

// Owed reports that the window asks for a present although nothing changed.
func (c *GPUWindowSurface) Owed() bool { return c.layer != nil && c.win.LayerLacks() }

// Present shows the frame s holds.
func (c *GPUWindowSurface) Present(s *GPUSurface, _ Damage, _ bool) (GPUPresent, error) {
	if s.target == nil {
		return 0, errors.New("gpu: a layer presents a surface that holds no frame")
	}
	if c.layer == nil {
		err := c.win.TakeLayer(func(layer uintptr) (platform.LayerUser, error) {
			var err error
			if c.layer, err = gpu.NewLayer(c.g.dev, layer); err != nil {
				return platform.LayerUser{}, err
			}
			return platform.LayerUser{Suspend: c.layer.Suspend, Gone: c.Close}, nil
		})
		if err != nil {
			return 0, c.g.note(err)
		}
	}
	res, err := c.layer.Present(s.target)
	c.Stats = c.layer.Stats
	if err != nil {
		return 0, c.g.note(err)
	}
	switch res {
	case gpu.SwapchainRetry:
		return GPUPresentBusy, nil
	case gpu.SwapchainHidden:
		return GPUPresentDropped, nil
	}
	c.win.LayerPresented()
	return GPUPresentShown, nil
}

// Release does nothing: a hidden window's layer keeps what it shows, and a
// Present of the window takes it away (Close).
func (c *GPUWindowSurface) Release() {}

// Close ends the layer's use.
func (c *GPUWindowSurface) Close() {
	if c.layer != nil {
		c.layer.Close()
		c.layer = nil
	}
}
