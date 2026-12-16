// Copyright (c) 2011-2012 Xiph.Org Foundation, Mozilla Corporation
// Written by Jean-Marc Valin and Timothy B. Terriberry
//
// Redistribution and use in source and binary forms, with or without
// modification, are permitted provided that the following conditions
// are met:
//
//   - Redistributions of source code must retain the above copyright
//     notice, this list of conditions and the following disclaimer.
//
//   - Redistributions in binary form must reproduce the above copyright
//     notice, this list of conditions and the following disclaimer in the
//     documentation and/or other materials provided with the distribution.
//
// THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
// ``AS IS'' AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
// LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR
// A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT OWNER
// OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL,
// EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT LIMITED TO,
// PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE, DATA, OR
// PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY THEORY OF
// LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT (INCLUDING
// NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE OF THIS
// SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
//
// Ported from opus_compare.c of libopus 1.6.1, for 48 kHz only. Diverges: the
// spectra are of a fast Fourier transform, where the original has the sums
// as they are written, which take minutes for the vectors. See
// THIRD_PARTY.md.

package opus

import (
	"math"
	"math/cmplx"
)

const (
	nBands      = 21
	nFreqs      = 240
	testWinSize = 480
	testWinStep = 120
)

// bands are the edges of the bands of CELT, after Bark's, on which the noise
// to mask ratio is worked out.
var bands = [nBands + 1]int{
	0, 2, 4, 6, 8, 10, 12, 14, 16, 20, 24, 28, 32, 40, 48, 56, 68, 80, 96, 120, 156, 200,
}

// compare returns the quality of test against ref, in percent: 100 is the
// same, and less than 0 fails. ref is in stereo, always, and test has nchannels;
// the two are as long.
func compare(ref, test []int16, nchannels int) float64 {
	frames := len(ref) / 2
	x := make([]float32, len(ref))
	for i, s := range ref {
		x[i] = float32(s)
	}
	if nchannels == 1 {
		for i := range frames {
			x[i] = .5 * (x[2*i] + x[2*i+1])
		}
		x = x[:frames]
	}
	y := make([]float32, len(test))
	for i, s := range test {
		y[i] = float32(s)
	}

	nframes := (frames - testWinSize + testWinStep) / testWinStep
	xb := make([]float32, nframes*nBands*nchannels)
	xps := make([]float32, nframes*nFreqs*nchannels)
	yps := make([]float32, nframes*nFreqs*nchannels)
	bandEnergy(xb, xps, x, nchannels, nframes)
	bandEnergy(nil, yps, y, nchannels, nframes)
	applyWeighting(xb, xps, yps, nchannels, nframes, nBands, nFreqs)
	averageFrames(xps, yps, nchannels, nframes, nBands, nFreqs)

	err := 0.0
	for xi := range nframes {
		ef := 0.0
		for bi := range nBands {
			eb := 0.0
			for xj := bands[bi]; xj < bands[bi+1]; xj++ {
				for ci := range nchannels {
					re := yps[(xi*nFreqs+xj)*nchannels+ci] / xps[(xi*nFreqs+xj)*nchannels+ci]
					im := re - float32(math.Log(float64(re))) - 1
					// Less sensitive around the cross-over of SILK and CELT, for
					// freedom in the filters.
					if xj >= 79 && xj <= 81 {
						im *= 0.1
					}
					if xj == 80 {
						im *= 0.1
					}
					eb += float64(im)
				}
			}
			eb /= float64((bands[bi+1] - bands[bi]) * nchannels)
			ef += eb * eb
		}
		ef /= nBands
		ef *= ef
		err += ef * ef
	}
	err = math.Pow(err/float64(nframes), 1.0/16)
	return 100 * (1 - 0.5*math.Log(1+err)/math.Log(1.13))
}

// bandEnergy fills ps with the power of every frequency of every frame of in,
// and out with the one of every band.
func bandEnergy(out, ps, in []float32, nchannels, nframes int) {
	var window [testWinSize]float64
	for i := range window {
		window[i] = 0.5 - 0.5*math.Cos(2*math.Pi/(testWinSize-1)*float64(i))
	}
	twiddles := make([]complex128, testWinSize)
	for i := range twiddles {
		twiddles[i] = cmplx.Rect(1, -2*math.Pi/testWinSize*float64(i))
	}
	frame := make([]complex128, testWinSize)
	spectrum := make([]complex128, testWinSize)
	for xi := range nframes {
		// The second channel goes in the imaginary part: the spectrum of a
		// real signal is symmetric, which tells them apart.
		for i := range frame {
			s := in[(xi*testWinStep+i)*nchannels:]
			frame[i] = complex(window[i]*float64(s[0]), window[i]*float64(s[nchannels-1]))
		}
		fft(spectrum, frame, 1, twiddles)
		for ci := range nchannels {
			for bi := range nBands {
				sum := float32(0)
				for xj := bands[bi]; xj < bands[bi+1]; xj++ {
					z, mirror := spectrum[xj], cmplx.Conj(spectrum[(testWinSize-xj)%testWinSize])
					if ci == 1 {
						mirror = -mirror
					}
					z = (z + mirror) / 2
					p := float32(real(z)*real(z)+imag(z)*imag(z)) + 100000
					ps[(xi*nFreqs+xj)*nchannels+ci] = p
					sum += p
				}
				if out != nil {
					out[(xi*nBands+bi)*nchannels+ci] = sum / float32(bands[bi+1]-bands[bi])
				}
			}
		}
	}
}

