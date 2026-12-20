//go:build darwin

package coreaudio

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/darwin"
)

// The functions of CoreAudio.framework (AudioHardware.h), AudioToolbox.framework
// (AUComponent.h, AudioComponent.h, AudioOutputUnit.h, AudioConverter.h) and
// libSystem (dispatch/semaphore.h, dispatch/time.h, mach/mach_time.h,
// libproc.h). An int32 result is an OSStatus, 0 for success.
var (
	audioObjectGetPropertyDataSize    func(object uint32, address *propertyAddress, qualifierSize uint32, qualifier unsafe.Pointer, size *uint32) int32
	audioObjectGetPropertyData        func(object uint32, address *propertyAddress, qualifierSize uint32, qualifier unsafe.Pointer, size *uint32, data unsafe.Pointer) int32
	audioObjectSetPropertyData        func(object uint32, address *propertyAddress, qualifierSize uint32, qualifier unsafe.Pointer, size uint32, data unsafe.Pointer) int32
	audioObjectAddPropertyListener    func(object uint32, address *propertyAddress, listener, data uintptr) int32
	audioObjectRemovePropertyListener func(object uint32, address *propertyAddress, listener, data uintptr) int32

	audioComponentFindNext        func(component uintptr, desc *componentDescription) uintptr
	audioComponentInstanceNew     func(component uintptr, unit *uintptr) int32
	audioComponentInstanceDispose func(unit uintptr) int32
	audioUnitInitialize           func(unit uintptr) int32
	audioUnitUninitialize         func(unit uintptr) int32
	audioUnitSetProperty          func(unit uintptr, id, scope, element uint32, data unsafe.Pointer, size uint32) int32
	audioUnitGetProperty          func(unit uintptr, id, scope, element uint32, data unsafe.Pointer, size *uint32) int32
	audioOutputUnitStart          func(unit uintptr) int32
	audioOutputUnitStop           func(unit uintptr) int32

	audioConverterNew               func(from, to *streamFormat, converter *uintptr) int32
	audioConverterDispose           func(converter uintptr) int32
	audioConverterReset             func(converter uintptr) int32
	audioConverterFillComplexBuffer func(converter, proc, data uintptr, packets *uint32, out *bufferList, descriptions unsafe.Pointer) int32

	dispatchSemaphoreCreate func(value int) uintptr
	dispatchSemaphoreWait   func(sem uintptr, timeout uint64) int
	dispatchSemaphoreSignal func(sem uintptr) int
	dispatchRelease         func(object uintptr)
	dispatchTime            func(when uint64, delta int64) uint64
	machAbsoluteTime        func() uint64
	machTimebaseInfo        func(info *[2]uint32) int32
	procPidPath             func(pid int32, buf *byte, size uint32) int32

	// The addresses that the procs call.
	audioUnitRenderAddr, signalAddr uintptr
	// The process that TCC holds responsible for another one. It is private,
	// of libquarantine in libSystem: nil where it is not.
	responsiblePid func(pid int32) int32

	ticks [2]uint32 // numer and denom of mach_timebase_info
)

// load loads the frameworks and the functions of this file, once (see
// privacy_darwin.go for why it is not a sync.OnceValue variable).
func load() error {
	loaded.once.Do(func() { loaded.err = loadFrameworks() })
	return loaded.err
}

