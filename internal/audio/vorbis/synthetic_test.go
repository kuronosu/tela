package vorbis

import (
	"bytes"
	"encoding/binary"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/kuronosu/tela/internal/audio/ogg"
)

// No encoder in use makes floors of type 0 or residues of type 0, and
// libvorbis leaves most of what a setup may say alone. These tests make
// streams with them out of random bits, which ffmpeg decoded for the
// references. See testdata/README.md.

// bitWriter is the opposite of bitReader.
type bitWriter struct {
	out  []byte
	bits uint
}

func (w *bitWriter) write(v uint32, n uint) {
	for ; n > 0; n-- {
		if w.bits%8 == 0 {
			w.out = append(w.out, 0)
		}
		w.out[len(w.out)-1] |= byte(v&1) << (w.bits % 8)
		w.bits++
		v >>= 1
	}
}

// packFloat is the opposite of float32Unpack, for mantissa * 2^exponent.
func packFloat(mantissa, exponent int) uint32 {
	sign := uint32(0)
	if mantissa < 0 {
		mantissa, sign = -mantissa, 1<<31
	}
	return sign | uint32(exponent+788)<<21 | uint32(mantissa)
}

// book writes a codebook of 2^bits entries, all with codewords of that
// length. lookup is the lookup type.
func (w *bitWriter) book(rnd *rand.Rand, dim, bits, lookup int, minimum, delta uint32, valueBits uint, sequence bool) {
	entries := 1 << bits
	w.write(codebookPattern, 24)
	w.write(uint32(dim), 16)
	w.write(uint32(entries), 24)
	switch rnd.IntN(2) {
	case 0: // ordered
		w.write(1, 1)
		w.write(uint32(bits-1), 5)
		w.write(uint32(entries), ilog(entries))
	default:
		w.write(0, 1)
		w.write(0, 1)
		for range entries {
			w.write(uint32(bits-1), 5)
		}
	}
	w.write(uint32(lookup), 4)
	if lookup == 0 {
		return
	}
	w.write(minimum, 32)
	w.write(delta, 32)
	w.write(uint32(valueBits-1), 4)
	if sequence {
		w.write(1, 1)
	} else {
		w.write(0, 1)
	}
	n := entries * dim
	if lookup == 1 {
		n = lookup1Values(entries, dim)
	}
	for range n {
		w.write(rnd.Uint32(), valueBits)
	}
}

// synthetic returns the packets of a stream whose setup has the features
// below and whose audio is random bits.
type synthetic struct {
	name     string
	channels int
	floor    int
	order    int // of a floor of type 0
	residue  int
	dim      int // of the books of the residue
	lookup   int
	sequence bool
	submaps  bool
}

var synthetics = []synthetic{
	{name: "floor0-even", channels: 1, floor: 0, order: 8, residue: 1, dim: 4, lookup: 1},
	{name: "floor0-odd", channels: 2, floor: 0, order: 9, residue: 2, dim: 2, lookup: 1, sequence: true},
	{name: "residue0", channels: 2, floor: 1, residue: 0, dim: 4, lookup: 1, sequence: true},
	{name: "lookup2", channels: 2, floor: 1, residue: 2, dim: 3, lookup: 2},
	{name: "submaps", channels: 3, floor: 1, residue: 1, dim: 2, lookup: 1, submaps: true},
}

