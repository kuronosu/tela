//go:build (darwin || linux) && (amd64 || arm64)

package coreaudio

import (
	"math"
	"math/rand/v2"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"
)

// The tests run the real procs of this processor, called as the system calls
// them.

// procCaller calls a ring's proc as the thread of a device does.
type procCaller struct {
	ring    *ring
	flags   uint32
	time    timeStamp
	list    bufferList
	out     []float32
	signals uint64
	input   fakeInput
}

// onHeap keeps what C code has the address of out of a stack, which moves.
var onHeap atomic.Pointer[procCaller]

func newCaller(r *ring) *procCaller {
	p := &procCaller{ring: r}
	onHeap.Store(p)
	r.signal, r.sem = fakeSignalAddr, uintptr(unsafe.Pointer(&p.signals))
	r.render, r.unit = fakeRenderAddr, uintptr(unsafe.Pointer(&p.input))
	return p
}

func (p *procCaller) play(t testing.TB, n int, host uint64) []float32 {
	// Two values after the output, to see that nothing writes there.
	size := n * int(p.ring.stride)
	p.out = make([]float32, size+2)
	for i := range p.out {
		p.out[i] = 99
	}
	p.list = bufferList{buffers: 1, channels: uint32(p.ring.stride), bytes: uint32(size * sampleSize), data: unsafe.Pointer(&p.out[0])}
	p.flags = 0
	p.time = timeStamp{hostTime: host, flags: 3}
	args := [6]uintptr{uintptr(unsafe.Pointer(p.ring)), uintptr(unsafe.Pointer(&p.flags)), uintptr(unsafe.Pointer(&p.time)), 0, uintptr(n) | 0xABCD<<32, uintptr(unsafe.Pointer(&p.list))}
	if st := call(outputProcAddr, &args); st != 0 {
		t.Fatalf("outputProc returned %#x", st)
	}
	runtime.KeepAlive(p)
	if p.out[size] != 99 || p.out[size+1] != 99 {
		t.Fatal("outputProc wrote past the buffer")
	}
	return p.out[:size]
}

func (p *procCaller) capture(t testing.TB, n int, host uint64) {
	p.flags = 0
	p.time = timeStamp{hostTime: host, flags: 2}
	args := [6]uintptr{uintptr(unsafe.Pointer(p.ring)), uintptr(unsafe.Pointer(&p.flags)), uintptr(unsafe.Pointer(&p.time)), 1, uintptr(n) | 0xABCD<<32, 0}
	if st := call(inputProcAddr, &args); st != 0 {
		t.Fatalf("inputProc returned %#x", st)
	}
	runtime.KeepAlive(p)
}

func TestLayouts(t *testing.T) {
	var l bufferList
	var s timeStamp
	for _, c := range []struct {
		name      string
		got, want uintptr
	}{
		{"AudioBufferList.mBuffers[0].mNumberChannels", unsafe.Offsetof(l.channels), 8},
		{"AudioBufferList.mBuffers[0].mDataByteSize", unsafe.Offsetof(l.bytes), 12},
		{"AudioBufferList.mBuffers[0].mData", unsafe.Offsetof(l.data), 16},
		{"AudioBufferList", unsafe.Sizeof(l), 24},
		{"AudioTimeStamp.mHostTime", unsafe.Offsetof(s.hostTime), 8},
		{"AudioTimeStamp.mFlags", unsafe.Offsetof(s.flags), 56},
		{"AudioTimeStamp", unsafe.Sizeof(s), 64},
	} {
		if c.got != c.want {
			t.Errorf("%s is %d, want %d", c.name, c.got, c.want)
		}
	}
}

