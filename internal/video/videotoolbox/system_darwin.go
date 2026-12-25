//go:build darwin

package videotoolbox

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/nal"
	"github.com/kuronosu/tela/internal/video/planes"
)

// Importing the package makes it the decoders of the system.
func init() { media.SetPlatform(platform{toolbox{}}) }

// The functions, checked with the headers of the SDK of iOS 18.0: CoreFoundation
// (CFString.h, CFNumber.h, CFDictionary.h), CoreMedia (CMFormatDescription.h,
// CMBlockBuffer.h, CMSampleBuffer.h), CoreVideo (CVPixelBuffer.h, CVBuffer.h,
// CVImageBuffer.h) and VideoToolbox (VTDecompressionSession.h, VTUtilities.h).
// An int32 result is an OSStatus or a CVReturn, 0 for success. A Boolean is an
// unsigned char, of which the rest of the register says nothing.
//
// None of them takes or gives a CMTime by value: a session does not need the
// times, and the callback does not look at those that it gets.
var (
	cfRetain                  func(cf uintptr) uintptr
	cfStringCreateWithCString func(allocator uintptr, s string, encoding uint32) uintptr
	cfNumberCreate            func(allocator uintptr, kind int, value unsafe.Pointer) uintptr
	cfDictionaryCreate        func(allocator uintptr, keys, values *uintptr, n int, keyCallbacks, valueCallbacks uintptr) uintptr

	cmVideoFormatDescriptionCreate     func(allocator uintptr, codec uint32, width, height int32, extensions uintptr, out *uintptr) int32
	cmBlockBufferCreateWithMemoryBlock func(allocator, memory uintptr, length int, blockAllocator, source uintptr, offset, n int, flags uint32, out *uintptr) int32
	cmBlockBufferReplaceDataBytes      func(src *byte, buffer uintptr, offset, n int) int32
	cmSampleBufferCreateReady          func(allocator, data, format uintptr, samples, timings int, timing uintptr, sizes int, size *int, out *uintptr) int32

	cvPixelBufferLockBaseAddress       func(buffer uintptr, flags uint64) int32
	cvPixelBufferUnlockBaseAddress     func(buffer uintptr, flags uint64) int32
	cvPixelBufferGetWidth              func(buffer uintptr) int
	cvPixelBufferGetHeight             func(buffer uintptr) int
	cvPixelBufferGetPixelFormatType    func(buffer uintptr) uint32
	cvPixelBufferGetPlaneCount         func(buffer uintptr) int
	cvPixelBufferGetBaseAddressOfPlane func(buffer uintptr, plane int) unsafe.Pointer
	cvPixelBufferGetBytesPerRowOfPlane func(buffer uintptr, plane int) int
	cvPixelBufferGetHeightOfPlane      func(buffer uintptr, plane int) int
	cvBufferGetAttachment              func(buffer, key uintptr, mode *uint32) uintptr
	cvYCbCrMatrixCodePoint             func(matrix uintptr) int32

	vtDecompressionSessionCreate              func(allocator, format, specification, attributes uintptr, callback *callbackRecord, out *uintptr) int32
	vtDecompressionSessionDecodeFrame         func(session, sample uintptr, flags uint32, frame uintptr, info *uint32) int32
	vtDecompressionSessionFinishDelayedFrames func(session uintptr) int32
	vtDecompressionSessionInvalidate          func(session uintptr)
	vtIsHardwareDecodeSupported               func(codec uint32) uint8

	// vtRegisterSupplementalVideoDecoder is nil where a system has none to
	// register: before iOS 26.2 and macOS 11.
	vtRegisterSupplementalVideoDecoder func(codec uint32)

	// The addresses of CoreFoundation's callbacks of a dictionary, and the
	// strings, CFStringRefs.
	cfTypeKeys, cfTypeValues                    uintptr
	extensionAtoms, pixelFormatType, matrixName uintptr

	// outProc is the VTDecompressionOutputCallback of every session.
	outProc uintptr
)

// callbackRecord is a VTDecompressionOutputCallbackRecord.
type callbackRecord struct{ proc, ref uintptr }

