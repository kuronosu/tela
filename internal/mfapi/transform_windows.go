package mfapi

import (
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procMFTEnumEx            = mfplat.NewProc("MFTEnumEx")
	procMFCreateSample       = mfplat.NewProc("MFCreateSample")
	procMFCreateMemoryBuffer = mfplat.NewProc("MFCreateMemoryBuffer")
)

// StartTransforms is Start for a caller that uses transforms and makes samples.
func StartTransforms() error {
	return Start(procMFTEnumEx, procMFCreateSample, procMFCreateMemoryBuffer)
}

// The categories of transforms.
var (
	VideoDecoders = GUID{Data1: 0xd6c02d4b, Data2: 0x6833, Data3: 0x45b4, Data4: [8]byte{0x97, 0x1a, 0x05, 0xa4, 0xb0, 0x4b, 0xab, 0x91}}
	AudioDecoders = GUID{Data1: 0x9ea73fb4, Data2: 0xef7a, Data3: 0x4559, Data4: [8]byte{0x8d, 0x5d, 0x71, 0x9d, 0x8f, 0x04, 0x26, 0xc7}}
)

const activateObject = 33 // of IMFActivate

var iidIMFTransform = GUID{Data1: 0xbf94c121, Data2: 0x5b05, Data3: 0x4e6f, Data4: [8]byte{0x80, 0x00, 0xba, 0x59, 0x89, 0x61, 0x41, 0x4d}}

// NewTransform makes the synchronous transform that Windows prefers for an input
// format, to release. Without one it fails with ECodecNotFound, or ErrRefused.
func NewTransform(category, major, subtype GUID) (t Transform, err error) {
	const syncTransforms, sortAndFilter = 1, 0x40
	input := [2]GUID{major, subtype} // MFT_REGISTER_TYPE_INFO
	var list *Attributes
	var n uint32
	var r uintptr
	// The category is passed by value, which each processor does in its way.
	switch runtime.GOARCH {
	case "386":
		w := *(*[4]uint32)(unsafe.Pointer(&category))
		r, _, _ = procMFTEnumEx.Call(uintptr(w[0]), uintptr(w[1]), uintptr(w[2]), uintptr(w[3]), syncTransforms|sortAndFilter,
			uintptr(unsafe.Pointer(&input)), 0, uintptr(unsafe.Pointer(&list)), uintptr(unsafe.Pointer(&n)))
	case "arm64":
		w := *(*[2]uint64)(unsafe.Pointer(&category))
		r, _, _ = procMFTEnumEx.Call(uintptr(w[0]), uintptr(w[1]), syncTransforms|sortAndFilter,
			uintptr(unsafe.Pointer(&input)), 0, uintptr(unsafe.Pointer(&list)), uintptr(unsafe.Pointer(&n)))
	default:
		r, _, _ = procMFTEnumEx.Call(uintptr(unsafe.Pointer(&category)), syncTransforms|sortAndFilter,
			uintptr(unsafe.Pointer(&input)), 0, uintptr(unsafe.Pointer(&list)), uintptr(unsafe.Pointer(&n)))
	}
	if err := HRESULT(r).Check("MFTEnumEx"); err != nil {
		return t, err
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(list))
	err = ECodecNotFound.Check("MFTEnumEx")
	for _, a := range unsafe.Slice(list, n) {
		if t.Object == 0 {
			err = a.Call(activateObject, uintptr(unsafe.Pointer(&iidIMFTransform)), uintptr(unsafe.Pointer(&t.Object))).Check("IMFActivate::ActivateObject")
			if err != nil {
				err = fmt.Errorf("%w: %w", ErrRefused, err)
			}
		}
		a.Release()
	}
	return t, err
}

// Transform is an IMFTransform of one input and one output, such as a decoder.
type Transform struct{ Object }

const (
	mftGetOutputStreamInfo    = 7
	mftGetAttributes          = 8
	mftGetOutputAvailableType = 14
	mftSetInputType           = 15
	mftSetOutputType          = 16
	mftProcessMessage         = 23
	mftProcessInput           = 24
	mftProcessOutput          = 25
)

// Message is an MFT_MESSAGE_TYPE.
type Message uint32

// The messages to a transform.
const (
	Flush          Message = 0
	Drain          Message = 1
	BeginStreaming Message = 0x10000000
	EndOfStream    Message = 0x10000002
	StartOfStream  Message = 0x10000003
)

// Send sends a message.
func (t Transform) Send(m Message) error {
	return t.Call(mftProcessMessage, uintptr(m), 0).Check("IMFTransform::ProcessMessage")
}

// Attributes returns those of the transform, to release, and the zero one if it has
// none.
func (t Transform) Attributes() (a Attributes) {
	if t.Call(mftGetAttributes, uintptr(unsafe.Pointer(&a.Object))).Failed() {
		return Attributes{}
	}
	return a
}

