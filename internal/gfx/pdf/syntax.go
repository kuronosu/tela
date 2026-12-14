package pdf

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"math"
	"strconv"
	"unicode/utf16"
)

// The PDF syntax: objects, numbers, strings and streams (ISO 32000-1,
// section 7).

// objects writes numbered indirect objects to w and remembers where each
// starts, for the cross-reference table.
type objects struct {
	w       io.Writer
	off     int64
	offsets []int64 // by object number; 0 for one not written yet
	err     error
	zbuf    bytes.Buffer
	zw      *zlib.Writer
}

func (o *objects) write(b []byte) {
	if o.err != nil {
		return
	}
	n, err := o.w.Write(b)
	o.off += int64(n)
	if err != nil {
		o.err = err
	}
}

// alloc reserves the next object number.
func (o *objects) alloc() int {
	if len(o.offsets) == 0 {
		o.offsets = append(o.offsets, 0) // object 0 is the head of the free list
	}
	o.offsets = append(o.offsets, 0)
	return len(o.offsets) - 1
}

// obj writes object num with the given body (a dictionary, an array...).
func (o *objects) obj(num int, body []byte) {
	o.offsets[num] = o.off
	o.write(fmt.Appendf(nil, "%d 0 obj\n", num))
	o.write(body)
	o.write([]byte("\nendobj\n"))
}

// stream writes object num as a stream: dict holds the entries of its
// dictionary other than Length and Filter (without the << >>). The data are
// compressed with Flate unless raw.
func (o *objects) stream(num int, dict []byte, data []byte, raw bool) {
	if !raw {
		o.zbuf.Reset()
		if o.zw == nil {
			o.zw, _ = zlib.NewWriterLevel(&o.zbuf, zlib.BestCompression)
		} else {
			o.zw.Reset(&o.zbuf)
		}
		o.zw.Write(data)
		o.zw.Close()
		data = o.zbuf.Bytes()
	}
	o.offsets[num] = o.off
	var h []byte
	h = fmt.Appendf(h, "%d 0 obj\n<<", num)
	h = append(h, dict...)
	if !raw {
		h = append(h, "/Filter/FlateDecode"...)
	}
	h = fmt.Appendf(h, "/Length %d>>\nstream\n", len(data))
	o.write(h)
	o.write(data)
	o.write([]byte("\nendstream\nendobj\n"))
}

// xref writes the cross-reference table and the trailer.
func (o *objects) xref(root, info int) {
	start := o.off
	var b []byte
	b = fmt.Appendf(b, "xref\n0 %d\n0000000000 65535 f \n", len(o.offsets))
	for _, off := range o.offsets[1:] {
		if off == 0 {
			// Reserved and never written: free (it cannot happen unless
			// writing failed half way).
			b = append(b, "0000000000 65535 f \n"...)
			continue
		}
		b = fmt.Appendf(b, "%010d 00000 n \n", off)
	}
	b = fmt.Appendf(b, "trailer\n<</Size %d/Root %d 0 R", len(o.offsets), root)
	if info > 0 {
		b = fmt.Appendf(b, "/Info %d 0 R", info)
	}
	b = fmt.Appendf(b, ">>\nstartxref\n%d\n%%%%EOF\n", start)
	o.write(b)
}

// appendNum appends a PDF real number: at most 6 decimals for values of 1
// and more, and 6 significant digits below, without trailing zeros. Values
// that are not finite are written as 0; magnitudes are kept within ±1e9.
func appendNum(b []byte, v float64) []byte {
	if v != v || math.IsInf(v, 0) {
		return append(b, '0')
	}
	v = min(max(v, -1e9), 1e9)
	a := math.Abs(v)
	if a < 1e-12 {
		return append(b, '0')
	}
	prec := 6
	for a < 1 && prec < 15 {
		a = float64(a * 10) // explicit rounding: no fused multiply-add (ADR-041)
		prec++
	}
	start := len(b)
	b = strconv.AppendFloat(b, v, 'f', prec, 64)
	// Trim trailing zeros and the point.
	end := len(b)
	for end > start && b[end-1] == '0' {
		end--
	}
	if end > start && b[end-1] == '.' {
		end--
	}
	b = b[:end]
	if s := string(b[start:]); s == "-0" || s == "" {
		b = append(b[:start], '0')
	}
	return b
}

// appendNums appends numbers separated by spaces.
func appendNums(b []byte, vs ...float64) []byte {
	for i, v := range vs {
		if i > 0 {
			b = append(b, ' ')
		}
		b = appendNum(b, v)
	}
	return b
}

// appendName appends /name, escaping the characters names cannot hold.
func appendName(b []byte, s string) []byte {
	b = append(b, '/')
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '!' || c > '~' || bytes.IndexByte([]byte("#()<>[]{}/%"), c) >= 0 {
			b = fmt.Appendf(b, "#%02X", c)
			continue
		}
		b = append(b, c)
	}
	return b
}

// appendText appends a text string (section 7.9.2.2): a literal string of
// ASCII when s is plain ASCII, else UTF-16BE with a byte order mark, in hex.
func appendText(b []byte, s string) []byte {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 || (s[i] < 0x20 && s[i] != '\t' && s[i] != '\n') {
			ascii = false
			break
		}
	}
	if ascii {
		b = append(b, '(')
		for i := 0; i < len(s); i++ {
			switch c := s[i]; c {
			case '(', ')', '\\':
				b = append(b, '\\', c)
			case '\n':
				b = append(b, '\\', 'n')
			default:
				b = append(b, c)
			}
		}
		return append(b, ')')
	}
	b = append(b, "<FEFF"...)
	b = appendUTF16Hex(b, s)
	return append(b, '>')
}

// appendUTF16Hex appends s as UTF-16BE in hex digits.
func appendUTF16Hex(b []byte, s string) []byte {
	for _, r := range s {
		if r == 0xFFFD || !validRune(r) {
			r = 0xFFFD
		}
		for _, u := range utf16.AppendRune(nil, r) {
			b = fmt.Appendf(b, "%04X", u)
		}
	}
	return b
}

func validRune(r rune) bool { return r >= 0 && r <= 0x10FFFF && (r < 0xD800 || r > 0xDFFF) }

// appendRef appends an indirect reference.
func appendRef(b []byte, num int) []byte { return fmt.Appendf(b, "%d 0 R", num) }
