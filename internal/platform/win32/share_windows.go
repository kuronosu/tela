package win32

import (
	"errors"
	"fmt"
	"strings"
	"unsafe"

	"github.com/kuronosu/tela/internal/platform"
)

// The share sheet (platform contract v22, ADR-375): the DataTransferManager of a
// window, over WinRT.
//
//   - The sheet asks for the data once it shows (DataRequested), and has only a
//     moment for the answer. So the DataPackage is made first, which also
//     returns what is wrong with it, and the handler hands it over.
//   - Outcome. ShareCompleted and ShareCanceled of the package tell it. The
//     first versions of Windows 10 lack the second (IDataPackage4): nobody
//     would tell there of a sheet that the user closed, and done must be
//     called, so it is ErrUnsupported, as where there is no WinRT or no sheet
//     (Wine).
//   - Files. Windows opens each one in its own time (storageitems_windows.go),
//     a network's in seconds. The sheet shows once they are all open, so that
//     none does for a file that is not there: done gets that error. The package
//     then holds the open files, and nobody asks the app for them again.
//   - Threads. The handlers may be called on any: they push to the inbox, and
//     the UI thread calls done.
//   - Windows shows one sheet at a time: the one before counts as canceled when
//     another is asked for.

// wmTelaShare is posted to the message-only window when something comes for the
// sheet.
const wmTelaShare = 0x8000 + 0x46

// Vtable indices (shobjidl_core.h, windows.applicationmodel.datatransfer.h,
// windows.foundation.h).
const (
	vtTransferGetForWindow = 3 // IDataTransferManagerInterop, an IUnknown
	vtTransferShowShareUI  = 4

	vtTransferAddDataRequested    = 6 + 0 // IDataTransferManager
	vtTransferRemoveDataRequested = 6 + 1

	vtRequestedArgsRequest = 6 + 0 // IDataRequestedEventArgs
	vtRequestPutData       = 6 + 1 // IDataRequest

	vtPackageProperties    = 6 + 1 // IDataPackage
	vtPackageSetText       = 6 + 10
	vtPackageSetItems      = 6 + 16 // SetStorageItemsReadOnly
	vtPackage2SetAppLink   = 6 + 0  // IDataPackage2
	vtPackage2SetWebLink   = 6 + 1
	vtPackageAddOutcome    = 6 + 0 // IDataPackage3's ShareCompleted, IDataPackage4's ShareCanceled
	vtPackageRemoveOutcome = 6 + 1
	vtPropertySetPutTitle  = 6 + 1 // IDataPackagePropertySet

	vtUriFactoryCreateUri = 6 + 0 // IUriRuntimeClassFactory
)

// sharer is what the sheets of the app need, on the UI thread.
type sharer struct {
	b       *Backend
	interop comObject // IDataTransferManagerInterop
	inbox   uiInbox[shareAnswer]
	now     *sharing // the last sheet, until its outcome
}

// shareAnswer is the outcome of a sheet.
type shareAnswer struct {
	of     *sharing
	shared bool
}

// sharing is one sheet.
type sharing struct {
	hwnd uintptr
	s    platform.Share
	done func(bool, error)

	files                          *storageItems // nil without files
	data, manager, data3, data4    comObject
	requested, completed, canceled delegate
}

var _ platform.ShareDesktop = desktop{}

// Share: see platform.ShareDesktop.
func (d desktop) Share(s platform.Share, done func(shared bool, err error)) error {
	if done == nil {
		panic("win32: Share called with a nil callback; pass a func(shared bool, err error)")
	}
	if err := platform.CheckShare(s); err != nil {
		return err
	}
	if d.b.closed {
		return errClosed
	}
	h := &sharing{hwnd: ownerOf(s.Parent), s: s, done: done}
	for _, w := range d.b.loop.Windows() {
		if s.Parent == nil && (h.hwnd == 0 || w.focused) {
			h.hwnd = w.hwnd
		}
	}
	if h.hwnd == 0 {
		return errors.New("win32: Share needs an open window: the sheet belongs to one")
	}
	if s.Title == "" {
		h.s.Title = platform.DefaultAppID() // Windows shows no sheet without one
	}
	desk := &d.b.desk
	sh, _ := desk.sharer.(*sharer)
	if sh == nil {
		var err error
		if sh, err = d.b.openSharer(); err != nil {
			return fmt.Errorf("win32: Share: %w: %w", err, platform.ErrUnsupported)
		}
		desk.sharer, desk.shareAnswers, desk.shareEnd = sh, sh.answers, sh.end
	}
	return sh.share(h)
}