var loaded struct {
	once sync.Once
	err  error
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
	open := func(path string) uintptr {
		lib, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			panic(err)
		}
		return lib
	}
	address := func(lib uintptr, name string) uintptr {
		p, err := purego.Dlsym(lib, name)
		if err != nil {
			panic(err)
		}
		return p
	}
	hal := open("/System/Library/Frameworks/CoreAudio.framework/CoreAudio")
	toolbox := open("/System/Library/Frameworks/AudioToolbox.framework/AudioToolbox")
	system := open("/usr/lib/libSystem.B.dylib")
	for _, f := range []struct {
		lib  uintptr
		fn   any
		name string
	}{
		{hal, &audioObjectGetPropertyDataSize, "AudioObjectGetPropertyDataSize"},
		{hal, &audioObjectGetPropertyData, "AudioObjectGetPropertyData"},
		{hal, &audioObjectSetPropertyData, "AudioObjectSetPropertyData"},
		{hal, &audioObjectAddPropertyListener, "AudioObjectAddPropertyListener"},
		{hal, &audioObjectRemovePropertyListener, "AudioObjectRemovePropertyListener"},
		{toolbox, &audioComponentFindNext, "AudioComponentFindNext"},
		{toolbox, &audioComponentInstanceNew, "AudioComponentInstanceNew"},
		{toolbox, &audioComponentInstanceDispose, "AudioComponentInstanceDispose"},
		{toolbox, &audioUnitInitialize, "AudioUnitInitialize"},
		{toolbox, &audioUnitUninitialize, "AudioUnitUninitialize"},
		{toolbox, &audioUnitSetProperty, "AudioUnitSetProperty"},
		{toolbox, &audioUnitGetProperty, "AudioUnitGetProperty"},
		{toolbox, &audioOutputUnitStart, "AudioOutputUnitStart"},
		{toolbox, &audioOutputUnitStop, "AudioOutputUnitStop"},
		{toolbox, &audioConverterNew, "AudioConverterNew"},
		{toolbox, &audioConverterDispose, "AudioConverterDispose"},
		{toolbox, &audioConverterReset, "AudioConverterReset"},
		{toolbox, &audioConverterFillComplexBuffer, "AudioConverterFillComplexBuffer"},
		{system, &dispatchSemaphoreCreate, "dispatch_semaphore_create"},
		{system, &dispatchSemaphoreWait, "dispatch_semaphore_wait"},
		{system, &dispatchSemaphoreSignal, "dispatch_semaphore_signal"},
		{system, &dispatchRelease, "dispatch_release"},
		{system, &dispatchTime, "dispatch_time"},
		{system, &machAbsoluteTime, "mach_absolute_time"},
		{system, &machTimebaseInfo, "mach_timebase_info"},
		{system, &procPidPath, "proc_pidpath"},
	} {
		purego.RegisterFunc(f.fn, address(f.lib, f.name))
	}
	audioUnitRenderAddr = address(toolbox, "AudioUnitRender")
	signalAddr = address(system, "dispatch_semaphore_signal")
	if p, err := purego.Dlsym(system, "responsibility_get_pid_responsible_for_pid"); err == nil && p != 0 {
		purego.RegisterFunc(&responsiblePid, p)
	}
	if machTimebaseInfo(&ticks); ticks[0] == 0 || ticks[1] == 0 {
		ticks = [2]uint32{1, 1}
	}
	// Since 10.6 the HAL tells of the changes on the main run loop, which a
	// program may not run; with NULL it has a thread for it
	// (AudioHardwareDeprecated.h). cubeb does the same.
	var none uintptr
	if st := setProperty(systemObject, 'r'<<24|'n'<<16|'l'<<8|'p', scopeGlobal, unsafe.Pointer(&none), 8); st != 0 {
		notifyErr = status("kAudioHardwarePropertyRunLoop", st)
	}
	return nil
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

// osStatus is an OSStatus that is not 0: a number or four characters.
type osStatus struct {
	call string
	code int32
}

func (e *osStatus) Error() string {
	var c [4]byte
	binary.BigEndian.PutUint32(c[:], uint32(e.code))
	for _, b := range c {
		if b < ' ' || b > '~' {
			return fmt.Sprintf("%s: OSStatus %d", e.call, e.code)
		}
	}
	return fmt.Sprintf("%s: OSStatus '%s'", e.call, c[:])
}

