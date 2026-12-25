//go:build linux

// Package v4l2 is the cameras of Linux (ADR-409): Video4Linux, which the kernel
// has for every USB camera, as /dev/video*. It asks the user for nothing: whoever
// is at the computer may open them, by the uaccess rule of udev.
//
// What has no such node, or one that gives only the raw picture of a sensor, as in
// some laptops, needs libcamera, and what is in a sandbox the camera portal: both
// are reached through PipeWire, which is not here.
//
// References: the kernel's Documentation/userspace-api/media/v4l and
// drivers/media/usb/uvc, and Chromium's media/capture/video/linux.
package v4l2

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/kuronosu/tela/internal/camera/device"
)

// Driver is the device.Driver.
type Driver struct {
	sys   system
	turns device.Turns

	finding sync.Mutex
	ids     map[string]string // the ID of each camera that is plugged in

	mu       sync.Mutex
	watchers map[*byte]func()
	unwatch  func()
}

// Get returns the driver of the computer. It opens nothing.
var Get = sync.OnceValue(func() *Driver { return newDriver(computer) })

func newDriver(sys system) *Driver { return &Driver{sys: sys, watchers: map[*byte]func(){}} }

// camera is one that can be opened.
type camera struct {
	device.Info
	node string
	bus  string // where it is plugged in
	base string // what its ID is made of
}

// Devices implements device.Driver.
func (d *Driver) Devices() ([]device.Info, error) {
	found, why := d.find()
	if len(found) == 0 {
		return nil, why
	}
	list := make([]device.Info, len(found))
	for i, c := range found {
		list[i] = c.Info
	}
	return list, nil
}

// find returns the cameras, and why others are not among them, if it knows.
func (d *Driver) find() (list []camera, why error) {
	d.finding.Lock()
	defer d.finding.Unlock()
	var raw, denied error
	nodes := d.sys.nodes()
	for _, name := range nodes {
		f, err := d.sys.open(name)
		if err != nil {
			if err = d.refusal("/dev/"+name, err); errors.Is(err, device.ErrPermission) || errors.Is(err, device.ErrInUse) {
				denied = cmp.Or(denied, err)
			}
			continue
		}
		c := camera{node: name}
		captures, reads := c.query(f)
		f.close()
		switch {
		case reads:
			id, index := d.sys.identity(name)
			c.base = cmp.Or(id, c.bus) + "-" + cmp.Or(index, "0")
			list = append(list, c)
		case captures:
			raw = cmp.Or(raw, error(device.Advice{
				Err: fmt.Errorf("%w: %s (/dev/%s) gives no picture that Tela reads", device.ErrNoCamera, c.Name, name),
				Do:  "it may need libcamera, which Tela does not use: connect a USB camera, or make a V4L2 one of it with v4l2-relayd",
			}))
		}
	}
	d.name(list)
	switch {
	case denied != nil:
		return list, denied
	case raw != nil:
		return list, raw
	case len(nodes) == 0 && d.sys.sandbox() == "Flatpak":
		return list, device.Advice{Err: fmt.Errorf("%w: Flatpak hides them", device.ErrNoCamera), Do: allow("Flatpak")}
	}
	return list, nil
}

// name gives the cameras their IDs. Of several that are equal, and have no serial
// number or the same one, the others have the port that they are in too; none
// changes its ID while it is plugged in, whichever comes or goes.
func (d *Driver) name(list []camera) {
	key := func(c *camera) string { return c.node + " " + c.bus + " " + c.base }
	ids := map[string]string{}
	used := map[string]bool{}
	var fresh []*camera
	for i := range list {
		c := &list[i]
		if c.ID = d.ids[key(c)]; c.ID == "" {
			fresh = append(fresh, c)
			continue
		}
		ids[key(c)], used[c.ID] = c.ID, true
	}
	slices.SortStableFunc(fresh, func(a, b *camera) int { return strings.Compare(a.bus, b.bus) })
	for _, c := range fresh {
		for _, id := range []string{c.base, c.base + "@" + c.bus, c.base + "@" + c.bus + "@" + c.node} {
			if c.ID = id; !used[id] {
				break
			}
		}
		ids[key(c)], used[c.ID] = c.ID, true
	}
	d.ids = ids
}

