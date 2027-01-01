//go:build !telacpu

package core

import (
	"errors"
	"image"

	"github.com/kuronosu/tela/internal/gfx/gpu"
	"github.com/kuronosu/tela/internal/platform"
)

// The frames of an Android window presented through a swapchain on the
// surface of its Activity (ADR-394; gpuhost.go has the design). It is
// gpuwin.go's with a surface that comes and goes: the window lends it, and
// may want it back at any time (platform.AndroidSurfacePresenter).

// surfacePresenter is a window whose frames the GPU presents itself.
type surfacePresenter = platform.AndroidSurfacePresenter

// GPUWindowSurface presents the frames of a GPUSurface in the window of an
// Activity. It belongs to the UI thread, like the window.
type GPUWindowSurface struct {
	g   *GPU
	win platform.AndroidSurfacePresenter
	// sc is the swapchain on the surface the window lent, nil without one.
	sc *gpu.Swapchain
	// Stats are the swapchain's (gpu.SwapchainStats) after the last
	// Present.
	Stats gpu.SwapchainStats
}

// NewGPUWindowSurface returns the presenter of a window drawn by g. It
// takes the window's surface at its first Present.
func NewGPUWindowSurface(g *GPU, win platform.AndroidSurfacePresenter) *GPUWindowSurface {
	return &GPUWindowSurface{g: g, win: win}
}

// Ready reports whether the window can be presented through a swapchain
// right now. why says what is missing; expected is false when that is by
// design, not worth a line of the log.
func (c *GPUWindowSurface) Ready() (ok bool, why string, expected bool) {
	if !c.win.SurfaceFree() {
		return false, "the CPU drew on the window's surface", false
	}
	if c.g.WindowPresenter() == nil {
		return false, "the GPU device presents to no window", true
	}
	return true, "", true
}

// Owed reports whether the window asks for a whole present although nothing
// changed: never, since every new surface comes with a ConfigureEvent.
func (c *GPUWindowSurface) Owed() bool { return false }

// Present brings an image of the swapchain to the frame s holds and
// presents it. d is the damage of the frames drawn into s since the last
// Present, and full reports that the window must be given the whole frame.
// Without a surface the frame is dropped (GPUPresentDropped). After an
// error the caller closes the presenter and presents the frame with
// Window.Present, read back.
func (c *GPUWindowSurface) Present(s *GPUSurface, d Damage, full bool) (GPUPresent, error) {
	if s.target == nil {
		return 0, errors.New("gpu: a window's swapchain presents a surface that holds no frame")
	}
	res, err := c.present(s, d, full)
	if err = c.g.note(err); err != nil && !c.g.Lost() && !c.win.SurfaceHeld() {
		// The system took the surface away in the middle.
		c.Close()
		return GPUPresentDropped, nil
	}
	return res, err
}

func (c *GPUWindowSurface) present(s *GPUSurface, d Damage, full bool) (GPUPresent, error) {
	if c.sc == nil {
		wp := c.g.WindowPresenter()
		if wp == nil {
			return 0, errors.New("gpu: the GPU device presents to no window")
		}
		window := c.win.TakeSurface(c.Close)
		if window == 0 {
			return GPUPresentDropped, nil
		}
		sc, err := wp.NewSwapchain(gpu.NativeWindow{Window: window})
		if err != nil {
			return 0, err
		}
		c.sc = sc
	}
	var damage []image.Rectangle
	if !d.Full {
		damage = d.Changed()
	}
	res, err := c.sc.Present(s.target, damage, d.Full, full)
	c.Stats = c.sc.Stats
	if err != nil {
		return 0, err
	}
	if res != gpu.SwapchainShown {
		return GPUPresentBusy, nil
	}
	if presented, ok := c.sc.LastPresent(); ok {
		c.win.SurfacePresented(presented)
	}
	return GPUPresentShown, nil
}

// Release is Close: the CPU may draw on the window only once the Vulkan
// surface is gone, not the swapchain alone.
func (c *GPUWindowSurface) Release() { c.Close() }

// Close destroys the swapchain and the Vulkan surface, and gives the
// window's back: the window asks for it, it closes, after an error, when the
// GPU goes and when the app quits. The next Present takes it again.
func (c *GPUWindowSurface) Close() {
	if c.sc != nil {
		c.sc.Close()
		c.sc = nil
	}
	c.win.GiveSurface()
}
