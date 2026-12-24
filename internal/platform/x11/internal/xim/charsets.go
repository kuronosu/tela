package xim

import (
	"compress/flate"
	_ "embed"
	"io"
	"strings"
	"sync"
	"unicode/utf8"
)

// The character sets a COMPOUND_TEXT can name, as tables of UTF-16 units (0:
// no character). They are the decoders' tables of golang.org/x/text/encoding
// (Copyright 2013 The Go Authors, BSD-3-Clause; made from the WHATWG Encoding
// Standard's), in a tenth of the bytes: that module links the encoders' tables
// with them, 430 KB in every app on Linux, for input methods that do not speak
// UTF-8. TestCharsets writes the file from x/text (TELA_UPDATE=1) and checks
// it.

// charsetsFile has the tables one after another, each unit as its difference
// from the one before, first the high bytes of them all and then the low
// ones, compressed with DEFLATE.
//
//go:embed charsets.bin
var charsetsFile []byte

const (
	rows94 = 94 * 94   // rows 0xa1-0xfe of 0xa1-0xfe, in GR form
	gbkLen = 126 * 190 // rows 0x81-0xfe of 0x40-0x7e and 0x80-0xfe

	// The place of each table.
	atJIS0208 = 0
	atJIS0212 = atJIS0208 + rows94
	atKSC5601 = atJIS0212 + rows94
	atGBK     = atKSC5601 + rows94
	atLatin   = atGBK + gbkLen // of latinFinals, 0xa0-0xff each
	unitCount = atLatin + len(latinFinals)*96
)

// latinFinals are the final bytes of the ISO 8859 sets that have a table:
// parts 2, 3, 4, 5, 6, 7, 8, 9, 10, 13, 14, 15 and 16.
const latinFinals = "BCDLGFHMVY_bf"

// charsets returns the tables, inflated when a text first needs one.
var charsets = sync.OnceValue(func() *[unitCount]uint16 {
	b, err := io.ReadAll(flate.NewReader(strings.NewReader(string(charsetsFile))))
	if err != nil || len(b) != 2*unitCount {
		panic("xim: charsets.bin is corrupt")
	}
	var t [unitCount]uint16
	var last uint16
	for i := range t {
		last += uint16(b[i])<<8 | uint16(b[unitCount+i])
		t[i] = last
	}
	return &t
})

// charAt returns the character at a place of the tables, U+FFFD for none.
func charAt(i int) rune {
	if u := charsets()[i]; u != 0 {
		return rune(u)
	}
	return utf8.RuneError
}

// wideRune returns the character of a 94x94 set for two bytes in GR form
// (0xa1-0xfe).
func wideRune(cs int, b1, b2 byte) rune {
	i := int(b1-0xa1)*94 + int(b2-0xa1)
	switch cs {
	case csJIS0208:
		return charAt(atJIS0208 + i)
	case csJIS0212:
		return charAt(atJIS0212 + i)
	case csKSC5601:
		return charAt(atKSC5601 + i)
	case csGB2312:
		return gbkRune(b1, b2)
	}
	return utf8.RuneError
}

// gbkRune returns the character of GBK for a lead byte 0x81-0xfe and a trail
// byte 0x40-0xfe but 0x7f.
func gbkRune(b1, b2 byte) rune {
	col := int(b2) - 0x40
	if b2 > 0x7f {
		col--
	}
	return charAt(atGBK + int(b1-0x81)*190 + col)
}

// latinRune returns the character of an ISO 8859 set, by its final byte, for
// a byte 0xa0-0xff.
func latinRune(final, b byte) rune {
	i := strings.IndexByte(latinFinals, final)
	if i < 0 {
		return rune(b) // ISO 8859-1
	}
	return charAt(atLatin + i*96 + int(b-0xa0))
}

// decodeGBK decodes GBK text (Code Page 936, with the euro at 0x80), as
// x/text's decoder does: a byte that starts no character is U+FFFD.
func decodeGBK(out *strings.Builder, text []byte) {
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case c < utf8.RuneSelf:
			out.WriteByte(c)
		case c == 0x80:
			out.WriteRune('€')
		case c < 0xff && i+1 < len(text) && text[i+1] >= 0x40 && text[i+1] != 0x7f && text[i+1] != 0xff:
			i++
			out.WriteRune(gbkRune(c, text[i]))
		default:
			out.WriteRune(utf8.RuneError)
		}
	}
}

// decodeLatin decodes text in an ISO 8859 encoding, by the final byte of its
// set; as in x/text, 0x80-0x9f are no characters.
func decodeLatin(out *strings.Builder, final byte, text []byte) {
	for _, c := range text {
		switch {
		case c < utf8.RuneSelf:
			out.WriteByte(c)
		case c < 0xa0:
			out.WriteRune(utf8.RuneError)
		default:
			out.WriteRune(latinRune(final, c))
		}
	}
}
