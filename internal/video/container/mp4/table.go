package mp4

import (
	"encoding/binary"
	"math"
	"sort"
	"time"
)

// cursor is where a track is in its sample tables: the next sample, and
// the entry of each table that holds it.
type cursor struct {
	done     bool
	sample   uint32
	dts      int64
	stts     int // entry
	sttsLeft uint32
	ctts     int
	cttsLeft uint32
	stsc     int
	chunk    uint32 // from 0
	inChunk  uint32
	perChunk uint32
	off      int64
	stss     int
}

// sample is one sample of a table or of a fragment.
type sample struct {
	t    *track
	off  int64
	size uint32
	dts  int64
	cto  int64
	dur  uint32
	key  bool
	// entry is the index of its sample entry, from 1.
	entry uint32
}

func (t *track) sizeOf(i uint32) uint32 {
	switch t.sizeBits {
	case 32:
		return binary.BigEndian.Uint32(t.sizes[4*i:])
	case 16:
		return uint32(binary.BigEndian.Uint16(t.sizes[2*i:]))
	case 8:
		return uint32(t.sizes[i])
	case 4:
		b := t.sizes[i/2]
		if i%2 == 0 {
			return uint32(b >> 4)
		}
		return uint32(b & 15)
	}
	return t.constSize
}

func (t *track) chunkOffset(i uint32) int64 {
	if t.chunk64 {
		return int64(min(binary.BigEndian.Uint64(t.chunkOffs[8*i:]), 1<<62))
	}
	return int64(u32(t.chunkOffs, 4*int(i)))
}

// seekSample is a cursor at sample k.
func (t *track) seekSample(k uint32) cursor {
	c := cursor{sample: k}
	if k >= t.n {
		c.done = true
		return c
	}
	left := uint64(k)
	for c.stts = 0; c.stts*8+8 <= len(t.stts); c.stts++ {
		n, d := uint64(u32(t.stts, c.stts*8)), int64(u32(t.stts, c.stts*8+4))
		if left < n {
			c.dts = satAdd(c.dts, mul(left, d))
			c.sttsLeft = uint32(n - left)
			break
		}
		c.dts = satAdd(c.dts, mul(n, d))
		left -= n
	}
	left = uint64(k)
	for c.ctts = 0; c.ctts*8+8 <= len(t.ctts); c.ctts++ {
		n := uint64(u32(t.ctts, c.ctts*8))
		if left < n {
			c.cttsLeft = uint32(n - left)
			break
		}
		left -= n
	}
	left = uint64(k)
	found := false
	for i := 0; i*12+12 <= len(t.stsc); i++ {
		first, spc := uint64(u32(t.stsc, i*12)), uint64(u32(t.stsc, i*12+4))
		end := uint64(t.nchunks) + 1
		if (i+2)*12 <= len(t.stsc) {
			end = min(end, uint64(u32(t.stsc, (i+1)*12)))
		}
		if first == 0 || end <= first || spc == 0 {
			continue
		}
		if n := (end - first) * spc; left >= n {
			left -= n
			continue
		}
		c.stsc = i
		c.chunk = uint32(first - 1 + left/spc)
		c.inChunk = uint32(left % spc)
		c.perChunk = uint32(spc)
		found = true
		break
	}
	if !found || c.chunk >= t.nchunks {
		c.done = true
		return c
	}
	c.off = t.chunkOffset(c.chunk)
	if t.sizeBits == 0 {
		c.off += int64(c.inChunk) * int64(t.constSize)
	} else {
		for s := k - c.inChunk; s < k; s++ {
			c.off += int64(t.sizeOf(s))
		}
	}
	c.stss = sort.Search(len(t.stss)/4, func(i int) bool { return u32(t.stss, 4*i) >= k+1 })
	return c
}

// next returns the sample at the cursor and moves past it.
func (t *track) next() (sample, bool) {
	c := &t.cur
	if c.done || c.sample >= t.n || c.chunk >= t.nchunks {
		c.done = true
		return sample{}, false
	}
	s := sample{t: t, off: c.off, size: t.sizeOf(c.sample), dts: c.dts, key: true, entry: u32(t.stsc, c.stsc*12+8)}
	if c.sttsLeft > 0 {
		s.dur = u32(t.stts, c.stts*8+4)
	}
	if c.cttsLeft > 0 {
		s.cto = int64(int32(u32(t.ctts, c.ctts*8+4)))
	}
	if t.hasStss {
		for c.stss*4+4 <= len(t.stss) && u32(t.stss, c.stss*4) < c.sample+1 {
			c.stss++
		}
		s.key = c.stss*4+4 <= len(t.stss) && u32(t.stss, c.stss*4) == c.sample+1
	}
	// Move on.
	c.dts = satAdd(c.dts, int64(s.dur))
	if c.sttsLeft > 0 {
		c.sttsLeft--
		for c.sttsLeft == 0 && (c.stts+2)*8 <= len(t.stts) {
			c.stts++
			c.sttsLeft = u32(t.stts, c.stts*8)
		}
	}
	if c.cttsLeft > 0 {
		c.cttsLeft--
		for c.cttsLeft == 0 && (c.ctts+2)*8 <= len(t.ctts) {
			c.ctts++
			c.cttsLeft = u32(t.ctts, c.ctts*8)
		}
	}
	c.sample++
	c.off += int64(s.size)
	c.inChunk++
	if c.inChunk >= c.perChunk {
		c.inChunk = 0
		for {
			c.chunk++
			if c.chunk >= t.nchunks {
				c.done = true
				break
			}
			for (c.stsc+2)*12 <= len(t.stsc) && uint64(u32(t.stsc, (c.stsc+1)*12)) <= uint64(c.chunk)+1 {
				c.stsc++
			}
			if c.perChunk = u32(t.stsc, c.stsc*12+4); c.perChunk > 0 {
				break
			}
		}
		if !c.done {
			c.off = t.chunkOffset(c.chunk)
		}
	}
	return s, true
}

