// Package mp4 reads ISO base media files (ISO/IEC 14496-12): MP4 and the
// QuickTime files that share its boxes, progressive or fragmented
// (ADR-341).
//
// # Progressive files
//
// The movie box (moov) holds the sample tables of every track: their
// sizes (stsz, stz2), chunks (stsc, stco, co64), decode times (stts),
// composition offsets (ctts, both versions) and key frames (stss). The
// tables stay as the raw bytes of their boxes and a cursor per track walks
// them, so a file of millions of samples costs no memory per sample. The
// packets of all tracks come in the order of their offsets in the file, or
// only those of the tracks that are selected ([media.Selector]).
// From a source that cannot seek, the media (mdat) that comes before the movie
// box is kept in memory, up to [maxLate].
//
// # Fragmented files
//
// A file with mvex has movie fragments (moof, traf, tfhd, tfdt, trun)
// after the movie box, which may hold samples of its own (ffmpeg's
// frag_keyframe writes the first fragment there). They are read as they
// come. A Seek reads the boxes of the fragments around its time, where a
// segment index (sidx) or the random access box at the end (mfra) says that
// they are, if what it finds there is enough. Otherwise the first Seek reads
// every fragment box once, skipping the media between them, and keeps where
// each starts and its key frames.
//
// The duration of one that does not state it, or states that of the samples of
// its movie box only, is that of its segment index, if this is of the whole
// file, or else, in a source that can seek, the end of the last fragments:
// those that the random access box tells of, or that start in the last
// [maxTail] bytes.
//
// # Times
//
// The edit list moves a track: its leading empty edits delay it, and the
// media time of its first edit is its start (ffmpeg's Opus tracks start at
// their pre-skip, so their first packets have a negative time). The others
// follow it, with their gaps, also back in the media in a progressive file; in
// a fragmented one, those up to the first that goes back. An edit that starts
// after a key frame needs the frames from it on, which have the time
// [media.Hidden]. The rate of an edit is ignored. A video track's frame rate
// is that of its samples when all but the last last as long (or of trex's
// default); MP4 does not state it.
//
// # Tracks and tags
//
// The sample entry of the first sample of a track names its codec. A sample of
// another entry goes on with it if a decoder of the first one can take it, and
// has its own [media.Packet.Config] if not: another codec, or another configuration
// of one that does not give it with its key frames. VP8, VP9, AV1, H.264 and H.265 give
// their configuration box (vpcC, av1C, avcC, hvcC) as CodecPrivate, Opus its
// dOps (and PreSkip), AAC the AudioSpecificConfig of its esds, and Vorbis,
// which ffmpeg writes in an mp4a entry, the headers there. Others are listed by
// name (AC-3...). The display size is the track header's, or the pixel aspect
// ratio's (pasp). The tags are
// the iTunes-style list of udta/meta/ilst, under ffmpeg's names.
//
// # Hostile input
//
// Every size is checked against the box that holds it and what is left of
// the file before anything is allocated; boxes are read whole only up to
// [maxMoov] and [maxMoof], a packet up to cio.MaxPacket, a fragment's
// samples up to [maxFragSamples]. A sample of a fragment takes four bytes
// of its movie fragment box, or one of the media box that follows it when
// its run gives nothing per sample, so the packets of the fragments and the
// seek index grow with the file, not with what its counts claim. The samples of
// the tables may overlap in the file, so all of them may come to more than it:
// that costs the time of who plays it and no memory, since each packet is
// smaller than the file and is read when it is asked for. Boxes are
// walked to a fixed depth, never recursively.
package mp4

import (
	"io"
	"math"
	"slices"
	"time"

	"github.com/kuronosu/tela/internal/video/container/internal/cio"
	"github.com/kuronosu/tela/internal/video/media"
)

