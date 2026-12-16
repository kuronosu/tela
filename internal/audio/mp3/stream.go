package mp3

import (
	"errors"
	"io"
)

// stream is a window over the source: the bytes from its position on, as many
// as asked for.
type stream struct {
	src io.Reader
	// seeker is src when it can seek, with the data from base to base+end;
	// otherwise end is -1.
	seeker    io.Seeker
	base, end int64

	buf      []byte
	pos, len int   // the unread bytes of buf
	off      int64 // of buf[pos], from the start of the data
	err      error // of src, io.EOF included
}

// bufSize is twice what is asked for at most, the chain of frames that proves
// a sync, so that little is moved.
const bufSize = 2 * ((syncMatches+1)*maxFrame + 1024)

func newStream(r io.Reader) (*stream, error) {
	s := &stream{src: r, end: -1, buf: make([]byte, bufSize)}
	sk, ok := r.(io.Seeker)
	if !ok {
		return s, nil
	}
	// A file that is a pipe has a Seek that fails.
	base, err := sk.Seek(0, io.SeekCurrent)
	if err != nil {
		return s, nil
	}
	size, err := sk.Seek(0, io.SeekEnd)
	if err != nil {
		return s, nil
	}
	if _, err := sk.Seek(base, io.SeekStart); err != nil {
		return nil, err
	}
	s.seeker, s.base, s.end = sk, base, max(0, size-base)
	return s, nil
}

// need reads until n bytes are at hand, at most bufSize/2, and reports whether
// they are. It asks the source for no more reads than that takes.
func (s *stream) need(n int) bool {
	if s.len-s.pos >= n {
		return true
	}
	if s.pos+n > len(s.buf) {
		s.len = copy(s.buf, s.buf[s.pos:s.len])
		s.pos = 0
	}
	for empty := 0; s.len-s.pos < n; {
		if s.err != nil {
			return false
		}
		room := s.buf[s.len:]
		if s.end >= 0 {
			left := s.end - s.off - int64(s.len-s.pos)
			if left <= 0 {
				s.err = io.EOF
				return false
			}
			if int64(len(room)) > left {
				room = room[:left]
			}
		}
		k, err := s.src.Read(room)
		if k < 0 || k > len(room) {
			k, err = 0, errors.New("mp3: the source returned an invalid count from Read")
		}
		s.len += k
		s.err = err
		if k > 0 {
			empty = 0
		} else if empty++; empty == 100 && err == nil {
			s.err = io.ErrNoProgress
		}
	}
	return true
}

// ahead is what is at hand after the position.
func (s *stream) ahead() []byte { return s.buf[s.pos:s.len] }

// header is the one at i bytes of the position, which must be at hand.
func (s *stream) header(i int) header { return header(s.buf[s.pos+i:]) }

// skip goes n bytes forward, or to the end if it is before that.
func (s *stream) skip(n int64) error {
	for n > 0 {
		if have := int64(s.len - s.pos); have > 0 {
			k := min(n, have)
			s.pos += int(k)
			s.off += k
			n -= k
			continue
		}
		if s.seeker != nil && n > bufSize {
			return s.seek(min(s.off+n, s.end))
		}
		if !s.need(1) {
			if s.err == io.EOF {
				return nil
			}
			return s.err
		}
	}
	return nil
}

// seek goes to an offset of a source that can.
func (s *stream) seek(off int64) error {
	s.pos, s.len, s.off, s.err = 0, 0, off, nil
	if _, err := s.seeker.Seek(s.base+off, io.SeekStart); err != nil {
		s.err = err
		return err
	}
	return nil
}

// Read reads the bytes at the position, for what is not frames.
func (s *stream) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if !s.need(1) {
		return 0, s.err
	}
	n := copy(p, s.ahead())
	s.pos += n
	s.off += int64(n)
	return n, nil
}
