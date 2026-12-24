//go:build android && cgobindings

package android

import "C"

import "unsafe"

// The system's functions, bound by name: no headers and no C compiler.

//cgo:func aWindowFromSurface C.ANativeWindow_fromSurface "libandroid.so"
//cgo:func aWindowAcquire C.ANativeWindow_acquire "libandroid.so"
//cgo:func aWindowRelease C.ANativeWindow_release "libandroid.so"
//cgo:func aWindowSetGeometry C.ANativeWindow_setBuffersGeometry "libandroid.so"
//cgo:func aWindowLock C.ANativeWindow_lock "libandroid.so"
//cgo:func aWindowPost C.ANativeWindow_unlockAndPost "libandroid.so"
//cgo:func aLog C.__android_log_write "liblog.so"
//cgo:func cGetenv C.getenv libc

func aWindowFromSurface(env, surface unsafe.Pointer) unsafe.Pointer
func aWindowAcquire(w unsafe.Pointer)
func aWindowRelease(w unsafe.Pointer)
func aWindowSetGeometry(w unsafe.Pointer, width, height, format int32) int32
func aWindowLock(w, buffer, dirty unsafe.Pointer) int32
func aWindowPost(w unsafe.Pointer) int32
func aLog(prio int32, tag, text unsafe.Pointer) int32
func cGetenv(name unsafe.Pointer) unsafe.Pointer

// aBuffer is ANativeWindow_Buffer.
type aBuffer struct {
	width, height, stride, format int32 // stride in pixels
	bits                          uintptr
	reserved                      [6]uint32
}

const formatRGBX = 2 // WINDOW_FORMAT_RGBX_8888: the window is opaque

func cstr(s string) unsafe.Pointer { return unsafe.Pointer(&append([]byte(s), 0)[0]) }

// getenv reads the C library's environment, which the Activity sets before it
// loads the program; Go's own is a copy of the one the process started with.
func getenv(name string) string {
	p := cGetenv(cstr(name))
	if p == nil {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(p, n)) != 0 {
		n++
	}
	return string(unsafe.Slice((*byte)(p), n))
}
