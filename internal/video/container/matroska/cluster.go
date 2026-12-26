package matroska

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"time"

	"github.com/kuronosu/tela/internal/video/container/internal/cio"
	"github.com/kuronosu/tela/internal/video/media"
)

// next returns the header of the next element inside a Cluster, entering
// Clusters as they come and reading their Timestamp; the Segment's other
// children are skipped, and after damage the rest of its Cluster. io.EOF at
// the end of the Segment, of the file, or at an element of unknown size that
// is not a Cluster.
func (d *demuxer) next() (header, error) {
	for {
		pos := d.r.Pos()
		if d.segEnd >= 0 && pos >= d.segEnd {
			return header{}, io.EOF
		}
		if d.inCluster && d.clusterEnd >= 0 && pos >= d.clusterEnd {
			d.inCluster = false
		}
		h, err := readHeader(d.r)
		if err != nil {
			if cio.ErrTruncated(err) {
				return h, io.EOF
			}
			if err = d.resync(err); err != nil {
				return h, err
			}
			continue
		}
		switch {
		case h.id == idCluster:
			d.inCluster, d.clusterPos, d.clusterTime, d.clusterEnd = true, h.pos, 0, h.end()
			continue
		case level1(h.id) || h.id == idEBML || h.id == idSegment:
			d.inCluster = false
			if h.id == idEBML || h.id == idSegment || h.size < 0 {
				return h, io.EOF
			}
		case h.size < 0, d.inCluster && (d.clusterEnd >= 0 && h.end() > d.clusterEnd || d.past(h)),
			!d.inCluster && h.id != idVoid && h.id != idCRC32:
			if err := d.resync(media.ErrFormat); err != nil {
				return h, err
			}
			continue
		case !d.inCluster:
			// Void or CRC-32 between level-1 elements: skipped.
		case h.id == idTimestamp:
			b, err := d.r.Bytes(h.size, 8)
			if err != nil {
				if err = d.resync(err); err != nil {
					return h, err
				}
				continue
			}
			d.clusterTime = int64(min(uintOf(b), math.MaxInt64/4))
			continue
		default:
			return h, nil
		}
		if err := d.r.SeekTo(h.end()); err != nil {
			if cio.ErrTruncated(err) {
				return h, io.EOF
			}
			return h, err
		}
	}
}

// past reports whether h goes past the end of the file: its size is damaged, or
// the file is cut in it.
func (d *demuxer) past(h header) bool { return d.r.Size() >= 0 && h.end() > d.r.Size() }

// resync goes on after damage, which err tells of, at the next Cluster. It
// returns err when it is not of the format, and io.EOF without more Clusters.
func (d *demuxer) resync(err error) error {
	if !errors.Is(err, media.ErrFormat) && !cio.ErrTruncated(err) {
		return err
	}
	d.inCluster = false
	limit := int64(math.MaxInt64)
	if d.segEnd >= 0 {
		limit = d.segEnd
	}
	return d.find(limit)
}

// find moves to the next Cluster that starts before limit, io.EOF if there is
// none.
func (d *demuxer) find(limit int64) error {
	// It searches a little first: what is buffered is not moved for each of
	// many Clusters that are damaged too.
	for window := 256; ; window *= 2 {
		pos := d.r.Pos()
		b, err := d.r.Peek(window)
		window = min(window, 32<<10)
		at := 0
		for {
			i := bytes.Index(b[at:], []byte{0x1F, 0x43, 0xB6, 0x75})
			if i < 0 {
				at = max(at, len(b)-3)
				break
			}
			at += i
			if len(b)-at < 16 && err == nil {
				break // its first element may not be in b
			}
			if startsCluster(b[at:]) {
				if pos+int64(at) >= limit {
					return io.EOF
				}
				return d.r.SeekTo(pos + int64(at))
			}
			at++
		}
		switch {
		case err != nil && !cio.ErrTruncated(err):
			return err
		case err != nil || pos+int64(at) >= limit:
			return io.EOF
		}
		if err := d.r.SeekTo(pos + int64(at)); err != nil {
			return err
		}
	}
}

// startsCluster reports whether b, which starts as a Cluster, goes on with the
// size and the first element of one.
func startsCluster(b []byte) bool {
	_, n := vint(b[4:], false)
	if n == 0 {
		return false
	}
	id, m := vint(b[4+n:], true)
	switch uint32(id) {
	case idTimestamp, idPosition, idPrevSize, idCRC32, idVoid:
		return m > 0
	}
	return false
}

// maxTail is how much of the end of a file is searched for its last Clusters, in parts
// that double: 8 reads at most, of as much as twice the last Cluster.
const maxTail = 16 << 20

