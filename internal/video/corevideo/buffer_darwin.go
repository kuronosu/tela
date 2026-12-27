package corevideo

import (
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/planes"
)

// The functions, checked with the headers of the SDK of iOS 18.0
// (CVPixelBuffer.h, CVBuffer.h, CFBase.h). A CVReturn is 0 for success.
var (
	lockBaseAddress       func(buffer uintptr, flags uint64) int32
	unlockBaseAddress     func(buffer uintptr, flags uint64) int32
	getWidth              func(buffer uintptr) int
	getHeight             func(buffer uintptr) int
	getPixelFormatType    func(buffer uintptr) uint32
	getPlaneCount         func(buffer uintptr) int
	getBaseAddressOfPlane func(buffer uintptr, plane int) unsafe.Pointer
	getBytesPerRowOfPlane func(buffer uintptr, plane int) int
	getHeightOfPlane      func(buffer uintptr, plane int) int
	cfEqual               func(a, b uintptr) uint8
	cfRelease             func(cf uintptr)

	// copyAttachment is nil before iOS 15 and macOS 12.
	copyAttachment           func(buffer, key uintptr, mode *uint32) uintptr
	matrixKey, bt709, bt2020 uintptr // CFStringRefs
)

const readOnly = 1 // kCVPixelBufferLock_ReadOnly

// The formats (kCVPixelFormatType_…BiPlanar…Range): two planes of 4:2:0, with 8
// or 10 bits.
const (
	VideoRange8  = '4'<<24 | '2'<<16 | '0'<<8 | 'v'
	FullRange8   = '4'<<24 | '2'<<16 | '0'<<8 | 'f'
	VideoRange10 = 'x'<<24 | '4'<<16 | '2'<<8 | '0'
	FullRange10  = 'x'<<24 | 'f'<<16 | '2'<<8 | '0'
)

var loaded struct {
	once sync.Once
	err  error
}

// Load binds the functions, once. The rest of the package needs it.
func Load() error {
	loaded.once.Do(func() { loaded.err = load() })
	return loaded.err
}

func load() (err error) {
	defer func() { // purego panics when a symbol is missing
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	open := func(name string) uintptr {
		lib, err := purego.Dlopen("/System/Library/Frameworks/"+name+".framework/"+name, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			panic(err)
		}
		return lib
	}
	cf, cv := open("CoreFoundation"), open("CoreVideo")
	for _, f := range []struct {
		lib  uintptr
		fn   any
		name string
	}{
		{cf, &cfEqual, "CFEqual"},
		{cf, &cfRelease, "CFRelease"},
		{cv, &lockBaseAddress, "CVPixelBufferLockBaseAddress"},
		{cv, &unlockBaseAddress, "CVPixelBufferUnlockBaseAddress"},
		{cv, &getWidth, "CVPixelBufferGetWidth"},
		{cv, &getHeight, "CVPixelBufferGetHeight"},
		{cv, &getPixelFormatType, "CVPixelBufferGetPixelFormatType"},
		{cv, &getPlaneCount, "CVPixelBufferGetPlaneCount"},
		{cv, &getBaseAddressOfPlane, "CVPixelBufferGetBaseAddressOfPlane"},
		{cv, &getBytesPerRowOfPlane, "CVPixelBufferGetBytesPerRowOfPlane"},
		{cv, &getHeightOfPlane, "CVPixelBufferGetHeightOfPlane"},
	} {
		purego.RegisterLibFunc(f.fn, f.lib, f.name)
	}
	if _, err := purego.Dlsym(cv, "CVBufferCopyAttachment"); err != nil {
		return nil
	}
	// The value of a global of C, whose address is not one of Go's memory; the
	// double indirection is for vet, as in package darwin.
	value := func(name string) uintptr {
		p, err := purego.Dlsym(cv, name)
		if err != nil {
			panic(err)
		}
		return *(*uintptr)(*(*unsafe.Pointer)(unsafe.Pointer(&p)))
	}
	purego.RegisterLibFunc(&copyAttachment, cv, "CVBufferCopyAttachment")
	matrixKey, bt709, bt2020 = value("kCVImageBufferYCbCrMatrixKey"), value("kCVImageBufferYCbCrMatrix_ITU_R_709_2"), value("kCVImageBufferYCbCrMatrix_ITU_R_2020")
	return nil
}

// Buffer is a CVPixelBufferRef, which the caller holds.
type Buffer uintptr

// Size is that of the picture as it is in memory.
func (b Buffer) Size() (width, height int) { return getWidth(uintptr(b)), getHeight(uintptr(b)) }

// Matrix is what the buffer says of its colors, BT.601 when it says nothing. It
// is right for the pictures of a camera, and not for those of a decoder, whose
// stream says it: see package videotoolbox.
func (b Buffer) Matrix() media.Matrix {
	if copyAttachment == nil {
		return media.MatrixBT601
	}
	v := copyAttachment(uintptr(b), matrixKey, nil)
	if v == 0 {
		return media.MatrixBT601
	}
	defer cfRelease(v)
	switch {
	case cfEqual(v, bt709) != 0:
		return media.MatrixBT709
	case cfEqual(v, bt2020) != 0:
		return media.MatrixBT2020
	}
	return media.MatrixBT601
}

// Copy copies the picture, or as much of it as the size of m says, to the memory
// of a pool. It sets the range, which is that of the format, and not the matrix.
func (b Buffer) Copy(m *media.Frame, memory *planes.Pool) error {
	ref := uintptr(b)
	r := planes.Raw{Depth: 8}
	switch kind := getPixelFormatType(ref); kind {
	case VideoRange8, VideoRange10, FullRange8, FullRange10:
		if kind == VideoRange10 || kind == FullRange10 {
			r.Depth = 10
		}
		m.FullRange = kind == FullRange8 || kind == FullRange10
	default:
		return fmt.Errorf("a picture whose pixels are %q", []byte{byte(kind >> 24), byte(kind >> 16), byte(kind >> 8), byte(kind)})
	}
	m.Width, m.Height = min(m.Width, getWidth(ref)), min(m.Height, getHeight(ref))
	if code := lockBaseAddress(ref, readOnly); code != 0 {
		return fmt.Errorf("CVPixelBufferLockBaseAddress: CVReturn %d", code)
	}
	defer unlockBaseAddress(ref, readOnly)
	plane := func(i int) ([]byte, int) {
		base, stride := getBaseAddressOfPlane(ref, i), getBytesPerRowOfPlane(ref, i)
		n := stride * getHeightOfPlane(ref, i)
		if base == nil || n <= 0 {
			return nil, 0
		}
		return unsafe.Slice((*byte)(base), n), stride
	}
	if getPlaneCount(ref) == 2 {
		r.Y, r.YStride = plane(0)
		r.U, r.UStride = plane(1)
	}
	if !r.Copy(m, memory) {
		return errors.New("a picture whose planes are too small")
	}
	return nil
}
