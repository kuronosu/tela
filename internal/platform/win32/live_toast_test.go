//go:build windows

package win32

import (
	"flag"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	winreg "golang.org/x/sys/windows/registry"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/assoc"
)

// Live tests of the WinRT toasts (toast_windows.go). They need an attended
// Windows 10 1809+ or 11 desktop (TELA_LIVE=1, like the other shell tests).
// TestLiveToast drives everything WinRT can be made to do without a user;
// TestLiveToastClick (TELA_LIVE_CLICK=1 as well) waits for a person to
// click a button and then a toast's body.

const liveToastAppID = "dev.telaui.tela-live-toast"

// liveToastLink is the link TestLiveToastActivator's click brings back.
var liveToastLink = awkwardLinks[1]

// liveToastBackend returns a backend whose app ID is liveToastAppID, and
// removes the AUMID registration afterwards when the test created it.
func liveToastBackend(t *testing.T) *Backend {
	t.Helper()
	requireLiveShell(t)
	key := aumidKeyPrefix + toastAUMID(liveToastAppID)
	names, _ := hkcuRegistry{}.ValueNames(key)
	if names == nil {
		t.Cleanup(func() { _ = winreg.DeleteKey(winreg.CURRENT_USER, key) })
	}
	server := clsidKeyPrefix + "{" + assoc.ToastActivatorCLSID(liveToastAppID) + "}"
	if names, _ := (hkcuRegistry{}).ValueNames(server); names == nil {
		t.Cleanup(func() { deleteRegistryTree(t, server) })
	}
	b := liveBackend(t)
	b.Desktop().SetAppID(liveToastAppID)
	return b
}

func liveToast(title string) platform.Notification {
	return platform.Notification{
		Title: title, Body: "Tela live test: " + time.Now().Format(time.TimeOnly), Icon: testIcon(),
		Actions: []platform.NotificationAction{{ID: "first", Label: "First"}, {ID: "second", Label: "Second"}},
	}
}

