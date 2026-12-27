package avcapture

import (
	"errors"
	"testing"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/phone"
)

func TestDuration(t *testing.T) {
	ranges := []phone.Rate{{Low: 1, High: 30}, {Low: 47.95, High: 59.94}}
	for _, c := range []struct {
		rate   float64
		value  int64
		scale  int32
		inside bool
	}{
		{30, 1, 30, true},
		{1, 1, 1, true},
		{24, 1, 24, true},
		{59.94, 10011, 600000, true}, // 59.934, and not 59.94003
		{47.95, 12513, 600000, true}, // 47.95013
		{29.97, 20021, 600000, true},
		{40, 0, 0, false},
		{60, 0, 0, false},
		{0, 0, 0, false},
	} {
		got, ok := duration(c.rate, ranges)
		if ok != c.inside || got.value != c.value || got.scale != c.scale || ok && got.flags != 1 {
			t.Errorf("%v: %+v, %t; want %d/%d, %t", c.rate, got, ok, c.value, c.scale, c.inside)
		}
	}
}

func TestAllowed(t *testing.T) {
	for _, c := range []struct {
		status  int
		usage   string
		ask, ok bool
	}{
		{notDetermined, "", false, false}, {authorized, "", false, false}, // it would be the end of the app
		{notDetermined, "To see.", true, true}, {authorized, "To see.", false, true},
		{restricted, "To see.", false, false}, {2, "To see.", false, false},
	} {
		if ask, err := allowed(c.status, c.usage); ask != c.ask || (err == nil) != c.ok || err != nil && !errors.Is(err, device.ErrPermission) {
			t.Errorf("status %d, usage %q: ask %t, %v", c.status, c.usage, ask, err)
		}
	}
}

func TestInterruption(t *testing.T) {
	for reason, want := range map[uint64]error{1: nil, 2: nil, 3: device.ErrInUse, 4: device.ErrInUse} {
		if err := interruption(reason); !errors.Is(err, want) {
			t.Errorf("reason %d: %v, want %v", reason, err, want)
		}
	}
	for _, reason := range []uint64{5, 6, 99} {
		if err := interruption(reason); err == nil || errors.Is(err, device.ErrInUse) {
			t.Errorf("reason %d: %v", reason, err)
		}
	}
}
