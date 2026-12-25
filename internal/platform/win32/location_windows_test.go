package win32

import (
	"context"
	"errors"
	"math"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/kuronosu/tela/internal/platform"
)

// No test here asks for the location: Windows could ask the user.

// TestGeolocator makes a Geolocator of the real Windows, with the settings of
// FollowLocation, and reads its status, which needs no permission.
func TestGeolocator(t *testing.T) {
	b := serviceBackend(t)
	if err := b.desk.joinWinRT(); err != nil {
		t.Fatal(err)
	}
	defer procRoUninitialize.Call()
	if o, err := activateInstance(geolocatorRuntimeClass); err != nil {
		t.Skipf("this Windows has no Geolocator: %v", err)
	} else {
		o.release()
	}
	for precise, wantInterval := range map[bool]uint32{false: approximateInterval, true: preciseInterval} {
		geo, err := newGeolocator(precise)
		if err != nil {
			if inWine() {
				t.Skipf("Wine limitation: its Geolocator is a stub (%v)", err)
			}
			t.Fatal(err)
		}
		var interval uint32
		var accuracy, status int32
		geo.call(vtGeoPutReportInterval-1, uintptr(unsafe.Pointer(&interval)))
		geo.call(vtGeoPutDesiredAccuracy-1, uintptr(unsafe.Pointer(&accuracy)))
		hr := geo.call(vtGeoLocationStatus, uintptr(unsafe.Pointer(&status)))
		geo.release()
		if interval != wantInterval || (accuracy == 1) != precise || hr < 0 || status < 0 || status > positionNotAvailable {
			t.Errorf("precise %v: interval %d, accuracy %d, status %d (%s)", precise, interval, accuracy, status, hresultString(hr))
		}
	}
}

// fakeObject is a WinRT object whose methods from the first of its own on write
// values: a float64, an int64, an int32, a byte, or the pointer of another, which gets a reference.
type fakeObject []any

func newFakeObject(values ...any) *comServer {
	vtbl := make([]uintptr, 6+len(values))
	vtbl[0], vtbl[1], vtbl[2] = syscall.NewCallback(comQueryInterface), syscall.NewCallback(comAddRef), syscall.NewCallback(comRelease)
	for i := range values {
		vtbl[6+i] = syscall.NewCallback(func(this, out uintptr) uintptr {
			switch v := comServerOf(this).impl.(fakeObject)[i].(type) {
			case float64:
				*(*float64)(ptrFromUintptr(out)) = v
			case int64:
				*(*int64)(ptrFromUintptr(out)) = v
			case int32:
				*(*int32)(ptrFromUintptr(out)) = v
			case byte:
				*(*byte)(ptrFromUintptr(out)) = v
			case *comServer:
				v.addRef()
				*(*uintptr)(ptrFromUintptr(out)) = v.ptr()
			case nil:
				*(*uintptr)(ptrFromUintptr(out)) = 0
			case syscall.Errno:
				return uintptr(v)
			}
			return sOK
		})
	}
	return newComServer(&vtbl[0], nil, fakeObject(values), nil)
}