// TestLiveToast shows a toast with two actions, replaces it, hides it
// through WinRT (whose Dismissed event, ApplicationHidden, must arrive
// through the delegate as NotificationClosed), then shows and withdraws a
// second one (CloseNotification reports nothing). No delegate object is
// left alive afterwards, and the AUMID is registered with Tela's marker.
func TestLiveToast(t *testing.T) {
	b := liveToastBackend(t)
	d := b.Desktop()
	comServers.Lock()
	baseline := len(comServers.m)
	comServers.Unlock()
	var (
		started, closing atomic.Bool
		first, second    platform.NotificationID
		events           []platform.NotificationEvent
		skip             string
	)
	runLive(t, b, openWindow(t, b), func(w platform.Window, e platform.Event) {
		tst := &b.desk.toast
		switch e := e.(type) {
		case platform.FrameEvent:
			presentSolid(t, w, color.RGBA{R: 255, G: 255, A: 255})
			if started.Swap(true) {
				return
			}
			id, err := d.Notify(liveToast("Toast with two actions"))
			if err != nil {
				t.Errorf("Notify: %v", err)
				b.Quit()
				return
			}
			if tst.err != nil || tst.entries[id] == nil {
				skip = fmt.Sprintf("the notification was a balloon: %v", tst.err)
				b.Quit()
				return
			}
			first = id
			serial := tst.entries[id].serial
			if err := b.replaceToast(id, liveToast("Replaced toast")); err != nil {
				t.Errorf("replaceToast: %v", err)
			}
			if en := tst.entries[id]; en == nil || en.serial == serial || len(tst.entries) != 1 {
				t.Errorf("after replaceToast: entry %+v, %d entries", en, len(tst.entries))
			}
			time.AfterFunc(2*time.Second, func() { b.Wake() })
		case platform.WakeEvent:
			if en := tst.entries[first]; en != nil && !closing.Load() {
				// What a user's dismissal or a timeout does, but through the
				// app's notifier: WinRT raises Dismissed on our delegate.
				closing.Store(true)
				if hr := en.notifier.call(vtNotifierHide, uintptr(en.toast)); hr < 0 {
					t.Errorf("ToastNotifier.Hide = %#x", uint32(hr))
				}
				time.AfterFunc(5*time.Second, func() { b.Wake() }) // in case the event never comes
				return
			}
			if second != 0 {
				b.Quit() // the second toast was withdrawn a second ago and reported nothing
				return
			}
			t.Errorf("no NotificationClosed within 5 s of ToastNotifier.Hide")
			b.Quit()
		case platform.NotificationEvent:
			events = append(events, e)
			if second != 0 {
				return
			}
			id, err := d.Notify(liveToast("Withdrawn toast"))
			if err != nil || tst.entries[id] == nil {
				t.Errorf("second Notify = %d, %v (entries %v)", id, err, tst.entries)
				b.Quit()
				return
			}
			second = id
			if err := d.CloseNotification(id); err != nil {
				t.Errorf("CloseNotification: %v", err)
			}
			if err := d.CloseNotification(id); err != nil {
				t.Errorf("CloseNotification twice: %v", err)
			}
			if len(tst.entries) != 0 {
				t.Errorf("%d toasts left after CloseNotification", len(tst.entries))
			}
			time.AfterFunc(time.Second, func() { b.Wake() })
		}
	})
	if skip != "" {
		t.Skip(skip)
	}
	if want := []platform.NotificationEvent{{ID: first, Kind: platform.NotificationClosed}}; fmt.Sprint(events) != fmt.Sprint(want) {
		t.Errorf("notification events = %+v, want %+v", events, want)
	}
	if second != 0 && second != first+1 { // IDs are shared with the balloons and never reused
		t.Errorf("second ID %d after %d", second, first)
	}
	comServers.Lock()
	left := len(comServers.m) - baseline
	comServers.Unlock()
	if left != 0 {
		t.Errorf("%d COM objects of the toasts still alive after Run", left)
	}
	key := aumidKeyPrefix + toastAUMID(liveToastAppID)
	for _, name := range []string{aumidMarker, "DisplayName"} {
		if _, ok, err := (hkcuRegistry{}).String(key, name); !ok || err != nil {
			t.Errorf("HKCU\\%s has no %s (%v)", key, name, err)
		}
	}
}

// TestLiveToastClick asks a person to click the "Second" button of a toast,
// then the body of another, and checks the events (TELA_LIVE_CLICK=1).
func TestLiveToastClick(t *testing.T) {
	if os.Getenv("TELA_LIVE_CLICK") != "1" {
		t.Skip("set TELA_LIVE_CLICK=1 (with TELA_LIVE=1) and click the toasts within 60 s")
	}
	b := liveToastBackend(t)
	d := b.Desktop()
	var (
		started atomic.Bool
		ids     []platform.NotificationID
		events  []platform.NotificationEvent
	)
	timer := time.AfterFunc(120*time.Second, b.Quit)
	defer timer.Stop()
	openWindow(t, b)()
	notify := func(title string) {
		id, err := d.Notify(liveToast(title))
		if err != nil || b.desk.toast.entries[id] == nil {
			t.Errorf("Notify = %d, %v (toasts: %v)", id, err, b.desk.toast.err)
			b.Quit()
			return
		}
		ids = append(ids, id)
	}
	err := b.Run(platform.HandlerFunc(func(w platform.Window, e platform.Event) {
		switch e := e.(type) {
		case platform.FrameEvent:
			presentSolid(t, w, color.RGBA{R: 255, G: 255, A: 255})
			if !started.Swap(true) {
				notify("Click the button \"Second\"")
			}
		case platform.NotificationEvent:
			events = append(events, e)
			if len(events) == 1 {
				notify("Click this toast (not a button)")
				return
			}
			b.Quit()
		}
	}))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(ids) != 2 {
		t.Fatalf("toasts shown: %v; events %+v", ids, events)
	}
	want := []platform.NotificationEvent{
		{ID: ids[0], Kind: platform.NotificationActionInvoked, Action: "second"},
		{ID: ids[1], Kind: platform.NotificationActivated},
	}
	if fmt.Sprint(events) != fmt.Sprint(want) {
		t.Errorf("events = %+v, want %+v", events, want)
	}
}

