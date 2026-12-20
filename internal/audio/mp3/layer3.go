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
	"encoding/binary"
	"sync"
)

// The decoding of Layer III up to the filter bank.

const (
	maxReservoir = 511 // bytes
	blockShort   = 2
	blockStop    = 3
	// mdPadding is what may be read past the main data: the Huffman decoder
	// reads 8 bytes at a time and notices its end after a whole codeword.
	mdPadding = 16
)

// granule is the side information of one channel of a granule.
type granule struct {
	bands            *[40]uint8 // or the first 23
	part23Length     int
	bigValues        int
	scalefacCompress int
	globalGain       int
	blockType        int
	mixed            bool
	longBands        int
	shortBands       int
	tableSelect      [3]uint8
	regionCount      [3]uint8
	subblockGain     [3]uint8
	preflag          bool
	scalefacScale    int
	count1Table      bool
	scfsi            int
}

// longBands40 is bandsLong in the arrays that [granule.bands] points to.
// bandsOnce makes it on first use and not in an init, which would run in
// every app that links the package through kit, also one that plays nothing.
var (
	longBands40 [8][40]uint8
	bandsOnce   sync.Once
)

func makeLongBands40() {
	for i := range bandsLong {
		copy(longBands40[i][:], bandsLong[i][:])
	}
}

// readSideInfo reads the side information of a frame into gr and returns how
// far back its main data begins and the bits it has, or ok = false if it
// cannot be.
func readSideInfo(bs *bitReader, gr *[4]granule, h header) (begin, bits int, ok bool) {
	bandsOnce.Do(makeLongBands40)
	nch := h.channels()
	count := nch
	scfsi := 0
	rate := h.rateIndex()
	if rate != 0 {
		rate--
	}
	if h.mpeg1() {
		count *= 2
		begin = bs.bits(9)
		scfsi = bs.bits(7 + count)
	} else {
		begin = bs.bits(8+count) >> count
	}
	for i := range count {
		g := &gr[i]
		if nch == 1 {
			scfsi <<= 4
		}
		g.part23Length = bs.bits(12)
		bits += g.part23Length
		g.bigValues = bs.bits(9)
		if g.bigValues > 288 {
			return 0, 0, false
		}
		g.globalGain = bs.bits(8)
		if h.mpeg1() {
			g.scalefacCompress = bs.bits(4)
		} else {
			g.scalefacCompress = bs.bits(9)
		}
		g.bands = &longBands40[rate]
		g.longBands, g.shortBands = 22, 0
		var tables int
		if bs.bits(1) != 0 {
			g.blockType = bs.bits(2)
			if g.blockType == 0 {
				return 0, 0, false
			}
			g.mixed = bs.bits(1) != 0
			g.regionCount = [3]uint8{7, 255, 255}
			if g.blockType == blockShort {
				scfsi &= 0x0F0F
				if g.mixed {
					g.bands = &bandsMixed[rate]
					g.longBands, g.shortBands = 6, 30
					if h.mpeg1() {
						g.longBands = 8
					}
				} else {
					g.regionCount[0] = 8
					g.bands = &bandsShort[rate]
					g.longBands, g.shortBands = 0, 39
				}
			}
			tables = bs.bits(10) << 5
			for k := range g.subblockGain {
				g.subblockGain[k] = uint8(bs.bits(3))
			}
		} else {
			g.blockType = 0
			g.mixed = false
			tables = bs.bits(15)
			g.regionCount[0] = uint8(bs.bits(4))
			g.regionCount[1] = uint8(bs.bits(3))
			g.regionCount[2] = 255
		}
		g.tableSelect = [3]uint8{uint8(tables >> 10), uint8(tables >> 5 & 31), uint8(tables & 31)}
		if h.mpeg1() {
			g.preflag = bs.bits(1) != 0
		} else {
			g.preflag = g.scalefacCompress >= 500
		}
		g.scalefacScale = bs.bits(1)
		g.count1Table = bs.bits(1) != 0
		g.scfsi = scfsi >> 12 & 15
		scfsi <<= 4
	}
	if bs.pos > bs.limit || bits+bs.pos > bs.limit+begin*8 {
		return 0, 0, false
	}
	return begin, bits, true
}

