//go:build !telacpu && (linux || windows) && (amd64 || arm64)

package core

import (
	"testing"

	"github.com/kuronosu/tela/internal/gfx/gpu"
	"github.com/kuronosu/tela/internal/gfx/gpu/gputest"
)

// The changes of TestDamageOfClips in a window that the GPU draws.
func TestGPUDamageOfClips(t *testing.T) {
	gputest.EachDevice(t, func(t *testing.T, dev gpu.Device) {
		for _, s := range clipScenes() {
			t.Run(s.name, func(t *testing.T) {
				var set func(bool)
				x := newGPURig(t, dev, Options{Root: Component(func() Node {
					on, st := UseStateSet(false)
					set = st
					if on {
						return s.to()
					}
					return s.from()
				})}, 200, 200, 1)
				x.settle("mount")
				set(true)
				x.settle("the change")
				if !x.h.Tree().lay.rasGPU {
					t.Fatalf("not drawn by the GPU: %s", x.log)
				}
				set(false)
				x.settle("back")
				x.c.finish(x.h)
			})
		}
	})
}