const (
	utf8            = 0x08000100 // kCFStringEncodingUTF8
	numberInt32     = 3          // kCFNumberSInt32Type
	memoryNow       = 1          // kCMBlockBufferAssureMemoryNowFlag
	asynchronously  = 1          // kVTDecodeFrame_EnableAsynchronousDecompression
	readOnly        = 1          // kCVPixelBufferLock_ReadOnly
	videoRange8     = '4'<<24 | '2'<<16 | '0'<<8 | 'v'
	fullRange8      = '4'<<24 | '2'<<16 | '0'<<8 | 'f'
	videoRange10    = 'x'<<24 | '4'<<16 | '2'<<8 | '0'
	fullRange10     = 'x'<<24 | 'f'<<16 | '2'<<8 | '0'
	unspecifiedCode = 2 // of H.273
)

var loaded struct {
	once sync.Once
	err  error
}

// load opens the frameworks and binds their functions, once.
func load() error {
	loaded.once.Do(func() { loaded.err = loadFrameworks() })
	return loaded.err
}

func loadFrameworks() (err error) {
	if err := darwin.Load(); err != nil {
		return err
	}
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
	cf, cm, cv, vt := open("CoreFoundation"), open("CoreMedia"), open("CoreVideo"), open("VideoToolbox")
	for _, f := range []struct {
		lib  uintptr
		fn   any
		name string
	}{
		{cf, &cfRetain, "CFRetain"},
		{cf, &cfStringCreateWithCString, "CFStringCreateWithCString"},
		{cf, &cfNumberCreate, "CFNumberCreate"},
		{cf, &cfDictionaryCreate, "CFDictionaryCreate"},
		{cm, &cmVideoFormatDescriptionCreate, "CMVideoFormatDescriptionCreate"},
		{cm, &cmBlockBufferCreateWithMemoryBlock, "CMBlockBufferCreateWithMemoryBlock"},
		{cm, &cmBlockBufferReplaceDataBytes, "CMBlockBufferReplaceDataBytes"},
		{cm, &cmSampleBufferCreateReady, "CMSampleBufferCreateReady"},
		{cv, &cvPixelBufferLockBaseAddress, "CVPixelBufferLockBaseAddress"},
		{cv, &cvPixelBufferUnlockBaseAddress, "CVPixelBufferUnlockBaseAddress"},
		{cv, &cvPixelBufferGetWidth, "CVPixelBufferGetWidth"},
		{cv, &cvPixelBufferGetHeight, "CVPixelBufferGetHeight"},
		{cv, &cvPixelBufferGetPixelFormatType, "CVPixelBufferGetPixelFormatType"},
		{cv, &cvPixelBufferGetPlaneCount, "CVPixelBufferGetPlaneCount"},
		{cv, &cvPixelBufferGetBaseAddressOfPlane, "CVPixelBufferGetBaseAddressOfPlane"},
		{cv, &cvPixelBufferGetBytesPerRowOfPlane, "CVPixelBufferGetBytesPerRowOfPlane"},
		{cv, &cvPixelBufferGetHeightOfPlane, "CVPixelBufferGetHeightOfPlane"},
		{cv, &cvBufferGetAttachment, "CVBufferGetAttachment"},
		{cv, &cvYCbCrMatrixCodePoint, "CVYCbCrMatrixGetIntegerCodePointForString"},
		{vt, &vtDecompressionSessionCreate, "VTDecompressionSessionCreate"},
		{vt, &vtDecompressionSessionDecodeFrame, "VTDecompressionSessionDecodeFrame"},
		{vt, &vtDecompressionSessionFinishDelayedFrames, "VTDecompressionSessionFinishDelayedFrames"},
		{vt, &vtDecompressionSessionInvalidate, "VTDecompressionSessionInvalidate"},
		{vt, &vtIsHardwareDecodeSupported, "VTIsHardwareDecodeSupported"},
	} {
		purego.RegisterLibFunc(f.fn, f.lib, f.name)
	}
	if _, err := purego.Dlsym(vt, "VTRegisterSupplementalVideoDecoderIfAvailable"); err == nil {
		purego.RegisterLibFunc(&vtRegisterSupplementalVideoDecoder, vt, "VTRegisterSupplementalVideoDecoderIfAvailable")
	}
	symbol := func(lib uintptr, name string) uintptr {
		p, err := purego.Dlsym(lib, name)
		if err != nil {
			panic(err)
		}
		return p
	}
	// The value of a global of C, whose address is not one of Go's memory; the
	// double indirection is for vet, as in package darwin.
	value := func(lib uintptr, name string) uintptr {
		p := symbol(lib, name)
		return *(*uintptr)(*(*unsafe.Pointer)(unsafe.Pointer(&p)))
	}
	cfTypeKeys, cfTypeValues = symbol(cf, "kCFTypeDictionaryKeyCallBacks"), symbol(cf, "kCFTypeDictionaryValueCallBacks")
	extensionAtoms = value(cm, "kCMFormatDescriptionExtension_SampleDescriptionExtensionAtoms")
	pixelFormatType = value(cv, "kCVPixelBufferPixelFormatTypeKey")
	matrixName = value(cv, "kCVImageBufferYCbCrMatrixKey")

	// The callback has two more arguments, the time and the duration, which are
	// CMTimes by value: 24 bytes, so that arm64 passes their addresses and
	// amd64 has them on the stack, after these and without moving any.
	outProc = purego.NewCallback(func(ref, frame uintptr, code int32, _ uint32, image uintptr) uintptr {
		sessions.Lock()
		out := sessions.all[ref]
		sessions.Unlock()
		if out == nil {
			return 0
		}
		if code != 0 || image == 0 {
			out(frame, nil, code)
			return 0
		}
		out(frame, pixelBuffer(cfRetain(image)), 0)
		return 0
	})
	return nil
}

