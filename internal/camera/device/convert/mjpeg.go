package convert

import (
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"

	"github.com/kuronosu/tela/internal/video/media"
)

// The JPEG files of cameras leave things out, or have too much:
//
//   - Many have no Huffman tables, as those of AVI and of the USB Video Class,
//     and mean the ones of the JPEG standard. All get them, before their own,
//     which take their place.
//   - Some have no end-of-image marker. All get one more, which does not make a
//     picture that is cut whole: its samples are missing.
//   - What is after the marker, as the rest of a buffer, is not read.

// start is the start-of-image marker and the tables of ITU-T T.81, K.3.
var start = func() []byte {
	bits := [4][16]byte{
		{0, 1, 5, 1, 1, 1, 1, 1, 1},
		{0, 2, 1, 3, 3, 2, 4, 3, 5, 5, 4, 4, 0, 0, 1, 0x7d},
		{0, 3, 1, 1, 1, 1, 1, 1, 1, 1, 1},
		{0, 2, 1, 2, 4, 4, 3, 4, 7, 5, 4, 4, 0, 1, 2, 0x77},
	}
	const dc = "\x00\x01\x02\x03\x04\x05\x06\x07\x08\x09\x0a\x0b"
	values := [4]string{
		dc,
		"\x01\x02\x03\x00\x04\x11\x05\x12\x21\x31\x41\x06\x13\x51\x61\x07\x22\x71\x14\x32\x81\x91\xa1\x08\x23\x42\xb1\xc1\x15\x52\xd1\xf0" +
			"\x24\x33\x62\x72\x82\x09\x0a\x16\x17\x18\x19\x1a\x25\x26\x27\x28\x29\x2a\x34\x35\x36\x37\x38\x39\x3a\x43\x44\x45\x46\x47\x48\x49" +
			"\x4a\x53\x54\x55\x56\x57\x58\x59\x5a\x63\x64\x65\x66\x67\x68\x69\x6a\x73\x74\x75\x76\x77\x78\x79\x7a\x83\x84\x85\x86\x87\x88\x89" +
			"\x8a\x92\x93\x94\x95\x96\x97\x98\x99\x9a\xa2\xa3\xa4\xa5\xa6\xa7\xa8\xa9\xaa\xb2\xb3\xb4\xb5\xb6\xb7\xb8\xb9\xba\xc2\xc3\xc4\xc5" +
			"\xc6\xc7\xc8\xc9\xca\xd2\xd3\xd4\xd5\xd6\xd7\xd8\xd9\xda\xe1\xe2\xe3\xe4\xe5\xe6\xe7\xe8\xe9\xea\xf1\xf2\xf3\xf4\xf5\xf6\xf7\xf8" +
			"\xf9\xfa",
		dc,
		"\x00\x01\x02\x03\x11\x04\x05\x21\x31\x06\x12\x41\x51\x07\x61\x71\x13\x22\x32\x81\x08\x14\x42\x91\xa1\xb1\xc1\x09\x23\x33\x52\xf0" +
			"\x15\x62\x72\xd1\x0a\x16\x24\x34\xe1\x25\xf1\x17\x18\x19\x1a\x26\x27\x28\x29\x2a\x35\x36\x37\x38\x39\x3a\x43\x44\x45\x46\x47\x48" +
			"\x49\x4a\x53\x54\x55\x56\x57\x58\x59\x5a\x63\x64\x65\x66\x67\x68\x69\x6a\x73\x74\x75\x76\x77\x78\x79\x7a\x82\x83\x84\x85\x86\x87" +
			"\x88\x89\x8a\x92\x93\x94\x95\x96\x97\x98\x99\x9a\xa2\xa3\xa4\xa5\xa6\xa7\xa8\xa9\xaa\xb2\xb3\xb4\xb5\xb6\xb7\xb8\xb9\xba\xc2\xc3" +
			"\xc4\xc5\xc6\xc7\xc8\xc9\xca\xd2\xd3\xd4\xd5\xd6\xd7\xd8\xd9\xda\xe2\xe3\xe4\xe5\xe6\xe7\xe8\xe9\xea\xf2\xf3\xf4\xf5\xf6\xf7\xf8" +
			"\xf9\xfa",
	}
	b := []byte{0xff, 0xd8, 0xff, 0xc4, 0, 0}
	for i, class := range []byte{0x00, 0x10, 0x01, 0x11} {
		b = append(append(append(b, class), bits[i][:]...), values[i]...)
	}
	n := len(b) - 4
	b[4], b[5] = byte(n>>8), byte(n)
	return b
}()

var end = []byte{0xff, 0xd9}

// file reads the parts of a JPEG file one after the other.
type file [3][]byte

func (f *file) Read(b []byte) (int, error) {
	for i := range f {
		if len(f[i]) > 0 {
			n := copy(b, f[i])
			f[i] = f[i][n:]
			return n, nil
		}
	}
	return 0, io.EOF
}

// decode returns the planes of a JPEG picture. They are of the garbage collector's
// and not of the pool: package jpeg takes no memory of others.
func decode(p *Picture) (media.Frame, error) {
	data := p.Planes[0]
	if len(data) < 2 || data[0] != 0xff || data[1] != 0xd8 {
		return media.Frame{}, errors.New("not a JPEG picture")
	}
	whole := file{start, data[2:], end}
	head := whole
	// A header that was damaged may ask for gigabytes.
	c, err := jpeg.DecodeConfig(&head)
	if err == nil && (c.Width <= 0 || c.Height <= 0 || c.Width > 2*p.Width || c.Height > 2*p.Height) {
		err = fmt.Errorf("a JPEG picture of %dx%d from a camera that gives %dx%d", c.Width, c.Height, p.Width, p.Height)
	}
	if err != nil {
		return media.Frame{}, err
	}
	img, err := jpeg.Decode(&whole)
	if err != nil {
		return media.Frame{}, err
	}
	m := media.Frame{Width: c.Width, Height: c.Height, BitDepth: 8, Matrix: media.MatrixBT601, FullRange: true}
	switch img := img.(type) {
	case *image.Gray:
		m.Chroma, m.Planes[0], m.Stride[0] = media.ChromaMono, img.Pix, img.Stride
		return m, nil
	case *image.YCbCr:
		m.Planes, m.Stride = [3][]byte{img.Y, img.Cb, img.Cr}, [3]int{img.YStride, img.CStride, img.CStride}
		switch img.SubsampleRatio {
		case image.YCbCrSubsampleRatio420:
			return m, nil
		case image.YCbCrSubsampleRatio422:
			m.Chroma = media.Chroma422
			return m, nil
		case image.YCbCrSubsampleRatio440:
			m.Chroma = media.Chroma440
			return m, nil
		case image.YCbCrSubsampleRatio444:
			m.Chroma = media.Chroma444
			return m, nil
		}
		return media.Frame{}, fmt.Errorf("a JPEG picture with samples in %v", img.SubsampleRatio)
	}
	return media.Frame{}, errors.New("a JPEG picture that is not in YCbCr")
}
