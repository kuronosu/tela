package apk

import (
	"encoding/binary"
	"unicode/utf16"
)

// The binary manifest and the resource table are both made of the chunks of
// the framework's ResourceTypes.h: a type, the size of the header, the size of
// all of it, the rest of the header and the body.
const (
	chunkStringPool     = 0x0001
	chunkTable          = 0x0002
	chunkXML            = 0x0003
	chunkStartNamespace = 0x0100
	chunkEndNamespace   = 0x0101
	chunkStartElement   = 0x0102
	chunkEndElement     = 0x0103
	chunkResourceMap    = 0x0180
	chunkPackage        = 0x0200
	chunkType           = 0x0201
	chunkTypeSpec       = 0x0202
)

// The types of a value (Res_value).
const (
	typeReference  = 0x01
	typeString     = 0x03
	typeIntDec     = 0x10
	typeIntHex     = 0x11
	typeIntBoolean = 0x12
)

// noString is the index that stands for no string.
const noString = 0xffffffff

var le = binary.LittleEndian

// chunk builds a chunk; header is what follows its first 8 bytes.
func chunk(typ uint16, header, body []byte) []byte {
	b := make([]byte, 0, 8+len(header)+len(body))
	b = le.AppendUint16(b, typ)
	b = le.AppendUint16(b, uint16(8+len(header)))
	b = le.AppendUint32(b, uint32(8+len(header)+len(body)))
	b = append(b, header...)
	return append(b, body...)
}

// words appends each v as a 32-bit word.
func words(b []byte, v ...uint32) []byte {
	for _, x := range v {
		b = le.AppendUint32(b, x)
	}
	return b
}

// value appends a Res_value.
func value(b []byte, typ uint8, data uint32) []byte {
	b = le.AppendUint16(b, 8)
	b = append(b, 0, typ)
	return le.AppendUint32(b, data)
}

// pool collects the strings of a string pool, each once.
type pool struct {
	strings []string
	index   map[string]uint32
}

func (p *pool) add(s string) uint32 {
	if i, ok := p.index[s]; ok {
		return i
	}
	if p.index == nil {
		p.index = map[string]uint32{}
	}
	i := uint32(len(p.strings))
	p.strings = append(p.strings, s)
	p.index[s] = i
	return i
}

// chunk encodes the pool in UTF-16: each string with its length before it and
// a zero after it.
func (p *pool) chunk() []byte {
	var offsets, data []byte
	for _, s := range p.strings {
		offsets = words(offsets, uint32(len(data)))
		u := utf16.Encode([]rune(s))
		if n := len(u); n > 0x7fff {
			data = le.AppendUint16(data, uint16(n>>16)|0x8000)
		}
		data = le.AppendUint16(data, uint16(len(u)))
		for _, c := range u {
			data = le.AppendUint16(data, c)
		}
		data = le.AppendUint16(data, 0)
	}
	for len(data)%4 != 0 {
		data = append(data, 0)
	}
	n := uint32(len(p.strings))
	// Count, styles, flags, start of the strings, start of the styles.
	header := words(nil, n, 0, 0, 28+4*n, 0)
	return chunk(chunkStringPool, header, append(offsets, data...))
}