// openSharer gets what gives the DataTransferManager of a window.
func (b *Backend) openSharer() (*sharer, error) {
	if err := b.desk.joinWinRT(); err != nil {
		return nil, err
	}
	iid := guidOf(iidStrTransferManagerInterop)
	interop, err := activationFactory(transferManagerRuntimeClass, &iid)
	if err != nil {
		procRoUninitialize.Call()
		return nil, err
	}
	sh := &sharer{b: b, interop: interop}
	sh.inbox.hwnd, sh.inbox.msg = b.msgHwnd, wmTelaShare
	return sh, nil
}

// end lets go of the sheet when Run returns: done is not called any more.
func (sh *sharer) end() {
	sh.inbox.close()
	if sh.now != nil {
		sh.now.release()
	}
	sh.interop.release()
	procRoUninitialize.Call()
	d := &sh.b.desk
	d.sharer, d.shareAnswers, d.shareEnd = nil, nil, nil
}

// share shows the sheet of h. An outcome may come while it does: calls to
// another process dispatch messages.
func (sh *sharer) share(h *sharing) error {
	if sh.now != nil {
		sh.finish(sh.now, false, nil)
	}
	sh.now = h
	err := sh.prepare(h)
	if err == nil && sh.now == h {
		if len(h.s.Files) > 0 {
			calls := &sh.b.calls().inbox
			h.files = &storageItems{}
			h.files.open(h.s.Files, func() { calls.push(func() { sh.opened(h) }) })
			return nil
		}
		err = sh.show(h)
	}
	if sh.now != h {
		h.release() // of what came after its end
		return nil
	}
	if err != nil {
		h.release()
		sh.now = nil
	}
	return err
}

// opened gives the files of h to its package, now that Windows opened them, and
// shows the sheet. UI thread.
func (sh *sharer) opened(h *sharing) {
	if sh.now != h {
		return // another was asked for meanwhile
	}
	items, err := h.files.take()
	if err == nil {
		hr := h.data.call(vtPackageSetItems, items.ptr())
		items.release()
		if hr < 0 {
			err = hresultError("DataPackage.SetStorageItems", hr)
		} else {
			err = sh.show(h)
		}
	}
	if err != nil && sh.now == h {
		sh.finish(h, false, err)
	}
}

// prepare makes the package, all but its files, and what the sheet asks.
func (sh *sharer) prepare(h *sharing) error {
	data, err := sharePackage(h.s)
	if err != nil {
		return err
	}
	h.data = data
	outcome := func(d *delegate, iid, handler string, shared bool) (comObject, error) {
		id := guidOf(iid)
		o, hr := data.query(&id)
		if hr < 0 {
			return 0, fmt.Errorf("win32: Share: this Windows does not tell what became of the sheet: %w", platform.ErrUnsupported)
		}
		if hr := d.add(o, vtPackageAddOutcome, handler, 0, func(comObject) { sh.inbox.push(shareAnswer{of: h, shared: shared}) }); hr < 0 {
			return o, hresultError("the outcome of a DataPackage", hr)
		}
		return o, nil
	}
	if h.data3, err = outcome(&h.completed, iidStrDataPackage3, iidStrShareCompletedHandler, true); err != nil {
		return err
	}
	if h.data4, err = outcome(&h.canceled, iidStrDataPackage4, iidStrShareCanceledHandler, false); err != nil {
		return err
	}
	id := guidOf(iidStrTransferManager)
	if hr := sh.interop.call(vtTransferGetForWindow, h.hwnd, uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&h.manager))); hr < 0 {
		return hresultError("DataTransferManager.GetForWindow", hr)
	}
	if hr := h.requested.add(h.manager, vtTransferAddDataRequested, iidStrDataRequestedHandler, data, func(args comObject) { giveData(args, data) }); hr < 0 {
		return hresultError("DataRequested", hr)
	}
	return nil
}

