package core

import (
	"image"
	"time"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
	"github.com/kuronosu/tela/internal/platform"
)

// MaxRenderFrames bounds the frames of a headless render of one screen
// (Render, and the headless entry points of telatest): a tree whose every
// frame asks for another (state set by a layout effect on each build) is
// rendered as of the last of them.
const MaxRenderFrames = 8

// DefaultAsyncWait is how long a headless render waits for the UseAsync
// runs in flight (ADR-307), in real time.
const DefaultAsyncWait = 5 * time.Second

// AsyncWait returns the limit of the wait for UseAsync runs.
func (o RenderOptions) AsyncWait() time.Duration {
	if o.AsyncLimit > 0 {
		return o.AsyncLimit
	}
	return DefaultAsyncWait
}

// RenderOptions configures Render.
type RenderOptions struct {
	Config
	// Width and Height are the logical size of the viewport; zero means
	// platform.DefaultWindowSize.
	Width, Height float32
	// Scale is the display scale (device pixels per logical pixel); zero
	// means 1.
	Scale float32
	// AsyncLimit is how long, in real time, Render waits for the UseAsync
	// runs in flight before it draws the screen as it is (their loading
	// state); zero means DefaultAsyncWait.
	AsyncLimit time.Duration
	// Transparent renders over a transparent canvas, as a transparent
	// window shows the app (tela.App.Transparent, ADR-249): the image
	// keeps the alpha where the root has no opaque background.
	Transparent bool
	// Safe and Keyboard are the insets of the window (Tree.SetInsets).
	Safe     platform.Insets
	Keyboard float32
}

// Render mounts root in a new Tree without a window, runs every phase for
// the given logical size and scale, and returns the display list (logical
// pixels) and the rendered image (physical pixels, sized by
// platform.PhysicalSize like a window's framebuffer). Goldens, `tela
// snapshot` and telatest use it. Without opts.Fonts the tree uses the
// default font set the binary registers (internal/stdfonts, which tests
// and telatest link, so goldens are the same on every machine, ADR-008),
// else the installed system fonts (Config.Fonts).
//
// The frame's effects run as in a window: layout effects before paint,
// the others after rasterizing. Then the tree is unmounted, running the
// cleanups. A tree that has work after the first frame (a UseBounds Value
// the frame measured, state a layout effect set) gets more frames, at most
// MaxRenderFrames in all, as a window gives it within a few vsyncs; the
// passive effects of a frame run at the start of the next one, so state
// they set is rendered only when such frames run. Without opts.IDPrefix,
// UseID strings start with "r-", so they do not depend on the trees made
// before in the process.
func Render(root Node, opts RenderOptions) (*gfx.DisplayList, *image.RGBA) {
	size := gfx.Size{W: opts.Width, H: opts.Height}
	if size.W == 0 && size.H == 0 {
		size = gfx.Size{W: platform.DefaultWindowSize.W, H: platform.DefaultWindowSize.H}
	}
	cfg := opts.Config
	if cfg.IDPrefix == "" {
		cfg.IDPrefix = "r-"
	}
	t := NewTree(cfg)
	t.SetViewport(size)
	t.SetScale(opts.Scale)
	t.SetTransparentCanvas(opts.Transparent)
	t.SetInsets(opts.Safe, opts.Keyboard)
	t.Mount(root)
	dl := t.Settle()
	if last := t.AwaitAsync(opts.AsyncWait()); last != nil {
		dl = last
	}
	var img *image.RGBA
	if t.Debug() != 0 {
		// Debug overlays are drawn over the frame (debug.go).
		img = t.newImage(opts.Scale)
		var r raster.Renderer
		t.RasterizeFrame(img, &r, true)
	} else {
		img = t.Rasterize(dl, opts.Scale)
	}
	t.FlushEffects()
	t.Unmount()
	return dl, img
}

// Settle runs a frame, and more while the tree has work, at most
// MaxRenderFrames in all, and returns the display list of the last one.
func (t *Tree) Settle() *gfx.DisplayList {
	dl, _ := t.Frame()
	for i := 1; i < MaxRenderFrames && t.Dirty(); i++ {
		dl, _ = t.Frame()
	}
	return dl
}

// Rasterize renders a display list of this tree (from Frame) into a new
// image of the viewport at the given scale (zero means 1), over the
// canvas color (over nothing for a transparent canvas, which the list
// fills). The list snaps box edges for the tree's Scale, which should be
// the same.
func (t *Tree) Rasterize(dl *gfx.DisplayList, scale float32) *image.RGBA {
	img := t.newImage(scale)
	raster.Clear(img, image.Rectangle{}, t.clearColor())
	raster.Render(img, dl, raster.Options{Scale: scale})
	return img
}

// newImage returns an empty image of the viewport at the given scale
// (zero means 1).
func (t *Tree) newImage(scale float32) *image.RGBA { return image.NewRGBA(t.pixels(scale)) }

// pixels returns the bounds of an image of the viewport at the given scale
// (zero means 1).
func (t *Tree) pixels(scale float32) image.Rectangle {
	if scale == 0 {
		scale = 1
	}
	phys := platform.PhysicalSize(platform.Size{W: t.viewport.W, H: t.viewport.H}, float64(scale))
	return image.Rect(0, 0, phys.X, phys.Y)
}
