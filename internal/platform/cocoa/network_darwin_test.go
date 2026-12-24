//go:build darwin

package cocoa

import (
	"slices"
	"testing"
	"time"

	"github.com/ebitengine/purego"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/platform"
)

// TestNetwork: macOS answers whether there is a network, whatever it is here,
// and the changes, for which the test calls the C callback, reach the watchers from
// a pass.
func TestNetwork(t *testing.T) {
	b := newBackend(t)
	d := b.Desktop().(platform.NetworkDesktop)
	var got, stopped []bool
	inPass := true
	desktopRun(t, b, 20*time.Second, func(*Window) {
		start := time.Now()
		online := d.Online()
		took := time.Since(start)
		n := b.desk.network
		if n.target == 0 {
			t.Errorf("no SCNetworkReachability: %v", darwin.LoadSystemConfiguration())
			return
		}
		flags := new(uint32)
		ok := darwin.SCNetworkReachabilityGetFlags(n.target, flags)
		t.Logf("Online = %t in %v; flags %#x, %t", online, took, *flags, ok)
		if !ok {
			t.Error("SCNetworkReachabilityGetFlags = false")
		}
		// From a known state, and without the system's own changes.
		darwin.SCNetworkReachabilitySetCallback(n.target, 0, nil)
		n.offline = false
		d.WatchNetwork(func(online bool) {
			got = append(got, online)
			inPass = inPass && b.pumping
			if online == d.Online() {
				return
			}
			t.Errorf("Online = %t while told %t", !online, online)
		})
		d.WatchNetwork(func(online bool) { stopped = append(stopped, online) })()
		for _, flags := range []uint32{reachable, 0, 0, reachable | connectionRequired, reachable} {
			purego.SyscallN(networkCallback(), n.target, uintptr(flags), b.id)
			purego.SyscallN(networkCallback(), n.target, uintptr(flags), 1<<40) // of no backend
		}
		if len(got) != 0 {
			t.Error("a watcher ran inside the callback, want a later pass")
		}
	}, func(*Window, platform.Event) bool { return len(got) >= 2 || t.Failed() })
	if !slices.Equal(got, []bool{false, true}) || len(stopped) != 0 || !inPass {
		t.Errorf("the watcher got %v (from a pass: %t), the stopped one %v; want [false true] and none", got, inPass, stopped)
	}
	onMain(func() {
		if n := b.desk.network; n == nil || n.target != 0 {
			t.Error("the reachability outlived Run")
		}
		d.Online()
		d.WatchNetwork(func(bool) {})()
	})
}
