//go:build darwin

package coreaudio

import (
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/kuronosu/tela/internal/darwin"
)

// What a Mac and a phone share: the audio units, the converter and the
// semaphore. The functions are those of AudioToolbox.framework (AUComponent.h,
// AudioComponent.h, AudioOutputUnit.h, AudioConverter.h) and libSystem
// (dispatch/semaphore.h, dispatch/time.h, mach/mach_time.h). An int32 result is
// an OSStatus, 0 for success.
var (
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

	// The addresses that the procs call.
	audioUnitRenderAddr, signalAddr uintptr

	// On a Mac: the path of a process (libproc.h), and the process that TCC
	// holds responsible for another one. The second is private, of
	// libquarantine in libSystem: nil where it is not.
	procPidPath    func(pid int32, buf *byte, size uint32) int32
	responsiblePid func(pid int32) int32

	ticks [2]uint32 // numer and denom of mach_timebase_info
)

// load loads the frameworks and the functions of the system, once (see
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
	loadToolbox()
	loadSystem()
	return nil
}

func open(path string) uintptr {
	lib, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		panic(err)
	}
	return lib
}

func address(lib uintptr, name string) uintptr {
	p, err := purego.Dlsym(lib, name)
	if err != nil {
		panic(err)
	}
	return p
}

// function is a C function to bind to a Go variable.
type function struct {
	lib  uintptr
	fn   any
	name string
}

func bind(functions []function) {
	for _, f := range functions {
		purego.RegisterFunc(f.fn, address(f.lib, f.name))
	}
}

func loadToolbox() {
	toolbox := open("/System/Library/Frameworks/AudioToolbox.framework/AudioToolbox")
	system := open("/usr/lib/libSystem.B.dylib")
	bind([]function{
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
	})
	audioUnitRenderAddr = address(toolbox, "AudioUnitRender")
	signalAddr = address(system, "dispatch_semaphore_signal")
	if machTimebaseInfo(&ticks); ticks[0] == 0 || ticks[1] == 0 {
		ticks = [2]uint32{1, 1}
	}
}

// toolbox is the part of the system that a Mac and a phone share.
type toolbox struct{}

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

func (toolbox) timeOf(host uint64) time.Time {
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

// hal is an AUHAL, set up as TN2091 says, or a RemoteIO.
type hal struct {
	unit uintptr
	ring *ring // which the proc has the address of
}

// newHAL opens a unit, which has to be initialized before its start.
func newHAL(cfg unitConfig) (*hal, error) {
	subType := uint32('a'<<24 | 'h'<<16 | 'a'<<8 | 'l') // kAudioUnitSubType_HALOutput
	if onPhone {
		subType = 'r'<<24 | 'i'<<16 | 'o'<<8 | 'c' // kAudioUnitSubType_RemoteIO
	}
	component := audioComponentFindNext(0, &componentDescription{
		kind:         'a'<<24 | 'u'<<16 | 'o'<<8 | 'u', // kAudioUnitType_Output
		subType:      subType,
		manufacturer: 'a'<<24 | 'p'<<16 | 'p'<<8 | 'l', // kAudioUnitManufacturer_Apple
	})
	if component == 0 {
		return nil, errors.New("there is no unit for the devices")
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
	if !onPhone {
		set("CurrentDevice", unitCurrentDevice, unitGlobal, 0, unsafe.Pointer(&cfg.device), 4)
	}
	format := floats(cfg.rate, cfg.channels)
	set("StreamFormat", unitStreamFormat, inside, element, unsafe.Pointer(&format), unsafe.Sizeof(format))
	// Before the initialization, or the unit does not make room for the
	// cycles that a device lengthens by itself (miniaudio has the same note).
	set("MaximumFramesPerSlice", unitMaxFrames, unitGlobal, 0, unsafe.Pointer(&cfg.frames), 4)
	// The output scope for both (TN2091; PortAudio's pa_mac_core.c).
	if !onPhone {
		set("ChannelMap", unitChannelMap, unitOutput, element, unsafe.Pointer(&cfg.routes[0]), 4*uintptr(len(cfg.routes)))
	} else if cfg.input && cfg.channels > 1 || cfg.channels > 2 {
		// A phone plays mono and stereo as they should be, whatever its
		// speakers are. For the rest it takes the map too
		// (AudioUnitProperties.h); without it there would be a sound still.
		audioUnitSetProperty(u.unit, unitChannelMap, unitOutput, element, unsafe.Pointer(&cfg.routes[0]), uint32(4*len(cfg.routes)))
	}
	proc := renderCallback{outputProcAddr, u.ring}
	if cfg.input {
		u.ring.unit, u.ring.render = u.unit, audioUnitRenderAddr
		proc.proc = inputProcAddr
		set("SetInputCallback", unitInputProc, unitGlobal, 0, unsafe.Pointer(&proc), unsafe.Sizeof(proc))
	} else {
		set("SetRenderCallback", unitRenderProc, unitInput, playing, unsafe.Pointer(&proc), unsafe.Sizeof(proc))
	}
	return failed
}

func (u *hal) initialize() error {
	return status("AudioUnitInitialize", audioUnitInitialize(u.unit))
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

func (toolbox) semaphore() semaphore { return semaphoreT(dispatchSemaphoreCreate(0)) }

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

func (toolbox) convert(from, to, channels int) (converter, error) {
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
