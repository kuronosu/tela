//go:build telagpu && !js && !ios

package core

import (
	"fmt"

	"github.com/kuronosu/tela/internal/gfx/gpu"
)

// startGPU opens the GPU and calls done with it.
func (h *Host) startGPU(cfg gpu.Config, done func(*GPU, error)) {
	done(OpenGPUWith(cfg, h.logGPU))
}

func (h *Host) logGPU(msg string) { fmt.Fprintln(h.log, "tela: gpu:", msg) }

// goneGPU runs after the device was lost and reports whether another one
// will be opened: a program keeps the CPU rasterizer.
func (h *Host) goneGPU(error) bool { return false }

func prefetchGPU() {}
