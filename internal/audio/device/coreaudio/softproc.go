//go:build darwin || linux

package coreaudio

import "sync/atomic"

// The procs of proc_*.s in Go, for a system whose devices are fed by a goroutine
// and not on a real-time thread of their own (system_android.go). They do the
// same, but for the calls: what tells to signal is returned.

// play fills dst for a cycle of an output, whose first frame is heard at host. It
// returns the first frame of the stream in it, and how many there are; silence
// follows them.
func (r *ring) play(dst []float32, host uint64) (frame, got uint64, wake bool) {
	want := uint64(len(dst)) / r.stride
	frame = r.read // this side's own
	if atomic.LoadUint64(&r.run) != 0 {
		floor := atomic.LoadUint64(&r.floor) // before written: it is never after it
		written := atomic.LoadUint64(&r.written)
		played := frame > floor // samples of after the last flush have
		frame = max(frame, floor)
		got = min(written-frame, want)
		switch {
		case got == want:
			r.inLack = 0
		case played && r.inLack == 0:
			r.inLack = 1
			atomic.AddUint64(&r.lacks, 1)
		}
	}
	i := (frame & r.mask) * r.stride
	n := copy(dst[:got*r.stride], r.samples()[i:])
	copy(dst[n:got*r.stride], r.samples())
	clear(dst[got*r.stride:])
	r.log(frame, got, want, host)
	atomic.StoreUint64(&r.read, frame+got) // after the samples were copied
	wake = atomic.LoadUint64(&r.run) != 0 && atomic.LoadUint64(&r.written)-frame-got <= atomic.LoadUint64(&r.low)
	return frame, got, wake
}

// capture takes a cycle of an input.
func (r *ring) capture(src []float32, host uint64) (wake bool) {
	if atomic.LoadUint64(&r.run) == 0 {
		return false
	}
	want, got := uint64(len(src))/r.stride, uint64(0)
	written := r.written // this side's own
	if r.mask+1-(written-atomic.LoadUint64(&r.read)) >= want {
		got = want
		r.inLack = 0
	} else if r.inLack == 0 {
		r.inLack = 1
		atomic.AddUint64(&r.lacks, 1)
	}
	i := (written & r.mask) * r.stride
	n := copy(r.samples()[i:], src[:got*r.stride])
	copy(r.samples(), src[n:got*r.stride])
	r.log(written, got, want, host)
	atomic.StoreUint64(&r.written, written+got) // after the samples were copied
	return written+got-atomic.LoadUint64(&r.read) >= atomic.LoadUint64(&r.low)
}

// log writes down what a cycle did, for last.
func (r *ring) log(frame, got, want, host uint64) {
	atomic.AddUint64(&r.seq, 1)
	atomic.StoreUint64(&r.frame, frame)
	atomic.StoreUint64(&r.got, got)
	atomic.StoreUint64(&r.want, want)
	atomic.StoreUint64(&r.host, host)
	atomic.AddUint64(&r.asked, want)
	atomic.AddUint64(&r.seq, 1)
}
