//go:build linux

package audio

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/device/auto"
	"github.com/kuronosu/tela/internal/audio/system"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/platform/headless"
)

// The live test (TELA_LIVE=1) plays on a null sink of its own, which it loads
// and unloads with pactl, and records its monitor. It never plays on the
// machine's speakers, nor changes its default devices.

func liveSink(t *testing.T) string {
	if os.Getenv("TELA_LIVE") == "" {
		t.Skip("a live test: set TELA_LIVE=1 on a machine with PipeWire or PulseAudio")
	}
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

func TestLivePlayer(t *testing.T) {
	sink := liveSink(t)
	sys := system.New(auto.Open)
	// Before the sink goes away, or the server would move what is left to the
	// speakers.
	defer func() {
		sys.End()
		for end := time.Now().Add(2 * time.Second); sys.Busy() && time.Now().Before(end); {
			time.Sleep(time.Millisecond)
		}
		time.Sleep(100 * time.Millisecond)
	}()
	tone := make([]float32, 48000*3)
	for i := range tone {
		tone[i] = float32(0.25 * math.Sin(2*math.Pi*440*float64(i)/48000))
	}
	var file bytes.Buffer
	e, err := NewEncoder(&file, FLAC, Format{Rate: 48000, Channels: 1}, Bits(24))
	if err == nil {
		err = errors.Join(e.Write(tone), e.Close())
	}
	if err != nil {
		t.Fatal(err)
	}

	// The app runs on the headless backend, in real time, with the system's
	// sound.
	var p *Player
	var ended bool
	b := headless.New(headless.Options{})
	host, err := core.NewHost(b, core.Options{
		Services: map[any]any{system.Key: sys},
		Root: tela.C(func() tela.Node {
			p = UsePlayer(Bytes(file.Bytes()), OutputDevice(sink), OnEnded(func() { ended = true }))
			return nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	until := func(what string, limit time.Duration, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(limit); ; time.Sleep(5 * time.Millisecond) {
			b.Wake()
			b.Advance(5 * time.Millisecond)
			b.Drain(host)
			if ok() {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("waited %v for %s (at %v, error %v)", limit, what, p.Time(), p.Err.Get())
			}
		}
	}
	until("the file", 2*time.Second, func() bool { return p.Duration.Get() == 3 })

	// The monitor of the sink.
	drv, err := sys.Acquire("Tela tests", "dev.telaui.tests")
	if err != nil {
		t.Fatal(err)
	}
	defer sys.Release()
	list, err := drv.Devices()
	if err != nil || !slices.ContainsFunc(list, func(d Device) bool { return d.ID == sink }) {
		t.Fatalf("the null sink is not in %v (%v)", list, err)
	}
	var mu sync.Mutex
	var heard []float32
	in, err := drv.OpenInput(deviceConfig(sink+".monitor", func(s []float32) {
		mu.Lock()
		heard = append(heard, s...)
		mu.Unlock()
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	in.Start()

	start := time.Now()
	p.Play()
	until("the first second", 3*time.Second, func() bool { return p.Time() >= time.Second })
	if d := time.Since(start); d < 900*time.Millisecond || d > 1600*time.Millisecond {
		t.Errorf("a second took %v", d)
	}
	p.Pause()
	paused := p.Time()
	until("silence", 200*time.Millisecond+time.Second, func() bool { return time.Since(start) > 1500*time.Millisecond })
	if now := p.Time(); now < paused || now > paused+50*time.Millisecond {
		t.Errorf("paused at %v, and at %v later", paused, now)
	}
	p.Play()
	for i := range 12 { // a drag of the seek bar, as fast as the mouse
		p.Seek(float64(i) / 10)
		next := time.Now().Add(time.Duration(5+10*i) * time.Millisecond)
		until("the next seek", time.Second, func() bool { return time.Now().After(next) })
	}
	if now := p.Time(); now < 1100*time.Millisecond || now > 1350*time.Millisecond {
		t.Errorf("at %v after the seeks", now)
	}
	p.Seek(2.5)
	until("the end", 3*time.Second, func() bool { return ended })
	if !p.Ended.Latest() || p.Time() != 3*time.Second {
		t.Errorf("ended %v at %v", p.Ended.Latest(), p.Time())
	}
	time.Sleep(200 * time.Millisecond)
	host.Tree().Unmount()

	mu.Lock()
	defer mu.Unlock()
	var loud, clicks int
	for i := 1; i < len(heard); i++ {
		if d := math.Abs(float64(heard[i] - heard[i-1])); d > 0.25*2*math.Pi*440/48000+0.25/240+0.002 {
			clicks++
			t.Logf("a step of %.4f at %v", d, time.Duration(i)*time.Second/48000)
		}
		if heard[i] != 0 {
			loud++
		}
	}
	if clicks > 0 {
		t.Errorf("%d clicks", clicks)
	}
	// 1 s, the seeks, 0.5 s, and the fades.
	if d := time.Duration(loud) * time.Second / 48000; d < 2*time.Second || d > 2600*time.Millisecond {
		t.Errorf("%v were heard", d)
	}
}

func deviceConfig(id string, process func([]float32)) device.Config {
	return device.Config{Device: id, Format: Format{Rate: 48000, Channels: 1}, Latency: 20 * time.Millisecond, Name: "monitor", Process: process}
}
