//go:build windows

package wasapi

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

// Open connects to the audio engine. The error wraps device.ErrNoDevice on a
// Windows without one; one without devices, such as a server, only fails to
// open streams. app is the app's name in the volume mixer.
func Open(app string) (*Driver, error) {
	sys, err := newCore()
	if err != nil {
		return nil, explain(err, false)
	}
	return newDriver(sys, app), nil
}

const (
	dataFlowRender  = 0
	dataFlowCapture = 1
	roleConsole     = 0
	stateActive     = 1
	clsctxAll       = 0x17
	stgmRead        = 0
	vtLPWSTR        = 31
	vtBlob          = 65

	shareModeShared  = 0
	flagLoopback     = 0x00020000
	flagEvent        = 0x00040000
	flagSRCQuality   = 0x08000000
	flagConvert      = 0x80000000
	bufferFlagMissed = 1
	bufferFlagSilent = 2
	bufferFlagNoTime = 4
)

func flow(input bool) uintptr {
	if input {
		return dataFlowCapture
	}
	return dataFlowRender
}

// core is the system over the Core Audio APIs. Its objects may be used from
// any thread of COM's multithreaded apartment, which are all those that did
// not ask for another: cookie keeps the apartment there without a thread.
type core struct {
	enum   object // IMMDeviceEnumerator
	cookie uintptr

	perfCounter uintptr // QueryPerformanceCounter
	frequency   int64

	mu   sync.Mutex
	line timeline
	tick int64
}

func newCore() (*core, error) {
	c := &core{perfCounter: procQueryPerfCounter.Addr()}
	procQueryPerfFrequency.Call(uintptr(unsafe.Pointer(&c.frequency)))
	if err := procCoIncrementMTAUsage.Find(); err != nil {
		return nil, fmt.Errorf("WASAPI: %w", err)
	}
	r, _, _ := procCoIncrementMTAUsage.Call(uintptr(unsafe.Pointer(&c.cookie)))
	if err := hresult(r).check("CoIncrementMTAUsage"); err != nil {
		return nil, err
	}
	var err error
	away(func() {
		r, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)), 0, clsctxAll,
			uintptr(unsafe.Pointer(&iidMMDeviceEnumerator)), uintptr(unsafe.Pointer(&c.enum)))
		err = hresult(r).check("creating the MMDeviceEnumerator")
	})
	if err != nil {
		procCoDecrementMTAUsage.Call(c.cookie)
		return nil, err
	}
	return c, nil
}

func (c *core) close() {
	c.enum.release()
	procCoDecrementMTAUsage.Call(c.cookie)
}

func (c *core) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.read()
	return c.line.time(c.tick)
}

// time turns the performance counter of a device's position, in units of
// 100 ns, into a time.
func (c *core) time(ticks uint64) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.read()
	return c.line.time(int64(ticks))
}

// read reads the counter in the units of WASAPI. mu is held.
func (c *core) read() {
	syscall.SyscallN(c.perfCounter, uintptr(unsafe.Pointer(&c.tick)))
	const unit = int64(time.Second / 100)
	c.tick = c.tick/c.frequency*unit + c.tick%c.frequency*unit/c.frequency
	c.line.sync(c.tick, time.Now())
}

// work implements system: the thread joins COM by its own right, and asks
// the Multimedia Class Scheduler to run before what is not audio, where that
// service runs.
func (c *core) work(f func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const already = syscall.Errno(1) // S_FALSE, which counts all the same
	if err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); err == nil || err == already {
		defer windows.CoUninitialize()
	}
	if procAvSetCharacteristics.Find() == nil {
		index := uint32(0)
		h, _, _ := procAvSetCharacteristics.Call(uintptr(unsafe.Pointer(&proAudio[0])), uintptr(unsafe.Pointer(&index)))
		if h != 0 {
			defer procAvRevertCharacteristics.Call(h)
		}
	}
	f()
}

// proAudio is "Pro Audio" in UTF-16, static data: windows.StringToUTF16Ptr
// would run in an init in every app that links the driver through kit.
var proAudio = [...]uint16{'P', 'r', 'o', ' ', 'A', 'u', 'd', 'i', 'o', 0}

// ---- The devices ----

func (c *core) defaultDevice(input bool) (object, error) {
	var dev object
	hr := c.enum.call(enumGetDefaultEndpoint, flow(input), roleConsole, uintptr(unsafe.Pointer(&dev)))
	return dev, hr.check("looking for the default device")
}

