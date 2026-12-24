package platform

import "image"

// AndroidSurfacePresenter is implemented by the window of an Android
// Activity: a renderer may present its frames through a swapchain on the
// Activity's surface (vkCreateAndroidSurfaceKHR) instead of Present
// (ADR-382). It is optional, like [Win32SurfacePresenter], and found by a
// type assertion.
//
// The system takes the surface away when the app leaves the screen and gives
// another one when it returns. It destroys it as soon as a callback on its
// main thread returns, so the surface is lent: that callback waits until
// the renderer has given it back.
//
// One thing at a time draws on a surface. The CPU may follow a renderer: once
// the surface is given back, Present works. A renderer may not follow the
// CPU, whose connection to a surface ends only with it: from a Present to
// the next surface, SurfaceFree is false.
//
// All methods belong to the UI thread.
type AndroidSurfacePresenter interface {
	// SurfaceFree reports whether a renderer may present the window's
	// frames: false once the CPU drew on the surface there is, and when the
	// window is closed. It is true while there is no surface.
	SurfaceFree() bool

	// TakeSurface lends the surface to the caller and returns its
	// ANativeWindow, or 0 when there is none now (the app is in the
	// background) or it is not free: the caller presents nothing, and a
	// ConfigureEvent comes with the next surface. The window calls release
	// on the UI thread when it must be given back: the system takes it, or
	// the window closes. In release the caller destroys its swapchain and
	// its VkSurfaceKHR and calls GiveSurface.
	TakeSurface(release func()) (window uintptr)

	// GiveSurface tells that the caller destroyed what it had on the
	// surface it took. It does nothing without one.
	GiveSurface()

	// SurfaceHeld reports whether the surface the caller took is still
	// the window's: false when it was given back, and from the moment the
	// system wants it, which may be in the middle of a frame. What fails
	// on it then is not the renderer's fault.
	SurfaceHeld() bool

	// SurfacePresented tells the window that the caller presented a frame,
	// with the damage since the previous one (nil: the whole frame).
	SurfacePresented(damage []image.Rectangle)
}
