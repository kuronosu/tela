// Package codectest has what the tests of the codec packages share (ADR-341):
// a minimal IVF and Matroska reader, so that they do not depend on the
// containers of internal/video (which they sit below), the hash of a frame as
// the test vectors of libvpx and libaom take it, and the fetch of those
// vectors. Only tests import it.
package codectest

import (
	"encoding/binary"
	"errors"
	"time"

	"github.com/kuronosu/tela/internal/video/media"
)

// ReadIVF returns the packets of an IVF file and its fourcc.
func ReadIVF(b []byte) (fourcc string, pkts []media.Packet, err error) {
	if len(b) < 32 || string(b[:4]) != "DKIF" {
		return "", nil, errors.New("not an IVF file")
	}
	hdr := int(binary.LittleEndian.Uint16(b[6:]))
	fourcc = string(b[8:12])
	den := int64(binary.LittleEndian.Uint32(b[16:]))
	num := int64(binary.LittleEndian.Uint32(b[20:]))
	if den == 0 || num == 0 {
		den, num = 1000, 1
	}
	b = b[hdr:]
	for len(b) >= 12 {
		n := int(binary.LittleEndian.Uint32(b))
		ts := int64(binary.LittleEndian.Uint64(b[4:]))
		if n < 0 || len(b) < 12+n {
			return fourcc, pkts, errors.New("truncated IVF frame")
		}
		pts := time.Duration(ts * num * int64(time.Second) / den)
		pkts = append(pkts, media.Packet{PTS: pts, DTS: pts, Data: b[12 : 12+n], Key: true})
		b = b[12+n:]
	}
	return fourcc, pkts, nil
}

// Matroska is what the first video track of a Matroska or WebM file holds.
type Matroska struct {
	CodecID      string
	CodecPrivate []byte
	Packets      []media.Packet
}

// ReadMatroska reads the first video track of a Matroska or WebM file, with a
// walk that goes through the master elements that it knows and skips the
// rest: no lacing, no seeking, enough for test vectors.
func ReadMatroska(b []byte) (*Matroska, error) {
	type track struct {
		num, kind int
		id        string
		priv      []byte
	}
	var (
		tracks  []*track
		cur     *track
		scale   = int64(1000000)
		cluster int64
		blocks  []struct {
			track int
			pts   time.Duration
			key   bool
			data  []byte
		}
	)
	be := func(p []byte) (v int64) {
		for _, c := range p {
			v = v<<8 | int64(c)
		}
		return v
	}
	for len(b) > 0 {
		id, n := vint(b, true)
		if n == 0 {
			return nil, errors.New("bad Matroska element id")
		}
		b = b[n:]
		size, n := vint(b, false)
		if n == 0 {
			return nil, errors.New("bad Matroska element size")
		}
		b = b[n:]
		switch id {
		case 0x18538067, 0x1F43B675, 0xA0, 0x1654AE6B, 0x1549A966: // go inside
			continue
		case 0xAE:
			cur = &track{}
			tracks = append(tracks, cur)
			continue
		}
		if size < 0 || int(size) > len(b) { // unknown size of an element that is no master
			return nil, errors.New("truncated Matroska element")
		}
		p := b[:size]
		b = b[size:]
		switch id {
		case 0x2AD7B1:
			scale = be(p)
		case 0xE7:
			cluster = be(p)
		case 0xD7:
			if cur != nil {
				cur.num = int(be(p))
			}
		case 0x83:
			if cur != nil {
				cur.kind = int(be(p))
			}
		case 0x86:
			if cur != nil {
				cur.id = string(p)
			}
		case 0x63A2:
			if cur != nil {
				cur.priv = p
			}
		case 0xA3, 0xA1:
			num, n := vint(p, false)
			if n == 0 || len(p) < n+3 {
				return nil, errors.New("bad Matroska block")
			}
			rel := int16(binary.BigEndian.Uint16(p[n:]))
			flags := p[n+2]
			if flags&6 != 0 {
				return nil, errors.New("laced Matroska block")
			}
			blocks = append(blocks, struct {
				track int
				pts   time.Duration
				key   bool
				data  []byte
			}{int(num), time.Duration((cluster + int64(rel)) * scale), id == 0xA1 || flags&0x80 != 0, p[n+3:]})
		}
	}
	var v *track
	for _, t := range tracks {
		if t.kind == 1 {
			v = t
			break
		}
	}
	if v == nil {
		return nil, errors.New("no video track")
	}
	m := &Matroska{CodecID: v.id, CodecPrivate: v.priv}
	for _, bl := range blocks {
		if bl.track == v.num {
			m.Packets = append(m.Packets, media.Packet{Track: v.num, PTS: bl.pts, DTS: bl.pts, Key: bl.key, Data: bl.data})
		}
	}
	return m, nil
}

// vint reads an EBML variable-length integer: an id keeps its marker bits, a
// size loses them and is -1 when it says "unknown".
func vint(b []byte, id bool) (int64, int) {
	if len(b) == 0 || b[0] == 0 {
		return 0, 0
	}
	n := 1
	for b[0]&(0x80>>(n-1)) == 0 {
		n++
	}
	if len(b) < n {
		return 0, 0
	}
	v := int64(b[0])
	if !id {
		v &= int64(0xff >> n)
	}
	unknown := v == int64(0xff>>n)
	for _, c := range b[1:n] {
		v = v<<8 | int64(c)
		unknown = unknown && c == 0xff
	}
	if !id && unknown {
		return -1, n
	}
	return v, n
}
