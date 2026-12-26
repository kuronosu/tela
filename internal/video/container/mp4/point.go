package mp4

import (
	"bytes"
	"encoding/binary"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/kuronosu/tela/internal/video/container/internal/cio"
	"github.com/kuronosu/tela/internal/video/media"
)

// What a fragmented file says about where its fragments are, so that a seek
// reads the ones around its time and not the boxes of them all: a segment
// index (sidx) before them, or the random access box (mfra) at the end.

// point is where the fragments from a time on start.
type point struct {
	at  time.Duration
	pos int64
}

// segments is a segment index, or the entries of a track in the random access
// box.
type segments struct {
	track  uint32
	points []point // the times before the edits; nil if they are of other indexes
	// Of a segment index: how long it says that the file lasts, and where what
	// it covers ends.
	duration time.Duration
	end      int64
}

// parseSidx reads a segment index whose box ends at anchor.
func parseSidx(b []byte, anchor int64) (x segments, ok bool) {
	p := buf{b: b}
	v, _ := p.full()
	x.track = p.u32()
	scale := uint64(p.u32())
	var at, first uint64
	if v == 0 {
		at, first = uint64(p.u32()), uint64(p.u32())
	} else {
		at, first = p.u64(), p.u64()
	}
	p.skip(2)
	n := int(p.u16())
	if p.bad || n*12 > len(p.b) {
		return x, false
	}
	time := func() time.Duration { return cio.Time(int64(min(at, math.MaxInt64)), 1, scale) }
	x.end = satAdd(anchor, int64(min(first, math.MaxInt64)))
	x.points = make([]point, 0, n)
	flat := true
	for range n {
		x.points = append(x.points, point{time(), x.end})
		size := p.u32()
		flat = flat && size>>31 == 0
		x.end = satAdd(x.end, int64(size&(1<<31-1)))
		at = min(at, math.MaxInt64) + uint64(p.u32())
		p.skip(4)
	}
	if !flat {
		x.points = nil
	}
	x.duration = time()
	return x, true
}

// covers reports whether a segment index is of the whole file and not of the
// next fragment only, as ffmpeg's -movflags dash writes one before each. What a
// source that cannot seek has after it is not known: there, one of a single
// part is not believed.
func (d *demuxer) covers(x *segments) bool {
	if !d.r.Seekable() {
		return len(x.points) != 1
	}
	if x.end >= d.r.Size() {
		return true
	}
	if d.r.SeekTo(x.end) != nil {
		return false
	}
	h, err := readHeader(d.r)
	return err != nil || !slices.Contains([]string{"sidx", "styp", "moof", "emsg", "prft"}, h.typ)
}

// readMfra reads the random access box, once.
func (d *demuxer) readMfra() {
	if d.mfraRead {
		return
	}
	d.mfraRead = true
	d.fragEnd = d.r.Size()
	if d.fragEnd-16 < d.fragStart || d.r.SeekTo(d.fragEnd-16) != nil {
		return
	}
	b, err := d.r.Bytes(16, 16)
	if err != nil || string(b[4:8]) != "mfro" {
		return
	}
	pos := d.fragEnd - int64(u32(b, 12))
	if pos < d.fragStart || d.r.SeekTo(pos) != nil {
		return
	}
	h, err := readHeader(d.r)
	if err != nil || h.typ != "mfra" || h.end() != d.fragEnd {
		return
	}
	if b, err = d.r.Bytes(h.end()-h.data, maxMoof); err != nil {
		return
	}
	d.fragEnd = pos
	_ = children(b, func(c box) error {
		if c.typ == "tfra" && len(d.mfra) < maxTracks {
			if x, ok := d.parseTfra(c.data); ok {
				d.mfra = append(d.mfra, x)
			}
		}
		return nil
	})
}

func (d *demuxer) parseTfra(b []byte) (x segments, ok bool) {
	p := buf{b: b}
	v, _ := p.full()
	x.track = p.u32()
	ti := d.trackIndex(x.track)
	sizes := p.u32()
	rest := int(sizes>>4&3 + sizes>>2&3 + sizes&3 + 3)
	n := uint64(p.u32())
	each := 8 + rest
	if v == 1 {
		each += 8
	}
	if p.bad || ti < 0 || n == 0 || n*uint64(each) > uint64(len(p.b)) {
		return x, false
	}
	for range n {
		var at, pos uint64
		if v == 1 {
			at, pos = p.u64(), p.u64()
		} else {
			at, pos = uint64(p.u32()), uint64(p.u32())
		}
		p.skip(rest)
		q := point{cio.Time(int64(min(at, math.MaxInt64)), 1, d.m.tracks[ti].timescale), int64(min(pos, math.MaxInt64))}
		if len(x.points) == 0 || x.points[len(x.points)-1].pos != q.pos {
			x.points = append(x.points, q)
		}
	}
	return x, true
}