type demuxer struct {
	r         *cio.Reader
	seekable  bool // the source is; r is too if it reads what late keeps
	m         *movie
	video     int // the track that seeks find key frames in, -1 for none
	fragStart int64

	// The fragments: the next top-level box to read (-1: none), a box
	// header read ahead, and the samples of the current fragment.
	fragPos int64
	ahead   *header
	frag    []sample
	next    int
	dts     []int64 // per track, for fragments without tfdt

	trafs   []int // the tracks of the last fragment parsed
	untimed bool  // a fragment had no tfdt, since it was set

	filter cio.Filter
	// The packets the filter let through, from queue[head]; the array is
	// kept, so that a fragment's packets do not allocate one each.
	queue   []media.Packet
	head    int
	index   fragIndex
	indexed bool // it is of all the fragments
	closed  bool

	// Where the fragments are, as the file says: its segment indexes, the
	// random access box, and the points that seeks take from them. fragEnd is
	// where the fragments end, known once mfraRead.
	sidx, mfra           []segments
	fragEnd              int64
	mfraRead, pointsRead bool
	points               []point
}

// Open reads the boxes of an ISO base media file up to its movie box.
func Open(src media.Source) (media.Demuxer, error) {
	r := cio.NewReader(src)
	d := &demuxer{r: r, video: -1, fragPos: -1, seekable: r.Seekable()}
	var kept *late
	for d.m == nil {
		h, err := readHeader(r)
		if err != nil {
			if err == io.EOF {
				return nil, errf("no movie box")
			}
			return nil, err
		}
		switch h.typ {
		case "moov":
			n := h.size - (h.data - h.pos)
			if h.size < 0 {
				n = r.Remaining()
			}
			b, err := r.Bytes(n, maxMoov)
			if err != nil {
				if cio.ErrTruncated(err) {
					return nil, errf("the movie box is cut")
				}
				return nil, err
			}
			if kept != nil {
				r = kept.reader(r.Pos())
				d.r = r
			}
			if d.m, err = parseMoov(b, r.Size()); err != nil {
				return nil, err
			}
			if kept != nil && d.m.frag {
				return nil, errLate // the fragments are in the source
			}
			d.fragStart = r.Pos()
		case "moof":
			return nil, errf("a fragment before the movie box")
		case "mdat":
			if !r.Seekable() && h.size >= 0 {
				if kept == nil {
					kept = &late{}
				}
				if err := kept.add(r, h); err != nil {
					if cio.ErrTruncated(err) {
						return nil, errf("no movie box")
					}
					return nil, err
				}
				continue
			}
			fallthrough
		default:
			if h.size < 0 {
				return nil, errf("no movie box")
			}
			if err := r.SeekTo(h.end()); err != nil {
				if cio.ErrTruncated(err) {
					return nil, errf("no movie box")
				}
				return nil, err
			}
		}
	}
	d.dts = make([]int64, len(d.m.tracks))
	tables := false
	for i, t := range d.m.tracks {
		d.dts[i] = t.tabDTS
		tables = tables || t.n > 0
	}
	d.pickVideo()
	if d.m.frag {
		if err := d.afterMoov(tables); err != nil {
			return nil, err
		}
		if err := d.findDuration(tables); err != nil {
			return nil, err
		}
	}
	return d, nil
}

// findDuration completes what the movie box of a fragmented file says of its
// duration, which may be nothing, or that of its own samples only.
func (d *demuxer) findDuration(tables bool) error {
	if tables {
		for _, t := range d.m.tracks {
			t.info.Duration = 0
		}
	}
	if d.m.duration > 0 && (d.m.mehd || !tables) {
		return nil
	}
	back := d.r.Pos()
	d.sidx = slices.DeleteFunc(d.sidx, func(x segments) bool { return !d.covers(&x) })
	var end time.Duration
	for _, x := range d.sidx {
		end = max(end, x.duration)
	}
	if d.r.Seekable() {
		if end == 0 {
			end = d.lastEnd()
		}
		if err := d.r.SeekTo(back); err != nil {
			return err
		}
		if end == 0 {
			return nil // without fragments, it is as the movie box says
		}
	}
	for _, t := range d.m.tracks {
		if t.forward {
			last := &t.edits[len(t.edits)-1]
			if last.to < math.MaxInt64 {
				end = max(end, last.time(last.to, t.timescale))
			}
		}
	}
	d.m.duration = end
	return nil
}

// pickVideo sets the track that seeks find key frames in.
func (d *demuxer) pickVideo() {
	d.video = -1
	for i, t := range d.m.tracks {
		if !t.off && t.info.Kind == media.KindVideo && (d.video < 0 ||
			d.m.tracks[d.video].info.Codec == media.CodecUnknown && t.info.Codec != media.CodecUnknown) {
			d.video = i
		}
	}
}

