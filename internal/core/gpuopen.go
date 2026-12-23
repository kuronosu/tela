//go:build telagpu && !js

package core

import "github.com/kuronosu/tela/internal/gfx/gpu"

// startGPU opens the GPU and calls done with it.
func (h *Host) startGPU(cfg gpu.Config, done func(*GPU, error)) {
	done(OpenGPUWith(cfg, h.logGPU))
}

// goneGPU runs after the device was lost and reports whether another one
// will be opened: a program keeps the CPU rasterizer.
func (h *Host) goneGPU(error) bool { return false }

func prefetchGPU() {}
