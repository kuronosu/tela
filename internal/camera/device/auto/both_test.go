//go:build linux && !android

package auto

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/kuronosu/tela/internal/camera/device"
)

// fake is a driver with a list of cameras.
type fake struct {
	list []device.Info
	err  error // of none
	used *string
	name string
}

func (f *fake) Devices() ([]device.Info, error) {
	*f.used += f.name + " lists "
	if len(f.list) == 0 {
		return nil, f.err
	}
	return f.list, nil
}

func (f *fake) Watch(func()) func() {
	*f.used += f.name + " watches "
	return func() { *f.used += f.name + " stops " }
}

type opened struct {
	device.Stream
	of string
}

func (f *fake) Open(_ context.Context, cfg device.Config) (device.Stream, error) {
	*f.used += f.name + " opens "
	i, err := device.Find(f.list, &cfg)
	if err != nil {
		return nil, cmpErr(f.err, err)
	}
	return opened{of: f.list[i].ID}, nil
}

func cmpErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

func TestBoth(t *testing.T) {
	usb := device.Info{ID: "usb-1", Name: "USB"}
	front := device.Info{ID: "pipewire:front", Name: "Front", Side: device.Front}
	back := device.Info{ID: "pipewire:back", Name: "Back", Side: device.Back}
	raw := fmt.Errorf("%w: it needs libcamera", device.ErrNoCamera)
	locked := fmt.Errorf("%w: a group", device.ErrPermission)
	refused := fmt.Errorf("%w: the user", device.ErrPermission)
	for _, c := range []struct {
		name           string
		kernel, server []device.Info
		errs           [2]error
		sandbox        bool
		cfg            device.Config
		devices        string // the IDs, or the error
		open           string
		used           string // by Open
	}{
		{name: "a USB camera", kernel: []device.Info{usb}, devices: "usb-1", open: "usb-1", used: "kernel opens "},
		{name: "libcamera alone", server: []device.Info{front, back}, errs: [2]error{raw}, devices: "pipewire:front pipewire:back", open: "pipewire:front", used: "kernel opens server opens "},
		{name: "one of each", kernel: []device.Info{usb}, server: []device.Info{front}, devices: "usb-1 pipewire:front", open: "usb-1", used: "kernel opens "},
		{name: "a side that libcamera has", kernel: []device.Info{usb}, server: []device.Info{front, back}, cfg: device.Config{Side: device.Back}, devices: "usb-1 pipewire:front pipewire:back", open: "pipewire:back", used: "server lists server opens "},
		{name: "a side that nobody has", kernel: []device.Info{usb}, server: []device.Info{front}, cfg: device.Config{Side: device.Back}, devices: "usb-1 pipewire:front", open: "usb-1", used: "server lists kernel opens "},
		{name: "by the ID of the server", kernel: []device.Info{usb}, server: []device.Info{front}, cfg: device.Config{Device: "pipewire:front"}, devices: "usb-1 pipewire:front", open: "pipewire:front", used: "server opens "},
		{name: "by the ID of the kernel, which went", server: []device.Info{front}, cfg: device.Config{Device: "usb-1"}, devices: "pipewire:front", open: device.ErrNoCamera.Error() + `: "usb-1"`, used: "kernel opens "},
		{name: "none", open: device.ErrNoCamera.Error(), used: "kernel opens server opens "},
		{name: "a sensor without the plugin", errs: [2]error{raw}, devices: raw.Error(), open: raw.Error(), used: "kernel opens server opens "},
		{name: "a locked one, and libcamera's", server: []device.Info{front}, errs: [2]error{locked}, devices: "pipewire:front", open: "pipewire:front", used: "kernel opens server opens "},
		{name: "a locked one", errs: [2]error{locked}, devices: locked.Error(), open: locked.Error(), used: "kernel opens server opens "},
		{name: "one in use", server: []device.Info{front}, errs: [2]error{device.ErrInUse}, devices: "pipewire:front", open: device.ErrInUse.Error(), used: "kernel opens "},
		{name: "a Flatpak", server: []device.Info{front}, sandbox: true, devices: "pipewire:front", open: "pipewire:front", used: "kernel opens server opens "},
		{name: "a Flatpak whose user says no", errs: [2]error{nil, refused}, sandbox: true, devices: refused.Error(), open: refused.Error(), used: "kernel opens server opens "},
		{name: "a Flatpak with all devices", kernel: []device.Info{usb}, server: []device.Info{front}, sandbox: true, cfg: device.Config{Side: device.Front}, devices: "usb-1", open: "usb-1", used: "kernel opens "},
	} {
		used := ""
		b := &both{
			kernel:  &fake{list: c.kernel, err: c.errs[0], used: &used, name: "kernel"},
			server:  &fake{list: c.server, err: c.errs[1], used: &used, name: "server"},
			sandbox: c.sandbox,
		}
		list, err := b.Devices()
		got := ""
		for i, d := range list {
			if i > 0 {
				got += " "
			}
			got += d.ID
		}
		if err != nil {
			got = err.Error()
		}
		if got != c.devices {
			t.Errorf("%s: the cameras %q, want %q", c.name, got, c.devices)
		}
		used = ""
		s, err := b.Open(t.Context(), c.cfg)
		if got = ""; err != nil {
			got = err.Error()
		} else {
			got = s.(opened).of
		}
		if got != c.open || used != c.used {
			t.Errorf("%s: %q opened, by %q, want %q by %q", c.name, got, used, c.open, c.used)
		}
		if err != nil && s != nil {
			t.Errorf("%s: a stream and an error", c.name)
		}
	}

	used := ""
	b := &both{kernel: &fake{used: &used, name: "kernel"}, server: &fake{used: &used, name: "server"}}
	b.Watch(nil)()
	if used != "kernel watches server watches kernel stops server stops " {
		t.Errorf("Watch: %q", used)
	}
	if _, err := b.Open(t.Context(), device.Config{}); !errors.Is(err, device.ErrNoCamera) {
		t.Errorf("without cameras: %v", err)
	}
}