// readScalefactors reads the scale factors of a channel into scf. ist has
// those of its previous granule, which scfsi may repeat, and gets these, with
// 255 for an illegal intensity position.
func readScalefactors(scf *[40]uint8, ist *[40]uint8, size *[4]uint8, count []uint8, bs *bitReader, scfsi int) {
	at := 0
	for i := 0; i < 4 && count[i] != 0; i++ {
		n := int(count[i])
		s, p := scf[at:at+n], ist[at:at+n]
		bits := int(size[i])
		switch {
		case scfsi&8 != 0:
			copy(s, p)
		case bits == 0:
			clear(s)
			clear(p)
		default:
			illegal := -1
			if scfsi < 0 {
				illegal = 1<<bits - 1
			}
			for k := range s {
				v := bs.bits(bits)
				s[k] = uint8(v)
				p[k] = uint8(v)
				if v == illegal {
					p[k] = 255
				}
			}
		}
		at += n
		scfsi *= 2
	}
	scf[at], scf[at+1], scf[at+2] = 0, 0, 0
}

// ldexpQ2 is y * 2^(-e/4), for e >= 0.
func ldexpQ2(y float32, e int) float32 {
	frac := [4]float32{9.31322575e-10, 7.83145814e-10, 6.58544508e-10, 5.53767716e-10}
	for {
		n := min(30*4, e)
		y *= frac[n&3] * float32(uint32(1)<<30>>(n>>2))
		if e -= n; e <= 0 {
			return y
		}
	}
}

var (
	scfPartitions = [3][28]uint8{
		{6, 5, 5, 5, 6, 5, 5, 5, 6, 5, 7, 3, 11, 10, 0, 0, 7, 7, 7, 0, 6, 6, 6, 3, 8, 8, 5, 0},
		{8, 9, 6, 12, 6, 9, 9, 9, 6, 9, 12, 6, 15, 18, 0, 0, 6, 15, 12, 0, 6, 12, 9, 6, 6, 18, 9, 0},
		{9, 9, 6, 12, 9, 9, 9, 9, 9, 9, 12, 6, 18, 18, 0, 0, 12, 12, 12, 0, 12, 9, 9, 6, 15, 12, 9, 0},
	}
	scfcDecode = [16]uint8{0, 1, 2, 3, 12, 5, 6, 7, 9, 10, 11, 13, 14, 15, 18, 19}
	scfMod     = [6 * 4]uint8{5, 5, 4, 4, 5, 5, 4, 1, 4, 3, 1, 1, 5, 6, 6, 1, 4, 4, 4, 1, 4, 3, 1, 1}
	preamp     = [10]uint8{1, 1, 1, 1, 2, 2, 3, 3, 3, 2}
)

// decodeScalefactors reads the scale factors of channel ch and sets in
// d.scf the gain of every band.
func (d *frameDecoder) decodeScalefactors(h header, g *granule, ch int, bs *bitReader) {
	part := 0
	if g.shortBands != 0 {
		part++
	}
	if g.longBands == 0 {
		part++
	}
	counts := scfPartitions[part][:]
	var size [4]uint8
	var iscf [40]uint8
	scfsi := g.scfsi
	if h.mpeg1() {
		p := scfcDecode[g.scalefacCompress]
		size = [4]uint8{p >> 2, p >> 2, p & 3, p & 3}
	} else {
		ist := 0
		if h.testI() && ch == 1 {
			ist = 1
		}
		k := ist * 3 * 4
		for sfc := g.scalefacCompress >> ist; sfc >= 0; k += 4 {
			mod := 1
			for i := 3; i >= 0; i-- {
				m := int(scfMod[k+i])
				size[i] = uint8(sfc / mod % m)
				mod *= m
			}
			sfc -= mod
		}
		counts = counts[k:]
		scfsi = -16
	}
	readScalefactors(&iscf, &d.ist[ch], &size, counts, bs, scfsi)

	shift := g.scalefacScale + 1
	if g.shortBands != 0 {
		for i := 0; i < g.shortBands; i += 3 {
			for k := range 3 {
				iscf[g.longBands+i+k] += g.subblockGain[k] << (3 - shift)
			}
		}
	} else if g.preflag {
		for i, v := range preamp {
			iscf[11+i] += v
		}
	}

	const maxScf = (255 - 4 - 210 + 3) &^ 3
	gainExp := g.globalGain - 4 - 210
	if h.msStereo() {
		gainExp -= 2
	}
	gain := ldexpQ2(1<<(maxScf/4), maxScf-gainExp)
	for i := range g.longBands + g.shortBands {
		d.scf[i] = ldexpQ2(gain, int(iscf[i])<<shift)
	}
}

