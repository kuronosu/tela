//go:build linux

package v4l2

import (
	"syscall"
	"unsafe"
)

// The structs of linux/videodev2.h, and the numbers of its ioctls.

// capability is struct v4l2_capability.
type capability struct {
	Driver       [16]byte
	Card         [32]byte
	BusInfo      [32]byte
	Version      uint32
	Capabilities uint32 // of the whole device
	DeviceCaps   uint32 // of this node
	_            [3]uint32
}

const (
	capCapture       = 0x00000001 // V4L2_CAP_VIDEO_CAPTURE
	capCaptureMplane = 0x00001000 // V4L2_CAP_VIDEO_CAPTURE_MPLANE
	capStreaming     = 0x04000000 // V4L2_CAP_STREAMING
	capDeviceCaps    = 0x80000000 // V4L2_CAP_DEVICE_CAPS

	bufCapture = 1 // V4L2_BUF_TYPE_VIDEO_CAPTURE
	memoryMmap = 1 // V4L2_MEMORY_MMAP
	fieldNone  = 1 // V4L2_FIELD_NONE

	bufFlagError = 0x40 // V4L2_BUF_FLAG_ERROR

	// The types of a frmSize and a frmInterval. The other two, continuous and
	// stepwise, have a range.
	discrete = 1
)

// fmtDesc is struct v4l2_fmtdesc.
type fmtDesc struct {
	Index, Type, Flags uint32
	Description        [32]byte
	PixelFormat        uint32
	_                  [4]uint32
}

// frmSize is struct v4l2_frmsizeenum. A discrete size has only MinWidth, its
// width, and MaxWidth, its height: it is a union.
type frmSize struct {
	Index, PixelFormat, Type         uint32
	MinWidth, MaxWidth, StepWidth    uint32
	MinHeight, MaxHeight, StepHeight uint32
	_                                [2]uint32
}

// fract is struct v4l2_fract, in seconds a frame.
type fract struct{ Num, Den uint32 }

// frmInterval is struct v4l2_frmivalenum. A discrete interval is Min.
type frmInterval struct {
	Index, PixelFormat, Width, Height, Type uint32
	Min, Max, Step                          fract
	_                                       [2]uint32
}

// pixFormat is struct v4l2_pix_format.
type pixFormat struct {
	Width, Height, PixelFormat, Field, BytesPerLine, SizeImage uint32
	Colorspace, Priv, Flags, YcbcrEnc, Quantization, XferFunc  uint32
}

// format is struct v4l2_format, whose union has pointers: it is aligned as they are.
type format struct {
	Type uint32
	_    [0]uintptr
	Pix  pixFormat
	_    [200 - unsafe.Sizeof(pixFormat{})]byte
}

// streamParm is struct v4l2_streamparm with the capture of its union.
type streamParm struct {
	Type, Capability, CaptureMode uint32
	TimePerFrame                  fract
	ExtendedMode, ReadBuffers     uint32
	_                             [204 - 7*4]byte
}

// requestBuffers is struct v4l2_requestbuffers.
type requestBuffers struct {
	Count, Type, Memory, Capabilities uint32
	_                                 uint32 // flags
}

// buffer is struct v4l2_buffer. Its time is a struct timeval, with 32 bits on a
// 32-bit system: the kernel tells it from the one with 64 by the size in the
// number of the ioctl.
type buffer struct {
	Index, Type, BytesUsed, Flags, Field uint32
	_                                    syscall.Timeval
	_                                    [4]uint32 // timecode
	Sequence, Memory                     uint32
	Offset                               uintptr // a union with a pointer; the offset is its first 32 bits
	Length                               uint32
	_                                    [2]uint32
}

// offset is where the buffer is for mmap.
func (b *buffer) offset() int64 { return int64(*(*uint32)(unsafe.Pointer(&b.Offset))) }

// ior, iow and iowr are _IOR, _IOW and _IOWR of 'V', by asm-generic/ioctl.h: mips, ppc and
// sparc have other numbers, and no cameras here.
func ior(nr, size uintptr) uintptr  { return 2<<30 | size<<16 | 'V'<<8 | nr }
func iow(nr, size uintptr) uintptr  { return 1<<30 | size<<16 | 'V'<<8 | nr }
func iowr(nr, size uintptr) uintptr { return 3<<30 | size<<16 | 'V'<<8 | nr }

var (
	vidiocQueryCap           = ior(0, unsafe.Sizeof(capability{}))
	vidiocEnumFmt            = iowr(2, unsafe.Sizeof(fmtDesc{}))
	vidiocSFmt               = iowr(5, unsafe.Sizeof(format{}))
	vidiocReqBufs            = iowr(8, unsafe.Sizeof(requestBuffers{}))
	vidiocQueryBuf           = iowr(9, unsafe.Sizeof(buffer{}))
	vidiocQBuf               = iowr(15, unsafe.Sizeof(buffer{}))
	vidiocDQBuf              = iowr(17, unsafe.Sizeof(buffer{}))
	vidiocStreamOn           = iow(18, 4)
	vidiocStreamOff          = iow(19, 4)
	vidiocSParm              = iowr(22, unsafe.Sizeof(streamParm{}))
	vidiocEnumFrameSizes     = iowr(74, unsafe.Sizeof(frmSize{}))
	vidiocEnumFrameIntervals = iowr(75, unsafe.Sizeof(frmInterval{}))
)

// fourCC is the code of a pixel format.
func fourCC(s string) uint32 {
	return uint32(s[0]) | uint32(s[1])<<8 | uint32(s[2])<<16 | uint32(s[3])<<24
}
