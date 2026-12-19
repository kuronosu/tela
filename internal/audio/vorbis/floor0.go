// Copyright (c) 2016 Johann Freymuth
// SPDX-License-Identifier: MIT
//
// Ported from github.com/jfreymuth/vorbis, see THIRD_PARTY.md.

package vorbis

import "math"

// floor0 is a floor of line spectral pairs (Vorbis I, 6). No encoder in use
// makes them.
//
// Upstream is wrong in four places, which made its floors of this type
// something else: the frequency of a line on the Bark scale, the last
// coefficient of a vector as the start of the next, the terms of an even
// order, which are of cos w and not of its square, and the factor 1/4 of an
// odd one, an integer division.
type floor0 struct {
	order           int
	rate            int
	barkMapSize     int
	amplitudeBits   uint
	amplitudeOffset int
	bookList        []uint8

	// For the short and the long blocks, twice the cosine of the Bark
	// frequency of every line.
	cos [2][]float32
}

func (f *floor0) readFrom(r *bitReader, d *stream) error {
	f.order = r.int(8)
	f.rate = r.int(16)
	f.barkMapSize = r.int(16)
	f.amplitudeBits = uint(r.read(6))
	f.amplitudeOffset = r.int(8)
	f.bookList = make([]uint8, r.read(4)+1)
	for i := range f.bookList {
		f.bookList[i] = uint8(r.read(8))
		if !d.hasValues(f.bookList[i]) {
			return errSetup
		}
	}
	if f.order == 0 || f.rate == 0 || f.barkMapSize == 0 || f.amplitudeBits > 32 || r.eof {
		return errSetup
	}
	for i := range f.cos {
		n := d.blocksize[i] / 2
		f.cos[i] = make([]float32, n)
		for k := range f.cos[i] {
			b := math.Floor(bark(float64(f.rate)*float64(k)/float64(2*n)) * float64(f.barkMapSize) / bark(.5*float64(f.rate)))
			b = min(b, float64(f.barkMapSize-1))
			f.cos[i][k] = float32(2 * math.Cos(math.Pi*b/float64(f.barkMapSize)))
		}
	}
	return nil
}

func (f *floor0) decode(r *bitReader, books []codebook, data *floorData) bool {
	data.amplitude = r.read(f.amplitudeBits)
	if data.amplitude == 0 {
		return false
	}
	number := r.int(ilog(len(f.bookList)))
	if number >= len(f.bookList) {
		return false
	}
	book := &books[f.bookList[number]]
	last := float32(0)
	for i := 0; i < f.order; {
		for _, c := range book.vector(r) {
			if i == f.order {
				break
			}
			data.coefficients[i] = c + last
			i++
		}
		last = data.coefficients[i-1]
	}
	// As twice the cosine, which is how apply uses them.
	for i, c := range data.coefficients[:f.order] {
		data.coefficients[i] = float32(2 * math.Cos(float64(c)))
	}
	return !r.eof
}

func (f *floor0) apply(out []float32, long int, data *floorData) {
	scale := float64(data.amplitude) * float64(f.amplitudeOffset) / float64(uint64(1)<<f.amplitudeBits-1)
	coefficients := data.coefficients[:f.order]
	cos := f.cos[long][:len(out)]
	for i := 0; i < len(out); {
		w := cos[i]
		p, q := .5, .5
		j := 0
		for ; j+1 < len(coefficients); j += 2 {
			q *= float64(w - coefficients[j])
			p *= float64(w - coefficients[j+1])
		}
		if j < len(coefficients) {
			q *= float64(w - coefficients[j])
			p *= p * (4 - float64(w)*float64(w))
			q *= q
		} else {
			p *= p * (2 - float64(w))
			q *= q * (2 + float64(w))
		}
		value := float32(math.Exp(.11512925 * (scale/math.Sqrt(p+q) - float64(f.amplitudeOffset))))
		for ; i < len(out) && cos[i] == w; i++ {
			out[i] *= value
		}
	}
}

func bark(x float64) float64 {
	return 13.1*math.Atan(.00074*x) + 2.24*math.Atan(.0000000185*x*x) + .0001*x
}
