//go:build android && cgobindings

package android

import (
	"errors"
	"fmt"
	"image"
	"os"
	"sync"
	"time"
	"unsafe"

	"github.com/kuronosu/tela/internal/platform"
)

// The Activity's surface, an ANativeWindow. Android's main thread gives it
// and takes it away; the UI thread draws on it, in one of two ways.
//
// The CPU draws with ANativeWindow_lock, under the lock of surfaceState: the
// main thread waits for the end of a copy.
//
// A renderer borrows it for its swapchain (platform.AndroidSurfacePresenter,
// ADR-383), whose device only the UI thread may use. So the main thread
// leaves the UI thread the work of ending the swapchain and waits for it:
// what winit, Gio and NativeActivity's glue do too. The surface is refused
// from the moment it is wanted back, or the frame after would take it again.
//
// ANativeWindow_lock connects the surface to the CPU until the system
// destroys it, and Vulkan takes no window with a connection
// (VK_ERROR_NATIVE_WINDOW_IN_USE_KHR). The other way there is no such trap:
// vkDestroySurfaceKHR disconnects.

// surfaceWait bounds the wait for the UI thread, which an app may keep busy:
// after 5 seconds the system would offer to close the app. The references to
// the window make it safe to go on: what is drawn on it then fails.
const surfaceWait = 2 * time.Second

// surfaceState is the surface and who draws on it.
type surfaceState struct {
	mu sync.Mutex // held while the CPU writes the pixels of win

	win    unsafe.Pointer // with a reference; nil without a surface, or while it is wanted back
	size   image.Point    // the view's
	fitted bool           // the buffers the CPU gets have that size
	cpu    bool           // the CPU drew on win, which no renderer can take any more

	lent  unsafe.Pointer // the window a renderer has, with a reference of its own; nil without one
	given chan struct{}  // closed when lent is given back; nil unless the main thread waits
}

// set makes win, whose reference it takes, the surface. It runs on
// Android's main thread; the surface before win is not in use when it
// returns.
func (s *surfaceState) set(win unsafe.Pointer, w, h int32) {
	s.mu.Lock()
	old := s.win
	if win != old {
		s.win, s.cpu = nil, false
		if old != nil && s.lent == old {
			s.takeBack()
		}
	}
	s.win, s.size, s.fitted = win, image.Pt(int(w), int(h)), false
	s.mu.Unlock()
	if old != nil {
		aWindowRelease(old)
	}
}

// takeBack waits for the UI thread to give the surface back. It is called
// with the lock, and lets go of it meanwhile.
func (s *surfaceState) takeBack() {
	given := make(chan struct{})
	s.given = given
	s.mu.Unlock()
	host.post(func(b *Backend) {
		if b.win != nil {
			b.win.releaseSurface()
		}
	})
	select {
	case <-given:
	case <-time.After(surfaceWait):
		fmt.Fprintf(os.Stderr, "tela: android: the app was busy for %v when the system took its surface\n", surfaceWait)
	}
	s.mu.Lock()
	s.given = nil
}

// draw copies fb to the surface, if there is one, and returns the size of
// its buffer. The whole frame is copied: ANativeWindow_lock can copy what
// did not change from the buffer on the screen, but now and then it left
// part of it black (Android 16's emulator).
func (s *surfaceState) draw(fb *image.RGBA) (image.Point, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.win == nil {
		return image.Point{}, nil
	}
	if s.lent == s.win {
		return image.Point{}, errors.New("android: Present while a renderer has the window's surface")
	}
	if !s.fitted {
		aWindowSetGeometry(s.win, int32(s.size.X), int32(s.size.Y), formatRGBX)
		s.fitted = true
	}
	var buf aBuffer
	s.cpu = true
	if r := aWindowLock(s.win, unsafe.Pointer(&buf), nil); r != 0 {
		return image.Point{}, fmt.Errorf("android: ANativeWindow_lock: error %d", r)
	}
	r := fb.Rect.Intersect(image.Rect(0, 0, int(buf.width), int(buf.height)))
	for y := r.Min.Y; y < r.Max.Y; y++ {
		src := fb.Pix[fb.PixOffset(r.Min.X, y):][:4*r.Dx()]
		copy(unsafe.Slice((*byte)(cptr(buf.bits+uintptr(4*y*int(buf.stride)))), len(src)), src)
	}
	if r := aWindowPost(s.win); r != 0 {
		return image.Point{}, fmt.Errorf("android: ANativeWindow_unlockAndPost: error %d", r)
	}
	return image.Pt(int(buf.width), int(buf.height)), nil
}

// cptr is the address p of memory that is not Go's.
func cptr(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

var _ platform.AndroidSurfacePresenter = (*Window)(nil)

// SurfaceFree: see platform.AndroidSurfacePresenter.
func (w *Window) SurfaceFree() bool {
	host.surface.mu.Lock()
	defer host.surface.mu.Unlock()
	return !w.Closed() && !host.surface.cpu
}

// TakeSurface: see platform.AndroidSurfacePresenter.
func (w *Window) TakeSurface(release func()) uintptr {
	s := &host.surface
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lent != nil {
		panic("android: TakeSurface before the surface taken was given back; call GiveSurface first")
	}
	if w.Closed() || s.win == nil || s.cpu {
		return 0
	}
	aWindowAcquire(s.win)
	s.lent, w.release = s.win, release
	return uintptr(s.lent)
}

// GiveSurface: see platform.AndroidSurfacePresenter.
func (w *Window) GiveSurface() {
	s := &host.surface
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lent == nil {
		return
	}
	aWindowRelease(s.lent)
	s.lent, s.fitted, w.release = nil, false, nil
	if s.given != nil {
		close(s.given)
		s.given = nil
	}
}

// SurfaceHeld: see platform.AndroidSurfacePresenter.
func (w *Window) SurfaceHeld() bool {
	host.surface.mu.Lock()
	defer host.surface.mu.Unlock()
	return host.surface.lent != nil && host.surface.lent == host.surface.win
}

// SurfacePresented: see platform.AndroidSurfacePresenter.
func (w *Window) SurfacePresented(damage []image.Rectangle) {
	if damage == nil {
		w.ClearNeedsFull()
	}
}

// releaseSurface has the renderer give the surface back, if it has it.
func (w *Window) releaseSurface() {
	if w.release != nil {
		w.release()
	}
}