// pow43Big is x^(4/3), for 0 <= x < 8207.
func pow43Big(x int) float32 {
	if x < 129 {
		return pow43[16+x]
	}
	mult := float32(256)
	if x < 1024 {
		mult = 16
		x <<= 3
	}
	sign := 2 * x & 64
	frac := float32(x&63-sign) / float32(x&^63+sign)
	return pow43[16+(x+sign)>>6] * (1 + frac*((4.0/3)+frac*(2.0/9))) * mult
}

// huffman decodes the spectrum of a channel from bs up to the bit limit into
// dst, which is zero, scaled by d.scf.
//
// minimp3 keeps 32 bits in a cache and refills it byte by byte. This reads 64
// bits at the position of every codeword instead, which hold the longest one
// (19 bits) with the linbits and the signs of its two values (28); mdPadding
// keeps that inside the array.
func (d *frameDecoder) huffman(dst *[576]float32, g *granule, bs *bitReader, limit int) {
	md := bs.buf
	pos := bs.pos
	bands := g.bands
	sfb, di := 0, 0 // the next band, the next value
	var one float32
	big := g.bigValues

	for region := 0; big > 0 && pos <= limit; region++ {
		table := g.tableSelect[region]
		left := int(g.regionCount[region])
		codebook := huffTabs[huffIndex[table]:]
		lin := uint(linbits[table]) & 31
		for {
			np := int(bands[sfb]) / 2
			one = d.scf[sfb]
			sfb++
			for n := min(big, np); n > 0 && pos <= limit; n-- {
				cache := binary.BigEndian.Uint64(md[pos>>3:]) << (pos & 7)
				w := uint(5)
				leaf := int(codebook[cache>>(64-5)])
				used := uint(0)
				for leaf < 0 {
					cache <<= w
					used += w
					w = uint(leaf & 7)
					leaf = int(codebook[int(cache>>(64-w))-leaf>>3])
				}
				w = uint(leaf>>8) & 63
				cache <<= w
				used += w
				out := dst[di : di+2 : di+2]
				for j := range out {
					v := leaf & 15
					if v == 15 && lin != 0 {
						v += int(cache >> (64 - lin))
						cache <<= lin
						used += lin + 1
						x := one * pow43Big(v)
						if int64(cache) < 0 {
							x = -x
						}
						out[j] = x
						cache <<= 1
					} else {
						out[j] = pow43[16+v-16*int(cache>>63)] * one
						if v != 0 {
							cache <<= 1
							used++
						}
					}
					leaf >>= 4
				}
				pos += int(used)
				di += 2
			}
			big -= np
			left--
			if big <= 0 || left < 0 {
				break
			}
		}
	}

	// The quadruples of -1, 0 and 1. np counts the pairs left of the band.
	codebook := huffCount1A[:]
	if g.count1Table {
		codebook = huffCount1B[:]
	}
	for np := 1 - big; pos <= limit; di += 4 {
		cache := binary.BigEndian.Uint64(md[pos>>3:]) << (pos & 7)
		leaf := codebook[cache>>60]
		if leaf&8 == 0 {
			leaf = codebook[int(leaf>>3)+int(cache<<4>>(64-leaf&3))]
		}
		cache <<= leaf & 7
		pos += int(leaf & 7)
		if pos > limit {
			break
		}
		for j := range 4 {
			if j&1 == 0 {
				if np--; np == 0 {
					if np = int(bands[sfb]) / 2; np == 0 {
						bs.pos = limit
						return
					}
					one = d.scf[sfb]
					sfb++
				}
			}
			if leaf&(128>>j) != 0 {
				if int64(cache) < 0 {
					dst[di+j] = -one
				} else {
					dst[di+j] = one
				}
				cache <<= 1
				pos++
			}
		}
	}
	bs.pos = limit
}

