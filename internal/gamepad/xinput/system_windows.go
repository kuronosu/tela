//go:build windows

package xinput

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/kuronosu/tela/internal/gamepad"
)

// Open returns the driver, inactive, or nil on a Windows without XInput (a
// server may have none).
func Open(sink gamepad.Sink) gamepad.Driver {
	sys := load("xinput1_4.dll")
	if sys == nil {
		sys = load("xinput9_1_0.dll")
	}
	if sys == nil {
		return nil
	}
	return newDriver(sys, sink)
}

// ordinalGetStateEx is XInputGetStateEx in xinput1_4.dll, which has no name:
// XInputGetState with the Guide button.
const ordinalGetStateEx = 100

// dll is the system over XInput's functions. They work from any thread.
type dll struct{ getState, setState, getCapabilities uintptr }

// load loads a DLL of the system's folder, or returns nil. It stays loaded.
func load(file string) *dll {
	lib := windows.NewLazySystemDLL(file)
	get, set, caps := lib.NewProc("XInputGetState"), lib.NewProc("XInputSetState"), lib.NewProc("XInputGetCapabilities")
	if get.Find() != nil || set.Find() != nil || caps.Find() != nil {
		return nil
	}
	x := &dll{getState: get.Addr(), setState: set.Addr(), getCapabilities: caps.Addr()}
	if ex, err := windows.GetProcAddressByOrdinal(windows.Handle(lib.Handle()), ordinalGetStateEx); err == nil {
		x.getState = ex
	}
	return x
}

// ask returns XInput's answer for a slot, ERROR_DEVICE_NOT_CONNECTED without a
// pad. It does not allocate (SyscallN).
func (x *dll) ask(slot int, s *rawState) syscall.Errno {
	r, _, _ := syscall.SyscallN(x.getState, uintptr(slot), uintptr(unsafe.Pointer(s)))
	return syscall.Errno(r)
}

func (x *dll) state(slot int, s *rawState) bool { return x.ask(slot, s) == windows.ERROR_SUCCESS }

func (x *dll) subtype(slot int) uint8 {
	var caps struct { // XINPUT_CAPABILITIES
		typ, subtype uint8
		flags        uint16
		pad          rawPad
		low, high    uint16
	}
	syscall.SyscallN(x.getCapabilities, uintptr(slot), 0, uintptr(unsafe.Pointer(&caps)))
	return caps.subtype
}

func (x *dll) vibrate(slot int, low, high uint16) {
	v := [2]uint16{low, high} // XINPUT_VIBRATION
	syscall.SyscallN(x.setState, uintptr(slot), uintptr(unsafe.Pointer(&v)))
}
