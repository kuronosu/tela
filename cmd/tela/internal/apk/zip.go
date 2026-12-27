package apk

import (
	"bytes"
	"compress/flate"
	"errors"
	"hash/crc32"
	"math"
)

// file is an entry of the package. A deflated one is not aligned: nothing
// maps it.
type file struct {
	name    string
	data    []byte
	deflate bool
	align   int // of its data in the package, when stored
}

// The fields every entry shares, so that the same files give the same bytes:
// the first day DOS knows, at midnight.
const (
	dosDate = 1<<5 | 1
	dosTime = 0
)

// alignExtra is the id of the extra field that apksigner writes to align an
// entry: the alignment, then zeros. Its place in the local header is what
// moves the data.
const alignExtra = 0xd935

// zipParts is a zip cut where the signing block goes.
type zipParts struct {
	entries, directory []byte
	count              int
}

// end is the end of central directory record, with the directory at offset.
func (z *zipParts) end(offset int) []byte {
	b := words(nil, 0x06054b50)
	for _, v := range []int{0, 0, z.count, z.count} { // disks, entries
		b = le.AppendUint16(b, uint16(v))
	}
	b = words(b, uint32(len(z.directory)), uint32(offset))
	return le.AppendUint16(b, 0) // no comment
}

// buildZip writes the entries and their directory, with the sizes in the
// local headers: no data descriptors.
func buildZip(files []file) (*zipParts, error) {
	total := 0
	for _, f := range files {
		total += len(f.data) + f.align + 128
	}
	if uint64(total) >= math.MaxUint32 {
		return nil, errors.New("apk: the package would pass 4 GiB, more than Android installs")
	}
	entries := make([]byte, 0, total)
	var directory []byte
	for _, f := range files {
		data, method, version := f.data, uint16(0), uint16(10)
		if f.deflate {
			var b bytes.Buffer
			w, err := flate.NewWriter(&b, flate.BestCompression)
			if err != nil {
				return nil, err
			}
			w.Write(f.data) // a Buffer does not fail
			w.Close()
			data, method, version = b.Bytes(), 8, 20
		}
		var extra []byte
		if f.align > 1 {
			// Where the data would start, and how far that is from aligned
			// once the field's own 6 bytes are there too.
			start := len(entries) + 30 + len(f.name)
			if start%f.align != 0 {
				pad := (f.align - (start+6)%f.align) % f.align
				extra = le.AppendUint16(extra, alignExtra)
				extra = le.AppendUint16(extra, uint16(2+pad))
				extra = le.AppendUint16(extra, uint16(f.align))
				extra = append(extra, make([]byte, pad)...)
			}
		}
		// What the local header and the directory's record both say.
		var common []byte
		for _, v := range []uint16{version, 0, method, dosTime, dosDate} {
			common = le.AppendUint16(common, v)
		}
		common = words(common, crc32.ChecksumIEEE(f.data), uint32(len(data)), uint32(len(f.data)))
		common = le.AppendUint16(common, uint16(len(f.name)))
		offset := uint32(len(entries))

		entries = words(entries, 0x04034b50)
		entries = append(entries, common...)
		entries = le.AppendUint16(entries, uint16(len(extra)))
		entries = append(entries, f.name...)
		entries = append(entries, extra...)
		entries = append(entries, data...)

		directory = words(directory, 0x02014b50)
		directory = le.AppendUint16(directory, 20) // made by
		directory = append(directory, common...)
		// Extra, comment, disk and internal attributes; external ones.
		directory = append(directory, make([]byte, 8)...)
		directory = words(directory, 0, offset)
		directory = append(directory, f.name...)
	}
	return &zipParts{entries: entries, directory: directory, count: len(files)}, nil
}