// fft is the Fourier transform of every stride-th element of in, whose
// number is the length of out: products of 2, 3 and 5.
func fft(out, in []complex128, stride int, twiddles []complex128) {
	n := len(out)
	if n == 1 {
		out[0] = in[0]
		return
	}
	radix := 2
	for n%radix != 0 {
		radix++
	}
	m := n / radix
	for k := range radix {
		fft(out[k*m:(k+1)*m], in[k*stride:], stride*radix, twiddles)
	}
	if radix == 2 {
		even, odd := out[:m], out[m:]
		for i, e := range even {
			o := odd[i] * twiddles[i*stride]
			even[i], odd[i] = e+o, e-o
		}
		return
	}
	var part [5]complex128
	for i := range m {
		for k := range radix {
			part[k] = out[k*m+i]
		}
		for j := range radix {
			sum, step, at := part[0], (i+j*m)*stride, 0
			for k := 1; k < radix; k++ {
				if at += step; at >= len(twiddles) {
					at -= len(twiddles)
				}
				sum += part[k] * twiddles[at]
			}
			out[j*m+i] = sum
		}
	}
}

// applyWeighting ports the per-frame masking filters (frequency masking low->high
// and high->low, temporal masking, stereo cross-talk) and folds the resulting
// band energies back into the reference and test power spectra.
func applyWeighting(xb, xps, yps []float32, nchannels, nframes, ybands, yfreqs int) {
	for xi := 0; xi < nframes; xi++ {
		// Frequency masking (low to high): 10 dB/Bark slope.
		for bi := 1; bi < nBands; bi++ {
			for ci := 0; ci < nchannels; ci++ {
				xb[(xi*nBands+bi)*nchannels+ci] += 0.1 * xb[(xi*nBands+bi-1)*nchannels+ci]
			}
		}
		// Frequency masking (high to low): 15 dB/Bark slope.
		for bi := nBands - 2; bi >= 0; bi-- {
			for ci := 0; ci < nchannels; ci++ {
				xb[(xi*nBands+bi)*nchannels+ci] += 0.03 * xb[(xi*nBands+bi+1)*nchannels+ci]
			}
		}
		if xi > 0 {
			// Temporal masking: -3 dB/2.5ms slope.
			for bi := 0; bi < nBands; bi++ {
				for ci := 0; ci < nchannels; ci++ {
					xb[(xi*nBands+bi)*nchannels+ci] += 0.5 * xb[((xi-1)*nBands+bi)*nchannels+ci]
				}
			}
		}
		// Allowing some cross-talk.
		if nchannels == 2 {
			for bi := 0; bi < nBands; bi++ {
				l := xb[(xi*nBands+bi)*nchannels+0]
				r := xb[(xi*nBands+bi)*nchannels+1]
				xb[(xi*nBands+bi)*nchannels+0] += 0.01 * r
				xb[(xi*nBands+bi)*nchannels+1] += 0.01 * l
			}
		}

		// Apply masking.
		for bi := 0; bi < ybands; bi++ {
			for xj := bands[bi]; xj < bands[bi+1]; xj++ {
				for ci := 0; ci < nchannels; ci++ {
					xps[(xi*nFreqs+xj)*nchannels+ci] += 0.1 * xb[(xi*nBands+bi)*nchannels+ci]
					yps[(xi*yfreqs+xj)*nchannels+ci] += 0.1 * xb[(xi*nBands+bi)*nchannels+ci]
				}
			}
		}
	}
}

// averageFrames ports the "average of consecutive frames" pass that makes the
// comparison slightly less sensitive by summing each bin with its predecessor.
func averageFrames(xps, yps []float32, nchannels, nframes, ybands, yfreqs int) {
	for bi := 0; bi < ybands; bi++ {
		for xj := bands[bi]; xj < bands[bi+1]; xj++ {
			for ci := 0; ci < nchannels; ci++ {
				xtmp := xps[xj*nchannels+ci]
				ytmp := yps[xj*nchannels+ci]
				for xi := 1; xi < nframes; xi++ {
					xtmp2 := xps[(xi*nFreqs+xj)*nchannels+ci]
					ytmp2 := yps[(xi*yfreqs+xj)*nchannels+ci]
					xps[(xi*nFreqs+xj)*nchannels+ci] += xtmp
					yps[(xi*yfreqs+xj)*nchannels+ci] += ytmp
					xtmp = xtmp2
					ytmp = ytmp2
				}
			}
		}
	}
}
