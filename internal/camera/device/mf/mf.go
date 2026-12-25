// Package mf is the cameras of Windows (ADR-411), through Media Foundation: those of
// USB, those of a laptop, and the virtual ones that programs make.
//
// Windows asks the user for nothing, but its privacy settings may keep the cameras
// from the app. A version that is being tested asks, the first time.
//
// References: Microsoft's "Using the Source Reader in Asynchronous Mode", and
// Chromium's media/capture/video/win.
package mf

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/mfapi"
)

// Driver is the device.Driver.
type Driver struct {
	sys   system
	turns device.Turns

	mu       sync.Mutex
	watchers map[*byte]func()
	unwatch  func()
}

func newDriver(sys system) *Driver { return &Driver{sys: sys, watchers: map[*byte]func(){}} }

// Devices implements device.Driver. The privacy settings hide no camera.
func (d *Driver) Devices() ([]device.Info, error) {
	list, err := d.sys.cameras()
	return list, refusal("the cameras", err)
}

// refusal says what an error of Windows' about a camera means.
func refusal(what string, err error) error {
	if err == nil || errors.Is(err, device.ErrUnsupported) || errors.Is(err, device.ErrNoCamera) {
		return err
	}
	if errors.Is(err, mfapi.ErrMissing) {
		return device.Advice{
			Err: fmt.Errorf("%w: %w", device.ErrUnsupported, err),
			Do:  "install the Media Feature Pack, in the optional features of Windows' Settings, and restart",
		}
	}
	var hr mfapi.HRESULT
	errors.As(err, &hr)
	switch hr {
	case mfapi.EAccessDenied:
		return device.Advice{
			Err: fmt.Errorf("%w: %s: %w", device.ErrPermission, what, err),
			Do: `in Settings > Privacy & security > Camera (ms-settings:privacy-webcam) turn on "Camera access" and "Let desktop apps access your camera", ` +
				`or the app itself if it is in the list, and open it again`,
		}
	case mfapi.EFailedStart: // also of a USB bus that other cameras leave no room
		return device.Advice{
			Err: fmt.Errorf("%w: %s: %w", device.ErrInUse, what, err),
			Do:  "close the program that uses it, or connect it to another port, and open it again",
		}
	case mfapi.EDevicePreempted, mfapi.ESharingViolation, mfapi.EBusy, mfapi.ENoResources:
		return fmt.Errorf("%w: %s: %w", device.ErrInUse, what, err)
	case mfapi.EDeviceInvalidated, mfapi.ENotConnected:
		return fmt.Errorf("%w: %s was unplugged: %w", device.ErrNoCamera, what, err)
	}
	return fmt.Errorf("camera: %s: %w", what, err)
}

// Open implements device.Driver.
func (d *Driver) Open(ctx context.Context, cfg device.Config) (device.Stream, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s := newStream(cfg)
	go s.run(ctx, d)
	select {
	case err := <-s.opened:
		if err != nil {
			<-s.done
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			s.Close()
			return nil, err
		}
		return s, nil
	case <-ctx.Done():
		// It may be waiting for the user, and turns the camera off if it gets it.
		s.stop()
		return nil, ctx.Err()
	}
}

// find returns the camera that a Config asks for.
func find(sys system, id string) (device.Info, error) {
	list, err := sys.cameras()
	if err != nil {
		return device.Info{}, refusal("the cameras", err)
	}
	i := 0
	if id != "" {
		i = slices.IndexFunc(list, func(c device.Info) bool { return c.ID == id })
	}
	switch {
	case i < 0:
		return device.Info{}, fmt.Errorf("%w: %q", device.ErrNoCamera, id)
	case i >= len(list):
		return device.Info{}, device.ErrNoCamera
	}
	return list[i], nil
}

// Watch implements device.Driver.
func (d *Driver) Watch(changed func()) (stop func()) {
	k := new(byte)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.watchers[k] = changed
	if d.unwatch == nil {
		// Without one the cameras that are there still work.
		d.unwatch = d.sys.watch(d.changed)
	}
	return func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		delete(d.watchers, k)
		if len(d.watchers) == 0 && d.unwatch != nil {
			d.unwatch()
			d.unwatch = nil
		}
	}
}

func (d *Driver) changed() {
	d.mu.Lock()
	var all []func()
	for _, w := range d.watchers {
		all = append(all, w)
	}
	d.mu.Unlock()
	for _, w := range all {
		w()
	}
}