// lastEnd is when the blocks of the last Clusters end, 0 if they are not in the
// last part of the file. A block without a duration lasts as long as the one
// before it of its track. It leaves the reader where it ends.
func (d *demuxer) lastEnd() time.Duration {
	last := d.r.Size()
	if d.segEnd >= 0 {
		last = min(last, d.segEnd)
	}
	for end, size := last, int64(64<<10); ; size *= 2 {
		from := max(end-size, last-maxTail, d.first)
		if d.r.SeekTo(from) != nil {
			return 0
		}
		if err := d.find(end); err == nil {
			break
		} else if err != io.EOF || from == d.first || from == last-maxTail {
			return 0
		}
		end = from
	}
	defer d.reset()
	d.reset()
	var end time.Duration
	before := map[uint64]time.Duration{}
	for {
		h, err := d.next()
		if err != nil {
			return end
		}
		var b blockHead
		ok := false
		switch h.id {
		case idSimpleBlock:
			b, ok = d.blockHeader(h.size)
		case idBlockGroup:
			b, ok = d.groupHeader(h)
		}
		if t := d.byNum[b.num]; ok && t != nil {
			long := time.Duration(0)
			if prev, ok := before[b.num]; b.dur >= 0 {
				long = cio.Time(b.dur, d.scale, 1e9)
			} else if t.defaultDur > 0 && t.defaultDur < time.Minute {
				long = t.defaultDur * time.Duration(b.frames)
			} else if ok {
				long = b.at - prev
			}
			before[b.num] = b.at
			if long >= 0 && long < time.Hour { // else it is damaged
				end = max(end, b.at+long)
			}
		}
		if d.r.SeekTo(h.end()) != nil {
			return end
		}
	}
}

// ReadPacket returns the next frame of any track. A file cut in a block
// ends before it.
func (d *demuxer) ReadPacket() (media.Packet, error) {
	if d.closed {
		return media.Packet{}, io.ErrClosedPipe
	}
	for {
		if len(d.queue) > 0 {
			p := d.queue[0]
			d.queue[0] = media.Packet{}
			d.queue = d.queue[1:]
			return p, nil
		}
		h, err := d.next()
		if err != nil {
			return media.Packet{}, err
		}
		switch h.id {
		case idSimpleBlock, idBlockGroup:
			if h.id == idSimpleBlock && d.leftOut(h.size) {
				if err := d.r.SeekTo(h.end()); err != nil && !cio.ErrTruncated(err) {
					return media.Packet{}, err
				}
				continue
			}
			b, err := d.r.Bytes(h.size, cio.MaxPacket)
			if err != nil {
				if err = d.resync(err); err != nil {
					return media.Packet{}, err
				}
				continue
			}
			if h.id == idSimpleBlock {
				if err := d.block(b, true, -1, false); err != nil {
					return media.Packet{}, err
				}
				continue
			}
			var block []byte
			dur, ref := int64(-1), false
			_ = children(b, func(e elem) error {
				switch e.id {
				case idBlock:
					block = e.data
				case idBlockDur:
					dur = int64(min(uintOf(e.data), math.MaxInt64/4))
				case idRefBlock:
					ref = true
				}
				return nil
			})
			if block != nil {
				if err := d.block(block, false, dur, !ref); err != nil {
					return media.Packet{}, err
				}
			}
		default:
			if err := d.r.SeekTo(h.end()); err != nil {
				if cio.ErrTruncated(err) {
					return media.Packet{}, io.EOF
				}
				return media.Packet{}, err
			}
		}
	}
}

// leftOut reports whether the block of size bytes at the reader's position is
// of a track that is not selected.
func (d *demuxer) leftOut(size int64) bool {
	b, _ := d.r.Peek(int(min(size, 8)))
	num, _ := vint(b, false)
	t := d.byNum[num]
	return t != nil && t.off
}

// block queues the frames of a block. dur is its duration in ticks, -1
// when unknown; key is a BlockGroup's (a SimpleBlock says it in its
// flags). A damaged block is dropped, a frame that zlib cannot inflate too;
// a block whose frames come to more than their budget (see [decode]) is
// an error.
func (d *demuxer) block(b []byte, simple bool, dur int64, key bool) error {
	num, n := vint(b, false)
	if n == 0 || len(b) < n+3 {
		return nil
	}
	t := d.byNum[num]
	if t == nil || t.off {
		return nil
	}
	rel := int64(int16(binary.BigEndian.Uint16(b[n:])))
	flags := b[n+2]
	if simple {
		key = flags&0x80 != 0
	}
	frames, ok := laces(b[n+3:], int(flags>>1)&3)
	if !ok {
		return nil
	}
	drop, err := d.decode(t, frames)
	if err != nil {
		return err
	}
	pts := cio.Time(d.clusterTime+rel, d.scale, 1e9) - t.delay
	var each time.Duration
	switch {
	case dur >= 0:
		each = cio.Time(dur, d.scale, 1e9) / time.Duration(len(frames))
	case t.defaultDur > 0:
		each = t.defaultDur
	}
	for i, f := range frames {
		if drop != nil && drop[i] {
			continue
		}
		at := pts + time.Duration(i)*each
		d.queue = d.filter.Push(d.queue, media.Packet{
			Track:    t.info.ID,
			PTS:      at,
			DTS:      at,
			Place:    at,
			Duration: each,
			Key:      key,
			Data:     f,
		})
	}
	return nil
}

