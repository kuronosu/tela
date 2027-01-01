//go:build !telacpu && (linux || windows) && (amd64 || arm64)

package gpu

import (
	"errors"
	"fmt"
	"image"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/gfxtest"
	"github.com/kuronosu/tela/internal/vk"
)

// hasBackend reports whether this build has a device backend.
const hasBackend = true

// messages collects what the validation layer and the drivers report.
type messages struct {
	mu   sync.Mutex
	list []vk.DebugMessage
}

func (m *messages) add(msg vk.DebugMessage) {
	m.mu.Lock()
	m.list = append(m.list, msg)
	m.mu.Unlock()
}

// report fails the test for every message when validating, and logs them
// otherwise.
func (m *messages) report(t testing.TB) {
	t.Helper()
	m.mu.Lock()
	list := m.list
	m.list = nil
	m.mu.Unlock()
	for _, msg := range list {
		if validating() {
			t.Errorf("%s", msg)
		} else {
			t.Logf("%s", msg)
		}
	}
}

func validating() bool { return os.Getenv("TELA_VK_VALIDATE") == "1" }

// eachDevice runs f as a subtest for every physical device, with a device
// that is closed afterwards; what Vulkan reports until then, objects left
// alive included, fails the test under TELA_VK_VALIDATE=1. It skips
// without Vulkan.
func eachDevice(t *testing.T, f func(t *testing.T, dev Device)) {
	t.Helper()
	if err := vk.Load(); err != nil {
		t.Skipf("Vulkan is not available: %v", err)
	}
	msgs := &messages{}
	inst, err := vk.NewInstance(vk.InstanceConfig{AppName: "tela gpu tests", Validation: validating(), Debug: msgs.add})
	if err != nil {
		if validating() {
			t.Fatalf("TELA_VK_VALIDATE=1: %v", err)
		}
		t.Skipf("no Vulkan instance: %v", err)
	}
	defer func() {
		inst.Destroy()
		msgs.report(t)
	}()
	devices, err := inst.Devices()
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) == 0 {
		t.Skip("Vulkan has no usable physical device (Vulkan 1.1 with a graphics queue)")
	}
	for _, info := range devices {
		t.Run(deviceLabel(info.Name), func(t *testing.T) {
			dev, err := OpenVulkan(inst, info)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				dev.Close()
				msgs.report(t)
			}()
			f(t, dev)
		})
	}
}

// offscreenTargets is the number of offscreen targets the device holds, and
// imagesMade that of the image textures it created.
func offscreenTargets(dev Device) int { return len(dev.(*vkDevice).offscreen) }
func imagesMade(dev Device) int       { return dev.(*vkDevice).made }

// TestDeviceLost checks that a device that reported VK_ERROR_DEVICE_LOST
// stays lost: every call fails with ErrDeviceLost, and Close still
// destroys what the device holds (the validation layer reports what it
// leaves).
func TestDeviceLost(t *testing.T) {
	eachDevice(t, func(t *testing.T, dev Device) {
		target, err := dev.NewTarget(32, 32)
		if err != nil {
			t.Fatal(err)
		}
		var r Renderer
		if _, err := r.Render(target, regionScene(), Options{Clear: &gfx.White}); err != nil {
			t.Fatal(err)
		}
		d := dev.(*vkDevice)
		// Another error is passed on as it is.
		other := fmt.Errorf("gpu: submitting: %w", vk.ErrorOutOfDeviceMemory)
		if err := d.check(other); err != other || d.lost.Load() {
			t.Fatalf("check(%v) = %v, lost %v", other, err, d.lost.Load())
		}
		err = d.check(fmt.Errorf("gpu: waiting for the frame: %w", vk.ErrorDeviceLost))
		if !errors.Is(err, ErrDeviceLost) || !errors.Is(err, vk.ErrorDeviceLost) {
			t.Fatalf("the error of a lost device is %v", err)
		}
		if _, err := r.Render(target, nil, Options{Clear: &gfx.White}); !errors.Is(err, ErrDeviceLost) {
			t.Errorf("Render on a lost device: %v", err)
		}
		if err := target.ReadPixels(image.NewRGBA(image.Rect(0, 0, 32, 32)), image.Rect(0, 0, 32, 32)); !errors.Is(err, ErrDeviceLost) {
			t.Errorf("ReadPixels on a lost device: %v", err)
		}
		if err := target.Shift(image.Rect(0, 0, 32, 32), 1, 1); !errors.Is(err, ErrDeviceLost) {
			t.Errorf("Shift on a lost device: %v", err)
		}
		if _, err := dev.NewTarget(8, 8); !errors.Is(err, ErrDeviceLost) {
			t.Errorf("NewTarget on a lost device: %v", err)
		}
		r.Trim() // releases what the device holds: nothing is drawn
		target.Close()
	})
}

// TestBufferWithoutMemory: a buffer that the device had no memory for is made
// by the next frame, also by one with nothing for it, whose shaders' set names
// it all the same.
func TestBufferWithoutMemory(t *testing.T) {
	eachDevice(t, func(t *testing.T, dev Device) {
		d := dev.(*vkDevice)
		// As newBuffer leaves it when AllocateMemory fails.
		d.destroyBuffer(&d.edges)
		var err error
		if d.edges.buf, err = d.dev.CreateBuffer(&vk.BufferCreateInfo{SType: vk.StructureTypeBufferCreateInfo, Size: 4096, Usage: vk.BufferUsageStorageBuffer, SharingMode: vk.SharingModeExclusive}); err != nil {
			t.Fatal(err)
		}
		if err := d.growBuffer(&d.edges, 0, vk.BufferUsageStorageBuffer); err != nil || d.edges.mem == 0 {
			t.Errorf("the next frame leaves the buffer without memory: %v", err)
		}
	})
}