func (s *synthetic) packets() [][]byte {
	rnd := rand.New(rand.NewPCG(uint64(len(s.name)), uint64(s.residue)))
	head := []byte("\x01vorbis\x00\x00\x00\x00")
	head = append(head, byte(s.channels))
	head = binary.LittleEndian.AppendUint32(head, 48000)
	head = append(head, make([]byte, 12)...)
	head = append(head, 10<<4|8, 1) // blocks of 256 and 1024

	w := &bitWriter{out: []byte("\x05vorbis"), bits: 7 * 8}
	w.write(4-1, 8)
	w.book(rnd, 1, 6, 0, 0, 0, 0, false)                                                // 0: scalars under 64
	w.book(rnd, s.dim, 5, s.lookup, packFloat(-3, -5), packFloat(1, -5), 3, s.sequence) // 1: the residue
	w.book(rnd, 2, 4, 0, 0, 0, 0, false)                                                // 2: classes of 2 partitions
	w.book(rnd, 2, 4, 1, packFloat(9, -5), packFloat(1, -6), 2, true)                   // 3: line spectral pairs, rising
	w.write(0, 6)
	w.write(0, 16)
	w.write(0, 6) // a floor
	w.write(uint32(s.floor), 16)
	if s.floor == 0 {
		w.write(uint32(s.order), 8)
		w.write(48000, 16)
		w.write(128, 16) // the size of the Bark map
		w.write(5, 6)    // bits of the amplitude
		w.write(60, 8)   // dB
		w.write(0, 4)
		w.write(3, 8)
	} else {
		w.write(2, 5) // partitions, of classes 0 and 1
		w.write(0, 4)
		w.write(1, 4)
		w.write(3-1, 3) // 3 points, without subclasses
		w.write(0, 2)
		w.write(0+1, 8)
		w.write(2-1, 3) // 2 points, of 2 subclasses: none and the book 0
		w.write(1, 2)
		w.write(0, 8)
		w.write(0, 8)
		w.write(0+1, 8)
		w.write(1, 2) // the multiplier 2
		w.write(9, 4)
		for _, x := range []uint32{100, 20, 300, 200, 50} {
			w.write(x, 9)
		}
	}
	w.write(0, 6) // a residue
	w.write(uint32(s.residue), 16)
	w.write(8, 24)
	w.write(uint32(300*s.channels), 24)
	w.write(16-1, 24)
	w.write(4-1, 6)
	w.write(2, 8)
	for _, cascade := range []uint32{0, 1, 3, 2} {
		w.write(cascade, 3)
		w.write(0, 1)
	}
	for range 4 { // books in all
		w.write(1, 8)
	}
	w.write(0, 6) // a mapping
	w.write(0, 16)
	if s.submaps {
		w.write(1, 1)
		w.write(2-1, 4)
	} else {
		w.write(0, 1)
	}
	if s.channels > 1 {
		w.write(1, 1) // the channels 0 and 1 are coupled
		w.write(0, 8)
		w.write(0, ilog(s.channels-1))
		w.write(1, ilog(s.channels-1))
	} else {
		w.write(0, 1)
	}
	w.write(0, 2)
	if s.submaps {
		for ch := range s.channels {
			w.write(uint32(ch%2), 4)
		}
		w.write(0, 8+8+8)
	}
	w.write(0, 8+8+8)
	w.write(2-1, 6) // modes: short and long
	w.write(0, 1+16+16+8)
	w.write(1, 1)
	w.write(0, 16+16+8)
	w.write(1, 1)

	comment := append([]byte("\x03vorbis"), 0, 0, 0, 0, 0, 0, 0, 0, 1)
	packets := [][]byte{head, comment, w.out}
	for i := range 40 {
		long := i%5 < 3
		b := make([]byte, 800) // more than it takes
		for k := range b {
			b[k] = byte(rnd.Uint32())
		}
		// The type, the mode, and the long blocks before and after.
		b[0] = b[0] &^ 15
		if long {
			b[0] |= 2
			if i == 0 || (i-1)%5 < 3 {
				b[0] |= 4
			}
			if (i+1)%5 < 3 {
				b[0] |= 8
			}
		}
		packets = append(packets, b)
	}
	return packets
}

// file puts packets in pages, one in each.
func file(packets [][]byte) []byte {
	var out []byte
	d := new(stream)
	granule, prev := 0, 0
	for i, p := range packets {
		n := 0
		if i < 3 {
			if _, err := d.Header(i, p); err != nil {
				panic(err)
			}
		} else {
			n, prev = d.Duration(p, prev)
		}
		granule += n
		flags := byte(0)
		if i == 0 {
			flags = 2
		} else if i == len(packets)-1 {
			flags = 4
		}
		page := append([]byte("OggS\x00"), flags)
		page = binary.LittleEndian.AppendUint64(page, uint64(granule))
		page = binary.LittleEndian.AppendUint32(page, 1)
		page = binary.LittleEndian.AppendUint32(page, uint32(i))
		page = append(page, 0, 0, 0, 0, byte(len(p)/255+1))
		for n := len(p); ; n -= 255 {
			page = append(page, byte(min(n, 255)))
			if n < 255 {
				break
			}
		}
		page = append(page, p...)
		c := uint32(0)
		for _, v := range page {
			c ^= uint32(v) << 24
			for range 8 {
				c = c<<1 ^ (0x04c11db7 & -(c >> 31))
			}
		}
		binary.LittleEndian.PutUint32(page[22:], c)
		out = append(out, page...)
	}
	return out
}

// The samples from the 5000 on are the ones of libvorbis, in its order of the
// channels.
func TestSynthetic(t *testing.T) {
	for i := range synthetics {
		s := &synthetics[i]
		t.Run(s.name, func(t *testing.T) {
			data := file(s.packets())
			// For ffmpeg, with the flag -artifacts.
			if err := os.WriteFile(filepath.Join(t.ArtifactDir(), s.name+".ogg"), data, 0o666); err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile("testdata/" + s.name + ".f32")
			if err != nil {
				t.Fatal(err)
			}
			d, err := NewDecoder(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			if err := d.SeekFrame(5000); err != nil {
				t.Fatal(err)
			}
			got := make([]float32, 512*s.channels)
			for n := 0; n < len(got); {
				k, err := d.Read(got[n:])
				if err != nil {
					t.Fatal(err)
				}
				n += k * s.channels
			}
			order := ogg.ChannelOrder(s.channels)
			most, level := 0., 0.
			for i := range 512 {
				for c := range s.channels {
					k := i*s.channels + int(order[c])
					want := float64(math.Float32frombits(binary.LittleEndian.Uint32(b[4*k:])))
					most = max(most, math.Abs(float64(got[i*s.channels+c])-want))
					level = max(level, math.Abs(want))
				}
			}
			t.Logf("the largest difference is %.2g of %.2g", most, level)
			if most > 2e-5*level || level < .001 {
				t.Error("want up to 2e-5 of the largest sample")
			}
		})
	}
}
