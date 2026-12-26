package mp4

import (
	"bytes"
	"fmt"
	"math"
	"time"

	"github.com/kuronosu/tela/internal/video/container/internal/cio"
	"github.com/kuronosu/tela/internal/video/media"
)

const (
	// maxEdits bounds the edits of a track, each of which walks its tables.
	maxEdits = 1 << 8
	// maxEntries bounds the sample entries of a track.
	maxEntries = 1 << 8
)

// edit is a part of the media, from a tick up to another, and when it is shown.
type edit struct {
	at       time.Duration
	from, to int64
	key      int64 // the sample to read it from, and 1, once it is known (first)
}

// time is when an edit shows a tick.
func (e *edit) time(v int64, timescale uint64) time.Duration {
	return time.Duration(satAdd(int64(cio.Time(satAdd(v, -e.from), 1, timescale)), int64(e.at)))
}

// readEdits reads the edit list. The empty edits before a real one delay it.
// The length of all of them is the track's, as ffmpeg reads it: an Opus
// track's pre-skip is not part of it. A fragmented file has those that go forward in
// the media (track.forward), and goes on to its end after one alone, whose length
// may be that of the samples of the movie box.
func (t *track) readEdits(b []byte, m *movie) error {
	p := buf{b: b}
	v, _ := p.full()
	n := p.u32()
	var at time.Duration
	for i := uint32(0); i < n && !p.bad; i++ {
		var dur uint64
		var mt int64
		if v == 1 {
			dur, mt = p.u64(), int64(p.u64())
		} else {
			dur, mt = uint64(p.u32()), int64(int32(p.u32()))
		}
		p.skip(4) // media rate
		if p.bad {
			break
		}
		length := cio.Time(int64(min(dur, math.MaxInt64)), 1, m.timescale)
		if mt == -1 {
			at = time.Duration(satAdd(int64(at), int64(length)))
			continue
		}
		e := edit{at: at, from: max(mt, 0), to: math.MaxInt64}
		before := t.info.Duration
		if dur > 0 {
			e.to = satAdd(e.from, cio.Ticks(length, 1, t.timescale))
			at = time.Duration(satAdd(int64(at), int64(length)))
			t.info.Duration = at
		} else if t.info.Duration > 0 {
			t.info.Duration = max(t.info.Duration-cio.Time(e.from, 1, t.timescale), 0)
			if len(t.edits) > 0 {
				t.info.Duration = time.Duration(satAdd(int64(t.info.Duration), int64(at)))
			}
		}
		t.edits = append(t.edits, e)
		if n := len(t.edits); m.frag && n > 1 && t.back(n-1) {
			t.edits = t.edits[:n-1]
			t.info.Duration = before
			break
		}
		if dur == 0 {
			break // to the end of the media
		}
		if len(t.edits) > maxEdits {
			return fmt.Errorf("mp4: track %d has more than %d edits: %w", t.info.ID, maxEdits, media.ErrUnsupported)
		}
	}
	if len(t.edits) == 0 {
		t.empty = at
		return nil
	}
	t.use(0)
	if len(t.edits) == 1 {
		t.edits = nil // it is all in empty and mediaTime
	}
	t.forward = m.frag && t.edits != nil
	return nil
}

// showing is the edit that shows the media at a tick, or the one after it if none does;
// len(t.edits) after the last.
func (t *track) showing(v int64) int {
	i := 0
	for i < len(t.edits) && v >= t.edits[i].to {
		i++
	}
	return i
}

// reached is when a tick is shown, or else the edit after it starts; math.MaxInt64
// after the last.
func (t *track) reached(v int64) time.Duration {
	if !t.forward {
		return t.time(v)
	}
	i := t.showing(v)
	if i == len(t.edits) {
		return math.MaxInt64
	}
	e := &t.edits[i]
	if i > 0 && v < e.from {
		return e.at
	}
	return e.time(v, t.timescale)
}

// ends is when a sample shown at a time ends, or its edit if it does before.
func (t *track) ends(v int64, dur uint32) time.Duration {
	end := time.Duration(satAdd(int64(t.reached(v)), int64(cio.Time(int64(dur), 1, t.timescale))))
	if !t.forward {
		return end
	}
	i := t.showing(v)
	if i == len(t.edits) || i > 0 && satAdd(v, int64(dur)) <= t.edits[i].from {
		return 0
	}
	return min(end, t.edits[i].time(t.edits[i].to, t.timescale))
}

// forwardTime is when a sample of a fragmented file with several edits is shown:
// media.Hidden for a frame that none shows, and wanted false for one that nothing after
// it needs. The sound before an edit has the times before it, as in shown.
func (t *track) forwardTime(s sample) (at time.Duration, wanted bool) {
	v := satAdd(s.dts, s.cto)
	i := t.showing(v)
	if i == len(t.edits) {
		return media.Hidden, t.info.Kind == media.KindVideo && satAdd(s.dts, -t.early) < t.edits[i-1].to
	}
	e := &t.edits[i]
	switch end := satAdd(v, int64(s.dur)); {
	case i == 0 || v >= e.from:
	case t.info.Kind != media.KindVideo:
		return e.time(v, t.timescale), cio.Time(satAdd(e.from, -end), 1, t.timescale) < preroll
	case end <= e.from:
		return media.Hidden, true
	default:
		return e.at, true // the frame of its start
	}
	return e.time(v, t.timescale), true
}

// use makes the times of the track those of an edit.
func (t *track) use(i int) {
	t.edit, t.part = i, i
	t.empty, t.mediaTime = t.edits[i].at, t.edits[i].from
}

