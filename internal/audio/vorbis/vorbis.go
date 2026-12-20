// Package vorbis decodes Ogg Vorbis (ADR-338).
//
// The decoding of the packets is ported from github.com/jfreymuth/vorbis,
// with its setup checked, its type 0 floors corrected, no allocation per
// packet and packets that are cut decoded up to where they end; the
// container is package ogg's.
package vorbis

import (
	"fmt"
	"io"

	"github.com/kuronosu/tela/internal/audio/ogg"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

var (
	errSetup = fmt.Errorf("vorbis: %w: the headers are damaged", pcm.ErrFormat)
	errLarge = fmt.Errorf("vorbis: %w: the codebooks are too large", pcm.ErrUnsupported)
)

// NewDecoder returns a decoder of an Ogg Vorbis stream. It reads the
// headers, and if r is an io.Seeker, the end of the source, for the length.
func NewDecoder(r io.Reader) (pcm.Decoder, error) {
	d, err := ogg.NewDecoder(r, new(stream))
	if err != nil {
		return nil, err
	}
	return d, nil
}

// NewStream returns a decoder of the packets of a Vorbis stream that is not in
// Ogg, such as a track of a Matroska or MP4 file (package video): its three
// headers go to Header, in order, and then each packet to Duration and
// Decode.
func NewStream() ogg.Stream { return new(stream) }

// stream is the ogg.Stream of Vorbis.
type stream struct {
	channels, rate int
	blocksize      [2]int // of the short and the long blocks
	tags           pcm.Tags

	codebooks []codebook
	floors    []floor
	residues  []residue
	mappings  []mapping
	modes     []mode

	slopes [2][]float32
	lookup [2]imdctLookup
	order  []uint8 // see ogg.ChannelOrder

	// Scratch space of Decode, by channel in the order of Vorbis.
	r        bitReader
	data     []floorData
	silent   []bool // without a floor
	empty    []bool // without a residue
	spectrum [][]float32
	raw      [][]float32
	skip     []bool
	vectors  [][]float32
	classes  []uint8

	// The block before the next packet: 0 if there is none.
	last     [][]float32
	lastSize int
}

func (d *stream) Codec() ogg.Codec { return ogg.Vorbis }

// Header implements ogg.Stream (Vorbis I, 4.2.1).
func (d *stream) Header(i int, packet []byte) (done bool, err error) {
	if i == 0 {
		*d = stream{}
	}
	if i > 2 || len(packet) < 7 || int(packet[0]) != 2*i+1 || string(packet[1:7]) != "vorbis" {
		return false, errSetup
	}
	switch packet = packet[7:]; i {
	case 0:
		if err := d.readIdentification(packet); err != nil {
			return false, err
		}
		// Before anything is made for that many channels.
		return false, d.format().Check()
	case 1:
		d.tags = ogg.Comments(packet)
		return false, nil
	}
	return true, d.readSetup(packet)
}

func (d *stream) format() pcm.Format { return pcm.Format{Rate: d.rate, Channels: d.channels} }

// Info implements ogg.Stream.
func (d *stream) Info() ogg.Info {
	return ogg.Info{Format: d.format(), Tags: d.tags, MaxFrames: d.blocksize[1] / 2}
}
