//go:build darwin && !ios

package coreaudio

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/darwin/privacy"
)

// The functions of CoreAudio.framework (AudioHardware.h), which only a Mac has.
var (
	audioObjectGetPropertyDataSize    func(object uint32, address *propertyAddress, qualifierSize uint32, qualifier unsafe.Pointer, size *uint32) int32
	audioObjectGetPropertyData        func(object uint32, address *propertyAddress, qualifierSize uint32, qualifier unsafe.Pointer, size *uint32, data unsafe.Pointer) int32
	audioObjectSetPropertyData        func(object uint32, address *propertyAddress, qualifierSize uint32, qualifier unsafe.Pointer, size uint32, data unsafe.Pointer) int32
	audioObjectAddPropertyListener    func(object uint32, address *propertyAddress, listener, data uintptr) int32
	audioObjectRemovePropertyListener func(object uint32, address *propertyAddress, listener, data uintptr) int32
)

func loadSystem() {
	hal := open("/System/Library/Frameworks/CoreAudio.framework/CoreAudio")
	bind([]function{
		{hal, &audioObjectGetPropertyDataSize, "AudioObjectGetPropertyDataSize"},
		{hal, &audioObjectGetPropertyData, "AudioObjectGetPropertyData"},
		{hal, &audioObjectSetPropertyData, "AudioObjectSetPropertyData"},
		{hal, &audioObjectAddPropertyListener, "AudioObjectAddPropertyListener"},
		{hal, &audioObjectRemovePropertyListener, "AudioObjectRemovePropertyListener"},
	})
	// Since 10.6 the HAL tells of the changes on the main run loop, which a
	// program may not run; with NULL it has a thread for it
	// (AudioHardwareDeprecated.h). cubeb does the same.
	var none uintptr
	if st := setProperty(systemObject, 'r'<<24|'n'<<16|'l'<<8|'p', scopeGlobal, unsafe.Pointer(&none), 8); st != 0 {
		notifyErr = status("kAudioHardwarePropertyRunLoop", st)
	}
}

// notifyErr is why the changes may not be told, for the tests' log.
var notifyErr error

// Open returns the driver of the system's audio. macOS takes the app's name
// from its bundle, so app and appID tell nothing here. The error wraps
// [device.ErrNoDevice].
func Open(app, appID string) (*Driver, error) {
	if err := load(); err != nil {
		return nil, fmt.Errorf("%w: CoreAudio: %w", device.ErrNoDevice, err)
	}
	return newDriver(mac{}), nil
}

// ---- The HAL's objects (AudioHardware.h, AudioHardwareBase.h) ----

// propertyAddress is an AudioObjectPropertyAddress.
type propertyAddress struct{ selector, scope, element uint32 }

const (
	systemObject = 1 // kAudioObjectSystemObject

	scopeGlobal  = 'g'<<24 | 'l'<<16 | 'o'<<8 | 'b'
	scopeInput   = 'i'<<24 | 'n'<<16 | 'p'<<8 | 't'
	scopeOutput  = 'o'<<24 | 'u'<<16 | 't'<<8 | 'p'
	scopeAny     = '*'<<24 | '*'<<16 | '*'<<8 | '*'
	elementMain  = 0
	elementAny   = 0xFFFFFFFF
	propDevices  = 'd'<<24 | 'e'<<16 | 'v'<<8 | '#' // kAudioHardwarePropertyDevices
	propDefIn    = 'd'<<24 | 'I'<<16 | 'n'<<8 | ' ' // …DefaultInputDevice
	propDefOut   = 'd'<<24 | 'O'<<16 | 'u'<<8 | 't' // …DefaultOutputDevice
	propFromUID  = 'u'<<24 | 'i'<<16 | 'd'<<8 | 'd' // …TranslateUIDToDevice
	propRestart  = 's'<<24 | 'r'<<16 | 's'<<8 | 't' // …ServiceRestarted
	propUID      = 'u'<<24 | 'i'<<16 | 'd'<<8 | ' ' // kAudioDevicePropertyDeviceUID
	propName     = 'l'<<24 | 'n'<<16 | 'a'<<8 | 'm' // kAudioObjectPropertyName
	propAlive    = 'l'<<24 | 'i'<<16 | 'v'<<8 | 'n' // …DeviceIsAlive
	propRate     = 'n'<<24 | 's'<<16 | 'r'<<8 | 't' // …NominalSampleRate
	propLatency  = 'l'<<24 | 't'<<16 | 'n'<<8 | 'c' // …Latency, a stream's too
	propSafety   = 's'<<24 | 'a'<<16 | 'f'<<8 | 't' // …SafetyOffset
	propStreams  = 's'<<24 | 't'<<16 | 'm'<<8 | '#' // …Streams
	propConfig   = 's'<<24 | 'l'<<16 | 'a'<<8 | 'y' // …StreamConfiguration
	propBuffer   = 'f'<<24 | 's'<<16 | 'i'<<8 | 'z' // …BufferFrameSize
	propRange    = 'f'<<24 | 's'<<16 | 'z'<<8 | '#' // …BufferFrameSizeRange
	propStereo   = 'd'<<24 | 'c'<<16 | 'h'<<8 | '2' // …PreferredChannelsForStereo
	propSpeakers = 's'<<24 | 'r'<<16 | 'n'<<8 | 'd' // …PreferredChannelLayout
)

