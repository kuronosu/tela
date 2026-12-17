package device

import (
	"errors"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

func TestResolve(t *testing.T) {
	p := func([]float32) {}
	dev := pcm.Format{Rate: 44100, Channels: 6}
	for _, c := range []struct{ ask, dev, want pcm.Format }{
		{pcm.Format{}, dev, dev},
		{pcm.Format{Channels: 1}, dev, pcm.Format{Rate: 44100, Channels: 1}},
		{pcm.Format{Rate: 48000}, dev, pcm.Format{Rate: 48000, Channels: 6}},
		{pcm.Format{}, pcm.Format{Rate: 48000, Channels: 32}, pcm.Format{Rate: 48000, Channels: 2}},
	} {
		if got, err := (&Config{Process: p, Format: c.ask}).Resolve(c.dev); err != nil || got != c.want {
			t.Errorf("%v on %v gives %v, %v", c.ask, c.dev, got, err)
		}
	}
	if _, err := (&Config{}).Resolve(dev); err == nil {
		t.Error("no error without a Process")
	}
	if _, err := (&Config{Process: p, Format: pcm.Format{Rate: 1}}).Resolve(dev); !errors.Is(err, pcm.ErrUnsupported) {
		t.Errorf("a rate of 1 Hz: %v", err)
	}
}

func TestClock(t *testing.T) {
	t0 := time.Unix(100, 0)
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }
	c := NewClock(1000) // a frame per millisecond
	want := func(ms int, frame int64) {
		t.Helper()
		if got, ok := c.Position(at(ms)); !ok || got != frame {
			t.Fatalf("at %d ms the position is %d (%v), want %d", ms, got, ok, frame)
		}
	}
	if _, ok := c.Position(t0); ok {
		t.Fatal("a position before any report")
	}
	c.Limit(200)
	c.Report(-20, at(0), true)
	want(10, 0)
	want(50, 30)
	c.Report(40, at(70), true) // it was at 50: 10 back, taken in parts
	want(70, 48)
	want(60, 48) // never back
	want(300, 200)
	c.Limit(1000)
	c.Report(100, at(310), true) // far off: taken whole, and held until it gets there
	want(320, 200)
	want(420, 210)
	c.Hold(at(430))
	want(500, 220)
	c.Report(220, at(600), true)
	want(610, 230)

	// A flush of what was given to 1000: the device has some of the old
	// samples, and then plays 1000.
	c.Jump(1000, at(610))
	want(620, 240)
	c.Limit(1500)
	c.Report(980, at(630), true)
	want(640, 260)
	want(655, 1005)

	// Another one while the first is on its way.
	c.Jump(1500, at(660))
	c.Report(1480, at(665), true)
	want(670, 1020)
	c.Jump(1600, at(672))
	want(675, 1025)
	c.Report(1600, at(680), true)
	want(690, 1600) // no more was given
}

// TestClockCut is a stream whose device hears 100 frames, and then those given
// after a cut: the frames that were taken back count from there on.
func TestClockCut(t *testing.T) {
	t0 := time.Unix(100, 0)
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }
	c := NewClock(1000)
	want := func(ms int, frame int64) {
		t.Helper()
		if got, ok := c.Position(at(ms)); !ok || got != frame {
			t.Fatalf("at %d ms the position is %d (%v), want %d", ms, got, ok, frame)
		}
	}
	c.Limit(200)
	c.Report(0, at(0), true)
	want(50, 50)
	c.Cut(100, 100) // 100 to 199 are not heard: the next given is 200
	want(90, 90)
	c.Limit(150)
	want(99, 99)
	want(100, 200)
	want(120, 220)
	// Two more, the second where the first is, with nothing in between.
	c.Cut(140, 10)
	c.Cut(140, 0)
	c.Cut(140, 5)
	c.Limit(160)
	want(139, 239)
	want(145, 260)
	// One to come, and a flush over it.
	c.Cut(155, 5)
	c.Limit(170)
	c.Jump(170, at(150))
	c.Limit(300)
	c.Report(170, at(160), true)
	want(161, 170+1+100+15+5)
}
