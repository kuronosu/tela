package win32

import (
	"sync"
	"syscall"
	"unsafe"
)

// What the services over WinRT share, on top of the toasts' plumbing
// (toast_windows.go).

// delegate is a handler added to an event of a WinRT object.
type delegate struct {
	server *comServer
	token  int64
}

var delegateVtbl struct {
	sync.Once
	fns [4]uintptr // IUnknown + Invoke
}

// add adds a handler to the event of o whose add_ method is vt. iid is the
// ID of the handler's type, a TypedEventHandler. f is called with the event's
// arguments, which are WinRT's, on any thread: it must not block. keep, if it is
// not 0, lives until no call of f can come.
func (h *delegate) add(o comObject, vt int, iid string, keep comObject, f func(args comObject)) int32 {
	delegateVtbl.Do(func() {
		delegateVtbl.fns = [4]uintptr{
			syscall.NewCallback(comQueryInterface),
			syscall.NewCallback(comAddRef),
			syscall.NewCallback(comRelease),
			syscall.NewCallback(delegateInvoke),
		}
	})
	h.server = newComServer(&delegateVtbl.fns[0], []guid{guidOf(iid), iidAgileObject}, f, keep.release)
	if keep != 0 {
		keep.call(vtAddRef)
	}
	hr := o.call(vt, h.server.ptr(), uintptr(unsafe.Pointer(&h.token)))
	if hr < 0 {
		h.server.release()
		h.server = nil
	}
	return hr
}

// remove removes the handler with the event's remove_ method, if it was added.
func (h *delegate) remove(o comObject, vt int) {
	if h.server != nil {
		o.call(vt, tokenArgs(h.token)...)
		h.server.release()
		h.server = nil
	}
}

// delegateInvoke is ITypedEventHandler::Invoke(sender, args).
func delegateInvoke(this, _, args uintptr) uintptr {
	if s := comServerOf(this); s != nil {
		s.impl.(func(comObject))(comObject(args))
	}
	return sOK
}

// property returns the object that the get_ method vt of o answers, which the
// caller releases; 0 for none.
func (o comObject) property(vt int) comObject {
	var p comObject
	if o.call(vt, uintptr(unsafe.Pointer(&p))) < 0 {
		return 0
	}
	return p
}