func getProperty(object, selector, scope uint32, data unsafe.Pointer, size uint32) int32 {
	return audioObjectGetPropertyData(object, &propertyAddress{selector, scope, elementMain}, 0, nil, &size, data)
}

func setProperty(object, selector, scope uint32, data unsafe.Pointer, size uint32) int32 {
	return audioObjectSetPropertyData(object, &propertyAddress{selector, scope, elementMain}, 0, nil, size, data)
}

func getU32(object, selector, scope uint32) (v uint32, st int32) {
	st = getProperty(object, selector, scope, unsafe.Pointer(&v), 4)
	return v, st
}

// getBytes returns a property of any size. The memory is aligned to 8.
func getBytes(object, selector, scope uint32) ([]byte, int32) {
	address := propertyAddress{selector, scope, elementMain}
	var size uint32
	if st := audioObjectGetPropertyDataSize(object, &address, 0, nil, &size); st != 0 || size == 0 {
		return nil, st
	}
	b := make([]uint64, (size+7)/8)
	if st := audioObjectGetPropertyData(object, &address, 0, nil, &size, unsafe.Pointer(&b[0])); st != 0 {
		return nil, st
	}
	return unsafe.Slice((*byte)(unsafe.Pointer(&b[0])), min(int(size), 8*len(b))), 0
}

func getU32s(object, selector, scope uint32) ([]uint32, int32) {
	b, st := getBytes(object, selector, scope)
	v := make([]uint32, len(b)/4)
	for i := range v {
		v[i] = binary.NativeEndian.Uint32(b[4*i:])
	}
	return v, st
}

// getString returns a property that is a CFString, which the caller owns.
func getString(object, selector uint32) (string, int32) {
	var s uintptr
	if st := getProperty(object, selector, scopeGlobal, unsafe.Pointer(&s), 8); st != 0 || s == 0 {
		return "", st
	}
	defer darwin.CFRelease(s)
	return goString(darwin.ID(s)), 0
}

// mac is the system of this Mac.
type mac struct{ toolbox }

func (mac) held() bool     { return false }
func (mac) yields() uint64 { return 0 }
func (mac) wanted()        {}

func (mac) open(cfg unitConfig) (unit, error) {
	u, err := newHAL(cfg)
	if err != nil {
		return nil, err
	}
	if err := u.initialize(); err != nil {
		u.close()
		return nil, err
	}
	return u, nil
}

func (mac) askMicrophone() error {
	err := privacy.Microphone.Ask()
	if r, ok := errors.AsType[*privacy.Refusal](err); ok {
		return fmt.Errorf("%w: %w", device.ErrPermission, r)
	}
	return err
}

func (mac) devices() ([]uint32, error) {
	ids, st := getU32s(systemObject, propDevices, scopeGlobal)
	return ids, status("kAudioHardwarePropertyDevices", st)
}

func (mac) find(uid string) uint32 {
	s := uintptr(darwin.NSString(uid)) // an NSString is a CFString
	if s == 0 {
		return 0
	}
	defer darwin.CFRelease(s)
	var id uint32
	size := uint32(4)
	if audioObjectGetPropertyData(systemObject, &propertyAddress{propFromUID, scopeGlobal, elementMain}, 8, unsafe.Pointer(&s), &size, unsafe.Pointer(&id)) != 0 {
		return 0
	}
	return id
}

func (mac) byDefault(input bool) uint32 {
	selector := uint32(propDefOut)
	if input {
		selector = propDefIn
	}
	id, _ := getU32(systemObject, selector, scopeGlobal)
	return id
}

