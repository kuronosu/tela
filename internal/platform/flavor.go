package platform

import "strings"

// Flavor is a platform's conventions for keys and text editing (ADR-221):
// which modifier is the primary one of shortcuts (Command on a Mac,
// Control elsewhere), the key bindings of text fields and their word
// rules. It is separate from the backend that runs, so the conventions of
// any platform can be tested on any OS: a Tree takes its flavor from
// core.Config.Flavor and telatest.PlatformKeys sets it.
//
// The zero value, FlavorHost, means the flavor of the OS the program runs
// on ([HostFlavor]); Resolve turns it into one of the others.
type Flavor uint8

// The flavors.
const (
	// FlavorHost is the flavor of the OS the program runs on.
	FlavorHost Flavor = iota
	// FlavorLinux is the conventions of Linux and the BSDs (GTK's and
	// Chromium's on Linux): Control shortcuts.
	FlavorLinux
	// FlavorWindows is Windows' conventions: Control shortcuts, Windows'
	// word rules.
	FlavorWindows
	// FlavorMac is macOS's conventions: Command shortcuts, Option by word.
	FlavorMac
)

// hostFlavor is FlavorOf(hostOS()), computed once.
var hostFlavor = FlavorOf(hostOS())

// browserOS returns the runtime.GOOS value of the system a browser runs on,
// from its navigator.userAgentData.platform or navigator.platform ("macOS",
// "MacIntel", "Win32", "Linux x86_64", "iPhone") and its user agent, which
// decides when the first says nothing. iOS and iPadOS count as darwin: their
// hardware keyboards have the Mac's shortcuts.
func browserOS(name, agent string) string {
	for _, s := range [...]string{name, agent} {
		s = strings.ToLower(s)
		switch {
		case strings.Contains(s, "mac"), strings.Contains(s, "iphone"), strings.Contains(s, "ipad"), strings.Contains(s, "ipod"):
			return "darwin"
		case strings.Contains(s, "win"):
			return "windows"
		case strings.Contains(s, "android"), strings.Contains(s, "linux"), strings.Contains(s, "cros"), strings.Contains(s, "chrome os"), strings.Contains(s, "x11"):
			return "linux"
		}
	}
	return "js"
}

// HostFlavor returns the flavor of the OS the program runs on: FlavorMac
// on darwin and ios, FlavorWindows on windows, FlavorLinux anywhere else; in a
// browser, that of the system the browser runs on. It is the only place the
// key and editing conventions read the OS.
func HostFlavor() Flavor { return hostFlavor }

// FlavorOf returns the flavor of the OS named by goos, a runtime.GOOS
// value: FlavorMac for "darwin" and "ios" (a hardware keyboard there has the
// Mac's shortcuts), FlavorWindows for "windows", FlavorLinux for anything
// else, "android" included.
func FlavorOf(goos string) Flavor {
	switch goos {
	case "darwin", "ios":
		return FlavorMac
	case "windows":
		return FlavorWindows
	}
	return FlavorLinux
}

// Resolve returns f, or [HostFlavor] for FlavorHost (and for an unknown
// value).
func (f Flavor) Resolve() Flavor {
	switch f {
	case FlavorLinux, FlavorWindows, FlavorMac:
		return f
	}
	return HostFlavor()
}

// CmdOrCtrl reports whether the primary modifier of shortcuts is held:
// Super (Command) under FlavorMac, Ctrl under the others (FlavorHost is
// resolved first). It tests that one modifier, as React Aria's
// isCtrlKeyPressed and Playwright's ControlOrMeta do.
func (f Flavor) CmdOrCtrl(ctrl, meta bool) bool {
	if f.Resolve() == FlavorMac {
		return meta
	}
	return ctrl
}

// String returns "host", "linux", "windows" or "mac".
func (f Flavor) String() string {
	switch f {
	case FlavorHost:
		return "host"
	case FlavorLinux:
		return "linux"
	case FlavorWindows:
		return "windows"
	case FlavorMac:
		return "mac"
	}
	return "?"
}
