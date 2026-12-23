//go:build !js

package platform

import "runtime"

// hostOS is the operating system the program runs on, a runtime.GOOS value.
func hostOS() string { return runtime.GOOS }
