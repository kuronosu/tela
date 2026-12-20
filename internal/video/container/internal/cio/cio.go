// Package cio is what the demuxers of internal/video/container share: a
// buffered reader over a [media.Source] that knows where it is and how much
// is left, the arithmetic of timestamps, the filter that follows a seek and
// a bounded index of positions.
//
// Hostile input is its first concern. [Reader.Bytes] never allocates more
// than what is left of the source and a hard limit, and when the size of
// the source is unknown it grows its buffer with what arrives instead of
// trusting the size it was told.
package cio

import (
	"errors"
	"fmt"
	"io"
	"math"
	"math/bits"
	"time"

	"github.com/kuronosu/tela/internal/video/media"
)

// MaxPacket is the largest packet a demuxer reads: far above a key frame
// of 8K video, far below what a damaged size field may claim.
const MaxPacket = 64 << 20

const (
	bufSize = 64 << 10
	// afterSeek is how much the first read after a seek asks for: seeks
	// come to read a header, and a header is small. A full buffer each
	// time would read most of a file whose packets are shorter than it.
	afterSeek = 1 << 10
)

// Reader reads a source with a buffer and keeps its position. A source
// whose Seek fails is read forward only: skips read and discard, and a
// seek backwards returns [media.ErrNoSeek].
type Reader struct {
	src      media.Source
	base     int64 // the source's position at the start
	pos      int64 // of the next byte the caller gets, from base
	size     int64 // -1 when unknown
	seekable bool
	buf      []byte
	r, w     int
	err      error // the source's error after the buffered bytes
	sought   bool  // the next fill is the first after a seek
}

// NewReader starts at the source's current position, which becomes 0.
func NewReader(src media.Source) *Reader {
	r := &Reader{src: src, size: -1, buf: make([]byte, bufSize)}
	base, err := src.Seek(0, io.SeekCurrent)
	if err != nil {
		return r
	}
	end, err := src.Seek(0, io.SeekEnd)
	if err != nil {
		return r
	}
	if _, err := src.Seek(base, io.SeekStart); err != nil {
		return r
	}
	r.base, r.size, r.seekable = base, max(end-base, 0), true
	return r
}

// Pos is the position of the next byte.
func (r *Reader) Pos() int64 { return r.pos }

// Size is the size of the source, -1 when it cannot be known.
func (r *Reader) Size() int64 { return r.size }

// Seekable is whether the source can be sought.
func (r *Reader) Seekable() bool { return r.seekable }

// Remaining is what is left of the source, math.MaxInt64 when its size is
// unknown.
func (r *Reader) Remaining() int64 {
	if r.size < 0 {
		return math.MaxInt64
	}
	return max(r.size-r.pos, 0)
}

func (r *Reader) fill() {
	if r.err != nil {
		return
	}
	if r.r > 0 {
		r.w = copy(r.buf, r.buf[r.r:r.w])
		r.r = 0
	}
	end := len(r.buf)
	if r.sought {
		r.sought = false
		end = min(end, r.w+afterSeek)
	}
	for range 100 {
		n, err := r.src.Read(r.buf[r.w:end])
		r.w += n
		if err != nil {
			r.err = err
			return
		}
		if n > 0 {
			return
		}
	}
	r.err = io.ErrNoProgress
}

// Read implements io.Reader.
func (r *Reader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.r == r.w {
		if r.err != nil {
			return 0, r.err
		}
		if len(p) >= len(r.buf) {
			n, err := r.src.Read(p)
			r.pos += int64(n)
			if err != nil {
				r.err = err
				if n > 0 {
					err = nil
				}
			}
			return n, err
		}
		r.fill()
		if r.r == r.w {
			return 0, r.err
		}
	}
	n := copy(p, r.buf[r.r:r.w])
	r.r += n
	r.pos += int64(n)
	return n, nil
}

// ReadFull reads len(p) bytes: io.EOF when there was none,
// io.ErrUnexpectedEOF when there were some.
func (r *Reader) ReadFull(p []byte) error {
	_, err := io.ReadFull(r, p)
	return err
}

// ReadByte implements io.ByteReader.
func (r *Reader) ReadByte() (byte, error) {
	if r.r == r.w {
		r.fill()
		if r.r == r.w {
			return 0, r.err
		}
	}
	b := r.buf[r.r]
	r.r++
	r.pos++
	return b, nil
}

// Peek returns the next n bytes without reading them (fewer at the end of
// the source, with its error). n is at most the buffer's size.
func (r *Reader) Peek(n int) ([]byte, error) {
	n = min(n, len(r.buf))
	for r.w-r.r < n && r.err == nil {
		r.fill()
	}
	if r.w-r.r < n {
		return r.buf[r.r:r.w], r.err
	}
	return r.buf[r.r : r.r+n], nil
}