func (c *core) defaultID(input bool) (string, error) {
	dev, err := c.defaultDevice(input)
	if err != nil {
		return "", err
	}
	defer dev.release()
	return deviceID(dev)
}

func deviceID(dev object) (string, error) {
	var p uintptr
	hr := dev.call(devGetID, uintptr(unsafe.Pointer(&p)))
	return taskString(p), hr.check("reading the ID of a device")
}

// find returns the device of that ID if it is there, "" for the default one.
func (c *core) find(id string, input bool) (object, error) {
	if id == "" {
		return c.defaultDevice(input)
	}
	name, err := windows.UTF16PtrFromString(id)
	if err != nil {
		return 0, device.ErrNoDevice
	}
	var dev object
	hr := c.enum.call(enumGetDevice, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&dev)))
	if hr == eInvalidArg {
		return 0, device.ErrNoDevice // not an ID at all
	}
	if err := hr.check("looking for a device"); err != nil {
		return 0, err
	}
	// One that was unplugged or turned off is found too.
	var state uint32
	if hr := dev.call(devGetState, uintptr(unsafe.Pointer(&state))); hr.failed() || state != stateActive || !isFlow(dev, input) {
		dev.release()
		return 0, device.ErrNoDevice
	}
	return dev, nil
}

func isFlow(dev object, input bool) bool {
	end, hr := dev.query(&iidMMEndpoint)
	if hr.failed() {
		return false
	}
	defer end.release()
	var f uint32
	hr = end.call(endpGetDataFlow, uintptr(unsafe.Pointer(&f)))
	return !hr.failed() && uintptr(f) == flow(input)
}

func (c *core) devices() ([]device.Info, error) {
	var list []device.Info
	for _, input := range []bool{false, true} {
		standard, err := c.defaultID(input)
		if err != nil && !errors.Is(err, eNotFound) {
			return nil, explain(err, false)
		}
		var all object
		hr := c.enum.call(enumEnumAudioEndpoints, flow(input), stateActive, uintptr(unsafe.Pointer(&all)))
		if err := hr.check("EnumAudioEndpoints"); err != nil {
			return nil, explain(err, false)
		}
		var n uint32
		all.call(collGetCount, uintptr(unsafe.Pointer(&n)))
		for i := range n {
			var dev object
			if all.call(collItem, uintptr(i), uintptr(unsafe.Pointer(&dev))).failed() {
				continue
			}
			// One that goes away meanwhile is left out.
			if id, err := deviceID(dev); err == nil {
				info := device.Info{ID: id, Input: input, Default: id == standard}
				info.Name, info.Format = describe(dev)
				list = append(list, info)
			}
			dev.release()
		}
		all.release()
	}
	return list, nil
}

type propertyKey struct {
	set guid
	id  uint32
}

var (
	keyFriendlyName = propertyKey{guid{Data1: 0xA45C254E, Data2: 0xDF1C, Data3: 0x4EFD, Data4: [8]byte{0x80, 0x20, 0x67, 0xD1, 0x46, 0xA8, 0x50, 0xE0}}, 14}
	// PKEY_AudioEngine_DeviceFormat: the rate and the channels of the mix,
	// in the bits of the device.
	keyDeviceFormat = propertyKey{guid{Data1: 0xF19F064D, Data2: 0x082C, Data3: 0x4E27, Data4: [8]byte{0xBC, 0x73, 0x68, 0x82, 0xA1, 0xBB, 0x8E, 0x4C}}, 0}
)

// propVariant is a PROPVARIANT: a string is its first word, a blob its size
// and then its address.
type propVariant struct {
	vt    uint16
	_     [3]uint16
	first uintptr
	next  uintptr
}

