package win32

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/kuronosu/tela/internal/platform"
)

// The screen kept on (platform contract v22, ADR-375): a power request, on
// Windows 7 and later.
//
// The older SetThreadExecutionState is one call less and would do on the UI
// thread, which is locked to the backend. But its state is the thread's, so
// two backends on one (tests) would end each other's, and it says nothing of
// why: the request carries the reason, which `powercfg /requests` shows.
//
// Two requests are set on it, as Chromium does: the display alone would let a
// computer whose screen is off by other means sleep. They end with the process
// at the latest. Wine 9's PowerCreateRequest is a stub that fails:
// ErrUnsupported.

// powerRequests are the POWER_REQUEST_TYPEs that are set.
var powerRequests = [...]struct {
	kind uintptr
	name string
}{{0, "PowerRequestDisplayRequired"}, {1, "PowerRequestSystemRequired"}}

// reasonContext is REASON_CONTEXT with a simple string. Its union also has
// room for the detailed form.
type reasonContext struct {
	version uint32
	flags   uint32
	reason  *uint16
	_       [2]uint32
	_       uintptr
}

var _ platform.AwakeDesktop = desktop{}

// KeepAwake: see platform.AwakeDesktop. Windows answers at once, so failed is
// never called.
func (d desktop) KeepAwake(on bool, reason string, _ func(error)) error {
	desk := &d.b.desk
	switch {
	case on == (desk.awakeEnd != nil):
		return nil
	case !on:
		desk.awakeEnd()
		return nil
	case d.b.closed:
		return errClosed
	}
	if reason == "" {
		reason = desk.strings.Get(platform.StringAwakeReason, "The app keeps the screen on")
	}
	h, err := powerRequest(reason)
	if err != nil {
		return err
	}
	desk.awakeEnd = func() {
		end := kernel32.NewProc("PowerClearRequest")
		for _, p := range powerRequests {
			end.Call(uintptr(h), p.kind)
		}
		_ = windows.CloseHandle(h)
		desk.awakeEnd = nil
	}
	return nil
}

// powerRequest returns a request that keeps the screen and the computer on
// until its handle is closed.
func powerRequest(reason string) (windows.Handle, error) {
	create, set := kernel32.NewProc("PowerCreateRequest"), kernel32.NewProc("PowerSetRequest")
	if !available(create) || !available(set) {
		return 0, fmt.Errorf("win32: KeepAwake needs Windows 7: %w", platform.ErrUnsupported)
	}
	const simpleString = 1 // POWER_REQUEST_CONTEXT_SIMPLE_STRING
	c := reasonContext{flags: simpleString, reason: utf16(reason)}
	r, _, e := create.Call(uintptr(unsafe.Pointer(&c)))
	h := windows.Handle(r)
	if h == 0 || h == windows.InvalidHandle {
		if e == syscall.Errno(windows.ERROR_CALL_NOT_IMPLEMENTED) {
			return 0, fmt.Errorf("win32: KeepAwake: this Windows has no power requests: %w", platform.ErrUnsupported)
		}
		return 0, winError("PowerCreateRequest", e)
	}
	for _, p := range powerRequests {
		if r, _, e := set.Call(uintptr(h), p.kind); r == 0 {
			_ = windows.CloseHandle(h)
			if e == syscall.Errno(windows.ERROR_NOT_SUPPORTED) { // a virtual machine without power states
				return 0, fmt.Errorf("win32: KeepAwake: this computer does not take a %s: %w", p.name, platform.ErrUnsupported)
			}
			return 0, winError("PowerSetRequest("+p.name+")", e)
		}
	}
	return h, nil
}
