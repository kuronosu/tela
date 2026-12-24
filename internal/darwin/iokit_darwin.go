//go:build darwin

package darwin

import "sync"

// IOKit's power assertions (pwr_mgt/IOPMLib.h, macOS 10.6), for the screen that
// an app keeps on. Opened on first use. They ask powerd, without a permission,
// and end with the process at the latest.

const frameworkIOKit = "/System/Library/Frameworks/IOKit.framework/IOKit"

const (
	// IOPMAssertPreventUserIdleDisplaySleep is
	// kIOPMAssertPreventUserIdleDisplaySleep, a CFSTR macro and no symbol. The
	// computer does not go into idle sleep either while the display is kept on.
	IOPMAssertPreventUserIdleDisplaySleep = "PreventUserIdleDisplaySleep"

	ioPMAssertionLevelOn = 255 // kIOPMAssertionLevelOn
)

var (
	// The names are CFStringRef, the IOPMAssertionID an uint32_t, and the
	// result an IOReturn (0: kIOReturnSuccess).
	ioPMAssertionCreateWithName func(assertionType ID, level uint32, name ID, id *uint32) int32
	ioPMAssertionRelease        func(id uint32) int32

	iokitOnce sync.Once
	iokitErr  error
)

// LoadIOKit opens IOKit and binds the power assertions, once.
func LoadIOKit() error {
	iokitOnce.Do(func() {
		iokitErr = loadOptional(frameworkIOKit, func(lib uintptr) {
			bind(&ioPMAssertionCreateWithName, lib, "IOPMAssertionCreateWithName")
			bind(&ioPMAssertionRelease, lib, "IOPMAssertionRelease")
		})
	})
	return iokitErr
}

// IOPMAssertionCreate makes an assertion of the type, with the name that
// `pmset -g assertions` shows, of at most 128 characters. status is an IOReturn,
// 0 on success. After LoadIOKit, inside an autorelease pool.
func IOPMAssertionCreate(assertionType, name string) (id uint32, status int32) {
	p := new(uint32) // on the heap, which does not move during the call
	status = ioPMAssertionCreateWithName(AutoString(assertionType), ioPMAssertionLevelOn, AutoString(name), p)
	return *p, status
}

// IOPMAssertionRelease ends an assertion. After LoadIOKit.
func IOPMAssertionRelease(id uint32) (status int32) { return ioPMAssertionRelease(id) }

// IOPMAssertionsByProcess returns the assertions of every process
// (IOPMCopyAssertionsByProcess), for tests: a dictionary (+1: Release it) of an
// NSArray for each pid, of dictionaries with an AssertType and an AssertName.
func IOPMAssertionsByProcess() (byPID ID, status int32, err error) {
	var list func(out *ID) int32
	if err := loadOptional(frameworkIOKit, func(lib uintptr) { bind(&list, lib, "IOPMCopyAssertionsByProcess") }); err != nil {
		return 0, 0, err
	}
	p := new(ID)
	status = list(p)
	return *p, status, nil
}
