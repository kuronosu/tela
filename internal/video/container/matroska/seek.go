package matroska

import (
	"encoding/binary"
	"io"
	"math"
	"time"

	"github.com/kuronosu/tela/internal/video/container/internal/cio"
	"github.com/kuronosu/tela/internal/video/media"
)

// Seek positions at the Cluster of the last key frame of the video track at
// or before t (of t without video), and drops what precedes it.
func (d *demuxer) Seek(t time.Duration) (time.Duration, error) {
	if d.closed {
		return 0, io.ErrClosedPipe
	}
	if !d.r.Seekable() {
		return 0, media.ErrNoSeek
	}
	t = max(t, 0)
	d.reset()
	if d.first < 0 {
		return 0, nil
	}
	cand := d.candidates()
	target, start := t, d.first
	vid := -1
	if d.video != nil {
		vid = d.video.info.ID
		i := cand.Last(t)
		found := false
		// Each step back scans up to where the one before started, and
		// goes twice as far back as the one before: a key frame n
		// candidates back costs the block headers of at most 2n of them,
		// in log2(n) scans, wherever it is in the file.
		end := int64(-1)
		for step := 1; ; step *= 2 {
			from := d.first
			if i >= 0 {
				from = cand.Pos[i]
			}
			at, pos, ok, err := d.scanKeys(from, end, t, false)
			if err != nil {
				return 0, err
			}
			if ok {
				target, start, found = at, pos, true
				break
			}
			if i < 0 || from <= d.first {
				break
			}
			end = from
			i -= step
		}
		if !found {
			// None at or before t: the first key frame.
			at, pos, ok, err := d.scanKeys(d.first, -1, t, true)
			if err != nil {
				return 0, err
			}
			if ok {
				target, start = at, pos
			} else {
				vid = -1
			}
		}
	} else if i := cand.Last(t); i >= 0 {
		start = cand.Pos[i]
	}
	d.reset()
	if err := d.r.SeekTo(start); err != nil {
		return 0, err
	}
	d.filter.Reset(target, target, vid)
	return target, nil
}

func (d *demuxer) reset() {
	d.inCluster, d.clusterTime, d.clusterEnd = false, 0, -1
	d.queue = d.queue[:0]
	d.filter.Off()
}

// candidates is where seeks start from: the clusters of the cue points of
// the seek track, or every cluster when there are no Cues.
func (d *demuxer) candidates() *cio.Index {
	if !d.cuesRead {
		d.cuesRead = true
		d.readCues()
	}
	if len(d.cues.Pos) > 0 {
		return &d.cues
	}
	if !d.scanned {
		d.scanned = true
		d.scanClusters()
	}
	return &d.clusters
}

// readCues reads the cue points of the seek track: the video, or else the
// first track that has any.
func (d *demuxer) readCues() {
	if d.cuesPos < 0 || d.r.SeekTo(d.cuesPos) != nil {
		return
	}
	h, err := readHeader(d.r)
	if err != nil || h.id != idCues || h.size < 0 {
		return
	}
	b, err := d.r.Bytes(h.size, maxCues)
	if err != nil {
		return
	}
	want := uint64(0)
	if d.video != nil {
		want = uint64(d.video.info.ID)
	}
	_ = children(b, func(e elem) error {
		if e.id != idCuePoint {
			return nil
		}
		var at uint64
		_ = children(e.data, func(c elem) error {
			switch c.id {
			case idCueTime:
				at = uintOf(c.data)
			case idCuePos:
				var tr, pos uint64
				hasPos := false
				_ = children(c.data, func(p elem) error {
					switch p.id {
					case idCueTrack:
						tr = uintOf(p.data)
					case idCueCluster:
						pos, hasPos = uintOf(p.data), true
					}
					return nil
				})
				if want == 0 && d.byNum[tr] != nil {
					want = tr
				}
				if tr == want && hasPos && pos < 1<<56 && at < math.MaxInt64/4 {
					d.cues.Add(d.segStart+int64(pos), cio.Time(int64(at), d.scale, 1e9))
				}
			}
			return nil
		})
		return nil
	})
}

