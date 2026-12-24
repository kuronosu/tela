//go:build darwin

package cocoa

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/platform"
)

// powerAssertions returns the "type: name" of the power assertions of this
// process.
func powerAssertions(t *testing.T) (list []string) {
	pool := darwin.PoolPush()
	defer darwin.PoolPop(pool)
	all, status, err := darwin.IOPMAssertionsByProcess()
	if err != nil || status != 0 {
		t.Errorf("IOPMCopyAssertionsByProcess: IOReturn %#x, %v", uint32(status), err)
		return nil
	}
	defer darwin.Release(all)
	if all == 0 {
		return nil
	}
	key := darwin.Sel("objectForKey:")
	for _, a := range darwin.ArrayItems(darwin.Send(all, key, darwin.NSNumberInt(os.Getpid()))) {
		text := func(name string) string { return darwin.GoString(darwin.Send(a, key, darwin.AutoString(name))) }
		list = append(list, text("AssertType")+": "+text("AssertName"))
	}
	return list
}

// TestKeepAwake: the assertion is there for the system while the screen is kept
// on, once however often it is asked for, and gone after, also when the backend
// ends.
func TestKeepAwake(t *testing.T) {
	const reason = "tela test: película"
	// powerd may take a moment to list what it was told.
	waitFor := func(name string, n int) {
		t.Helper()
		want := darwin.IOPMAssertPreventUserIdleDisplaySleep + ": " + name
		var got []string
		for range 100 {
			got = powerAssertions(t)
			if len(got)-len(slices.DeleteFunc(slices.Clone(got), func(s string) bool { return s == want })) == n {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Errorf("the process has the assertions %q, want %d of %q", got, n, want)
	}
	b := newBackend(t)
	keep := func(on bool, reason string) {
		t.Helper()
		err := b.Desktop().(platform.AwakeDesktop).KeepAwake(on, reason, func(err error) { t.Errorf("failed: %v", err) })
		if err != nil {
			t.Errorf("KeepAwake(%t, %q): %v", on, reason, err)
		}
	}
	desktopRun(t, b, 60*time.Second, func(*Window) {
		keep(false, "")
		keep(true, reason)
		keep(true, reason)
		waitFor(reason, 1)
		t.Logf("assertions: %s", strings.Join(powerAssertions(t), ", "))
		keep(false, "")
		keep(false, "")
		waitFor(reason, 0)
		b.Desktop().SetStrings(platform.Strings{platform.StringAwakeReason: "tela test: por defecto"})
		keep(true, "")
		waitFor("tela test: por defecto", 1)
	}, func(*Window, platform.Event) bool { return true })
	onMain(func() {
		waitFor("tela test: por defecto", 0)
		if err := b.Desktop().(platform.AwakeDesktop).KeepAwake(true, "", nil); err == nil {
			t.Error("KeepAwake after Run = nil, want an error")
		}
	})
}
