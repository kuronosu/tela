//go:build windows

package hid

import (
	"errors"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/kuronosu/tela/internal/gamepad"
)

// Open returns the driver, inactive, or nil on a Windows without these functions,
// as Wine may be.
func Open(sink gamepad.Sink) gamepad.Driver {
	for _, p := range []*windows.LazyProc{
		procGetPreparsedData, procFreePreparsedData, procGetCaps, procGetFeature, procGetSerial,
		procRegister, procUnregister, procInterfaceProperty, procLocate, procParent, procRegistryProperty,
		cfgmgr32.NewProc("CM_Get_Device_Interface_List_SizeW"), cfgmgr32.NewProc("CM_Get_Device_Interface_ListW"), // x/sys calls them
	} {
		if p.Find() != nil {
			return nil
		}
	}
	return newDriver(computer{}, sink, os.Getenv("SDL_GAMECONTROLLER_IGNORE_DEVICES"))
}

var (
	hidDLL                = windows.NewLazySystemDLL("hid.dll")
	procGetPreparsedData  = hidDLL.NewProc("HidD_GetPreparsedData")
	procFreePreparsedData = hidDLL.NewProc("HidD_FreePreparsedData")
	procGetCaps           = hidDLL.NewProc("HidP_GetCaps")
	procGetFeature        = hidDLL.NewProc("HidD_GetFeature")
	procGetSerial         = hidDLL.NewProc("HidD_GetSerialNumberString")

	cfgmgr32              = windows.NewLazySystemDLL("cfgmgr32.dll")
	procRegister          = cfgmgr32.NewProc("CM_Register_Notification")
	procUnregister        = cfgmgr32.NewProc("CM_Unregister_Notification")
	procInterfaceProperty = cfgmgr32.NewProc("CM_Get_Device_Interface_PropertyW")
	procLocate            = cfgmgr32.NewProc("CM_Locate_DevNodeW")
	procParent            = cfgmgr32.NewProc("CM_Get_Parent")
	procRegistryProperty  = cfgmgr32.NewProc("CM_Get_DevNode_Registry_PropertyW")
)

// hidClass is GUID_DEVINTERFACE_HID.
var hidClass = windows.GUID{Data1: 0x4d1e55b2, Data2: 0xf16f, Data3: 0x11cf, Data4: [8]byte{0x88, 0xcb, 0x00, 0x11, 0x11, 0x00, 0x00, 0x30}}

type computer struct{}

func (computer) list() []string {
	paths, _ := windows.CM_Get_Device_Interface_List("", &hidClass, windows.CM_GET_DEVICE_INTERFACE_LIST_PRESENT)
	return paths
}

