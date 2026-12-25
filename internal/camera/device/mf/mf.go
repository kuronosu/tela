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

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/mfapi"
)

// Driver is the device.Driver.
type Driver struct {
	sys      system
	turns    device.Turns
	watchers device.Watchers
}

func newDriver(sys system) *Driver { return &Driver{sys: sys} }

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
			Do:  "install the Media Feature Pack, in the optional features of Windows' Settings, or on Windows Server the feature Server-Media-Foundation, and restart",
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

// Watch implements device.Driver. Without a watch of Windows' the cameras that are there
// still work.
func (d *Driver) Watch(changed func()) (stop func()) {
	return d.watchers.Watch(changed, func() func() { return d.sys.watch(d.watchers.Changed) })
}
