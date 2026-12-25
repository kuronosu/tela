package win32

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/kuronosu/tela/internal/platform"
)

// newTestItem returns an object that stands for an IStorageItem.
func newTestItem() *comServer {
	initStorageVtbls()
	return newComServer(&storageVtbls.iterable[0], nil, nil, nil)
}

// TestStorageIterable walks the collection through its vtables, as WinRT does,
// and counts what it holds. It runs without WinRT.
func TestStorageIterable(t *testing.T) {
	var items []*comServer
	var given []comObject
	for range 5 {
		s := newTestItem()
		s.addRef() // the collection's
		items, given = append(items, s), append(given, comObject(s.ptr()))
	}
	count := func(what string, want ...int32) {
		t.Helper()
		for i, s := range items {
			if n := refs(s); n != want[i] {
				t.Errorf("%s: item %d has %d references, want %d", what, i, n, want[i])
			}
		}
	}
	c := newStorageIterable(given)
	id := guidOf(iidStrStorageItems)
	iterable, hr := comObject(c.ptr()).query(&id)
	if hr < 0 || refs(c) != 2 {
		t.Fatalf("IIterable: %s, %d references", hresultString(hr), refs(c))
	}
	first := func() (comObject, *comServer) {
		it := iterable.property(vtIterableFirst)
		return it, comServerOf(uintptr(it))
	}
	has := func(it comObject, vt int) (b bool) {
		t.Helper()
		if hr := it.call(vt, uintptr(unsafe.Pointer(&b))); hr < 0 {
			t.Fatal(hresultString(hr))
		}
		return b
	}
	// One by one, as a DataPackage does.
	it, server := first()
	n := 0
	for ok := has(it, vtIteratorHasCurrent); ok; ok = has(it, vtIteratorMoveNext) {
		if o := it.property(vtIteratorCurrent); n >= len(given) || o != given[n] {
			t.Errorf("item %d is %#x", n, o)
		}
		n++
	}
	if n != len(given) {
		t.Errorf("%d items, want %d", n, len(given))
	}
	var none comObject
	if hr := it.call(vtIteratorCurrent, uintptr(unsafe.Pointer(&none))); uint32(hr) != eBounds || none != 0 {
		t.Errorf("Current past the end: %s, %#x", hresultString(hr), none)
	}
	if has(it, vtIteratorMoveNext) || has(it, vtIteratorHasCurrent) {
		t.Error("it goes on past the end")
	}
	count("after a walk", 3, 3, 3, 3, 3)
	for _, o := range given {
		o.release()
	}
	it.release()
	if refs(server) != -1 || refs(c) != 2 {
		t.Errorf("the iterator has %d references, the collection %d", refs(server), refs(c))
	}
	// Several at a time, which holds the collection after its owner let it go.
	it, _ = first()
	iterable.release()
	c.release()
	var got [3]comObject
	for _, want := range []uint32{3, 2, 0} {
		var actual uint32
		if hr := it.call(vtIteratorGetMany, uintptr(len(got)), uintptr(unsafe.Pointer(&got)), uintptr(unsafe.Pointer(&actual))); hr < 0 || actual != want {
			t.Errorf("GetMany: %s, %d items, want %d", hresultString(hr), actual, want)
		}
		for _, o := range got[:actual] {
			o.release()
		}
	}
	count("while the iterator lives", 2, 2, 2, 2, 2)
	it.release()
	if refs(c) != -1 {
		t.Errorf("the collection has %d references", refs(c))
	}
	count("at the end", 1, 1, 1, 1, 1)
	for _, s := range items {
		s.release()
	}
}

