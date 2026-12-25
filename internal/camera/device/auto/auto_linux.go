//go:build !android

// Package auto opens the cameras of the platform.
package auto

import (
	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/v4l2"
)

// Driver returns the cameras of the computer. It opens nothing.
func Driver() (device.Driver, error) { return v4l2.Get(), nil }
