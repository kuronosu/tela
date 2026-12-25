//go:build teladev

package camera

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/core"
)

// The next build of tela dev opens the camera while the one before still has it: it waits
// for it, without an error.
func TestHandover(t *testing.T) {
	cams, busy := device.NewFake(), 0
	d := &driverOf{devices: cams.Devices, open: func(ctx context.Context, cfg device.Config) (device.Stream, error) {
		if busy > 0 {
			busy--
			return nil, device.ErrInUse
		}
		return cams.Open(ctx, cfg)
	}}
	var c *Camera
	var errs []error
	component := func() tela.Node {
		c = UseCamera(OnError(func(err error) { errs = append(errs, err) }))
		return c.View()
	}
	until := mountWith(t, d, component)
	on := func() bool { // Live is kept by the reload
		if c == nil {
			return false
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.last != nil
	}
	until("the camera", on)
	var state []byte
	core.CaptureAppDevState(func(b []byte, _ core.DevStateReport, err error) { state = b })
	until("the state", func() bool { return state != nil })
	core.SetDevSeed(state)
	c, busy = nil, 2
	until = mountWith(t, d, component)
	until("the camera of the next build", on)
	if busy != 0 || errs != nil {
		t.Errorf("%d answers left, and errors: %v", busy, errs)
	}
}

// Another program that has the camera is told after a while, and at once to who opens it
// later, or without a reload.
func TestHandoverEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		n := 0
		d := &driverOf{open: func(context.Context, device.Config) (device.Stream, error) { n++; return nil, device.ErrInUse }}
		try := func(ctx context.Context, c *Camera, gen int, want error, most time.Duration) {
			t.Helper()
			n = 0
			began := time.Now()
			_, err := c.openWith(ctx, d, device.Config{}, gen)
			if took := time.Since(began); !errors.Is(err, want) || took > most || most > 0 != (n > 1) {
				t.Errorf("%v after %v and %d times", err, took, n)
			}
		}
		restored := &Camera{saved: &saved{On: true}}
		try(t.Context(), restored, 1, device.ErrInUse, handover+retry)
		try(t.Context(), restored, 2, device.ErrInUse, 0)
		try(t.Context(), &Camera{}, 1, device.ErrInUse, 0)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		try(ctx, restored, 1, context.DeadlineExceeded, time.Second)
	})
}
