//go:build teladev

package camera

import (
	"context"
	"errors"
	"time"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/core"
)

// The codec of a camera for tela dev (ADR-113): a reload keeps whether it is open.
// Release builds do not have these methods.

func (c *Camera) GobEncode() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return core.DevEncode(saved{On: c.on})
}

func (c *Camera) GobDecode(b []byte) error {
	var s saved
	if err := core.DevDecode(b, &s); err != nil {
		return err
	}
	c.saved = &s
	return nil
}

// The build before has the camera until it quits, which tela dev asks it to when it
// shows the first frame of this one (dev_super.go).
const (
	handover = 5 * time.Second // that frame, and devloop.StopTimeout
	retry    = 100 * time.Millisecond
)

// openWith opens a camera. The one that was open before the reload it tries again while
// it is in use.
func (c *Camera) openWith(ctx context.Context, drv device.Driver, cfg device.Config, gen int) (device.Stream, error) {
	end := time.Now().Add(handover)
	for {
		s, err := drv.Open(ctx, cfg)
		if gen != 1 || c.saved == nil || !errors.Is(err, device.ErrInUse) || time.Now().After(end) {
			return s, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(retry):
		}
	}
}
