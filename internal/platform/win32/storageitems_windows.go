package win32

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The files of a share sheet: StorageFiles, which Windows opens on threads of
// its own, and the collection of them that a DataPackage takes, made in Go since
// WinRT has no class for one. (A CF_HDROP that a DataPackage wraps with
// IDataObjectProvider would need neither, but Windows gives only its first 16
// files, and reads them on the UI thread.)

// Vtable indices (windows.storage.h, windows.foundation.collections.h).
const (
	vtStorageFromPath = 6 + 0 // GetFileFromPathAsync, GetFolderFromPathAsync

	vtIterableFirst      = 6 + 0 // IIterable<T>
	vtIteratorCurrent    = 6 + 0 // IIterator<T>
	vtIteratorHasCurrent = 6 + 1
	vtIteratorMoveNext   = 6 + 2
	vtIteratorGetMany    = 6 + 3
)

// eBounds is E_BOUNDS (winerror.h).
const eBounds = 0x8000000B

// storageItems are the IStorageItems of some paths, while they open.
type storageItems struct {
	mu       sync.Mutex
	items    []comObject
	left     int // paths that have not answered
	err      error
	released bool
}

// open opens paths, absolute ones, and calls ready once, when it has them all or
// one failed: on any thread, or at once. With WinRT.
func (c *storageItems) open(paths []string, ready func()) {
	c.items, c.left = make([]comObject, len(paths)), len(paths)
	for i, p := range paths {
		openStorageItem(p, false, func(item comObject, err error) {
			if c.put(i, item, err) {
				ready()
			}
		})
	}
}

// openStorageItem calls f with the IStorageItem of a file, or of a folder, which
// f releases: on any thread, or at once.
func openStorageItem(path string, folder bool, f func(item comObject, err error)) {
	class, statics, handler := storageFileRuntimeClass, iidStrStorageFileStatics, iidStrFileOpenedHandler
	if folder {
		class, statics, handler = storageFolderRuntimeClass, iidStrStorageFolderStatics, iidStrFolderOpenedHandler
	}
	id := guidOf(statics)
	factory, err := activationFactory(class, &id)
	if err != nil {
		f(0, err)
		return
	}
	defer factory.release()
	h, err := newHString(filepath.Clean(path)) // it takes no slashes
	if err != nil {
		f(0, err)
		return
	}
	defer h.free()
	what := fmt.Sprintf("the file %q", path)
	var op comObject
	if hr := factory.call(vtStorageFromPath, uintptr(h), uintptr(unsafe.Pointer(&op))); hr < 0 {
		f(0, hresultError(what, hr))
		return
	}
	whenDone(op, handler, what, func(file comObject, err error) {
		if !folder && errors.Is(err, windows.ERROR_INVALID_PARAMETER) { // its answer for a folder
			openStorageItem(path, true, f)
			return
		}
		if err != nil {
			f(0, err)
			return
		}
		defer file.release()
		id := guidOf(iidStrStorageItem)
		item, hr := file.query(&id)
		if hr < 0 {
			f(0, hresultError(what, hr))
			return
		}
		f(item, nil)
	})
}

// put takes the answer for path i, and reports whether there is nothing more to
// wait for.
func (c *storageItems) put(i int, item comObject, err error) (ready bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.left--
	if c.released || c.err != nil {
		item.release()
		return false
	}
	c.items[i], c.err = item, err
	return err != nil || c.left == 0
}

// take returns the collection of the items, with one reference, the caller's, or
// why there is none. After ready.
func (c *storageItems) take() (*comServer, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return nil, c.err
	}
	items := c.items
	c.items = nil
	return newStorageIterable(items), nil
}

// release lets go of the items, also of those that come later.
func (c *storageItems) release() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, item := range c.items {
		item.release()
	}
	c.items, c.released = nil, true
}

// storageIterator is where an IIterator<IStorageItem> is. WinRT has one caller
// at a time for it.
type storageIterator struct {
	items []comObject // the collection's, which the iterator holds
	at    int
}

var storageVtbls struct {
	sync.Once
	iterable [7]uintptr
	iterator [10]uintptr
}

