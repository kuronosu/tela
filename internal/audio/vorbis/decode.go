// Copyright (c) 2016 Johann Freymuth
// SPDX-License-Identifier: MIT
//
// Ported from github.com/jfreymuth/vorbis, see THIRD_PARTY.md.
package vorbis

import "math"

// block returns the size of the block of a packet, 0 if it is not one of
// audio.
func (d *stream) block(packet []byte) int {
	if len(packet) == 0 || packet[0]&1 != 0 {
		return 0
	}
	i := int(packet[0]>>1) & (1<<ilog(len(d.modes)-1) - 1)
	if i >= len(d.modes) {
		return 0
	}
	return d.blocksize[d.modes[i].long]
}

// Duration implements ogg.Stream. A packet gives the samples from the
// middle of the block before to the middle of its own; the state is the
// size of the block.
func (d *stream) Duration(packet []byte, prev int) (frames, state int) {
	n := d.block(packet)
	if n == 0 {
		return 0, prev
	}
	if prev == 0 {
		return 0, n
	}
	return prev/4 + n/4, n
}

// Decode implements ogg.Stream (Vorbis I, 4.3). A packet that is cut gives
// what it has.
func (d *stream) Decode(dst []float32, packet []byte) {
	n := d.block(packet)
	if n == 0 {
		clear(dst)
		return
	}
	r := &d.r
	r.reset(packet)
	r.read(1)
	mode := d.modes[r.read(ilog(len(d.modes)-1))]
	if mode.long == 1 {
		r.read(2) // the sizes of the blocks around, which overlap knows
	}
	mapping := &d.mappings[mode.mapping]

	for ch, i := range mapping.mux {
		d.spectrum[ch] = d.spectrum[ch][:n/2]
		clear(d.spectrum[ch])
		d.silent[ch] = !d.floors[mapping.submaps[i].floor].decode(r, d.codebooks, &d.data[ch])
		d.empty[ch] = d.silent[ch]
	}
	for _, c := range mapping.couplings {
		// A channel without a floor has a residue if its pair has.
		if !d.empty[c.magnitude] || !d.empty[c.angle] {
			d.empty[c.magnitude], d.empty[c.angle] = false, false
		}
	}
	for i := range mapping.submaps {
		s := &mapping.submaps[i]
		skip, vectors := d.skip[:0], d.vectors[:0]
		for _, ch := range s.channels {
			skip = append(skip, d.empty[ch])
			vectors = append(vectors, d.spectrum[ch])
		}
		d.residues[s.residue].decode(r, skip, d.codebooks, vectors, d.classes)
	}
	for i := len(mapping.couplings) - 1; i >= 0; i-- {
		c := mapping.couplings[i]
		decouple(d.spectrum[c.magnitude], d.spectrum[c.angle])
	}
	for ch, i := range mapping.mux {
		if d.silent[ch] {
			clear(d.raw[ch][:n])
			continue
		}
		d.floors[mapping.submaps[i].floor].apply(d.spectrum[ch], int(mode.long), &d.data[ch])
		limit(d.spectrum[ch])
		imdct(&d.lookup[mode.long], d.spectrum[ch], d.raw[ch][:n])
	}
	d.overlap(dst, n)
}

// decouple turns the magnitude and the angle of two channels into their
// spectra (Vorbis I, 4.3.5).
func decouple(magnitude, angle []float32) {
	angle = angle[:len(magnitude)]
	for i, m := range magnitude {
		a := angle[i]
		switch {
		case m > 0 && a > 0:
			angle[i] = m - a
		case m > 0:
			magnitude[i], angle[i] = m+a, m
		case a > 0:
			angle[i] = m + a
		default:
			magnitude[i], angle[i] = m-a, m
		}
	}
}

// limit silences a spectrum with values that no music has, of codebooks
// that are not valid, before they turn into infinities and then NaNs.
func limit(spectrum []float32) {
	for _, s := range spectrum {
		if !(s < 1e9 && s > -1e9) {
			clear(spectrum)
			return
		}
	}
}

// overlap adds the block in raw, of size n, to the one before into dst,
// and keeps it for the next.
func (d *stream) overlap(dst []float32, n int) {
	if p := d.lastSize; p != 0 && len(dst) == (p/4+n/4)*d.channels {
		// They overlap by half the smaller one, around the quarter from the
		// end of one and the start of the other.
		slope := d.slopes[0]
		if min(p, n) == d.blocksize[1] {
			slope = d.slopes[1]
		}
		m := len(slope)
		for c := range d.channels {
			ch := d.order[c]
			last, raw := d.last[ch][p/2:p], d.raw[ch][:n/2]
			i := c
			if p > n {
				for _, s := range last[:p/4-n/4] {
					dst[i] = s
					i += d.channels
				}
				last = last[p/4-n/4:]
			} else {
				raw = raw[n/4-p/4:]
			}
			last = last[:m]
			over := raw[:m]
			for k, s := range over {
				dst[i] = last[k]*slope[m-1-k] + s*slope[k]
				i += d.channels
			}
			for _, s := range raw[m:] {
				dst[i] = s
				i += d.channels
			}
		}
	} else {
		clear(dst)
	}
	d.last, d.raw = d.raw, d.last
	d.lastSize = n
}

// Lost implements ogg.Stream: silence, and the next block has none to
// overlap with.
func (d *stream) Lost(dst []float32) {
	clear(dst)
	d.lastSize = 0
}

// Reset implements ogg.Stream.
func (d *stream) Reset() { d.lastSize = 0 }

// makeSlope returns the rising half of the window (Vorbis I, 4.3.1).
func makeSlope(size int) []float32 {
	slope := make([]float32, size)
	for i := range slope {
		sin := math.Sin((float64(i) + .5) / float64(size) * math.Pi / 2)
		slope[i] = float32(math.Sin(math.Pi / 2 * sin * sin))
	}
	return slope
}
