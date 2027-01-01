//go:build !js && (telacpu || !(amd64 || arm64) || !(linux || windows || ios))

package gpu

// Open opens the GPU device. This build has none: it returns
// ErrUnavailable, and the caller renders with the CPU rasterizer.
func Open(Config) (Device, error) { return nil, ErrUnavailable }

// Driver is the graphics API of a device, which this build has none of.
type Driver struct{}

// Load returns a driver without devices.
func Load(Config) *Driver { return &Driver{} }

// Open returns ErrUnavailable.
func (*Driver) Open(cfg Config) (Device, error) { return Open(cfg) }

// Close does nothing.
func (*Driver) Close() {}
