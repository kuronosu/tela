package audiotoolbox

import (
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/video/aac"
)

// Sound makes the decoder of a track, for aac.SetSystem.
func Sound(p aac.Params) (aac.Codec, error) {
	if err := load(); err != nil {
		return nil, err
	}
	return open(mac{}, p)
}

// The functions, checked with AudioConverter.h and AudioFormat.h of the SDKs of macOS
// 13.3 and 15.5. The references are uintptrs. An int32 result is an OSStatus, 0 for
// success. None has more than 6 arguments: all go in registers on arm64 and amd64.
var (
	converterNew         func(from, to *streamFormat, converter *uintptr) int32
	converterDispose     func(converter uintptr) int32
	converterReset       func(converter uintptr) int32
	converterSetProperty func(converter uintptr, id, size uint32, data unsafe.Pointer) int32
	converterFill        func(converter, proc, data uintptr, packets *uint32, out *bufferList, descriptions unsafe.Pointer) int32
	formatGetProperty    func(id, specifierSize uint32, specifier unsafe.Pointer, size *uint32, data unsafe.Pointer) int32

	// proc is the AudioConverterComplexInputDataProc of every converter: a function that
	// C calls is never freed.
	proc uintptr
)

var loaded struct {
	once sync.Once
	err  error
}

// load opens the framework and binds its functions, once.
func load() error {
	loaded.once.Do(func() { loaded.err = bind() })
	return loaded.err
}

func bind() (err error) {
	defer func() { // purego panics when a symbol is missing
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	lib, err := purego.Dlopen("/System/Library/Frameworks/AudioToolbox.framework/AudioToolbox", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return err
	}
	for _, f := range []struct {
		fn   any
		name string
	}{
		{&converterNew, "AudioConverterNew"},
		{&converterDispose, "AudioConverterDispose"},
		{&converterReset, "AudioConverterReset"},
		{&converterSetProperty, "AudioConverterSetProperty"},
		{&converterFill, "AudioConverterFillComplexBuffer"},
		{&formatGetProperty, "AudioFormatGetProperty"},
	} {
		purego.RegisterLibFunc(f.fn, lib, f.name)
	}
	proc = purego.NewCallback(func(_ uintptr, packets *uint32, list *bufferList, descriptions *uintptr, id uintptr) uintptr {
		packet, description, code := input(id)
		if packet == nil {
			*packets, list.bytes = 0, 0
			return uintptr(code)
		}
		// The converter keeps both reachable, and Go does not move them.
		*packets = 1
		list.buffers, list.channels = 1, 0
		list.bytes, list.data = uint32(len(packet)), uintptr(unsafe.Pointer(&packet[0]))
		if descriptions != nil {
			*descriptions = uintptr(unsafe.Pointer(description))
		}
		return 0
	})
	return nil
}

// mac is this Mac. Its converter may be in another process, and a signal of Go's may break
// it for good, as it did on an iPhone with the codes '!con' and '!tim', which no header
// has: every call to it is within darwin.WithoutSignals.
type mac struct{}

func (m mac) formats(kind uint32, cookie []byte) (list []streamFormat) {
	darwin.WithoutSignals(func() { list = m.list(kind, cookie) })
	return list
}

func (mac) list(kind uint32, cookie []byte) (list []streamFormat) {
	info := formatInfo{format: streamFormat{format: kind}, cookie: unsafe.Pointer(&cookie[0]), size: uint32(len(cookie))}
	var items [8]formatItem
	size := uint32(unsafe.Sizeof(items))
	if formatGetProperty(fourCC("flst"), uint32(unsafe.Sizeof(info)), unsafe.Pointer(&info), &size, unsafe.Pointer(&items)) == 0 {
		for _, i := range items[:min(int(size)/int(unsafe.Sizeof(items[0])), len(items))] {
			list = append(list, i.format)
		}
	}
	f := streamFormat{format: kind}
	size = uint32(unsafe.Sizeof(f))
	if formatGetProperty(fourCC("fmti"), uint32(len(cookie)), unsafe.Pointer(&cookie[0]), &size, unsafe.Pointer(&f)) == 0 {
		list = append(list, f)
	}
	return list
}

func (m mac) open(from, to streamFormat, cookie []byte, layout uint32) (ref uintptr, err error) {
	darwin.WithoutSignals(func() { ref, err = m.create(from, to, cookie, layout) })
	return ref, err
}

func (mac) create(from, to streamFormat, cookie []byte, layout uint32) (ref uintptr, err error) {
	if code := converterNew(&from, &to, &ref); code != 0 {
		return 0, &status{"AudioConverterNew", code}
	}
	if code := converterSetProperty(ref, fourCC("dmgc"), uint32(len(cookie)), unsafe.Pointer(&cookie[0])); code != 0 {
		converterDispose(ref)
		return 0, &status{"the parameters", code}
	}
	// Else some give HE-AAC without the delay of its decoder, 962 frames too soon (macOS
	// 15) and others with it (iOS 27): kConverterPrimeMethod_None is with it, as the
	// other systems. It goes on without the property.
	method := uint32(2)
	converterSetProperty(ref, fourCC("prmm"), 4, unsafe.Pointer(&method))
	if layout != 0 {
		l := channelLayout{tag: layout}
		if code := converterSetProperty(ref, fourCC("ocl "), uint32(unsafe.Sizeof(l)), unsafe.Pointer(&l)); code != 0 {
			converterDispose(ref)
			return 0, &status{"the order of the channels", code}
		}
	}
	return ref, nil
}

func (mac) fill(ref, id uintptr, out []float32, channels int) (frames int, code int32) {
	n := uint32(len(out) / channels)
	list := bufferList{buffers: 1, channels: uint32(channels), bytes: uint32(4 * len(out)), data: uintptr(unsafe.Pointer(&out[0]))}
	darwin.WithoutSignals(func() { code = converterFill(ref, proc, id, &n, &list, nil) })
	runtime.KeepAlive(out)
	return int(n), code
}

func (mac) reset(ref uintptr)   { darwin.WithoutSignals(func() { converterReset(ref) }) }
func (mac) dispose(ref uintptr) { darwin.WithoutSignals(func() { converterDispose(ref) }) }
