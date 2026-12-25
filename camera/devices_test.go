package camera

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/platform/headless"
)

// driverOf is a driver that a test makes of functions.
type driverOf struct {
	devices func() ([]Device, error)
	open    func(context.Context, device.Config) (device.Stream, error)
	changed func()
}

func (d *driverOf) Devices() ([]Device, error) { return d.devices() }

func (d *driverOf) Watch(changed func()) func() {
	d.changed = changed
	return func() {}
}

func (d *driverOf) Open(ctx context.Context, cfg device.Config) (device.Stream, error) {
	return d.open(ctx, cfg)
}

// mountWith mounts a component in an app with the cameras of d. until waits for what
// its goroutines do.
func mountWith(t *testing.T, d device.Driver, component func() tela.Node) (until func(what string, ok func() bool)) {
	t.Helper()
	b := headless.New(headless.Options{})
	host, err := core.NewHost(b, core.Options{Services: map[any]any{device.Key: d}, Root: tela.C(component)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Tree().ReceivePosts())
	t.Cleanup(host.Tree().Unmount)
	return func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("it waits for %s", what)
			}
			b.Advance(b.FrameInterval())
			b.Wake()
			b.Drain(host)
		}
	}
}

// The last camera that Tela reads is unplugged, and the driver has an error to say of
// one that it does not read: the list is empty.
func TestUseDevicesError(t *testing.T) {
	list, err := []Device{{ID: "usb"}}, error(nil)
	d := &driverOf{devices: func() ([]Device, error) { return list, err }}
	var got []Device
	until := mountWith(t, d, func() tela.Node { got = UseDevices(); return nil })
	until("the camera", func() bool { return len(got) == 1 })
	list, err = nil, fmt.Errorf("%w: it needs libcamera", device.ErrNoCamera)
	d.changed()
	until("no camera", func() bool { return len(got) == 0 })
}
