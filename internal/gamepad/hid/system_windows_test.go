//go:build windows

package hid

import (
	"bytes"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/kuronosu/tela/internal/testutil/wine"
)

// TestSizes checks the structures against the headers of the SDK.
func TestSizes(t *testing.T) {
	if n := unsafe.Sizeof(caps{}); n != 64 {
		t.Errorf("HIDP_CAPS has %d bytes", n)
	}
	if n := unsafe.Sizeof(notifyFilter{}); n != 416 {
		t.Errorf("CM_NOTIFY_FILTER has %d bytes", n)
	}
}

// TestSystem looks at the HID devices of the computer, and opens the driver on
// them. It needs no pad.
func TestSystem(t *testing.T) {
	start := time.Now()
	d := Open(&quiet{})
	if d == nil {
		if !wine.Detected() {
			t.Fatal("no driver")
		}
		return // Wine lacks some of the functions
	}
	opened := time.Since(start)
	start = time.Now()
	d.SetActive(true)
	t.Logf("opened in %v, active in %v", opened, time.Since(start))
	d.SetActive(false)
	d.Close()
	if len(watches.all) != 0 {
		t.Error("a watch stays")
	}

	var c computer
	start = time.Now()
	paths := c.list()
	t.Logf("%d HID devices in %v", len(paths), time.Since(start))
	for _, path := range paths {
		id, bluetooth := identify(path)
		start := time.Now()
		dev, err := c.open(path)
		if err == nil {
			dev.close()
		}
		t.Logf("%s: %08x, Bluetooth %t, XInput %t, virtual %t, open: %v, in %v",
			path, id, bluetooth, ofXInput(path), c.virtual(path), err, time.Since(start))
	}
}

// TestFile reads and writes a pipe of messages in the place of a pad.
func TestFile(t *testing.T) {
	name := windows.StringToUTF16Ptr(`\\.\pipe\tela-hid-test`)
	pad, err := windows.CreateNamedPipe(name, windows.PIPE_ACCESS_DUPLEX, windows.PIPE_TYPE_MESSAGE|windows.PIPE_READMODE_MESSAGE, 1, 256, 256, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		t.Fatal(err)
	}
	mode := uint32(windows.PIPE_READMODE_MESSAGE) // a message for each read, as a report
	if err := windows.SetNamedPipeHandleState(h, &mode, nil, nil); err != nil {
		t.Fatal(err)
	}
	f := &file{h: h, caps: caps{input: 64, output: 32}}
	if err := f.init(); err != nil {
		t.Fatal(err)
	}
	send := func(b ...byte) {
		var n uint32
		if err := windows.WriteFile(pad, b, &n, nil); err != nil {
			t.Error(err)
		}
	}
	want := func(wait time.Duration, b ...byte) {
		t.Helper()
		if got, err := f.read(wait); err != nil || !bytes.Equal(got, b) {
			t.Errorf("read %x, %v, want %x", got, err, b)
		}
	}
	want(0)
	want(20 * time.Millisecond)
	send(1, 2, 3) // for the read that is under way
	want(forever, 1, 2, 3)
	send(4)
	send(5)
	want(time.Second, 4)
	want(time.Second, 5)
	want(0)

	if err := f.write([]byte{7, 8}); err != nil {
		t.Error(err)
	}
	b := make([]byte, 64)
	var n uint32
	if err := windows.ReadFile(pad, b, &n, nil); err != nil || n != 32 || b[0] != 7 || b[1] != 8 {
		t.Errorf("written %x, %v", b[:n], err)
	}

	time.AfterFunc(20*time.Millisecond, f.cancel)
	if b, err := f.read(forever); err != errCancelled {
		t.Errorf("cancelled, it reads %x, %v", b, err)
	}
	send(6)
	if b, err := f.read(0); err != errCancelled {
		t.Errorf("after that, %x, %v", b, err)
	}
	f.close()
	windows.CloseHandle(pad)
}
