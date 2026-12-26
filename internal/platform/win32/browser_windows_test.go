package win32

import (
	"errors"
	"image"
	"image/color"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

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
	if errors.Is(err, platform.ErrUnsupported) {
		t.Skipf("Windows does not take the request here, as in Wine and in some virtual machines (%v)", err)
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
	n := b.desk.network.(*networkState)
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

// iconImage reads the color bitmap of an icon back.
func iconImage(t *testing.T, icon uintptr) *image.NRGBA {
	t.Helper()
	var ii iconInfo
	if r, _, e := user32.NewProc("GetIconInfo").Call(icon, uintptr(unsafe.Pointer(&ii))); r == 0 {
		t.Fatal("GetIconInfo:", e)
	}
	defer procDeleteObject.Call(ii.mask)
	defer procDeleteObject.Call(ii.color)
	var bm struct { // BITMAP
		typ, width, height, stride int32
		planes, bits               uint16
		data                       uintptr
	}
	if r, _, e := gdi32.NewProc("GetObjectW").Call(ii.color, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm))); r == 0 {
		t.Fatal("GetObjectW:", e)
	}
	img := image.NewNRGBA(image.Rect(0, 0, int(bm.width), int(bm.height)))
	hdr := bitmapInfo{bitmapInfoHeader: bitmapInfoHeader{
		size: bitmapInfoHeaderSize, width: bm.width, height: -bm.height, planes: 1, bitCount: 32, compression: biRGB,
	}}
	dc, _, _ := procGetDC.Call(0)
	defer procReleaseDC.Call(0, dc)
	if r, _, e := gdi32.NewProc("GetDIBits").Call(dc, ii.color, 0, uintptr(bm.height), uintptr(unsafe.Pointer(&img.Pix[0])), uintptr(unsafe.Pointer(&hdr)), dibRGBColors); r == 0 {
		t.Fatal("GetDIBits:", e)
	}
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+2] = img.Pix[i+2], img.Pix[i]
	}
	return img
}

// TestBadgeIcon reads the pictures of three numbers back from their icons.
func TestBadgeIcon(t *testing.T) {
	if textInk("8").Rect.Empty() && inWine() {
		t.Skip("Wine limitation: this one has no font to draw with")
	}
	seen := map[string]int{}
	for _, n := range []int{1, 42, 100} {
		icon := badgeIcon(n, 32)
		if icon == 0 {
			t.Fatalf("no icon for %d", n)
		}
		img := iconImage(t, icon)
		procDestroyIcon.Call(icon)
		if img.Rect != image.Rect(0, 0, 32, 32) {
			t.Fatalf("the icon of %d is %v", n, img.Rect)
		}
		red, white := 0, 0
		for y := range 32 {
			for x := range 32 {
				switch img.NRGBAAt(x, y) {
				case badgeColor:
					red++
				case color.NRGBA{0xFF, 0xFF, 0xFF, 0xFF}:
					white++
				}
			}
		}
		if red < 200 || white < 20 || img.NRGBAAt(0, 0).A != 0 {
			t.Errorf("the icon of %d has %d red pixels, %d white ones and a corner %v", n, red, white, img.NRGBAAt(0, 0))
		}
		if m, ok := seen[string(img.Pix)]; ok {
			t.Errorf("%d and %d look the same", n, m)
		}
		seen[string(img.Pix)] = n
	}
}

