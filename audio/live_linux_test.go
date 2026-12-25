//go:build !android

package audio

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
)

// On Linux the live test plays on a null sink of its own, which it loads and
// unloads with pactl, and records its monitor. It never plays on the machine's
// speakers, nor changes its default devices.

func openLive(t *testing.T) liveSound {
	sink := liveSink(t)
	return liveSound{
		device: sink, amp: 0.25, rate: 48000,
		listen: func(drv device.Driver, process func([]float32)) (device.Stream, error) {
			return drv.OpenInput(device.Config{Device: sink + ".monitor", Format: Format{Rate: 48000, Channels: 1}, Latency: 20 * time.Millisecond, Name: "monitor", Process: process})
		},
	}
}

func liveSink(t *testing.T) string {
	pactl := func(args ...string) string {
		out, err := exec.Command("pactl", args...).Output()
		if err != nil {
			t.Skipf("pactl %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	before := pactl("get-default-sink") + " " + pactl("get-default-source")
	name := fmt.Sprintf("tela_audio_test_%d", os.Getpid())
	// The lowest priority, so that no session manager ever prefers it.
	module := pactl("load-module", "module-null-sink", "sink_name="+name, "rate=48000", "channels=2",
		"sink_properties=device.description=Tela-test priority.session=1 priority.driver=1")
	t.Cleanup(func() {
		pactl("unload-module", module)
		if after := pactl("get-default-sink") + " " + pactl("get-default-source"); after != before {
			t.Errorf("the default devices were %q and are %q", before, after)
		}
	})
	if now := pactl("get-default-sink") + " " + pactl("get-default-source"); now != before {
		t.Fatalf("the null sink changed the default devices: %q, %q", before, now)
	}
	return name
}