// Select implements media.Selector.
func (d *demuxer) Select(ids ...int) {
	for _, t := range d.m.tracks {
		t.off = !slices.Contains(ids, t.info.ID)
	}
	d.pickVideo()
}

// afterMoov reads the boxes that follow the movie box of a fragmented
// file up to its first fragment: the segment indexes, and the media box of the
// movie's own samples, which fragments start after.
// The reader stays where the samples that follow are, so a source that
// cannot seek is read forward only.
func (d *demuxer) afterMoov(tables bool) error {
	d.fragPos = d.fragStart
	for range 16 {
		h, err := readHeader(d.r)
		if err != nil {
			d.fragPos = -1
			return nil
		}
		switch h.typ {
		case "sidx":
			if b, err := d.r.Bytes(h.size-(h.data-h.pos), 1<<20); err == nil {
				if x, ok := parseSidx(b, h.end()); ok {
					d.sidx = append(d.sidx, x)
				}
			}
		case "moof":
			d.ahead, d.fragPos = &h, h.pos
			return nil
		case "mdat":
			if tables {
				d.fragPos = h.end()
				if h.size < 0 {
					d.fragPos = -1
				}
				d.fragStart = max(d.fragPos, d.fragStart)
				return nil
			}
		}
		if h.size < 0 {
			d.fragPos = -1
			return nil
		}
		if err := d.r.SeekTo(h.end()); err != nil {
			d.fragPos = -1
			if cio.ErrTruncated(err) {
				return nil
			}
			return err
		}
		d.fragPos, d.fragStart = h.end(), h.end()
	}
	return nil
}

func (d *demuxer) Tracks() []media.Track {
	out := make([]media.Track, len(d.m.tracks))
	for i, t := range d.m.tracks {
		out[i] = t.info
		out[i].CodecPrivate = append([]byte(nil), t.info.CodecPrivate...)
	}
	return out
}

func (d *demuxer) Duration() time.Duration { return d.m.duration }

func (d *demuxer) Tags() map[string]string {
	out := make(map[string]string, len(d.m.tags))
	for k, v := range d.m.tags {
		out[k] = v
	}
	return out
}

// Close ends the demuxer; the source stays open.
func (d *demuxer) Close() error { d.closed = true; return nil }

// ReadPacket returns the next packet. The samples of the movie box come
// first, then those of the fragments. A file cut in a sample ends before
// it.
func (d *demuxer) ReadPacket() (media.Packet, error) {
	if d.closed {
		return media.Packet{}, io.ErrClosedPipe
	}
	for {
		if d.head < len(d.queue) {
			p := d.queue[d.head]
			d.queue[d.head] = media.Packet{}
			d.head++
			if d.head == len(d.queue) {
				d.queue, d.head = d.queue[:0], 0
			}
			return p, nil
		}
		if t := d.nextTable(); t != nil {
			s, _ := t.next()
			if !t.forward {
				return d.read(s)
			}
			if err := d.push(s); err != nil {
				return media.Packet{}, err
			}
			continue
		}
		if d.next < len(d.frag) {
			s := d.frag[d.next]
			d.next++
			if err := d.push(s); err != nil {
				return media.Packet{}, err
			}
			continue
		}
		if err := d.nextFragment(); err != nil {
			return media.Packet{}, err
		}
	}
}

// maxHeld is the most bytes of hidden frames that are kept until it is known whether they
// are needed.
const maxHeld = 32 << 20

// push reads a sample into the queue. Of a track with several edits, those that none
// needs are left out: of the frames, those before the last key frame that is hidden too.
func (d *demuxer) push(s sample) error {
	t := s.t
	if t.forward {
		t.early = max(t.early, -s.cto)
		if _, wanted := t.forwardTime(s); !wanted {
			return nil
		}
	}
	p, err := d.read(s)
	if err != nil {
		return err
	}
	if p.PTS == media.Hidden {
		if p.Key {
			t.held, t.heldSize = t.held[:0], 0
		}
		t.held = append(t.held, p)
		if t.heldSize += len(p.Data) + 100; t.heldSize < maxHeld {
			return nil
		}
	} else {
		t.held = append(t.held, p)
	}
	for _, p := range t.held {
		d.queue = d.filter.Push(d.queue, p)
	}
	clear(t.held)
	t.held, t.heldSize = t.held[:0], 0
	return nil
}

