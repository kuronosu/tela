package win32

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

// The services of contract v22 (ADR-375), against the real Windows, or Wine
// where it has them. None opens a window of the system's or asks the user.

// serviceBackend returns a backend that nobody runs until the test ends.
func serviceBackend(t *testing.T) *Backend {
	t.Helper()
	b, err := New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		b.Quit()
		_ = b.Run(platform.HandlerFunc(func(platform.Window, platform.Event) {}))
	})
	return b
}

// TestKeepAwake sets and ends power requests, and reads them with powercfg
// where the user may (an administrator, as in CI).
func TestKeepAwake(t *testing.T) {
	b := serviceBackend(t)
	d := b.Desktop().(platform.AwakeDesktop)
	fail := func(err error) { t.Errorf("failed(%v): Windows answers at once", err) }
	const own, given = "tela test translated reason", "tela test given reason"
	b.Desktop().SetStrings(platform.Strings{platform.StringAwakeReason: own})
	err := d.KeepAwake(true, "", fail)
	if errors.Is(err, platform.ErrUnsupported) && inWine() {
		t.Skipf("Wine limitation: PowerCreateRequest is not implemented (%v)", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	requests := func(reason string, want bool) {
		t.Helper()
		out, err := exec.Command("powercfg", "/requests").Output()
		if err != nil {
			t.Logf("powercfg /requests, which needs an administrator: %v", err)
			return
		}
		if got := strings.Contains(string(out), reason); got != want {
			t.Errorf("powercfg /requests has %q: %v, want %v:\n%s", reason, got, want, out)
		}
	}
	requests(own, true)
	if err := d.KeepAwake(true, given, fail); err != nil { // already on
		t.Error(err)
	}
	for range 2 {
		if err := d.KeepAwake(false, "", nil); err != nil {
			t.Error(err)
		}
	}
	requests(own, false)
	if err := d.KeepAwake(true, given, fail); err != nil {
		t.Fatal(err)
	}
	requests(given, true)
	b.desktopShutdown()
	requests(given, false)
	if b.desk.awakeEnd != nil {
		t.Error("the request outlives the backend")
	}
}