// TestStorageItemsLate answers for the files in every order: ready is said once,
// and an item that comes after an error or the release is let go.
func TestStorageItemsLate(t *testing.T) {
	failed := errors.New("failed")
	a, b := newTestItem(), newTestItem()
	defer a.release()
	defer b.release()
	put := func(c *storageItems, i int, s *comServer, err error, want bool) {
		t.Helper()
		var o comObject
		if s != nil {
			s.addRef()
			o = comObject(s.ptr())
		}
		if got := c.put(i, o, err); got != want {
			t.Errorf("ready: %v, want %v", got, want)
		}
	}
	files := func() *storageItems { return &storageItems{items: make([]comObject, 2), left: 2} }

	c := files()
	put(c, 1, b, nil, false)
	put(c, 0, a, nil, true)
	s, err := c.take()
	if err != nil {
		t.Fatal(err)
	}
	c.release()
	if got := s.impl.([]comObject); got[0] != comObject(a.ptr()) || got[1] != comObject(b.ptr()) || refs(a) != 2 {
		t.Errorf("the collection is %#x, item 0 has %d references", got, refs(a))
	}
	s.release()

	c = files()
	put(c, 0, nil, failed, true)
	put(c, 1, b, nil, false)
	if _, err := c.take(); err != failed {
		t.Errorf("the error is %v", err)
	}
	c.release()

	c = files()
	put(c, 0, a, nil, false)
	c.release()
	put(c, 1, b, nil, false)
	if refs(a) != 1 || refs(b) != 1 {
		t.Errorf("%d and %d references are left, want ours", refs(a), refs(b))
	}
}

// storageBackend returns a backend with WinRT on this thread, or skips the test
// where there are no StorageFiles.
func storageBackend(t *testing.T) *Backend {
	b := serviceBackend(t)
	if err := b.desk.joinWinRT(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { procRoUninitialize.Call() })
	for class, iid := range map[string]string{dataPackageRuntimeClass: "", storageFileRuntimeClass: iidStrStorageFileStatics} {
		id := iidUnknown
		if iid != "" {
			id = guidOf(iid)
		}
		o, err := activationFactory(class, &id)
		if err != nil && inWine() {
			t.Skipf("Wine limitation: it has no %s (%v)", class, err)
		}
		o.release()
	}
	return b
}

// openFiles waits for the files of a share.
func openFiles(t *testing.T, paths ...string) *storageItems {
	t.Helper()
	c := &storageItems{}
	ready := make(chan struct{})
	c.open(paths, func() { close(ready) })
	select {
	case <-ready:
	case <-time.After(30 * time.Second):
		t.Fatalf("Windows did not open %q", paths)
	}
	return c
}

// handlersLeft waits until the objects made in Go are again as many as before:
// Windows lets go of a handler after it called it.
func handlersLeft(t *testing.T, before int) {
	t.Helper()
	n := func() int {
		comServers.Lock()
		defer comServers.Unlock()
		return len(comServers.m)
	}
	for end := time.Now().Add(5 * time.Second); n() != before && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
	}
	if n() != before {
		t.Errorf("%d objects made in Go are left, want %d", n(), before)
	}
}

