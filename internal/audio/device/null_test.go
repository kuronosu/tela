package device

import (
	"slices"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

func TestFakeAfterFunc(t *testing.T) {
	f := NewFake()
	var got []string
	at := func(name string) func() {
		return func() { got = append(got, name+"@"+f.Now().Sub(NewFake().Now()).String()) }
	}
	processed := 0
	f.Processed(func() { processed++ })
	f.AfterFunc(20*ms, at("b"))
	f.AfterFunc(10*ms, at("a"))
	f.AfterFunc(20*ms, at("c")) // made after b, due with it
	stop := f.AfterFunc(15*ms, at("stopped"))
	f.AfterFunc(-ms, at("now"))
	if !stop() || stop() {
		t.Error("stop does not report that it stopped the call once")
	}
	if len(got) != 0 {
		t.Fatal("a function ran outside Advance")
	}
	f.Advance(0)
	f.Advance(15 * ms)
	f.AfterFunc(0, func() {
		got = append(got, "nested")
		f.AfterFunc(5*ms, at("later"))
	})
	f.Advance(10 * ms)
	want := []string{"now@0s", "a@10ms", "nested", "b@20ms", "c@20ms", "later@20ms"}
	if !slices.Equal(got, want) {
		t.Errorf("ran %v, want %v", got, want)
	}
	if processed != len(want) {
		t.Errorf("Processed ran %d times, want after each function, %d", processed, len(want))
	}
	if f.Now().Sub(NewFake().Now()) != 25*ms {
		t.Errorf("the time is %v after the start", f.Now().Sub(NewFake().Now()))
	}
}

func TestRealtime(t *testing.T) {
	done := make(chan struct{})
	Realtime.AfterFunc(ms, func() { close(done) })
	<-done
	if stop := Realtime.AfterFunc(time.Hour, func() {}); !stop() {
		t.Error("stop did not stop a call due in an hour")
	}
}

func nullOutput(t *testing.T, f *Fake, c Config) Stream {
	t.Helper()
	if c.Format == (pcm.Format{}) {
		c.Format = mono
	}
	s, err := NewNull(f, c)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestNull(t *testing.T) {
	f := NewFake()
	var c counting
	s := nullOutput(t, f, Config{Process: c.process})
	if s.Format() != mono {
		t.Errorf("format %v", s.Format())
	}
	f.Advance(5 * ms)
	if _, _, ok := s.Position(); ok || len(c.blocks) != 0 {
		t.Error("a stream that did not start played")
	}
	s.Start()
	f.Advance(0)
	if len(c.blocks) != 2 || c.blocks[0] != 480 {
		t.Errorf("Process gave %v at the start, want two blocks of 10 ms", c.blocks)
	}
	f.Advance(50 * ms)
	position(t, s, 2400)
	if n := c.n - 2400; n < 480 || n > 960 {
		t.Errorf("%v frames given ahead of what is heard, want 10 to 20 ms", n)
	}
	f.Advance(3 * ms)
	position(t, s, 2544) // it runs between blocks too

	// Stopped, it holds, and goes on from there.
	s.Stop()
	f.Advance(100 * ms)
	position(t, s, 2544)
	given := c.n
	s.Start()
	f.Advance(10 * ms)
	position(t, s, 3024)
	if c.n <= given {
		t.Error("Process did not run after Start")
	}

	// A cut is heard at once: the position jumps over what was given.
	var cutAt int64 = -1
	given = c.n
	s.(Cutter).Cut(func(frame int64) { cutAt = frame })
	if cutAt != 3024 {
		t.Errorf("cut at %d, want where it is, 3024", cutAt)
	}
	position(t, s, int64(given))
	f.Advance(0)
	if c.n != given+960 {
		t.Errorf("gave %v frames after the cut, want 960 at once", c.n-given)
	}
	f.Advance(10 * ms)
	position(t, s, int64(given)+480)

	// Flushed, it goes on from the next frame given.
	given = c.n
	s.Flush()
	position(t, s, int64(given))

	if s.Latency() != 20*ms {
		t.Errorf("latency %v", s.Latency())
	}
	s.Close()
	if err := s.Start(); err != ErrClosed {
		t.Errorf("Start after Close: %v", err)
	}
	n := len(c.blocks)
	f.Advance(time.Second)
	if len(c.blocks) != n {
		t.Error("a closed stream played")
	}
}

func TestNullFormat(t *testing.T) {
	s, err := NewNull(NewFake(), Config{Process: func([]float32) {}})
	if err != nil {
		t.Fatal(err)
	}
	if s.Format() != (pcm.Format{Rate: 48000, Channels: 2}) {
		t.Errorf("format %v, want 48 kHz stereo", s.Format())
	}
	s.Close()
}
