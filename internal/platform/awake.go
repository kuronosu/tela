package platform

// AwakeDesktop is a [Desktop] that keeps the screen on (contract v22, ADR-370).
// It is optional: a Desktop that does not implement it cannot, and one that does
// may answer [ErrUnsupported] still.
//
// The web backend has navigator.wakeLock, and Linux the Inhibit of the portal
// (org.freedesktop.portal.Inhibit: idle and suspend), else that of
// org.freedesktop.ScreenSaver, else, on Wayland, zwp_idle_inhibit_manager_v1
// (ADR-375). Windows has a power request (PowerSetRequest) and macOS IOKit's
// IOPMAssertionCreateWithName, which answer at once. On phones it counts while
// the app is on the screen: iOS has UIApplication's idleTimerDisabled, and Android
// FLAG_KEEP_SCREEN_ON. All of them end with the process.
type AwakeDesktop interface {
	// KeepAwake keeps the screen on, and the computer from sleeping for want of
	// input, until it is called with false. It is not counted: the caller calls
	// it when that changes. reason is for the systems that show why, in the
	// user's language ("Playing a video"); with "" they get the text of
	// StringAwakeReason. A browser stops while nobody sees the page, and the
	// backend starts it again. UI thread.
	//
	// It does not wait for a system that is slow to answer (D-Bus): it returns
	// nil then, and if the answer is that it cannot, or it no longer can, failed
	// is called with why, later on the UI thread, once, and the screen is no
	// longer kept on. failed may be nil, as it is with false; it is not called
	// after KeepAwake(false), nor when KeepAwake returned an error.
	KeepAwake(on bool, reason string, failed func(error)) error
}
