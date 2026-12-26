//go:build linux

// Package pipewire is the cameras that a Linux computer has in PipeWire (ADR-428):
// those of libcamera, which Video4Linux gives only raw or not at all, and in a sandbox
// all of them, through the portal. It speaks the protocol of PipeWire's socket itself:
// it loads no library.
//
// An app that opens a camera is one more node in the graph of the server's, which its
// session manager, WirePlumber, connects to the node of the camera. The pictures are in
// memory that both share, and each node wakes the next one without the server. Several
// apps may have the same camera, in the format that the first one got.
//
// References: PipeWire's sources and documentation (docs.pipewire.org: native protocol,
// SPA POD, driver architecture), and the camera portal's (flatpak.github.io/
// xdg-desktop-portal).
package pipewire

import (
	"context"
	"errors"
	"fmt"
	"time"

	"golang.org/x/sys/unix"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/convert"
)

// Prefix is how the IDs of its cameras begin.
const Prefix = "pipewire:"

// Driver is the device.Driver.
type Driver struct {
	watchers device.Watchers
	// theirs returns which nodes of Video4Linux (video0) are cameras that another
	// driver gives. If it is nil there is no other driver.
	theirs func() (has func(node string) bool)
	// redial is how long after the connection was lost a watch connects again. Each
	// time that it cannot, it waits twice as much.
	redial time.Duration
	silent time.Duration
}

// New returns the driver of the server of the user, for the cameras that no node of
// theirs is. It connects when it is used.
func New(theirs func() (has func(node string) bool)) *Driver {
	return &Driver{theirs: theirs, redial: time.Second / 2, silent: silent}
}

// redials is how many times a watch connects again before it gives up, in a minute.
const redials = 7

// Devices implements device.Driver. Without a server there are none, and that is no
// error.
func (d *Driver) Devices() ([]device.Info, error) {
	ctx := context.Background()
	c, err := dial(ctx)
	if err != nil {
		if errors.Is(err, errNone) {
			err = nil
		}
		return nil, err
	}
	defer c.close()
	list, err := d.cameras(ctx, newRegistry(c, nil))
	if err != nil {
		return nil, err
	}
	return infos(list), nil
}

func infos(list []camera) []device.Info {
	all := make([]device.Info, len(list))
	for i, c := range list {
		all[i] = c.Info
	}
	return all
}

// Watch implements device.Driver.
func (d *Driver) Watch(changed func()) (stop func()) {
	return d.watchers.Watch(changed, func() func() {
		ctx, stop := context.WithCancel(context.Background())
		go d.follow(ctx)
		return stop
	})
}

// follow tells when the cameras change, until ctx is done or there is no server.
func (d *Driver) follow(ctx context.Context) {
	wait, left := d.redial, 0
	for {
		c, err := dial(ctx)
		if err == nil {
			if left > 0 { // it is another server
				d.watchers.Changed()
			}
			wait, left = d.redial, redials
			r := newRegistry(c, d.watchers.Changed)
			if r.settle(ctx) == nil {
				r.tell()
				select {
				case <-ctx.Done():
				case <-c.done:
				}
			}
			c.close()
			if ctx.Err() != nil {
				return
			}
			d.watchers.Changed() // they went with it
		}
		if left--; left < 0 {
			return
		}
		select {
		case <-time.After(wait):
			wait *= 2
		case <-ctx.Done():
			return
		}
	}
}

// Open implements device.Driver. It returns with the first picture.
func (d *Driver) Open(ctx context.Context, cfg device.Config) (device.Stream, error) {
	c, err := dial(ctx)
	if errors.Is(err, errNone) {
		return nil, fmt.Errorf("%w: %w", device.ErrNoCamera, err)
	}
	if err != nil {
		return nil, fmt.Errorf("camera: %w", err)
	}
	s, err := d.open(ctx, c, cfg)
	if err != nil {
		c.close()
		return nil, err
	}
	return s, nil
}

func (d *Driver) open(ctx context.Context, c *conn, cfg device.Config) (*stream, error) {
	list, err := d.cameras(ctx, newRegistry(c, nil))
	if err != nil {
		return nil, err
	}
	i, err := device.Find(infos(list), &cfg)
	if err != nil {
		return nil, err
	}
	to := list[i]
	s := newStream(c, cfg, to.Info, d.silent)
	modes, known, err := to.modes(ctx, s.wish)
	if err != nil {
		return nil, err
	}
	if s.chosen, s.chose = best(modes, s.wish); known && !s.chose {
		return nil, fmt.Errorf("%w: %s has no format that Tela reads", device.ErrUnsupported, to.Name)
	}
	to.follow(s.lost)
	s.start(to.node)
	select {
	case <-s.first:
	case <-s.done:
	case <-ctx.Done():
	}
	if err := ctx.Err(); err != nil {
		s.Close()
		return nil, err
	}
	select {
	case <-s.first: // if it ended since then, Failed knows
		return s, nil
	default:
		return nil, s.ended
	}
}

// cameras lists the cameras of a server that no other driver gives.
func (d *Driver) cameras(ctx context.Context, r *registry) ([]camera, error) {
	if err := r.settle(ctx); err != nil {
		return nil, err
	}
	list := r.list()
	if d.theirs == nil {
		return list, nil
	}
	var has func(string) bool
	mine := list[:0]
	for _, c := range list {
		if c.api == "v4l2" {
			continue // the same that the other driver has, or cannot read
		}
		if has == nil && len(c.nodes) > 0 {
			has = d.theirs()
		}
		if !anyOf(c.nodes, has) {
			mine = append(mine, c)
		}
	}
	return mine, nil
}

func anyOf(nodes []string, has func(string) bool) bool {
	for _, n := range nodes {
		if has(n) {
			return true
		}
	}
	return false
}

// refusal is the error of the server's about a camera.
func refusal(name string, err error) error {
	for _, r := range []struct {
		err    error
		errnos []unix.Errno
	}{
		{device.ErrPermission, []unix.Errno{unix.EACCES, unix.EPERM}},
		{device.ErrInUse, []unix.Errno{unix.EBUSY}},
		{device.ErrNoCamera, []unix.Errno{unix.ENODEV, unix.ENOENT, unix.ENXIO}},
	} {
		for _, e := range r.errnos {
			if errors.Is(err, e) {
				return fmt.Errorf("%w: %s: %w", r.err, name, err)
			}
		}
	}
	return fmt.Errorf("camera: %s: %w", name, err)
}

// newStream returns a stream that is not on yet.
func newStream(c *conn, cfg device.Config, info device.Info, silent time.Duration) *stream {
	return &stream{
		cfg: cfg, info: info, c: c,
		wish:    convert.Wish(cfg.Width, cfg.Height, cfg.Rate),
		silent:  silent,
		first:   make(chan struct{}),
		fresh:   make(chan struct{}, 1),
		broken:  make(chan struct{}),
		closing: make(chan struct{}),
		done:    make(chan struct{}),
		links:   map[uint32]*link{},
	}
}
