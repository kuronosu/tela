// Ported from minimp3 (https://github.com/lieff/minimp3, minimp3.h, commit
// 71eb11b5cd7c22f33204188610ace5fdcb92e6c3), whose notice is:
//
//	To the extent possible under law, the author(s) have dedicated all
//	copyright and related and neighboring rights to this software to the
//	public domain worldwide.
//	This software is distributed without any warranty.
//	See <http://creativecommons.org/publicdomain/zero/1.0/>.

package mp3

// The synthesis filter bank, and the decoding of a frame.

// frameDecoder is the state that a frame leaves for the next ones, and the
// working memory.
type frameDecoder struct {
	overlap      [2][9 * 32]float32
	qmf          [15 * 64]float32
	reservoir    [maxReservoir]byte
	reservoirLen int
	channels     int // of the last frame, 0 before the first

	main  [maxReservoir + maxFrame + mdPadding]byte
	side  [4]granule
	scale scaleInfo
	scf   [40]float32
	ist   [2][40]uint8
	gr    [2][576]float32
	lines [(18 + 15) * 64]float32
}

func (d *frameDecoder) reset() {
	d.overlap = [2][9 * 32]float32{}
	d.qmf = [15 * 64]float32{}
	d.reservoirLen = 0
	d.channels = 0
}

// decode decodes a whole frame into out, which holds its samples. One that is
// damaged, or whose data began in a frame that was not decoded, is silent, and
// what comes before fades into it.
func (d *frameDecoder) decode(frame []byte, out []float32) {
	h := header(frame)
	nch := h.channels()
	if d.channels == 1 && nch == 2 {
		// The filter bank's state has both channels already: see synth.
		d.overlap[1] = d.overlap[0]
	}
	d.channels = nch
	body := frame[headerSize:]
	if h.crc() {
		body = body[min(2, len(body)):]
	}
	if !h.layer3() {
		for done := d.decodeL12(h, body, out); done < h.samples(); done += 384 {
			d.gr = [2][576]float32{}
			d.synthGranule(12, nch, out[done*nch:])
		}
		return
	}
	if d.decodeL3(h, body, out) {
		return
	}
	for g := range h.samples() / 576 {
		d.gr = [2][576]float32{}
		for ch := range nch {
			imdct(&d.gr[ch], &d.overlap[ch], 0, 0)
		}
		d.synthGranule(18, nch, out[g*576*nch:])
	}
}

// skim does with a frame only what the main data of the next ones needs.
func (d *frameDecoder) skim(frame []byte) {
	h := header(frame)
	if !h.layer3() {
		return
	}
	body := frame[headerSize:]
	if h.crc() {
		body = body[min(2, len(body)):]
	}
	d.decodeL3(h, body, nil)
}

// dct2 is the DCT-II of the 32 subbands of the first n slots.
func dct2(gr *[576]float32, n int) {
	for k := range n {
		y := gr[k : k+31*18+1 : k+31*18+1]
		var t [32]float32
		for i := range 8 {
			x0 := y[i*18]
			x1 := y[(15-i)*18]
			x2 := y[(16+i)*18]
			x3 := y[(31-i)*18]
			t0 := x0 + x3
			t1 := x1 + x2
			s := &dctSec[i]
			t2 := (x1 - x2) * s[0]
			t3 := (x0 - x3) * s[1]
			t[i] = t0 + t1
			t[i+8] = (t0 - t1) * s[2]
			t[i+16] = t3 + t2
			t[i+24] = (t3 - t2) * s[2]
		}
		for i := 0; i < 32; i += 8 {
			x := (*[8]float32)(t[i:])
			x0, x1, x2, x3, x4, x5, x6, x7 := x[0], x[1], x[2], x[3], x[4], x[5], x[6], x[7]
			xt := x0 - x7
			x0 += x7
			x7 = x1 - x6
			x1 += x6
			x6 = x2 - x5
			x2 += x5
			x5 = x3 - x4
			x3 += x4
			x4 = x0 - x3
			x0 += x3
			x3 = x1 - x2
			x1 += x2
			x[0] = x0 + x1
			x[4] = (x0 - x1) * 0.70710677
			x5 += x6
			x6 = (x6 + x7) * 0.70710677
			x7 += xt
			x3 = (x3 + x4) * 0.70710677
			x5 -= x7 * 0.198912367 // rotate by PI/8
			x7 += x5 * 0.382683432
			x5 -= x7 * 0.198912367
			x0 = xt - x6
			xt += x6
			x[1] = (xt + x7) * 0.50979561
			x[2] = (x4 + x3) * 0.54119611
			x[3] = (x0 - x5) * 0.60134488
			x[5] = (x0 + x5) * 0.89997619
			x[6] = (x4 - x3) * 1.30656302
			x[7] = (xt - x7) * 2.56291556
		}
		for i := range 7 {
			r := y[i*72:]
			_ = r[54]
			r[0] = t[i]
			r[18] = t[16+i] + t[24+i] + t[25+i]
			r[36] = t[8+i] + t[9+i]
			r[54] = t[17+i] + t[24+i] + t[25+i]
		}
		y[28*18] = t[7]
		y[29*18] = t[23] + t[31]
		y[30*18] = t[15]
		y[31*18] = t[31]
	}
}