// decode undoes, in place, the header stripping and the zlib compression
// of the frames of a block; drop says which frames zlib could not inflate
// (nil when none). The frames come to cio.MaxPacket at most after each,
// and stripping adds at most maxStripped beyond the first frame's: past
// either the block is an error, found before its frames are allocated.
func (d *demuxer) decode(t *track, frames [][]byte) (drop []bool, err error) {
	if s := int64(len(t.strip)); s > 0 {
		if int64(len(frames)-1)*s > maxStripped {
			return nil, errf("%d frames stripped of %d bytes each", len(frames), s)
		}
		total := int64(0)
		for _, f := range frames {
			total += s + int64(len(f))
		}
		if total > cio.MaxPacket {
			return nil, errf("a block of %d bytes after header stripping", total)
		}
		for i, f := range frames {
			frames[i] = append(append(make([]byte, 0, int(s)+len(f)), t.strip...), f...)
		}
	}
	if !t.zlib {
		return nil, nil
	}
	sizes := make([]int64, len(frames))
	budget := int64(cio.MaxPacket)
	for i, f := range frames {
		n, err := d.z.size(f, budget)
		switch {
		case err != nil:
			if drop == nil {
				drop = make([]bool, len(frames))
			}
			drop[i] = true
		case n < 0:
			return nil, errf("a block of more than %d bytes after zlib", cio.MaxPacket)
		default:
			sizes[i] = n
			budget -= n
		}
	}
	for i, f := range frames {
		if drop != nil && drop[i] {
			continue
		}
		if frames[i], err = d.z.inflate(f, sizes[i]); err != nil {
			return nil, err // not reached: size read it whole
		}
	}
	return drop, nil
}

// laces splits the data of a block into its frames: kind 0 is no lacing,
// 1 Xiph, 2 fixed-size, 3 EBML. The frames share b, each capped at its
// end so that an append does not run into the next.
func laces(b []byte, kind int) ([][]byte, bool) {
	if kind == 0 {
		return [][]byte{b[:len(b):len(b)]}, true
	}
	if len(b) < 1 {
		return nil, false
	}
	n := int(b[0]) + 1
	b = b[1:]
	sizes := make([]int, n)
	total := 0
	switch kind {
	case 1:
		for i := 0; i < n-1; i++ {
			s := 0
			for {
				if len(b) == 0 {
					return nil, false
				}
				c := b[0]
				b = b[1:]
				s += int(c)
				if c != 255 {
					break
				}
			}
			sizes[i] = s
			if total += s; total > len(b) {
				return nil, false
			}
		}
	case 3:
		prev := int64(0)
		for i := 0; i < n-1; i++ {
			v, m := laceVint(b)
			if m == 0 {
				return nil, false
			}
			b = b[m:]
			s := int64(v)
			if i > 0 {
				s = prev + int64(v) - (int64(1)<<(7*m-1) - 1)
			}
			if s < 0 || s > int64(len(b)) {
				return nil, false
			}
			sizes[i], prev = int(s), s
			if total += int(s); total > len(b) {
				return nil, false
			}
		}
	case 2:
		if len(b)%n != 0 {
			return nil, false
		}
		for i := range sizes[:n-1] {
			sizes[i] = len(b) / n
		}
		total = len(b) / n * (n - 1)
	}
	if total > len(b) {
		return nil, false
	}
	sizes[n-1] = len(b) - total
	frames := make([][]byte, n)
	off := 0
	for i, s := range sizes {
		frames[i] = b[off : off+s : off+s]
		off += s
	}
	return frames, true
}

// laceVint reads a variable-length integer of EBML lacing, where all ones
// is a value.
func laceVint(b []byte) (uint64, int) {
	if len(b) == 0 {
		return 0, 0
	}
	n := 1
	for n <= 8 && b[0]&(0x80>>(n-1)) == 0 {
		n++
	}
	if n > 8 || n > len(b) {
		return 0, 0
	}
	v := uint64(b[0]) & (0xff >> n)
	for i := 1; i < n; i++ {
		v = v<<8 | uint64(b[i])
	}
	return v, n
}
