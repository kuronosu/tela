// Copyright (c) 2016 Johann Freymuth
// SPDX-License-Identifier: MIT
//
// Ported from github.com/jfreymuth/vorbis, see THIRD_PARTY.md.

package vorbis

import "encoding/binary"

// bitReader reads a packet, from the least significant bit of every byte
// on. Past the end it gives zeros and sets eof, which is not an error in the
// middle of an audio packet: what it has counts (Vorbis I, 4.3.1).
type bitReader struct {
	data     []byte
	position int
	buf      uint64 // zeros above bitsLeft
	bitsLeft uint
	eof      bool
}

func (r *bitReader) reset(data []byte) { *r = bitReader{data: data} }

// left returns how many bits are left.
func (r *bitReader) left() int { return int(r.bitsLeft) + 8*(len(r.data)-r.position) }

// refill leaves from 56 to 63 bits in buf, or all that are left.
func (r *bitReader) refill() {
	if r.position+8 <= len(r.data) {
		r.buf |= binary.LittleEndian.Uint64(r.data[r.position:]) << r.bitsLeft
		n := (63 - r.bitsLeft) / 8
		r.position += int(n)
		r.bitsLeft += 8 * n
		r.buf &= 1<<r.bitsLeft - 1
		return
	}
	for r.bitsLeft < 56 && r.position < len(r.data) {
		r.buf |= uint64(r.data[r.position]) << r.bitsLeft
		r.bitsLeft += 8
		r.position++
	}
}

// read returns the next n bits, 32 at most.
func (r *bitReader) read(n uint) uint32 {
	if r.bitsLeft < n {
		r.refill()
		if r.bitsLeft < n {
			r.eof = true
			r.buf, r.bitsLeft = 0, 0
			return 0
		}
	}
	val := uint32(r.buf & (1<<n - 1))
	r.buf >>= n
	r.bitsLeft -= n
	return val
}

func (r *bitReader) int(n uint) int { return int(r.read(n)) }
func (r *bitReader) bool() bool     { return r.read(1) == 1 }
