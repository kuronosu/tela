//go:build !ios

// Package auto opens the cameras of the platform.
package auto

import (
	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/avf"
)

// Driver returns the cameras of the computer. It loads and opens nothing.
func Driver() (device.Driver, error) { return avf.Get(), nil }