func initStorageVtbls() {
	storageVtbls.Do(func() {
		qi, addRef, release := syscall.NewCallback(comQueryInterface), syscall.NewCallback(comAddRef), syscall.NewCallback(comRelease)
		// What IInspectable tells is for debuggers and languages without types.
		iids := syscall.NewCallback(func(_, _, _ uintptr) uintptr { return eNotImpl })
		other := syscall.NewCallback(func(_, _ uintptr) uintptr { return eNotImpl })
		storageVtbls.iterable = [7]uintptr{qi, addRef, release, iids, other, other,
			vtIterableFirst: syscall.NewCallback(storageFirst)}
		storageVtbls.iterator = [10]uintptr{qi, addRef, release, iids, other, other,
			vtIteratorCurrent:    syscall.NewCallback(storageCurrent),
			vtIteratorHasCurrent: syscall.NewCallback(storageHasCurrent),
			vtIteratorMoveNext:   syscall.NewCallback(storageMoveNext),
			vtIteratorGetMany:    syscall.NewCallback(storageGetMany)}
	})
}

// newStorageIterable returns an IIterable<IStorageItem>, which takes the
// references of items.
func newStorageIterable(items []comObject) *comServer {
	initStorageVtbls()
	return newComServer(&storageVtbls.iterable[0], []guid{guidOf(iidStrStorageItems), guidOf(iidStrInspectable), iidAgileObject}, items, func() {
		for _, item := range items {
			item.release()
		}
	})
}

// storageFirst is IIterable::First(IIterator** first).
func storageFirst(this, out uintptr) uintptr {
	s := comServerOf(this)
	if s == nil || out == 0 {
		return ePointer
	}
	s.addRef()
	it := newComServer(&storageVtbls.iterator[0], []guid{guidOf(iidStrStorageItemsIterator), guidOf(iidStrInspectable), iidAgileObject},
		&storageIterator{items: s.impl.([]comObject)}, func() { s.release() })
	*(*uintptr)(ptrFromUintptr(out)) = it.ptr()
	return sOK
}

// storageCurrent is IIterator::get_Current(IStorageItem** item).
func storageCurrent(this, out uintptr) uintptr {
	s := comServerOf(this)
	if s == nil || out == 0 {
		return ePointer
	}
	it := s.impl.(*storageIterator)
	*(*uintptr)(ptrFromUintptr(out)) = 0
	if it.at == len(it.items) {
		return eBounds
	}
	it.copyTo(out, 1)
	return sOK
}

// storageHasCurrent is IIterator::get_HasCurrent(boolean* has).
func storageHasCurrent(this, out uintptr) uintptr {
	s := comServerOf(this)
	if s == nil || out == 0 {
		return ePointer
	}
	it := s.impl.(*storageIterator)
	*(*bool)(ptrFromUintptr(out)) = it.at < len(it.items)
	return sOK
}

// storageMoveNext is IIterator::MoveNext(boolean* has).
func storageMoveNext(this, out uintptr) uintptr {
	s := comServerOf(this)
	if s == nil || out == 0 {
		return ePointer
	}
	it := s.impl.(*storageIterator)
	it.at = min(it.at+1, len(it.items))
	*(*bool)(ptrFromUintptr(out)) = it.at < len(it.items)
	return sOK
}

// storageGetMany is IIterator::GetMany(UINT32 capacity, IStorageItem** items,
// UINT32* actual).
func storageGetMany(this, capacity, out, actual uintptr) uintptr {
	s := comServerOf(this)
	if s == nil || out == 0 || actual == 0 {
		return ePointer
	}
	it := s.impl.(*storageIterator)
	n := int(min(uint32(capacity), uint32(len(it.items)-it.at)))
	it.copyTo(out, n)
	it.at += n
	*(*uint32)(ptrFromUintptr(actual)) = uint32(n)
	return sOK
}

// copyTo gives the next n items to the array at out, with a reference each.
func (it *storageIterator) copyTo(out uintptr, n int) {
	for i, item := range it.items[it.at : it.at+n] {
		item.call(vtAddRef)
		*(*uintptr)(ptrFromUintptr(out + uintptr(i)*unsafe.Sizeof(out))) = uintptr(item)
	}
}
