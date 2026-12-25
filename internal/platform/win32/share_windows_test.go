package win32

import (
	"errors"
	"io/fs"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/kuronosu/tela/internal/platform"
)

// No test here shows the share sheet: it would wait for a user.

// TestSharePackage makes the package of a share with the real Windows and reads
// from its view what a program that takes it would.
func TestSharePackage(t *testing.T) {
	b := serviceBackend(t)
	if err := b.desk.joinWinRT(); err != nil {
		t.Fatal(err)
	}
	defer procRoUninitialize.Call()
	if o, err := activateInstance(dataPackageRuntimeClass); err != nil && inWine() {
		t.Skipf("Wine limitation: it has no DataPackage (%v)", err)
	} else {
		o.release()
	}
	format := func(iid string, vt int) hstring {
		t.Helper()
		id := guidOf(iid)
		f, err := activationFactory("Windows.ApplicationModel.DataTransfer.StandardDataFormats", &id)
		if err != nil {
			t.Fatal(err)
		}
		defer f.release()
		var h hstring
		if hr := f.call(vt, uintptr(unsafe.Pointer(&h))); hr < 0 {
			t.Fatal(hresultError("StandardDataFormats", hr))
		}
		return h
	}
	const statics, statics2 = "7ed681a1-a880-40c9-b4ed-0bee1e15f549", "42a254f4-9d76-42e8-861b-47c25dd0cf71"
	formats := map[string]hstring{"text": format(statics, 6), "web": format(statics2, 6), "app": format(statics2, 7)}
	for _, tc := range []struct {
		s    platform.Share
		want map[string]bool
	}{
		{platform.Share{Title: "Título — ñ"}, nil},
		{platform.Share{Title: "Text", Text: "a text"}, map[string]bool{"text": true}},
		{platform.Share{Title: "Both", Text: "a text", URL: "https://telaui.dev/ñ?a=1#b"}, map[string]bool{"text": true, "web": true}},
		{platform.Share{Title: "App", URL: "tela-notes://new"}, map[string]bool{"app": true}},
	} {
		data, err := sharePackage(tc.s)
		if err != nil {
			t.Errorf("%+v: %v", tc.s, err)
			continue
		}
		view := data.property(6 + 0) // GetView
		set := view.property(6 + 0)
		var title hstring
		set.call(6+0, uintptr(unsafe.Pointer(&title)))
		if got := title.String(); got != tc.s.Title {
			t.Errorf("the title is %q, want %q", got, tc.s.Title)
		}
		title.free()
		for name, f := range formats {
			var has bool
			if hr := view.call(6+4, uintptr(f), uintptr(unsafe.Pointer(&has))); hr < 0 || has != tc.want[name] {
				t.Errorf("%+v: the package has %s: %v, want %v (%s)", tc.s, name, has, tc.want[name], hresultString(hr))
			}
		}
		set.release()
		view.release()
		data.release()
	}
	for _, f := range formats {
		f.free()
	}
}

// TestShareManager gets the DataTransferManager of a window, short of showing
// its sheet, and takes its handlers away. Windows holds the last one it took
// away until it gets another: only the ones before must be gone.
func TestShareManager(t *testing.T) {
	b := serviceBackend(t)
	w, err := b.NewWindow(platform.WindowOptions{Title: "tela share", Size: platform.Size{W: 200, H: 100}, Hidden: true})
	if err != nil {
		t.Fatal(err)
	}
	sh, err := b.openSharer()
	if err != nil {
		t.Skipf("this Windows has no share sheet: %v", err)
	}
	defer sh.end()
	var m comObject
	id := guidOf(iidStrTransferManager)
	if hr := sh.interop.call(vtTransferGetForWindow, w.(*Window).hwnd, uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&m))); hr < 0 {
		t.Fatal(hresultError("GetForWindow", hr))
	}
	var handlers []*comServer
	for range 3 {
		var d delegate
		if hr := d.add(m, vtTransferAddDataRequested, iidStrDataRequestedHandler, 0, func(comObject) {}); hr < 0 {
			t.Fatal(hresultError("DataRequested", hr))
		}
		handlers = append(handlers, d.server)
		if hr := d.remove(m, vtTransferRemoveDataRequested); hr < 0 {
			t.Error(hresultError("removing the handler of DataRequested", hr))
		}
	}
	m.release()
	for i, s := range handlers[:len(handlers)-1] {
		if n := refs(s); n != -1 { // -1: it is gone
			t.Errorf("%d references to handler %d are left", n, i)
		}
	}
	if n := refs(handlers[len(handlers)-1]); n > 1 {
		t.Errorf("%d references to the last handler are left, want Windows' at most", n)
	}
}

// TestShareRefuses asks for what gets no sheet.
func TestShareRefuses(t *testing.T) {
	b := serviceBackend(t)
	d := b.Desktop().(platform.ShareDesktop)
	done := func(bool, error) { t.Error("done was called after an error") }
	if err := d.Share(platform.Share{}, done); err == nil {
		t.Error("nothing to share: no error")
	}
	if err := d.Share(platform.Share{Files: []string{`a.txt`}}, done); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("a relative path: %v, want fs.ErrInvalid", err)
	}
	if err := d.Share(platform.Share{Text: "a"}, done); err == nil {
		t.Error("no window: no error")
	}
	if b.desk.sharer != nil {
		t.Error("a refused share left something open")
	}
}

// TestShareOutcome plays Windows' part: it asks for the data, and tells the
// outcome from another thread, once for a sheet that another replaced.
func TestShareOutcome(t *testing.T) {
	// asker is both the arguments of DataRequested and its request.
	var asker *comServer
	var got uintptr
	vtbl := [8]uintptr{
		syscall.NewCallback(comQueryInterface), syscall.NewCallback(comAddRef), syscall.NewCallback(comRelease), 0, 0, 0,
		syscall.NewCallback(func(_, out uintptr) uintptr { // get_Request
			asker.addRef()
			*(*uintptr)(ptrFromUintptr(out)) = asker.ptr()
			return sOK
		}),
		syscall.NewCallback(func(_, data uintptr) uintptr { got = data; return sOK }), // put_Data
	}
	asker = newComServer(&vtbl[0], nil, nil, nil)
	defer asker.release()
	giveData(comObject(asker.ptr()), 1234)
	if got != 1234 || asker.refs.Load() != 1 {
		t.Errorf("the request got %d, and has %d references", got, asker.refs.Load())
	}

	b := serviceBackend(t)
	sh := &sharer{b: b}
	sh.inbox.hwnd, sh.inbox.msg = b.msgHwnd, wmTelaShare
	b.desk.shareAnswers = sh.answers
	var log []string
	sheet := func(name string, quit bool) *sharing {
		return &sharing{done: func(shared bool, err error) {
			if shared {
				name += " shared"
			}
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			if log = append(log, name); quit {
				b.answer(b.Quit)
			}
		}}
	}
	first, second := sheet("first", false), sheet("second", true)
	sh.now = first
	sh.finish(first, false, nil) // as share does for another
	sh.now = second
	go func() {
		sh.inbox.push(shareAnswer{of: first, shared: true})
		sh.inbox.push(shareAnswer{of: second, shared: true})
		sh.inbox.push(shareAnswer{of: second})
	}()
	timeout := time.AfterFunc(20*time.Second, b.Quit)
	defer timeout.Stop()
	if err := b.Run(platform.HandlerFunc(func(platform.Window, platform.Event) {})); err != nil {
		t.Fatal(err)
	}
	if len(log) != 2 || log[0] != "first" || log[1] != "second shared" {
		t.Errorf("the outcomes are %q", log)
	}
}