func midSide(l, r []float32) {
	r = r[:len(l)]
	for i, a := range l {
		b := r[i]
		l[i] = a + b
		r[i] = a - b
	}
}

// intensityPan are the gains of left and right by intensity position.
var intensityPan = [7][2]float32{{0, 1}, {0.21132487, 0.78867513}, {0.36602540, 0.63397460}, {0.5, 0.5}, {0.63397460, 0.36602540}, {0.78867513, 0.21132487}, {1, 0}}

// intensityStereo undoes the intensity stereo of a granule, and the mid/side
// stereo of the bands that have it instead.
func (d *frameDecoder) intensityStereo(h header, g, right *granule) {
	ist := &d.ist[1]
	n := g.longBands + g.shortBands
	blocks := 1
	if g.shortBands != 0 {
		blocks = 3
	}

	// The last band with something in the right channel, by window.
	top := [3]int{-1, -1, -1}
	at := 0
	for i := range n {
		w := int(g.bands[i])
		for _, v := range d.gr[1][at : at+w] {
			if v != 0 {
				top[i%3] = i
				break
			}
		}
		at += w
	}
	if g.longBands != 0 {
		m := max(top[0], top[1], top[2])
		top = [3]int{m, m, m}
	}
	for i := range blocks {
		last := n - blocks + i
		prev := last - blocks
		if top[i] >= prev {
			ist[last] = 0
			if h.mpeg1() {
				ist[last] = 3
			}
		} else {
			ist[last] = ist[prev]
		}
	}

	maxPos := 64
	if h.mpeg1() {
		maxPos = 7
	}
	s := float32(1)
	if h.testMS() {
		s = 1.41421356
	}
	at = 0
	for i := 0; g.bands[i] != 0; i++ {
		w := int(g.bands[i])
		l, r := d.gr[0][at:at+w], d.gr[1][at:at+w]
		at += w
		pos := int(ist[i])
		if i <= top[i%3] || pos >= maxPos {
			if h.testMS() {
				midSide(l, r)
			}
			continue
		}
		var kl, kr float32
		if h.mpeg1() {
			kl, kr = intensityPan[pos][0], intensityPan[pos][1]
		} else {
			kl, kr = 1, ldexpQ2(1, (pos+1)>>1<<(right.scalefacCompress&1))
			if pos&1 != 0 {
				kl, kr = kr, kl
			}
		}
		kl *= s
		kr *= s
		for k, v := range l {
			r[k] = v * kr
			l[k] = v * kl
		}
	}
}

// reorder puts the values of the short blocks, which come band by band and
// window by window, in the order of their frequency.
func reorder(gr []float32, bands []uint8) {
	var tmp [576]float32
	at := 0
	for i := 0; bands[i] != 0; i += 3 {
		w := int(bands[i])
		src := gr[at : at+3*w]
		dst := tmp[at : at+3*w]
		for k := range w {
			dst[3*k] = src[k]
			dst[3*k+1] = src[k+w]
			dst[3*k+2] = src[k+2*w]
		}
		at += 3 * w
	}
	copy(gr, tmp[:at])
}

var (
	aliasCs = [8]float32{0.85749293, 0.88174200, 0.94962865, 0.98331459, 0.99551782, 0.99916056, 0.99989920, 0.99999316}
	aliasCa = [8]float32{0.51449576, 0.47173197, 0.31337745, 0.18191320, 0.09457419, 0.04096558, 0.01419856, 0.00369997}
)

func antialias(gr *[576]float32, bands int) {
	for b := range bands {
		x := gr[18*b+10:][:16]
		for i := range 8 {
			u, d := x[8+i], x[7-i]
			x[8+i] = u*aliasCs[i] - d*aliasCa[i]
			x[7-i] = u*aliasCa[i] + d*aliasCs[i]
		}
	}
}

