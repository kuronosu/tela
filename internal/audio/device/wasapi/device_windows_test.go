//go:build windows

package wasapi

import (
	"errors"
	"testing"
	"time"
	"unsafe"

	"github.com/kuronosu/tela/internal/audio/device"
)

// openTest opens the driver, which a Windows without its audio engine does
// not have.
func openTest(t testing.TB) *Driver {
	t.Helper()
	d, err := Open("Tela tests")
	if errors.Is(err, device.ErrNoDevice) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		d.Close()
		select {
		case <-d.released:
		case <-time.After(5 * time.Second):
			t.Error("the driver does not let go")
		}
	})
	return d
}

// TestWindows opens what there is without running it: nothing sounds and
// nothing is captured.
func TestWindows(t *testing.T) {
	d := openTest(t)
	list, err := d.Devices()
	if errors.Is(err, device.ErrNoDevice) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range list {
		t.Logf("%+v", i)
		if i.ID == "" || i.Name == "" || i.Format.Check() != nil {
			t.Errorf("an incomplete device: %+v", i)
		}
	}
	stop, err := d.Watch(func() {})
	if err != nil {
		t.Fatal(err)
	}
	stop()
	process := func([]float32) {}
	if _, err := d.OpenOutput(device.Config{Device: "not an ID", Process: process}); !errors.Is(err, device.ErrNoDevice) {
		t.Errorf("opening a device that is not there: %v", err)
	}
	for i := range 4 {
		open, input, ask := d.OpenOutput, i%2 == 1, time.Duration(i/2)*time.Minute
		if input {
			open = d.OpenInput
		}
		s, err := open(device.Config{Latency: ask, Process: process})
		switch {
		case err == nil:
			t.Logf("input %v, asked for %v: %v, latency %v, %+v", input, ask, s.Format(), s.Latency(), s.(*stream).on)
			if ask > 0 && s.Latency() < maxLatency {
				t.Error("it has no room for the longest latency")
			}
			s.Close()
		case errors.Is(err, device.ErrNoDevice) || input && errors.Is(err, device.ErrPermission):
			t.Logf("input %v: %v", input, err)
		default:
			t.Errorf("input %v: %v", input, err)
		}
	}
}

// TestNotifier calls the object that Windows calls, through its vtable.
func TestNotifier(t *testing.T) {
	d := openTest(t)
	got := make(chan change, 10)
	stop, err := d.sys.listen(func(c change) { got <- c })
	if err != nil {
		t.Fatal(err)
	}
	o := object(uintptr(unsafe.Pointer(&notifier)))
	p, hr := o.query(&iidMMNotificationClient)
	if p != o || hr != 0 {
		t.Errorf("QueryInterface gave %x, %v", p, hr)
	}
	if p, hr := o.query(&iidAudioClient); p != 0 || hr != eNoInterface {
		t.Errorf("QueryInterface of another gave %x, %v", p, hr)
	}
	o.release()
	o.call(6, dataFlowRender, 1, 0) // not the console's
	o.call(6, dataFlowRender, roleConsole, 0)
	o.call(6, dataFlowCapture, roleConsole, 0)
	if a, b := <-got, <-got; a != (change{output: true}) || b != (change{input: true}) {
		t.Errorf("the changes are %+v and %+v", a, b)
	}
	stop()
	o.call(5, 0)
	if len(got) != 0 {
		t.Error("an event after stop")
	}
}
