package mp4

import (
	"io"
	"math"
	"math/bits"
	"slices"
	"sort"
	"time"

	"github.com/kuronosu/tela/internal/video/container/internal/cio"
)

const (
	// maxMoof bounds a movie fragment box, read whole.
	maxMoof = 16 << 20
	// maxFragSamples bounds the samples of one fragment: real ones hold a
	// few seconds.
	maxFragSamples = 1 << 18
)

// Flags of tfhd and trun.
const (
	tfBaseOffset      = 0x1
	tfDescription     = 0x2
	tfDuration        = 0x8
	tfSize            = 0x10
	tfFlags           = 0x20
	tfDefaultBaseMoof = 0x20000

	trDataOffset = 0x1
	trFirstFlags = 0x4
	trDuration   = 0x100
	trSize       = 0x200
	trFlags      = 0x400
	trCTO        = 0x800

	nonSync = 0x10000
)

// parseMoof reads the samples of a movie fragment that starts at pos, in
// file order, and lists in d.trafs the tracks it has a traf of. dts holds
// the decode time of the next sample of each track, for the fragments
// without a tfdt, and is moved past them. room is the size of the media box
// that follows the fragment: the samples of runs that give nothing per
// sample take a byte of it at least, so no more than it holds are read
// (those runs would make a few bytes of the box any number of samples).
func (d *demuxer) parseMoof(b []byte, pos int64, dts []int64, out []sample, room int64) ([]sample, error) {
	d.trafs = d.trafs[:0]
	prevEnd := pos
	first := true
	err := children(b, func(c box) error {
		if c.typ != "traf" {
			return nil
		}
		var tfhd, tfdt []byte
		var truns [][]byte
		err := children(c.data, func(c box) error {
			switch c.typ {
			case "tfhd":
				tfhd = c.data
			case "tfdt":
				tfdt = c.data
			case "trun":
				if len(truns) < 4096 {
					truns = append(truns, c.data)
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		if tfhd == nil {
			return errf("a fragment without tfhd")
		}
		p := buf{b: tfhd}
		_, flags := p.full()
		id := p.u32()
		ti := d.trackIndex(id)
		if ti < 0 {
			return nil // a track the movie does not have
		}
		t := d.m.tracks[ti]
		if !t.off {
			d.trafs = append(d.trafs, ti)
			d.untimed = d.untimed || tfdt == nil
		}
		base := pos
		if !first && flags&tfDefaultBaseMoof == 0 {
			base = prevEnd
		}
		first = false
		if flags&tfBaseOffset != 0 {
			base = int64(min(p.u64(), 1<<62))
		}
		def := t.trex
		if flags&tfDescription != 0 {
			def.entry = p.u32()
		}
		if flags&tfDuration != 0 {
			def.duration = p.u32()
		}
		if flags&tfSize != 0 {
			def.size = p.u32()
		}
		if flags&tfFlags != 0 {
			def.flags = p.u32()
		}
		if p.bad {
			return errf("short tfhd")
		}
		if tfdt != nil {
			p := buf{b: tfdt}
			v, _ := p.full()
			var t uint64
			if v == 1 {
				t = p.u64()
			} else {
				t = uint64(p.u32())
			}
			if !p.bad {
				dts[ti] = int64(min(t, math.MaxInt64))
			}
		}
		at := base
		for _, run := range truns {
			p := buf{b: run}
			_, flags := p.full()
			n := p.u32()
			if flags&trDataOffset != 0 {
				at = base + int64(int32(p.u32()))
			}
			firstFlags, hasFirst := uint32(0), flags&trFirstFlags != 0
			if hasFirst {
				firstFlags = p.u32()
			}
			if p.bad {
				return errf("short trun")
			}
			per := 4 * bits.OnesCount32(flags&(trDuration|trSize|trFlags|trCTO))
			if per == 0 {
				cost := uint64(max(def.size, 1))
				n = uint32(min(uint64(n), uint64(room)/cost))
				room -= int64(uint64(n) * cost)
			}
			switch {
			case uint64(n)+uint64(len(out)) > maxFragSamples:
				return errf("a fragment of more than %d samples", maxFragSamples)
			case per > 0 && uint64(n)*uint64(per) > uint64(len(p.b)):
				return errf("trun of %d samples in %d bytes", n, len(run))
			}
			out = slices.Grow(out, int(n)) // n is checked: once, not by steps
			for i := uint32(0); i < n; i++ {
				s := sample{t: t, off: at, size: def.size, dur: def.duration, dts: dts[ti], entry: def.entry}
				fl := def.flags
				if i == 0 && hasFirst {
					fl = firstFlags
				}
				if flags&trDuration != 0 {
					s.dur = p.u32()
				}
				if flags&trSize != 0 {
					s.size = p.u32()
				}
				if flags&trFlags != 0 {
					fl = p.u32()
				}
				if flags&trCTO != 0 {
					s.cto = int64(int32(p.u32()))
				}
				s.key = fl&nonSync == 0
				at += int64(s.size)
				dts[ti] = satAdd(dts[ti], int64(s.dur))
				if !t.off {
					out = append(out, s)
				}
			}
		}
		prevEnd = at
		return nil
	})
	if err != nil {
		return out, err
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].off < out[j].off })
	return out, nil
}

func (d *demuxer) trackIndex(id uint32) int {
	for i, t := range d.m.tracks {
		if uint32(t.info.ID) == id {
			return i
		}
	}
	return -1
}

// fragIndex is the seek index of a fragmented file. Its memory follows the
// boxes it was read from, whatever the number of tracks: a movie fragment
// box without a track of the movie has no entry, a track has a record only
// in the fragments with a traf of it, and a key frame is a sample, which
// takes four bytes of its movie fragment box or one of the media box that
// follows it.
type fragIndex struct {
	frags []fragEntry
	recs  []fragRec
	// keys are the times of the key frames of the seek track, fragment
	// after fragment.
	keys []time.Duration

	end     time.Duration // when the last of the samples ends
	untimed bool          // a fragment does not say its time
	whole   bool          // it goes to where it was asked to
}

// fragEntry is a fragment: where its movie fragment box starts, and its
// first record and key frame.
type fragEntry struct {
	pos       int64
	rec, keys int
}

// fragRec is a track in a fragment: its decode time before the fragment and
// after it, and when its first sample is shown (math.MaxInt64 for none).
type fragRec struct {
	ti         int
	dts, end   int64
	firstShown time.Duration
}

// recsOf is the records of fragment i.
func (x *fragIndex) recsOf(i int) []fragRec {
	end := len(x.recs)
	if i+1 < len(x.frags) {
		end = x.frags[i+1].rec
	}
	return x.recs[x.frags[i].rec:end]
}

// keysOf is the key frames of fragment i.
func (x *fragIndex) keysOf(i int) []time.Duration {
	end := len(x.keys)
	if i+1 < len(x.frags) {
		end = x.frags[i+1].keys
	}
	return x.keys[x.frags[i].keys:end]
}

// readIndex reads the movie fragment boxes from pos on once, skipping the
// media: those before to, or all if it is negative, and at most the limit.
func (d *demuxer) readIndex(pos, to int64, limit int) (x fragIndex, err error) {
	d.untimed = false
	nt := len(d.m.tracks)
	dts, prev := make([]int64, nt), make([]int64, nt)
	for i, t := range d.m.tracks {
		dts[i], prev[i] = t.tabDTS, t.tabDTS
	}
	first := make([]time.Duration, nt)
	seen := make([]int, nt) // the last fragment with the track, from 1
	var samples []sample
	for moofs := 0; ; {
		if pos < 0 || to >= 0 && pos >= to {
			x.whole = true
			break
		}
		if moofs == limit {
			break
		}
		if err := d.r.SeekTo(pos); err != nil {
			return x, err
		}
		h, err := readHeader(d.r)
		if err != nil {
			x.whole = err == io.EOF
			break
		}
		next := h.end()
		if h.typ == "moof" {
			moofs++
			b, err := d.r.Bytes(h.size-(h.data-h.pos), maxMoof)
			if err != nil {
				break
			}
			var room int64
			if next >= 0 {
				if m, err := readHeader(d.r); err == nil && m.typ == "mdat" {
					room, next = d.room(m), m.end()
				}
			}
			samples, err = d.parseMoof(b, h.pos, dts, samples[:0], room)
			if err != nil {
				break
			}
			e := fragEntry{pos: h.pos, rec: len(x.recs), keys: len(x.keys)}
			for _, ti := range d.trafs {
				if seen[ti] != moofs {
					seen[ti], first[ti] = moofs, math.MaxInt64
					x.recs = append(x.recs, fragRec{ti: ti})
				}
			}
			for _, s := range samples {
				pts := s.t.time(satAdd(s.dts, s.cto))
				first[s.t.idx] = min(first[s.t.idx], pts)
				x.end = max(x.end, time.Duration(satAdd(int64(pts), int64(cio.Time(int64(s.dur), 1, s.t.timescale)))))
				if s.t.idx == d.video && s.key {
					x.keys = append(x.keys, pts)
				}
			}
			for i := e.rec; i < len(x.recs); i++ {
				r := &x.recs[i]
				r.dts, r.end, r.firstShown = prev[r.ti], dts[r.ti], first[r.ti]
				prev[r.ti] = dts[r.ti]
			}
			if len(x.recs) > e.rec {
				x.frags = append(x.frags, e)
			}
		}
		pos = next
	}
	x.untimed = d.untimed
	return x, nil
}

// room is what the media box h, whose data the reader is at, holds for the
// samples of the fragment before it.
func (d *demuxer) room(h header) int64 {
	n := d.r.Remaining()
	if h.size >= 0 {
		n = min(n, h.size-(h.data-h.pos))
	}
	return n
}

// maxIndex bounds the movie fragment boxes the seek index reads.
const maxIndex = 1 << 20