// sessions are what to call for each session, by the number that its callback
// gets: the system holds no pointer of Go's.
var sessions struct {
	sync.Mutex
	last uintptr
	all  map[uintptr]func(n uintptr, p picture, code int32)
}

// toolbox is the system.
type toolbox struct{}

func (toolbox) hardware(codec uint32) bool {
	if load() != nil {
		return false
	}
	defer pool()()
	if vtRegisterSupplementalVideoDecoder != nil {
		vtRegisterSupplementalVideoDecoder(codec)
	}
	return vtIsHardwareDecodeSupported(codec) != 0
}

// pool opens an autorelease pool and returns what ends it, on the same thread:
// those of Go have none, and never end.
func pool() func() {
	runtime.LockOSThread()
	p := darwin.PoolPush()
	return func() {
		darwin.PoolPop(p)
		runtime.UnlockOSThread()
	}
}

// dictionary makes a CFDictionary of one value, which it keeps.
func dictionary(key, value uintptr) uintptr {
	return cfDictionaryCreate(0, &key, &value, 1, cfTypeKeys, cfTypeValues)
}

func (toolbox) open(c config, out func(uintptr, picture, int32)) (session, error) {
	if err := load(); err != nil {
		return nil, err
	}
	defer pool()()
	var owned []uintptr
	own := func(cf uintptr) uintptr {
		if cf != 0 {
			owned = append(owned, cf)
		}
		return cf
	}
	defer func() {
		for _, cf := range owned {
			darwin.CFRelease(cf)
		}
	}()
	box := own(darwin.CFDataCreate(0, &c.box[0], len(c.box)))
	name := own(cfStringCreateWithCString(0, c.atom, utf8))
	want := uint32(videoRange8)
	switch {
	case c.depth > 8 && c.fullRange:
		want = fullRange10
	case c.depth > 8:
		want = videoRange10
	case c.fullRange:
		want = fullRange8
	}
	number := own(cfNumberCreate(0, numberInt32, unsafe.Pointer(&want)))
	if box == 0 || name == 0 || number == 0 {
		return nil, errors.New("there is no memory")
	}
	atoms := own(dictionary(name, box))
	if atoms == 0 {
		return nil, errors.New("there is no memory")
	}
	extensions, attributes := own(dictionary(extensionAtoms, atoms)), own(dictionary(pixelFormatType, number))
	if extensions == 0 || attributes == 0 {
		return nil, errors.New("there is no memory")
	}
	s := &toolboxSession{}
	if code := cmVideoFormatDescriptionCreate(0, c.codec, int32(c.width), int32(c.height), extensions, &s.format); code != 0 {
		return nil, &status{"CMVideoFormatDescriptionCreate", code}
	}
	sessions.Lock()
	sessions.last++
	s.id = sessions.last
	if sessions.all == nil {
		sessions.all = map[uintptr]func(uintptr, picture, int32){}
	}
	sessions.all[s.id] = out
	sessions.Unlock()
	if code := vtDecompressionSessionCreate(0, s.format, 0, attributes, &callbackRecord{outProc, s.id}, &s.ref); code != 0 {
		s.ref = 0
		s.close()
		return nil, &status{"VTDecompressionSessionCreate", code}
	}
	return s, nil
}

