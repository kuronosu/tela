package camera

import (
	"context"
	"fmt"
	"runtime/debug"
	"slices"
	"strings"
	"sync"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/auto"
	"github.com/kuronosu/tela/internal/core"
)

// Device is a camera: the ID is what [DeviceID] takes, to keep in the settings;
// Name is for people, and Side where it looks. The ID is the same after a restart, and
// on Linux on another port too, unless two equal cameras without a serial number are
// connected. A browser, or a Flatpak, says neither the ID nor the name before the user
// gave the permission once, and it is one entry with empty fields that tells that there is a
// camera.
type Device = device.Info

// Side is where a camera looks.
type Side = device.Side

// The sides of a [Device], and what [Facing] takes.
const (
	// AnySide is a camera whose side is not known, as none is on Windows, nor on Linux
	// but for those of libcamera.
	AnySide = device.AnySide
	// Front looks at the user.
	Front = device.Front
	// Back looks away from them.
	Back = device.Back
)

// Devices returns the cameras there are now. It asks the user for nothing. It may
// wait for the system for a moment: in a component, use [UseDevices].
func Devices() ([]Device, error) {
	var drv device.Driver
	var err error
	if o, ok := core.RunningOwner(); ok {
		drv, err = driver(o)
	} else {
		drv, err = process()
	}
	var list []Device
	if err == nil {
		list, err = drv.Devices()
	}
	if err != nil {
		return nil, refine(err)
	}
	return list, nil
}

// UseDevices returns the cameras, and builds the component again when one is
// plugged in or out, or when their names are known because the user gave the
// permission. It is empty in the first build, before the system answers, and
// where there is no camera to use ([Devices] says why).
func UseDevices() []Device {
	list, setList := tela.UseState[[]Device](nil)
	owner := core.CurrentOwner()
	tela.UseMount(func() func() {
		drv, err := driver(owner)
		if err != nil {
			return nil
		}
		var mu sync.Mutex
		var last []Device
		asked, ended := 0, false
		ask := func() {
			mu.Lock()
			defer mu.Unlock()
			if ended {
				return
			}
			asked++
			n := asked
			owner.Go("listing the cameras", func(context.Context) {
				l, _ := drv.Devices() // with an error there is none
				mu.Lock()
				defer mu.Unlock()
				if n == asked && !ended && !slices.Equal(l, last) {
					last = l
					setList.Set(l)
				}
			})
		}
		stop := drv.Watch(ask)
		ask()
		return func() {
			stop()
			mu.Lock()
			ended = true
			mu.Unlock()
		}
	})
	return list
}

// driver returns the cameras of an app: the fake ones of a test, or the
// machine's.
func driver(o core.Owner) (device.Driver, error) {
	if d, ok := o.Service(device.Key).(device.Driver); ok {
		return d, nil
	}
	if !o.Windowed() {
		return nil, fmt.Errorf("%w: a tree that is only drawn has no camera", device.ErrUnsupported)
	}
	return process()
}

// process returns the cameras of the machine, which no test turns on.
func process() (device.Driver, error) {
	if testBinary() {
		return nil, fmt.Errorf("%w: a test does not use the machine's; mount the app with telatest, whose App.Camera has fake ones", device.ErrNoCamera)
	}
	return auto.Driver()
}

// testBinary tells a binary of go test. It does not look at os.Args too, as package
// audio does: tela build -web takes a package that imports os for one that opens
// files.
func testBinary() bool {
	bi, ok := debug.ReadBuildInfo()
	return ok && strings.HasSuffix(bi.Path, ".test")
}
