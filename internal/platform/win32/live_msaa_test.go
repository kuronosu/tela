//go:build windows

package win32

import (
	"fmt"
	"image/color"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/kuronosu/tela/internal/platform"
)

// An MSAA client (oleacc.dll) against a real window: Tela answers
// WM_GETOBJECT with UI Automation's providers alone, and UI Automation makes
// the IAccessible objects of the older clients from them.

var (
	oleacc                         = windows.NewLazySystemDLL("oleacc.dll")
	procAccessibleObjectFromWindow = oleacc.NewProc("AccessibleObjectFromWindow")
	procAccessibleChildren         = oleacc.NewProc("AccessibleChildren")
	iidAccessible                  = guid{0x618736e0, 0x3c3d, 0x11cf, [8]byte{0x81, 0x0c, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}
)

const (
	vtAccChildCount  = 8
	vtAccName        = 10
	vtAccValue       = 11
	vtAccRole        = 13
	vtDispatch       = 9
	msaaTreeMaxDepth = 8
)

// accChildID is the VARIANT of child i; 0 is the object itself.
func accChildID(i int32) *variant {
	v := new(variant)
	v.set(uiaI(i))
	return v
}

// accString calls a getter of a BSTR of o itself.
func accString(o comObject, i int) string {
	v, s := accChildID(0), new(uintptr)
	args := append(variantArgs(v), uintptr(unsafe.Pointer(s)))
	hr := o.call(i, args...)
	runtime.KeepAlive(v)
	if hr != sOK {
		return ""
	}
	defer procSysFreeString.Call(*s)
	return bstrString(*s)
}

// msaaTree returns the tree below o, a line for each object: its role, its
// name and its value.
func msaaTree(o comObject, depth int, b *strings.Builder) {
	v, role := accChildID(0), new(variant)
	o.call(vtAccRole, append(variantArgs(v), uintptr(unsafe.Pointer(role)))...)
	runtime.KeepAlive(v)
	fmt.Fprintf(b, "%s%v %q", strings.Repeat("  ", depth), variantValue(role), accString(o, vtAccName))
	if s := accString(o, vtAccValue); s != "" {
		fmt.Fprintf(b, " = %q", s)
	}
	b.WriteByte('\n')
	n := new(int32)
	o.call(vtAccChildCount, uintptr(unsafe.Pointer(n)))
	if depth == msaaTreeMaxDepth || *n == 0 {
		return
	}
	kids, got := make([]variant, *n), new(int32)
	procAccessibleChildren.Call(uintptr(o), 0, uintptr(*n), uintptr(unsafe.Pointer(&kids[0])), uintptr(unsafe.Pointer(got)))
	for i := range kids[:*got] {
		k := &kids[i]
		if k.vt != vtDispatch {
			fmt.Fprintf(b, "%schild %v is an element of type %d without an object\n", strings.Repeat("  ", depth+1), k.val, k.vt)
			continue
		}
		acc := new(comObject)
		comObject(k.val).call(vtQueryInterface, uintptr(unsafe.Pointer(&iidAccessible)), uintptr(unsafe.Pointer(acc)))
		comObject(k.val).release()
		if *acc != 0 {
			msaaTree(*acc, depth+1, b)
			acc.release()
		}
	}
}

// TestLiveMSAAClient: an MSAA client reads the tree, and one that only asks
// for the window's object, as many programs do, does not make the app keep
// one.
func TestLiveMSAAClient(t *testing.T) {
	requireLiveIntegration(t)
	if !uiaAvailable() {
		t.Skip("no UI Automation")
	}
	b := liveBackend(t)
	pw, err := b.NewWindow(platform.WindowOptions{Title: "Tela MSAA test", Size: platform.Size{W: 400, H: 300}})
	if err != nil {
		t.Fatal(err)
	}
	hwnd := pw.(*Window).hwnd
	const want = `10 "Tela MSAA test"
  41 "Sign in"
    41 "Sign in"
  42 "Email" = "ana@example.com"
  44 "Remember me"
  43 "Sign in"
`
	started := false
	var active atomic.Int32
	client := func() error {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		procCoInitializeEx.Call(0, 2) // COINIT_APARTMENTTHREADED
		defer procCoUninitialize.Call()
		acc := new(comObject)
		r, _, _ := procAccessibleObjectFromWindow.Call(hwnd, 0xFFFFFFFC, uintptr(unsafe.Pointer(&iidAccessible)), uintptr(unsafe.Pointer(acc)))
		if *acc == 0 {
			return fmt.Errorf("AccessibleObjectFromWindow = %#x", uint32(r))
		}
		defer acc.release()
		time.Sleep(200 * time.Millisecond) // for an event that should not come
		if n := active.Load(); n != 0 {
			t.Errorf("%d activations before the client reads the tree", n)
		}
		got := ""
		for end := time.Now().Add(clientUIATimeout); got != want && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			var s strings.Builder
			msaaTree(*acc, 0, &s)
			got = s.String()
		}
		if got != want {
			return fmt.Errorf("the MSAA tree is\n%swant\n%s", got, want)
		}
		return nil
	}
	runLive(t, b, nil, func(win platform.Window, e platform.Event) {
		switch e.(type) {
		case platform.FrameEvent:
			presentSolid(t, win, color.RGBA{0xF0, 0xF0, 0xF0, 0xFF})
			if !started {
				started = true
				go func() {
					defer b.Quit()
					if err := client(); err != nil {
						t.Error(err)
					}
				}()
			}
		case platform.AccessibilityEvent:
			active.Add(1)
			win.SetAccessibility(loginTree())
		}
	})
	if n := active.Load(); n != 1 {
		t.Errorf("%d activations, want 1", n)
	}
}
