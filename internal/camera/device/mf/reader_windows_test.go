package mf

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/convert"
	"github.com/kuronosu/tela/internal/mfapi"
	"github.com/kuronosu/tela/internal/testutil/wine"
	"github.com/kuronosu/tela/internal/video/media"
)

// loaded tells whether a DLL is in the process.
func loaded(name string) bool {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		panic(err)
	}
	var h windows.Handle
	const unchanged = 2 // GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT
	return windows.GetModuleHandleEx(unchanged, p, &h) == nil
}

var loadedAtStart = slices.DeleteFunc([]string{"mf.dll", "mfplat.dll", "mfreadwrite.dll", "cfgmgr32.dll"}, func(n string) bool { return !loaded(n) })

// An app that has a camera starts on a Windows without Media Foundation, and faster on
// the others.
func TestNothingLoadedAtStart(t *testing.T) {
	Get()
	if len(loadedAtStart) != 0 {
		t.Errorf("%q", loadedAtStart)
	}
}

// needFiles skips the test where Media Foundation cannot read a file.
func needFiles(t *testing.T) {
	t.Helper()
	wine.Skip(t, "its Media Foundation reads files with GStreamer, which may not be installed")
	needMF(t)
}

// needMF skips the test on a Windows that has no Media Foundation.
func needMF(t *testing.T) {
	t.Helper()
	err := mfapi.Start()
	if errors.Is(err, mfapi.ErrMissing) {
		t.Skipf("%v, as a Windows Server without the feature Server-Media-Foundation", err)
	} else if err != nil {
		t.Fatal(err)
	}
}

// The cameras of the computer are listed, and none is opened.
func TestComputer(t *testing.T) {
	list, err := Get().Devices()
	if err != nil && !errors.Is(err, device.ErrUnsupported) {
		t.Error(err)
	}
	for _, c := range list {
		if c.ID == "" || c.Name == "" {
			t.Errorf("%+v", c)
		}
	}
	_, err = Get().Open(t.Context(), device.Config{Device: "none"})
	if !errors.Is(err, device.ErrNoCamera) && !errors.Is(err, device.ErrUnsupported) {
		t.Errorf("a camera that is not there: %v", err)
	}
}

// limited is the context of the test, with an end. Its timer also keeps the runtime
// from seeing a deadlock while all the goroutines wait for a thread of Windows', as
// those of an app with a window never do.
func limited(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	t.Cleanup(cancel)
	return ctx
}

// letGo waits until Media Foundation has given back every sink, which it does with the
// last answer of a reader: it may come after Close.
func letGo(t *testing.T) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		sinks.Lock()
		n := len(sinks.all)
		sinks.Unlock()
		if n == 0 {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("Media Foundation holds %d callbacks", n)
		}
	}
}

// play opens a file as a camera, and calls look with each picture, none of which is
// dropped. It returns what the camera failed with at its end.
func play(t *testing.T, path string, cfg device.Config, look func(i int, f device.Frame)) error {
	t.Helper()
	f := &files{path: path, next: make(chan bool, 1)}
	frames, failed := make(chan device.Frame, 1), make(chan error, 1)
	cfg.Frame = func(f device.Frame) { frames <- f }
	cfg.Failed = func(err error) { failed <- err }
	f.next <- true
	ctx := limited(t)
	s, err := newDriver(f).Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		s.Close()
		letGo(t)
	}()
	for i := 0; ; i++ {
		select {
		case m := <-frames:
			look(i, m)
			m.Done()
			f.next <- true
		case err := <-failed:
			return err
		case <-ctx.Done():
			t.Fatal("the pictures stopped")
		}
	}
}