// scanClusters reads the header and Timestamp of every cluster, seeking
// over their content when they say their size.
func (d *demuxer) scanClusters() {
	pos := d.first
	for d.segEnd < 0 || pos < d.segEnd {
		if d.r.SeekTo(pos) != nil {
			return
		}
		h, err := readHeader(d.r)
		if err == nil && h.id != idCluster && h.size >= 0 && (level1(h.id) || h.id == idVoid || h.id == idCRC32) {
			pos = h.end()
			continue
		}
		if err != nil || h.id != idCluster {
			if d.resync(media.ErrFormat) != nil {
				return
			}
			pos = d.r.Pos()
			continue
		}
		var at int64
		for range 8 {
			c, err := readHeader(d.r)
			if err != nil || c.size < 0 || c.id == idCluster || level1(c.id) {
				break
			}
			if c.id == idTimestamp {
				if b, err := d.r.Bytes(c.size, 8); err == nil {
					at = int64(min(uintOf(b), math.MaxInt64/4))
				}
				break
			}
			if d.r.SeekTo(c.end()) != nil {
				break
			}
		}
		d.clusters.Add(h.pos, cio.Time(at, d.scale, 1e9))
		if h.size >= 0 {
			pos = h.end()
			continue
		}
		// A cluster of unknown size ends at the next level-1 element.
		if d.r.SeekTo(h.data) != nil {
			return
		}
		for {
			c, err := readHeader(d.r)
			if err != nil || c.size < 0 && !level1(c.id) || !level1(c.id) && d.past(c) {
				if d.resync(media.ErrFormat) != nil {
					return
				}
				pos = d.r.Pos()
				break
			}
			if level1(c.id) || c.id == idEBML || c.id == idSegment {
				pos = c.pos
				break
			}
			if d.r.SeekTo(c.end()) != nil {
				return
			}
		}
		if pos == h.pos {
			return
		}
	}
}

// scanKeys reads the headers of the blocks from the cluster at pos on, up
// to the cluster at end (-1: no end), not their data, and returns the last
// key frame of the video track at or before t and its cluster; with first,
// the first key frame there is.
func (d *demuxer) scanKeys(pos, end int64, t time.Duration, first bool) (time.Duration, int64, bool, error) {
	d.reset()
	if err := d.r.SeekTo(pos); err != nil {
		return 0, 0, false, err
	}
	var at time.Duration
	var atPos int64
	found := false
	want := uint64(d.video.info.ID)
	for {
		h, err := d.next()
		if err != nil || end >= 0 && d.clusterPos >= end {
			break
		}
		var b blockHead
		ok := false
		switch h.id {
		case idSimpleBlock:
			b, ok = d.blockHeader(h.size)
		case idBlockGroup:
			b, ok = d.groupHeader(h)
		}
		if ok && b.num == want {
			if first && b.key {
				return b.at, d.clusterPos, true, nil
			}
			if !first && b.at > t {
				break
			}
			if b.key {
				at, atPos, found = b.at, d.clusterPos, true
			}
		}
		if err := d.r.SeekTo(h.end()); err != nil {
			break
		}
	}
	return at, atPos, found, nil
}

// blockHead is what the header of a block says, or that of its BlockGroup too.
type blockHead struct {
	num    uint64 // of the track
	at     time.Duration
	key    bool
	frames int   // laced in it
	dur    int64 // in ticks, -1 when unknown
}

// groupHeader reads the header of the block of a BlockGroup, and what the group
// says of it.
func (d *demuxer) groupHeader(h header) (b blockHead, ok bool) {
	dur, key := int64(-1), true
	for d.r.Pos() < h.end() {
		c, err := readHeader(d.r)
		if err != nil || c.size < 0 {
			break
		}
		switch c.id {
		case idBlock:
			b, ok = d.blockHeader(c.size)
		case idRefBlock:
			key = false
		case idBlockDur:
			v, _ := d.r.Peek(int(min(c.size, 8)))
			dur = int64(min(uintOf(v), math.MaxInt64/4))
		}
		if d.r.SeekTo(c.end()) != nil {
			break
		}
	}
	b.dur, b.key = dur, key
	return b, ok
}

// blockHeader peeks at the header of a block of size bytes at the reader's
// position.
func (d *demuxer) blockHeader(size int64) (blockHead, bool) {
	b, _ := d.r.Peek(int(min(size, 13)))
	num, n := vint(b, false)
	if n == 0 || len(b) < n+3 {
		return blockHead{}, false
	}
	rel := int64(int16(binary.BigEndian.Uint16(b[n:])))
	h := blockHead{num: num, at: cio.Time(d.clusterTime+rel, d.scale, 1e9), key: b[n+2]&0x80 != 0, frames: 1, dur: -1}
	if t := d.byNum[num]; t != nil {
		h.at -= t.delay
	}
	if b[n+2]&6 != 0 && len(b) > n+3 {
		h.frames = int(b[n+3]) + 1
	}
	return h, true
}