// TestOutputProc compares outputProc with what it should do, over random
// writes, flushes, stops and cycles.
func TestOutputProc(t *testing.T) {
	for channels := 1; channels <= 8; channels++ {
		rnd := rand.New(rand.NewPCG(1, uint64(channels)))
		r := newRing(channels, 100, 0) // 128
		p := newCaller(r)
		r.low = 20
		r.setRun(true)
		next, running := 0, true
		var queue [][]float32 // the model
		played, lacks, signals, asked := 0, 0, 0, 0
		sinceFlush, inLack := false, false
		for step := range 5000 {
			switch k := rnd.IntN(12); {
			case k < 5:
				n := min(rnd.IntN(50), r.room())
				b := make([]float32, n*channels)
				for i := range b {
					next++
					b[i] = float32(next)
				}
				r.write(b)
				for i := range n {
					queue = append(queue, b[i*channels:(i+1)*channels])
				}
			case k == 7:
				// Over the last ones that wait, and maybe some more.
				old := rnd.IntN(len(queue) + 1)
				n := rnd.IntN(min(old+20, old+r.room()) + 1)
				b := make([]float32, n*channels)
				for i := range b {
					next++
					b[i] = float32(next)
				}
				at := len(queue) - old
				r.put(r.written-uint64(old), b)
				for i := range n {
					if f := b[i*channels : (i+1)*channels]; at+i < len(queue) {
						queue[at+i] = f
					} else {
						queue = append(queue, f)
					}
				}
			case k == 5 && rnd.IntN(4) == 0:
				n := rnd.IntN(5)
				if n > r.room() {
					continue
				}
				r.skip(n)
				played += len(queue) + n
				queue, sinceFlush = nil, false
			case k == 6 && rnd.IntN(4) == 0:
				running = !running
				r.setRun(running)
			default:
				n := rnd.IntN(40) + 1
				out := p.play(t, n, uint64(step+1))
				got := 0
				if running {
					got = min(n, len(queue))
				}
				for i := range n {
					for c := range channels {
						want := float32(0)
						if i < got {
							want = queue[i][c]
						}
						if out[i*channels+c] != want {
							t.Fatalf("%d channels, step %d: sample %d of frame %d of %d is %v, want %v", channels, step, c, i, n, out[i*channels+c], want)
						}
					}
				}
				first := played
				asked += n
				if running {
					if got < n && sinceFlush && !inLack {
						lacks++
						inLack = true
					}
					if got == n {
						inLack = false
					}
					sinceFlush = sinceFlush || got > 0
				}
				queue = queue[got:]
				played += got
				if running && len(queue) <= 20 {
					signals++
				}
				c, ok := r.last()
				if !running {
					// A flush while it does not run shows later.
					first = int(c.frame)
				}
				want := cycle{seq: c.seq, frame: uint64(first), got: uint64(got), want: uint64(n), host: uint64(step + 1), asked: uint64(asked), lacks: uint64(lacks)}
				if !ok || c != want {
					t.Fatalf("%d channels, step %d: %+v, want %+v", channels, step, c, want)
				}
				if silent := p.flags == 0x10; silent != (got == 0) {
					t.Fatalf("the flags are %#x with %d frames", p.flags, got)
				}
				if p.signals != uint64(signals) {
					t.Fatalf("step %d: %d signals, want %d", step, p.signals, signals)
				}
			}
			if r.level() != len(queue) {
				t.Fatalf("step %d: the level is %d, want %d", step, r.level(), len(queue))
			}
		}
		if lacks == 0 || signals == 0 {
			t.Errorf("%d lacks, %d signals", lacks, signals)
		}
	}
}

func TestOutputProcWithoutOutput(t *testing.T) {
	r := newRing(2, 16, 0)
	p := newCaller(r)
	r.setRun(true)
	for _, list := range []uintptr{0, uintptr(unsafe.Pointer(&p.list))} {
		args := [6]uintptr{uintptr(unsafe.Pointer(r)), 0, 0, 0, 8, list}
		if st := call(outputProcAddr, &args); st != 0 || r.seq != 0 {
			t.Errorf("returned %d, seq %d", st, r.seq)
		}
	}
	// Neither flags nor a time.
	out := make([]float32, 16)
	p.list.data = unsafe.Pointer(&out[0])
	args := [6]uintptr{uintptr(unsafe.Pointer(r)), 0, 0, 0, 8, uintptr(unsafe.Pointer(&p.list))}
	call(outputProcAddr, &args)
	if c, ok := r.last(); !ok || c.host != 0 || c.want != 8 {
		t.Errorf("%+v %v", c, ok)
	}
	runtime.KeepAlive(p)
}

