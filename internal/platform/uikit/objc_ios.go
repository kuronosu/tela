//go:build cgobindings

package uikit

import (
	"errors"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

type (
	cgPoint struct{ X, Y float64 }
	cgRect  struct{ X, Y, W, H float64 }
	insets  struct{ Top, Left, Bottom, Right float64 }
	// frameRates is CAFrameRateRange.
	frameRates struct{ Min, Max, Preferred float32 }
)

// The C functions the backend calls.
var (
	uiApplicationMain func(argc int32, argv unsafe.Pointer, principal, delegate objc.ID) int32
	reduceMotion      func() bool
	darkerColors      func() bool

	dispatchAsync func(queue, context, work uintptr)
	mainQueue     uintptr

	// The run loop knows its common modes by this very string: one with the
	// same text is another mode, which never runs.
	commonModes objc.ID

	cfDataCreate      func(alloc uintptr, bytes unsafe.Pointer, n int) uintptr
	cfRelease         func(uintptr)
	cgSRGB            uintptr
	cgProviderWithCF  func(data uintptr) uintptr
	cgProviderRelease func(uintptr)
	cgImageRelease    func(uintptr)
	// The last three arguments travel on the stack, where Apple packs them
	// by size and purego does not: they are always zero.
	cgImageCreate func(w, h, bitsPerComponent, bitsPerPixel, bytesPerRow, space, bitmapInfo, provider, decode, interpolate, intent uintptr) uintptr
)

const frameworks = "/System/Library/Frameworks/"

// load binds the frameworks.
func load() error {
	open := func(name string) uintptr {
		h, err := purego.Dlopen(frameworks+name+".framework/"+name, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		loadErr = errors.Join(loadErr, err)
		return h
	}
	ui, cg, cf := open("UIKit"), open("CoreGraphics"), open("CoreFoundation")
	open("QuartzCore")
	open("Foundation")
	if loadErr != nil {
		return loadErr
	}
	bind := func(fn any, lib uintptr, name string) {
		p, err := purego.Dlsym(lib, name)
		if err != nil {
			loadErr = errors.Join(loadErr, err)
			return
		}
		purego.RegisterFunc(fn, p)
	}
	bind(&uiApplicationMain, ui, "UIApplicationMain")
	bind(&reduceMotion, ui, "UIAccessibilityIsReduceMotionEnabled")
	bind(&darkerColors, ui, "UIAccessibilityDarkerSystemColorsEnabled")
	loadAccess(func(fn any, name string) { bind(fn, ui, name) })
	bind(&cfDataCreate, cf, "CFDataCreate")
	bind(&cfRelease, cf, "CFRelease")
	bind(&cgProviderWithCF, cg, "CGDataProviderCreateWithCFData")
	bind(&cgProviderRelease, cg, "CGDataProviderRelease")
	bind(&cgImageCreate, cg, "CGImageCreate")
	bind(&cgImageRelease, cg, "CGImageRelease")
	bind(&dispatchAsync, purego.RTLD_DEFAULT, "dispatch_async_f")
	if q, err := purego.Dlsym(purego.RTLD_DEFAULT, "_dispatch_main_q"); err == nil {
		mainQueue = q // the queue itself, not a pointer to it
	} else {
		loadErr = errors.Join(loadErr, err)
	}
	if p, err := purego.Dlsym(cf, "kCFRunLoopCommonModes"); err == nil {
		commonModes = *(*objc.ID)(cptr(p))
	} else {
		loadErr = errors.Join(loadErr, err)
	}
	var space func(name uintptr) uintptr
	bind(&space, cg, "CGColorSpaceCreateWithName")
	if p, err := purego.Dlsym(cg, "kCGColorSpaceSRGB"); err == nil && space != nil {
		cgSRGB = space(*(*uintptr)(cptr(p)))
	} else {
		loadErr = errors.Join(loadErr, err)
	}
	return loadErr
}

var loadErr error

// cptr is the address p of memory that is not Go's.
func cptr(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

func sel(name string) objc.SEL { return objc.RegisterName(name) }

func class(name string) objc.ID { return objc.ID(objc.GetClass(name)) }

// send is for messages outside the paths of a frame: it looks the selector up.
func send(id objc.ID, name string, args ...any) objc.ID { return id.Send(sel(name), args...) }

func nsString(s string) objc.ID { return send(class("NSString"), "stringWithUTF8String:", s) }

func goString(s objc.ID) string {
	if s == 0 {
		return ""
	}
	return objc.Send[string](s, sel("UTF8String"))
}
