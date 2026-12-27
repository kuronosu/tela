//go:build (darwin || linux) && (amd64 || arm64)

package coreaudio

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

// TestSoftProcs runs the procs in Go beside those in assembly, which
// TestOutputProc and TestInputProc check, over the same random work.
func TestSoftProcs(t *testing.T) {
	for channels := 1; channels <= 8; channels++ {
		rnd := rand.New(rand.NewPCG(3, uint64(channels)))
		for _, input := range []bool{false, true} {
			hard, soft := newRing(channels, 128, 48), newRing(channels, 128, 48)
			p := newCaller(hard)
			both := func(f func(r *ring)) { f(hard); f(soft) }
			both(func(r *ring) { r.low = 20; r.setRun(true) })
			next, running, wakes := 0, true, uint64(0)
			from := make([]float32, 48*channels)
			for step := range 4000 {
				switch k := rnd.IntN(12); {
				case k < 5 && input:
					n := rnd.IntN(50)
					both(func(r *ring) { r.drop(min(r.read+uint64(n), r.written)) })
				case k < 5:
					b := make([]float32, min(rnd.IntN(50), hard.room())*channels)
					for i := range b {
						next++
						b[i] = float32(next)
					}
					both(func(r *ring) { r.write(b) })
				case k == 5 && !input && rnd.IntN(4) == 0:
					both(func(r *ring) { r.skip(0) })
				case k == 6 && rnd.IntN(4) == 0:
					running = !running
					both(func(r *ring) { r.setRun(running) })
				default:
					n, host, wake := rnd.IntN(40)+1, uint64(step+1), false
					if input {
						// The same numbers that the fake unit gives (call_*.s).
						at := p.input.next
						p.capture(t, n, host)
						b := from[:n*channels]
						for i := range b {
							b[i] = math.Float32frombits(uint32(at) + uint32(i) + 1)
						}
						wake = soft.capture(b, host)
					} else {
						a, b := p.play(t, n, host), from[:n*channels]
						_, _, wake = soft.play(b, host)
						if !slices.Equal(a, b) {
							t.Fatalf("%d channels, step %d: %v, want %v", channels, step, b, a)
						}
					}
					if wake {
						wakes++
					}
				}
				a, okA := hard.last()
				b, okB := soft.last()
				if a != b || okA != okB || hard.read != soft.read || hard.written != soft.written || hard.inLack != soft.inLack || p.signals != wakes {
					t.Fatalf("input %v, %d channels, step %d: %+v, %d signals, want %+v, %d", input, channels, step, b, wakes, a, p.signals)
				}
				if input && !slices.EqualFunc(hard.samples(), soft.samples(), func(a, b float32) bool { return math.Float32bits(a) == math.Float32bits(b) }) {
					t.Fatalf("%d channels, step %d: other samples", channels, step)
				}
			}
			if wakes == 0 || hard.lacks == 0 {
				t.Errorf("%d wakes, %d lacks", wakes, hard.lacks)
			}
		}
	}
}

func TestRemix(t *testing.T) {
	dst := make([]float32, 4)
	remix(dst, 2, []float32{1, 2}, 1, []int32{0, 0})
	if !slices.Equal(dst, []float32{1, 1, 2, 2}) {
		t.Error(dst)
	}
	remix(dst, 2, []float32{1, 2, 3, 4, 5, 6}, 3, []int32{2, -1})
	if !slices.Equal(dst, []float32{3, 0, 6, 0}) {
		t.Error(dst)
	}
}

func TestHostOf(t *testing.T) {
	const ms = int64(time.Millisecond)
	for _, c := range []struct {
		name           string
		frame, known   int64
		at, now, input int64
		want           int64
	}{
		{"an output, 100 ms after the frame that is heard", 9600, 4800, 1000 * ms, 1020 * ms, 0, 1100 * ms},
		{"of before the start", 9600, 9000, 1000 * ms, 5000 * ms, 0, 0},
		{"far away", 48000 * 10, 0, 1000 * ms, 1000 * ms, 0, 0},
		{"an input", 4800, 4320, 1000 * ms, 1030 * ms, 1, 1010 * ms},
		{"an input that was not captured yet", 9600, 4800, 1000 * ms, 1000 * ms, 1, 0},
	} {
		if got := hostOf(c.frame, c.known, c.at, c.now, 48000, c.input != 0); got != uint64(c.want) {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

func TestLateness(t *testing.T) {
	var l lateness
	told := 0
	see := func(n int, d time.Duration) {
		for i := range n {
			if v, ok := l.see(d + time.Duration(i%3-1)*time.Millisecond); ok {
				told++
				if (v - d).Abs() > 3*time.Millisecond {
					t.Errorf("it told %v, not %v", v, d)
				}
			}
		}
	}
	see(200, 50*time.Millisecond)
	see(200, 55*time.Millisecond) // not worth it
	if told != 1 {
		t.Errorf("told %d times", told)
	}
	l.n = 0
	see(200, 90*time.Millisecond)
	if told < 2 || told > 3 {
		t.Errorf("told %d times", told)
	}
}

func TestHardwareIn(t *testing.T) {
	h := hardware{rate: 48000, buffer: 480, latency: 960, anyRate: true}
	if o := h.in(16000); o.rate != 16000 || o.buffer != 160 || o.latency != 320 {
		t.Errorf("%+v", o)
	}
	h.anyRate = false
	if o := h.in(16000); o.rate != 48000 || o.buffer != 480 {
		t.Errorf("%+v", o)
	}
}
