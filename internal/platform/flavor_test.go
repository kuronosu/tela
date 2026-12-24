package platform

import (
	"runtime"
	"testing"
)

func TestFlavor(t *testing.T) {
	for goos, want := range map[string]Flavor{
		"darwin": FlavorMac, "ios": FlavorMac, "android": FlavorLinux, "windows": FlavorWindows, "linux": FlavorLinux,
		"freebsd": FlavorLinux, "openbsd": FlavorLinux, "": FlavorLinux,
	} {
		if got := FlavorOf(goos); got != want {
			t.Errorf("FlavorOf(%q) = %v, want %v", goos, got, want)
		}
	}
	if HostFlavor() != FlavorOf(runtime.GOOS) {
		t.Errorf("HostFlavor() = %v on %s", HostFlavor(), runtime.GOOS)
	}
	if FlavorHost.Resolve() != HostFlavor() || Flavor(99).Resolve() != HostFlavor() {
		t.Error("FlavorHost and unknown values must resolve to the host's flavor")
	}
	for _, f := range []Flavor{FlavorLinux, FlavorWindows, FlavorMac} {
		if f.Resolve() != f {
			t.Errorf("%v.Resolve() = %v", f, f.Resolve())
		}
		mac := f == FlavorMac
		if f.CmdOrCtrl(true, false) != !mac || f.CmdOrCtrl(false, true) != mac || f.CmdOrCtrl(false, false) {
			t.Errorf("%v.CmdOrCtrl is wrong", f)
		}
	}
	if FlavorHost.CmdOrCtrl(false, true) != (HostFlavor() == FlavorMac) {
		t.Error("FlavorHost.CmdOrCtrl does not follow the host")
	}
	for f, s := range map[Flavor]string{FlavorHost: "host", FlavorLinux: "linux", FlavorWindows: "windows", FlavorMac: "mac", 99: "?"} {
		if f.String() != s {
			t.Errorf("%d.String() = %q, want %q", f, f.String(), s)
		}
	}
}

// ParseAccelerator's CmdOrCtrl follows the host's flavor, as before.
func TestParseAcceleratorHostFlavor(t *testing.T) {
	want := Accelerator{ModCtrl, "s"}
	if HostFlavor() == FlavorMac {
		want = Accelerator{ModSuper, "s"}
	}
	if got, err := ParseAccelerator("CmdOrCtrl+S"); err != nil || got != want {
		t.Errorf("ParseAccelerator(CmdOrCtrl+S) = %+v, %v; want %+v", got, err, want)
	}
}

func TestBrowserOS(t *testing.T) {
	for _, tt := range []struct{ name, agent, want string }{
		{"macOS", "", "darwin"},
		{"MacIntel", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)", "darwin"},
		{"iPhone", "", "darwin"},
		{"Windows", "", "windows"},
		{"Win32", "", "windows"},
		{"Linux x86_64", "Mozilla/5.0 (X11; Linux x86_64)", "linux"},
		{"Android", "", "linux"},
		{"Chrome OS", "", "linux"},
		{"", "Mozilla/5.0 (iPad; CPU OS 17_0 like Mac OS X)", "darwin"},
		{"", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)", "windows"},
		{"", "", "js"},
	} {
		if got := browserOS(tt.name, tt.agent); got != tt.want {
			t.Errorf("browserOS(%q, %q) = %q, want %q", tt.name, tt.agent, got, tt.want)
		}
	}
}