// sampleAt is the last sample that starts, in decode time, at or before d;
// 0 when d is before the first.
func (t *track) sampleAt(d time.Duration) uint32 {
	if t.n == 0 {
		return 0
	}
	target := t.ticks(d)
	var dts int64
	var k uint64 // the samples of the entries before
	for i := 0; i+8 <= len(t.stts) && k < uint64(t.n); i += 8 {
		n, delta := uint64(u32(t.stts, i)), int64(u32(t.stts, i+4))
		if n == 0 {
			continue
		}
		if target < dts {
			break
		}
		end := satAdd(dts, mul(n, delta))
		if delta == 0 || target < end {
			j := n - 1
			if delta > 0 {
				j = min(uint64((target-dts)/delta), n-1)
			}
			return uint32(min(k+j, uint64(t.n)-1))
		}
		dts, k = end, k+n
	}
	if k == 0 {
		return 0
	}
	return uint32(min(k-1, uint64(t.n)-1))
}

// mul is n·d, saturated, for d ≥ 0.
func mul(n uint64, d int64) int64 {
	if n == 0 || d <= 0 {
		return 0
	}
	if n > uint64(math.MaxInt64/d) {
		return math.MaxInt64
	}
	return int64(n) * d
}

// ptsWalk gives the presentation times of samples asked for in increasing
// order, walking stts and ctts once whatever their number: the entry of
// each that holds the last sample asked for, and the samples before it.
type ptsWalk struct {
	t                    *track
	stts, ctts           int    // entry
	sttsFirst, cttsFirst uint64 // its first sample
	dts                  int64  // the decode time of sttsFirst
}

// at is when sample k is shown, as seekSample(k) gives it; k is at least
// the one asked for before.
func (w *ptsWalk) at(k uint32) time.Duration {
	t, kk := w.t, uint64(k)
	dts := w.dts
	for ; w.stts*8+8 <= len(t.stts); w.stts++ {
		n, d := uint64(u32(t.stts, w.stts*8)), int64(u32(t.stts, w.stts*8+4))
		if kk < w.sttsFirst+n {
			dts = satAdd(w.dts, mul(kk-w.sttsFirst, d))
			break
		}
		w.dts = satAdd(w.dts, mul(n, d))
		w.sttsFirst += n
		dts = w.dts
	}
	var cto int64
	for ; w.ctts*8+8 <= len(t.ctts); w.ctts++ {
		n := uint64(u32(t.ctts, w.ctts*8))
		if kk < w.cttsFirst+n {
			cto = int64(int32(u32(t.ctts, w.ctts*8+4)))
			break
		}
		w.cttsFirst += n
	}
	return t.time(satAdd(dts, cto))
}

// keyAt is the last key frame, in decode order, among those decoded at or
// before d, that is shown at or before d, and when it is shown; the first
// key frame, with ok false, when none is. The tables are walked once, from
// the start (a walk back from each key frame was quadratic in them).
func (t *track) keyAt(d time.Duration) (k uint32, at time.Duration, ok bool) {
	if t.n == 0 {
		return 0, 0, false
	}
	s := t.sampleAt(d)
	w := ptsWalk{t: t}
	if !t.hasStss {
		// Every sample is a key frame: the last of the 64 up to s that is
		// shown by d, else the one before them (or the first).
		lo := s - min(s, 63)
		if lo > 0 {
			k, at = lo-1, w.at(lo-1)
		}
		for i := lo; i <= s; i++ {
			p := w.at(i)
			if i == 0 {
				k, at = 0, p
			}
			if p <= d {
				k, at, ok = i, p, true
			}
		}
		return k, at, ok
	}
	nk := len(t.stss) / 4
	last := uint32(0) // the last key frame walked, from 1
	for i := 0; i < nk; i++ {
		v := u32(t.stss, 4*i)
		if v > s+1 {
			break
		}
		if v == 0 || v > t.n || v <= last {
			continue // out of the track or out of order
		}
		last = v
		if p := w.at(v - 1); p <= d {
			k, at, ok = v-1, p, true
		}
	}
	if ok {
		return k, at, true
	}
	if nk == 0 {
		return 0, ptsWalk{t: t}.atFirst(0), false
	}
	k = max(u32(t.stss, 0), 1) - 1
	return k, ptsWalk{t: t}.atFirst(k), false
}

// atFirst is at(k) on a new walk, which seekSample's times are for a k past
// the track's samples too (0 then).
func (w ptsWalk) atFirst(k uint32) time.Duration {
	if k >= w.t.n {
		return w.t.time(0)
	}
	return w.at(k)
}
