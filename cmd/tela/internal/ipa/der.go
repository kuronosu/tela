package ipa

import (
	"bytes"
	"fmt"
	"maps"
	"math/big"
	"slices"

	"github.com/kuronosu/tela/internal/plist"
)

// The DER tags that a signature is made of.
const (
	tagBool     = 0x01
	tagInteger  = 0x02
	tagOctets   = 0x04
	tagNull     = 0x05
	tagUTF8     = 0x0c
	tagSequence = 0x30
	tagSet      = 0x31
	tagContext  = 0xa0 // [0], constructed

	// Those of the entitlements: [APPLICATION 16] and [16].
	tagEntitlements = 0x70
	tagDict         = 0xb0
)

// tlv is a DER value: its tag, its length and the parts joined.
func tlv(tag byte, parts ...[]byte) []byte {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	b := append(make([]byte, 0, n+6), tag)
	if n < 0x80 {
		b = append(b, byte(n))
	} else {
		size := big.NewInt(int64(n)).Bytes()
		b = append(append(b, 0x80|byte(len(size))), size...)
	}
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}

// setOf is a SET OF, whose elements DER wants in the order of their bytes.
func setOf(tag byte, parts ...[]byte) []byte {
	slices.SortFunc(parts, bytes.Compare)
	return tlv(tag, parts...)
}

func derInt(n int64) []byte {
	// The shortest two's complement: a byte goes while the next one still
	// has its sign.
	b := be.AppendUint64(nil, uint64(n))
	for len(b) > 1 && (b[0] == 0 && b[1] < 0x80 || b[0] == 0xff && b[1] >= 0x80) {
		b = b[1:]
	}
	return tlv(tagInteger, b)
}

// derEntitlements is the form of the entitlements that iOS 15 and later read:
// version 1, then dictionaries as a [16] of key and value pairs.
func derEntitlements(d plist.Dict) ([]byte, error) {
	v, err := derValue(d, "entitlements")
	if err != nil {
		return nil, err
	}
	return tlv(tagEntitlements, derInt(1), v), nil
}

func derValue(v any, path string) ([]byte, error) {
	switch v := v.(type) {
	case bool:
		if v {
			return tlv(tagBool, []byte{0xff}), nil
		}
		return tlv(tagBool, []byte{0}), nil
	case int64:
		return derInt(v), nil
	case string:
		return tlv(tagUTF8, []byte(v)), nil
	case plist.Array:
		var items [][]byte
		for _, e := range v {
			item, err := derValue(e, path)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		return tlv(tagSequence, items...), nil
	case plist.Dict:
		var pairs [][]byte
		for _, k := range slices.Sorted(maps.Keys(v)) {
			item, err := derValue(v[k], path+"."+k)
			if err != nil {
				return nil, err
			}
			pairs = append(pairs, tlv(tagSequence, tlv(tagUTF8, []byte(k)), item))
		}
		return tlv(tagDict, pairs...), nil
	}
	return nil, fmt.Errorf("ipa: %s: a %T cannot be an entitlement", path, v)
}
