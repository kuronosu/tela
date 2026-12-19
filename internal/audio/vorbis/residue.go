// Copyright (c) 2016 Johann Freymuth
// SPDX-License-Identifier: MIT
//
// Ported from github.com/jfreymuth/vorbis, see THIRD_PARTY.md.

package vorbis

// residue has the spectrum over the floor (Vorbis I, 8).
type residue struct {
	kind            int
	begin, end      int
	partitionSize   int
	classifications int
	classbook       uint8
	books           [][8]int16 // of every class, by pass: -1 for none
	passes          int
}

func (x *residue) readFrom(r *bitReader, d *stream) error {
	x.kind = r.int(16)
	if x.kind > 2 {
		return errSetup
	}
	x.begin = r.int(24)
	x.end = r.int(24)
	x.partitionSize = r.int(24) + 1
	x.classifications = r.int(6) + 1
	x.classbook = uint8(r.read(8))
	if x.begin > x.end || int(x.classbook) >= len(d.codebooks) {
		return errSetup
	}
	// Every entry of the class book says the classes of so many partitions.
	// This bounds its dimensions too, but for a single class.
	book := &d.codebooks[x.classbook]
	for n, i := 1, 0; i < book.dimensions && x.classifications > 1; i++ {
		if n *= x.classifications; n > book.entries {
			return errSetup
		}
	}

	cascade := make([]uint8, x.classifications)
	for i := range cascade {
		cascade[i] = uint8(r.read(3))
		if r.bool() {
			cascade[i] |= uint8(r.read(5)) << 3
		}
	}
	x.books = make([][8]int16, x.classifications)
	for i := range x.books {
		for j := range x.books[i] {
			x.books[i][j] = -1
			if cascade[i]>>j&1 != 0 {
				book := uint8(r.read(8))
				if !d.hasValues(book) {
					return errSetup
				}
				x.books[i][j] = int16(book)
				x.passes = max(x.passes, j+1)
			}
		}
	}
	if r.eof {
		return errSetup
	}
	return nil
}

// scratch returns the length of the scratch space that decode needs for
// the channels of a stream.
func (x *residue) scratch(d *stream) int {
	n := d.blocksize[1] / 2 * d.channels
	perBook := d.codebooks[x.classbook].dimensions
	return d.channels * ((max(min(x.end, n)-x.begin, 0))/x.partitionSize + perBook)
}

// decode adds the residue to the channels of out, but for the ones whose
// skip is set.
func (x *residue) decode(r *bitReader, skip []bool, books []codebook, out [][]float32, classes []uint8) {
	if len(out) == 0 {
		return
	}
	n, ch := len(out[0]), len(out)
	if x.kind == 2 { // one vector with the channels interleaved
		some := false
		for _, s := range skip {
			some = some || !s
		}
		if !some {
			return
		}
		n *= ch
		ch = 1
		skip = noSkip[:]
	}
	begin, end := min(x.begin, n), min(x.end, n)
	classbook := &books[x.classbook]
	perBook := classbook.dimensions
	partitions := (end - begin) / x.partitionSize
	stride := partitions + perBook
	for pass := range x.passes {
		for partition := 0; partition < partitions; {
			if pass == 0 {
				for j := range ch {
					if skip[j] {
						continue
					}
					c := classbook.scalar(r)
					if r.eof {
						return
					}
					for i := perBook - 1; i >= 0; i-- {
						classes[j*stride+partition+i] = uint8(c % x.classifications)
						c /= x.classifications
					}
				}
			}
			for i := 0; i < perBook && partition < partitions; i++ {
				for j := range ch {
					if skip[j] {
						continue
					}
					book := x.books[classes[j*stride+partition]][pass]
					if book < 0 {
						continue
					}
					offset := begin + partition*x.partitionSize
					switch x.kind {
					case 0:
						books[book].addInterleaved(r, out[j][offset:offset+x.partitionSize])
					case 1:
						books[book].add(r, out[j][offset:offset+x.partitionSize])
					case 2:
						if len(out) == 2 {
							books[book].addStereo(r, out[0], out[1], offset, x.partitionSize)
						} else {
							books[book].addChannels(r, out, offset, x.partitionSize)
						}
					}
					if r.eof {
						return
					}
				}
				partition++
			}
		}
	}
}

var noSkip [1]bool

// add adds vectors to out, one after another.
func (c *codebook) add(r *bitReader, out []float32) {
	for len(out) > 0 {
		v := c.vector(r)
		if r.eof {
			return
		}
		v = v[:min(len(v), len(out))]
		for i, s := range v {
			out[i] += s
		}
		out = out[len(v):]
	}
}

// addInterleaved adds vectors to out, every one spread all over it.
func (c *codebook) addInterleaved(r *bitReader, out []float32) {
	step := len(out) / c.dimensions
	for i := range step {
		v := c.vector(r)
		if r.eof {
			return
		}
		for k, s := range v {
			out[i+k*step] += s
		}
	}
}

// addChannels adds vectors to n samples of the interleaved channels of out.
func (c *codebook) addChannels(r *bitReader, out [][]float32, offset, n int) {
	ch, i := offset%len(out), offset/len(out)
	for n > 0 {
		v := c.vector(r)
		if r.eof {
			return
		}
		v = v[:min(len(v), n)]
		n -= len(v)
		for _, s := range v {
			out[ch][i] += s
			if ch++; ch == len(out) {
				ch = 0
				i++
			}
		}
	}
}

// addStereo is addChannels for two channels.
func (c *codebook) addStereo(r *bitReader, left, right []float32, offset, n int) {
	for n > 0 {
		v := c.vector(r)
		if r.eof {
			return
		}
		v = v[:min(len(v), n)]
		n -= len(v)
		if len(v)&1 == 0 && offset&1 == 0 {
			l, r := left[offset/2:][:len(v)/2], right[offset/2:][:len(v)/2]
			for i := range l {
				l[i] += v[2*i]
				r[i] += v[2*i+1]
			}
			offset += len(v)
			continue
		}
		for _, s := range v {
			if offset&1 == 0 {
				left[offset/2] += s
			} else {
				right[offset/2] += s
			}
			offset++
		}
	}
}