func TestReadYUY2(t *testing.T) {
	needFiles(t)
	const w, h, n = 70, 34, 20
	sample := func(i, p, y, x int) byte { return byte(7*i + 50*p + 3*y + 5*x) }
	var pictures [][]byte
	for i := range n {
		var b []byte
		for y := range h {
			for x := 0; x < w; x += 2 {
				b = append(b, sample(i, 0, y, x), sample(i, 1, y, x/2), sample(i, 0, y, x+1), sample(i, 2, y, x/2))
			}
		}
		pictures = append(pictures, b)
	}
	seen := 0
	err := play(t, write(t, avi("YUY2", w, h, 30, pictures)), device.Config{}, func(i int, f device.Frame) {
		seen++
		if f.Width != w || f.Height != h || f.Chroma != media.Chroma422 || f.Matrix != media.MatrixBT601 || f.FullRange {
			t.Fatalf("%dx%d, %v, %v, %v", f.Width, f.Height, f.Chroma, f.Matrix, f.FullRange)
		}
		for p := range f.Planes {
			for y := range h {
				for x := range w >> min(p, 1) {
					if got := f.Planes[p][y*f.Stride[p]+x]; got != sample(i, p, y, x) {
						t.Fatalf("picture %d, plane %d, %d,%d: %d, want %d", i, p, x, y, got, sample(i, p, y, x))
					}
				}
			}
		}
	})
	if seen != n || !errors.Is(err, device.ErrNoCamera) {
		t.Errorf("%d pictures of %d, and %v", seen, n, err)
	}
}

// Pictures in RGB, from the bottom up. Windows reads no such file of a width that is no
// multiple of 4.
func TestReadRGB(t *testing.T) {
	needFiles(t)
	const w, h, n = 68, 34, 5
	sample := func(i, y, x, c int) byte { return byte(7*i + 3*y + 5*x + 50*c) }
	for _, code := range []string{rgb24, rgb32} {
		var pictures [][]byte
		for i := range n {
			var b []byte
			for y := h - 1; y >= 0; y-- {
				for x := range w {
					b = append(b, sample(i, y, x, 2), sample(i, y, x, 1), sample(i, y, x, 0))
					if code == rgb32 {
						b = append(b, 0)
					}
				}
			}
			pictures = append(pictures, b)
		}
		seen := 0
		err := play(t, write(t, avi(code, w, h, 30, pictures)), device.Config{}, func(i int, f device.Frame) {
			seen++
			if f.RGBA == nil || f.RGBA.Rect != image.Rect(0, 0, w, h) {
				t.Fatalf("%q: %+v", code, f)
			}
			for y := range h {
				for x := range w {
					want := color.RGBA{sample(i, y, x, 0), sample(i, y, x, 1), sample(i, y, x, 2), 255}
					if got := f.RGBA.RGBAAt(x, y); got != want {
						t.Fatalf("%q, picture %d, %d,%d: %v, want %v", code, i, x, y, got, want)
					}
				}
			}
		})
		if seen != n || !errors.Is(err, device.ErrNoCamera) {
			t.Errorf("%q: %d pictures of %d, and %v", code, seen, n, err)
		}
	}
}

// Media Foundation decodes MJPEG as cameras give it: without Huffman tables, in its
// full range, and with files that are not whole between the others.
func TestReadMJPEG(t *testing.T) {
	needFiles(t)
	for _, size := range [][2]int{{640, 480}, {1280, 720}, {1920, 1080}, {424, 240}} {
		w, h := size[0], size[1]
		whole := bars(t, w, h)
		pictures := [][]byte{bytes.Repeat([]byte{0x55}, 3000), whole, withoutTables(whole), nil, whole[:300], whole[:len(whole)-2], whole}
		seen := 0
		err := play(t, write(t, avi("MJPG", w, h, 30, pictures)), device.Config{Width: w, Height: h}, func(i int, f device.Frame) {
			seen++
			if f.Width != w || f.Height != h || f.Chroma != media.Chroma420 || f.Matrix != media.MatrixBT601 || !f.FullRange {
				t.Fatalf("%dx%d, %v, %v, %v", f.Width, f.Height, f.Chroma, f.Matrix, f.FullRange)
			}
			for q, want := range barSamples {
				x, y := (q%2)*w/2+w/4, (q/2)*h/2+h/4
				got := [3]byte{f.Planes[0][y*f.Stride[0]+x], f.Planes[1][y/2*f.Stride[1]+x/2], f.Planes[2][y/2*f.Stride[2]+x/2]}
				for p := range got {
					if d := int(got[p]) - int(want[p]); d < -3 || d > 3 {
						t.Fatalf("%v, picture %d, quarter %d: %d, want %d", size, i, q, got, want)
					}
				}
			}
		})
		if seen < 4 || !errors.Is(err, device.ErrNoCamera) {
			t.Errorf("%v: %d pictures, and %v", size, seen, err)
		}
	}
}

