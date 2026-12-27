//go:build !android

// Package auto opens the cameras of the platform.
package auto

import (
	"os"
	"slices"
	"sync"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/pipewire"
	"github.com/kuronosu/tela/internal/camera/device/v4l2"
)

// Driver returns the cameras of the computer. It opens nothing.
func Driver() (device.Driver, error) { return driver(), nil }

var driver = sync.OnceValue(func() device.Driver {
	kernel := v4l2.Get()
	if _, err := os.Stat("/.flatpak-info"); err == nil {
		return &both{kernel: kernel, server: pipewire.NewPortal(), sandbox: true}
	}
	return &both{kernel: kernel, server: pipewire.New(func() func(string) bool {
		nodes := kernel.Nodes()
		return func(node string) bool { return slices.Contains(nodes, node) }
	})}
})
