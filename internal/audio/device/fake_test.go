package device

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

const ms = time.Millisecond

var mono = pcm.Format{Rate: 48000, Channels: 1}

// counting gives frames numbered from 1 and keeps the sizes of the blocks.
type counting struct {
	n      float32
	blocks []int
}

func (c *counting) process(b []float32) {
	for i := range b {
		c.n++
		b[i] = c.n
	}
	c.blocks = append(c.blocks, len(b))
}

func fakeOutput(t *testing.T, f *Fake, c Config) *FakeStream {
	t.Helper()
	if c.Format == (pcm.Format{}) {
		c.Format = mono
	}
	s, err := f.OpenOutput(c)
	if err != nil {
		t.Fatal(err)
	}
	return s.(*FakeStream)
}

func position(t *testing.T, s Stream, want int64) {
	t.Helper()
	if p, _, ok := s.Position(); !ok || p != want {
		t.Errorf("position %d (%v), want %d", p, ok, want)
	}
}

// numbered checks that heard are the numbers from first on.
func numbered(t *testing.T, heard []float32, first int) {
	t.Helper()
	for i, v := range heard {
		if v != float32(first+i) {
			t.Fatalf("heard %v at %d, want %d", v, i, first+i)
		}
	}
}

func TestFakeOutput(t *testing.T) {
	play := func(steps ...time.Duration) (*counting, *FakeStream) {
		f := NewFake()
		var c counting
		s := fakeOutput(t, f, Config{Process: c.process})
		f.Advance(5 * ms)
		if _, _, ok := s.Position(); ok || len(c.blocks) != 0 {
			t.Error("a stream that did not start played")
		}
		s.Start()
		if len(c.blocks) != 0 {
			t.Error("Process ran in Start")
		}
		for _, d := range steps {
			f.Advance(d)
		}
		if want := f.Now(); true {
			if _, at, _ := s.Position(); !at.Equal(want) {
				t.Errorf("the position is at %v, want %v", at, want)
			}
		}
		return &c, s
	}
	a, s := play(100 * ms)
	position(t, s, 4800)
	if h := s.Heard(); len(h) != 4800 {
		t.Errorf("heard %d frames", len(h))
	} else {
		numbered(t, h, 1)
	}
	// 20 ms at the start and 10 after each 10 heard.
	if want := slices.Repeat([]int{480}, 12); !slices.Equal(a.blocks, want) {
		t.Errorf("blocks %v", a.blocks)
	}
	b, s := play(0, 3*ms, 7*ms, 1, 33*ms, 57*ms-1)
	position(t, s, 4800)
	if !slices.Equal(a.blocks, b.blocks) {
		t.Errorf("other steps gave the blocks %v", b.blocks)
	}
}

func TestFakeStopAndFlush(t *testing.T) {
	f := NewFake()
	var c counting
	s := fakeOutput(t, f, Config{Process: c.process})
	s.Start()
	f.Advance(50 * ms)
	s.Stop()
	f.Advance(50 * ms)
	position(t, s, 2400)
	s.Start()
	f.Advance(50 * ms)
	position(t, s, 4800)
	numbered(t, s.Heard(), 1)

	s.Stop()
	s.Flush()
	given := int(c.n)
	position(t, s, int64(given))
	s.Start()
	f.Advance(10 * ms)
	numbered(t, s.Heard()[4800:], given+1)
	if s.Stats() != (Stats{}) {
		t.Errorf("stats %+v", s.Stats())
	}

	s.Close()
	if err := s.Start(); !errors.Is(err, ErrClosed) {
		t.Errorf("Start after Close: %v", err)
	}
	if len(f.Streams()) != 0 {
		t.Error("the closed stream is listed")
	}
}

