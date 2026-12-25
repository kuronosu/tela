package iphone

import (
	"encoding/hex"
	"reflect"
	"strings"
	"testing"
	"time"
)

// binaryList was written by plistlib of Python.
const binaryList = "" +
	"62706c6973743030da0102030405060708090a0b0c0d0e0f16171d1e1f55617363696954646174615166546c6f6e67516e54" +
	"6e616d65566e6573746564526e6f547768656e537965735a6950686f6e6531362c3143000102233ff80000000000005f1014" +
	"7878787878787878787878787878787878787878a6101112131415100010ff11ffff128000000513fffffffffffffff91340" +
	"000000000000006b00540065006c00e90066006f006e006f0020d83ddcf1d118195161a11ad11b1c51625163083341c86f3e" +
	"9b80000009081d23282a2f31363d404549545861787f8183868b949db4b7b9bbbec0c2c3cc00000000000001010000000000" +
	"000020000000000000000000000000000000cd"

func TestDecodeBinary(t *testing.T) {
	b, err := hex.DecodeString(binaryList)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodeDict(b)
	if err != nil {
		t.Fatal(err)
	}
	want := dict{
		"name":   "Teléfono 📱",
		"ascii":  "iPhone16,1",
		"n":      []any{int64(0), int64(255), int64(65535), int64(1<<31 + 5), int64(-7), int64(1 << 62)},
		"yes":    true,
		"no":     false,
		"f":      1.5,
		"when":   time.Date(2026, 12, 25, 10, 30, 15, 0, time.UTC),
		"data":   []byte{0, 1, 2},
		"long":   strings.Repeat("x", 20),
		"nested": dict{"a": []any{dict{"b": "c"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %#v\nwant %#v", got, want)
	}

	// One that is cut or changed is an error or another value, not a panic
	// nor an endless read.
	for i := range b {
		_, _ = decodeBinary(b[:i])
		for _, x := range []byte{0x01, 0x0f, 0x80, 0xff} {
			c := append([]byte(nil), b...)
			c[i] ^= x
			_, _ = decodeBinary(c)
		}
	}
	if _, err := decodeDict(b[:len(b)-1]); err == nil {
		t.Error("a list without its last byte was read")
	}
}
