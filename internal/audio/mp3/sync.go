// Ported from minimp3 (https://github.com/lieff/minimp3, minimp3.h, commit
// 71eb11b5cd7c22f33204188610ace5fdcb92e6c3), whose notice is:
//
//	To the extent possible under law, the author(s) have dedicated all
//	copyright and related and neighboring rights to this software to the
//	public domain worldwide.
//	This software is distributed without any warranty.
//	See <http://creativecommons.org/publicdomain/zero/1.0/>.

package mp3

import (
	"bytes"

	"github.com/kuronosu/tela/internal/audio/id3"
)

// The search of frames.

const (
	// syncMatches is how many headers must follow the first one, each where
	// the one before says, for data to be taken for MPEG audio.
	syncMatches = 10
	// shortMatches is the same for those at the very start, or at the end.
	shortMatches = 4
	// resyncMatches is the same for the place where a stream that lost its
	// sync goes on: those headers must also be like the ones it had.
	resyncMatches = 2
)

// chain counts the headers that follow the frame at i bytes of the stream's
// position, up to most. whole is true when the frames end after them: where
// the data does, or at zeros or an ID3v1 tag.
func (s *stream) chain(i, free, most int) (n int, whole bool) {
	first := s.header(i)
	h := first
	for n < most {
		i += h.size(free)
		if !s.need(i + headerSize) {
			return n, true
		}
		h = s.header(i)
		if h == (header{}) || h[0] == 'T' && h[1] == 'A' && h[2] == 'G' && !s.need(i+id3.V1Size+1) {
			return n, true
		}
		if !first.matches(h) {
			return n, false
		}
		n++
	}
	return n, false
}

// endsAfter reports whether the data ends in the n-th frame after the one at
// the position, or where it does.
func (s *stream) endsAfter(free, n int) bool {
	i := 0
	for range n + 1 {
		i += s.header(i).size(free)
	}
	return !s.need(i + 1)
}

// uniform reports whether the n headers after the one at the position are
// equal to it in what encoders do not change from a frame to another, though
// they could: the CRC, the copyright, the emphasis, mono or not. An array of
// small equal elements is not audio either.
func (s *stream) uniform(free, n int) bool {
	first := s.header(0)
	i := first.size(free)
	if b := s.ahead(); first[3]&3 == 2 || i < 64 && bytes.Equal(b[:i], b[i:2*i]) {
		return false
	}
	i = 0
	for range n {
		i += s.header(i).size(free)
		h := s.header(i)
		if h[1] != first[1] || (h[3]^first[3])&0x0F != 0 || h.mono() != first.mono() {
			return false
		}
	}
	return true
}

// freeSize finds the length of the frame of free format at the position,
// without its padding, from where the next headers are. It is 0 if there are
// none.
func (s *stream) freeSize() int {
	h := s.header(0)
	for k := headerSize; k <= maxFreeFrame+h.padding(); k++ {
		if !s.need(k + headerSize) {
			return 0
		}
		next := s.header(k)
		if !h.matches(next) {
			continue
		}
		size := k - h.padding()
		i := k + size + next.padding()
		if size < headerSize || !s.need(i+headerSize) || !h.matches(s.header(i)) {
			continue
		}
		// Headers closer than 8 kbit/s are a pattern, not audio.
		if size <= max(h.mainData(), h.samples()*1000/h.rate()) {
			return 0
		}
		return size
	}
	return 0
}

// findFirst goes to the first frame of the stream, over at most limit bytes
// of something else, and returns its header and, in free format, its size. ok
// is false if there is none. Layer I, whose headers look like the -1 and the
// -2 of any binary file, and free format, which takes any distance between
// them, only count at the very start.
func (s *stream) findFirst(limit int) (h header, free int, ok bool) {
	for skipped := 0; skipped <= limit && s.need(headerSize); {
		h = s.header(0)
		if h.valid() && (skipped == 0 || !h.layer1() && !h.freeFormat()) {
			free = 0
			if h.freeFormat() {
				free = s.freeSize()
			}
			if free != 0 || !h.freeFormat() {
				n, whole := s.chain(0, free, syncMatches)
				// A short file has fewer, or one frame alone, and one may be
				// damaged early. After something else, few are not enough:
				// machine code has plenty of 0xff.
				enough := n == syncMatches
				if skipped == 0 {
					alone := s.err != nil && len(s.ahead()) == h.size(free)
					enough = enough || whole && n > 0 || alone || n >= shortMatches && s.uniform(free, n)
				} else {
					enough = (enough || n >= shortMatches && s.endsAfter(free, n)) && s.uniform(free, n)
				}
				if enough {
					return h, free, true
				}
			}
		}
		skipped += s.skipToSync()
	}
	return header{}, 0, false
}

// skipToSync goes to the next byte at hand that can start a header, or past
// them all, and returns how many bytes it skipped.
func (s *stream) skipToSync() int {
	b := s.ahead()
	n := bytes.IndexByte(b[1:], 0xff) + 1
	if n == 0 {
		n = len(b)
	}
	s.pos += n
	s.off += int64(n)
	return n
}

// tagSize is the length of the ID3v2 or APEv2 tag at the position, 0 if there
// is none.
func (s *stream) tagSize() int64 {
	if h := s.header(0); h[0] != 'I' && h[0] != 'A' || !s.need(id3.HeaderSize) {
		return 0
	}
	if n := id3.Size(s.ahead()); n > 0 {
		return int64(n)
	}
	if s.need(apeSize) {
		return apeTagSize(s.ahead()[:apeSize], false)
	}
	return 0
}

// apeSize is the length of the header and the footer of an APEv2 tag.
const apeSize = 32

// apeTagSize returns the length of the APEv2 tag whose header or footer is b,
// 0 if it is neither.
func apeTagSize(b []byte, footer bool) int64 {
	if string(b[:8]) != "APETAGEX" {
		return 0
	}
	le := func(i int) uint32 {
		return uint32(b[i]) | uint32(b[i+1])<<8 | uint32(b[i+2])<<16 | uint32(b[i+3])<<24
	}
	const hasHeader, isHeader = 1 << 31, 1 << 29
	n, flags := int64(le(12)), le(20) // the items and the footer
	if footer != (flags&isHeader == 0) || n < apeSize {
		return 0
	}
	if flags&hasHeader != 0 {
		n += apeSize
	}
	return n
}
