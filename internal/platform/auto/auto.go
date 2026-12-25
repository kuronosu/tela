// Package auto selects the platform backend for the current environment.
//
// New is the single entry point used by applications and tools: it returns
// the native backend of the OS (Wayland or X11 on Linux, Win32 on Windows,
// Cocoa on macOS), or the headless backend when the user asks for it with
// TELA_BACKEND=headless.
//
// # Linux
//
// TELA_BACKEND selects a backend explicitly: "wayland", "x11" or "headless".
// When it is set, exactly that backend is used and its error, if any, is
// returned as is. When it is not set, Wayland is tried first and X11 second;
// a candidate is skipped only if its constructor reports
// [platform.ErrUnavailable] (for example WAYLAND_DISPLAY is not set).
// Any other error is a real failure and is returned without trying the next
// candidate.
//
// # Windows
//
// The native backend is win32. TELA_BACKEND accepts "win32" or "headless";
// New must be called on the goroutine that runs the event loop, because the
// backend binds it to its OS thread.
//
// # macOS
//
// The native backend is cocoa. TELA_BACKEND accepts "cocoa" or "headless";
// New must be called on the main thread (AppKit runs only there; tela.Run
// is), and without a window server session (an SSH login) the error wraps
// [platform.ErrUnavailable].
//
// # Other systems
//
// In a browser the backend is web, and there is no headless one: a page sets
// no variable, and pays for what it links. Elsewhere only
// TELA_BACKEND=headless works until the native backend of the OS is
// implemented. Android and iOS are among them (ADR-393): the files of Linux
// and macOS exclude them by name, because GOOS=android satisfies the linux
// build tag and GOOS=ios the darwin one.
package auto

import (
	"fmt"
	"os"
	"strings"

	"github.com/kuronosu/tela/internal/platform"
)

// EnvBackend is the environment variable that overrides backend selection.
const EnvBackend = "TELA_BACKEND"

// New returns the backend for the current environment. See the package
// documentation for the selection rules.
func New() (platform.Backend, error) {
	name := strings.TrimSpace(os.Getenv(EnvBackend))
	if name == "headless" {
		return newHeadless()
	}
	Prefetch() // nothing if the caller did
	var b platform.Backend
	var err error
	if name == "" {
		b, err = native()
	} else {
		b, err = named(name)
	}
	if err != nil {
		DropPrefetch()
	}
	return b, err
}

// Prefetch starts, on other goroutines, the reads of system state that
// the backend New returns needs before its first frame, so that they
// overlap the work before it instead of following it on the UI thread
// (core.Run calls it at its start, New for its other callers). On Linux, unless TELA_BACKEND selects
// the headless backend, that is the XDG Desktop Portal's settings
// (freedesktop.PrefetchSettings), taken over by the Wayland or X11
// backend's desktop services, or given up by DropPrefetch; elsewhere it does
// nothing. Safe from any goroutine.
func Prefetch() {
	name := strings.TrimSpace(os.Getenv(EnvBackend))
	if name != "headless" {
		prefetch(name)
	}
}

// DropPrefetch gives up what Prefetch started and no backend took, such as
// when none started: on Linux it closes the read's D-Bus connection. It does
// nothing otherwise. Safe from any goroutine.
func DropPrefetch() { dropPrefetch() }

// errUnknown is the error for an invalid TELA_BACKEND value.
func errUnknown(name string, valid []string) error {
	return fmt.Errorf("auto: unknown %s=%q; valid values are %s", EnvBackend, name, strings.Join(valid, ", "))
}
