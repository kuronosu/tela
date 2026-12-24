package xim

import (
	"bytes"
	"compress/flate"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// latinCharmaps are x/text's decoders of latinFinals' sets.
var latinCharmaps = []*charmap.Charmap{
	charmap.ISO8859_2, charmap.ISO8859_3, charmap.ISO8859_4, charmap.ISO8859_5, charmap.ISO8859_6,
	charmap.ISO8859_7, charmap.ISO8859_8, charmap.ISO8859_9, charmap.ISO8859_10, charmap.ISO8859_13,
	charmap.ISO8859_14, charmap.ISO8859_15, charmap.ISO8859_16,
}

// xtext decodes b with a decoder of golang.org/x/text.
func xtext(t *testing.T, enc encoding.Encoding, b ...byte) string {
	t.Helper()
	s, err := enc.NewDecoder().Bytes(b)
	if err != nil {
		t.Fatalf("%v: % x: %v", enc, b, err)
	}
	return string(s)
}

// TestCharsets checks every character of the tables against
// golang.org/x/text, and with TELA_UPDATE=1 writes charsets.bin from it.
func TestCharsets(t *testing.T) {
	var want []uint16
	add := func(enc encoding.Encoding, b ...byte) {
		s := xtext(t, enc, b...)
		r, n := utf8.DecodeRuneInString(s)
		switch {
		case r == utf8.RuneError:
			want = append(want, 0)
		case n != len(s) || r == 0 || r > 0xffff:
			t.Fatalf("%v: % x is %q: the tables have one UTF-16 unit for each character", enc, b, s)
		default:
			want = append(want, uint16(r))
		}
	}
	for _, set := range []struct {
		enc    encoding.Encoding
		prefix []byte
	}{{japanese.EUCJP, nil}, {japanese.EUCJP, []byte{0x8f}}, {korean.EUCKR, nil}} {
		for b1 := 0xa1; b1 <= 0xfe; b1++ {
			for b2 := 0xa1; b2 <= 0xfe; b2++ {
				add(set.enc, append(bytes.Clone(set.prefix), byte(b1), byte(b2))...)
			}
		}
	}
	for b1 := 0x81; b1 <= 0xfe; b1++ {
		for b2 := 0x40; b2 <= 0xfe; b2++ {
			if b2 != 0x7f {
				add(simplifiedchinese.GBK, byte(b1), byte(b2))
			}
		}
	}
	if len(latinCharmaps) != len(latinFinals) {
		t.Fatalf("%d sets in latinFinals, %d here", len(latinFinals), len(latinCharmaps))
	}
	for _, m := range latinCharmaps {
		for b := 0xa0; b <= 0xff; b++ {
			add(m, byte(b))
		}
	}
	if len(want) != unitCount {
		t.Fatalf("%d units, unitCount is %d", len(want), unitCount)
	}

	if os.Getenv("TELA_UPDATE") == "1" {
		plain := make([]byte, 2*unitCount)
		var last uint16
		for i, u := range want {
			d := u - last
			last = u
			plain[i], plain[unitCount+i] = byte(d>>8), byte(d)
		}
		var z bytes.Buffer
		w, _ := flate.NewWriter(&z, flate.BestCompression)
		w.Write(plain)
		w.Close()
		if err := os.WriteFile("charsets.bin", z.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("charsets.bin: %d bytes", z.Len())
		return
	}
	bad := 0
	for i, u := range charsets() {
		if u != want[i] {
			if bad++; bad <= 5 {
				t.Errorf("unit %d is %#x, want %#x", i, u, want[i])
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d units differ: TELA_UPDATE=1 go test ./internal/platform/x11/internal/xim writes the file", bad)
	}
}

// The decoders of the extended segments give what x/text's give, for every
// text of up to two bytes and for longer ones with bytes of every kind.
func TestExtendedDecoders(t *testing.T) {
	texts := [][]byte{nil}
	for a := range 256 {
		texts = append(texts, []byte{byte(a)})
		for b := range 256 {
			texts = append(texts, []byte{byte(a), byte(b)})
		}
	}
	rnd := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		b := make([]byte, 3+rnd.IntN(40))
		for i := range b {
			b[i] = byte(rnd.Uint32())
		}
		texts = append(texts, b)
	}
	for _, c := range []struct {
		name string
		enc  encoding.Encoding
	}{{"gbk-0", simplifiedchinese.GBK}, {"iso8859-14", charmap.ISO8859_14}, {"iso8859-15", charmap.ISO8859_15}} {
		for _, b := range texts {
			var got strings.Builder
			ctExtended(&got, c.name, b)
			if want := xtext(t, c.enc, b...); got.String() != want {
				t.Fatalf("%s: % x is %q, want %q", c.name, b, got.String(), want)
			}
		}
	}
}
