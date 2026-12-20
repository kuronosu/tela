package flac

import (
	"encoding/binary"
	"io"
	"math/bits"
	"sync"
)

// CRCs of RFC 9639 §8.1: CRC-8 (x^8+x^2+x+1) of the frame header and CRC-16
// (x^16+x^15+x^2+1) of the whole frame, both starting at 0, most significant
// bit first. crcOnce makes the tables on first use and not in an init, which
// would run in every app that links the package through kit, also one that
// plays nothing.
var (
	crc8Table  [256]uint8
	crc16Table [4][256]uint16
	crcOnce    sync.Once
)

func makeCRCTables() {
	for i := 0; i < 256; i++ {
		c := uint8(i)
		for j := 0; j < 8; j++ {
			if c&0x80 != 0 {
				c = c<<1 ^ 0x07
			} else {
				c <<= 1
			}
		}
		crc8Table[i] = c
		w := uint16(i) << 8
		for j := 0; j < 8; j++ {
			if w&0x8000 != 0 {
				w = w<<1 ^ 0x8005
			} else {
				w <<= 1
			}
		}
		crc16Table[0][i] = w
	}
	for i := 0; i < 256; i++ {
		w := crc16Table[0][i]
		for k := 1; k < 4; k++ {
			w = w<<8 ^ crc16Table[0][w>>8]
			crc16Table[k][i] = w
		}
	}
}

func crc8(b []byte) uint8 {
	crcOnce.Do(makeCRCTables)
	var c uint8
	for _, x := range b {
		c = crc8Table[c^x]
	}
	return c
}

func crc16(b []byte) uint16 {
	crcOnce.Do(makeCRCTables)
	var c uint16
	for len(b) >= 4 {
		c = crc16Table[3][byte(c>>8)^b[0]] ^ crc16Table[2][byte(c)^b[1]] ^ crc16Table[1][b[2]] ^ crc16Table[0][b[3]]
		b = b[4:]
	}
	for _, x := range b {
		c = c<<8 ^ crc16Table[0][byte(c>>8)^x]
	}
	return c
}

// maxFrameBytes is the most a frame is allowed to hold: 8 channels of 65535
// samples of 32 bits and their overhead, a bound that a damaged stream can
// not exceed to make the decoder keep more than this in memory.
const maxFrameBytes = 1 << 23

// source is a growing buffer over a reader. The bytes from keep on are kept
// while a frame is decoded, so that the search for the next frame can start
// again after its first byte.
type source struct {
	r    io.Reader
	buf  []byte
	pos  int   // next unread byte
	end  int   // end of the valid bytes
	keep int   // the first byte that must stay in the buffer
	abs  int64 // offset of buf[0] from the start of the stream
	err  error // what ended the source: io.EOF or a read error
}

func newSource(r io.Reader) *source {
	return &source{r: r, buf: make([]byte, 1<<15)}
}

// more reads at least one more byte at the end of the buffer, growing it
// when it is full. It returns false at the end of the source, and for a frame
// of more than maxFrameBytes.
func (s *source) more() bool {
	if s.err != nil {
		return false
	}
	if s.end == len(s.buf) {
		if s.end-s.keep >= maxFrameBytes {
			return false
		}
		nb := make([]byte, 2*len(s.buf))
		copy(nb, s.buf[:s.end])
		s.buf = nb
	}
	for tries := 0; tries < 100; tries++ {
		n, err := s.r.Read(s.buf[s.end:])
		s.end += n
		if err != nil {
			s.err = err
			return n > 0
		}
		if n > 0 {
			return true
		}
	}
	s.err = io.ErrNoProgress
	return false
}

// ensure makes n bytes available from pos if the source holds them.
func (s *source) ensure(n int) bool {
	for s.end-s.pos < n {
		if !s.more() {
			return false
		}
	}
	return true
}

// compact drops the bytes before keep. Nothing may hold an index of buf.
func (s *source) compact() {
	if s.keep == 0 {
		return
	}
	copy(s.buf, s.buf[s.keep:s.end])
	s.abs += int64(s.keep)
	s.end -= s.keep
	s.pos -= s.keep
	s.keep = 0
}

// reset empties the buffer; the next byte read is at the offset abs.
func (s *source) reset(abs int64) {
	s.pos, s.end, s.keep = 0, 0, 0
	s.abs = abs
	s.err = nil
}

// offset is the position of the next unread byte from the start of the stream.
func (s *source) offset() int64 { return s.abs + int64(s.pos) }

