package mp4

import (
	"math"
	"math/bits"
	"sort"
	"time"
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
// file order. dts holds the decode time of the next sample of each track,
// for the fragments without a tfdt, and is moved past them.
func (d *demuxer) parseMoof(b []byte, pos int64, dts []int64, out []sample) ([]sample, error) {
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
		base := pos
		if !first && flags&tfDefaultBaseMoof == 0 {
			base = prevEnd
		}
		first = false
		if flags&tfBaseOffset != 0 {
			base = int64(min(p.u64(), 1<<62))
		}
		if flags&tfDescription != 0 {
			p.skip(4)
		}
		def := t.trex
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
			switch {
			case uint64(n)+uint64(len(out)) > maxFragSamples:
				return errf("a fragment of more than %d samples", maxFragSamples)
			case per > 0 && uint64(n)*uint64(per) > uint64(len(p.b)):
				return errf("trun of %d samples in %d bytes", n, len(run))
			case per == 0 && uint64(n) > uint64(d.r.Remaining())+uint64(d.r.Pos()):
				// Samples that take no byte of the box take a byte of the
				// file at least.
				return errf("trun of %d samples", n)
			}
			for i := uint32(0); i < n; i++ {
				s := sample{t: t, off: at, size: def.size, dur: def.duration, dts: dts[ti]}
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
				out = append(out, s)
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

// fragEntry is a fragment in the seek index.
type fragEntry struct {
	pos int64
	// dts is the decode time of each track before the fragment, first the
	// time its first sample is shown (math.MaxInt64 when it has none).
	dts   []int64
	first []time.Duration
	// keys are the times of the key frames of the seek track.
	keys []time.Duration
}

// buildIndex reads every movie fragment box once, skipping the media.
func (d *demuxer) buildIndex() error {
	dts := make([]int64, len(d.m.tracks))
	for i, t := range d.m.tracks {
		dts[i] = t.tabDTS
	}
	pos := d.fragStart
	var samples []sample
	for pos >= 0 && len(d.index) < maxIndex {
		if err := d.r.SeekTo(pos); err != nil {
			return err
		}
		h, err := readHeader(d.r)
		if err != nil {
			break
		}
		if h.typ == "moof" {
			b, err := d.r.Bytes(h.size-(h.data-h.pos), maxMoof)
			if err != nil {
				break
			}
			e := fragEntry{pos: h.pos, dts: append([]int64(nil), dts...), first: make([]time.Duration, len(dts))}
			samples, err = d.parseMoof(b, h.pos, dts, samples[:0])
			if err != nil {
				break
			}
			for i := range e.first {
				e.first[i] = math.MaxInt64
			}
			for _, s := range samples {
				ti := d.trackIndex(uint32(s.t.info.ID))
				pts := s.t.time(satAdd(s.dts, s.cto))
				e.first[ti] = min(e.first[ti], pts)
				if ti == d.video && s.key {
					e.keys = append(e.keys, pts)
				}
			}
			d.index = append(d.index, e)
		}
		if h.size < 0 {
			break
		}
		pos = h.end()
	}
	return nil
}

// maxIndex bounds the fragments the seek index holds.
const maxIndex = 1 << 20
