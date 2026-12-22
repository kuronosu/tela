package golden

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"io"
	"math"
)

// encodePNG writes img as a PNG whose deflate stream is flushed after every
// row (ADR-346). The pixels are the ones image/png writes (8 bits, RGB when
// every pixel is opaque, RGBA otherwise, no interlacing), and any PNG
// decoder reads the file.
//
// image/png compresses the image as one stream, so a change of a single
// pixel changes every byte that follows it, and git, which stores a changed
// file as a delta against the previous version, finds nothing in common
// between the two versions of a golden: each one costs the whole file. With a
// flush after each row (a sync flush ends the block and pads to a byte
// boundary) the compressed bytes of the rows a change does not reach are the
// same, so the delta is a few rows. Measured on the 774 goldens that ADR-337
// changed by 17 pixels each: 16 MB a version as written by image/png, 1.6 MB
// with this encoder; a first version is about 6% larger (the flush costs 5
// bytes a row, the lost matches across rows about as much again).
func encodePNG(w io.Writer, src image.Image) error {
	img := toNRGBA(src)
	width, height := img.Rect.Dx(), img.Rect.Dy()
	if width <= 0 || height <= 0 || uint64(width) > math.MaxInt32 || uint64(height) > math.MaxInt32 {
		return fmt.Errorf("golden: cannot write a PNG of %dx%d pixels", width, height)
	}
	opaque := true
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0xff {
			opaque = false
			break
		}
	}
	bpp, colorType := 4, byte(6)
	if opaque {
		bpp, colorType = 3, 2
	}

	// The filtered rows: a filter byte, then width*bpp bytes, for each of the
	// five filters; the one with the smallest sum of absolute values (read as
	// signed bytes) is written, the first on a tie: the heuristic of image/png,
	// not its order of tries.
	stride := width * bpp
	prev := make([]byte, stride) // the unfiltered row above, zeros above the first
	cur := make([]byte, stride)
	var cand [5][]byte
	for i := range cand {
		cand[i] = make([]byte, 1+stride)
		cand[i][0] = byte(i)
	}

	var idat bytes.Buffer
	zw, err := zlib.NewWriterLevel(&idat, zlib.BestCompression)
	if err != nil {
		return err
	}
	for y := range height {
		row := img.Pix[img.PixOffset(0, y):][:4*width]
		if opaque {
			for x := range width {
				copy(cur[x*3:x*3+3], row[x*4:x*4+3])
			}
		} else {
			copy(cur, row)
		}
		best, bestSum := 0, math.MaxInt
		for f := range cand {
			sum := filterRow(cand[f][1:], cur, prev, bpp, f)
			if sum < bestSum {
				best, bestSum = f, sum
			}
		}
		if _, err := zw.Write(cand[best]); err != nil {
			return err
		}
		if err := zw.Flush(); err != nil { // the next row starts on a byte boundary
			return err
		}
		prev, cur = cur, prev
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if idat.Len() > math.MaxInt32 {
		return fmt.Errorf("golden: the PNG data of %dx%d pixels is too long for one IDAT chunk", width, height)
	}

	var ihdr [13]byte
	binary.BigEndian.PutUint32(ihdr[0:], uint32(width))
	binary.BigEndian.PutUint32(ihdr[4:], uint32(height))
	ihdr[8], ihdr[9] = 8, colorType // 8 bits a channel; compression, filter and interlace methods are 0
	if _, err := io.WriteString(w, "\x89PNG\r\n\x1a\n"); err != nil {
		return err
	}
	if err := writeChunk(w, "IHDR", ihdr[:]); err != nil {
		return err
	}
	if err := writeChunk(w, "IDAT", idat.Bytes()); err != nil {
		return err
	}
	return writeChunk(w, "IEND", nil)
}

func writeChunk(w io.Writer, typ string, data []byte) error {
	var n [4]byte
	binary.BigEndian.PutUint32(n[:], uint32(len(data)))
	crc := crc32.NewIEEE()
	crc.Write([]byte(typ))
	crc.Write(data)
	var sum [4]byte
	binary.BigEndian.PutUint32(sum[:], crc.Sum32())
	for _, part := range [][]byte{n[:], []byte(typ), data, sum[:]} {
		if _, err := w.Write(part); err != nil {
			return err
		}
	}
	return nil
}

// filterRow writes into dst the row cur filtered with PNG filter f (0 none,
// 1 sub, 2 up, 3 average, 4 Paeth; prev is the row above, bpp the bytes a
// pixel takes) and returns the sum of the absolute values of its bytes read
// as signed, the heuristic that picks the filter.
func filterRow(dst, cur, prev []byte, bpp, f int) int {
	sum := 0
	for i, c := range cur {
		var a, b, cc int // left, above, above left
		if i >= bpp {
			a, cc = int(cur[i-bpp]), int(prev[i-bpp])
		}
		b = int(prev[i])
		var p int
		switch f {
		case 1:
			p = a
		case 2:
			p = b
		case 3:
			p = (a + b) / 2
		case 4:
			p = paeth(a, b, cc)
		}
		d := byte(int(c) - p)
		dst[i] = d
		if v := int(int8(d)); v < 0 {
			sum -= v
		} else {
			sum += v
		}
	}
	return sum
}

func paeth(a, b, c int) int {
	p := a + b - c
	pa, pb, pc := abs(p-a), abs(p-b), abs(p-c)
	switch {
	case pa <= pb && pa <= pc:
		return a
	case pb <= pc:
		return b
	}
	return c
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