// nextTable is the track whose next table sample comes first in the file.
func (d *demuxer) nextTable() *track {
	var best *track
	for _, t := range d.m.tracks {
		if t.off || !t.more() {
			continue
		}
		if best == nil || t.cur.off < best.cur.off {
			best = t
		}
	}
	return best
}

func (d *demuxer) read(s sample) (media.Packet, error) {
	t := s.t
	e := t.others[s.entry]
	if int64(s.size) > cio.MaxPacket {
		return media.Packet{}, errf("a sample of %d bytes", s.size)
	}
	if err := d.r.SeekTo(s.off); err != nil {
		if cio.ErrTruncated(err) {
			return media.Packet{}, io.EOF
		}
		return media.Packet{}, err
	}
	data, err := d.r.Bytes(int64(s.size), cio.MaxPacket)
	if err != nil {
		if cio.ErrTruncated(err) {
			return media.Packet{}, io.EOF
		}
		return media.Packet{}, err
	}
	if s.key && e.headers != nil {
		data = append(e.headers[:len(e.headers):len(e.headers)], data...)
	}
	return media.Packet{
		Track:    t.info.ID,
		PTS:      t.shown(s),
		DTS:      t.decoded(s.dts),
		Place:    t.place(satAdd(s.dts, s.cto)),
		Duration: cio.Time(int64(s.dur), 1, t.timescale),
		Key:      s.key,
		Data:     data,
		Config:   e.config,
	}, nil
}

// nextFragment reads top-level boxes up to the next movie fragment, and
// its samples. io.EOF after the last.
func (d *demuxer) nextFragment() error {
	for {
		if d.fragPos < 0 {
			return io.EOF
		}
		var h header
		if d.ahead != nil {
			// The reader has moved since the header was read (to the samples
			// of the movie box or of the fragment before): back to its data.
			// A source that cannot seek has not, or cannot read the file.
			h, d.ahead = *d.ahead, nil
			if err := d.r.SeekTo(h.data); err != nil {
				if cio.ErrTruncated(err) {
					return io.EOF
				}
				return err
			}
		} else {
			if err := d.r.SeekTo(d.fragPos); err != nil {
				if cio.ErrTruncated(err) {
					return io.EOF
				}
				return err
			}
			var err error
			if h, err = readHeader(d.r); err != nil {
				return err
			}
		}
		if h.size < 0 {
			d.fragPos = -1
		} else {
			d.fragPos = h.end()
		}
		if h.typ != "moof" {
			continue
		}
		b, err := d.r.Bytes(h.size-(h.data-h.pos), maxMoof)
		if err != nil {
			if cio.ErrTruncated(err) {
				return io.EOF
			}
			return err
		}
		// The media box that follows is skipped once its samples are read,
		// so that the next fragment is found without seeking back.
		var room int64
		if d.fragPos >= 0 {
			if mdat, err := readHeader(d.r); err == nil && mdat.typ == "mdat" {
				room, d.fragPos = d.room(mdat), mdat.end()
			} else if err == nil {
				d.ahead = &mdat
			}
		}
		if d.frag, err = d.parseMoof(b, h.pos, d.dts, d.frag[:0], room); err != nil {
			return err
		}
		d.next = 0
		return nil
	}
}

