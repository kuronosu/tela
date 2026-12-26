package mf

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/mfapi"
)

// The tests of this file read an AVI file with Media Foundation in the place of a
// camera: the same media source, reader, types and buffers, but for the device.

// The codes of RGB for avi: BI_RGB is 0, whatever the bits.
const rgb24, rgb32 = "\x00\x00\x00\x00", "RGB4"

// avi is a file of pictures with a format of a camera's.
func avi(fourCC string, w, h, rate int, frames [][]byte) []byte {
	le := binary.LittleEndian
	chunk := func(id string, data ...[]byte) []byte {
		body := bytes.Join(data, nil)
		b := le.AppendUint32([]byte(id), uint32(len(body)))
		if b = append(b, body...); len(body)%2 == 1 {
			b = append(b, 0)
		}
		return b
	}
	words := func(v ...uint32) (b []byte) {
		for _, x := range v {
			b = le.AppendUint32(b, x)
		}
		return b
	}
	most := uint32(0)
	for _, f := range frames {
		most = max(most, uint32(len(f)))
	}
	n, uw, uh, ur := uint32(len(frames)), uint32(w), uint32(h), uint32(rate)
	code := le.Uint32([]byte(fourCC))
	bits := uint32(16)
	switch fourCC {
	case "MJPG", rgb24:
		bits = 24
	case rgb32:
		bits, code = 32, 0
	}
	main := words(1000000/ur, most*ur, 0, 0x10, n, 0, 1, most, uw, uh, 0, 0, 0, 0)
	stream := append([]byte("vids"), words(code, 0, 0, 0, 1, ur, 0, n, most, 0xffffffff, 0, 0, uh<<16|uw)...)
	bitmap := words(40, uw, uh, bits<<16|1, code, uw*uh*bits/8, 0, 0, 0, 0)
	movi, index := []byte("movi"), []byte(nil)
	for _, f := range frames {
		index = append(append(index, "00dc"...), words(0x10, uint32(len(movi)), uint32(len(f)))...)
		movi = append(movi, chunk("00dc", f)...)
	}
	return chunk("RIFF", []byte("AVI "),
		chunk("LIST", []byte("hdrl"), chunk("avih", main), chunk("LIST", []byte("strl"), chunk("strh", stream), chunk("strf", bitmap))),
		chunk("LIST", movi), chunk("idx1", index))
}

var procMFCreateSourceResolver = windows.NewLazySystemDLL("mfplat.dll").NewProc("MFCreateSourceResolver")

// openFile returns the reader of a file.
func openFile(path string) (*reader, error) {
	err := mfapi.Start(procMFCreateSourceResolver, procMFCreateSourceReaderFromMediaSource)
	if err != nil {
		return nil, err
	}
	var resolver, found mfapi.Object
	hr, _, _ := procMFCreateSourceResolver.Call(uintptr(unsafe.Pointer(&resolver)))
	if err := mfapi.HRESULT(hr).Check("MFCreateSourceResolver"); err != nil {
		return nil, err
	}
	defer resolver.Release()
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	const createObjectFromURL, mediaSource = 3, 1
	var kind uint32
	if err := resolver.Call(createObjectFromURL, uintptr(unsafe.Pointer(name)), mediaSource, 0, uintptr(unsafe.Pointer(&kind)), uintptr(unsafe.Pointer(&found))).Check("IMFSourceResolver::CreateObjectFromURL"); err != nil {
		return nil, err
	}
	defer found.Release()
	return newReader(found.Query(&iidIMFMediaSource))
}

// files is the system of a computer whose cameras are files.
type files struct {
	computer
	path string
	// next lets one ask pass, so that no picture is dropped; closed, all do.
	next chan bool
	last *paced
}

func (f *files) cameras() ([]device.Info, error) {
	return []device.Info{{ID: "file", Name: filepath.Base(f.path)}}, nil
}

func (f *files) open(string) (source, error) {
	r, err := openFile(f.path)
	if err != nil {
		return nil, err
	}
	f.last = &paced{r, f.next}
	return f.last, nil
}

type paced struct {
	*reader
	next chan bool
}

func (p *paced) ask() error {
	<-p.next
	return p.reader.ask()
}

func write(t testing.TB, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "camera.avi")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// bars is a JPEG file with a flat color in each quarter, and barSamples their Y, Cb
// and Cr.
func bars(t testing.TB, w, h int) []byte {
	img := image.NewYCbCr(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio420)
	for y := range h {
		for x := range w {
			c := barSamples[2*(2*y/h)+2*x/w]
			img.Y[img.YOffset(x, y)], img.Cb[img.COffset(x, y)], img.Cr[img.COffset(x, y)] = c[0], c[1], c[2]
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

var barSamples = [4][3]byte{{255, 128, 128}, {0, 128, 128}, {94, 98, 218}, {70, 201, 107}}

// withoutTables is a JPEG file without its Huffman tables, as those of many cameras.
func withoutTables(file []byte) []byte {
	const tables, scan = 0xc4, 0xda
	out := slices.Clone(file[:2])
	for i := 2; file[i+1] != scan; {
		n := 2 + int(binary.BigEndian.Uint16(file[i+2:]))
		if file[i+1] != tables {
			out = append(out, file[i:i+n]...)
		} else {
			file = slices.Delete(slices.Clone(file), i, i+n)
			continue
		}
		i += n
	}
	return append(out, file[len(out):]...)
}