const pcmScale = 1.0 / 32768

// synthPair computes the outputs 0 and 16 of a slot from the state z.
func synthPair(z []float32) (a, b float32) {
	_ = z[14*64+2]
	a = (z[14*64] - z[0]) * 29
	a += (z[1*64] + z[13*64]) * 213
	a += (z[12*64] - z[2*64]) * 459
	a += (z[3*64] + z[11*64]) * 2037
	a += (z[10*64] - z[4*64]) * 5153
	a += (z[5*64] + z[9*64]) * 6574
	a += (z[8*64] - z[6*64]) * 37489
	a += z[7*64] * 75038

	b = z[14*64+2] * 104
	b += z[12*64+2] * 1567
	b += z[10*64+2] * 9727
	b += z[8*64+2] * 64019
	b += z[6*64+2] * -9975
	b += z[4*64+2] * -45
	b += z[2*64+2] * 146
	b += z[0*64+2] * -5
	return a * pcmScale, b * pcmScale
}

// synth computes the 64 outputs of the slots i and i+1 for every channel.
// lins has the state of the 15 slots before, then these two, whose place it
// fills. The state interleaves two channels; a mono stream fills both.
func synth(left, right *[576]float32, slot int, out []float32, nch int, lins []float32) {
	z := lins[15*64 : 17*64]
	xl, xr := left[slot:], right[slot:]

	z[4*15] = xl[18*16]
	z[4*15+1] = xr[18*16]
	z[4*15+2] = xl[0]
	z[4*15+3] = xr[0]

	z[4*31] = xl[1+18*16]
	z[4*31+1] = xr[1+18*16]
	z[4*31+2] = xl[1]
	z[4*31+3] = xr[1]

	out = out[:64*nch]
	for ch := range nch {
		out[ch], out[16*nch+ch] = synthPair(lins[4*15+ch:])
		out[32*nch+ch], out[48*nch+ch] = synthPair(lins[4*15+64+ch:])
	}

	for i := 14; i >= 0; i-- {
		z[4*i] = xl[18*(31-i)]
		z[4*i+1] = xr[18*(31-i)]
		z[4*i+2] = xl[1+18*(31-i)]
		z[4*i+3] = xr[1+18*(31-i)]
		z[4*(i+16)] = xl[1+18*(1+i)]
		z[4*(i+16)+1] = xr[1+18*(1+i)]
		lins[15*64+4*(i-16)+2] = xl[18*(1+i)]
		lins[15*64+4*(i-16)+3] = xr[18*(1+i)]

		w := &synthWindow[14-i]
		// j is the channel, plus 2 for the second slot.
		for j := range 4 {
			ch := j & 1
			if ch >= nch {
				continue
			}
			v := (*[15*64 + 1]float32)(lins[4*i+j:])
			a := v[15*64]*w[0] - v[0]*w[1]
			b := v[15*64]*w[1] + v[0]*w[0]
			a += v[1*64]*w[3] - v[14*64]*w[2]
			b += v[14*64]*w[3] + v[1*64]*w[2]
			a += v[13*64]*w[4] - v[2*64]*w[5]
			b += v[13*64]*w[5] + v[2*64]*w[4]
			a += v[3*64]*w[7] - v[12*64]*w[6]
			b += v[12*64]*w[7] + v[3*64]*w[6]
			a += v[11*64]*w[8] - v[4*64]*w[9]
			b += v[11*64]*w[9] + v[4*64]*w[8]
			a += v[5*64]*w[11] - v[10*64]*w[10]
			b += v[10*64]*w[11] + v[5*64]*w[10]
			a += v[9*64]*w[12] - v[6*64]*w[13]
			b += v[9*64]*w[13] + v[6*64]*w[12]
			a += v[7*64]*w[15] - v[8*64]*w[14]
			b += v[8*64]*w[15] + v[7*64]*w[14]
			base := j >> 1 * 32
			out[(base+15-i)*nch+ch] = a * pcmScale
			out[(base+17+i)*nch+ch] = b * pcmScale
		}
	}
}

// synthGranule writes to out the samples of the first slots of d.gr.
func (d *frameDecoder) synthGranule(slots, nch int, out []float32) {
	dct2(&d.gr[0], slots)
	right := &d.gr[0]
	if nch == 2 {
		right = &d.gr[1]
		dct2(right, slots)
	}
	copy(d.lines[:], d.qmf[:])
	clear(d.lines[15*64 : (15+slots)*64])
	for i := 0; i < slots; i += 2 {
		synth(&d.gr[0], right, i, out[32*nch*i:], nch, d.lines[i*64:])
	}
	copy(d.qmf[:], d.lines[slots*64:])
}
