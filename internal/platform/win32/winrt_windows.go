package win32

import (
	"context"
	"runtime"
	"sync"
	"syscall"
	"time"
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

// newDelegate returns a handler of the type iid with one reference, the
// caller's. f is called with the second argument of its Invoke, which is
// WinRT's, on any thread; final runs when the last reference goes.
func newDelegate(iid string, f func(arg comObject), final func()) *comServer {
	delegateVtbl.Do(func() {
		delegateVtbl.fns = [4]uintptr{
			syscall.NewCallback(comQueryInterface),
			syscall.NewCallback(comAddRef),
			syscall.NewCallback(comRelease),
			syscall.NewCallback(delegateInvoke),
		}
	})
	return newComServer(&delegateVtbl.fns[0], []guid{guidOf(iid), iidAgileObject}, f, final)
}

// add adds a handler to the event of o whose add_ method is vt. iid is the
// ID of the handler's type, a TypedEventHandler. f is called with the event's
// arguments, which are WinRT's, on any thread: it must not block. keep, if it is
// not 0, lives until no call of f can come.
func (h *delegate) add(o comObject, vt int, iid string, keep comObject, f func(args comObject)) int32 {
	h.server = newDelegate(iid, f, keep.release)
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

// remove removes the handler with the event's remove_ method, if it was added,
// whose answer it returns.
func (h *delegate) remove(o comObject, vt int) (hr int32) {
	if h.server != nil {
		hr = o.call(vt, tokenArgs(h.token)...)
		h.server.release()
		h.server = nil
	}
	return hr
}

// delegateInvoke is ITypedEventHandler::Invoke(sender, args), and
// IAsyncOperationCompletedHandler::Invoke(operation, status).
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

// inMTA runs f on a new thread in WinRT's multithreaded apartment, where it may
// wait, and returns when it did.
func inMTA(f func() error) error {
	const roInitMultiThreaded = 1
	return onRoThread(roInitMultiThreaded, f)
}

// onRoThread runs f on a new thread in an apartment of WinRT, and returns when
// it did.
func onRoThread(apartment uintptr, f func() error) error {
	done := make(chan error, 1)
	go func() {
		// Never unlocked: the thread ends with the goroutine.
		runtime.LockOSThread()
		r, _, _ := procRoInitialize.Call(apartment)
		if hr := int32(uint32(r)); hr < 0 {
			done <- hresultError("RoInitialize", hr)
			return
		}
		defer procRoUninitialize.Call()
		done <- f()
	}()
	return <-done
}

const (
	iidStrAsyncInfo = "00000036-0000-0000-c000-000000000046" // IAsyncInfo

	vtAsyncInfoStatus    = 6 + 1
	vtAsyncInfoErrorCode = 6 + 2
	vtAsyncInfoCancel    = 6 + 3
	vtAsyncPutCompleted  = 6 + 0 // IAsyncOperation<T>
	vtAsyncGetResults    = 6 + 2
)

// await waits for an IAsyncOperation, or cancels it when ctx is done, and has it
// put its result in result. It asks for the status every few milliseconds, which
// spares a handler type for each T. Not on the UI thread.
func await(ctx context.Context, op comObject, what string, result unsafe.Pointer) error {
	id := guidOf(iidStrAsyncInfo)
	info, hr := op.query(&id)
	if hr < 0 {
		return hresultError(what, hr)
	}
	defer info.release()
	const started, completed, failed = 0, 1, 3 // AsyncStatus
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		var status, code int32
		if hr := info.call(vtAsyncInfoStatus, uintptr(unsafe.Pointer(&status))); hr < 0 {
			return hresultError(what, hr)
		}
		switch status {
		case started:
			select {
			case <-tick.C:
				continue
			case <-ctx.Done():
				info.call(vtAsyncInfoCancel)
				return ctx.Err()
			}
		case completed:
			if hr := op.call(vtAsyncGetResults, uintptr(result)); hr < 0 {
				return hresultError(what, hr)
			}
			return nil
		case failed:
			info.call(vtAsyncInfoErrorCode, uintptr(unsafe.Pointer(&code)))
			return hresultError(what, code)
		}
		return hresultError(what, hrCanceled)
	}
}

// whenDone takes op, an IAsyncOperation of an object, and calls f once with its
// result, which f releases, or with why there is none: when it ends, on any
// thread, or at once. iid is the ID of the handler's type, an
// AsyncOperationCompletedHandler.
func whenDone(op comObject, iid, what string, f func(result comObject, err error)) {
	// The operation lets go of the handler, and so of itself, once it called it.
	h := newDelegate(iid, func(comObject) {
		var r comObject
		if hr := op.call(vtAsyncGetResults, uintptr(unsafe.Pointer(&r))); hr < 0 {
			f(0, hresultError(what, hr))
			return
		}
		f(r, nil)
	}, op.release)
	hr := op.call(vtAsyncPutCompleted, h.ptr())
	h.release()
	if hr < 0 {
		f(0, hresultError(what, hr))
	}
}
