package iphone

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"time"
	"unicode/utf16"
)

// Binary property lists: "bplist00", the objects, a table with the offset of
// each, and a trailer of 32 bytes. An object starts with a byte whose high
// half is its type and whose low half is its size, or 15 if the size is in an
// integer that follows. Arrays and dictionaries hold numbers of objects.

var errBinary = errors.New("a binary property list that is not valid")

// appleEpoch is the zero of dates.
var appleEpoch = time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)

type binaryReader struct {
	b       []byte // without the trailer
	offsets []byte
	offSize int
	refSize int
	count   uint64
	left    int // objects that may still be read: a few can hold each other many times
}

// decodeBinary reads a binary property list into the values of
// internal/plist; a null is nil, and a UID is its number.
func decodeBinary(b []byte) (any, error) {
	const head, trailer = 8, 32
	if len(b) < head+trailer || string(b[:head]) != "bplist00" {
		return nil, errBinary
	}
	t := b[len(b)-trailer:]
	b = b[:len(b)-trailer]
	r := &binaryReader{b: b, offSize: int(t[6]), refSize: int(t[7]), count: binary.BigEndian.Uint64(t[8:])}
	root, table := binary.BigEndian.Uint64(t[16:]), binary.BigEndian.Uint64(t[24:])
	if r.offSize < 1 || r.offSize > 8 || r.refSize < 1 || r.refSize > 8 || table > uint64(len(b)) ||
		r.count > (uint64(len(b))-table)/uint64(r.offSize) {
		return nil, errBinary
	}
	r.offsets = b[table:]
	r.left = 16*int(r.count) + 1024
	return r.object(root, 0)
}

// uintOf is a big-endian number of 1 to 8 bytes.
func uintOf(b []byte) uint64 {
	var n uint64
	for _, c := range b {
		n = n<<8 | uint64(c)
	}
	return n
}

// take cuts n bytes from the front of b.
func take(b *[]byte, n uint64) ([]byte, error) {
	if n > uint64(len(*b)) {
		return nil, errBinary
	}
	got := (*b)[:n]
	*b = (*b)[n:]
	return got, nil
}

func (r *binaryReader) object(ref uint64, depth int) (any, error) {
	r.left--
	if ref >= r.count || depth > 64 || r.left < 0 {
		return nil, errBinary
	}
	at := uintOf(r.offsets[ref*uint64(r.offSize):][:r.offSize])
	if at >= uint64(len(r.b)) {
		return nil, errBinary
	}
	b := r.b[at+1:]
	kind, low := r.b[at]>>4, uint64(r.b[at]&15)
	n := low
	if low == 15 && kind >= 4 && kind != 8 {
		size, err := take(&b, 1)
		if err != nil || size[0]>>4 != 1 || size[0]&15 > 3 {
			return nil, errBinary
		}
		if size, err = take(&b, 1<<(size[0]&15)); err != nil {
			return nil, err
		}
		if n = uintOf(size); n > uint64(len(r.b)) {
			return nil, errBinary
		}
	}
	switch kind {
	case 0:
		switch low {
		case 0:
			return nil, nil
		case 8:
			return false, nil
		case 9:
			return true, nil
		}
	case 1: // unsigned up to 4 bytes, signed with 8; 16 are for the largest unsigned
		if low > 4 {
			return nil, errBinary
		}
		v, err := take(&b, 1<<low)
		if err != nil {
			return nil, err
		}
		if low == 4 {
			if uintOf(v[:8]) != 0 || v[8] > 127 {
				return nil, fmt.Errorf("%w: an integer that is too large", errBinary)
			}
			v = v[8:]
		}
		return int64(uintOf(v)), nil
	case 2, 3:
		v, err := take(&b, 1<<low)
		if err != nil {
			return nil, err
		}
		var f float64
		switch len(v) {
		case 4:
			f = float64(math.Float32frombits(uint32(uintOf(v))))
		case 8:
			f = math.Float64frombits(uintOf(v))
		default:
			return nil, errBinary
		}
		if kind == 2 {
			return f, nil
		}
		whole, part := math.Modf(f)
		if !(math.Abs(whole) < 1<<40) {
			return nil, errBinary
		}
		return time.Unix(appleEpoch.Unix()+int64(whole), int64(part*1e9)).UTC(), nil
	case 4:
		v, err := take(&b, n)
		return append([]byte{}, v...), err
	case 5:
		v, err := take(&b, n)
		return string(v), err
	case 6:
		v, err := take(&b, 2*n)
		units := make([]uint16, len(v)/2)
		for i := range units {
			units[i] = binary.BigEndian.Uint16(v[2*i:])
		}
		return string(utf16.Decode(units)), err
	case 8:
		v, err := take(&b, low+1)
		if err != nil || len(v) > 8 {
			return nil, errBinary
		}
		return int64(uintOf(v)), nil
	case 10, 12: // array, set
		refs, err := take(&b, n*uint64(r.refSize))
		if err != nil {
			return nil, err
		}
		list := make([]any, 0, n)
		for range n {
			v, err := r.object(r.ref(&refs), depth+1)
			if err != nil {
				return nil, err
			}
			list = append(list, v)
		}
		return list, nil
	case 13:
		keys, err := take(&b, n*uint64(r.refSize))
		if err != nil {
			return nil, err
		}
		values, err := take(&b, n*uint64(r.refSize))
		if err != nil {
			return nil, err
		}
		d := make(dict, n)
		for range n {
			k, err := r.object(r.ref(&keys), depth+1)
			if err != nil {
				return nil, err
			}
			key, ok := k.(string)
			if !ok {
				return nil, errBinary
			}
			if d[key], err = r.object(r.ref(&values), depth+1); err != nil {
				return nil, err
			}
		}
		return d, nil
	}
	return nil, errBinary
}

// ref cuts the number of an object from the front of b.
func (r *binaryReader) ref(b *[]byte) uint64 {
	n := uintOf((*b)[:r.refSize])
	*b = (*b)[r.refSize:]
	return n
}
