package mfapi

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// GUID names an interface, an attribute or a format.
type GUID = windows.GUID

// Object is a COM interface pointer: its first word points to its vtable, and a
// method is called by its index there.
type Object uintptr

// The methods of IUnknown, which every interface starts with.
const (
	unkQueryInterface = 0
	unkAddRef         = 1
	unkRelease        = 2
)

// Call calls the method of that index. Like LazyProc.Call it is marked
// uintptrescapes: what a pointer converted in the call points to is on the heap and
// alive until it returns.
//
//go:uintptrescapes
func (o Object) Call(method uintptr, args ...uintptr) HRESULT {
	var all [8]uintptr
	if len(args) >= len(all) {
		panic("mfapi: too many arguments") // the callee takes them off the stack on 386
	}
	all[0] = uintptr(o)
	n := 1 + copy(all[1:], args)
	vtbl := *(*unsafe.Pointer)(Pointer(uintptr(o)))
	fn := *(*uintptr)(unsafe.Add(vtbl, method*unsafe.Sizeof(method)))
	r, _, _ := syscall.SyscallN(fn, all[:n]...)
	return HRESULT(uint32(r))
}

// AddRef takes one more reference.
func (o Object) AddRef() { o.Call(unkAddRef) }

// Release gives a reference back. It does nothing with the zero Object.
func (o Object) Release() {
	if o != 0 {
		o.Call(unkRelease)
	}
}

// Query returns another interface of the object, to release, and 0 if it has none.
func (o Object) Query(iid *GUID) (p Object) {
	if o.Call(unkQueryInterface, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&p))).Failed() {
		return 0
	}
	return p
}

// Pointer converts an address that the system returned (memory Go does not manage)
// without tripping vet's unsafeptr check.
func Pointer(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }
