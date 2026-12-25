package mfapi

import (
	"fmt"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	ole32  = windows.NewLazySystemDLL("ole32.dll")
	mfplat = windows.NewLazySystemDLL("mfplat.dll")

	procCoIncrementMTAUsage = ole32.NewProc("CoIncrementMTAUsage")
	procCoDecrementMTAUsage = ole32.NewProc("CoDecrementMTAUsage")
	procMFStartup           = mfplat.NewProc("MFStartup")
	procMFCreateAttributes  = mfplat.NewProc("MFCreateAttributes")
	procMFCreateMediaType   = mfplat.NewProc("MFCreateMediaType")
)

var starting struct {
	sync.Mutex
	done bool
}

// Start loads Media Foundation, with the functions of its other DLLs that the caller is
// about to use, and starts it, once: it stays until the process ends, as MFShutdown
// waits 0.1 s for its threads. The error wraps ErrMissing where there is none.
//
// Its objects may be used from any thread of COM's multithreaded apartment, which from
// here on are all those that did not ask for another: so from a goroutine, but not from
// the one of a window.
func Start(use ...*windows.LazyProc) error {
	for _, p := range append(use, procMFStartup, procMFCreateAttributes, procMFCreateMediaType) {
		if err := p.Find(); err != nil {
			return fmt.Errorf("%w: %w", ErrMissing, err)
		}
	}
	starting.Lock()
	defer starting.Unlock()
	if starting.done {
		return nil
	}
	var cookie uintptr
	r, _, _ := procCoIncrementMTAUsage.Call(uintptr(unsafe.Pointer(&cookie)))
	if err := HRESULT(r).Check("CoIncrementMTAUsage"); err != nil {
		return err
	}
	const (
		version = 0x00020070 // MF_VERSION of Windows 7 and later
		lite    = 1          // MFSTARTUP_LITE: without its sockets
	)
	r, _, _ = procMFStartup.Call(version, lite)
	hr := HRESULT(r)
	starting.done = !hr.Failed()
	if !starting.done {
		procCoDecrementMTAUsage.Call(cookie)
	}
	if hr == ENotImpl { // the DLLs of an N edition that has them
		return fmt.Errorf("%w: MFStartup: %w", ErrMissing, hr)
	}
	return hr.Check("MFStartup")
}

// Attributes is an IMFAttributes: values by a GUID.
type Attributes struct{ Object }

const (
	attrGetUINT32          = 7
	attrGetUINT64          = 8
	attrGetGUID            = 10
	attrGetAllocatedString = 13
	attrSetGUID            = 24
	attrSetUnknown         = 27
)

// NewAttributes returns an empty store, to release.
func NewAttributes() (a Attributes, err error) {
	r, _, _ := procMFCreateAttributes.Call(uintptr(unsafe.Pointer(&a.Object)), 1)
	return a, HRESULT(r).Check("MFCreateAttributes")
}

// UINT32 returns a number, and 0 if it is not there.
func (a Attributes) UINT32(key *GUID) (v uint32) {
	if a.Call(attrGetUINT32, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&v))).Failed() {
		return 0
	}
	return v
}

// Pair returns the two numbers of a UINT64, as those of a size or a ratio, and 0
// and 0 if it is not there.
func (a Attributes) Pair(key *GUID) (high, low uint32) {
	var v uint64
	if a.Call(attrGetUINT64, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&v))).Failed() {
		return 0, 0
	}
	return uint32(v >> 32), uint32(v)
}

// GUID returns a GUID, and the zero one if it is not there.
func (a Attributes) GUID(key *GUID) (v GUID) {
	if a.Call(attrGetGUID, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&v))).Failed() {
		return GUID{}
	}
	return v
}

// String returns a string, and "" if it is not there.
func (a Attributes) String(key *GUID) string {
	var p *uint16
	var n uint32
	if a.Call(attrGetAllocatedString, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&p)), uintptr(unsafe.Pointer(&n))).Failed() {
		return ""
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(p))
	return windows.UTF16PtrToString(p)
}

// SetGUID sets a GUID.
func (a Attributes) SetGUID(key, v *GUID) error {
	return a.Call(attrSetGUID, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(v))).Check("IMFAttributes::SetGUID")
}

// SetObject sets an object, which the store takes a reference of.
func (a Attributes) SetObject(key *GUID, v Object) error {
	return a.Call(attrSetUnknown, uintptr(unsafe.Pointer(key)), uintptr(v)).Check("IMFAttributes::SetUnknown")
}

// MediaType is an IMFMediaType: the attributes MF_MT_* of a format.
type MediaType struct{ Attributes }