// TestLiveToastActivator shows a toast and ends Run, as an app that exits
// with its toast still on screen or in the Action Center, and checks the
// registration that lets a click start the app again (ADR-297): the
// CLSID's LocalServer32 command and Tela's marker, and the AUMID's
// CustomActivator. Then it does what the shell does for a click on the
// toast's "Second" button (activateToastServer), or with TELA_LIVE_CLICK=1
// asks a person for the click within 60 s: COM starts this test binary again
// (TestLiveToastActivatedChild), whose Run gets the button's link as a
// LaunchEvent and writes it to a file this test reads.
func TestLiveToastActivator(t *testing.T) {
	click := os.Getenv("TELA_LIVE_CLICK") == "1"
	result := filepath.Join(t.TempDir(), "activated.txt")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// The child test: flag.Args() after "--" are what the app would
	// see after its executable (COM may append -Embedding).
	old := toastActivatorCommand
	toastActivatorCommand = func() (string, error) {
		return `"` + exe + `" -test.run=^TestLiveToastActivatedChild$ -test.v -- ` + assoc.ToastActivatorFlag + ` "` + result + `"`, nil
	}
	t.Cleanup(func() { toastActivatorCommand = old })
	b := liveToastBackend(t)
	d := b.Desktop()
	var (
		started atomic.Bool
		id      platform.NotificationID
	)
	runLive(t, b, openWindow(t, b), func(w platform.Window, e platform.Event) {
		if _, ok := e.(platform.FrameEvent); !ok {
			return
		}
		presentSolid(t, w, color.RGBA{G: 160, B: 255, A: 255})
		if started.Swap(true) {
			return
		}
		var err error
		// Windows must take the longest links on the body and on every
		// button; Second's is the one the click brings back.
		n := liveToast("Click \"Second\" after this window closed")
		longest := awkwardLinks[len(awkwardLinks)-1]
		n.Open = longest
		for _, l := range []string{"Third", "Fourth", "Fifth"} {
			n.Actions = append(n.Actions, platform.NotificationAction{ID: l, Label: l})
		}
		for i := range n.Actions {
			n.Actions[i].Open = longest
		}
		n.Actions[1].Open = liveToastLink
		if id, err = d.Notify(n); err != nil {
			t.Errorf("Notify: %v", err)
		} else if b.desk.toast.entries[id] == nil {
			t.Errorf("the notification was a balloon (%v): this test needs Windows 10 1809 or later", b.desk.toast.err)
		}
		b.Quit() // the app exits; its toast stays
	})
	if t.Failed() {
		return
	}
	if b.desk.activator.clsid != "" {
		t.Errorf("the class object is still registered after Run")
	}
	reg := hkcuRegistry{}
	clsid := assoc.ToastActivatorCLSID(liveToastAppID)
	server := clsidKeyPrefix + "{" + clsid + "}"
	want, _ := toastActivatorCommand()
	if v, ok, err := reg.String(server+`\LocalServer32`, ""); !ok || err != nil || v != want {
		t.Errorf("HKCU\\%s\\LocalServer32 = %q, %v, %v; want %q", server, v, ok, err, want)
	}
	if _, ok, _ := reg.String(server, aumidMarker); !ok {
		t.Errorf("HKCU\\%s has no %s", server, aumidMarker)
	}
	aumidKey := aumidKeyPrefix + toastAUMID(liveToastAppID)
	if v, ok, err := reg.String(aumidKey, customActivatorValue); !ok || err != nil || v != "{"+clsid+"}" {
		t.Errorf("HKCU\\%s\\%s = %q, %v, %v; want {%s}", aumidKey, customActivatorValue, v, ok, err, clsid)
	}
	if click {
		t.Logf("click the button \"Second\" of the toast %d (on screen or in the Action Center) within 60 s", id)
	} else {
		defer removeToast(t, id, toastGroup(b.start))
		activateToastServer(t, clsid, toastArguments(id, toastRun(b.start), "second", liveToastLink))
	}
	wantEvent := fmt.Sprintf("notification@start %q", []string{liveToastLink})
	for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); time.Sleep(250 * time.Millisecond) {
		if _, err := os.Stat(result); err != nil {
			continue
		}
		time.Sleep(250 * time.Millisecond) // the child may still be writing
		data, _ := os.ReadFile(result)
		got, cmdline, _ := strings.Cut(string(data), "\n")
		if got != wantEvent {
			t.Errorf("the process COM started reported %s, want %s (its command line: %s)", got, wantEvent, cmdline)
		}
		if strings.Contains(cmdline, assoc.ToastActivatorFlag) || strings.Contains(strings.ToLower(cmdline), "embedding") {
			t.Errorf("the app saw COM's flags on its command line: %s", cmdline)
		}
		return
	}
	t.Errorf("no process reported the click within 60 s (COM runs: %s)", want)
}

