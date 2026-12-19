// Copyright (c) 2016 Johann Freymuth
// SPDX-License-Identifier: MIT
//
// Ported from github.com/jfreymuth/vorbis, see THIRD_PARTY.md.

package vorbis

import "math/bits"

// fastBits is how many bits of a codeword are looked up at once.
const fastBits = 9

// huffmanCode decodes the entries of a codebook. Upstream builds a tree of
// every codeword by looking for room for each one; here the codewords are
// worked out first (Vorbis I, 3.2.1), which finds the codes that are not
// valid, and only the ones longer than fastBits are in a tree.
type huffmanCode struct {
	// table has, for the next fastBits bits, value<<6 | length of the
	// codeword they start with, node<<6 | longCode if it is longer, and 0
	// if there is none.
	table [1 << fastBits]uint32
	// tree has the two children of a node: value<<1 | 1 for a codeword,
	// node<<1 for another node, 0 for nothing.
	tree [][2]uint32
}

const longCode = 63

// lookup reads a codeword and returns its entry. With none it sets eof.
func (h *huffmanCode) lookup(r *bitReader) int {
	if r.bitsLeft < 32 {
		r.refill()
	}
	e := h.table[r.buf&(1<<fastBits-1)]
	n := uint(e & 63)
	if n == longCode {
		n = fastBits
		for code := r.buf >> fastBits; ; code >>= 1 {
			next := h.tree[e>>6][code&1]
			n++
			if next&1 != 0 {
				e = next >> 1 << 6
				break
			}
			if next == 0 {
				n = 64
				break
			}
			e = next >> 1 << 6
		}
	}
	if n-1 >= r.bitsLeft { // more than there are, or 0: no codeword
		r.eof = true
		r.buf, r.bitsLeft, r.position = 0, 0, len(r.data)
		return 0
	}
	r.buf >>= n
	r.bitsLeft -= n
	return int(e >> 6)
}

// build makes the code from the length of the codeword of every entry, 0
// for an entry that is not used. It returns false if they do not fit.
func (h *huffmanCode) build(lengths []uint8) bool {
	used, last := 0, 0
	for i, n := range lengths {
		if n > 0 {
			used++
			last = i
		}
	}
	if used == 1 {
		// One entry takes one bit, of either value.
		for i := range h.table {
			h.table[i] = uint32(last)<<6 | 1
		}
		return true
	}
	// free[n] is the first codeword of n bits that is free, from the top bit
	// down, 0 if there is none; the one of all the bits zero is taken first.
	var free [33]uint32
	first := true
	for i, n := range lengths {
		if n == 0 {
			continue
		}
		var code uint32
		if first {
			first = false
			for k := uint8(1); k <= n; k++ {
				free[k] = 1 << (32 - k)
			}
		} else {
			k := n
			for k > 0 && free[k] == 0 {
				k--
			}
			if k == 0 {
				return false
			}
			code = free[k]
			free[k] = 0
			for k++; k <= n; k++ {
				free[k] = code + 1<<(32-k)
			}
		}
		if !h.put(uint32(i), bits.Reverse32(code), uint(n)) {
			return false
		}
	}
	return true
}

func (h *huffmanCode) put(entry, code uint32, n uint) bool {
	if n <= fastBits {
		for i := code; i < 1<<fastBits; i += 1 << n {
			h.table[i] = entry<<6 | uint32(n)
		}
		return true
	}
	root := &h.table[code&(1<<fastBits-1)]
	if *root == 0 {
		*root = h.node()<<6 | longCode
	}
	at := *root >> 6
	for k := uint(fastBits); ; k++ {
		bit := code >> k & 1
		if k == n-1 {
			h.tree[at][bit] = entry<<1 | 1
			return true
		}
		if h.tree[at][bit] == 0 {
			if len(h.tree) > 4*maxEntries {
				return false
			}
			next := h.node()
			h.tree[at][bit] = next << 1
		}
		at = h.tree[at][bit] >> 1
	}
}

// node adds a node to the tree. The first one is not used: 0 is nothing.
func (h *huffmanCode) node() uint32 {
	if h.tree == nil {
		h.tree = make([][2]uint32, 1, 64)
	}
	h.tree = append(h.tree, [2]uint32{})
	return uint32(len(h.tree) - 1)
}