// toolboxSession is a session of VideoToolbox.
type toolboxSession struct {
	ref    uintptr // the VTDecompressionSessionRef
	format uintptr // the CMVideoFormatDescriptionRef
	id     uintptr
}

func (s *toolboxSession) decode(n uintptr, data []byte) error {
	defer pool()()
	var block, sample uintptr
	if code := cmBlockBufferCreateWithMemoryBlock(0, 0, len(data), 0, 0, 0, len(data), memoryNow, &block); code != 0 {
		return &status{"CMBlockBufferCreateWithMemoryBlock", code}
	}
	defer darwin.CFRelease(block)
	if code := cmBlockBufferReplaceDataBytes(&data[0], block, 0, len(data)); code != 0 {
		return &status{"CMBlockBufferReplaceDataBytes", code}
	}
	size := len(data)
	if code := cmSampleBufferCreateReady(0, block, s.format, 1, 0, 0, 1, &size, &sample); code != 0 {
		return &status{"CMSampleBufferCreateReady", code}
	}
	defer darwin.CFRelease(sample)
	if code := vtDecompressionSessionDecodeFrame(s.ref, sample, asynchronously, n, nil); code != 0 {
		return &status{"VTDecompressionSessionDecodeFrame", code}
	}
	return nil
}

func (s *toolboxSession) flush() { vtDecompressionSessionFinishDelayedFrames(s.ref) }

func (s *toolboxSession) close() {
	defer pool()()
	if s.ref != 0 {
		vtDecompressionSessionInvalidate(s.ref)
		darwin.CFRelease(s.ref)
	}
	darwin.CFRelease(s.format)
	sessions.Lock()
	delete(sessions.all, s.id)
	sessions.Unlock()
}

// pixelBuffer is a CVPixelBufferRef that is held.
type pixelBuffer uintptr

func (b pixelBuffer) release() { darwin.CFRelease(uintptr(b)) }

func (b pixelBuffer) copy(m *media.Frame, memory *planes.Pool) error {
	defer pool()()
	ref := uintptr(b)
	r := planes.Raw{Depth: 8}
	switch kind := cvPixelBufferGetPixelFormatType(ref); kind {
	case videoRange8, videoRange10, fullRange8, fullRange10:
		if kind == videoRange10 || kind == fullRange10 {
			r.Depth = 10
		}
		m.FullRange = kind == fullRange8 || kind == fullRange10
	default:
		return fmt.Errorf("a picture whose pixels are %q", []byte{byte(kind >> 24), byte(kind >> 16), byte(kind >> 8), byte(kind)})
	}
	// The matrix of the picture, if it says one. The reference is the buffer's.
	if name := cvBufferGetAttachment(ref, matrixName, nil); name != 0 {
		if code := cvYCbCrMatrixCodePoint(name); code != unspecifiedCode {
			m.Matrix = nal.MatrixOf(int(code))
		}
	}
	m.Width, m.Height = min(m.Width, cvPixelBufferGetWidth(ref)), min(m.Height, cvPixelBufferGetHeight(ref))
	if code := cvPixelBufferLockBaseAddress(ref, readOnly); code != 0 {
		return &status{"CVPixelBufferLockBaseAddress", code}
	}
	defer cvPixelBufferUnlockBaseAddress(ref, readOnly)
	plane := func(i int) ([]byte, int) {
		base, stride := cvPixelBufferGetBaseAddressOfPlane(ref, i), cvPixelBufferGetBytesPerRowOfPlane(ref, i)
		n := stride * cvPixelBufferGetHeightOfPlane(ref, i)
		if base == nil || n <= 0 {
			return nil, 0
		}
		return unsafe.Slice((*byte)(base), n), stride
	}
	if cvPixelBufferGetPlaneCount(ref) == 2 {
		r.Y, r.YStride = plane(0)
		r.U, r.UStride = plane(1)
	}
	if !r.Copy(m, memory) {
		return errors.New("a picture whose planes are too small")
	}
	return nil
}
