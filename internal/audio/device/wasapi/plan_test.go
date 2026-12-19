package wasapi

import (
	"errors"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

func TestPeriods(t *testing.T) {
	for _, c := range []struct {
		ask, least, want int64
		ok               bool
	}{
		{144, 128, 128, true}, // 3 ms
		{480, 128, 240, true}, // 10 ms
		{500, 128, 240, true},
		{960, 128, 480, false}, // the usual one does
		{9600, 128, 480, false},
		{480, 480, 480, false}, // the device has no other
		{480, 0, 0, false},
	} {
		if p, ok := lowPeriod(c.ask, 480, 16, c.least, 480); p != c.want || ok != c.ok {
			t.Errorf("lowPeriod(%d, least %d) = %d, %v", c.ask, c.least, p, ok)
		}
	}
	if n := fill(144, 480, 4000); n != 960 {
		t.Errorf("two periods are %d frames", n)
	}
	if n := fill(9600, 480, 4000); n != 4000 {
		t.Errorf("more than the buffer: %d", n)
	}
	for _, c := range []struct {
		input    bool
		ask, nap time.Duration
	}{{false, 20 * ms, 0}, {false, 50 * ms, 0}, {false, 100 * ms, 40 * ms}, {true, 20 * ms, 0}, {true, 100 * ms, 90 * ms}} {
		if n := nap(stereo, c.input, stereo.Frames(c.ask), 480); n != c.nap {
			t.Errorf("nap(%v, input %v) = %v", c.ask, c.input, n)
		}
	}
}

func TestFormats(t *testing.T) {
	for n := 1; n <= pcm.MaxChannels; n++ {
		f := pcm.Format{Rate: 44100, Channels: n}
		w := floatFormat(f, speakers[n])
		m, err := parseFormat(w[:])
		if err != nil || m.Format != f || !m.float || m.mask != speakers[n] {
			t.Errorf("%d channels came back as %+v, %v", n, m, err)
		}
		if mask, ok := m.native(f); !ok || mask != speakers[n] {
			t.Errorf("%d channels are not the device's own", n)
		}
		if _, ok := m.native(pcm.Format{Rate: 48000, Channels: n}); ok {
			t.Error("another rate is the device's own")
		}
	}
	side := mixFormat{pcm.Format{Rate: 48000, Channels: 6}, surroundSide, true}
	if mask, ok := side.native(side.Format); mask != surroundSide || !ok {
		t.Errorf("5.1 with side speakers: %#x, %v", mask, ok)
	}
	// 16-bit stereo without the extension, as old drivers give it.
	m, err := parseFormat([]byte{1, 0, 2, 0, 0x80, 0xBB, 0, 0, 0, 0xEE, 2, 0, 4, 0, 16, 0})
	if err != nil || m.Format != stereo || m.float || m.mask != speakers[2] {
		t.Errorf("%+v, %v", m, err)
	}
	if _, err := parseFormat(make([]byte, 10)); err == nil {
		t.Error("ten bytes are a format")
	}
}

func TestErrors(t *testing.T) {
	if err := hresult(1).check("a success"); err != nil {
		t.Error(err)
	}
	for _, c := range []struct {
		h     hresult
		input bool
		is    error
	}{{eNotFound, false, device.ErrNoDevice}, {errServiceNotRunning, true, device.ErrNoDevice}, {eAccessDenied, true, device.ErrPermission}} {
		if err := explain(c.h.check("a call"), c.input); !errors.Is(err, c.is) || !errors.Is(err, c.h) {
			t.Errorf("%v is not %v", err, c.is)
		}
	}
	if err := explain(eAccessDenied.check("a call"), false); errors.Is(err, device.ErrPermission) {
		t.Errorf("an output has no %v", err)
	}
}

// TestTimeline runs the counter against a time.Now that steps by 15.6 ms,
// and drifts.
func TestTimeline(t *testing.T) {
	const tick = 15625 * time.Microsecond
	start := time.Unix(1000, 0)
	for _, drift := range []float64{0, 100e-6, -100e-6} {
		var l timeline
		last := start
		for real := time.Duration(0); real < time.Minute; real += 700 * time.Microsecond {
			now := start.Add(real / tick * tick)
			ticks := 5_000_000_000 + int64(float64(real/100)*(1+drift))
			l.sync(ticks, now)
			at := l.time(ticks)
			if at.Before(now) || at.After(now.Add(maxTick)) {
				t.Fatalf("after %v it is %v ahead", real, at.Sub(now))
			}
			if d := at.Sub(last); real > time.Second && (d < 300*time.Microsecond || d > 1100*time.Microsecond) {
				t.Fatalf("after %v it went on by %v", real, d)
			}
			last = at
		}
	}
}