func dct3x9(y *[9]float32) {
	s0, s2, s4, s6, s8 := y[0], y[2], y[4], y[6], y[8]
	t0 := s0 + s6*0.5
	s0 -= s6
	t4 := (s4 + s2) * 0.93969262
	t2 := (s8 + s2) * 0.76604444
	s6 = (s4 - s8) * 0.17364818
	s4 += s8 - s2

	s2 = s0 - s4*0.5
	y[4] = s4 + s0
	s8 = t0 - t2 + s6
	s0 = t0 - t4 + t2
	s4 = t0 + t4 - s6

	s1, s3, s5, s7 := y[1], y[3], y[5], y[7]
	s3 *= 0.86602540
	t0 = (s5 + s1) * 0.98480775
	t4 = (s5 - s7) * 0.34202014
	t2 = (s1 + s7) * 0.64278761
	s1 = (s1 - s5 - s7) * 0.86602540

	s5 = t0 - s3 - t2
	s7 = t4 - s3 - t0
	s3 = t4 + s3 - t2

	y[0] = s4 - s7
	y[1] = s2 + s1
	y[2] = s0 - s3
	y[3] = s8 + s5
	y[5] = s8 - s5
	y[6] = s0 + s3
	y[7] = s2 - s1
	y[8] = s4 + s7
}

var (
	twid9 = [18]float32{
		0.73727734, 0.79335334, 0.84339145, 0.88701083, 0.92387953, 0.95371695, 0.97629601, 0.99144486, 0.99904822,
		0.67559021, 0.60876143, 0.53729961, 0.46174861, 0.38268343, 0.30070580, 0.21643961, 0.13052619, 0.04361938,
	}
	twid3       = [6]float32{0.79335334, 0.92387953, 0.99144486, 0.60876143, 0.38268343, 0.13052619}
	mdctWindows = [2][18]float32{
		{
			0.99904822, 0.99144486, 0.97629601, 0.95371695, 0.92387953, 0.88701083, 0.84339145, 0.79335334, 0.73727734,
			0.04361938, 0.13052619, 0.21643961, 0.30070580, 0.38268343, 0.46174861, 0.53729961, 0.60876143, 0.67559021,
		},
		{1, 1, 1, 1, 1, 1, 0.99144486, 0.92387953, 0.79335334, 0, 0, 0, 0, 0, 0, 0.13052619, 0.38268343, 0.60876143},
	}
)

func imdct36(gr, overlap []float32, window *[18]float32, bands int) {
	for b := range bands {
		x := (*[18]float32)(gr[18*b:])
		o := (*[9]float32)(overlap[9*b:])
		var co, si [9]float32
		co[0] = -x[0]
		si[0] = x[17]
		for i := range 4 {
			a, b, c, d := x[4*i+1], x[4*i+2], x[4*i+3], x[4*i+4]
			si[8-2*i] = a - b
			co[1+2*i] = a + b
			si[7-2*i] = d - c
			co[2+2*i] = -(c + d)
		}
		dct3x9(&co)
		dct3x9(&si)
		si[1] = -si[1]
		si[3] = -si[3]
		si[5] = -si[5]
		si[7] = -si[7]
		for i := range 9 {
			ovl := o[i]
			sum := co[i]*twid9[9+i] + si[i]*twid9[i]
			o[i] = co[i]*twid9[i] - si[i]*twid9[9+i]
			x[i] = ovl*window[i] - sum*window[9+i]
			x[17-i] = ovl*window[9+i] + sum*window[i]
		}
	}
}

func idct3(x0, x1, x2 float32) [3]float32 {
	m1 := x1 * 0.86602540
	a1 := x0 - x2*0.5
	return [3]float32{a1 + m1, x0 + x2, a1 - m1}
}

// imdct12 transforms the window of x that starts at its first value.
func imdct12(x []float32, dst, overlap []float32) {
	_, _, _ = x[15], dst[5], overlap[2]
	co := idct3(-x[0], x[6]+x[3], x[12]+x[9])
	si := idct3(x[15], x[12]-x[9], x[6]-x[3])
	si[1] = -si[1]
	for i := range 3 {
		ovl := overlap[i]
		sum := co[i]*twid3[3+i] + si[i]*twid3[i]
		overlap[i] = co[i]*twid3[i] - si[i]*twid3[3+i]
		dst[i] = ovl*twid3[2-i] - sum*twid3[5-i]
		dst[5-i] = ovl*twid3[5-i] + sum*twid3[2-i]
	}
}

