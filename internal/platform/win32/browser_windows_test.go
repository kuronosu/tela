package win32

import (
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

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
		if b.ran {
			return
		}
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

// TestNetwork asks for the routes, and takes a change of them that Windows
// tells on a thread of its own.
func TestNetwork(t *testing.T) {
	b := serviceBackend(t)
	d := b.Desktop().(platform.NetworkDesktop)
	if b.desk.network != nil {
		t.Error("the network is followed before anybody asks")
	}
	online := d.Online()
	n := b.desk.network
	t.Logf("online: %v, %d subscriptions", online, len(n.handles))
	// Connecting a UDP socket sends nothing, and fails without a route. (Not
	// net.Dial, which sets an option that Wine lacks.)
	routed := func(family int, to windows.Sockaddr) bool {
		s, err := windows.Socket(family, windows.SOCK_DGRAM, windows.IPPROTO_UDP)
		if err != nil {
			t.Log(err)
			return false
		}
		defer windows.Closesocket(s)
		if err = windows.Connect(s, to); err != nil {
			t.Log(err)
		}
		return err == nil
	}
	v4 := routed(windows.AF_INET, &windows.SockaddrInet4{Port: 9, Addr: [4]byte{192, 0, 2, 1}})
	v6 := routed(windows.AF_INET6, &windows.SockaddrInet6{Port: 9, Addr: [16]byte{0x20, 0x01, 0x0d, 0xb8, 15: 1}})
	if want := v4 || v6; online != want {
		t.Errorf("Online() = %v, and a socket finds a route: %v", online, want)
	}
	if !inWine() && len(n.handles) != 2 {
		t.Errorf("%d subscriptions, want 2", len(n.handles))
	}

	var got []bool
	var stop func()
	stop = d.WatchNetwork(func(on bool) {
		got = append(got, on)
		stop()
		n.set(!on)
		b.answer(b.Quit)
	})
	d.WatchNetwork(func(bool) { t.Error("a stopped watcher was called") })()
	// As if the last answer had been the other: the callback has the real one
	// read again.
	n.online, n.told = !online, !online
	go networkCallback(n.id, 0, 0)
	timeout := time.AfterFunc(20*time.Second, b.Quit)
	defer timeout.Stop()
	if err := b.Run(platform.HandlerFunc(func(platform.Window, platform.Event) {})); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []bool{online}) {
		t.Errorf("the watcher got %v, want %v once", got, online)
	}
	networkCallback(n.id, 0, 0) // late: nobody is there
	if b.desk.networkEnd != nil || networkStates.m[n.id] != nil {
		t.Error("the subscription outlives the backend")
	}
	if !d.Online() {
		t.Error("Online() after Run: want true, as where nobody tells")
	}
}