// removeToast takes the toast id of an ended run out of the Action Center,
// where no click closed it.
func removeToast(t *testing.T, id platform.NotificationID, group string) {
	t.Helper()
	b := liveBackend(t)
	b.Desktop().SetAppID(liveToastAppID)
	if err := b.startToasts(); err != nil {
		t.Errorf("startToasts: %v", err)
	}
	if history := b.desk.toast.history; history != 0 {
		tag, _ := newHString(fmt.Sprint(id))
		g, _ := newHString(group)
		aumid, _ := newHString(b.toastAppAUMID())
		if hr := history.call(vtHistoryRemoveGroupedTagWithID, uintptr(tag), uintptr(g), uintptr(aumid)); hr < 0 {
			t.Errorf("removing the toast: %#x", uint32(hr))
		}
		tag.free()
		g.free()
		aumid.free()
	}
}

// activateToastServer makes COM start the registered server of clsid and
// calls its activator with args, as the shell does for a click.
func activateToastServer(t *testing.T, clsid, args string) {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if r, _, _ := procOleInitialize.Call(0); int32(uint32(r)) < 0 {
		t.Fatalf("OleInitialize = %#x", uint32(r))
	}
	defer procOleUninitialize.Call()
	id := guidOf(clsid)
	var p uintptr
	r, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&id)), 0, clsctxLocalServer,
		uintptr(unsafe.Pointer(&iidNotificationActivationCallback)), uintptr(unsafe.Pointer(&p)))
	if hr := int32(uint32(r)); hr < 0 || p == 0 {
		t.Fatalf("CoCreateInstance(%s) = %#x", clsid, uint32(hr))
	}
	defer comObject(p).release()
	if hr := activateToast(comObject(p), args); hr != sOK {
		t.Errorf("Activate = %#x", uint32(hr))
	}
}

// TestLiveToastActivatedChild is the app COM starts for
// TestLiveToastActivator's click; it skips in any other run. Its Run
// registers the activator of the test's app ID, waits up to 30 s for the
// click, and writes the events and its command line to the
// file named after the flag.
func TestLiveToastActivatedChild(t *testing.T) {
	// init removed the activator's flags from the command line, which
	// leaves the result file after "--".
	args := flag.Args()
	if !startedByToast || len(args) != 1 {
		t.Skip("started by COM for TestLiveToastActivator only")
	}
	result := args[0]
	b, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	b.Desktop().SetAppID(liveToastAppID)
	timer := time.AfterFunc(30*time.Second, b.Quit)
	defer timer.Stop()
	var events []string
	err = b.Run(platform.HandlerFunc(func(_ platform.Window, e platform.Event) {
		switch e := e.(type) {
		case platform.LaunchEvent:
			s := e.Source.String()
			if e.AtStart {
				s += "@start"
			}
			events = append(events, fmt.Sprintf("%s %q", s, e.Launch.Args))
		case platform.NotificationEvent:
			events = append(events, fmt.Sprintf("%+v", e))
		default:
			return
		}
		time.AfterFunc(time.Second, b.Quit) // a second report would show
	}))
	if err != nil {
		t.Errorf("Run: %v", err)
	}
	if err := os.WriteFile(result, []byte(strings.Join(events, "; ")+"\n"+strings.Join(os.Args, " ")), 0o600); err != nil {
		t.Fatal(err)
	}
}