// Seek positions the tracks at the last key frame of the video track at or
// before t (at t without video).
func (d *demuxer) Seek(t time.Duration) (time.Duration, error) {
	if d.closed {
		return 0, io.ErrClosedPipe
	}
	if !d.seekable {
		return 0, media.ErrNoSeek
	}
	t = max(t, 0)
	if d.m.frag && !d.indexed {
		x, ok, err := d.near(t)
		if err == nil && !ok {
			x, err = d.readIndex(d.fragStart, -1, maxIndex)
			d.indexed = err == nil
		}
		if err != nil {
			return 0, err
		}
		d.index = x
	}
	// The key frame in the tables and the one in the fragments. A video
	// track without any is sought as a file without video: at t, from the
	// packets that hold it.
	target, inTables, keyed := t, true, false
	var key time.Duration // the Place of the one in the fragments
	if d.video >= 0 {
		v := d.m.tracks[d.video]
		var tk, fk time.Duration
		var keyTick int64
		tOK, fOK, tAny, fAny := false, false, v.n > 0, false
		if tAny {
			_, tk, tOK = v.keyAt(v.seekEdit(t))
			if v.edit > 0 {
				tk = max(tk, v.empty) // the frames before the edit are hidden
			}
		}
		fk, keyTick, fOK, fAny = d.fragKey(t)
		key = v.place(keyTick)
		keyed = true
		switch {
		case tOK && fOK:
			target, inTables = max(tk, fk), tk > fk || tk == fk && !v.forward
		case tOK:
			target = tk
		case fOK:
			target, inTables = fk, false
		case tAny:
			target = tk
		case fAny:
			target, inTables = fk, false
		default:
			keyed = false
		}
	}
	if !keyed && len(d.index.frags) > 0 {
		first := time.Duration(math.MaxInt64)
		for _, r := range d.index.recsOf(0) {
			first = min(first, r.firstShown)
		}
		tables := false
		for _, tr := range d.m.tracks {
			tables = tables || tr.n > 0
		}
		inTables = tables && target < first
	}
	d.queue, d.head, d.frag, d.next, d.ahead = d.queue[:0], 0, d.frag[:0], 0, nil
	d.filter.Off()
	for _, tr := range d.m.tracks {
		tr.held, tr.heldSize = nil, 0
	}
	if inTables {
		for i, tr := range d.m.tracks {
			k := tr.sampleAt(tr.seekEdit(target))
			if target == 0 {
				k = 0 // with what comes before the start, which a codec needs
			}
			if i == d.video && keyed {
				k, _, _ = tr.keyAt(tr.seekEdit(t))
			}
			tr.cur = tr.seekSample(k)
		}
		for i, tr := range d.m.tracks {
			d.dts[i] = tr.tabDTS
		}
		d.fragPos = -1
		if d.m.frag {
			d.fragPos = d.fragStart
		}
		return target, nil
	}
	for _, tr := range d.m.tracks {
		tr.cur.done = true
	}
	// Each track from the last fragment it starts in at or before the
	// target (the first it has, without one), the video from that of its
	// key frame; the seek goes to the first of them.
	x := &d.index
	from := make([]int, len(d.m.tracks))
	stop := make([]bool, len(d.m.tracks))
	for i := range from {
		from[i] = -1
	}
	keyFrag := -1
	for i := range x.frags {
		for _, r := range x.recsOf(i) {
			if r.firstShown == math.MaxInt64 || stop[r.ti] {
				continue
			}
			if from[r.ti] < 0 || r.firstShown <= target {
				from[r.ti] = i
			}
			stop[r.ti] = r.firstShown > target
		}
		if keyed {
			for _, k := range x.keysOf(i) {
				if d.m.tracks[d.video].place(k) == key {
					keyFrag = i
				}
			}
		}
	}
	if keyFrag >= 0 {
		from[d.video] = keyFrag
	}
	start := -1
	for _, e := range from {
		if e >= 0 && (start < 0 || e < start) {
			start = e
		}
	}
	if start < 0 {
		d.fragPos = -1
		return target, nil
	}
	d.fragPos = x.frags[start].pos
	// The decode times before the fragment, for those without tfdt.
	for i, tr := range d.m.tracks {
		d.dts[i] = tr.tabDTS
	}
	for _, r := range x.recs[:x.frags[start].rec] {
		d.dts[r.ti] = r.end
	}
	for _, r := range x.recsOf(start) {
		d.dts[r.ti] = r.dts
	}
	vid := -1
	if keyed {
		vid = d.m.tracks[d.video].info.ID
	}
	d.filter.Reset(target, key, vid)
	return target, nil
}

// fragKey is the last key frame of the fragments at or before t, or the
// first one (ok false), and its tick; exists is whether there is one.
func (d *demuxer) fragKey(t time.Duration) (at time.Duration, tick int64, ok, exists bool) {
	first, firstTick := time.Duration(math.MaxInt64), int64(0)
	for _, v := range d.index.keys {
		k := d.m.tracks[d.video].reached(v)
		if !exists || k < first {
			first, firstTick = k, v
		}
		exists = true
		// Several start an edit if they are before it: the last one does.
		if k <= t && (!ok || k > at || k == at && v > tick) {
			at, tick, ok = k, v, true
		}
	}
	if !ok && exists {
		at, tick = first, firstTick
	}
	return at, tick, ok, exists
}
