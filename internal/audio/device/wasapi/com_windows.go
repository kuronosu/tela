//go:build windows

package wasapi

import (
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A minimal COM client, as internal/platform/win32 has one: an interface is a
// pointer to an object whose first word points to its vtable, and a method
// is called by its index there.

// object is a COM interface pointer.
type object uintptr

const ptrSize = unsafe.Sizeof(uintptr(0))

// Indexes in the vtables, by interface; each starts with IUnknown's three
// methods. From mmdeviceapi.h, propsys.h, audioclient.h and audiopolicy.h.
const (
	unkQueryInterface = 0
	unkRelease        = 2

	enumEnumAudioEndpoints = 3
	enumGetDefaultEndpoint = 4
	enumGetDevice          = 5
	enumRegister           = 6
	enumUnregister         = 7

	collGetCount = 3
	collItem     = 4

	devActivate          = 3
	devOpenPropertyStore = 4
	devGetID             = 5
	devGetState          = 6

	endpGetDataFlow = 3

	storeGetValue = 5

	cliInitialize             = 3
	cliGetBufferSize          = 4
	cliGetStreamLatency       = 5
	cliGetCurrentPadding      = 6
	cliGetMixFormat           = 8
	cliGetDevicePeriod        = 9
	cliStart                  = 10
	cliStop                   = 11
	cliReset                  = 12
	cliSetEventHandle         = 13
	cliGetService             = 14
	cli3GetEnginePeriod       = 18
	cli3InitializeSharedAudio = 20

	renGetBuffer     = 3
	renReleaseBuffer = 4

	capGetBuffer     = 3
	capReleaseBuffer = 4

	clockGetFrequency = 3
	clockGetPosition  = 4

	sesSetDisplayName = 5
)

type guid = windows.GUID

var (
	clsidMMDeviceEnumerator = guid{Data1: 0xBCDE0395, Data2: 0xE52F, Data3: 0x467C, Data4: [8]byte{0x8E, 0x3D, 0xC4, 0x57, 0x92, 0x91, 0x69, 0x2E}}
	iidMMDeviceEnumerator   = guid{Data1: 0xA95664D2, Data2: 0x9614, Data3: 0x4F35, Data4: [8]byte{0xA7, 0x46, 0xDE, 0x8D, 0xB6, 0x36, 0x17, 0xE6}}
	iidMMEndpoint           = guid{Data1: 0x1BE09788, Data2: 0x6894, Data3: 0x4089, Data4: [8]byte{0x85, 0x86, 0x9A, 0x2A, 0x6C, 0x26, 0x5A, 0xC5}}
	iidMMNotificationClient = guid{Data1: 0x7991EEC9, Data2: 0x7E89, Data3: 0x4D85, Data4: [8]byte{0x83, 0x90, 0x6C, 0x70, 0x3C, 0xEC, 0x60, 0xC0}}
	iidUnknown              = guid{Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidAudioClient          = guid{Data1: 0x1CB9AD4C, Data2: 0xDBFA, Data3: 0x4C32, Data4: [8]byte{0xB1, 0x78, 0xC2, 0xF5, 0x68, 0xA7, 0x03, 0xB2}}
	iidAudioClient3         = guid{Data1: 0x7ED4EE07, Data2: 0x8E67, Data3: 0x4CD4, Data4: [8]byte{0x8C, 0x1A, 0x2B, 0x7A, 0x59, 0x87, 0xAD, 0x42}}
	iidAudioRenderClient    = guid{Data1: 0xF294ACFC, Data2: 0x3146, Data3: 0x4483, Data4: [8]byte{0xA7, 0xBF, 0xAD, 0xDC, 0xA7, 0xC2, 0x60, 0xE2}}
	iidAudioCaptureClient   = guid{Data1: 0xC8ADBD64, Data2: 0xE71E, Data3: 0x48A0, Data4: [8]byte{0xA4, 0xDE, 0x18, 0x5C, 0x39, 0x5C, 0xD3, 0x17}}
	iidAudioClock           = guid{Data1: 0xCD63314F, Data2: 0x3FBA, Data3: 0x4A1B, Data4: [8]byte{0x81, 0x2C, 0xEF, 0x96, 0x35, 0x87, 0x28, 0xE7}}
	iidAudioSessionControl  = guid{Data1: 0xF4B1A599, Data2: 0x7266, Data3: 0x4319, Data4: [8]byte{0xA8, 0xCA, 0xE7, 0x0A, 0xCB, 0x11, 0xE8, 0xCD}}
)

var (
	ole32    = windows.NewLazySystemDLL("ole32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	avrt     = windows.NewLazySystemDLL("avrt.dll")

	procCoCreateInstance        = ole32.NewProc("CoCreateInstance")
	procCoTaskMemFree           = ole32.NewProc("CoTaskMemFree")
	procPropVariantClear        = ole32.NewProc("PropVariantClear")
	procCoIncrementMTAUsage     = ole32.NewProc("CoIncrementMTAUsage")
	procCoDecrementMTAUsage     = ole32.NewProc("CoDecrementMTAUsage")
	procQueryPerfCounter        = kernel32.NewProc("QueryPerformanceCounter")
	procQueryPerfFrequency      = kernel32.NewProc("QueryPerformanceFrequency")
	procAvSetCharacteristics    = avrt.NewProc("AvSetMmThreadCharacteristicsW")
	procAvRevertCharacteristics = avrt.NewProc("AvRevertMmThreadCharacteristics")
)

// call calls the method of that index. Like LazyProc.Call it is marked
// uintptrescapes: what a pointer converted in the call points to is on the
// heap and alive until it returns.
//
//go:uintptrescapes
func (o object) call(method uintptr, args ...uintptr) hresult {
	var all arguments
	if len(args) > len(all) {
		panic("wasapi: too many arguments") // the callee takes them off the stack on 386
	}
	return o.quick(method, copy(all[:], args), all)
}

// arguments holds the most a method here has: Initialize on 386, whose two
// times take two words each.
type arguments [8]uintptr

// quick calls a method with the first n of args, without allocating. What an
// argument points to must be on the heap, in an object that is used after the
// call.
func (o object) quick(method uintptr, n int, args arguments) hresult {
	var all [1 + len(args)]uintptr
	all[0] = uintptr(o)
	copy(all[1:], args[:])
	vtbl := *(*unsafe.Pointer)(pointer(uintptr(o)))
	fn := *(*uintptr)(unsafe.Add(vtbl, method*ptrSize))
	r, _, _ := syscall.SyscallN(fn, all[:1+n]...)
	return hresult(uint32(r))
}

func (o object) release() {
	if o != 0 {
		o.call(unkRelease)
	}
}

func (o object) query(iid *guid) (p object, hr hresult) {
	hr = o.call(unkQueryInterface, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&p)))
	return p, hr
}

// pointer converts an address that the system returned (memory Go does not
// manage) without tripping vet's unsafeptr check.
func pointer(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

// reftime is a length of time in the units of COM's REFERENCE_TIME.
func reftime(d time.Duration) int64 { return int64(d / 100) }

// wide returns the two words of an int64 argument on 386, its one elsewhere.
func wide(v int64) []uintptr {
	if ptrSize == 4 {
		return []uintptr{uintptr(uint32(v)), uintptr(uint32(v >> 32))}
	}
	return []uintptr{uintptr(v)}
}

// taskString returns the string at p, which COM allocated, and frees it.
func taskString(p uintptr) string {
	if p == 0 {
		return ""
	}
	s := windows.UTF16PtrToString((*uint16)(pointer(p)))
	procCoTaskMemFree.Call(p)
	return s
}

// ---- IMMNotificationClient ----

// notifier is the one object that every enumerator calls when the devices
// change. A package's variable never moves and is never freed, so its
// reference count says nothing.
var notifier = struct{ vtbl *[8]uintptr }{&notifierVtbl}

var notifierVtbl [8]uintptr
