//go:build !telacpu

package gpu

import (
	"image"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
)

// hasBackend reports whether this build has a device backend.
const hasBackend = true

// imageSetsPerPool is the Vulkan device's: more images than one of its pools
// has room for are no case of their own here.
const imageSetsPerPool = 64

// eachDevice runs f as a subtest with the phone's GPU, whose device is closed
// afterwards. What Metal reports until then fails the test.
func eachDevice(t *testing.T, f func(t *testing.T, dev Device)) {
	t.Helper()
	dev, err := Open(Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Run(deviceLabel(dev.Name()), func(t *testing.T) {
		defer dev.Close()
		defer func() {
			d := dev.(*metalDevice)
			if d.usable() != nil {
				return // closed, or the test saw it
			}
			if err := d.submit(); err != nil {
				t.Error(err)
			}
			if err := d.reap(0); err != nil {
				t.Error(err)
			}
		}()
		f(t, dev)
	})
}

// offscreenTargets is the number of offscreen targets the device holds, and
// imagesMade that of the image textures it created.
func offscreenTargets(dev Device) int { return len(dev.(*metalDevice).targets) }
func imagesMade(dev Device) int       { return dev.(*metalDevice).made }

// TestSuspend checks that a device in the background gives the GPU nothing
// and loses nothing: what is drawn meanwhile is there afterwards.
func TestSuspend(t *testing.T) {
	eachDevice(t, func(t *testing.T, dev Device) {
		d := dev.(*metalDevice)
		target, err := dev.NewTarget(32, 32)
		if err != nil {
			t.Fatal(err)
		}
		defer target.Close()
		var r Renderer
		draw := func(dl *gfx.DisplayList, clear gfx.Color) {
			t.Helper()
			if _, err := r.Render(target, dl, Options{Clear: &clear}); err != nil {
				t.Fatal(err)
			}
		}
		draw(nil, gfx.White)
		d.suspend(true)
		if d.cmd != 0 || len(d.flight) == 0 {
			t.Fatal("suspending did not submit what was pending")
		}
		n := len(d.flight)
		draw(regionScene(), gfx.Black)
		if err := d.submit(); err != nil || len(d.flight) > n || d.cmd == 0 {
			t.Fatalf("submitted in the background: %v", err)
		}
		if err := target.ReadPixels(image.NewRGBA(image.Rect(0, 0, 32, 32)), image.Rect(0, 0, 32, 32)); err == nil {
			t.Error("ReadPixels in the background gave no error")
		}
		d.suspend(false)
		cpu := image.NewRGBA(image.Rect(0, 0, 32, 32))
		raster.Render(cpu, regionScene(), raster.Options{Clear: &gfx.Black})
		within(t, "after the background", readAll(t, target), cpu)
	})
}