// TestShareFiles gives files and a folder to a package, and reads them from its
// view as the program that takes them does, with nobody dispatching the messages
// of the UI thread.
func TestShareFiles(t *testing.T) {
	storageBackend(t)
	comServers.Lock()
	before := len(comServers.m)
	comServers.Unlock()
	dir, err := filepath.EvalSymlinks(t.TempDir()) // the long name, as Windows gives it
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for i := range 20 { // more than the 16 that Windows takes from a CF_HDROP
		paths = append(paths, filepath.Join(dir, "año "+strconv.Itoa(i)+".txt"))
		if err := os.WriteFile(paths[i], []byte("tela"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	paths = append(paths, dir)
	asked := append([]string{}, paths...)
	asked[1] = filepath.ToSlash(asked[1])

	data, err := sharePackage(platform.Share{Title: "Files", Text: "a text"})
	if err != nil {
		t.Fatal(err)
	}
	files := openFiles(t, asked...)
	c, err := files.take()
	if err != nil {
		t.Fatal(err)
	}
	item := c.impl.([]comObject)[0]
	item.call(vtAddRef)
	if o, hr := item.query(&iidAgileObject); hr < 0 {
		t.Errorf("a StorageFile belongs to a thread: %s", hresultString(hr))
	} else {
		o.release()
	}
	if hr := data.call(vtPackageSetItems, c.ptr()); hr < 0 {
		t.Fatal(hresultError("SetStorageItems", hr))
	}
	c.release()
	files.release()
	handlersLeft(t, before) // the package has the items, not the collection

	view := data.property(6 + 0)
	op := view.property(6 + 13) // GetStorageItemsAsync
	if op == 0 {
		t.Fatal("the package has no files")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var list comObject // IVectorView<IStorageItem>
	if err := await(ctx, op, "GetStorageItemsAsync", unsafe.Pointer(&list)); err != nil {
		t.Fatal(err)
	}
	var n uint32
	list.call(6+1, uintptr(unsafe.Pointer(&n)))
	if int(n) != len(paths) {
		t.Errorf("the package has %d files, want %d", n, len(paths))
	}
	for i := range min(int(n), len(paths)) {
		var o comObject
		var path hstring
		var kind uint32
		list.call(6+0, uintptr(i), uintptr(unsafe.Pointer(&o)))
		o.call(6+6, uintptr(unsafe.Pointer(&path))) // IStorageItem.Path
		o.call(6+7, uintptr(unsafe.Pointer(&kind))) // IStorageItem.Attributes
		const directory = 0x10
		if path.String() != paths[i] || (kind&directory != 0) != (paths[i] == dir) {
			t.Errorf("item %d is %q, attributes %#x, want %q", i, path, kind, paths[i])
		}
		path.free()
		o.release()
	}
	for _, o := range []comObject{list, op, view, data} {
		o.release()
	}
	if n := item.call(vtRelease); n != 0 {
		t.Errorf("a file has %d references after its package went", n)
	}
}

// TestShareFileErrors opens what is no file.
func TestShareFileErrors(t *testing.T) {
	storageBackend(t)
	comServers.Lock()
	before := len(comServers.m)
	comServers.Unlock()
	good := filepath.Join(t.TempDir(), "good.txt")
	if err := os.WriteFile(good, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path string
		want error
	}{
		{good + ".none", fs.ErrNotExist},
		{filepath.Join(good+".none", "a.txt"), fs.ErrNotExist},
		{`C:\a<b.txt`, nil},
	} {
		c := openFiles(t, good, tc.path, good)
		_, err := c.take()
		if err == nil || tc.want != nil && !errors.Is(err, tc.want) || !strings.Contains(err.Error(), strconv.Quote(tc.path)) {
			t.Errorf("%q: %v, want %v", tc.path, err, tc.want)
		}
		c.release()
	}
	handlersLeft(t, before)
}

// TestShareFileMissing asks for a sheet with a file that is not there: none
// shows, and done has the error, once.
func TestShareFileMissing(t *testing.T) {
	b := storageBackend(t)
	w, err := b.NewWindow(platform.WindowOptions{Title: "tela share", Size: platform.Size{W: 200, H: 100}, Hidden: true})
	if err != nil {
		t.Fatal(err)
	}
	var log []error
	s := platform.Share{Parent: w, Files: []string{filepath.Join(t.TempDir(), "none.txt")}}
	d := b.Desktop().(platform.ShareDesktop)
	answer := func(shared bool, err error) {
		if log = append(log, err); shared {
			t.Error("it was shared")
		}
		if len(log) == 2 {
			b.answer(b.Quit)
		}
	}
	// The second takes the place of the first, which counts as canceled.
	for range 2 {
		if err := d.Share(s, answer); errors.Is(err, platform.ErrUnsupported) {
			t.Skipf("this Windows has no share sheet: %v", err)
		} else if err != nil {
			t.Fatal(err)
		}
	}
	timeout := time.AfterFunc(20*time.Second, b.Quit)
	defer timeout.Stop()
	if err := b.Run(platform.HandlerFunc(func(platform.Window, platform.Event) {})); err != nil {
		t.Fatal(err)
	}
	if len(log) != 2 || log[0] != nil || !errors.Is(log[1], fs.ErrNotExist) {
		t.Errorf("the outcomes are %v", log)
	}
}
