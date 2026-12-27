//go:build linux && !android

package auto

import (
	"cmp"
	"context"
	"errors"
	"strings"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/pipewire"
)

// both is the cameras of Linux (ADR-428): those that the kernel gives, and after them
// those that only the server, PipeWire, has. An app that asks for any camera, on a
// computer whose kernel gives one, does not reach the server.
type both struct {
	kernel, server device.Driver
	// sandbox is a Flatpak. The kernel gives cameras there only to an app with
	// --device=all, which then needs no portal, and the server has the same ones.
	sandbox bool
}

// Devices implements device.Driver.
func (b *both) Devices() ([]device.Info, error) {
	list, err := b.kernel.Devices()
	if b.sandbox && len(list) > 0 {
		return list, nil
	}
	more, why := b.server.Devices()
	list = append(list, more...)
	if len(list) > 0 {
		return list, nil
	}
	if b.sandbox {
		return nil, why
	}
	return nil, cmp.Or(err, why)
}

// Watch implements device.Driver.
func (b *both) Watch(changed func()) (stop func()) {
	kernel, server := b.kernel.Watch(changed), b.server.Watch(changed)
	return func() {
		kernel()
		server()
	}
}

// Open implements device.Driver.
func (b *both) Open(ctx context.Context, cfg device.Config) (device.Stream, error) {
	switch {
	case strings.HasPrefix(cfg.Device, pipewire.Prefix):
		return b.server.Open(ctx, cfg)
	case cfg.Device != "":
		return b.kernel.Open(ctx, cfg)
	case cfg.Side != device.AnySide && !b.sandbox: // the kernel does not know them
		list, _ := b.server.Devices()
		for _, c := range list {
			if c.Side == cfg.Side {
				cfg.Device = c.ID
				return b.server.Open(ctx, cfg)
			}
		}
	}
	s, err := b.kernel.Open(ctx, cfg)
	if !errors.Is(err, device.ErrNoCamera) && !errors.Is(err, device.ErrPermission) {
		return s, err
	}
	s, why := b.server.Open(ctx, cfg)
	if b.sandbox || !errors.Is(why, device.ErrNoCamera) {
		return s, why
	}
	return nil, err // it knows more
}