// SetInput and SetOutput set the formats.
func (t Transform) SetInput(m MediaType) error {
	return t.Call(mftSetInputType, 0, uintptr(m.Object), 0).Check("IMFTransform::SetInputType")
}

func (t Transform) SetOutput(m MediaType) error {
	return t.Call(mftSetOutputType, 0, uintptr(m.Object), 0).Check("IMFTransform::SetOutputType")
}

// Output returns the format of an index among those that it can give now, the best
// first, to release. After the last it fails with ENoMoreTypes.
func (t Transform) Output(i int) (m MediaType, err error) {
	return m, t.Call(mftGetOutputAvailableType, 0, uintptr(i), uintptr(unsafe.Pointer(&m.Object))).Check("IMFTransform::GetOutputAvailableType")
}

// Room returns the size of the samples that Take needs, 0 if the transform makes its
// own.
func (t Transform) Room() (n int, err error) {
	var info struct{ flags, size, alignment uint32 }
	const providesSamples = 0x100
	err = t.Call(mftGetOutputStreamInfo, 0, uintptr(unsafe.Pointer(&info))).Check("IMFTransform::GetOutputStreamInfo")
	if err != nil || info.flags&providesSamples != 0 {
		return 0, err
	}
	return max(int(info.size), 1), nil
}

// Give gives it a sample. ENotAccepting asks for Take before.
func (t Transform) Give(s Sample) error {
	return t.Call(mftProcessInput, 0, uintptr(s.Object), 0).Check("IMFTransform::ProcessInput")
}

// Take asks for the next sample of the output, which is s, or one to release if s is
// the zero one. ENeedMoreInput asks for Give before, and EStreamChange for SetOutput.
// It may succeed without a sample.
func (t Transform) Take(s Sample) (Sample, error) {
	var status uint32
	out := struct {
		id     uint32
		sample Object
		status uint32
		events Object
	}{sample: s.Object}
	hr := t.Call(mftProcessOutput, 0, 1, uintptr(unsafe.Pointer(&out)), uintptr(unsafe.Pointer(&status)))
	out.events.Release()
	const noSample = 0x300
	got := Sample{Attributes{out.sample}}
	if err := hr.Check("IMFTransform::ProcessOutput"); err != nil || out.status&noSample == noSample {
		if s.Object == 0 {
			got.Release()
		}
		return Sample{}, err
	}
	return got, nil
}

const (
	sampleGetSampleTime = 35
	sampleSetSampleTime = 36
	sampleAddBuffer     = 42

	bufferSetCurrentLength = 6
)

// LowLatency is MF_LOW_LATENCY, an attribute of a transform.
var LowLatency = GUID{Data1: 0x9c27891a, Data2: 0xed7a, Data3: 0x40e1, Data4: [8]byte{0x88, 0xe8, 0xb2, 0x27, 0x27, 0xa0, 0x24, 0xee}}

// Empty makes room for another output in a sample of NewSample.
func (s Sample) Empty() error {
	var b Object
	if err := s.Call(sampleConvertToContiguousBuffer, uintptr(unsafe.Pointer(&b))).Check("IMFSample::ConvertToContiguousBuffer"); err != nil {
		return err
	}
	defer b.Release()
	return b.Call(bufferSetCurrentLength, 0).Check("IMFMediaBuffer::SetCurrentLength")
}

// NewSample returns a sample with room for so many bytes, to release.
func NewSample(size int) (s Sample, err error) {
	r, _, _ := procMFCreateSample.Call(uintptr(unsafe.Pointer(&s.Object)))
	if err := HRESULT(r).Check("MFCreateSample"); err != nil {
		return s, err
	}
	var b Object
	r, _, _ = procMFCreateMemoryBuffer.Call(uintptr(size), uintptr(unsafe.Pointer(&b)))
	if err = HRESULT(r).Check("MFCreateMemoryBuffer"); err == nil {
		err = s.Call(sampleAddBuffer, uintptr(b)).Check("IMFSample::AddBuffer")
		b.Release()
	}
	if err != nil {
		s.Release()
		return Sample{}, err
	}
	return s, nil
}

// SampleOf returns a sample with a copy of data, to release.
func SampleOf(data []byte) (s Sample, err error) {
	if s, err = NewSample(len(data)); err != nil {
		return s, err
	}
	var b Object
	var start *byte
	if err = s.Call(sampleConvertToContiguousBuffer, uintptr(unsafe.Pointer(&b))).Check("IMFSample::ConvertToContiguousBuffer"); err == nil {
		if err = b.Call(bufferLock, uintptr(unsafe.Pointer(&start)), 0, 0).Check("IMFMediaBuffer::Lock"); err == nil {
			copy(unsafe.Slice(start, len(data)), data)
			b.Call(bufferUnlock)
			err = b.Call(bufferSetCurrentLength, uintptr(len(data))).Check("IMFMediaBuffer::SetCurrentLength")
		}
		b.Release()
	}
	if err != nil {
		s.Release()
		return Sample{}, err
	}
	return s, nil
}