// query asks a node what it is: whether it captures pictures, which the one of a
// USB camera's metadata does not, and in a format that Tela reads.
func (c *camera) query(f file) (captures, reads bool) {
	var q capability
	if f.ioctl(vidiocQueryCap, unsafe.Pointer(&q)) != nil {
		return false, false
	}
	caps := q.Capabilities
	if caps&capDeviceCaps != 0 {
		caps = q.DeviceCaps
	}
	c.bus = text(q.BusInfo[:])
	c.Name = cmp.Or(text(q.Card[:]), "Camera")
	if caps&(capCapture|capCaptureMplane) == 0 {
		return false, false
	}
	return true, caps&capCapture != 0 && caps&capStreaming != 0 && len(readable(f)) > 0
}

func text(b []byte) string {
	return strings.TrimSpace(strings.ToValidUTF8(unix.ByteSliceToString(b), ""))
}

// refusal is the error of the kernel's about a camera.
func (d *Driver) refusal(what string, err error) error {
	is := func(errnos ...unix.Errno) bool {
		return slices.ContainsFunc(errnos, func(e unix.Errno) bool { return errors.Is(err, e) })
	}
	switch {
	case is(unix.EACCES, unix.EPERM):
		return device.Advice{Err: fmt.Errorf("%w: %s: %w", device.ErrPermission, what, err), Do: allow(d.sys.sandbox())}
	case is(unix.EBUSY):
		return fmt.Errorf("%w: %s: %w", device.ErrInUse, what, err)
	case is(unix.ENOSPC): // of a USB bus, for the pictures of a second
		return device.Advice{
			Err: fmt.Errorf("%w: %s: other cameras leave its USB bus no room: %w", device.ErrInUse, what, err),
			Do:  "connect it to another port, or ask for a smaller Size",
		}
	case is(unix.ENODEV, unix.ENXIO, unix.ENOENT):
		return fmt.Errorf("%w: %s: %w", device.ErrNoCamera, what, err)
	}
	return fmt.Errorf("camera: %s: %w", what, err)
}

// allow is how the user lets the app use the cameras.
func allow(sandbox string) string {
	switch sandbox {
	case "Flatpak":
		return "Tela does not use the camera portal: give the app all devices with flatpak override --user --device=all and its ID"
	case "Snap":
		return "connect the camera interface of the snap: sudo snap connect <snap>:camera"
	}
	return "log in at the computer itself, or add the user to the group of /dev/video* (sudo usermod -aG video $USER) and log in again"
}

// Open implements device.Driver.
func (d *Driver) Open(ctx context.Context, cfg device.Config) (device.Stream, error) {
	list, why := d.find()
	i := 0
	if cfg.Device != "" {
		i = slices.IndexFunc(list, func(c camera) bool { return c.ID == cfg.Device })
	}
	if i < 0 || i >= len(list) {
		switch {
		case why != nil:
			return nil, why
		case cfg.Device != "":
			return nil, fmt.Errorf("%w: %q", device.ErrNoCamera, cfg.Device)
		}
		return nil, device.ErrNoCamera
	}
	c := list[i]
	// One whose context ended has the camera until its start returns, and the kernel
	// gives it to no other file meanwhile.
	turn := d.turns.Of(c.ID)
	if err := turn.Take(ctx); err != nil {
		return nil, err
	}
	defer turn.Give()
	what := c.Name + " (/dev/" + c.node + ")"
	f, err := d.sys.open(c.node)
	if err != nil {
		return nil, d.refusal(what, err)
	}
	s := &stream{cfg: cfg, info: c.Info, file: f, done: make(chan struct{})}
	if err := s.start(); err != nil {
		s.release()
		if errors.Is(err, device.ErrUnsupported) {
			return nil, fmt.Errorf("%w: %s", err, what)
		}
		return nil, d.refusal(what, err)
	}
	if err := ctx.Err(); err != nil {
		s.release()
		return nil, err
	}
	go s.run()
	return s, nil
}

// Watch implements device.Driver.
func (d *Driver) Watch(changed func()) (stop func()) {
	k := new(byte)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.watchers[k] = changed
	if d.unwatch == nil {
		// Without one, as when the user has no inotify instances left, the cameras
		// that are there still work.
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
