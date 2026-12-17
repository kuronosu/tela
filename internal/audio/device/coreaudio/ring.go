//go:build darwin || linux

package coreaudio

import (
	"sync/atomic"
	"unsafe"
)

// sampleSize is the size of a float32.
const sampleSize = 4

// ring is the queue of samples between a stream's goroutine and the thread of
// the system's that plays or captures them. One side writes written and the
// other read; both count frames from the start and never wrap.
//
// The system's side is outputProc or inputProc (proc_*.s). They run on the
// device's real-time thread, where Go code cannot: a callback of purego's
// allocates and takes a lock, and it needs one of the GOMAXPROCS processors of
// the scheduler, which a busy app gives after up to 10 ms, later than the
// device waits. So they are in assembly, never enter the Go runtime, and only
// copy, store and signal a semaphore. Their C code reaches the fields by
// go_asm.h, which follows this struct.
//
// The memory is Go's: it does not move, and the unit keeps it until some time
// after the system was told to stop.
type ring struct {
	buf    unsafe.Pointer // of mask+1 frames, a power of two
	mask   uint64
	stride uint64 // float32 values in a frame
	signal uintptr
	sem    uintptr // the argument of signal, to wake the stream's goroutine

	// Set by Go.
	run   uint64 // not 0 while the stream runs; else silence is played
	floor uint64 // what is before this frame was flushed
	// An output signals when at most low frames are left, an input when at
	// least low frames wait.
	low uint64

	written uint64
	read    uint64

	// What the last cycle did. seq is odd while it is written.
	seq    uint64
	frame  uint64 // the first frame it played or captured
	got    uint64 // and how many
	want   uint64 // how many the system asked for, or gave
	host   uint64 // the time of the first frame at the device, 0 if not known
	asked  uint64 // the sum of want
	lacks  uint64 // times the samples ran out (output) or did not fit (input)
	inLack uint64 // whether the last cycle was one of those

	// An input's: the arguments of AudioUnitRender, and what failed.
	render  uintptr
	unit    uintptr
	scratch unsafe.Pointer // of scratchFrames frames
	fits    uint64
	errs    uint64
	lastErr uint64
	list    bufferList

	keep [2][]float32 // what buf and scratch point to
}

// bufferList is an AudioBufferList of one AudioBuffer (CoreAudioBaseTypes.h).
type bufferList struct {
	buffers  uint32
	_        uint32
	channels uint32
	bytes    uint32
	data     unsafe.Pointer
}

// cycle is what the last cycle of the device did.
type cycle struct {
	seq, frame, got, want, host, asked, lacks uint64
}

// newRing returns a ring with room for at least frames frames. scratch is how
// many frames a cycle of an input has at most.
func newRing(channels, frames, scratch int) *ring {
	size := 1
	for size < frames {
		size *= 2
	}
	r := &ring{mask: uint64(size - 1), stride: uint64(channels), fits: uint64(scratch)}
	r.keep[0] = make([]float32, size*channels)
	r.buf = unsafe.Pointer(&r.keep[0][0])
	if scratch > 0 {
		r.keep[1] = make([]float32, scratch*channels)
		r.scratch = unsafe.Pointer(&r.keep[1][0])
	}
	return r
}

// next returns a ring over the same samples for another unit, once the old one
// was stopped. A last cycle of that one, late, writes to the old ring only.
func (r *ring) next() *ring {
	// To wait for the first samples is no lack of them, and what was flushed
	// needs no cycle to make room.
	read := max(atomic.LoadUint64(&r.read), atomic.LoadUint64(&r.floor))
	return &ring{
		buf: r.buf, mask: r.mask, stride: r.stride, scratch: r.scratch, fits: r.fits, keep: r.keep,
		signal: r.signal, sem: r.sem,
		run: atomic.LoadUint64(&r.run), low: atomic.LoadUint64(&r.low),
		written: atomic.LoadUint64(&r.written), read: read, floor: read,
	}
}

func (r *ring) setRun(yes bool) {
	v := uint64(0)
	if yes {
		v = 1
	}
	atomic.StoreUint64(&r.run, v)
}

// level is how many frames wait to be played, or to be read.
func (r *ring) level() int {
	return int(atomic.LoadUint64(&r.written) - max(atomic.LoadUint64(&r.read), atomic.LoadUint64(&r.floor)))
}

// room is how many frames can be written: those flushed keep their place
// until the next cycle.
func (r *ring) room() int {
	return int(r.mask + 1 - (atomic.LoadUint64(&r.written) - atomic.LoadUint64(&r.read)))
}

func (r *ring) samples() []float32 { return r.keep[0] }

// write adds frames, which must have room. Only the writer calls it.
func (r *ring) write(samples []float32) {
	w := atomic.LoadUint64(&r.written)
	i := int(w&r.mask) * int(r.stride)
	n := copy(r.samples()[i:], samples)
	copy(r.samples(), samples[n:])
	atomic.StoreUint64(&r.written, w+uint64(len(samples))/r.stride)
}

// skip counts n frames as written and flushed, along with all before them.
func (r *ring) skip(n int) {
	w := atomic.LoadUint64(&r.written) + uint64(n)
	atomic.StoreUint64(&r.written, w)
	atomic.StoreUint64(&r.floor, w)
}

// peek copies the next frames that wait to dst and returns how many. Only the
// reader calls it; drop is what frees them.
func (r *ring) peek(dst []float32) int {
	from := atomic.LoadUint64(&r.read)
	n := min(int(atomic.LoadUint64(&r.written)-from), len(dst)/int(r.stride))
	dst = dst[:n*int(r.stride)]
	i := int(from&r.mask) * int(r.stride)
	k := copy(dst, r.samples()[i:])
	copy(dst[k:], r.samples())
	return n
}

// drop frees the frames before that one.
func (r *ring) drop(before uint64) {
	if before > atomic.LoadUint64(&r.read) {
		atomic.StoreUint64(&r.read, before)
	}
}

// last returns what the last cycle did; ok is false before the first one, and
// in the rare case that the system is always writing it.
func (r *ring) last() (c cycle, ok bool) {
	for range 8 {
		seq := atomic.LoadUint64(&r.seq)
		if seq == 0 {
			return cycle{}, false
		}
		if seq&1 != 0 {
			continue
		}
		c = cycle{
			seq: seq, frame: atomic.LoadUint64(&r.frame), got: atomic.LoadUint64(&r.got), want: atomic.LoadUint64(&r.want),
			host: atomic.LoadUint64(&r.host), asked: atomic.LoadUint64(&r.asked), lacks: atomic.LoadUint64(&r.lacks),
		}
		if atomic.LoadUint64(&r.seq) == seq {
			return c, true
		}
	}
	return cycle{}, false
}