// show shows the sheet.
func (sh *sharer) show(h *sharing) error {
	if hr := sh.interop.call(vtTransferShowShareUI, h.hwnd); hr < 0 {
		return hresultError("ShowShareUIForWindow", hr)
	}
	return nil
}

// giveData answers DataRequested with the IDataPackage data.
func giveData(args, data comObject) {
	if r := args.property(vtRequestedArgsRequest); r != 0 {
		r.call(vtRequestPutData, uintptr(data))
		r.release()
	}
}

// answers takes the outcomes that came. UI thread.
func (sh *sharer) answers() {
	for _, a := range sh.inbox.take() {
		if a.of == sh.now { // no other was asked for meanwhile
			sh.finish(a.of, a.shared, nil)
		}
	}
}

// finish tells the outcome of h, in the next pass.
func (sh *sharer) finish(h *sharing, shared bool, err error) {
	if sh.now == h {
		sh.now = nil
	}
	h.release()
	sh.b.answer(func() { h.done(shared, err) })
	sh.b.notify()
}

// release takes the handlers of h away. Windows holds that of DataRequested,
// and so the package, until the window shares again.
func (h *sharing) release() {
	h.requested.remove(h.manager, vtTransferRemoveDataRequested)
	h.completed.remove(h.data3, vtPackageRemoveOutcome)
	h.canceled.remove(h.data4, vtPackageRemoveOutcome)
	if h.files != nil {
		h.files.release()
	}
	for _, o := range []*comObject{&h.data, &h.manager, &h.data3, &h.data4} {
		o.release()
		*o = 0
	}
}

// sharePackage returns the IDataPackage of s, without its files.
func sharePackage(s platform.Share) (_ comObject, err error) {
	inst, err := activateInstance(dataPackageRuntimeClass)
	if err != nil {
		return 0, err
	}
	defer inst.release()
	id := guidOf(iidStrDataPackage)
	data, hr := inst.query(&id)
	if hr < 0 {
		return 0, hresultError("IDataPackage", hr)
	}
	defer func() {
		if err != nil {
			data.release()
		}
	}()
	// putText calls a method that takes a string.
	putText := func(o comObject, vt int, what, text string) error {
		h, err := newHString(text)
		if err != nil {
			return err
		}
		defer h.free()
		if hr := o.call(vt, uintptr(h)); hr < 0 {
			return hresultError(what, hr)
		}
		return nil
	}
	set := data.property(vtPackageProperties)
	if set == 0 {
		return 0, errors.New("win32: a DataPackage has no properties")
	}
	defer set.release()
	if err := putText(set, vtPropertySetPutTitle, "the title of a DataPackage", s.Title); err != nil {
		return 0, err
	}
	if s.Text != "" {
		if err := putText(data, vtPackageSetText, "DataPackage.SetText", s.Text); err != nil {
			return 0, err
		}
	}
	if s.URL != "" {
		if err := putLink(data, s.URL); err != nil {
			return 0, err
		}
	}
	return data, nil
}

// putLink puts url in data: as a web link, or as an app's for the other schemes.
func putLink(data comObject, url string) error {
	id := guidOf(iidStrUriFactory)
	factory, err := activationFactory(uriRuntimeClass, &id)
	if err != nil {
		return err
	}
	defer factory.release()
	text, err := newHString(url)
	if err != nil {
		return err
	}
	defer text.free()
	var uri comObject
	if hr := factory.call(vtUriFactoryCreateUri, uintptr(text), uintptr(unsafe.Pointer(&uri))); hr < 0 {
		return hresultError(fmt.Sprintf("the URL %q", url), hr)
	}
	defer uri.release()
	id = guidOf(iidStrDataPackage2)
	data2, hr := data.query(&id)
	if hr < 0 {
		return hresultError("IDataPackage2", hr)
	}
	defer data2.release()
	vt := vtPackage2SetAppLink
	if scheme, _, _ := strings.Cut(strings.ToLower(url), ":"); scheme == "https" || scheme == "http" {
		vt = vtPackage2SetWebLink
	}
	if hr := data2.call(vt, uintptr(uri)); hr < 0 {
		return hresultError("DataPackage.SetWebLink", hr)
	}
	return nil
}
