// Package mfapi is what Tela needs of Media Foundation, the media library of
// Windows, whatever it is used for: loading it, its media types, the samples and
// buffers that its parts give to each other, and its transforms. The driver of the
// cameras uses it (ADR-411), and the decoders (ADR-415).
//
// It is a leaf package (ADR-189): it imports only golang.org/x/sys and the standard
// library. Nothing is loaded before [Start], as an edition of Windows without media
// (N) does not have it. Only HRESULT is there on the other systems, for the tests of
// what reads one.
package mfapi

import (
	"errors"
	"fmt"
)

// ErrMissing is what Start fails with on a Windows without Media Foundation.
var ErrMissing = errors.New("this Windows has no Media Foundation")

// ErrRefused is what NewTransform fails with where there are transforms for the format
// and none can be made, as in a Wine without the plugins of GStreamer that decode.
var ErrRefused = errors.New("what Windows has for it does not start")

// HRESULT is the result of a call. One that failed is an error.
type HRESULT uint32

// The results that something is done about.
const (
	OK                HRESULT = 0
	ENotImpl          HRESULT = 0x80004001
	ENoInterface      HRESULT = 0x80004002
	EPointer          HRESULT = 0x80004003
	EAccessDenied     HRESULT = 0x80070005
	ESharingViolation HRESULT = 0x80070020 // HRESULT_FROM_WIN32(ERROR_SHARING_VIOLATION)
	EBusy             HRESULT = 0x800700AA // of ERROR_BUSY
	ENotConnected     HRESULT = 0x8007048F // of ERROR_DEVICE_NOT_CONNECTED
	ENoResources      HRESULT = 0x800705AA // of ERROR_NO_SYSTEM_RESOURCES

	EInvalidMediaType  HRESULT = 0xC00D36B4
	ENotAccepting      HRESULT = 0xC00D36B5
	ENoMoreTypes       HRESULT = 0xC00D36B9
	EAttributeNotFound HRESULT = 0xC00D36E6
	EFailedStart       HRESULT = 0xC00D3704 // MF_E_HW_MFT_FAILED_START_STREAMING
	EShutdown          HRESULT = 0xC00D3E85
	EDeviceInvalidated HRESULT = 0xC00D3EA2 // MF_E_VIDEO_RECORDING_DEVICE_INVALIDATED
	EDevicePreempted   HRESULT = 0xC00D3EA3 // MF_E_VIDEO_RECORDING_DEVICE_PREEMPTED
	ECodecNotFound     HRESULT = 0xC00D5212 // MF_E_TOPO_CODEC_NOT_FOUND
	EStreamChange      HRESULT = 0xC00D6D61 // MF_E_TRANSFORM_STREAM_CHANGE
	ENeedMoreInput     HRESULT = 0xC00D6D72 // MF_E_TRANSFORM_NEED_MORE_INPUT
)

// name is what the documentation calls a result, "" for one that is not here.
func (h HRESULT) name() string {
	switch h {
	case ENotImpl:
		return "E_NOTIMPL"
	case ENoInterface:
		return "E_NOINTERFACE"
	case EPointer:
		return "E_POINTER"
	case EAccessDenied:
		return "E_ACCESSDENIED"
	case ESharingViolation:
		return "ERROR_SHARING_VIOLATION"
	case EBusy:
		return "ERROR_BUSY"
	case ENotConnected:
		return "ERROR_DEVICE_NOT_CONNECTED"
	case ENoResources:
		return "ERROR_NO_SYSTEM_RESOURCES"
	case EInvalidMediaType:
		return "MF_E_INVALIDMEDIATYPE"
	case ENotAccepting:
		return "MF_E_NOTACCEPTING"
	case ENoMoreTypes:
		return "MF_E_NO_MORE_TYPES"
	case EAttributeNotFound:
		return "MF_E_ATTRIBUTENOTFOUND"
	case EFailedStart:
		return "MF_E_HW_MFT_FAILED_START_STREAMING"
	case EShutdown:
		return "MF_E_SHUTDOWN"
	case EDeviceInvalidated:
		return "MF_E_VIDEO_RECORDING_DEVICE_INVALIDATED"
	case EDevicePreempted:
		return "MF_E_VIDEO_RECORDING_DEVICE_PREEMPTED"
	case ECodecNotFound:
		return "MF_E_TOPO_CODEC_NOT_FOUND"
	case EStreamChange:
		return "MF_E_TRANSFORM_STREAM_CHANGE"
	case ENeedMoreInput:
		return "MF_E_TRANSFORM_NEED_MORE_INPUT"
	}
	return ""
}

func (h HRESULT) Error() string {
	if n := h.name(); n != "" {
		return fmt.Sprintf("%s (0x%08X)", n, uint32(h))
	}
	return fmt.Sprintf("0x%08X", uint32(h))
}

// Failed reports whether the call failed.
func (h HRESULT) Failed() bool { return int32(h) < 0 }

// Check returns the error of a call, nil if it did not fail.
func (h HRESULT) Check(what string) error {
	if !h.Failed() {
		return nil
	}
	return fmt.Errorf("%s: %w", what, h)
}
