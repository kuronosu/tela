//go:build !js

package gpu

import "errors"

// ErrUnavailable is returned by Open when the program has no GPU device
// backend: it was built with the tag telacpu, or for a system or a processor
// that has none (macOS, 386). In a browser, when it gives no device.
var ErrUnavailable = errors.New("gpu: no GPU backend in this build (Linux, Windows, Android and iOS have one, on amd64 and arm64, without the build tag telacpu)")