// The reader decodes H.264, in a clip of the decoders' tests: 130x74 is no multiple of
// the 16 that a decoder's pictures are of.
func TestReadH264(t *testing.T) {
	needFiles(t)
	path, err := filepath.Abs("../../../video/sysdec/testdata/h264-baseline.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	seen, sum := 0, md5.New()
	err = play(t, path, device.Config{}, func(i int, f device.Frame) {
		seen++
		if f.Width != 130 || f.Height != 74 || f.Chroma != media.Chroma420 || f.Matrix != media.MatrixBT601 || !f.FullRange {
			t.Fatalf("%dx%d, %v, %v, %v", f.Width, f.Height, f.Chroma, f.Matrix, f.FullRange)
		}
		for p := range f.Planes {
			w, h := (f.Width+min(p, 1))>>min(p, 1), (f.Height+min(p, 1))>>min(p, 1)
			for y := range h {
				sum.Write(f.Planes[p][y*f.Stride[p]:][:w])
			}
		}
	})
	const want = "d1c41b4bcc9be470b60dc90a6ef904a8" // of testdata's README
	if got := hex.EncodeToString(sum.Sum(nil)); seen != 24 || got != want || !errors.Is(err, device.ErrNoCamera) {
		t.Errorf("%d pictures of 24, whose MD5 is %s, and %v", seen, got, err)
	}
}

// Closing at any moment, with a picture that was asked for on its way.
func TestCloseReading(t *testing.T) {
	needFiles(t)
	picture := yuyv(320, 240, 1)
	ctx := limited(t)
	path := write(t, avi("YUY2", 320, 240, 30, slices.Repeat([][]byte{picture}, 40)))
	always := make(chan bool)
	close(always)
	for i := range 200 {
		frames := make(chan bool, 100)
		s, err := newDriver(&files{path: path, next: always}).Open(ctx,
			device.Config{Frame: func(f device.Frame) { f.Done(); frames <- true }, Failed: func(error) {}})
		if err != nil {
			t.Fatal(err)
		}
		if i%2 == 0 {
			next(t, frames)
		}
		s.Close()
		n := len(frames)
		if i%10 == 0 {
			letGo(t)
		}
		if len(frames) != n {
			t.Error("a picture came after Close")
		}
	}
	letGo(t)
}

// A picture that has a buffer with two dimensions, whose rows have padding, and may be
// from the bottom up.
func TestLock2D(t *testing.T) {
	wine.Skip(t, "it makes no YUV buffer from the bottom up")
	needMF(t)
	mfplat := windows.NewLazySystemDLL("mfplat.dll")
	createSample, createBuffer := mfplat.NewProc("MFCreateSample"), mfplat.NewProc("MFCreate2DMediaBuffer")
	err := mfapi.Start(createSample, createBuffer)
	if err != nil {
		t.Fatal(err)
	}
	const w, h = 70, 6
	for _, c := range []struct {
		name     string
		format   convert.Format
		bottomUp uintptr
	}{{"YUY2", convert.YUYV, 0}, {"YUY2", convert.YUYV, 1}, {"UYVY", convert.UYVY, 0}, {"NV12", convert.NV12, 0}} {
		code := mfapi.FourCC(c.name).Data1
		var s sample
		var b mfapi.Object
		if hr, _, _ := createSample.Call(uintptr(unsafe.Pointer(&s.Object))); hr != 0 {
			t.Fatal(mfapi.HRESULT(hr))
		}
		if hr, _, _ := createBuffer.Call(w, h, uintptr(code), c.bottomUp, uintptr(unsafe.Pointer(&b))); hr != 0 {
			t.Fatal(c, mfapi.HRESULT(hr))
		}
		iid := mfapi.GUID{Data1: 0x7dc9d5f9, Data2: 0x9ed9, Data3: 0x44ec, Data4: [8]byte{0x9b, 0xbf, 0x06, 0x00, 0xbb, 0x58, 0x9f, 0xbb}} // IMF2DBuffer
		two := b.Query(&iid)
		var top *byte
		var pitch int32
		const lock2D, unlock2D, addBuffer = 3, 4, 42
		if err := two.Call(lock2D, uintptr(unsafe.Pointer(&top)), uintptr(unsafe.Pointer(&pitch))).Check("Lock2D"); err != nil {
			t.Fatal(err)
		}
		rows, n := h, 2*w
		if c.format == convert.NV12 {
			rows, n = h*3/2, w
		}
		for y := range rows {
			row := unsafe.Slice((*byte)(unsafe.Add(unsafe.Pointer(top), y*int(pitch))), n)
			for x := range row {
				row[x] = byte(20*y + x)
			}
		}
		two.Call(unlock2D)
		two.Release()
		if err := s.Call(addBuffer, uintptr(b)).Check("AddBuffer"); err != nil {
			t.Fatal(err)
		}
		b.Release()

		l := layout{Picture: convert.Picture{Format: c.format, Width: w, Height: h}, stride: 1} // not used
		mem, stride, err := s.lock(&l)
		if err != nil || stride != int(pitch) || (stride < 0) != (c.bottomUp == 1) || stride == n {
			t.Errorf("%v: a stride of %d, and Windows says %d: %v", c, stride, pitch, err)
		}
		l.SetPlanes(mem, stride)
		f, err := new(convert.Pool).Frame(&l.Picture)
		if err != nil {
			t.Errorf("%v: %v", c, err)
			continue
		}
		for y := range h {
			want := byte(20*y + 4)
			switch c.format {
			case convert.YUYV:
				want = byte(20*y + 8)
			case convert.UYVY:
				want = byte(20*y + 9)
			}
			if got := f.Planes[0][y*f.Stride[0]+4]; got != want {
				t.Errorf("%v: row %d has %d, want %d", c, y, got, want)
			}
		}
		if got := f.Planes[1][f.Stride[1]]; c.format == convert.NV12 && got != byte(20*(h+1)) {
			t.Errorf("%v: the second row of Cb has %d", c, got)
		}
		s.free()
	}
}

// The real notifications, called as Windows does: no camera is plugged in.
func TestWatch(t *testing.T) {
	wine.Skip(t, "CM_Register_Notification is not implemented")
	calls := make(chan bool, 10)
	var stop func()
	stop = computer{}.watch(func() { stop(); calls <- true }) // it may stop it
	if stop == nil {
		t.Fatal("no notifications")
	}
	watches.Lock()
	id := watches.last
	watches.Unlock()
	const removal, queryRemove = 1, 2
	syscall.SyscallN(onNotify(), 0, id, queryRemove, 0, 0)
	syscall.SyscallN(onNotify(), 0, id, removal, 0, 0)
	next(t, calls)
	syscall.SyscallN(onNotify(), 0, id, removal, 0, 0)
	stop()
	if len(calls) != 0 {
		t.Error("it was called for something else, or after stop")
	}
	// Windows takes both classes.
	for _, class := range cameraClasses {
		f := notifyFilter{class: class}
		if f.size = uint32(unsafe.Sizeof(f)); f.size != 416 {
			t.Errorf("the filter has %d bytes", f.size)
		}
		var h uintptr
		if r, _, _ := procCMRegisterNotification.Call(uintptr(unsafe.Pointer(&f)), id, onNotify(), uintptr(unsafe.Pointer(&h))); r != 0 {
			t.Errorf("%v: CONFIGRET %#x", class, r)
		} else if r, _, _ := procCMUnregisterNotification.Call(h); r != 0 {
			t.Errorf("%v: CONFIGRET %#x at its end", class, r)
		}
	}
}