func TestReadPosition(t *testing.T) {
	const at = 134_115_998_456_789_000 // of 2025
	num := func(v float64) *comServer { return newFakeObject(v) }
	unit := time.Unix(at/10_000_000-11_644_473_600, at%10_000_000*100)
	for _, tc := range []struct {
		name  string
		coord []any
		want  platform.Location
		err   error
	}{
		{"all", []any{4.6, -74.1, num(2550), 12.5, nil, num(90), num(1.5), int64(at)},
			platform.Location{Latitude: 4.6, Longitude: -74.1, Accuracy: 12.5, Time: unit, Altitude: 2550, HasAltitude: true, Heading: 90, HasHeading: true, Speed: 1.5, HasSpeed: true}, nil},
		{"least", []any{4.6, -74.1, nil, 100.0, nil, nil, nil, int64(at)},
			platform.Location{Latitude: 4.6, Longitude: -74.1, Accuracy: 100, Time: unit}, nil},
		{"still", []any{4.6, -74.1, nil, 100.0, nil, num(math.NaN()), num(0), int64(at)},
			platform.Location{Latitude: 4.6, Longitude: -74.1, Accuracy: 100, Time: unit, HasSpeed: true}, nil},
		{"nonsense", []any{460.0, -74.1, nil, 100.0, nil, nil, nil, int64(at)}, platform.Location{}, platform.ErrLocationUnavailable},
		{"error", []any{syscall.Errno(eNotImpl), -74.1, nil, 100.0, nil, nil, nil, int64(at)}, platform.Location{}, platform.ErrLocationUnavailable},
	} {
		coord := newFakeObject(tc.coord...)
		args := newFakeObject(newFakeObject(coord))
		got, err := readPosition(comObject(args.ptr()))
		if got != tc.want || !errors.Is(err, tc.err) {
			t.Errorf("%s:\n got %+v, %v\nwant %+v, %v", tc.name, got, err, tc.want, tc.err)
		}
		for i, v := range append([]any{args, coord}, tc.coord...) {
			if s, ok := v.(*comServer); ok && s.refs.Load() != 1 {
				t.Errorf("%s: object %d has %d references left, want 1", tc.name, i, s.refs.Load())
			}
		}
	}
}

func TestLocationFailed(t *testing.T) {
	for _, tc := range []struct{ err, want error }{
		{hresultError("x", -0x7FF8FFFB), platform.ErrLocationDenied}, // E_ACCESSDENIED
		{platform.ErrLocationDenied, platform.ErrLocationDenied},
		{platform.ErrUnsupported, platform.ErrUnsupported},
		{hresultError("x", hrCanceled), platform.ErrLocationUnavailable},
		{windows.ERROR_SERVICE_DISABLED, platform.ErrLocationUnavailable},
	} {
		if got := locationFailed(tc.err); !errors.Is(got, tc.want) {
			t.Errorf("locationFailed(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
}

// TestFollowLocationEnds has the UI thread asked from another goroutine, and
// ends before Windows is.
func TestFollowLocationEnds(t *testing.T) {
	b := serviceBackend(t)
	d := b.Desktop().(platform.Locator)
	q := b.calls()
	order := make(chan string, 3)
	go func() {
		q.inbox.push(func() { order <- "UI thread"; b.Quit() })
	}()
	timeout := time.AfterFunc(20*time.Second, b.Quit)
	defer timeout.Stop()
	if err := b.Run(platform.HandlerFunc(func(platform.Window, platform.Event) {})); err != nil {
		t.Fatal(err)
	}
	if len(order) != 1 {
		t.Error("the function did not run")
	}
	if !errors.Is(q.life.Err(), context.Canceled) {
		t.Error("what goroutines follow outlives the backend")
	}
	var got error
	d.FollowLocation(true, func(_ platform.Location, err error) { got = err })()
	if !errors.Is(got, errClosed) {
		t.Errorf("after Run: %v, want %v", got, errClosed)
	}
}

// TestFollowLocationWine goes the whole way under Wine, whose Geolocator is a
// stub that asks nobody, up to its error.
func TestFollowLocationWine(t *testing.T) {
	if !inWine() {
		t.Skip("Windows could ask the user for the location")
	}
	b := serviceBackend(t)
	d := b.Desktop().(platform.Locator)
	got := make(chan error, 4)
	go d.FollowLocation(true, func(l platform.Location, err error) {
		if err == nil {
			t.Errorf("a position from Wine: %+v", l)
		}
		got <- err
		b.Quit()
	})
	timeout := time.AfterFunc(20*time.Second, b.Quit)
	defer timeout.Stop()
	if err := b.Run(platform.HandlerFunc(func(platform.Window, platform.Event) {})); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("%d answers, want an error", len(got))
	}
	if err := <-got; !errors.Is(err, platform.ErrLocationUnavailable) && !errors.Is(err, platform.ErrUnsupported) {
		t.Errorf("the error is %v", err)
	} else {
		t.Log(err)
	}
}
