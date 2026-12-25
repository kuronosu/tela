//go:build !teladev

package camera

import (
	"context"

	"github.com/kuronosu/tela/internal/camera/device"
)

func (c *Camera) openWith(ctx context.Context, drv device.Driver, cfg device.Config, _ int) (device.Stream, error) {
	return drv.Open(ctx, cfg)
}
