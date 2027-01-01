//go:build js || (!telacpu && (amd64 || arm64) && (linux || windows || ios))

package main

import "github.com/kuronosu/tela/internal/core"

func renderer(h *core.Host) string {
	if h.GPU() != nil {
		return "GPU"
	}
	return "CPU"
}
