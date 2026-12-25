// Package camera2 is the cameras of an Android phone (ADR-391): the NDK's half of
// Camera2 (camera/NdkCamera*.h), which is C, and an AImageReader for the
// pictures. Only the permission and the turn of the screen come from Java
// (package androidcamera). The rest of the driver is package phone's.
//
// A picture of the sensor lies on its side for a phone held upright: the driver
// turns it while it copies it (planes.Raw.CopyTurned), a millisecond for 720p on
// a computer. The camera's own turn (SCALER_ROTATE_AND_CROP) crops.
//
// References: the headers of the NDK, the sources of libcamera2ndk (frameworks/av,
// camera/ndk), and CameraX for which rate to ask for.
package camera2

import (
	"errors"
	"fmt"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/planes"
)

// picture is an AImage of the format YUV_420_888, whose planes any camera lays
// out as it likes.
type picture struct {
	left, top, width, height int   // the crop
	space                    int32 // an ADataSpace, 0 when the system does not say
	y                        []byte
	yStride                  int
	// The chroma samples are step bytes apart, and the rows stride. With a step
	// of 1 each plane is in uv. With one of 2 both are in chroma, where they
	// start at u and v.
	stride, step int
	uv           [2][]byte
	chroma       []byte
	u, v         int
}

// copy makes a frame of it, turned.
func (p *picture) copy(m *media.Frame, pool *planes.Pool, quarters int) error {
	r := planes.Raw{Depth: 8, Y: p.y, YStride: p.yStride, UStride: p.stride, VStride: p.stride}
	swap := false
	switch {
	case p.step == 1:
		r.U, r.V = p.uv[0], p.uv[1]
	case p.step == 2 && p.v == p.u+1: // NV12
		r.U = p.chroma[p.u:]
	case p.step == 2 && p.u == p.v+1: // NV21
		r.U, swap = p.chroma[p.v:], true
	default:
		return fmt.Errorf("chroma samples %d bytes apart, the planes %d", p.step, p.v-p.u)
	}
	m.Width, m.Height = p.width, p.height
	m.Matrix, m.FullRange = space(p.space)
	if !r.Crop(p.left, p.top).CopyTurned(m, pool, quarters) {
		return errors.New("planes that are too small")
	}
	if swap {
		m.Planes[1], m.Planes[2] = m.Planes[2], m.Planes[1]
	}
	return nil
}

// space is what an ADataSpace says of the samples. That of a camera is JFIF
// when nothing else was asked for, also where the system cannot tell it: before
// Android 14.
func space(s int32) (m media.Matrix, full bool) {
	m, full = media.MatrixBT601, true
	switch s >> 16 & 63 { // ADATASPACE_STANDARD_MASK
	case 1:
		m = media.MatrixBT709
	case 6, 7:
		m = media.MatrixBT2020
	}
	if s>>27&7 == 2 || s >= 0x102 && s <= 0x104 { // LIMITED, and the older names of those that are
		full = false
	}
	return m, full
}

// The errors of ACameraDevice_ErrorStateCallback, and those of the functions
// (NdkCameraError.h), which are -10000 minus these.
const (
	errorInUse     = 1
	errorTooMany   = 2
	errorDisabled  = 3
	codeDisconnect = -10002
	codeNoCamera   = -10001 // an ID that is gone is an invalid parameter
	codeInUse      = -10010
	codeTooMany    = -10011
	codeDisabled   = -10012
	codeNotAllowed = -10013
)

// problem is the error of a function that did not return ACAMERA_OK.
func problem(call string, code int32) error {
	kind := errors.New("camera: the camera failed")
	switch code {
	case codeInUse, codeTooMany:
		kind = device.ErrInUse
	case codeDisabled:
		return fmt.Errorf("%w: the administrator of this phone forbids the cameras", device.ErrPermission)
	case codeNotAllowed:
		kind = device.ErrPermission
	case codeDisconnect, codeNoCamera:
		kind = device.ErrNoCamera
	}
	return fmt.Errorf("%w: %s: error %d", kind, call, code)
}

// failure is the error of a camera that was on (ERROR_CAMERA_*).
func failure(code int32) error {
	switch code {
	case errorInUse, errorTooMany:
		return device.ErrInUse
	case errorDisabled:
		return problem("", codeDisabled)
	}
	return fmt.Errorf("camera: the camera failed: error %d", code)
}

// name is what a user calls a camera: Android has no names. n is how many of the
// same side there were before.
func name(side device.Side, n int) string {
	s := "External camera"
	switch side {
	case device.Front:
		s = "Front camera"
	case device.Back:
		s = "Back camera"
	}
	if n > 0 {
		s = fmt.Sprintf("%s %d", s, n+1)
	}
	return s
}
