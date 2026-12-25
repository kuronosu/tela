package orient

import (
	"encoding/binary"
	"testing"
)

// tiff is a header and a directory with an entry before the orientation.
func tiff(o binary.AppendByteOrder, v, typ uint16, count uint32) []byte {
	b := []byte("II\x2a\x00")
	if o == binary.AppendByteOrder(binary.BigEndian) {
		b = []byte("MM\x00\x2a")
	}
	b = append(o.AppendUint32(b, 10), 0, 0) // the directory is not at once
	b = o.AppendUint16(b, 2)
	b = o.AppendUint32(o.AppendUint32(o.AppendUint16(o.AppendUint16(b, 0x010f), 2), 3), 0)
	b = o.AppendUint32(o.AppendUint16(o.AppendUint16(b, 0x0112), typ), count)
	return o.AppendUint32(o.AppendUint16(o.AppendUint16(b, v), 0), 0)
}

func segment(m byte, s []byte) []byte {
	return append(binary.BigEndian.AppendUint16([]byte{0xff, m}, uint16(len(s)+2)), s...)
}

func jpegOf(parts ...[]byte) []byte {
	b := []byte{0xff, 0xd8}
	for _, p := range parts {
		b = append(b, p...)
	}
	return append(b, segment(0xda, []byte{1})...)
}

func chunk(kind string, s []byte) []byte {
	b := append(binary.BigEndian.AppendUint32(nil, uint32(len(s))), kind...)
	return append(append(b, s...), 0, 0, 0, 0)
}

func pngOf(parts ...[]byte) []byte {
	b := append([]byte("\x89PNG\r\n\x1a\n"), chunk("IHDR", make([]byte, 13))...)
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}

// What Chromium 159 does with the same files.
func TestOfImage(t *testing.T) {
	app1 := func(b []byte) []byte { return segment(0xe1, append([]byte("Exif\x00\x00"), b...)) }
	le, be := binary.LittleEndian, binary.BigEndian
	idat := chunk("IDAT", []byte{1, 2, 3})
	for v := uint16(0); v < 10; v++ {
		var want Turn
		if v >= 1 && v <= 8 {
			want = exifTurns[v-1]
		}
		for name, data := range map[string][]byte{
			"JPEG":               jpegOf(app1(tiff(le, v, 3, 1))),
			"JPEG, big endian":   jpegOf(segment(0xe0, make([]byte, 14)), []byte{0xff}, app1(tiff(be, v, 3, 1))),
			"PNG":                pngOf(chunk("gAMA", make([]byte, 4)), chunk("eXIf", tiff(be, v, 3, 1)), idat),
			"PNG, little endian": pngOf(chunk("eXIf", tiff(le, v, 3, 1)), idat),
		} {
			if got := OfImage(data); got != want {
				t.Errorf("%s of orientation %d: %+v, want %+v", name, v, got, want)
			}
		}
	}
	six := tiff(be, 6, 3, 1)
	for name, c := range map[string]struct {
		data []byte
		want Turn
	}{
		"after the pixels of a PNG":  {pngOf(idat, chunk("eXIf", six)), Turn{}},
		"after the pixels of a JPEG": {jpegOf(segment(0xda, nil), app1(six)), Turn{}},
		"the first of two":           {jpegOf(app1(tiff(be, 3, 3, 1)), app1(six)), exifTurns[2]},
		"a broken one before":        {jpegOf(app1([]byte("XX")), app1(six)), Turn{}},
		"a long":                     {jpegOf(app1(tiff(le, 6, 4, 1))), Turn{}},
		"two shorts":                 {jpegOf(app1(tiff(be, 6, 3, 2))), Turn{}},
		"XMP":                        {jpegOf(segment(0xe1, []byte("http://ns.adobe.com/xap/1.0/\x00"))), Turn{}},
		"a GIF":                      {[]byte("GIF89a"), Turn{}},
	} {
		if got := OfImage(c.data); got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

func FuzzOfImage(f *testing.F) {
	six := tiff(binary.BigEndian, 6, 3, 1)
	f.Add(jpegOf(segment(0xe1, append([]byte("Exif\x00\x00"), six...))))
	f.Add(pngOf(chunk("eXIf", six)))
	f.Fuzz(func(t *testing.T, data []byte) {
		OfImage(data)
		exif(data)
		for cut := range min(len(data), 64) {
			OfImage(data[:cut])
		}
	})
}
