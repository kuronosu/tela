// Copyright (c) 2016 Johann Freymuth
// SPDX-License-Identifier: MIT
//
// Ported from github.com/jfreymuth/vorbis, see THIRD_PARTY.md.
package vorbis

import (
	"encoding/binary"

	"github.com/kuronosu/tela/internal/audio/ogg"
)

type floor interface {
	// decode reads the floor of a channel into data, and returns false if
	// the channel is silent.
	decode(r *bitReader, books []codebook, data *floorData) bool
	// apply multiplies a spectrum by it. long is 1 for a long block.
	apply(out []float32, long int, data *floorData)
}

// floorData is the floor of a channel in a packet.
type floorData struct {
	// Type 0.
	amplitude    uint32
	coefficients [255]float32
	// Type 1.
	y [maxPosts]int
}

type mapping struct {
	couplings []coupling
	mux       []uint8 // the submap of every channel
	submaps   []submap
}

type coupling struct{ magnitude, angle uint8 }

type submap struct {
	floor, residue uint8
	channels       []uint8
}

type mode struct{ long, mapping uint8 }

// readIdentification reads the first header (Vorbis I, 4.2.2).
func (d *stream) readIdentification(h []byte) error {
	if len(h) < 23 || binary.LittleEndian.Uint32(h) != 0 {
		return errSetup
	}
	d.channels = int(h[4])
	d.rate = int(binary.LittleEndian.Uint32(h[5:]))
	short, long := h[21]&15, h[21]>>4
	if d.channels == 0 || d.rate == 0 || short < 6 || long > 13 || short > long || h[22]&1 == 0 {
		return errSetup
	}
	d.blocksize = [2]int{1 << short, 1 << long}
	return nil
}

// hasValues reports whether a codebook exists and gives vectors.
func (d *stream) hasValues(book uint8) bool {
	return int(book) < len(d.codebooks) && d.codebooks[book].values != nil
}

// readSetup reads the last header (Vorbis I, 4.2.4). It checks everything
// that the decoding of a packet takes for granted; upstream checks little.
func (d *stream) readSetup(header []byte) error {
	r := &bitReader{data: header}

	d.codebooks = make([]codebook, r.read(8)+1)
	values := maxValues
	for i := range d.codebooks {
		if err := d.codebooks[i].readFrom(r, &values); err != nil {
			return err
		}
	}

	for range r.read(6) + 1 { // time domain transforms, not used
		if r.read(16) != 0 {
			return errSetup
		}
	}

	d.floors = make([]floor, r.read(6)+1)
	for i := range d.floors {
		var err error
		switch r.read(16) {
		case 0:
			f := new(floor0)
			err = f.readFrom(r, d)
			d.floors[i] = f
		case 1:
			f := new(floor1)
			err = f.readFrom(r, d)
			d.floors[i] = f
		default:
			err = errSetup
		}
		if err != nil {
			return err
		}
	}

	d.residues = make([]residue, r.read(6)+1)
	scratch := 0
	for i := range d.residues {
		x := &d.residues[i]
		if err := x.readFrom(r, d); err != nil {
			return err
		}
		scratch = max(scratch, x.scratch(d))
	}
	d.classes = make([]uint8, scratch)

	d.mappings = make([]mapping, r.read(6)+1)
	for i := range d.mappings {
		if err := d.mappings[i].readFrom(r, d); err != nil {
			return err
		}
	}

	d.modes = make([]mode, r.read(6)+1)
	for i := range d.modes {
		m := &d.modes[i]
		m.long = uint8(r.read(1))
		if r.read(16+16) != 0 { // window and transform types
			return errSetup
		}
		m.mapping = uint8(r.read(8))
		if int(m.mapping) >= len(d.mappings) {
			return errSetup
		}
	}
	if !r.bool() {
		return errSetup
	}
	d.makeBuffers()
	return nil
}

func (m *mapping) readFrom(r *bitReader, d *stream) error {
	if r.read(16) != 0 {
		return errSetup
	}
	m.submaps = make([]submap, 1)
	if r.bool() {
		m.submaps = make([]submap, r.read(4)+1)
	}
	if r.bool() {
		m.couplings = make([]coupling, r.read(8)+1)
		bits := ilog(d.channels - 1)
		for i := range m.couplings {
			c := coupling{uint8(r.read(bits)), uint8(r.read(bits))}
			if c.magnitude == c.angle || int(max(c.magnitude, c.angle)) >= d.channels {
				return errSetup
			}
			m.couplings[i] = c
		}
	}
	if r.read(2) != 0 {
		return errSetup
	}
	for ch := range d.channels {
		i := 0
		if len(m.submaps) > 1 {
			i = r.int(4)
		}
		if i >= len(m.submaps) {
			return errSetup
		}
		m.mux = append(m.mux, uint8(i))
		m.submaps[i].channels = append(m.submaps[i].channels, uint8(ch))
	}
	for i := range m.submaps {
		r.read(8) // time configuration, not used
		s := &m.submaps[i]
		s.floor, s.residue = uint8(r.read(8)), uint8(r.read(8))
		if int(s.floor) >= len(d.floors) || int(s.residue) >= len(d.residues) {
			return errSetup
		}
	}
	return nil
}

func (d *stream) makeBuffers() {
	for i, n := range d.blocksize {
		d.slopes[i] = makeSlope(n / 2)
		generateIMDCTLookup(n, &d.lookup[i])
	}
	d.order = ogg.ChannelOrder(d.channels)
	d.data = make([]floorData, d.channels)
	d.silent = make([]bool, d.channels)
	d.empty = make([]bool, d.channels)
	d.skip = make([]bool, d.channels)
	d.vectors = make([][]float32, d.channels)
	d.spectrum = make([][]float32, d.channels)
	d.raw = make([][]float32, d.channels)
	d.last = make([][]float32, d.channels)
	long := d.blocksize[1]
	all := make([]float32, d.channels*(long/2+2*long))
	for ch := range d.channels {
		d.spectrum[ch], all = all[:long/2], all[long/2:]
		d.raw[ch], all = all[:long], all[long:]
		d.last[ch], all = all[:long], all[long:]
	}
}
