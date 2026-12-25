package videotoolbox

import (
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/sysdec"
)

// Video returns the decoders of macOS. It loads nothing.
func Video() media.Platform { return driver(mac{}).Platform() }

// The functions, checked with the headers of the SDKs of macOS 13.3 and 15.5
// (VTDecompressionSession.h, CMFormatDescription.h, CMBlockBuffer.h, CMSampleBuffer.h,
// CFBase.h). The references are uintptrs. An int32 result is an OSStatus, 0 for success.
// A Boolean is an unsigned char, of which the rest of the register says nothing.
//
// Those with more arguments than registers (6 on amd64, 8 on arm64) have there the
// address of the result and, on amd64, a size_t and 32 bits of flags, for each of which
// amd64 has 8 bytes. None takes a CMTime by value: a session does not need the times.
var (
	cfRetain func(cf uintptr) uintptr

	formatCreate         func(allocator uintptr, codec uint32, width, height int32, extensions uintptr, out *uintptr) int32
	formatCreateFromH264 func(allocator uintptr, count int, sets **byte, sizes *int, lengthSize int32, out *uintptr) int32
	formatCreateFromHEVC func(allocator uintptr, count int, sets **byte, sizes *int, lengthSize int32, extensions uintptr, out *uintptr) int32
	blockBufferCreate    func(allocator, memory uintptr, length int, blockAllocator, source uintptr, offset, n int, flags uint32, out *uintptr) int32
	blockBufferReplace   func(src *byte, buffer uintptr, offset, n int) int32
	sampleBufferCreate   func(allocator, data, format uintptr, samples, timings int, timing uintptr, sizes int, size *int, out *uintptr) int32

	sessionCreate     func(allocator, format, specification, attributes uintptr, callback *callbackRecord, out *uintptr) int32
	sessionDecode     func(session, sample uintptr, flags uint32, frame uintptr, info *uint32) int32
	sessionFinish     func(session uintptr) int32
	sessionAccepts    func(session, format uintptr) uint8
	sessionInvalidate func(session uintptr)

	// Those that an older macOS lacks, nil there: since 11.0 and 10.13 (VTUtilities.h,
	// VTDecompressionSession.h). The second returns a Boolean.
	registerDecoder   func(codec uint32)
	hardwareSupported func(codec uint32) uint8

	extensionAtoms, fullRange, pixelFormat darwin.ID // CFStringRefs

	// output is the VTDecompressionOutputCallback of every session: a function that C
	// calls is never freed.
	output uintptr
)

// callbackRecord is a VTDecompressionOutputCallbackRecord, which the session copies.
type callbackRecord struct{ proc, ref uintptr }

const (
	memoryNow      = 1 // kCMBlockBufferAssureMemoryNowFlag
	asynchronously = 1 // kVTDecodeFrame_EnableAsynchronousDecompression
)

// kinds are the kCMVideoCodecType_… of the codecs, and the names of their boxes.
var kinds = map[media.Codec]struct {
	code uint32
	box  string
}{
	media.H264: {'a'<<24 | 'v'<<16 | 'c'<<8 | '1', "avcC"},
	media.HEVC: {'h'<<24 | 'v'<<16 | 'c'<<8 | '1', "hvcC"},
	media.VP9:  {'v'<<24 | 'p'<<16 | '0'<<8 | '9', "vpcC"},
	media.AV1:  {'a'<<24 | 'v'<<16 | '0'<<8 | '1', "av1C"},
}

var loaded struct {
	once sync.Once
	err  error
}

// load opens the frameworks and binds their functions, once.
func load() error {
	loaded.once.Do(func() {
		if loaded.err = darwin.Load(); loaded.err == nil {
			loaded.err = darwin.LoadPixelBuffer()
		}
		if loaded.err == nil {
			loaded.err = bind()
		}
	})
	return loaded.err
}