// TestSetBadge follows what is sent to the task bar for a window, a window it
// owns, and one whose button comes later.
func TestSetBadge(t *testing.T) {
	b := serviceBackend(t)
	d := b.Desktop().(platform.BadgeDesktop)
	app := platform.HandlerApp{ID: "dev.telaui.tela-test", Name: "Tela test"}
	set := func(n int) {
		t.Helper()
		if err := d.SetBadge(app, n); err != nil {
			t.Fatal(err)
		}
	}
	open := func(parent platform.Window) *Window {
		t.Helper()
		w, err := b.NewWindow(platform.WindowOptions{Title: "tela badge", Size: platform.Size{W: 200, H: 100}, Hidden: true, Parent: parent})
		if err != nil {
			t.Fatal(err)
		}
		return w.(*Window)
	}
	first := open(nil)
	open(first)
	set(0)
	if b.desk.badge != nil {
		t.Error("0 before any number starts something")
	}
	set(3)
	g := b.desk.badge.(*badge)
	idle := func() {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(time.Millisecond) {
			g.mu.Lock()
			sending := g.sending
			g.mu.Unlock()
			if !sending {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("the task bar does not take the number")
			}
		}
	}
	idle()           // the real one, or nothing under Wine
	g.sending = true // from here on it waits
	sent := func(what string, want map[uintptr]int) {
		t.Helper()
		if !maps.Equal(g.waiting, want) {
			t.Errorf("%s: %v waits, want %v", what, g.waiting, want)
		}
		clear(g.waiting)
	}
	set(3)
	sent("the same number", nil)
	set(120)
	sent("another number", map[uintptr]int{first.hwnd: 120})
	later := open(nil)
	sent("a window without a button", nil)
	procSendMessageW.Call(later.hwnd, uintptr(b.desk.badgeMessage), 0, 0)
	sent("its button", map[uintptr]int{later.hwnd: 120})
	procSendMessageW.Call(first.hwnd, wmDisplayChange, 0, 0)
	sent("the same size of icons", nil)
	g.side++ // as if they had had another one
	procSendMessageW.Call(first.hwnd, wmDisplayChange, 0, 0)
	sent("another size", map[uintptr]int{first.hwnd: 120, later.hwnd: 120})
	procSendMessageW.Call(later.hwnd, wmSettingChange, 0, 0)
	sent("the same change in another window", nil)
	set(0)
	sent("no number", map[uintptr]int{first.hwnd: 0, later.hwnd: 0})
	procSendMessageW.Call(later.hwnd, uintptr(b.desk.badgeMessage), 0, 0)
	sent("a button without a number", nil)
	g.side++
	procSendMessageW.Call(first.hwnd, wmDisplayChange, 0, 0)
	sent("another size without a number", nil)
}

// TestUnsaved asks a window whether the session may end, as Windows does, and
// reads the reason back from Windows, which is what lets a hidden window, as
// this one, hold it.
func TestUnsaved(t *testing.T) {
	b := serviceBackend(t)
	pw, err := b.NewWindow(platform.WindowOptions{Title: "tela unsaved", Size: platform.Size{W: 200, H: 100}, Hidden: true})
	if err != nil {
		t.Fatal(err)
	}
	w := pw.(*Window)
	hwnd := w.hwnd
	query := user32.NewProc("ShutdownBlockReasonQuery")
	if !available(query) {
		t.Log("the reasons are not read: this user32 has no ShutdownBlockReasonQuery (Wine 9)")
		if !inWine() {
			t.Error("which Windows has")
		}
	}
	check := func(what string, mayEnd uintptr, reason string) {
		t.Helper()
		const logoff = 0x80000000 // ENDSESSION_LOGOFF
		if r, _, _ := procSendMessageW.Call(hwnd, wmQueryEndSession, 0, logoff); r != mayEnd {
			t.Errorf("%s: WM_QUERYENDSESSION answers %d, want %d", what, r, mayEnd)
		}
		if !available(query) {
			return
		}
		var buf [256]uint16
		n := uint32(len(buf))
		r, _, _ := query.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
		got := ""
		if r != 0 {
			got = windows.UTF16ToString(buf[:])
		}
		if got != reason {
			t.Errorf("%s: the reason is %q, want %q", what, got, reason)
		}
	}
	check("a new window", 1, "")
	w.SetUnsaved(true)
	check("unsaved", 0, "There are unsaved changes")
	w.SetUnsaved(false)
	check("saved", 1, "")
	b.Desktop().SetStrings(platform.Strings{platform.StringUnsavedReason: "Hay cambios sin guardar — ñ"})
	w.SetUnsaved(true)
	w.SetUnsaved(true)
	check("translated", 0, "Hay cambios sin guardar — ñ")
	w.Close()
	w.SetUnsaved(false)
	w.SetUnsaved(true) // nothing, as there is no window
}