func status(call string, code int32) error {
	if code == 0 {
		return nil
	}
	return &osStatus{call, code}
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

// goString reads a string in a pool of its own: these threads have none.
func goString(s darwin.ID) string {
	defer pool()()
	return darwin.GoString(s)
}

// pool opens an autorelease pool and returns what ends it, on the same thread.
func pool() func() {
	runtime.LockOSThread()
	p := darwin.PoolPush()
	return func() {
		darwin.PoolPop(p)
		runtime.UnlockOSThread()
	}
}

// mac is the system of this Mac.
type mac struct{}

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

func (mac) timeOf(host uint64) time.Time {
	// Go's monotonic clock is mach_absolute_time too.
	now, at := time.Now(), machAbsoluteTime()
	return now.Add(time.Duration(float64(int64(host-at)) * float64(ticks[0]) / float64(ticks[1])))
}

// ---- Units (AudioUnitProperties.h) ----

// streamFormat is an AudioStreamBasicDescription (CoreAudioBaseTypes.h).
type streamFormat struct {
	rate                                                                          float64
	format, flags, packetBytes, packetFrames, frameBytes, channels, bits, padding uint32
}

// floats is the format of interleaved float32 samples.
func floats(rate, channels int) streamFormat {
	frame := uint32(channels) * sampleSize
	return streamFormat{
		rate: float64(rate), format: 'l'<<24 | 'p'<<16 | 'c'<<8 | 'm',
		flags:       1 | 8, // kAudioFormatFlagIsFloat | kAudioFormatFlagIsPacked
		packetBytes: frame, packetFrames: 1, frameBytes: frame,
		channels: uint32(channels), bits: 8 * sampleSize,
	}
}

// componentDescription is an AudioComponentDescription (AudioComponent.h).
type componentDescription struct {
	kind, subType, manufacturer uint32
	_, _                        uint32 // componentFlags and their mask
}

// renderCallback is an AURenderCallbackStruct.
type renderCallback struct {
	proc uintptr
	ring *ring
}

const (
	unitStreamFormat  = 8    // kAudioUnitProperty_StreamFormat
	unitLatency       = 12   // kAudioUnitProperty_Latency
	unitMaxFrames     = 14   // kAudioUnitProperty_MaximumFramesPerSlice
	unitRenderProc    = 23   // kAudioUnitProperty_SetRenderCallback
	unitCurrentDevice = 2000 // kAudioOutputUnitProperty_CurrentDevice
	unitChannelMap    = 2002 // kAudioOutputUnitProperty_ChannelMap
	unitEnableIO      = 2003 // kAudioOutputUnitProperty_EnableIO
	unitInputProc     = 2005 // kAudioOutputUnitProperty_SetInputCallback

	unitGlobal = 0 // kAudioUnitScope_Global, and _Input and _Output
	unitInput  = 1
	unitOutput = 2

	// The elements of an AUHAL (TN2091): what plays, and what captures.
	playing   = 0
	capturing = 1
)

// hal is an AUHAL, set up as TN2091 says.
type hal struct {
	unit uintptr
	ring *ring // which the proc has the address of
}

func (mac) open(cfg unitConfig) (unit, error) {
	component := audioComponentFindNext(0, &componentDescription{
		kind:         'a'<<24 | 'u'<<16 | 'o'<<8 | 'u', // kAudioUnitType_Output
		subType:      'a'<<24 | 'h'<<16 | 'a'<<8 | 'l', // kAudioUnitSubType_HALOutput
		manufacturer: 'a'<<24 | 'p'<<16 | 'p'<<8 | 'l', // kAudioUnitManufacturer_Apple
	})
	if component == 0 {
		return nil, errors.New("there is no AUHAL")
	}
	u := &hal{ring: cfg.ring}
	if st := audioComponentInstanceNew(component, &u.unit); st != 0 {
		return nil, status("AudioComponentInstanceNew", st)
	}
	if err := u.setUp(cfg); err != nil {
		u.close()
		return nil, err
	}
	return u, nil
}

func (u *hal) setUp(cfg unitConfig) error {
	var failed error
	set := func(what string, id, scope, element uint32, data unsafe.Pointer, size uintptr) {
		if failed == nil {
			failed = status(what, audioUnitSetProperty(u.unit, id, scope, element, data, uint32(size)))
		}
	}
	element, inside := uint32(playing), uint32(unitInput) // the side of the ring
	if cfg.input {
		element, inside = capturing, unitOutput
		yes, no := uint32(1), uint32(0)
		set("EnableIO for the input", unitEnableIO, unitInput, capturing, unsafe.Pointer(&yes), 4)
		set("EnableIO for the output", unitEnableIO, unitOutput, playing, unsafe.Pointer(&no), 4)
	}
	set("CurrentDevice", unitCurrentDevice, unitGlobal, 0, unsafe.Pointer(&cfg.device), 4)
	format := floats(cfg.rate, cfg.channels)
	set("StreamFormat", unitStreamFormat, inside, element, unsafe.Pointer(&format), unsafe.Sizeof(format))
	// Before the initialization, or the unit does not make room for the
	// cycles that a device lengthens by itself (miniaudio has the same note).
	set("MaximumFramesPerSlice", unitMaxFrames, unitGlobal, 0, unsafe.Pointer(&cfg.frames), 4)
	// The output scope for both (TN2091; PortAudio's pa_mac_core.c).
	set("ChannelMap", unitChannelMap, unitOutput, element, unsafe.Pointer(&cfg.routes[0]), 4*uintptr(len(cfg.routes)))
	proc := renderCallback{outputProcAddr, u.ring}
	if cfg.input {
		u.ring.unit, u.ring.render = u.unit, audioUnitRenderAddr
		proc.proc = inputProcAddr
		set("SetInputCallback", unitInputProc, unitGlobal, 0, unsafe.Pointer(&proc), unsafe.Sizeof(proc))
	} else {
		set("SetRenderCallback", unitRenderProc, unitInput, playing, unsafe.Pointer(&proc), unsafe.Sizeof(proc))
	}
	if failed == nil {
		failed = status("AudioUnitInitialize", audioUnitInitialize(u.unit))
	}
	return failed
}

func (u *hal) start() error { return status("AudioOutputUnitStart", audioOutputUnitStart(u.unit)) }

func (u *hal) stop() { audioOutputUnitStop(u.unit) }

// late is how long the proc's memory stays after its unit ends: cycles were
// seen after AudioOutputUnitStop returned (Chromium, crbug.com/737527).
const late = time.Second

func (u *hal) close() {
	audioUnitUninitialize(u.unit)
	audioComponentInstanceDispose(u.unit)
	r := u.ring
	time.AfterFunc(late, func() { runtime.KeepAlive(r) })
}

// ---- The semaphore ----

type semaphoreT uintptr

func (mac) semaphore() semaphore { return semaphoreT(dispatchSemaphoreCreate(0)) }

func (s semaphoreT) attach(r *ring) { r.signal, r.sem = signalAddr, uintptr(s) }

func (s semaphoreT) wake() { dispatchSemaphoreSignal(uintptr(s)) }

func (s semaphoreT) wait(d time.Duration) {
	dispatchSemaphoreWait(uintptr(s), dispatchTime(0, int64(d))) // 0 is DISPATCH_TIME_NOW
}

func (s semaphoreT) close() {
	time.AfterFunc(late+late/2, func() { dispatchRelease(uintptr(s)) })
}

// ---- The converter (AudioConverter.h) ----

// rateConverter changes the rate of interleaved samples.
type rateConverter struct {
	ref      uintptr
	id       uintptr
	from, to int
	channels int
	// The converter may keep the address of a block until it asks for the
	// next one, so two take turns.
	in      [2][]float32
	turn    int
	pending int // values of in[turn] that it has not asked for
	out     []float32
}

var converters struct {
	sync.Mutex
	last uintptr
	all  map[uintptr]*rateConverter
}

// moreLater is what the input proc returns, with no packets, when it has none
// for now: AudioConverterFillComplexBuffer then ends with what it made.
const moreLater = 'l'<<24 | 'a'<<16 | 't'<<8 | 'e'

// feed is an AudioConverterComplexInputDataProc. It runs within
// AudioConverterFillComplexBuffer, so on the goroutine that called it.
func feed() uintptr {
	feedProc.once.Do(makeFeed)
	return feedProc.p
}

var feedProc struct {
	once sync.Once
	p    uintptr
}

func makeFeed() {
	feedProc.p = purego.NewCallback(func(ref uintptr, packets *uint32, list *bufferList, descriptions, data uintptr) uintptr {
		converters.Lock()
		c := converters.all[data]
		converters.Unlock()
		if c == nil || c.pending == 0 {
			*packets = 0
			list.bytes = 0
			return moreLater
		}
		*packets = uint32(c.pending / c.channels)
		list.buffers, list.channels = 1, uint32(c.channels)
		list.bytes = uint32(c.pending) * sampleSize
		list.data = unsafe.Pointer(&c.in[c.turn][0])
		c.pending = 0
		return 0
	})
}

func (mac) convert(from, to, channels int) (converter, error) {
	c := &rateConverter{from: from, to: to, channels: channels}
	a, b := floats(from, channels), floats(to, channels)
	if st := audioConverterNew(&a, &b, &c.ref); st != 0 {
		return nil, status("AudioConverterNew", st)
	}
	converters.Lock()
	defer converters.Unlock()
	converters.last++
	c.id = converters.last
	if converters.all == nil {
		converters.all = map[uintptr]*rateConverter{}
	}
	converters.all[c.id] = c
	return c, nil
}

func (c *rateConverter) convert(src []float32) ([]float32, error) {
	if len(src) == 0 {
		return nil, nil
	}
	c.turn = 1 - c.turn
	c.in[c.turn] = append(c.in[c.turn][:0], src...)
	c.pending = len(src)
	// What it makes of them, and of some it kept.
	if n := (len(src)/c.channels*c.to/c.from + 256) * c.channels; len(c.out) < n {
		c.out = make([]float32, n)
	}
	made := 0
	for {
		if made == len(c.out) {
			c.out = append(c.out, make([]float32, len(c.out))...)
		}
		room := c.out[made:]
		packets := uint32(len(room) / c.channels)
		list := bufferList{buffers: 1, channels: uint32(c.channels), bytes: uint32(len(room)) * sampleSize, data: unsafe.Pointer(&room[0])}
		st := audioConverterFillComplexBuffer(c.ref, feed(), c.id, &packets, &list, nil)
		made += int(packets) * c.channels
		switch {
		case st == moreLater:
			return c.out[:made], nil
		case st != 0:
			return nil, status("AudioConverterFillComplexBuffer", st)
		case packets == 0:
			return c.out[:made], nil
		}
	}
}

func (c *rateConverter) reset() {
	audioConverterReset(c.ref)
}

func (c *rateConverter) close() {
	audioConverterDispose(c.ref)
	converters.Lock()
	delete(converters.all, c.id)
	converters.Unlock()
}