// virtual looks for the bus among the parents of the device: that of an Xbox pad,
// which is a USB device, whose parent is the bus.
func (computer) virtual(path string) bool {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	instanceID := windows.DEVPROPKEY{FmtID: windows.DEVPROPGUID{Data1: 0x78c34fc8, Data2: 0x104a, Data3: 0x4aca, Data4: [8]byte{0x9e, 0xa4, 0x52, 0x4d, 0x52, 0x99, 0x6e, 0x57}}, PID: 256} // DEVPKEY_Device_InstanceId
	var kind, node uint32
	var text [512]uint16
	size := uint32(unsafe.Sizeof(text))
	if r, _, _ := procInterfaceProperty.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&instanceID)),
		uintptr(unsafe.Pointer(&kind)), uintptr(unsafe.Pointer(&text)), uintptr(unsafe.Pointer(&size)), 0); r != 0 {
		return false
	}
	if r, _, _ := procLocate.Call(uintptr(unsafe.Pointer(&node)), uintptr(unsafe.Pointer(&text)), 0); r != 0 {
		return false
	}
	for range 3 {
		if r, _, _ := procParent.Call(uintptr(unsafe.Pointer(&node)), uintptr(node), 0); r != 0 {
			return false
		}
		const hardwareID = 2 // CM_DRP_HARDWAREID, several strings
		clear(text[:])
		size = uint32(unsafe.Sizeof(text))
		r, _, _ := procRegistryProperty.Call(uintptr(node), hardwareID, 0, uintptr(unsafe.Pointer(&text)), uintptr(unsafe.Pointer(&size)), 0)
		if r == 0 && strings.Contains(strings.ToUpper(syscall.UTF16ToString(text[:])), `\VIGEMBUS\`) {
			return true
		}
	}
	return false
}

// watches are the channels of the drivers that watch, by the context of their
// notification.
var watches struct {
	sync.Mutex
	last uintptr
	all  map[uintptr]chan<- struct{}
}

// onNotify is the PCM_NOTIFY_CALLBACK of every watch. Windows has a limited number
// of callbacks for Go, and they are not freed.
var onNotify = sync.OnceValue(func() uintptr {
	return syscall.NewCallback(func(notification, context, action, data, size uintptr) uintptr {
		watches.Lock()
		defer watches.Unlock()
		if arrivalOrRemoval := uint32(action) <= 1; arrivalOrRemoval {
			select {
			case watches.all[context] <- struct{}{}: // nil once it has stopped
			default:
			}
		}
		return 0
	})
})

// notifyFilter is CM_NOTIFY_FILTER for a class of interfaces.
type notifyFilter struct {
	size, flags, kind, reserved uint32
	class                       windows.GUID
	_                           [400 - 16]byte // the longest of its union, the ID of a device
}

func (computer) watch(c chan<- struct{}) (stop func()) {
	watches.Lock()
	watches.last++
	id := watches.last
	if watches.all == nil {
		watches.all = map[uintptr]chan<- struct{}{}
	}
	watches.all[id] = c
	watches.Unlock()
	f := notifyFilter{class: hidClass}
	f.size = uint32(unsafe.Sizeof(f))
	var h uintptr
	r, _, _ := procRegister.Call(uintptr(unsafe.Pointer(&f)), id, onNotify(), uintptr(unsafe.Pointer(&h)))
	return func() {
		watches.Lock()
		delete(watches.all, id)
		watches.Unlock()
		if r == 0 {
			procUnregister.Call(h) // waits for the callback
		}
	}
}

var (
	errNotPad    = errors.New("hid: not a gamepad")
	errCancelled = errors.New("hid: cancelled")
	errTimeout   = errors.New("hid: the pad does not take the report")
)

// writeTime is hidapi's.
const writeTime = 1000

// caps is HIDP_CAPS.
type caps struct {
	usage, usagePage       uint16
	input, output, feature uint16 // the length of the longest report of each kind, with its ID
	_                      [27]uint16
}

// file is a device. Windows writes to it while a read is pending, so it is pinned.
type file struct {
	h       windows.Handle
	caps    caps
	in, out []byte
	pins    runtime.Pinner
	reading windows.Overlapped
	writing windows.Overlapped
	// done is what a call that did not wait has moved, for the race detector's
	// build of x/sys. The result tells the same.
	done [2]uint32
	// events are that cancel was called and that a read ended. Of two that are
	// set Windows tells the first.
	events  [2]windows.Handle
	pending bool // a read is under way
}

func (computer) open(path string) (device, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	// Shared, as Steam and the others do; one that does not share makes it fail.
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return nil, err
	}
	f := &file{h: h}
	if err = f.look(); err == nil {
		err = f.init()
	}
	if err != nil {
		f.close()
		return nil, err
	}
	return f, nil
}

// look asks for the capabilities, and whether it is a pad.
func (f *file) look() error {
	var data uintptr
	if r, _, err := procGetPreparsedData.Call(uintptr(f.h), uintptr(unsafe.Pointer(&data))); r == 0 {
		return err
	}
	const success = 0x110000 // HIDP_STATUS_SUCCESS
	r, _, _ := procGetCaps.Call(data, uintptr(unsafe.Pointer(&f.caps)))
	procFreePreparsedData.Call(data)
	// A pad may have other collections, with a path each.
	const desktop, joystick, gamePad = 1, 4, 5
	if c := f.caps; uint32(r) != success || c.usagePage != desktop || c.usage != joystick && c.usage != gamePad || c.input == 0 || c.output == 0 {
		return errNotPad
	}
	return nil
}

func (f *file) init() error {
	f.in, f.out = make([]byte, f.caps.input), make([]byte, f.caps.output)
	f.pins.Pin(f)
	f.pins.Pin(&f.in[0])
	f.pins.Pin(&f.out[0])
	for _, e := range []*windows.Handle{&f.reading.HEvent, &f.writing.HEvent, &f.events[0]} {
		var err error
		if *e, err = windows.CreateEvent(nil, 1, 0, nil); err != nil {
			return err
		}
	}
	f.events[1] = f.reading.HEvent
	return nil
}

func (f *file) read(wait time.Duration) ([]byte, error) {
	if !f.pending {
		if err := windows.ReadFile(f.h, f.in, &f.done[0], &f.reading); err != nil && err != windows.ERROR_IO_PENDING {
			return nil, err
		}
		f.pending = true
	}
	ms := uint32(windows.INFINITE)
	if wait != forever {
		ms = uint32((wait + time.Millisecond - 1) / time.Millisecond)
	}
	switch e, err := windows.WaitForMultipleObjects(f.events[:], false, ms); e {
	case windows.WAIT_OBJECT_0:
		return nil, errCancelled
	case windows.WAIT_OBJECT_0 + 1:
	case uint32(windows.WAIT_TIMEOUT):
		return nil, nil
	default:
		return nil, err
	}
	f.pending = false
	var n uint32
	if err := windows.GetOverlappedResult(f.h, &f.reading, &n, false); err != nil {
		return nil, err
	}
	return f.in[:n], nil
}

func (f *file) write(report []byte) error {
	clear(f.out[copy(f.out, report):])
	err := windows.WriteFile(f.h, f.out, &f.done[1], &f.writing)
	if err == nil {
		return nil
	}
	if err != windows.ERROR_IO_PENDING {
		return err
	}
	var n uint32
	if e, _ := windows.WaitForSingleObject(f.writing.HEvent, writeTime); e != windows.WAIT_OBJECT_0 {
		windows.CancelIoEx(f.h, &f.writing)
		windows.GetOverlappedResult(f.h, &f.writing, &n, true)
		return errTimeout
	}
	return windows.GetOverlappedResult(f.h, &f.writing, &n, false)
}

func (f *file) feature(id byte) []byte {
	if f.caps.feature == 0 {
		return nil
	}
	b := make([]byte, f.caps.feature)
	b[0] = id
	if r, _, _ := procGetFeature.Call(uintptr(f.h), uintptr(unsafe.Pointer(&b[0])), uintptr(len(b))); byte(r) == 0 {
		return nil
	}
	return b
}

func (f *file) serial() string {
	var s [127]uint16 // more than USB allows, and Windows fails
	if r, _, _ := procGetSerial.Call(uintptr(f.h), uintptr(unsafe.Pointer(&s)), unsafe.Sizeof(s)-2); byte(r) == 0 {
		return ""
	}
	return windows.UTF16ToString(s[:])
}

func (f *file) cancel() { windows.SetEvent(f.events[0]) }

func (f *file) close() {
	if f.pending {
		var n uint32
		windows.CancelIoEx(f.h, &f.reading)
		windows.GetOverlappedResult(f.h, &f.reading, &n, true)
	}
	windows.CloseHandle(f.h)
	for _, e := range []windows.Handle{f.reading.HEvent, f.writing.HEvent, f.events[0]} {
		if e != 0 {
			windows.CloseHandle(e)
		}
	}
	f.pins.Unpin()
}