// TestWaitTimeout checks that a submission whose wait fails, a timeout
// included, loses the device: the submission may still run, so the call
// fails with ErrDeviceLost (the caller moves every window to the CPU) and
// nothing is submitted or reused after it, for every kind of wait (a
// render, a read, a shift).
func TestWaitTimeout(t *testing.T) {
	for _, op := range []string{"Render", "ReadPixels", "Shift"} {
		t.Run(op, func(t *testing.T) {
			eachDevice(t, func(t *testing.T, dev Device) {
				target, err := dev.NewTarget(32, 32)
				if err != nil {
					t.Fatal(err)
				}
				defer target.Close()
				var r Renderer
				defer r.Trim()
				if _, err := r.Render(target, regionScene(), Options{Clear: &gfx.White}); err != nil {
					t.Fatal(err)
				}
				d := dev.(*vkDevice)
				waits := 0
				d.waitErr = func() error {
					// Nobody waited: the submission is in flight, as one that
					// timed out.
					waits++
					return vk.Timeout
				}
				switch op {
				case "Render":
					_, err = r.Render(target, regionScene(), Options{Clear: &gfx.Black})
				case "ReadPixels":
					err = target.ReadPixels(image.NewRGBA(image.Rect(0, 0, 32, 32)), image.Rect(0, 0, 32, 32))
				case "Shift":
					err = target.Shift(image.Rect(0, 0, 32, 32), 1, 1)
				}
				if !errors.Is(err, ErrDeviceLost) || !errors.Is(err, vk.Timeout) || !d.lost.Load() {
					t.Fatalf("%s whose wait timed out: %v (lost %v), want an error that wraps ErrDeviceLost and the timeout", op, err, d.lost.Load())
				}
				// Nothing is submitted after it.
				before := waits
				if err := target.ReadPixels(image.NewRGBA(image.Rect(0, 0, 32, 32)), image.Rect(0, 0, 32, 32)); !errors.Is(err, ErrDeviceLost) {
					t.Errorf("ReadPixels after the timeout: %v", err)
				}
				if _, err := r.Render(target, regionScene(), Options{Clear: &gfx.White}); !errors.Is(err, ErrDeviceLost) {
					t.Errorf("Render after the timeout: %v", err)
				}
				if waits != before {
					t.Errorf("%d submissions after the timeout", waits-before)
				}
			})
		})
	}
}

// BenchmarkYUV measures a window frame that shows a new frame of a video,
// 4:2:0 at 8 bits: at its size, its planes uploaded and converted (upload)
// and the same frame drawn again (draw: the conversion alone); at half its
// size, drawn again (half: four pixels converted per pixel shown). And, to
// compare, the frame's pixels drawn again as an image (rgba, rgba_half).
// The time is the device's, the wait for the GPU included; the
// rasterizer's conversion is gfx's BenchmarkYUV.
func BenchmarkYUV(b *testing.B) {
	if err := vk.Load(); err != nil {
		b.Skipf("Vulkan is not available: %v", err)
	}
	inst, err := vk.NewInstance(vk.InstanceConfig{AppName: "tela gpu benchmarks"})
	if err != nil {
		b.Skipf("no Vulkan instance: %v", err)
	}
	defer inst.Destroy()
	devices, err := inst.Devices()
	if err != nil {
		b.Fatal(err)
	}
	modes := []struct {
		name               string
		upload, rgba, half bool
	}{{"upload", true, false, false}, {"draw", false, false, false}, {"half", false, false, true},
		{"rgba", false, true, false}, {"rgba_half", false, true, true}}
	for _, info := range devices {
		dev, err := OpenVulkan(inst, info)
		if err != nil {
			b.Fatal(err)
		}
		for _, size := range []struct {
			name string
			w, h int
		}{{"1080p", 1920, 1080}, {"4K", 3840, 2160}} {
			pics := [2]*gfx.YUV{
				gfxtest.YUVBars(size.w, size.h, gfx.YUV420, 8, gfx.BT709, false),
				noisePicture(size.w, size.h, gfx.YUV420, 8, gfx.BT709, false, 1),
			}
			rgba := gfx.NewStreamImage(size.w, size.h, gfx.NewYUVImage(pics[0], 0).Pix(), true, 6)
			for _, mode := range modes {
				b.Run(fmt.Sprintf("%s/%s/%s", deviceLabel(info.Name), size.name, mode.name), func(b *testing.B) {
					w, h := size.w, size.h
					if mode.half {
						w, h = w/2, h/2
					}
					target, err := dev.NewTarget(w, h)
					if err != nil {
						b.Fatal(err)
					}
					defer target.Close()
					var r Renderer
					img := gfx.NewYUVImage(pics[0], 5)
					if mode.rgba {
						img = rgba
					}
					var draw time.Duration
					n := 0
					for b.Loop() {
						if mode.upload {
							img = gfx.NewYUVImage(pics[n%2], 5)
						}
						res, err := r.Render(target, drawFull(img, w, h), Options{})
						if err != nil {
							b.Fatal(err)
						}
						r.EndFrame()
						draw += res.Draw
						n++
					}
					b.ReportMetric(float64(draw.Microseconds())/1000/float64(n), "draw-ms/op")
				})
			}
		}
		dev.Close()
	}
}