func bind() (err error) {
	defer func() { // purego panics when a symbol is missing
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	framework := func(name string) uintptr {
		lib, err := purego.Dlopen("/System/Library/Frameworks/"+name+".framework/"+name, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			panic(err)
		}
		return lib
	}
	cf, cm, cv, vt := framework("CoreFoundation"), framework("CoreMedia"), framework("CoreVideo"), framework("VideoToolbox")
	for _, f := range []struct {
		lib  uintptr
		fn   any
		name string
	}{
		{cf, &cfRetain, "CFRetain"},
		{cm, &formatCreate, "CMVideoFormatDescriptionCreate"},
		{cm, &formatCreateFromH264, "CMVideoFormatDescriptionCreateFromH264ParameterSets"},
		{cm, &formatCreateFromHEVC, "CMVideoFormatDescriptionCreateFromHEVCParameterSets"},
		{cm, &blockBufferCreate, "CMBlockBufferCreateWithMemoryBlock"},
		{cm, &blockBufferReplace, "CMBlockBufferReplaceDataBytes"},
		{cm, &sampleBufferCreate, "CMSampleBufferCreateReady"},
		{vt, &sessionCreate, "VTDecompressionSessionCreate"},
		{vt, &sessionDecode, "VTDecompressionSessionDecodeFrame"},
		{vt, &sessionFinish, "VTDecompressionSessionFinishDelayedFrames"},
		{vt, &sessionAccepts, "VTDecompressionSessionCanAcceptFormatDescription"},
		{vt, &sessionInvalidate, "VTDecompressionSessionInvalidate"},
	} {
		purego.RegisterLibFunc(f.fn, f.lib, f.name)
	}
	for _, f := range []struct {
		fn   any
		name string
	}{
		{&registerDecoder, "VTRegisterSupplementalVideoDecoderIfAvailable"},
		{&hardwareSupported, "VTIsHardwareDecodeSupported"},
	} {
		if p, err := purego.Dlsym(vt, f.name); err == nil {
			purego.RegisterFunc(f.fn, p)
		}
	}
	constant := func(lib uintptr, name string) darwin.ID {
		p, err := purego.Dlsym(lib, name)
		if err != nil {
			panic(err)
		}
		// The double indirection keeps vet's unsafeptr check quiet.
		return darwin.ID(*(*uintptr)(*(*unsafe.Pointer)(unsafe.Pointer(&p))))
	}
	extensionAtoms = constant(cm, "kCMFormatDescriptionExtension_SampleDescriptionExtensionAtoms")
	fullRange = constant(cm, "kCMFormatDescriptionExtension_FullRangeVideo")
	pixelFormat = constant(cv, "kCVPixelBufferPixelFormatTypeKey")
	// The callback has two more arguments, the time and the duration, which are CMTimes
	// by value. They are of 24 bytes, so arm64 passes their addresses and amd64 has them
	// on the stack, after these and without moving any.
	output = purego.NewCallback(func(id, n uintptr, code int32, flags uint32, image uintptr) uintptr {
		if trace != nil {
			trace(id, n, code, flags, image)
		}
		came(id, n, ref(image), code)
		return 0
	})
	return nil
}

// mac is this Mac.
type mac struct{}

func (mac) register() (bool, error) {
	if err := load(); err != nil || registerDecoder == nil {
		return false, err
	}
	defer darwin.Pool()()
	registerDecoder(kinds[media.VP9].code)
	registerDecoder(kinds[media.AV1].code)
	return true, nil
}

func (mac) hardware(c media.Codec) bool {
	return hardwareSupported != nil && hardwareSupported(kinds[c].code) != 0
}

func (mac) describe(s sysdec.Stream) (ref, error) {
	if err := load(); err != nil {
		return 0, err
	}
	defer darwin.Pool()()
	var format uintptr
	if s.Box != nil {
		kind := kinds[s.Codec]
		box := darwin.NSData(s.Box)
		defer darwin.Release(box)
		atoms, extensions := darwin.NewDictionary(), darwin.NewDictionary()
		darwin.DictionarySet(atoms, darwin.AutoString(kind.box), box)
		darwin.DictionarySet(extensions, extensionAtoms, atoms)
		// Without it the pictures are of the limited range, which macOS would convert.
		darwin.DictionarySet(extensions, fullRange, darwin.NSBool(s.FullRange))
		if code := formatCreate(0, kind.code, int32(s.Width), int32(s.Height), uintptr(extensions), &format); code != 0 {
			return 0, &status{"CMVideoFormatDescriptionCreate", code}
		}
		return ref(format), nil
	}
	sets, sizes := make([]*byte, len(s.Sets)), make([]int, len(s.Sets))
	for i, set := range s.Sets {
		sets[i], sizes[i] = &set[0], len(set)
	}
	if s.Codec == media.HEVC {
		if code := formatCreateFromHEVC(0, len(sets), &sets[0], &sizes[0], int32(s.LengthSize), 0, &format); code != 0 {
			return 0, &status{"CMVideoFormatDescriptionCreateFromHEVCParameterSets", code}
		}
	} else if code := formatCreateFromH264(0, len(sets), &sets[0], &sizes[0], int32(s.LengthSize), &format); code != 0 {
		return 0, &status{"CMVideoFormatDescriptionCreateFromH264ParameterSets", code}
	}
	return ref(format), nil
}

func (mac) open(format ref, pixels uint32, id uintptr) (ref, error) {
	defer darwin.Pool()()
	attributes := darwin.NewDictionary()
	darwin.DictionarySet(attributes, pixelFormat, darwin.NSNumberInt(int(pixels)))
	var session uintptr
	if code := sessionCreate(0, uintptr(format), 0, uintptr(attributes), &callbackRecord{output, id}, &session); code != 0 {
		return 0, &status{"VTDecompressionSessionCreate", code}
	}
	return ref(session), nil
}

func (mac) accepts(session, format ref) bool {
	return sessionAccepts(uintptr(session), uintptr(format)) != 0
}

func (mac) decode(session, format ref, n uintptr, data []byte) error {
	if len(data) == 0 {
		return errors.New("an empty packet")
	}
	defer darwin.Pool()()
	var block, sample uintptr
	size := len(data)
	if code := blockBufferCreate(0, 0, size, 0, 0, 0, size, memoryNow, &block); code != 0 {
		return &status{"CMBlockBufferCreateWithMemoryBlock", code}
	}
	defer darwin.CFRelease(block)
	if code := blockBufferReplace(&data[0], block, 0, size); code != 0 {
		return &status{"CMBlockBufferReplaceDataBytes", code}
	}
	if code := sampleBufferCreate(0, block, uintptr(format), 1, 0, 0, 1, &size, &sample); code != 0 {
		return &status{"CMSampleBufferCreateReady", code}
	}
	defer darwin.CFRelease(sample)
	if code := sessionDecode(uintptr(session), sample, asynchronously, n, nil); code != 0 {
		return &status{"VTDecompressionSessionDecodeFrame", code}
	}
	return nil
}

func (mac) finish(session ref) { sessionFinish(uintptr(session)) }

func (mac) invalidate(session ref) {
	defer darwin.Pool()()
	sessionInvalidate(uintptr(session))
}

func (mac) read(picture ref, f func(pixels) error) error {
	defer darwin.Pool()()
	b := darwin.PixelBuffer(picture)
	if err := b.Lock(); err != nil {
		return err
	}
	defer b.Unlock()
	p := pixels{format: b.Format()}
	p.width, p.height = b.Size()
	p.planes, p.stride = b.Planes()
	return f(p)
}

func (mac) hold(r ref)    { cfRetain(uintptr(r)) }
func (mac) release(r ref) { darwin.CFRelease(uintptr(r)) }