// Skip moves n bytes forward.
func (r *Reader) Skip(n int64) error {
	if n < 0 {
		return fmt.Errorf("cio: negative skip: %w", media.ErrFormat)
	}
	return r.SeekTo(r.pos + n)
}

// SeekTo moves to pos. Forward without a seekable source it reads and
// discards; backward it needs one.
func (r *Reader) SeekTo(pos int64) error {
	if pos < 0 {
		return fmt.Errorf("cio: negative position: %w", media.ErrFormat)
	}
	if pos >= r.pos && pos-r.pos <= int64(r.w-r.r) {
		r.r += int(pos - r.pos)
		r.pos = pos
		return nil
	}
	if !r.seekable {
		if pos < r.pos {
			return media.ErrNoSeek
		}
		r.pos += int64(r.w - r.r)
		r.r, r.w = 0, 0
		n, err := io.CopyN(io.Discard, r.src, pos-r.pos)
		r.pos += n
		if err != nil {
			r.err = err
			return err
		}
		return nil
	}
	if r.size >= 0 && pos > r.size {
		pos = r.size // a seek past the end reads io.EOF next
	}
	if _, err := r.src.Seek(r.base+pos, io.SeekStart); err != nil {
		return err
	}
	r.pos, r.r, r.w, r.err, r.sought = pos, 0, 0, nil, true
	return nil
}

// Bytes reads n bytes into a new slice. It is an error (wrapping
// [media.ErrFormat]) when n is above limit, and io.ErrUnexpectedEOF when n
// is more than what is left of the source: nothing is allocated for bytes
// that are not there.
func (r *Reader) Bytes(n, limit int64) ([]byte, error) {
	if n < 0 || n > limit {
		return nil, fmt.Errorf("cio: %d bytes, more than %d: %w", n, limit, media.ErrFormat)
	}
	if n > r.Remaining() {
		return nil, io.ErrUnexpectedEOF
	}
	if r.size >= 0 {
		p := make([]byte, n)
		if err := r.ReadFull(p); err != nil {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return nil, err
		}
		return p, nil
	}
	// The size is unknown: grow with what arrives.
	var p []byte
	for int64(len(p)) < n {
		chunk := min(n-int64(len(p)), max(int64(len(p)), 1<<20))
		p = append(p, make([]byte, chunk)...)
		if err := r.ReadFull(p[int64(len(p))-chunk:]); err != nil {
			return nil, io.ErrUnexpectedEOF
		}
	}
	return p, nil
}

// Time is v·num/den seconds, saturated at the limits of time.Duration; 0
// when den is 0.
func Time(v int64, num, den uint64) time.Duration {
	if den == 0 || v == 0 || num == 0 {
		return 0
	}
	neg := v < 0
	u := uint64(v)
	if neg {
		u = -u
	}
	// v·num·1e9/den, in 128 bits.
	hi, lo := bits.Mul64(u, num)
	var q uint64
	var ok bool
	if hi < den {
		q1, r1 := bits.Div64(hi, lo, den)
		// (q1 + r1/den)·1e9
		h2, l2 := bits.Mul64(q1, 1e9)
		if h2 == 0 {
			h3, l3 := bits.Mul64(r1, 1e9)
			if h3 < den {
				q2, _ := bits.Div64(h3, l3, den)
				q, ok = l2+q2, l2+q2 >= l2
			}
		}
	}
	if !ok || q > math.MaxInt64 {
		if neg {
			return math.MinInt64
		}
		return math.MaxInt64
	}
	if neg {
		return -time.Duration(q)
	}
	return time.Duration(q)
}

// Ticks is the inverse of [Time]: t in units of num/den seconds, rounded
// toward minus infinity, saturated.
func Ticks(t time.Duration, num, den uint64) int64 {
	if num == 0 || den == 0 {
		return 0
	}
	neg := t < 0
	u := uint64(t)
	if neg {
		u = -u
	}
	// t·den/(num·1e9)
	hi, lo := bits.Mul64(u, den)
	dh, dl := bits.Mul64(num, 1e9)
	var q, rem uint64
	switch {
	case dh != 0: // a tick longer than any time.Duration
		q, rem = 0, u
	case hi >= dl:
		q = math.MaxInt64
	default:
		q, rem = bits.Div64(hi, lo, dl)
	}
	q = min(q, math.MaxInt64)
	if neg {
		if rem != 0 && q < math.MaxInt64 {
			q++
		}
		return -int64(q)
	}
	return int64(q)
}

// ErrTruncated reports whether err is the end of the source in the middle
// of something.
func ErrTruncated(err error) bool {
	return errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF)
}
