package orient

import (
	"bytes"
	"encoding/binary"
)

// exifTurns are the values of the Orientation tag, from 1 on.
var exifTurns = [8]Turn{
	{},
	{FlipX: true},
	{FlipX: true, FlipY: true},
	{FlipY: true},
	{Swap: true},
	{Swap: true, FlipX: true}, // a phone held upright
	{Swap: true, FlipX: true, FlipY: true},
	{Swap: true, FlipY: true},
}

// OfImage is how the Exif data of an image file says that it is shown, by
// CSS's image-orientation: from-image and as Chromium does: that of a JPEG and
// that of a PNG, if it comes before the pixels, and only the first of a file. The
// Exif of a WebP comes after the pixels, where no browser looks. It is the zero
// Turn for a file without it, damaged, or of another format.
func OfImage(data []byte) Turn {
	switch {
	case bytes.HasPrefix(data, []byte{0xff, 0xd8}):
		return exif(ofJPEG(data))
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return exif(ofPNG(data))
	}
	return Turn{}
}

// ofJPEG returns the first Exif segment before the pixels.
func ofJPEG(data []byte) []byte {
	for at := 2; at+4 <= len(data) && data[at] == 0xff; {
		m := data[at+1]
		if m == 0xff { // fill
			at++
			continue
		}
		if m == 0xda || m < 0xc0 || m >= 0xd0 && m <= 0xd9 {
			break // the pixels, or not a segment
		}
		n := int(binary.BigEndian.Uint16(data[at+2:]))
		if n < 2 || n > len(data)-at-2 {
			break
		}
		if s := data[at+4 : at+2+n]; m == 0xe1 && len(s) >= 6 && string(s[:5]) == "Exif\x00" {
			return s[6:]
		}
		at += 2 + n
	}
	return nil
}

// ofPNG returns the eXIf chunk before the pixels.
func ofPNG(data []byte) []byte {
	for at := 8; len(data)-at >= 12; {
		n := int64(binary.BigEndian.Uint32(data[at:]))
		kind := string(data[at+4 : at+8])
		if kind == "IDAT" || n > int64(len(data)-at-12) {
			break
		}
		if kind == "eXIf" {
			return data[at+8 : at+8+int(n)]
		}
		at += 12 + int(n)
	}
	return nil
}

// exif reads the Orientation of a TIFF header and its first directory, a short
// alone. It follows no other offset, so it ends after the entries that b has.
func exif(b []byte) Turn {
	if len(b) < 8 {
		return Turn{}
	}
	var o binary.ByteOrder
	switch string(b[:4]) {
	case "II\x2a\x00":
		o = binary.LittleEndian
	case "MM\x00\x2a":
		o = binary.BigEndian
	default:
		return Turn{}
	}
	at := int64(o.Uint32(b[4:]))
	if at > int64(len(b)-2) {
		return Turn{}
	}
	dir := b[at:]
	n := int(o.Uint16(dir))
	for e := dir[2:]; n > 0 && len(e) >= 12; n, e = n-1, e[12:] {
		if o.Uint16(e) != 0x0112 {
			continue
		}
		v := o.Uint16(e[8:])
		if o.Uint16(e[2:]) == 3 && o.Uint32(e[4:]) == 1 && v >= 1 && v <= 8 {
			return exifTurns[v-1]
		}
		break
	}
	return Turn{}
}