// seekEdit goes to the edit that shows the time d, or to the one before the
// gap where d is, and returns d within it.
func (t *track) seekEdit(d time.Duration) time.Duration {
	if t.edits == nil {
		return d
	}
	i := 0
	for i+1 < len(t.edits) && t.edits[i+1].at <= d {
		i++
	}
	t.use(i)
	return min(d, t.time(t.edits[i].to)-1)
}

// preroll is how much sound is read before an edit: 80 ms are what Opus asks
// for, the longest.
const preroll = 100 * time.Millisecond

// more reports whether the tables have another sample to read, going on to the
// next edit at the end of one.
func (t *track) more() bool {
	for {
		c := &t.cur
		if c.done || c.sample >= t.n || c.chunk >= t.nchunks {
			c.done = true
			return false
		}
		if t.edits == nil || t.forward || satAdd(c.dts, -t.early) < t.edits[t.edit].to {
			return true
		}
		if t.edit+1 == len(t.edits) {
			c.done = true
			return false
		}
		part, k := t.part, t.first(t.edit+1)
		t.use(t.edit + 1)
		if k > c.sample || t.back(t.edit) {
			t.cur = t.seekSample(k)
		} else {
			t.part = part
		}
	}
}

// first is the sample to read an edit from.
func (t *track) first(i int) uint32 {
	e := &t.edits[i]
	if e.key == 0 {
		edit, part := t.edit, t.part
		t.use(i)
		var k uint32
		if t.info.Kind == media.KindVideo {
			k, _, _ = t.keyAt(e.at)
		} else {
			k = t.sampleAt(e.at - preroll)
		}
		e.key = int64(k) + 1
		t.use(edit)
		t.part = part
	}
	return uint32(e.key - 1)
}

// back reports whether an edit goes back in the media from the one before it. What was
// read is decoded, and is not read again unless it does: by more than the rounding of the
// times of the movie, which are coarser than the track's.
func (t *track) back(i int) bool {
	return t.edits[i].from < t.edits[i-1].to-int64(t.timescale/10)
}

// shown is when the sample that was read last is shown: media.Hidden for a frame that no
// edit shows. The sound before an edit has the times before it, which played.
func (t *track) shown(s sample) time.Duration {
	v := satAdd(s.dts, s.cto)
	if t.forward {
		at, _ := t.forwardTime(s)
		return at
	}
	if t.edits == nil || t.info.Kind != media.KindVideo {
		return t.time(v)
	}
	// A frame that is decoded before the end of an edit may be of the next one, if the
	// samples go on into it.
	i := t.edit
	for v >= t.edits[i].to && i+1 < len(t.edits) && !t.back(i+1) && t.first(i+1) < t.cur.sample {
		i++
	}
	switch e := &t.edits[i]; {
	case v >= e.to, i > 0 && satAdd(v, int64(s.dur)) <= e.from:
		return media.Hidden
	case i > 0 && v < e.from:
		return e.at // the frame of its start
	default:
		return e.time(v, t.timescale)
	}
}

// decoded is when a sample of a tick is decoded: without the edits of a fragmented file
// but the first.
func (t *track) decoded(v int64) time.Duration {
	if t.forward {
		return t.edits[0].time(v, t.timescale)
	}
	return t.time(v)
}

// place is where the frame of a tick goes among the others (media.Packet).
func (t *track) place(v int64) time.Duration {
	switch {
	case t.edits == nil:
		return t.time(v)
	case t.forward: // nothing jumps
		return t.edits[0].time(v, t.timescale)
	}
	return t.edits[t.part].time(v, t.timescale)
}

// entry is a sample entry other than the one that the track tells of.
type entry struct {
	config *media.Track // of media.Packet, for one that that one's decoder does not take
	// headers go before each key frame: the ones of AV1, which may not be in it.
	headers []byte
}

// readEntries reads the sample entries of a track, the children of its stsd,
// for the one that its first sample has.
func (t *track) readEntries(b []byte) {
	var all []box
	_ = children(b, func(c box) error {
		if len(all) < maxEntries {
			all = append(all, c)
		}
		return nil
	})
	if len(all) == 0 {
		return
	}
	first := t.trex.entry
	if t.n > 0 && len(t.stsc) >= 12 {
		first = u32(t.stsc, 8)
	}
	if first == 0 || uint64(first) > uint64(len(all)) {
		first = 1
	}
	kind := t.info.Kind
	t.readEntry(all[first-1])
	for i, c := range all {
		if i == int(first-1) {
			continue
		}
		o := track{info: media.Track{ID: t.info.ID, Kind: kind, Turn: t.info.Turn}}
		o.readEntry(c)
		if e := t.follow(&o.info); e.config != nil || e.headers != nil {
			if t.others == nil {
				t.others = map[uint32]entry{}
			}
			t.others[uint32(i+1)] = e
		}
	}
}

// follow says how samples of another entry go on after those of the track's.
// VP8 and VP9 say in each key frame all that changes.
func (t *track) follow(o *media.Track) (e entry) {
	if t.info.Codec == media.CodecUnknown {
		return e // nobody decodes it
	}
	was, is := t.info.CodecPrivate, o.CodecPrivate
	same := o.Codec == t.info.Codec && o.CodecName == t.info.CodecName
	if same && !bytes.Equal(was, is) {
		switch o.Codec {
		case media.VP8, media.VP9:
		case media.AV1:
			if len(is) > 4 {
				e.headers = is[4:]
			}
		case media.Opus: // but the pre-skip and the rate of the source
			same = len(was) > 10 && len(is) > 10 && was[1] == is[1] && bytes.Equal(was[8:], is[8:])
		default:
			same = false
		}
	}
	if !same {
		e.config = o
	}
	return e
}