// SetTime sets the time of a sample, in units of 100 ns.
func (s Sample) SetTime(t int64) error {
	var hr HRESULT
	if unsafe.Sizeof(uintptr(0)) == 4 {
		hr = s.Call(sampleSetSampleTime, uintptr(uint32(t)), uintptr(uint32(t>>32)))
	} else {
		hr = s.Call(sampleSetSampleTime, uintptr(t))
	}
	return hr.Check("IMFSample::SetSampleTime")
}

// Time returns the time of a sample.
func (s Sample) Time() (t int64, err error) {
	return t, s.Call(sampleGetSampleTime, uintptr(unsafe.Pointer(&t))).Check("IMFSample::GetSampleTime")
}

const (
	attrGetBlob   = 15
	attrSetUINT32 = 21
	attrSetUINT64 = 22
	attrSetBlob   = 26
)

// SetUINT32 sets a number.
func (a Attributes) SetUINT32(key *GUID, v uint32) error {
	return a.Call(attrSetUINT32, uintptr(unsafe.Pointer(key)), uintptr(v)).Check("IMFAttributes::SetUINT32")
}

// SetPair sets the two numbers of a UINT64, as Pair returns them.
func (a Attributes) SetPair(key *GUID, high, low uint32) error {
	var hr HRESULT
	if unsafe.Sizeof(uintptr(0)) == 4 {
		hr = a.Call(attrSetUINT64, uintptr(unsafe.Pointer(key)), uintptr(low), uintptr(high))
	} else {
		hr = a.Call(attrSetUINT64, uintptr(unsafe.Pointer(key)), uintptr(uint64(high)<<32|uint64(low)))
	}
	return hr.Check("IMFAttributes::SetUINT64")
}

// SetBytes sets bytes.
func (a Attributes) SetBytes(key *GUID, b []byte) error {
	return a.Call(attrSetBlob, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(unsafe.SliceData(b))), uintptr(len(b))).Check("IMFAttributes::SetBlob")
}

// Bytes fills b with bytes that are as many, and reports whether they are there.
func (a Attributes) Bytes(key *GUID, b []byte) bool {
	var n uint32
	return !a.Call(attrGetBlob, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(unsafe.SliceData(b))), uintptr(len(b)), uintptr(unsafe.Pointer(&n))).Failed() &&
		int(n) == len(b)
}

// Aperture returns the visible part of the pictures, which their size may be more than.
func (m MediaType) Aperture() (left, top, width, height int, ok bool) {
	// An MFVideoArea: two MFOffset, a fraction and an integer, and a SIZE.
	var area struct {
		_    uint16
		left int16
		_    uint16
		top  int16
		w, h int32
	}
	ok = m.Bytes(&minimumDisplayAperture, unsafe.Slice((*byte)(unsafe.Pointer(&area)), unsafe.Sizeof(area)))
	return int(area.left), int(area.top), int(area.w), int(area.h), ok
}

// The attributes of a media type of sound, and its major type and formats.
var (
	Channels       = GUID{Data1: 0x37e48bf5, Data2: 0x645e, Data3: 0x4c5b, Data4: [8]byte{0x89, 0xde, 0xad, 0xa9, 0xe2, 0x9b, 0x69, 0x6a}}
	SamplesPerSec  = GUID{Data1: 0x5faeeae7, Data2: 0x0290, Data3: 0x4c31, Data4: [8]byte{0x9e, 0x8a, 0xc5, 0x34, 0xf6, 0x8d, 0x9d, 0xba}}
	UserData       = GUID{Data1: 0xb6bc765f, Data2: 0x4c3b, Data3: 0x40a4, Data4: [8]byte{0xbd, 0x51, 0x25, 0x35, 0xb6, 0x6f, 0xe0, 0x9d}}
	AACPayloadType = GUID{Data1: 0xbfbabe79, Data2: 0x7434, Data3: 0x4d1c, Data4: [8]byte{0x94, 0xf0, 0x72, 0xa3, 0xb9, 0xe1, 0x71, 0x88}}

	Audio = FourCC("auds")
	AAC   = waveFormat(0x1610)
	Float = waveFormat(3)

	minimumDisplayAperture = GUID{Data1: 0xd7388766, Data2: 0x18fe, Data3: 0x48c6, Data4: [8]byte{0xa1, 0x77, 0xee, 0x89, 0x48, 0x67, 0xc8, 0xc4}}
)

// waveFormat is the subtype of a format that WAVEFORMATEX numbers.
func waveFormat(tag uint32) GUID {
	g := FourCC("\x00\x00\x00\x00")
	g.Data1 = tag
	return g
}