// describe reads the name of a device and its own format.
func describe(dev object) (name string, f pcm.Format) {
	var store object
	if dev.call(devOpenPropertyStore, stgmRead, uintptr(unsafe.Pointer(&store))).failed() {
		return "", f
	}
	defer store.release()
	var v propVariant
	get := func(key *propertyKey) {
		if store.call(storeGetValue, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&v))).failed() {
			v = propVariant{}
		}
	}
	drop := func() { procPropVariantClear.Call(uintptr(unsafe.Pointer(&v))) }
	get(&keyFriendlyName)
	if v.vt == vtLPWSTR && v.first != 0 {
		name = windows.UTF16PtrToString((*uint16)(pointer(v.first)))
	}
	drop()
	if client, hr := activate(dev, &iidAudioClient); !hr.failed() {
		_, m, err := mixOf(client)
		client.release()
		if err == nil {
			return name, m.Format
		}
	}
	// A microphone that the privacy settings keep from the app has no client.
	get(&keyDeviceFormat)
	if n := uint32(v.first); v.vt == vtBlob && n > 0 && v.next != 0 {
		if m, err := parseFormat(unsafe.Slice((*byte)(pointer(v.next)), n)); err == nil {
			f = m.Format
		}
	}
	drop()
	return name, f
}

func activate(dev object, iid *guid) (object, hresult) {
	var client object
	hr := dev.call(devActivate, uintptr(unsafe.Pointer(iid)), clsctxAll, 0, uintptr(unsafe.Pointer(&client)))
	return client, hr
}

// mixOf returns the format of the engine on the device of a client.
func mixOf(client object) (waveFormat, mixFormat, error) {
	var w waveFormat
	var p uintptr
	if err := client.call(cliGetMixFormat, uintptr(unsafe.Pointer(&p))).check("GetMixFormat"); err != nil {
		return w, mixFormat{}, err
	}
	defer procCoTaskMemFree.Call(p)
	head := unsafe.Slice((*byte)(pointer(p)), 18)
	n := copy(w[:], unsafe.Slice((*byte)(pointer(p)), 18+int(head[16])+int(head[17])<<8))
	m, err := parseFormat(w[:n])
	return w, m, err
}

// ---- The events of the devices ----

var listeners struct {
	sync.Mutex
	once sync.Once
	all  []*listener
}

type listener struct{ changed func(change) }

func (c *core) listen(changed func(change)) (stop func(), err error) {
	listeners.once.Do(fillNotifier)
	l := &listener{changed}
	listeners.Lock()
	listeners.all = append(listeners.all, l)
	listeners.Unlock()
	forget := func() {
		listeners.Lock()
		listeners.all = slices.DeleteFunc(listeners.all, func(x *listener) bool { return x == l })
		listeners.Unlock()
	}
	this := uintptr(unsafe.Pointer(&notifier))
	if err := c.enum.call(enumRegister, this).check("RegisterEndpointNotificationCallback"); err != nil {
		forget()
		return nil, err
	}
	return func() {
		forget()
		c.enum.call(enumUnregister, this)
	}, nil
}

// tell gives an event to every driver. It is called on threads of the
// system's, which must not wait.
func tell(c change) uintptr {
	listeners.Lock()
	all := slices.Clone(listeners.all)
	listeners.Unlock()
	for _, l := range all {
		l.changed(c)
	}
	return 0
}

func fillNotifier() {
	one := syscall.NewCallback(func(uintptr) uintptr { return 1 })
	onDevice := syscall.NewCallback(func(this, id uintptr) uintptr { return tell(change{}) })
	// A PROPERTYKEY by value is a pointer to it but on 386, where its words
	// are on the stack and the callee takes them off.
	onProperty := syscall.NewCallback(func(this, id, key uintptr) uintptr { return tell(change{}) })
	if ptrSize == 4 {
		onProperty = syscall.NewCallback(func(this, id, k0, k1, k2, k3, k4 uintptr) uintptr { return tell(change{}) })
	}
	notifierVtbl = [8]uintptr{
		syscall.NewCallback(func(this, riid, out uintptr) uintptr {
			if out == 0 {
				return 0x80004003 // E_POINTER
			}
			if iid := (*guid)(pointer(riid)); iid == nil || *iid != iidUnknown && *iid != iidMMNotificationClient {
				*(*uintptr)(pointer(out)) = 0
				return uintptr(eNoInterface)
			}
			*(*uintptr)(pointer(out)) = this
			return 0
		}),
		one, one,
		syscall.NewCallback(func(this, id, state uintptr) uintptr { return tell(change{}) }),
		onDevice, onDevice,
		syscall.NewCallback(func(this, flow, role, id uintptr) uintptr {
			if uint32(role) != roleConsole {
				return 0 // it comes once for each role
			}
			return tell(change{output: uint32(flow) == dataFlowRender, input: uint32(flow) == dataFlowCapture})
		}),
		onProperty,
	}
}
