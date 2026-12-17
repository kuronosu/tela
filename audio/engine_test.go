package audio

import (
	"bytes"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/system"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/platform/headless"
)

// plainDriver is a driver whose streams cannot take back what they were given
// (device.Cutter), which no system's are: the contract allows it.
type plainDriver struct{ *device.Fake }

func (d plainDriver) OpenOutput(c device.Config) (device.Stream, error) {
	s, err := d.Fake.OpenOutput(c)
	return struct{ device.Stream }{s}, err
}

// Without a Cutter the fades come after what was given: later, as silent.
func TestPlayerWithoutCuts(t *testing.T) {
	const rate, latency = 48000, 100 * time.Millisecond
	f := device.NewFake()
	f.SetLatency(latency)
	sys := system.New(func(string, string) (device.Driver, error) { return plainDriver{f}, nil })
	tone := make([]float32, 3*rate)
	for i := range tone {
		tone[i] = float32(0.5 * math.Sin(2*math.Pi*440*float64(i)/rate))
	}
	var file bytes.Buffer
	e, err := NewEncoder(&file, WAV, Format{Rate: rate, Channels: 1}, Bits(32))
	if err == nil {
		err = errors.Join(e.Write(tone), e.Close())
	}
	if err != nil {
		t.Fatal(err)
	}
	var p *Player
	b := headless.New(headless.Options{})
	host, err := core.NewHost(b, core.Options{
		Services: map[any]any{system.Key: sys},
		Root:     tela.C(func() tela.Node { p = UsePlayer(Bytes(file.Bytes())); return nil }),
	})
	if err != nil {
		t.Fatal(err)
	}
	pass := func(d time.Duration) {
		for end := f.Now().Add(d); ; {
			for sys.Busy() {
				time.Sleep(10 * time.Microsecond)
			}
			b.Wake()
			b.Drain(host)
			left := end.Sub(f.Now())
			if left <= 0 && !sys.Busy() {
				return
			}
			b.Advance(min(left, 5*time.Millisecond))
			f.Advance(min(left, 5*time.Millisecond))
		}
	}
	f.Processed(func() {
		for sys.Busy() {
			time.Sleep(10 * time.Microsecond)
		}
	})
	pass(50 * time.Millisecond)
	p.Play()
	pass(500 * time.Millisecond)
	for range 3 { // seeks, faster than the latency
		p.Seek(1)
		pass(30 * time.Millisecond)
	}
	pass(200 * time.Millisecond)
	if now := p.Time(); now < 1100*time.Millisecond || now > 1250*time.Millisecond {
		t.Errorf("at %v after the seeks", now)
	}
	before := p.Time()
	p.Pause()
	if !p.Paused.Latest() {
		t.Error("not paused at once")
	}
	pass(200 * time.Millisecond)
	paused := p.Time()
	if paused < before || paused > before+latency+20*time.Millisecond {
		t.Errorf("paused at %v, and the place is %v", before, paused)
	}
	s := f.Opened()[0]
	if s.Running() {
		t.Error("the stream runs while the player is paused")
	}
	p.Play()
	pass(300 * time.Millisecond)
	if now := p.Time(); now < paused+290*time.Millisecond || now > paused+300*time.Millisecond {
		t.Errorf("from %v to %v in 300 ms", paused, now)
	}
	heard := s.Heard()
	at := int(int64(p.Time()) * rate / int64(time.Second))
	for i := range 4800 {
		if a, b := heard[len(heard)-1-i], tone[at-1-i]; math.Abs(float64(a-b)) > 0.04 {
			t.Fatalf("another place is heard: %v and %v", a, b)
		}
	}
	for i := 1; i < len(heard); i++ {
		if d := math.Abs(float64(heard[i] - heard[i-1])); d > 0.5*2*math.Pi*440/rate+0.5/240+0.001 {
			t.Errorf("a click of %.3f at sample %d of %d", d, i, len(heard))
		}
	}
	host.Tree().Unmount()
	sys.End()
}
