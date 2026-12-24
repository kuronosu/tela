//go:build !js

package gpu

import "errors"

// ErrUnavailable is returned by Open when the program has no GPU device
// backend: it was built without the tag telagpu, or for a system whose
// backend does not exist yet (macOS). In a browser, when it gives no device.
var ErrUnavailable = errors.New("gpu: no GPU backend in this build (it needs the build tag telagpu, on Linux, Windows or iOS)")
