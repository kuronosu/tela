// Ported from minimp3 (https://github.com/lieff/minimp3, minimp3.h, commit
// 71eb11b5cd7c22f33204188610ace5fdcb92e6c3), whose notice is:
//
//	To the extent possible under law, the author(s) have dedicated all
//	copyright and related and neighboring rights to this software to the
//	public domain worldwide.
//	This software is distributed without any warranty.
//	See <http://creativecommons.org/publicdomain/zero/1.0/>.

package mp3

import "encoding/binary"

// header is the 4 bytes that start an MPEG audio frame.
type header [4]byte

const (
	headerSize = 4
	// maxFreeFrame is the longest free format frame accepted, without its
	// padding: 640 kbit/s at 32 kHz, LAME's most (minimp3 stops at 2304).
	maxFreeFrame = 2880
	// maxFrame is the longest frame: free format, or 160 kbit/s of MPEG-2.5
	// Layer II at 8 kHz.
	maxFrame = maxFreeFrame + 4
	// maxSamples is the most frames of PCM in an MPEG frame.
	maxSamples = 1152
)

func (h header) mono() bool       { return h[3]&0xC0 == 0xC0 }
func (h header) msStereo() bool   { return h[3]&0xE0 == 0x60 } // without intensity
func (h header) testMS() bool     { return h[3]&0x20 != 0 }
func (h header) testI() bool      { return h[3]&0x10 != 0 }
func (h header) stereoMode() int  { return int(h[3]>>6) & 3 }
func (h header) modeExt() int     { return int(h[3]>>4) & 3 }
func (h header) freeFormat() bool { return h[2]&0xF0 == 0 }
func (h header) crc() bool        { return h[1]&1 == 0 }
func (h header) mpeg1() bool      { return h[1]&8 != 0 }
func (h header) layerBits() int   { return int(h[1]>>1) & 3 } // 4 - the layer
func (h header) layer1() bool     { return h[1]&6 == 6 }
func (h header) layer3() bool     { return h[1]&6 == 2 }
func (h header) rateBits() int    { return int(h[2]>>2) & 3 }

// rateIndex is the rate as an index: 11025, 12000, 8000, 22050, 24000, 16000,
// 44100, 48000, 32000.
func (h header) rateIndex() int {
	return h.rateBits() + (int(h[1]>>3)&1+int(h[1]>>4)&1)*3
}

// valid reports whether h can be a header.
func (h header) valid() bool {
	return h[0] == 0xff &&
		(h[1]&0xF0 == 0xf0 || h[1]&0xFE == 0xe2) &&
		h.layerBits() != 0 && h[2]>>4 != 15 && h.rateBits() != 3
}

// matches reports whether o is a valid header of the stream of h: of the same
// version, layer and rate, and of free format or not as it is.
func (h header) matches(o header) bool {
	return o.valid() &&
		(h[1]^o[1])&0xFE == 0 &&
		(h[2]^o[2])&0x0C == 0 &&
		h.freeFormat() == o.freeFormat()
}

// halfRate holds half the bit rates, by MPEG-1 or not, layer (III, II, I) and
// index.
var halfRate = [2][3][15]uint8{
	{
		{0, 4, 8, 12, 16, 20, 24, 28, 32, 40, 48, 56, 64, 72, 80},
		{0, 4, 8, 12, 16, 20, 24, 28, 32, 40, 48, 56, 64, 72, 80},
		{0, 16, 24, 28, 32, 40, 48, 56, 64, 72, 80, 88, 96, 112, 128},
	},
	{
		{0, 16, 20, 24, 28, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160},
		{0, 16, 24, 28, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192},
		{0, 16, 32, 48, 64, 80, 96, 112, 128, 144, 160, 176, 192, 208, 224},
	},
}

// kbps is the bit rate, 0 in free format.
func (h header) kbps() int {
	v := 0
	if h.mpeg1() {
		v = 1
	}
	return 2 * int(halfRate[v][h.layerBits()-1][h[2]>>4])
}

func (h header) rate() int {
	hz := [3]int{44100, 48000, 32000}[h.rateBits()]
	if !h.mpeg1() {
		hz >>= 1
	}
	if h[1]&0x10 == 0 {
		hz >>= 1
	}
	return hz
}

func (h header) channels() int {
	if h.mono() {
		return 1
	}
	return 2
}

// samples is the number of samples per channel of the frame.
func (h header) samples() int {
	switch {
	case h.layer1():
		return 384
	case h[1]&14 == 2: // Layer III of MPEG-2 and 2.5
		return 576
	}
	return 1152
}

func (h header) padding() int {
	switch {
	case h[2]&2 == 0:
		return 0
	case h.layer1():
		return 4
	}
	return 1
}

// size is the length of the frame with its header and padding. free is that
// of a frame of free format without its padding.
func (h header) size(free int) int {
	n := h.samples() * h.kbps() * 125 / h.rate()
	if h.layer1() {
		n &^= 3 // whole slots
	}
	if n == 0 {
		n = free
	}
	return n + h.padding()
}

// sideInfoSize is the length of the side information of Layer III.
func (h header) sideInfoSize() int {
	switch {
	case h.mpeg1() && !h.mono():
		return 32
	case h.mpeg1() || !h.mono():
		return 17
	}
	return 9
}

// mainData is where the main data of a frame starts: after the header, the
// CRC and, in Layer III, the side information.
func (h header) mainData() int {
	n := headerSize
	if h.crc() {
		n += 2
	}
	if h.layer3() {
		n += h.sideInfoSize()
	}
	return n
}

// bitReader reads bits from buf up to limit, a position in bits. Past it, it
// reads zeros and pos goes on.
type bitReader struct {
	buf        []byte
	pos, limit int
}

func newBitReader(b []byte) bitReader { return bitReader{buf: b, limit: len(b) * 8} }

// bits reads n bits, at most 16.
func (b *bitReader) bits(n int) int {
	p := b.pos
	b.pos += n
	if n == 0 || b.pos > b.limit {
		return 0
	}
	i := p >> 3
	if i+4 <= len(b.buf) {
		return int(binary.BigEndian.Uint32(b.buf[i:]) << (p & 7) >> (32 - n))
	}
	var v uint32
	for k := range 4 {
		v <<= 8
		if i+k < len(b.buf) {
			v |= uint32(b.buf[i+k])
		}
	}
	return int(v << (p & 7) >> (32 - n))
}