func (mac) describe(id uint32, input bool) (h hardware, err error) {
	scope := uint32(scopeOutput)
	if input {
		scope = scopeInput
	}
	h = hardware{id: id, stereo: [2]int{0, 1}}
	var st int32
	if h.uid, st = getString(id, propUID); st != 0 {
		return h, status("kAudioDevicePropertyDeviceUID", st)
	}
	if h.name, _ = getString(id, propName); h.name == "" {
		h.name = h.uid
	}
	alive, st := getU32(id, propAlive, scopeGlobal)
	if st != 0 {
		return h, status("kAudioDevicePropertyDeviceIsAlive", st)
	}
	h.alive = alive != 0
	config, st := getBytes(id, propConfig, scope)
	if st != 0 {
		return h, status("kAudioDevicePropertyStreamConfiguration", st)
	}
	if h.channels = countChannels(config); h.channels == 0 {
		return h, nil // not for this direction
	}
	var rate float64
	if st := getProperty(id, propRate, scopeGlobal, unsafe.Pointer(&rate), 8); st != 0 {
		return h, status("kAudioDevicePropertyNominalSampleRate", st)
	}
	if h.rate = int(math.Round(rate)); h.rate <= 0 {
		return h, fmt.Errorf("%q has a rate of %v Hz", h.name, rate)
	}
	// Without the rest a stream works, with a latency that is less exact.
	if h.buffer, _ = getU32(id, propBuffer, scopeGlobal); h.buffer == 0 {
		h.buffer = 512 // the default one
	}
	var limits [2]float64 // an AudioValueRange
	if getProperty(id, propRange, scopeGlobal, unsafe.Pointer(&limits), 16) == 0 {
		h.bufferMin, h.bufferMax = uint32(limits[0]), uint32(limits[1])
	}
	h.safety, _ = getU32(id, propSafety, scope)
	h.latency, _ = getU32(id, propLatency, scope)
	if streams, _ := getU32s(id, propStreams, scope); len(streams) > 0 {
		l, _ := getU32(streams[0], propLatency, scopeGlobal)
		h.latency += l
	}
	if v, _ := getU32s(id, propStereo, scope); len(v) == 2 && v[0] > 0 && v[1] > 0 {
		h.stereo = [2]int{int(v[0]) - 1, int(v[1]) - 1}
	}
	if b, _ := getBytes(id, propSpeakers, scope); b != nil {
		h.speakers = parseLayout(b)
	}
	return h, nil
}

func (mac) setBuffer(id, frames uint32) uint32 {
	setProperty(id, propBuffer, scopeGlobal, unsafe.Pointer(&frames), 4)
	if got, st := getU32(id, propBuffer, scopeGlobal); st == 0 && got > 0 {
		return got
	}
	return frames
}

// The listeners share one callback, which purego never frees. Their number
// goes as its data.
var listeners struct {
	sync.Mutex
	last  uintptr
	calls map[uintptr]func()
}

// heard is an AudioObjectPropertyListenerProc (AudioHardware.h). It runs on a
// thread of the HAL's.
func heard() uintptr {
	heardProc.once.Do(makeHeard)
	return heardProc.p
}

var heardProc struct {
	once sync.Once
	p    uintptr
}

func makeHeard() {
	heardProc.p = purego.NewCallback(func(object, n uint32, addresses, data uintptr) uintptr {
		listeners.Lock()
		changed := listeners.calls[data]
		listeners.Unlock()
		if changed != nil {
			changed()
		}
		return 0
	})
}

func (mac) listen(object uint32, changed func()) (stop func()) {
	addresses := []propertyAddress{
		{propAlive, scopeGlobal, elementMain},
		{propRate, scopeGlobal, elementMain},
		{propBuffer, scopeGlobal, elementMain},
		{propStreams, scopeAny, elementMain},
		{propConfig, scopeAny, elementMain},
		{propStereo, scopeAny, elementMain},
		{propSpeakers, scopeAny, elementMain},
		{propLatency, scopeAny, elementMain},
		{propSafety, scopeAny, elementMain},
	}
	if object == 0 {
		object = systemObject
		addresses = []propertyAddress{
			{propDevices, scopeGlobal, elementMain},
			{propDefIn, scopeGlobal, elementMain},
			{propDefOut, scopeGlobal, elementMain},
			{propRestart, scopeGlobal, elementMain},
		}
	}
	listeners.Lock()
	listeners.last++
	n := listeners.last
	if listeners.calls == nil {
		listeners.calls = map[uintptr]func(){}
	}
	listeners.calls[n] = changed
	listeners.Unlock()
	proc := heard()
	for i := range addresses {
		audioObjectAddPropertyListener(object, &addresses[i], proc, n)
	}
	return func() {
		for i := range addresses {
			audioObjectRemovePropertyListener(object, &addresses[i], proc, n)
		}
		listeners.Lock()
		delete(listeners.calls, n)
		listeners.Unlock()
	}
}
