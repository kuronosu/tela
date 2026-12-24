//go:build android && cgobindings

package android

import "C"

import (
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/android/appmain"
)

// What poll tells the Activity to do. Keep in step with Shim.java.
const (
	flagFrame      = 1 << iota // call vsync at the display's next frame
	flagShowKeys               // show the keyboard
	flagHideKeys               // hide it
	flagRestartKey             // the field is another one, or its text changed under the keyboard
	flagFinish                 // the program ended
)

// hostState is what the Activity and the backend share. An Activity can come
// before the backend, and a second one replace it: the process, and with it
// the program, lives on.
type hostState struct {
	once   sync.Once
	fd     int           // eventfd: Go has flags for the Activity
	notify chan struct{} // the Activity has work for Go (buffer 1)

	mu      sync.Mutex
	work    []func(*Backend)
	flags   int32
	dark    bool
	purpose int32

	surface sync.Mutex // held while the pixels of win are written
	win     unsafe.Pointer

	ime []rune // Android's main thread only
}

var host = func() *hostState {
	fd, err := unix.Eventfd(0, unix.EFD_CLOEXEC|unix.EFD_NONBLOCK)
	if err != nil {
		panic("android: eventfd: " + err.Error())
	}
	return &hostState{fd: fd, notify: make(chan struct{}, 1)}
}()

// post leaves f for the UI goroutine.
func (h *hostState) post(f func(*Backend)) {
	h.mu.Lock()
	h.work = append(h.work, f)
	h.mu.Unlock()
	h.signal()
}

func (h *hostState) signal() {
	select {
	case h.notify <- struct{}{}:
	default:
	}
}

func (h *hostState) take() []func(*Backend) {
	h.mu.Lock()
	defer h.mu.Unlock()
	w := h.work
	h.work = nil
	return w
}

// ask sets and clears flags, and has the Activity poll them.
func (h *hostState) ask(set, clear int32) {
	h.mu.Lock()
	h.flags = h.flags&^clear | set
	h.mu.Unlock()
	one := [8]byte{1}
	_, _ = unix.Write(h.fd, one[:])
}

// Android's main thread calls the functions below. env and class are JNI's,
// and only the surface needs them.

//export Java_dev_telaui_Shim_start
func Java_dev_telaui_Shim_start(env, class unsafe.Pointer, dark int32) int32 {
	host.mu.Lock()
	host.dark = dark != 0
	host.mu.Unlock()
	host.once.Do(func() {
		go func() {
			runtime.LockOSThread()
			appmain.Main()
			host.ask(flagFinish, 0)
		}()
	})
	host.post(func(b *Backend) { b.setDark(dark != 0) })
	return int32(host.fd)
}

//export Java_dev_telaui_Shim_poll
func Java_dev_telaui_Shim_poll(env, class unsafe.Pointer) int32 {
	var n [8]byte
	_, _ = unix.Read(host.fd, n[:])
	host.mu.Lock()
	defer host.mu.Unlock()
	f := host.flags
	host.flags = 0
	return f
}

// Java_dev_telaui_Shim_field is the purpose of the text field, plus 256 for
// one of several lines, or -1 without a field.
//
//export Java_dev_telaui_Shim_field
func Java_dev_telaui_Shim_field(env, class unsafe.Pointer) int32 {
	host.mu.Lock()
	defer host.mu.Unlock()
	return host.purpose - 1
}

//export Java_dev_telaui_Shim_surface
func Java_dev_telaui_Shim_surface(env, class, surface unsafe.Pointer, w, h, dpi int32) {
	var win unsafe.Pointer
	if surface != nil {
		if win = aWindowFromSurface(env, surface); win != nil {
			aWindowSetGeometry(win, w, h, formatRGBX)
		}
	}
	host.surface.Lock()
	old := host.win
	host.win = win
	host.surface.Unlock()
	if old != nil {
		aWindowRelease(old)
	}
	host.post(func(b *Backend) { b.surfaceChanged(win != nil, int(w), int(h), float64(dpi)/160) })
}

//export Java_dev_telaui_Shim_vsync
func Java_dev_telaui_Shim_vsync(env, class unsafe.Pointer, periodNs int64) {
	host.post(func(b *Backend) { b.vsync(time.Duration(periodNs)) })
}

//export Java_dev_telaui_Shim_focus
func Java_dev_telaui_Shim_focus(env, class unsafe.Pointer, focused int32) {
	host.post(func(b *Backend) { b.focus(focused != 0) })
}

// Java_dev_telaui_Shim_touch has the position in pixels and the age of the
// event in milliseconds.
//
//export Java_dev_telaui_Shim_touch
func Java_dev_telaui_Shim_touch(env, class unsafe.Pointer, action, id int32, x, y float32, ageMs int32) {
	at := time.Now().Add(-time.Duration(ageMs) * time.Millisecond)
	host.post(func(b *Backend) { b.touch(platform.PointerAction(action), id, x, y, at) })
}

//export Java_dev_telaui_Shim_key
func Java_dev_telaui_Shim_key(env, class unsafe.Pointer, code, char, down, repeat, meta int32) int32 {
	ev, ok := keyEvent(code, char, down != 0, repeat != 0, meta)
	if ok {
		host.post(func(b *Backend) { b.key(ev) })
		return 1
	}
	return 0
}

// The keyboard's text comes a character at a time: a string would need calls
// back into Java.

//export Java_dev_telaui_Shim_imeChar
func Java_dev_telaui_Shim_imeChar(env, class unsafe.Pointer, r int32) { host.ime = append(host.ime, r) }

// Java_dev_telaui_Shim_ime ends the text: 0 commits it, 1 makes it the
// composition, 2 commits the composition as it is.
//
//export Java_dev_telaui_Shim_ime
func Java_dev_telaui_Shim_ime(env, class unsafe.Pointer, kind int32) {
	s := platform.SanitizeIMEText(string(host.ime))
	host.ime = host.ime[:0]
	host.post(func(b *Backend) { b.imeText(int(kind), s) })
}

// Java_dev_telaui_Shim_imeDelete deletes UTF-16 units around the caret.
//
//export Java_dev_telaui_Shim_imeDelete
func Java_dev_telaui_Shim_imeDelete(env, class unsafe.Pointer, before, after int32) {
	host.post(func(b *Backend) { b.imeDelete(int(before), int(after)) })
}