func TestFakeLateAndStall(t *testing.T) {
	f := NewFake()
	var c counting
	s := fakeOutput(t, f, Config{Process: c.process})
	s.Start()
	f.Advance(10 * ms)
	f.Stall(30 * ms)
	f.Advance(40 * ms)
	position(t, s, 960)
	if s.Stats().Underruns != 0 || len(s.Heard()) != 960 {
		t.Errorf("a stall gives %+v", s.Stats())
	}
	f.Late(50 * ms) // 30 more than the latency
	f.Advance(60 * ms)
	position(t, s, 960+960+480)
	if s.Stats().Underruns != 1 {
		t.Errorf("late: %+v", s.Stats())
	}
	h := s.Heard()
	numbered(t, h[:1920], 1)
	if slices.ContainsFunc(h[1920:1920+1440], func(v float32) bool { return v != 0 }) {
		t.Error("the underrun is not silence")
	}
	numbered(t, h[1920+1440:], 1921)
}

func TestFakeInput(t *testing.T) {
	f := NewFake()
	var got []float32
	in, err := f.OpenInput(Config{Process: func(b []float32) { got = append(got, b...) }})
	if err != nil {
		t.Fatal(err)
	}
	s := in.(*FakeStream)
	if !s.Input() || s.Device() != "microphone" || s.Format() != mono {
		t.Errorf("opened %v on %q", s.Format(), s.Device())
	}
	var c counting
	feed := make([]float32, 960)
	c.process(feed)
	s.Feed(feed)
	s.Start()
	f.Advance(40 * ms)
	position(t, s, 1920)
	if len(got) != 1440 { // 20 ms later, in blocks of 10
		t.Fatalf("got %d frames", len(got))
	}
	numbered(t, got[:960], 1)
	if got[960] != 0 {
		t.Error("no silence after what was fed")
	}
	f.Late(2 * time.Second)
	f.Advance(3 * time.Second)
	if n := s.Stats().Underruns; n != 1 {
		t.Errorf("%d losses", n)
	}
	f.Deny(true)
	if _, err := f.OpenInput(Config{Process: c.process}); !errors.Is(err, ErrPermission) {
		t.Errorf("denied: %v", err)
	}
}

func TestFakeDevices(t *testing.T) {
	f := NewFake()
	changes := 0
	stop, _ := f.Watch(func() {
		changes++
		f.Devices() // may use the driver
	})
	var c counting
	var failed error
	follows := fakeOutput(t, f, Config{Process: c.process, Failed: func(err error) { failed = err }})
	named := fakeOutput(t, f, Config{Process: c.process, Device: "speakers"})
	f.AddDevice(Info{ID: "headset", Name: "Headset", Default: true, Format: mono})
	if follows.Device() != "headset" || named.Device() != "speakers" || follows.Stats().Moves != 1 {
		t.Errorf("on %q and %q", follows.Device(), named.Device())
	}
	list, _ := f.Devices()
	if len(list) != 3 || !list[0].Default || !list[1].Default || list[2].ID != "speakers" {
		t.Errorf("devices %+v", list)
	}
	f.RemoveDevice("speakers")
	if named.Device() != "headset" || named.Stats().Moves != 1 {
		t.Errorf("after its device left, on %q", named.Device())
	}
	if changes != 2 {
		t.Errorf("%d changes", changes)
	}
	stop()
	f.RemoveDevice("headset")
	if !errors.Is(failed, ErrNoDevice) || changes != 2 {
		t.Errorf("without devices: %v", failed)
	}
	if err := follows.Start(); !errors.Is(err, ErrNoDevice) {
		t.Errorf("Start after it: %v", err)
	}
	if _, err := f.OpenOutput(Config{Process: c.process}); !errors.Is(err, ErrNoDevice) {
		t.Errorf("opening: %v", err)
	}
	f.Close()
	if _, err := f.Devices(); !errors.Is(err, ErrClosed) {
		t.Errorf("after Close: %v", err)
	}
}

