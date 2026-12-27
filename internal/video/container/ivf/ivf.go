// Package ivf reads IVF, the plain container of libvpx and libaom: a
// 32-byte header and frames of one VP8, VP9 or AV1 track, each with its
// size and timestamp (ADR-341).
//
// IVF does not say which frames are key frames: [Open]'s demuxer reads it
// from the start of each frame's bitstream. Nor does it hold an index: the
// first Seek reads the header of every frame once, and the start of each
// key frame, and keeps the key frames.
package ivf

import (
	"encoding/binary"
	"fmt"
	"io"
	"time"

	"github.com/kuronosu/tela/internal/video/container/internal/cio"
	"github.com/kuronosu/tela/internal/video/head"
	"github.com/kuronosu/tela/internal/video/media"
)

const (
	headerSize      = 32
	frameHeaderSize = 12
	// keyBytes is how much of a frame the index reads to tell a key frame.
	keyBytes = 256
)

// TrackID is the ID of the one track of an IVF file.
const TrackID = 1

type demuxer struct {
	r        *cio.Reader
	track    media.Track
	num, den uint64 // a timestamp counts num/den seconds
	start    int64  // the first frame
	duration time.Duration

	indexed bool
	index   cio.Index
	closed  bool
}

// Open reads the header of an IVF file.
func Open(src media.Source) (media.Demuxer, error) {
	r := cio.NewReader(src)
	var h [headerSize]byte
	if err := r.ReadFull(h[:]); err != nil {
		return nil, fmt.Errorf("ivf: short header: %w", media.ErrFormat)
	}
	if string(h[:4]) != "DKIF" {
		return nil, fmt.Errorf("ivf: not an IVF file: %w", media.ErrFormat)
	}
	hlen := int64(binary.LittleEndian.Uint16(h[6:]))
	fourcc := string(h[8:12])
	d := &demuxer{
		r:   r,
		den: uint64(binary.LittleEndian.Uint32(h[16:])),
		num: uint64(binary.LittleEndian.Uint32(h[20:])),
	}
	if d.num == 0 || d.den == 0 {
		return nil, fmt.Errorf("ivf: time base %d/%d: %w", d.num, d.den, media.ErrFormat)
	}
	d.track = media.Track{
		ID:     TrackID,
		Kind:   media.KindVideo,
		Width:  int(binary.LittleEndian.Uint16(h[12:])),
		Height: int(binary.LittleEndian.Uint16(h[14:])),
	}
	switch fourcc {
	case "VP80":
		d.track.Codec = media.VP8
	case "VP90":
		d.track.Codec = media.VP9
	case "AV01":
		d.track.Codec = media.AV1
	}
	d.track.CodecName = d.track.Codec.String()
	if d.track.Codec == media.CodecUnknown {
		d.track.CodecName = printable(fourcc)
	}
	// The frame count, as ffmpeg reads it: a duration in units of the time
	// base, which is a frame's for the writers that fill it in.
	if n := binary.LittleEndian.Uint32(h[24:]); n > 0 {
		d.duration = cio.Time(int64(n), d.num, d.den)
		d.track.Duration = d.duration
	}
	// A header longer than 32 bytes is allowed; shorter is not.
	d.start = max(hlen, headerSize)
	if hlen > headerSize {
		if err := r.Skip(hlen - headerSize); err != nil {
			return nil, fmt.Errorf("ivf: short header: %w", media.ErrFormat)
		}
	}
	return d, nil
}

func printable(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c < 0x20 || c > 0x7e {
			b[i] = '?'
		}
	}
	return string(b)
}

func (d *demuxer) Tracks() []media.Track        { return []media.Track{d.track} }
func (d *demuxer) Duration() time.Duration      { return d.duration }
func (d *demuxer) Tags() map[string]string      { return map[string]string{} }
func (d *demuxer) Close() error                 { d.closed = true; return nil }
func (d *demuxer) time(pts int64) time.Duration { return cio.Time(pts, d.num, d.den) }

// frameHeader reads the size and timestamp of the next frame. A file cut
// in a header ends there.
func (d *demuxer) frameHeader() (size int64, pts int64, err error) {
	var h [frameHeaderSize]byte
	if err := d.r.ReadFull(h[:]); err != nil {
		return 0, 0, io.EOF
	}
	size = int64(binary.LittleEndian.Uint32(h[:4]))
	pts = int64(binary.LittleEndian.Uint64(h[4:]))
	if size > cio.MaxPacket {
		return 0, 0, fmt.Errorf("ivf: a frame of %d bytes: %w", size, media.ErrFormat)
	}
	return size, pts, nil
}

// ReadPacket returns the next frame. A file cut in a frame ends before it.
func (d *demuxer) ReadPacket() (media.Packet, error) {
	if d.closed {
		return media.Packet{}, io.ErrClosedPipe
	}
	size, pts, err := d.frameHeader()
	if err != nil {
		return media.Packet{}, err
	}
	data, err := d.r.Bytes(size, cio.MaxPacket)
	if err != nil {
		if cio.ErrTruncated(err) {
			return media.Packet{}, io.EOF
		}
		return media.Packet{}, err
	}
	t := d.time(pts)
	return media.Packet{
		Track: TrackID,
		PTS:   t,
		DTS:   t,
		Place: t,
		Key:   head.IsKey(d.track.Codec, data),
		Data:  data,
	}, nil
}

// Seek positions at the last key frame at or before t.
func (d *demuxer) Seek(t time.Duration) (time.Duration, error) {
	if d.closed {
		return 0, io.ErrClosedPipe
	}
	if !d.r.Seekable() {
		return 0, media.ErrNoSeek
	}
	if !d.indexed {
		if err := d.buildIndex(); err != nil {
			return 0, err
		}
		d.indexed = true
	}
	if len(d.index.Pos) == 0 {
		// No key frame: the start, so that ReadPacket ends.
		return 0, d.r.SeekTo(d.start)
	}
	i := d.index.Last(t)
	if i < 0 {
		i = 0 // before the first key frame: the first
	}
	pos, at := d.index.Pos[i], d.index.Time[i]
	if d.index.Decimated() && at < t {
		// Entries were dropped: the last key frame at or before t may follow.
		if err := d.r.SeekTo(pos); err != nil {
			return 0, err
		}
		next := pos
		for {
			p := next
			size, pts, key, err := d.peekFrame()
			if err != nil || d.time(pts) > t {
				break
			}
			if key {
				pos, at = p, d.time(pts)
			}
			next = p + frameHeaderSize + size
			if err := d.r.SeekTo(next); err != nil {
				break
			}
		}
	}
	return at, d.r.SeekTo(pos)
}

// peekFrame reads the header of the frame at the reader's position and the
// start of its data, enough to tell a key frame.
func (d *demuxer) peekFrame() (size, pts int64, key bool, err error) {
	size, pts, err = d.frameHeader()
	if err != nil {
		return 0, 0, false, err
	}
	if size > d.r.Remaining() {
		return 0, 0, false, io.EOF
	}
	start, _ := d.r.Peek(int(min(size, keyBytes)))
	return size, pts, head.IsKey(d.track.Codec, start), nil
}

// buildIndex reads every frame header once and keeps the key frames.
func (d *demuxer) buildIndex() error {
	if err := d.r.SeekTo(d.start); err != nil {
		return err
	}
	pos := d.start
	for {
		size, pts, key, err := d.peekFrame()
		if err != nil {
			break
		}
		if key {
			d.index.Add(pos, d.time(pts))
		}
		pos += frameHeaderSize + size
		if err := d.r.SeekTo(pos); err != nil {
			break
		}
	}
	return nil
}
