package platform

// AwakeDesktop is a [Desktop] that keeps the screen on (contract v22, ADR-370).
// It is optional: a Desktop that does not implement it cannot, and one that does
// may answer [ErrUnsupported] still.
//
// The web backend has navigator.wakeLock. Linux has the Inhibit of the portal
// (org.freedesktop.portal.Inhibit, idle) and of org.freedesktop.ScreenSaver, and
// Wayland zwp_idle_inhibit_manager_v1 for a surface; Windows PowerSetRequest or
// SetThreadExecutionState, on one thread; macOS IOPMAssertionCreateWithName.
// All of them end with the process.
type AwakeDesktop interface {
	// KeepAwake keeps the screen on, and the computer from sleeping for want of
	// input, until it is called with false. It is not counted: the caller calls
	// it when that changes. reason is for the systems that show why, in the
	// user's language ("Playing a video"); it may be "". A browser stops while
	// nobody sees the page, and the backend starts it again. UI thread.
	KeepAwake(on bool, reason string) error
}