// TestFakeConcurrent is for the race detector.
func TestFakeConcurrent(t *testing.T) {
	f := NewFake()
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 50 {
				running := false
				s, err := f.OpenOutput(Config{Process: func([]float32) {
					if !running {
						t.Error("Process runs while the stream is stopped")
					}
				}})
				if err != nil {
					t.Error(err)
					return
				}
				running = true
				s.Start()
				f.Advance(ms)
				s.Flush()
				s.Position()
				s.Stop()
				running = false
				s.Close()
			}
		})
	}
	wg.Wait()
}

// What telatest needs of the fake: the function after each Process, the
// microphone fed before it opens, the limit of what is kept, the list of all.
func TestFakeForTests(t *testing.T) {
	f := NewFake()
	f.Keep(20 * ms)
	var c counting
	s := fakeOutput(t, f, Config{Process: c.process})
	var at []int64
	f.Processed(func() {
		p, _, _ := s.Position()
		at = append(at, p)
		if len(at) == 4 {
			s.Stop() // it may use the stream
		}
	})
	s.Start()
	f.Advance(100 * ms)
	if want := []int64{0, 0, 480, 960}; !slices.Equal(at, want) {
		t.Errorf("after each Process the position is %v, want %v", at, want)
	}
	s.Start()
	f.Advance(90 * ms)
	heard := s.Heard()
	if n := mono.Duration(int64(len(heard))); n < 20*ms || n > 40*ms {
		t.Errorf("kept %v of 110 ms", n)
	}
	numbered(t, heard, int(c.n)-960-len(heard)+1)

	f.Feed([]float32{1, 2, 3})
	var got []float32
	in, err := f.OpenInput(Config{Format: mono, Process: func(b []float32) { got = append(got, b...) }})
	if err != nil {
		t.Fatal(err)
	}
	f.Feed([]float32{4})
	in.Start()
	f.Advance(50 * ms)
	if len(got) < 5 || !slices.Equal(got[:5], []float32{1, 2, 3, 4, 0}) {
		t.Errorf("captured %v", got[:min(len(got), 5)])
	}
	s.Close()
	if n := len(f.Streams()); n != 1 {
		t.Errorf("%d open streams, want 1", n)
	}
	if all := f.Opened(); len(all) != 2 || !all[0].Closed() || all[1].Closed() {
		t.Error("Opened does not list the closed output and the open input")
	}
}

// Cut replaces what is buffered from 5 ms on, without a gap, and the position
// goes over the frames that were dropped.
func TestCut(t *testing.T) {
	f := NewFake()
	var c counting
	s := fakeOutput(t, f, Config{Process: c.process})
	cuts := 0
	s.Cut(func(int64) { cuts++ })
	s.Start()
	f.Advance(50 * ms)
	// 2400 frames were heard, and 3360 given; the next one is 3361.
	s.Cut(func(frame int64) {
		cuts++
		if frame != 2640 {
			t.Errorf("cut at %d, want 2640", frame)
		}
	})
	s.Cut(func(frame int64) {
		cuts++
		if frame != 3360 {
			t.Errorf("cut again at %d, want where the last one was, 3360", frame)
		}
	})
	if cuts != 2 {
		t.Errorf("%d cuts were done, want those of the running stream, 2", cuts)
	}
	f.Advance(5*ms - 1)
	if p, _, _ := s.Position(); p >= 2640 {
		t.Errorf("position %d before the cut", p)
	}
	f.Advance(5*ms + 1)
	if p, _, _ := s.Position(); p != 3360+240 {
		t.Errorf("position %d after the cut, want 3600", p)
	}
	heard := s.Heard()
	if len(heard) != 2880 {
		t.Fatalf("%d frames were heard", len(heard))
	}
	numbered(t, heard[:2640], 1)
	numbered(t, heard[2640:], 3361)
	if st := s.Stats(); st.Underruns != 0 {
		t.Errorf("%d underruns", st.Underruns)
	}
}
