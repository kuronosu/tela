// Copyright (c) 2016 Johann Freymuth
// SPDX-License-Identifier: MIT
//
// Ported from github.com/jfreymuth/vorbis, see THIRD_PARTY.md.

package vorbis

import (
	"math"
	"math/bits"
)

const codebookPattern = 0x564342 // "BCV"

// The limits of a setup header. The specification lets a few bytes ask for
// gigabytes; the codebooks of libvorbis have up to 6561 entries, and 100,000
// values all together.
const (
	maxEntries = 1 << 18 // of a codebook
	maxValues  = 1 << 21 // of all the codebooks, with one more for every entry
)

type codebook struct {
	dimensions int
	entries    int
	code       huffmanCode
	values     []float32 // dimensions for every entry, nil if it has none
}

// readFrom reads a codebook (Vorbis I, 3.2.1). values is how many values it
// may still have.
func (c *codebook) readFrom(r *bitReader, values *int) error {
	if r.read(24) != codebookPattern {
		return errSetup
	}
	c.dimensions = r.int(16)
	c.entries = r.int(24)
	if c.dimensions == 0 || c.entries == 0 {
		return errSetup
	}
	// The code of a book takes memory for every entry, values or not.
	if *values -= c.entries; c.entries > maxEntries || *values < 0 {
		return errLarge
	}
	lengths := make([]uint8, c.entries)
	if ordered := r.bool(); !ordered {
		sparse := r.bool()
		for i := range lengths {
			if !sparse || r.bool() {
				lengths[i] = uint8(r.read(5)) + 1
			}
		}
	} else {
		length := r.int(5) + 1
		for i := 0; i < c.entries; length++ {
			n := r.int(ilog(c.entries - i))
			if n > c.entries-i || length > 32 || r.eof {
				return errSetup
			}
			for ; n > 0; n-- {
				lengths[i] = uint8(length)
				i++
			}
		}
	}
	if r.eof || !c.code.build(lengths) {
		return errSetup
	}

	lookupType := r.read(4)
	if lookupType == 0 {
		return nil
	}
	if lookupType > 2 {
		return errSetup
	}
	minimum := float32Unpack(r.read(32))
	delta := float32Unpack(r.read(32))
	valueBits := uint(r.read(4)) + 1
	sequence := r.bool()
	if c.dimensions > *values/c.entries { // their product may not fit in an int
		return errLarge
	}
	n := c.entries * c.dimensions
	*values -= n
	if lookupType == 1 {
		n = lookup1Values(c.entries, c.dimensions)
	}
	if r.left() < n*int(valueBits) {
		return errSetup
	}
	multiplicands := make([]float32, n)
	for i := range multiplicands {
		multiplicands[i] = float32(r.read(valueBits))
	}
	c.values = make([]float32, c.entries*c.dimensions)
	for entry := range c.entries {
		last := float32(0)
		rest := entry // the digits of entry in base n pick the values of type 1
		for i := entry * c.dimensions; i < (entry+1)*c.dimensions; i++ {
			k := i
			if lookupType == 1 {
				k = rest % n
				rest /= n
			}
			c.values[i] = multiplicands[k]*delta + minimum + last
			if sequence {
				last = c.values[i]
			}
		}
	}
	return nil
}

func (c *codebook) scalar(r *bitReader) int { return c.code.lookup(r) }

func (c *codebook) vector(r *bitReader) []float32 {
	i := c.code.lookup(r) * c.dimensions
	return c.values[i : i+c.dimensions : i+c.dimensions]
}

// ilog is the number of bits of x.
func ilog(x int) uint { return uint(bits.Len(uint(x))) }

// lookup1Values returns the largest n whose power dim is not over entries.
// Upstream works it out with math.Pow, which is not exact.
func lookup1Values(entries, dim int) int {
	fits := func(n int) bool {
		p := 1
		for range dim {
			if p *= n; p > entries {
				return false
			}
			if n == 1 {
				break
			}
		}
		return true
	}
	n := 1
	for fits(n + 1) {
		n++
	}
	return n
}

func float32Unpack(x uint32) float32 {
	mantissa := float64(x & 0x1fffff)
	if x&0x80000000 != 0 {
		mantissa = -mantissa
	}
	exponent := (x & 0x7fe00000) >> 21
	return float32(math.Ldexp(mantissa, int(exponent)-788))
}
