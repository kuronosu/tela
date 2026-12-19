package audio

import (
	"errors"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/device/auto"
	"github.com/kuronosu/tela/internal/audio/device/wasapi"
)

// On Windows the live test plays on the default device, at -60 dB, and captures
// what it plays. It needs a session with sound: over ssh there is none.

func openLive(t *testing.T) liveSound {
	drv, err := auto.Open("Tela tests", "dev.telaui.tests")
	if err != nil {
		t.Skip(err)
	}
	list, err := drv.Devices()
	drv.Close()
	if err != nil && !errors.Is(err, device.ErrNoDevice) {
		t.Fatal(err)
	}
	if len(list) == 0 || list[0].Input {
		t.Skip("there is no device to play on")
	}
	t.Logf("on %q, %v", list[0].Name, list[0].Format)
	return liveSound{
		amp: 0.001, rate: list[0].Format.Rate,
		listen: func(drv device.Driver, process func([]float32)) (device.Stream, error) {
			return drv.(*wasapi.Driver).OpenLoopback(device.Config{Latency: 20 * time.Millisecond, Process: process})
		},
	}
}