// take returns the next n bytes, growing its result only with what the
// source really has.
func (s *source) take(n int64) ([]byte, error) {
	out := make([]byte, 0, min(n, 4096))
	for int64(len(out)) < n {
		if s.pos == s.end {
			s.keep = s.pos
			s.compact()
			if !s.more() {
				return out, io.ErrUnexpectedEOF
			}
		}
		m := min(n-int64(len(out)), int64(s.end-s.pos))
		out = append(out, s.buf[s.pos:s.pos+int(m)]...)
		s.pos += int(m)
	}
	return out, nil
}

// bitReader reads bits, most significant first, from a source. Reading past
// the end of the source returns zeros and sets eof.
type bitReader struct {
	s     *source
	pos   int    // index in s.buf of the next byte to load into the cache
	cache uint64 // the unread bits, from the top; the rest is zero
	n     uint   // number of bits in the cache
	eof   bool
}

func (b *bitReader) init(s *source, pos int) {
	b.s, b.pos, b.cache, b.n, b.eof = s, pos, 0, 0, false
}

// fill loads bytes until the cache holds more than 32 bits or the source ends.
func (b *bitReader) fill() {
	s := b.s
	for b.n <= 32 {
		switch {
		case s.end-b.pos >= 4:
			b.cache |= uint64(binary.BigEndian.Uint32(s.buf[b.pos:])) << (32 - b.n)
			b.pos += 4
			b.n += 32
		case b.pos < s.end:
			b.cache |= uint64(s.buf[b.pos]) << (56 - b.n)
			b.pos++
			b.n += 8
		case !s.more():
			return
		}
	}
}

// read returns the next n bits, 0 to 32.
func (b *bitReader) read(n uint) uint32 {
	if b.n < n {
		b.fill()
		if b.n < n {
			b.eof = true
			b.n, b.cache = 0, 0
			return 0
		}
	}
	v := uint32(b.cache >> (64 - n))
	if n == 0 {
		v = 0
	}
	b.cache <<= n
	b.n -= n
	return v
}

// readSigned returns the next n bits, 1 to 33, as a two's complement number.
func (b *bitReader) readSigned(n uint) int64 {
	var v uint64
	if n > 32 {
		v = uint64(b.read(n-32)) << 32
		v |= uint64(b.read(32))
	} else {
		v = uint64(b.read(n))
	}
	return int64(v<<(64-n)) >> (64 - n)
}

// unary returns the number of 0 bits before the next 1 bit, which it reads.
func (b *bitReader) unary() int {
	n := 0
	for {
		if b.n == 0 {
			b.fill()
			if b.n == 0 {
				b.eof = true
				return n
			}
		}
		lz := uint(bits.LeadingZeros64(b.cache))
		if lz >= b.n {
			n += int(b.n)
			b.cache, b.n = 0, 0
			if n > maxFrameBytes*8 {
				b.eof = true
				return n
			}
			continue
		}
		b.cache <<= lz + 1
		b.n -= lz + 1
		return n + int(lz)
	}
}

// align drops the bits up to the next byte boundary.
func (b *bitReader) align() {
	d := b.n & 7
	b.cache <<= d
	b.n -= d
}

// bytePos is the index in the buffer of the next byte, once aligned.
func (b *bitReader) bytePos() int { return b.pos - int(b.n/8) }

// bitWriter writes bits, most significant first, to a byte slice.
type bitWriter struct {
	buf   []byte
	cache uint64
	n     uint // bits in the cache, below 64
}

// write appends the low n bits of v, n up to 32.
func (w *bitWriter) write(v uint64, n uint) {
	if n == 0 {
		return
	}
	v &= 1<<n - 1
	if w.n+n < 64 {
		w.cache = w.cache<<n | v
		w.n += n
		return
	}
	// fill the cache up, flush it, and keep the rest
	free := 64 - w.n
	w.cache = w.cache<<free | v>>(n-free)
	w.buf = binary.BigEndian.AppendUint64(w.buf, w.cache)
	w.n = n - free
	w.cache = v & (1<<w.n - 1)
}

// unary writes q zeros and a one.
func (w *bitWriter) unary(q uint) {
	for q >= 32 {
		w.write(0, 32)
		q -= 32
	}
	w.write(1, q+1)
}

// writeSigned appends the low n bits of the two's complement of v (n up to 33).
func (w *bitWriter) writeSigned(v int64, n uint) {
	if n > 32 {
		w.write(uint64(v)>>32, n-32)
		w.write(uint64(v), 32)
		return
	}
	w.write(uint64(v), n)
}

// align pads with zeros to the next byte boundary and flushes the cache.
func (w *bitWriter) align() {
	if r := w.n & 7; r != 0 {
		w.write(0, 8-r)
	}
	for w.n >= 8 {
		w.buf = append(w.buf, byte(w.cache>>(w.n-8)))
		w.n -= 8
	}
	w.cache &= 1<<w.n - 1
}
