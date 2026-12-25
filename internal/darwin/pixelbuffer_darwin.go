//go:build darwin

package darwin

import (
	"fmt"
	"sync"
	"unsafe"
)

// The functions that read a picture of CoreVideo, checked with CVPixelBuffer.h of
// the SDKs of macOS 13.3 and 15.5. All are safe from any thread. A
// CVPixelBufferLockFlags is 64 bits, an OSType 32, and a CVReturn 32, 0 for success.
var (
	pixelBufferLock             func(buffer uintptr, flags uint64) int32
	pixelBufferUnlock           func(buffer uintptr, flags uint64) int32
	pixelBufferWidth            func(buffer uintptr) int
	pixelBufferHeight           func(buffer uintptr) int
	pixelBufferFormat           func(buffer uintptr) uint32
	pixelBufferPlaneCount       func(buffer uintptr) int
	pixelBufferBaseAddress      func(buffer uintptr) unsafe.Pointer
	pixelBufferBytesPerRow      func(buffer uintptr) int
	pixelBufferPlaneBaseAddress func(buffer uintptr, plane int) unsafe.Pointer
	pixelBufferPlaneBytesPerRow func(buffer uintptr, plane int) int
	pixelBufferPlaneHeight      func(buffer uintptr, plane int) int
)

var (
	pixelBufferOnce sync.Once
	pixelBufferErr  error
)

// LoadPixelBuffer opens CoreVideo and binds what PixelBuffer needs, once.
func LoadPixelBuffer() error {
	pixelBufferOnce.Do(func() {
		pixelBufferErr = loadOptional(frameworkCV, func(lib uintptr) {
			bind(&pixelBufferLock, lib, "CVPixelBufferLockBaseAddress")
			bind(&pixelBufferUnlock, lib, "CVPixelBufferUnlockBaseAddress")
			bind(&pixelBufferWidth, lib, "CVPixelBufferGetWidth")
			bind(&pixelBufferHeight, lib, "CVPixelBufferGetHeight")
			bind(&pixelBufferFormat, lib, "CVPixelBufferGetPixelFormatType")
			bind(&pixelBufferPlaneCount, lib, "CVPixelBufferGetPlaneCount")
			bind(&pixelBufferBaseAddress, lib, "CVPixelBufferGetBaseAddress")
			bind(&pixelBufferBytesPerRow, lib, "CVPixelBufferGetBytesPerRow")
			bind(&pixelBufferPlaneBaseAddress, lib, "CVPixelBufferGetBaseAddressOfPlane")
			bind(&pixelBufferPlaneBytesPerRow, lib, "CVPixelBufferGetBytesPerRowOfPlane")
			bind(&pixelBufferPlaneHeight, lib, "CVPixelBufferGetHeightOfPlane")
		})
	})
	return pixelBufferErr
}

// PixelBuffer is a CVPixelBufferRef that the caller holds, after LoadPixelBuffer:
// a picture of a camera or of a decoder.
type PixelBuffer uintptr

// readOnly is kCVPixelBufferLock_ReadOnly.
const readOnly = 1

// Lock brings the pixels to the memory that Planes returns, to be read until Unlock.
func (b PixelBuffer) Lock() error {
	if code := pixelBufferLock(uintptr(b), readOnly); code != 0 {
		return fmt.Errorf("CVPixelBufferLockBaseAddress: CVReturn %d", code)
	}
	return nil
}

func (b PixelBuffer) Unlock() { pixelBufferUnlock(uintptr(b), readOnly) }

func (b PixelBuffer) Size() (width, height int) {
	return pixelBufferWidth(uintptr(b)), pixelBufferHeight(uintptr(b))
}

// Format is that of the pixels, four characters (kCVPixelFormatType_…).
func (b PixelBuffer) Format() uint32 { return pixelBufferFormat(uintptr(b)) }

// Planes returns the first two planes, or the pixels as one when they are not in
// planes, and the bytes from a row to the next. It has nil for what there is not.
func (b PixelBuffer) Planes() (planes [2][]byte, stride [2]int) {
	set := func(i int, base unsafe.Pointer, row, height int) {
		if base != nil && row > 0 && height > 0 {
			planes[i], stride[i] = unsafe.Slice((*byte)(base), row*height), row
		}
	}
	ref := uintptr(b)
	n := pixelBufferPlaneCount(ref)
	if n == 0 {
		set(0, pixelBufferBaseAddress(ref), pixelBufferBytesPerRow(ref), pixelBufferHeight(ref))
	}
	for i := range min(n, 2) {
		set(i, pixelBufferPlaneBaseAddress(ref, i), pixelBufferPlaneBytesPerRow(ref, i), pixelBufferPlaneHeight(ref, i))
	}
	return planes, stride
}
