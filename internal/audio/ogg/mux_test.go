package ogg

import (
	"encoding/binary"
	"fmt"
	"io"
	"math/rand/v2"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

// muxer writes Ogg pages for the tests.
type muxer struct {
	out []byte
	seq map[uint32]uint32
	// Of each link of file: its title.
	titles []string
}

// page adds a page and returns its offset.
func (m *muxer) page(serial uint32, flags byte, granule int64, lacing, body []byte) int {
	if m.seq == nil {
		m.seq = map[uint32]uint32{}
	}
	if flags&flagBOS != 0 {
		m.seq[serial] = 0
	}
	off := len(m.out)
	h := make([]byte, headerSize)
	copy(h, "OggS")
	h[5] = flags
	binary.LittleEndian.PutUint64(h[6:], uint64(granule))
	binary.LittleEndian.PutUint32(h[14:], serial)
	binary.LittleEndian.PutUint32(h[18:], m.seq[serial])
	m.seq[serial]++
	h[26] = byte(len(lacing))
	m.out = append(append(append(m.out, h...), lacing...), body...)
	FixChecksum(m.out[off:])
	return off
}

// FixChecksum makes the checksum of a page right.
func FixChecksum(page []byte) {
	binary.LittleEndian.PutUint32(page[22:], checksum(page))
}

// Pages returns the pages of b, which has nothing else.
func Pages(b []byte) (pages [][]byte) {
	for len(b) > headerSize && string(b[:4]) == "OggS" {
		n := headerSize + int(b[26])
		if n > len(b) {
			break
		}
		for _, v := range b[headerSize:n] {
			n += int(v)
		}
		if n > len(b) {
			break
		}
		pages = append(pages, b[:n:n])
		b = b[n:]
	}
	return pages
}

// testStream is a codec whose samples are their own positions. Its packets
// are like those of Vorbis: each has the center of a block, and gives the
// samples from the center of the one before.
type testStream struct {
	info   Info
	broken int // packets whose previous one was not decoded, but for the first
	last   int64
	has    bool
	fresh  bool // nothing was decoded since the start or a loss
}

const concealed = -7 // the sample that stands for a missing one

// testHead is the first header of a stream.
func testHead(rate, channels, skip, warmup int) []byte {
	b := []byte("\x01vorbis")
	for _, v := range []int{rate, channels, skip, warmup} {
		b = binary.LittleEndian.AppendUint32(b, uint32(v))
	}
	return b
}

func (s *testStream) Codec() Codec { return Vorbis }

func (s *testStream) Header(i int, packet []byte) (bool, error) {
	if i == 0 {
		if len(packet) < 23 {
			return false, pcm.ErrFormat
		}
		v := func(i int) int { return int(binary.LittleEndian.Uint32(packet[7+4*i:]) & 0xffffff) }
		*s = testStream{info: Info{Format: pcm.Format{Rate: v(0), Channels: v(1)}, Skip: v(2), Warmup: v(3), MaxFrames: 1024}}
	}
	if i == 1 {
		s.info.Tags.Title = fmt.Sprint(len(packet))
	}
	return i == 2, nil
}

func (s *testStream) Info() Info { return s.info }

func testPacket(center int64, size, length int) []byte {
	b := make([]byte, max(length, 12))
	binary.LittleEndian.PutUint64(b, uint64(center))
	binary.LittleEndian.PutUint16(b[8:], uint16(size))
	return b
}

func (s *testStream) Duration(packet []byte, prev int) (int, int) {
	if len(packet) < 12 {
		return 0, prev
	}
	size := int(binary.LittleEndian.Uint16(packet[8:])&0x7ff) &^ 3
	if size == 0 {
		return 0, prev
	}
	if prev == 0 {
		return 0, size
	}
	return prev/4 + size/4, size
}

func (s *testStream) Decode(dst []float32, packet []byte) {
	if _, size := s.Duration(packet, 0); size == 0 {
		return
	}
	center := int64(binary.LittleEndian.Uint64(packet))
	n := len(dst) / s.info.Format.Channels
	if s.has && center-int64(n) != s.last || !s.has && !s.fresh {
		s.broken++
	}
	for i := range dst {
		dst[i] = float32(center - int64(n) + int64(i/s.info.Format.Channels))
	}
	s.last, s.has, s.fresh = center, true, false
}

func (s *testStream) Lost(dst []float32) {
	for i := range dst {
		dst[i] = concealed
	}
	s.has, s.fresh = false, true
}

func (s *testStream) Reset() { s.has, s.fresh = false, true }

// testLink describes a logical stream for testFile.
type testLink struct {
	serial       uint32
	start        int64 // the granule position of the first center
	packets      int
	skip, warmup int
	trim         int64 // frames cut from the end
	early        int64 // the positions of the pages are so much less, which cuts the start
	largest      int   // bytes of a packet
	perPage      int   // packets that begin on a page, at most
	video        bool  // with another stream, whose pages are between
	noEOS        bool
	rate         int
}

// file writes links one after another, with packets and pages of random
// sizes. The sample of the first frame of every link is its granule
// position plus 1,000,000 for every link before it.
func (m *muxer) file(rnd *rand.Rand, links ...testLink) (length int64, want []float32) {
	for i, l := range links {
		base := int64(i) * 1_000_000
		if l.rate == 0 {
			l.rate = 48000
		}
		other := l.serial + 1000
		if l.video {
			m.page(other, flagBOS, 0, []byte{6}, []byte("\x80video"))
		}
		head := testHead(l.rate, 2, l.skip, l.warmup)
		m.page(l.serial, flagBOS, 0, []byte{byte(len(head))}, head)
		w := writer{m: m, serial: l.serial, rnd: rnd, video: l.video, other: other}
		comments := make([]byte, rnd.IntN(100_000))
		m.titles = append(m.titles, fmt.Sprint(len(comments)))
		w.packet(comments, 0)
		w.packet([]byte{5}, 0)
		w.flush(0)
		center := l.start
		size := 0
		inPage := 0
		for k := range l.packets {
			next := 4 << (2 * (1 + rnd.IntN(4))) // 16 to 1024
			if k == l.packets-1 {
				next = 1024 // all that is cut is in it
			}
			if k > 0 {
				center += int64(size/4 + next/4)
			}
			size = next
			g := center - l.early
			last := k == l.packets-1
			if last {
				g -= l.trim
			}
			w.packet(testPacket(base+center, size, rnd.IntN(l.largest+1)), g)
			if inPage++; inPage >= 1+rnd.IntN(l.perPage) && !last && g >= 0 {
				w.flush(0)
				inPage = 0
			}
		}
		if l.noEOS {
			w.flush(0)
		} else {
			w.flush(flagEOS)
		}
		zero := max(l.start-l.early, 0) + int64(l.skip)
		end := center - l.early - l.trim
		for g := zero; g < end; g++ {
			want = append(want, float32(base+g+l.early))
		}
		length += max(end-zero, 0)
	}
	return length, want
}

// writer puts packets in pages.
type writer struct {
	m       *muxer
	rnd     *rand.Rand
	serial  uint32
	video   bool
	other   uint32
	lacing  []byte
	body    []byte
	granule int64
	ended   bool // a packet ends in lacing
	inside  bool // the last page ended inside a packet
}

func (w *writer) packet(b []byte, granule int64) {
	for {
		if len(w.lacing) == 255 {
			w.write(0)
		}
		n := min(len(b), 255)
		w.lacing = append(w.lacing, byte(n))
		w.body = append(w.body, b[:n]...)
		b = b[n:]
		if n < 255 {
			break
		}
	}
	w.granule, w.ended = granule, true
}

func (w *writer) flush(flags byte) { w.write(flags) }

func (w *writer) write(flags byte) {
	if w.video && w.rnd.IntN(3) == 0 {
		w.m.page(w.other, 0, w.rnd.Int64N(1e6), []byte{255, 255, 7}, make([]byte, 517))
	}
	g := int64(-1)
	if w.ended {
		g = w.granule
	}
	if w.inside {
		flags |= flagContinued
	}
	w.inside = len(w.lacing) > 0 && w.lacing[len(w.lacing)-1] == 255
	w.m.page(w.serial, flags, g, w.lacing, w.body)
	w.lacing, w.body, w.ended = w.lacing[:0], w.body[:0], false
}

// forward hides the Seek of a reader, and counts what is read.
type forward struct {
	r io.Reader
	n int64
}

func (f *forward) Read(b []byte) (int, error) {
	n, err := f.r.Read(b)
	f.n += int64(n)
	return n, err
}
