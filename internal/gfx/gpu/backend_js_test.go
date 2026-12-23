package gpu

import (
	"testing"
	"time"
)

// hasBackend reports whether this build has a device backend.
const hasBackend = true

// imageSetsPerPool is the Vulkan device's: more images than one of its pools
// has room for are no case of their own here.
const imageSetsPerPool = 64

// eachDevice runs f as a subtest with the browser's GPU, whose device is
// closed afterwards. It skips where there is no browser (the go command runs
// tests in Node) or it has no WebGPU. TestLiveDevice runs these tests in a
// Chromium, once with each GPU of the machine.
func eachDevice(t *testing.T, f func(t *testing.T, dev Device)) {
	t.Helper()
	dev, err := Open(Config{})
	if err != nil {
		t.Skip(err)
	}
	t.Run(deviceLabel(dev.Name()), func(t *testing.T) {
		defer dev.Close()
		defer func() {
			// What the browser finds wrong it says later.
			if d := dev.(*webDevice); !d.closed && d.err == nil {
				_ = d.flush()
				time.Sleep(20 * time.Millisecond)
				if d.obj.Get("error").Truthy() {
					t.Error(d.obj.Get("error"))
				}
			}
		}()
		f(t, dev)
	})
}

// offscreenTargets is the number of offscreen targets the device holds, and
// imagesMade that of the image textures it created.
func offscreenTargets(dev Device) int { return len(dev.(*webDevice).targets) }
func imagesMade(dev Device) int       { return dev.(*webDevice).made }
