// Ported from minimp3 (https://github.com/lieff/minimp3, minimp3.h, commit
// 71eb11b5cd7c22f33204188610ace5fdcb92e6c3), whose notice is:
//
//	To the extent possible under law, the author(s) have dedicated all
//	copyright and related and neighboring rights to this software to the
//	public domain worldwide.
//	This software is distributed without any warranty.
//	See <http://creativecommons.org/publicdomain/zero/1.0/>.

package mp3

import "sync"

// The decoding of Layers I and II.

// scaleInfo is the side information of a frame of Layer I or II. The arrays
// alternate the channels.
type scaleInfo struct {
	scf                [3 * 64]float32
	bands, stereoBands int
	alloc, scfCode     [64]uint8
}

// allocRange describes the bit allocation of some subbands: the table of its
// codes (an offset in allocCodes), the bits of a code and how many subbands.
type allocRange struct {
	table, bits, bands uint8
}

var (
	allocL1     = []allocRange{{76, 4, 32}}
	allocL2M2   = []allocRange{{60, 4, 4}, {44, 3, 7}, {44, 2, 19}}
	allocL2M1   = []allocRange{{0, 4, 3}, {16, 4, 8}, {32, 3, 12}, {40, 2, 7}}
	allocL2Low  = []allocRange{{44, 4, 2}, {44, 3, 10}}
	allocCodes  = [...]uint8{0, 17, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 0, 17, 18, 3, 19, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 16, 0, 17, 18, 3, 19, 4, 5, 16, 0, 17, 18, 16, 0, 17, 18, 19, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 0, 17, 18, 3, 19, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 0, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	dequantL12  [18 * 3]float32
	dequantStep = [18]float32{3, 7, 15, 31, 63, 127, 255, 511, 1023, 2047, 4095, 8191, 16383, 32767, 65535, 3, 5, 9}
	// dequantOnce makes dequantL12 on first use and not in an init, which
	// would run in every app that links the package through kit, also one
	// that plays nothing.
	dequantOnce sync.Once
)

func makeDequantL12() {
	for i, x := range dequantStep {
		dequantL12[3*i] = 9.53674316e-07 / x
		dequantL12[3*i+1] = 7.56931807e-07 / x
		dequantL12[3*i+2] = 6.00777173e-07 / x
	}
}

// allocTable returns the allocation of h's subbands and sets how many there
// are.
func (s *scaleInfo) allocTable(h header) []allocRange {
	mode := h.stereoMode()
	stereo := 32
	switch mode {
	case 3:
		stereo = 0
	case 1:
		stereo = h.modeExt()<<2 + 4
	}
	var alloc []allocRange
	switch {
	case h.layer1():
		alloc, s.bands = allocL1, 32
	case !h.mpeg1():
		alloc, s.bands = allocL2M2, 30
	default:
		kbps := h.kbps()
		if mode != 3 {
			kbps >>= 1
		}
		if kbps == 0 { // free format
			kbps = 192
		}
		alloc, s.bands = allocL2M1, 27
		if kbps < 56 {
			alloc, s.bands = allocL2Low, 8
			if h.rateBits() == 2 {
				s.bands = 12
			}
		} else if kbps >= 96 && h.rateBits() != 1 {
			s.bands = 30
		}
	}
	s.stereoBands = min(stereo, s.bands)
	return alloc
}

func (s *scaleInfo) read(h header, bs *bitReader) {
	dequantOnce.Do(makeDequantL12)
	alloc := s.allocTable(h)
	next, bits := 0, 0
	var codes []uint8
	for i := range s.bands {
		if i == next {
			next += int(alloc[0].bands)
			bits = int(alloc[0].bits)
			codes = allocCodes[alloc[0].table:]
			alloc = alloc[1:]
		}
		ba := codes[bs.bits(bits)]
		s.alloc[2*i] = ba
		if i < s.stereoBands {
			ba = codes[bs.bits(bits)]
		}
		if s.stereoBands == 0 {
			ba = 0
		}
		s.alloc[2*i+1] = ba
	}
	for i := range 2 * s.bands {
		switch {
		case s.alloc[i] == 0:
			s.scfCode[i] = 6
		case h.layer1():
			s.scfCode[i] = 2
		default:
			s.scfCode[i] = uint8(bs.bits(2))
		}
	}
	for i := range 2 * s.bands {
		var v float32
		ba := int(s.alloc[i])
		mask := 0
		if ba != 0 {
			mask = 4 + (19>>s.scfCode[i])&3
		}
		for k := range 3 {
			if mask&(4>>k) != 0 {
				b := bs.bits(6)
				v = dequantL12[ba*3-6+b%3] * float32(uint32(1)<<21>>(b/3))
			}
			s.scf[3*i+k] = v
		}
	}
	for i := s.stereoBands; i < s.bands; i++ {
		s.alloc[2*i+1] = 0
	}
}

// dequantize reads 4 groups of samples of every subband into gr, from the
// slot at on, and returns the number of slots.
func (s *scaleInfo) dequantize(gr *[2][576]float32, at int, bs *bitReader, group int) int {
	for j := range 4 {
		for i := range 2 * s.bands {
			ba := int(s.alloc[i])
			if ba == 0 {
				continue
			}
			dst := gr[i&1][i>>1*18+at+group*j:][:group]
			if ba < 17 {
				half := 1<<(ba-1) - 1
				for k := range dst {
					dst[k] = float32(bs.bits(ba) - half)
				}
				continue
			}
			mod := 2<<(ba-17) + 1 // 3, 5, 9
			code := bs.bits(mod + 2 - mod>>3)
			for k := range dst {
				dst[k] = float32(code%mod - mod/2)
				code /= mod
			}
		}
	}
	return group * 4
}

// scale applies the part-th third of the scale factors to the 12 slots of gr,
// after giving the right channel the bands that both share.
func (s *scaleInfo) scale(gr *[2][576]float32, part int) {
	copy(gr[1][s.stereoBands*18:s.bands*18], gr[0][s.stereoBands*18:])
	for i := range s.bands {
		l, r := s.scf[6*i+part], s.scf[6*i+part+3]
		lb, rb := gr[0][18*i:][:12], gr[1][18*i:][:12]
		for k := range lb {
			lb[k] *= l
			rb[k] *= r
		}
	}
}

// decodeL12 decodes the body of a frame of Layer I or II, b after its CRC,
// into out, and returns how many samples per channel it wrote: fewer than the
// frame's if it ends before its data does.
func (d *frameDecoder) decodeL12(h header, b []byte, out []float32) int {
	bs := newBitReader(b)
	s := &d.scale
	s.read(h, &bs)
	group := 3
	if h.layer1() {
		group = 1
	}
	nch := h.channels()
	slots, done := 0, 0
	d.gr = [2][576]float32{}
	for part := range 3 {
		slots += s.dequantize(&d.gr, slots, &bs, group)
		if bs.pos > bs.limit {
			break
		}
		if slots == 12 {
			slots = 0
			s.scale(&d.gr, part)
			d.synthGranule(12, nch, out[done*nch:])
			d.gr = [2][576]float32{}
			done += 384
		}
	}
	return done
}