func TestInputProc(t *testing.T) {
	for channels := 1; channels <= 8; channels++ {
		rnd := rand.New(rand.NewPCG(2, uint64(channels)))
		r := newRing(channels, 128, 48)
		p := newCaller(r)
		r.low = 30
		buf := make([]float32, 64*channels)
		var queue []uint32
		frames, lacks, signals, asked := 0, 0, 0, 0
		running, inLack := false, false
		for step := range 5000 {
			switch k := rnd.IntN(10); {
			case k < 4:
				want := min(rnd.IntN(64), len(queue)/channels)
				n := r.peek(buf[:want*channels])
				if n != want {
					t.Fatalf("read %d frames, want %d", n, want)
				}
				for i, v := range buf[:n*channels] {
					if math.Float32bits(v) != queue[i] {
						t.Fatalf("%d channels, step %d: sample %d is %d, want %d", channels, step, i, math.Float32bits(v), queue[i])
					}
				}
				r.drop(atomic.LoadUint64(&r.read) + uint64(n))
				queue = queue[n*channels:]
			case k == 4 && rnd.IntN(3) == 0:
				running = !running
				r.setRun(running)
			default:
				n := rnd.IntN(48) + 1
				calls, before := p.input.calls, p.input.next
				p.capture(t, n, uint64(step+1))
				if !running {
					if p.input.calls != calls {
						t.Fatal("it rendered while it does not run")
					}
					continue
				}
				if p.input.calls != calls+1 || p.input.bus != 1 || p.input.next != before+uint64(n*channels) {
					t.Fatalf("the render: %+v", p.input)
				}
				asked += n
				first, got := frames, 0
				if len(queue)/channels+n <= 128 {
					got = n
					inLack = false
					for i := range n * channels {
						queue = append(queue, uint32(before)+uint32(i)+1)
					}
				} else if !inLack {
					lacks++
					inLack = true
				}
				frames += got
				if len(queue)/channels >= 30 {
					signals++
				}
				c, ok := r.last()
				want := cycle{seq: c.seq, frame: uint64(first), got: uint64(got), want: uint64(n), host: uint64(step + 1), asked: uint64(asked), lacks: uint64(lacks)}
				if !ok || c != want {
					t.Fatalf("%d channels, step %d: %+v, want %+v", channels, step, c, want)
				}
				if p.signals != uint64(signals) {
					t.Fatalf("step %d: %d signals, want %d", step, p.signals, signals)
				}
			}
		}
		if lacks == 0 || signals == 0 {
			t.Errorf("%d lacks, %d signals", lacks, signals)
		}
	}
}

func TestInputProcErrors(t *testing.T) {
	r := newRing(1, 128, 48)
	p := newCaller(r)
	r.setRun(true)
	p.capture(t, 49, 1)
	if r.errs != 1 || int32(r.lastErr) != -10874 || p.input.calls != 0 {
		t.Errorf("too many frames: %d errors, %d", r.errs, int32(r.lastErr))
	}
	status := int32(-10863)
	p.input.status = uint64(uint32(status))
	p.capture(t, 48, 1)
	if r.errs != 2 || int32(r.lastErr) != status || r.written != 0 || r.seq != 0 {
		t.Errorf("a failed render: %d errors, %d", r.errs, int32(r.lastErr))
	}
	p.input.status = 0
	p.capture(t, 48, 1)
	if r.errs != 2 || r.written != 48 {
		t.Errorf("after them: %d errors, %d frames", r.errs, r.written)
	}
}

// TestProcsConcurrent plays what another goroutine writes, and reads what the
// other captures: no frame is lost, doubled or torn.
func TestProcsConcurrent(t *testing.T) {
	const total = 300000
	r := newRing(2, 512, 0)
	r.setRun(true)
	p := newCaller(r)
	go func() {
		b := make([]float32, 2*64)
		for n := 0; n < total; {
			k := min(r.room(), 64, total-n)
			for i := range k {
				n++
				b[2*i], b[2*i+1] = float32(n), -float32(n)
			}
			r.write(b[:2*k])
			if k == 0 {
				runtime.Gosched()
			}
		}
	}()
	end := time.Now().Add(20 * time.Second)
	for last := 0; last < total; {
		out := p.play(t, 37, 1)
		for i := 0; i < len(out) && out[i] != 0; i += 2 {
			if last++; out[i] != float32(last) || out[i+1] != -float32(last) {
				t.Fatalf("frame %d is %v, %v", last, out[i], out[i+1])
			}
		}
		runtime.Gosched()
		if time.Now().After(end) {
			t.Fatalf("only %d frames", last)
		}
	}

	in := newRing(2, 512, 64)
	in.setRun(true)
	q := newCaller(in)
	var stop atomic.Bool
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		for !stop.Load() {
			if in.room() >= 64 {
				q.capture(t, 64, 1)
			}
			runtime.Gosched()
		}
	}()
	b := make([]float32, 2*50)
	for last := uint32(0); last < total; {
		n := in.peek(b)
		for _, v := range b[:2*n] {
			if last++; math.Float32bits(v) != last {
				t.Errorf("value %d is %d", last, math.Float32bits(v))
				last = total
				break
			}
		}
		in.drop(atomic.LoadUint64(&in.read) + uint64(n))
		runtime.Gosched()
	}
	stop.Store(true)
	<-ended
}
