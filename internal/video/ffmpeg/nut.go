package ffmpeg

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
)

// What comes out is NUT (https://ffmpeg.org/nut.html), FFmpeg's own container: of those
// that it writes to a pipe, the one that takes raw pictures and samples with their times
// and gives each out at once. Matroska gives one out with the next.

// The flags of a frame.
const (
	nutCodedPTS  = 1 << 3
	nutStream    = 1 << 4
	nutSizeMSB   = 1 << 5
	nutChecksum  = 1 << 6
	nutReserved  = 1 << 7
	nutSideData  = 1 << 8
	nutHeaderIdx = 1 << 10
	nutMatchTime = 1 << 11
	nutCoded     = 1 << 12
	nutInvalid   = 1 << 13
)

const (
	nutMagic = "nut/multimedia container\x00"
	nutMain  = 0x4e4d7a561f5f04ad
	nutTrack = 0x4e5311405bf2f9db
	nutSync  = 0x4e4be4adeeca4569
)

var errNUT = errors.New("what ffmpeg writes is not understood")

// nut reads the frames of a stream with one track.
type nut struct {
	r     *bufio.Reader
	codes [256]nutCode
	bases [][2]uint64 // the units of time, in seconds: a fraction
	elide [][]byte    // what the frames of an index begin with, which they leave out
	// base is that of the track, and shift how many bits a short time has.
	base  int
	shift uint
	last  int64

	// Of a track of sound, and of one of video.
	rate, channels int
	width, height  int
}

// nutCode is what the first byte of a frame stands for.
type nutCode struct {
	flags, mul, lsb, reserved, header uint64
	delta                             int64
}

func newNUT(r io.Reader) *nut { return &nut{r: bufio.NewReaderSize(r, 4096)} }

// field reads the fields of a header in memory.
type field struct {
	b   []byte
	bad bool
}

func (f *field) ReadByte() (byte, error) {
	if len(f.b) == 0 {
		f.bad = true
		return 0, io.ErrUnexpectedEOF
	}
	c := f.b[0]
	f.b = f.b[1:]
	return c, nil
}

func (f *field) v() uint64 {
	v, err := vlc(f)
	f.bad = f.bad || err != nil
	return v
}

func (f *field) s() int64 { return signed(f.v()) }

func (f *field) bytes() []byte {
	n := f.v()
	if n > uint64(len(f.b)) {
		f.bad = true
		return nil
	}
	b := f.b[:n]
	f.b = f.b[n:]
	return b
}

// vlc reads a number of 7 bits a byte.
func vlc(r io.ByteReader) (v uint64, err error) {
	for range 10 {
		c, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		v = v<<7 | uint64(c&127)
		if c < 128 {
			return v, nil
		}
	}
	return 0, errNUT
}

func signed(v uint64) int64 {
	v++
	if v&1 == 1 {
		return -int64(v >> 1)
	}
	return int64(v >> 1)
}

// next reads up to the data of a frame, whose size and time it returns, this one in units
// of 100 ns, with the bytes that its data begins with and that are not in the stream. The
// caller reads the rest. At the end the error is io.EOF.
func (n *nut) next() (size int, pts int64, head []byte, err error) {
	for {
		c, err := n.r.ReadByte()
		if err != nil {
			return 0, 0, nil, err
		}
		switch {
		case c == 'n' && n.bases == nil:
			b := make([]byte, len(nutMagic)-1)
			if _, err := io.ReadFull(n.r, b); err != nil || string(b) != nutMagic[1:] {
				return 0, 0, nil, errNUT
			}
		case c == 'N':
			if err := n.packet(); err != nil {
				return 0, 0, nil, unexpected(err)
			}
		default:
			size, pts, head, err = n.frame(n.codes[c])
			return size, pts, head, unexpected(err)
		}
	}
}

func unexpected(err error) error {
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}