// The attributes of a media type, and the major type of video.
var (
	MajorType    = GUID{Data1: 0x48eba18e, Data2: 0xf8c9, Data3: 0x4687, Data4: [8]byte{0xbf, 0x11, 0x0a, 0x74, 0xc9, 0xf9, 0x6a, 0x8f}}
	Subtype      = GUID{Data1: 0xf7e34c9a, Data2: 0x42e8, Data3: 0x4714, Data4: [8]byte{0xb7, 0x4b, 0xcb, 0x29, 0xd7, 0x2c, 0x35, 0xe5}}
	FrameSize    = GUID{Data1: 0x1652c33d, Data2: 0xd6b2, Data3: 0x4012, Data4: [8]byte{0xb8, 0x34, 0x72, 0x03, 0x08, 0x49, 0xa3, 0x7d}}
	FrameRate    = GUID{Data1: 0xc459a2e8, Data2: 0x3d2c, Data3: 0x4e44, Data4: [8]byte{0xb1, 0x32, 0xfe, 0xe5, 0x15, 0x6c, 0x7b, 0xb0}}
	Stride       = GUID{Data1: 0x644b4e48, Data2: 0x1e02, Data3: 0x4516, Data4: [8]byte{0xb0, 0xeb, 0xc0, 0x1c, 0xa9, 0xd4, 0x9a, 0xc6}} // MF_MT_DEFAULT_STRIDE
	YUVMatrix    = GUID{Data1: 0x3e23d450, Data2: 0x2c75, Data3: 0x4d25, Data4: [8]byte{0xa0, 0x0e, 0xb9, 0x16, 0x70, 0xd1, 0x23, 0x27}}
	NominalRange = GUID{Data1: 0xc21b8ee5, Data2: 0xb956, Data3: 0x4071, Data4: [8]byte{0x8d, 0xaf, 0x32, 0x5e, 0xdf, 0x5c, 0xab, 0x11}}

	Video = FourCC("vids") // MFMediaType_Video
)

// FourCC is the subtype of a format that is named by four characters.
func FourCC(s string) GUID {
	return GUID{Data1: uint32(s[0]) | uint32(s[1])<<8 | uint32(s[2])<<16 | uint32(s[3])<<24,
		Data3: 0x10, Data4: [8]byte{0x80, 0, 0, 0xaa, 0, 0x38, 0x9b, 0x71}}
}

// NewVideoType returns a type of video that says its format and nothing else, to
// release.
func NewVideoType(subtype GUID) (t MediaType, err error) { return NewType(Video, subtype) }

// NewType returns a media type that says its major type and its format and nothing
// else, to release.
func NewType(major, subtype GUID) (t MediaType, err error) {
	r, _, _ := procMFCreateMediaType.Call(uintptr(unsafe.Pointer(&t.Object)))
	if err := HRESULT(r).Check("MFCreateMediaType"); err != nil {
		return t, err
	}
	if err = t.SetGUID(&MajorType, &major); err == nil {
		err = t.SetGUID(&Subtype, &subtype)
	}
	if err != nil {
		t.Release()
	}
	return t, err
}

// Sample is an IMFSample: a picture, or a piece of sound, in one buffer or more.
type Sample struct{ Attributes }

const (
	sampleConvertToContiguousBuffer = 41

	bufferLock   = 3
	bufferUnlock = 4

	buffer2DUnlock2D    = 4
	buffer2D2Lock2DSize = 10
	lockRead            = 1 // MF2DBuffer_LockFlags_Read
)

var iidIMF2DBuffer2 = GUID{Data1: 0x33ae5ea6, Data2: 0x4316, Data3: 0x436f, Data4: [8]byte{0x8d, 0xdd, 0xd7, 0x3d, 0x22, 0xf8, 0x29, 0xec}}

// Memory is that of a sample, to read until Unlock.
type Memory struct {
	Bytes []byte
	// Pitch is the bytes from a row of a picture to the next, negative if the rows
	// are from the bottom up, and Top where in Bytes the top one begins. They are 0
	// if the buffer does not say, as one that is not of a picture: then the rows are
	// as the media type says.
	Pitch, Top int

	buffer Object // the IMFMediaBuffer, or the IMF2DBuffer2 if picture
	flat   bool
}

// Lock gives the memory of a sample. Of a picture (IMF2DBuffer2) it is the one where
// the picture is, with the padding of its rows: the memory without it that
// IMFMediaBuffer gives is a copy.
func (s Sample) Lock(picture bool) (m Memory, err error) {
	var b Object
	// The buffer itself, if there is one, as there is of a camera.
	if err := s.Call(sampleConvertToContiguousBuffer, uintptr(unsafe.Pointer(&b))).Check("IMFSample::ConvertToContiguousBuffer"); err != nil {
		return m, err
	}
	defer b.Release()
	var out struct {
		start, scan0 *byte
		n, most      uint32
		pitch        int32
	}
	if picture {
		if p := b.Query(&iidIMF2DBuffer2); p != 0 {
			hr := p.Call(buffer2D2Lock2DSize, lockRead, uintptr(unsafe.Pointer(&out.scan0)), uintptr(unsafe.Pointer(&out.pitch)),
				uintptr(unsafe.Pointer(&out.start)), uintptr(unsafe.Pointer(&out.n)))
			if !hr.Failed() {
				return Memory{Bytes: unsafe.Slice(out.start, out.n), Pitch: int(out.pitch),
					Top: int(uintptr(unsafe.Pointer(out.scan0)) - uintptr(unsafe.Pointer(out.start))), buffer: p}, nil
			}
			p.Release()
		}
	}
	if err := b.Call(bufferLock, uintptr(unsafe.Pointer(&out.start)), uintptr(unsafe.Pointer(&out.most)), uintptr(unsafe.Pointer(&out.n))).Check("IMFMediaBuffer::Lock"); err != nil {
		return m, err
	}
	b.AddRef()
	return Memory{Bytes: unsafe.Slice(out.start, out.n), buffer: b, flat: true}, nil
}

// Unlock gives the memory back, which nothing reads any more.
func (m *Memory) Unlock() {
	if m.buffer == 0 {
		return
	}
	if m.flat {
		m.buffer.Call(bufferUnlock)
	} else {
		m.buffer.Call(buffer2DUnlock2D)
	}
	m.buffer.Release()
	*m = Memory{}
}
