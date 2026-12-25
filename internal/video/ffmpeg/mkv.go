package ffmpeg

import (
	"encoding/binary"
	"math"
)

// What goes in is Matroska (RFC 9559), as a live encoder writes it: a header, and a
// cluster for each packet, with its time in units of 100 ns (sysdec's).

// element appends an element with its content.
func element(dst []byte, id uint32, data ...byte) []byte {
	return append(open(dst, id, len(data)), data...)
}

// open appends the start of an element whose content has n bytes.
func open(dst []byte, id uint32, n int) []byte {
	b := binary.BigEndian.AppendUint32(nil, id)
	for b[0] == 0 {
		b = b[1:]
	}
	return binary.BigEndian.AppendUint64(append(dst, b...), 1<<56|uint64(n))
}

func number(dst []byte, id uint32, v uint64) []byte {
	return element(dst, id, binary.BigEndian.AppendUint64(nil, v)...)
}

// input is what the header says of the track.
type input struct {
	codec         string
	private       []byte
	width, height int // of a video
	rate          int // of a sound
	channels      int
}

// header is what goes before the packets.
func (t input) header() []byte {
	var e []byte
	e = number(e, 0xD7, 1)   // TrackNumber
	e = number(e, 0x73C5, 1) // TrackUID
	e = element(e, 0x86, []byte(t.codec)...)
	if len(t.private) > 0 {
		e = element(e, 0x63A2, t.private...)
	}
	if t.rate == 0 {
		e = number(e, 0x83, 1) // TrackType
		var v []byte
		v = number(v, 0xB0, uint64(t.width))
		v = number(v, 0xBA, uint64(t.height))
		e = element(e, 0xE0, v...)
	} else {
		e = number(e, 0x83, 2)
		var a []byte
		a = element(a, 0xB5, binary.BigEndian.AppendUint64(nil, math.Float64bits(float64(t.rate)))...)
		a = number(a, 0x9F, uint64(t.channels))
		e = element(e, 0xE1, a...)
	}
	b := element(nil, 0x1A45DFA3, element(nil, 0x4282, []byte("matroska")...)...)
	b = binary.BigEndian.AppendUint64(append(b, 0x18, 0x53, 0x80, 0x67), 1<<57-1) // the Segment, of unknown size
	b = element(b, 0x1549A966, number(nil, 0x2AD7B1, 100)...)                     // Info, with TimestampScale
	return element(b, 0x1654AE6B, element(nil, 0xAE, e...)...)
}

// cluster appends a packet, whose data is all the parts.
func cluster(dst []byte, at int64, key bool, parts ...[]byte) []byte {
	n := 4
	for _, p := range parts {
		n += len(p)
	}
	const before = (1 + 8 + 8) + (1 + 8) // Timestamp, and the start of SimpleBlock
	dst = open(dst, 0x1F43B675, before+n)
	dst = number(dst, 0xE7, uint64(at))
	dst = open(dst, 0xA3, n)
	flags := byte(0)
	if key {
		flags = 0x80
	}
	dst = append(dst, 0x81, 0, 0, flags) // the track, no time after the cluster's
	for _, p := range parts {
		dst = append(dst, p...)
	}
	return dst
}
