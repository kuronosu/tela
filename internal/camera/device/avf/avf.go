// Package avf is the cameras of macOS (ADR-413), through AVFoundation: that of the
// Mac, those of USB, an iPhone that works as one, and the virtual ones that programs
// make.
//
// AVFoundation raises an exception, which ends the app, for a value that it does not
// take, so everything is asked for before it is set.
//
// References: the headers of the SDKs of macOS 13.3 to 26.5 (AVCaptureDevice.h,
// AVCaptureSession.h, AVCaptureVideoDataOutput.h, AVError.h), FFmpeg's
// libavdevice/avfoundation.m and Chromium's media/capture/video/apple.
package avf

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/darwin/privacy"
)

// Driver is the device.Driver.
type Driver struct {
	sys  system
	busy sync.Map // of chan struct{}, by the ID of a camera: it starts or stops once at a time

	mu       sync.Mutex
	watchers map[*byte]func()
	follows  bool
}

func newDriver(sys system) *Driver { return &Driver{sys: sys, watchers: map[*byte]func(){}} }

// Devices implements device.Driver. macOS tells the names without the permission.
func (d *Driver) Devices() ([]device.Info, error) {
	list, err := d.sys.cameras()
	if err != nil {
		return nil, err
	}
	// The first one is what an app gets that asks for none: not the iPhone of the user,
	// which is in a pocket, nor the camera of a laptop that is closed.
	last := func(c camera) int {
		if c.phone || c.closed {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(list, func(a, b camera) int { return cmp.Compare(last(a), last(b)) })
	var out []device.Info
	for _, c := range list {
		if c.Side == device.AnySide && c.builtIn && !c.phone {
			c.Side = device.Front // that of a Mac is over its screen, also if it does not say it
		}
		c.Name = cmp.Or(c.Name, "Camera")
		out = append(out, c.Info)
	}
	return out, nil
}

// find returns the camera that a Config asks for.
func (d *Driver) find(cfg *device.Config) (device.Info, error) {
	list, err := d.Devices()
	if err != nil {
		return device.Info{}, err
	}
	if cfg.Device != "" {
		if i := slices.IndexFunc(list, func(c device.Info) bool { return c.ID == cfg.Device }); i >= 0 {
			return list[i], nil
		}
		return device.Info{}, fmt.Errorf("%w: %q", device.ErrNoCamera, cfg.Device)
	}
	if len(list) == 0 {
		return device.Info{}, device.ErrNoCamera
	}
	if cfg.Side == device.AnySide {
		return list[0], nil
	}
	return list[max(0, slices.IndexFunc(list, func(c device.Info) bool { return c.Side == cfg.Side }))], nil
}

// Open implements device.Driver.
func (d *Driver) Open(ctx context.Context, cfg device.Config) (device.Stream, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s := &stream{cfg: cfg, early: make(chan error, 1), off: make(chan struct{})}
	opened := make(chan error)
	go func() {
		err := s.start(ctx, d)
		select {
		case opened <- err:
		case <-ctx.Done():
			if err == nil {
				s.Close()
			}
		}
	}()
	select {
	case err := <-opened:
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			s.Close()
			return nil, err
		}
		return s, nil
	case <-ctx.Done():
		// The user may still be reading the question.
		s.quiet()
		return nil, ctx.Err()
	}
}

// Watch implements device.Driver.
func (d *Driver) Watch(changed func()) (stop func()) {
	k := new(byte)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.watchers[k] = changed
	if !d.follows {
		d.follows = true
		go d.sys.follow(d.changed) // it loads the frameworks, and this is the window's thread
	}
	return func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		delete(d.watchers, k)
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

// failure is an NSError.
type failure struct {
	domain string
	code   int
	what   string
}

func (e *failure) Error() string { return fmt.Sprintf("%s (%s %d)", e.what, e.domain, e.code) }

// The codes of AVFoundationErrorDomain (AVError.h) about a camera.
const (
	usedByAnotherSession   = -11804
	wasDisconnected        = -11808
	notConnected           = -11814
	inUseByAnotherApp      = -11815
	lockedByAnotherProcess = -11817
	appMayNotUseDevice     = -11852
)

// allowIt is what to do in the settings that an error names.
const allowIt = "allow it there to the app, or to the terminal that started it, and open it again"

// refusal says what an error about a camera means.
func refusal(name string, err error) error {
	if r, ok := errors.AsType[*privacy.Refusal](err); ok {
		return device.Advice{Err: fmt.Errorf("%w: %s", device.ErrPermission, r.Why), Do: cmp.Or(r.Do, allowIt)}
	}
	f, ok := errors.AsType[*failure](err)
	if !ok {
		return err
	}
	if f.domain == "AVFoundationErrorDomain" {
		switch f.code {
		case appMayNotUseDevice:
			return device.Advice{Err: fmt.Errorf("%w: %s: %w (System Settings, Privacy & Security, Camera)", device.ErrPermission, name, err), Do: allowIt}
		case usedByAnotherSession, inUseByAnotherApp, lockedByAnotherProcess:
			return fmt.Errorf("%w: %s: %w", device.ErrInUse, name, err)
		case wasDisconnected, notConnected:
			return fmt.Errorf("%w: %s was unplugged: %w", device.ErrNoCamera, name, err)
		}
	}
	return device.Advice{Err: fmt.Errorf("camera: %s: %w", name, err), Do: "open it again"}
}