func (n *nut) frame(c nutCode) (size int, pts int64, head []byte, err error) {
	v := func() (x uint64) {
		if err == nil {
			x, err = vlc(n.r)
		}
		return x
	}
	flags := c.flags
	if flags&nutCoded != 0 {
		flags ^= v()
	}
	if flags&nutStream != 0 {
		v()
	}
	pts = n.last + c.delta
	if flags&nutCodedPTS != 0 {
		if x := v(); x < 1<<n.shift { // the low bits, of the nearest time to the last one
			mask := int64(1)<<n.shift - 1
			from := n.last - mask/2
			pts = (int64(x)-from)&mask + from
		} else {
			pts = int64(x - 1<<n.shift)
		}
	}
	total := c.lsb
	if flags&nutSizeMSB != 0 {
		total += c.mul * v()
	}
	if flags&nutMatchTime != 0 {
		v()
	}
	index := c.header
	if flags&nutHeaderIdx != 0 {
		index = v()
	}
	reserved := c.reserved
	if flags&nutReserved != 0 {
		reserved = v()
	}
	for range min(reserved, 64) {
		v()
	}
	if flags&nutChecksum != 0 && err == nil {
		_, err = n.r.Discard(4)
	}
	if err != nil {
		return 0, 0, nil, err
	}
	if n.base >= len(n.bases) || flags&(nutInvalid|nutSideData) != 0 || total > maxFrame || index > uint64(len(n.elide)) {
		return 0, 0, nil, errNUT
	}
	if total <= 4096 && index > 0 {
		head = n.elide[index-1]
	}
	if len(head) > int(total) {
		return 0, 0, nil, errNUT
	}
	n.last = pts
	// A track of sound counts in samples, whatever it is asked.
	return int(total), rescale(uint64(max(pts, 0)), n.bases[n.base], [2]uint64{1, 1e7}), head, nil
}

// packet reads one that is not a frame, after its first byte.
func (n *nut) packet() error {
	var b [7]byte
	if _, err := io.ReadFull(n.r, b[:]); err != nil {
		return err
	}
	code := 'N'<<56 | uint64(b[0])<<48 | uint64(b[1])<<40 | uint64(binary.BigEndian.Uint32(b[2:]))<<8 | uint64(b[6])
	size, err := vlc(n.r)
	if err != nil {
		return err
	}
	if size > 1<<20 {
		return errNUT
	}
	if size > 4096 {
		if _, err := n.r.Discard(4); err != nil {
			return err
		}
	}
	f := &field{b: make([]byte, size)}
	if _, err := io.ReadFull(n.r, f.b); err != nil {
		return err
	}
	switch code {
	case nutMain:
		n.main(f)
	case nutTrack:
		n.track(f)
	case nutSync:
		// The time that those of the frames count from.
		t := f.v()
		if k := uint64(len(n.bases)); n.base < len(n.bases) {
			n.last = rescale(t/k, n.bases[t%k], n.bases[n.base])
		}
	}
	if f.bad {
		return errNUT
	}
	return nil
}

func (n *nut) main(f *field) {
	version := f.v()
	if version > 3 {
		f.v()
	}
	f.v() // the tracks
	f.v()
	count := f.v()
	if version < 2 || count == 0 || count > 16 {
		f.bad = true
		return
	}
	n.bases = nil
	for range count {
		num, den := f.v(), f.v()
		if num == 0 || den == 0 || num >= 1<<31 || den >= 1<<31 {
			f.bad = true
			return
		}
		n.bases = append(n.bases, [2]uint64{num, den})
	}
	c := nutCode{mul: 1}
	for i := 0; i < 256 && !f.bad; {
		c.flags = f.v()
		fields := f.v()
		opt := func(k uint64, or uint64) uint64 {
			if fields > k {
				return f.v()
			}
			return or
		}
		if fields > 0 {
			c.delta = f.s()
		}
		c.mul = opt(1, c.mul)
		opt(2, 0)
		c.lsb = opt(3, 0)
		c.reserved = opt(4, 0)
		times := opt(5, c.mul-c.lsb)
		if fields > 6 {
			f.s()
		}
		c.header = opt(7, c.header)
		for k := uint64(8); k < fields && !f.bad; k++ {
			f.v()
		}
		if times == 0 || times > 256 {
			f.bad = true
		}
		for ; times > 0 && i < 256; i++ {
			if i == 'N' {
				n.codes[i] = nutCode{flags: nutInvalid}
				continue
			}
			n.codes[i] = c
			c.lsb++
			times--
		}
	}
	n.elide = nil
	for range min(f.v(), 128) {
		n.elide = append(n.elide, f.bytes())
	}
}

func (n *nut) track(f *field) {
	f.v()
	class := f.v()
	f.bytes() // the format
	n.base = int(f.v() & 0xff)
	n.shift = uint(f.v())
	f.v()
	f.v()
	f.v()
	f.bytes()
	if n.base >= len(n.bases) || n.shift > 16 {
		f.bad = true
		return
	}
	if class == 0 {
		n.width, n.height = int(min(f.v(), 1<<16)), int(min(f.v(), 1<<16))
	}
	if class == 1 {
		num, den := f.v(), f.v()
		n.channels = int(f.v() & 0xff)
		if num == 0 || den == 0 || num/den > 1<<20 || n.channels == 0 {
			f.bad = true
			return
		}
		n.rate = int(num / den)
	}
}

// rescale converts a time between units, rounded down.
func rescale(t uint64, from, to [2]uint64) int64 {
	if from == to {
		return int64(t)
	}
	num, den := from[0]*to[1], from[1]*to[0]
	return int64(t/den*num + t%den*num/den)
}