// near reads the index of the fragments around t only. ok is false when the
// file does not say where they are, or what they are is not enough for a seek.
func (d *demuxer) near(t time.Duration) (x fragIndex, ok bool, err error) {
	if !d.pointsRead {
		d.pointsRead = true
		d.points = d.findPoints()
	}
	if len(d.points) == 0 {
		return x, false, nil
	}
	i := max(sort.Search(len(d.points), func(i int) bool { return d.points[i].at > t })-1, 0)
	// The one before has the sound at the start of the picture's.
	from, to := d.fragStart, d.fragEnd
	if i > 1 {
		from = d.points[i-1].pos
	}
	if i+1 < len(d.points) {
		to = d.points[i+1].pos
	}
	if x, err = d.readIndex(from, to, maxIndex); err != nil || x.untimed || len(x.frags) == 0 {
		return x, false, err
	}
	if i+1 < len(d.points) && x.end <= t {
		return x, false, nil // it is wrong
	}
	if i <= 1 {
		return x, true, nil
	}
	if d.video >= 0 {
		key, found := t, false
		for _, v := range x.keys {
			if k := d.m.tracks[d.video].time(v); k <= t && (!found || k > key) {
				key, found = k, true
			}
		}
		if !found {
			return x, false, nil
		}
		t = key
	}
	for ti, tr := range d.m.tracks {
		if tr.off || tr.info.Kind != media.KindVideo && tr.info.Kind != media.KindAudio {
			continue
		}
		if !slices.ContainsFunc(x.recs, func(r fragRec) bool { return r.ti == ti && r.firstShown <= t }) {
			return x, false, nil
		}
	}
	return x, true, nil
}

// findPoints returns the points of the track that seeks look for, or of
// another, in order.
func (d *demuxer) findPoints() []point {
	d.readMfra()
	for _, t := range d.m.tracks {
		if t.forward {
			return nil // they are before the edits
		}
	}
	id := uint32(0)
	for i, t := range d.m.tracks {
		if i == d.video || d.video < 0 && !t.off && t.info.Kind == media.KindAudio {
			id = uint32(t.info.ID)
			break
		}
	}
	var best *segments
	for _, list := range [][]segments{d.sidx, d.mfra} {
		for i := range list {
			if x := &list[i]; len(x.points) > 0 && (best == nil || x.track == id && best.track != id) {
				best = x
			}
		}
	}
	if best == nil {
		return nil
	}
	var shift time.Duration
	if ti := d.trackIndex(best.track); ti >= 0 {
		shift = d.m.tracks[ti].time(0)
	}
	out := best.points
	for i := range out {
		out[i].at = time.Duration(satAdd(int64(out[i].at), int64(shift)))
		if i > 0 && (out[i].at < out[i-1].at || out[i].pos <= out[i-1].pos) {
			return nil
		}
	}
	return out
}

const (
	// maxTail is how much of the end of a file is searched for its last fragment: some
	// seconds of 4K. The parts are of tailStep at first and double, so that it takes 8
	// reads at most, and as much as twice that fragment.
	maxTail  = 16 << 20
	tailStep = 64 << 10
)

// lastEnd is when the last fragments end, 0 if it takes much to know: it reads
// the last ones that the random access box tells of, or the ones in the last
// part of the file.
func (d *demuxer) lastEnd() time.Duration {
	d.readMfra()
	last := int64(-1)
	for _, x := range d.mfra {
		last = max(last, x.points[len(x.points)-1].pos)
	}
	if last >= d.fragStart {
		// It tells of those with key frames, and others may follow.
		if x, err := d.readIndex(last, d.fragEnd, 64); err == nil && x.whole && !x.untimed && x.end > 0 {
			return x.end
		}
	}
	end := d.fragEnd
	for size := int64(tailStep); end > d.fragStart; size *= 2 {
		from := max(end-size, d.fragEnd-maxTail, d.fragStart)
		if d.r.SeekTo(from) != nil {
			return 0
		}
		b, err := d.r.Bytes(end-from, maxTail)
		if err != nil {
			return 0
		}
		for at := 0; ; {
			i := bytes.Index(b[at:], []byte("moof"))
			if i < 0 || at+i+12 > len(b) {
				break
			}
			at += i + 4
			if at < 8 || string(b[at+4:at+8]) != "mfhd" || binary.BigEndian.Uint32(b[at-8:]) < 24 {
				continue
			}
			x, err := d.readIndex(from+int64(at-8), d.fragEnd, maxIndex)
			if err == nil && x.whole && !x.untimed && x.end > 0 {
				return x.end
			}
			return 0
		}
		if from == d.fragStart || from == d.fragEnd-maxTail {
			break
		}
		end = from + 16 // a header may be on both sides
	}
	return 0
}
