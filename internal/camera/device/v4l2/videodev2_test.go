//go:build linux

package v4l2

import (
	"testing"
	"unsafe"
)

// The numbers of linux/videodev2.h, as the C compiler has them on x86-64, arm64 and
// i386. Each has the size of its struct in it. The offsets are those that change
// with the size of a pointer or of a time, and the last fields of the others.
func TestABI(t *testing.T) {
	bits32 := unsafe.Sizeof(uintptr(0)) == 4
	by := func(on64, on32 uintptr) uintptr {
		if bits32 {
			return on32
		}
		return on64
	}
	for _, c := range []struct {
		name      string
		got, want uintptr
	}{
		{"VIDIOC_QUERYCAP", vidiocQueryCap, 0x80685600},
		{"VIDIOC_ENUM_FMT", vidiocEnumFmt, 0xc0405602},
		{"VIDIOC_S_FMT", vidiocSFmt, by(0xc0d05605, 0xc0cc5605)},
		{"VIDIOC_REQBUFS", vidiocReqBufs, 0xc0145608},
		{"VIDIOC_QUERYBUF", vidiocQueryBuf, by(0xc0585609, 0xc0445609)},
		{"VIDIOC_QBUF", vidiocQBuf, by(0xc058560f, 0xc044560f)},
		{"VIDIOC_DQBUF", vidiocDQBuf, by(0xc0585611, 0xc0445611)},
		{"VIDIOC_STREAMON", vidiocStreamOn, 0x40045612},
		{"VIDIOC_STREAMOFF", vidiocStreamOff, 0x40045613},
		{"VIDIOC_S_PARM", vidiocSParm, 0xc0cc5616},
		{"VIDIOC_ENUM_FRAMESIZES", vidiocEnumFrameSizes, 0xc02c564a},
		{"VIDIOC_ENUM_FRAMEINTERVALS", vidiocEnumFrameIntervals, 0xc034564b},

		{"v4l2_capability.device_caps", unsafe.Offsetof(capability{}.DeviceCaps), 88},
		{"v4l2_fmtdesc.pixelformat", unsafe.Offsetof(fmtDesc{}.PixelFormat), 44},
		{"v4l2_format.fmt", unsafe.Offsetof(format{}.Pix), by(8, 4)},
		{"v4l2_pix_format.quantization", unsafe.Offsetof(pixFormat{}.Quantization), 40},
		{"v4l2_requestbuffers.capabilities", unsafe.Offsetof(requestBuffers{}.Capabilities), 12},
		{"v4l2_buffer.flags", unsafe.Offsetof(buffer{}.Flags), 12},
		{"v4l2_buffer.memory", unsafe.Offsetof(buffer{}.Memory), by(60, 48)},
		{"v4l2_buffer.m", unsafe.Offsetof(buffer{}.Offset), by(64, 52)},
		{"v4l2_buffer.length", unsafe.Offsetof(buffer{}.Length), by(72, 56)},
		{"v4l2_streamparm.parm.capture.timeperframe", unsafe.Offsetof(streamParm{}.TimePerFrame), 12},
		{"v4l2_frmsizeenum.discrete", unsafe.Offsetof(frmSize{}.MinWidth), 12},
		{"v4l2_frmivalenum.discrete", unsafe.Offsetof(frmInterval{}.Min), 20},

		{"V4L2_PIX_FMT_MJPEG", uintptr(fourCC("MJPG")), 0x47504a4d},
	} {
		if c.got != c.want {
			t.Errorf("%s: %#x, want %#x", c.name, c.got, c.want)
		}
	}
}