func imdctShort(gr, overlap []float32, bands int) {
	for b := range bands {
		x := (*[18]float32)(gr[18*b:])
		o := (*[9]float32)(overlap[9*b:])
		tmp := *x
		copy(x[:6], o[:6])
		imdct12(tmp[0:], x[6:], o[6:])
		imdct12(tmp[1:], x[12:], o[6:])
		imdct12(tmp[2:], o[:], o[6:])
	}
}

// imdct takes the spectrum of a granule to the subbands.
func imdct(gr *[576]float32, overlap *[9 * 32]float32, blockType, longBands int) {
	if longBands > 0 {
		imdct36(gr[:], overlap[:], &mdctWindows[0], longBands)
	}
	g, o := gr[18*longBands:], overlap[9*longBands:]
	switch blockType {
	case blockShort:
		imdctShort(g, o, 32-longBands)
	case blockStop:
		imdct36(g, o, &mdctWindows[1], 32-longBands)
	default:
		imdct36(g, o, &mdctWindows[0], 32-longBands)
	}
	// The frequency inversion of the filter bank.
	for b := 18; b < 576; b += 36 {
		x := (*[18]float32)(gr[b:])
		for i := 1; i < 18; i += 2 {
			x[i] = -x[i]
		}
	}
}

// decodeGranule decodes the channels of a granule into d.gr, as subbands.
func (d *frameDecoder) decodeGranule(h header, gr []granule, bs *bitReader) {
	for ch := range gr {
		g := &gr[ch]
		limit := bs.pos + g.part23Length
		d.decodeScalefactors(h, g, ch, bs)
		d.huffman(&d.gr[ch], g, bs, limit)
	}
	if len(gr) == 2 {
		if h.testI() {
			d.intensityStereo(h, &gr[0], &gr[1])
		} else if h.msStereo() {
			midSide(d.gr[0][:], d.gr[1][:])
		}
	}
	for ch := range gr {
		g := &gr[ch]
		alias, long := 31, 0
		if g.mixed {
			long = 2
			if h.rateIndex() == 2 {
				long = 4
			}
		}
		if g.shortBands != 0 {
			alias = max(0, long-1)
			reorder(d.gr[ch][long*18:], g.bands[g.longBands:])
		}
		antialias(&d.gr[ch], alias)
		imdct(&d.gr[ch], &d.overlap[ch], g.blockType, long)
	}
}

// restoreReservoir puts in d.main the main data of a frame, whose own is b:
// what the last frames left for it and b. It reports whether all of the
// former is there.
func (d *frameDecoder) restoreReservoir(b []byte, begin int) (bitReader, bool) {
	have := min(d.reservoirLen, begin)
	copy(d.main[:], d.reservoir[d.reservoirLen-have:d.reservoirLen])
	n := have + copy(d.main[have:have+len(b)], b)
	clear(d.main[n : n+mdPadding])
	return bitReader{buf: d.main[:n+mdPadding], limit: n * 8}, have == begin
}

// saveReservoir keeps the end of the main data that bs did not read.
func (d *frameDecoder) saveReservoir(bs *bitReader) {
	end := bs.limit / 8
	from := max((bs.pos+7)/8, end-maxReservoir)
	d.reservoirLen = copy(d.reservoir[:], d.main[min(from, end):end])
}

// decodeL3 decodes the body of a frame of Layer III, b after its CRC, into
// out. With out nil it only keeps the reservoir up to date. It returns false,
// with nothing written, if the frame is damaged or needs data of frames that
// were not decoded.
func (d *frameDecoder) decodeL3(h header, b []byte, out []float32) bool {
	bs := newBitReader(b)
	begin, bits, ok := readSideInfo(&bs, &d.side, h)
	if !ok {
		d.reservoirLen = 0
		return false
	}
	main, ok := d.restoreReservoir(b[bs.pos/8:], begin)
	if ok && out == nil {
		main.pos = bits
	} else if ok {
		d.ist = [2][40]uint8{}
		nch := h.channels()
		for g := range h.samples() / 576 {
			d.gr = [2][576]float32{}
			d.decodeGranule(h, d.side[g*nch:][:nch], &main)
			d.synthGranule(18, nch, out[g*576*nch:])
		}
	}
	d.saveReservoir(&main)
	return ok
}
