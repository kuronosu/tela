package win32

import (
	"context"
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/kuronosu/tela/internal/platform"
)

// The device's position (ADR-371, ADR-375): Windows.Devices.Geolocation's
// Geolocator, over WinRT (Windows 10).
//
//   - Asking. RequestAccessAsync, which wants the UI thread, answers for what
//     the user set in Settings > Privacy > Location, where desktop programs
//     have one switch for all; later versions of Windows 11 ask for each one.
//     The answer Unspecified says nothing, and the Geolocator's status does.
//   - Following. Its events come on threads of WinRT's. A goroutine in the
//     multithreaded apartment waits for them, one for each request, and calls
//     f, so that the calls come one at a time and the UI thread waits for none.
//   - Refused. The status Disabled, which also comes when the user turns the
//     location off later, or "access denied" from any call:
//     ErrLocationDenied, the end.
//   - Nothing of a position is written or put in an error.

// wmTelaCalls is posted to the message-only window when a goroutine wants
// something done on the UI thread.
const wmTelaCalls = 0x8000 + 0x47

// Vtable indices (windows.devices.geolocation.h).
const (
	vtGeoPutDesiredAccuracy = 6 + 1 // IGeolocator
	vtGeoPutReportInterval  = 6 + 5
	vtGeoLocationStatus     = 6 + 6
	vtGeoAddPosition        = 6 + 9
	vtGeoRemovePosition     = 6 + 10
	vtGeoAddStatus          = 6 + 11
	vtGeoRemoveStatus       = 6 + 12

	vtGeoRequestAccess = 6 + 0 // IGeolocatorStatics

	vtGeoArgsPosition = 6 + 0 // IPositionChangedEventArgs
	vtGeoArgsStatus   = 6 + 0 // IStatusChangedEventArgs
	vtGeoCoordinate   = 6 + 0 // IGeoposition

	vtCoordLatitude  = 6 + 0 // IGeocoordinate
	vtCoordLongitude = 6 + 1
	vtCoordAltitude  = 6 + 2 // an IReference<double>, as the heading and the speed
	vtCoordAccuracy  = 6 + 3
	vtCoordHeading   = 6 + 5
	vtCoordSpeed     = 6 + 6
	vtCoordTimestamp = 6 + 7
	vtReferenceValue = 6 + 0 // IReference<T>
)

// How often Windows tells a position that changes, in ms. It wants one of these
// or a distance before PositionChanged has a handler.
const (
	preciseInterval     = 1000
	approximateInterval = 10_000
)

// uiCalls has functions run on the UI thread, for the services that any
// goroutine may call. It lasts until Run returns.
type uiCalls struct {
	inbox uiInbox[func()]
	life  context.Context
	end   context.CancelFunc
}

// calls returns the backend's uiCalls. Any goroutine.
func (b *Backend) calls() *uiCalls {
	if q := b.desk.calls.Load(); q != nil {
		return q
	}
	q := &uiCalls{}
	q.inbox.hwnd, q.inbox.msg = b.msgHwnd, wmTelaCalls
	q.life, q.end = context.WithCancel(context.Background())
	if !b.desk.calls.CompareAndSwap(nil, q) {
		q.end()
	}
	return b.desk.calls.Load()
}

// geoAnswer is a position, or what is wrong.
type geoAnswer struct {
	at  platform.Location
	err error
}

var _ platform.Locator = desktop{}

// FollowLocation: see platform.Locator.
func (d desktop) FollowLocation(precise bool, f func(platform.Location, error)) (stop func()) {
	q := d.b.calls()
	ctx, cancel := context.WithCancel(q.life)
	if d.b.stopped.Load() || !q.inbox.push(func() {
		access, err := d.b.requestLocation()
		go func() {
			defer cancel()
			if err == nil {
				err = inMTA(func() error {
					defer access.release()
					return followLocation(ctx, access, precise, f)
				})
			}
			if err != nil && ctx.Err() == nil {
				f(platform.Location{}, locationFailed(err))
			}
		}()
	}) {
		cancel()
		f(platform.Location{}, errClosed)
	}
	return cancel
}

// requestLocation asks whether the app may know the position: the
// IAsyncOperation<GeolocationAccessStatus>, or 0 if this Windows has no such
// question. UI thread.
func (b *Backend) requestLocation() (access comObject, err error) {
	if err := b.desk.joinWinRT(); err != nil {
		return 0, fmt.Errorf("%w: %w", platform.ErrUnsupported, err)
	}
	defer procRoUninitialize.Call() // the UI thread stays in OLE's apartment
	id := guidOf(iidStrGeolocatorStatics)
	if statics, err := activationFactory(geolocatorRuntimeClass, &id); err == nil {
		access = statics.property(vtGeoRequestAccess)
		statics.release()
	}
	return access, nil
}

// locationFailed returns the error of the contract that err is.
func locationFailed(err error) error {
	switch {
	case errors.Is(err, platform.ErrLocationDenied), errors.Is(err, platform.ErrUnsupported):
		return err
	case errors.Is(err, windows.ERROR_ACCESS_DENIED):
		return fmt.Errorf("%w: %w", platform.ErrLocationDenied, err)
	}
	// Windows has the location, and it does not work: a service that is off.
	return fmt.Errorf("%w: %w", platform.ErrLocationUnavailable, err)
}

// newGeolocator returns an IGeolocator, which the caller releases.
func newGeolocator(precise bool) (comObject, error) {
	inst, err := activateInstance(geolocatorRuntimeClass)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", platform.ErrUnsupported, err)
	}
	defer inst.release()
	id := guidOf(iidStrGeolocator)
	geo, hr := inst.query(&id)
	if hr < 0 {
		return 0, hresultError("IGeolocator", hr)
	}
	accuracy, interval := uintptr(0), uintptr(approximateInterval)
	if precise {
		accuracy, interval = 1, preciseInterval
	}
	geo.call(vtGeoPutDesiredAccuracy, accuracy) // a wish
	if hr := geo.call(vtGeoPutReportInterval, interval); hr < 0 {
		geo.release()
		return 0, hresultError("Geolocator.ReportInterval", hr)
	}
	return geo, nil
}

// followLocation gives f the positions until ctx is done, or returns why there
// are no more. It waits: not on the UI thread.
func followLocation(ctx context.Context, access comObject, precise bool, f func(platform.Location, error)) error {
	if access != 0 {
		const denied = 2 // GeolocationAccessStatus
		var status int32
		if err := await(ctx, access, "Geolocator.RequestAccessAsync", unsafe.Pointer(&status)); err != nil {
			return err
		}
		if status == denied {
			return platform.ErrLocationDenied
		}
	}
	geo, err := newGeolocator(precise)
	if err != nil {
		return err
	}
	defer geo.release()
	answers := make(chan geoAnswer)
	done := make(chan struct{})
	say := func(a geoAnswer) {
		select {
		case answers <- a:
		case <-done: // nobody listens any more
		}
	}
	var status, position delegate
	defer func() {
		close(done)
		position.remove(geo, vtGeoRemovePosition)
		status.remove(geo, vtGeoRemoveStatus)
	}()
	if hr := status.add(geo, vtGeoAddStatus, iidStrStatusHandler, 0, func(args comObject) {
		var s int32
		if args.call(vtGeoArgsStatus, uintptr(unsafe.Pointer(&s))) >= 0 {
			if err := positionStatusError(s); err != nil {
				say(geoAnswer{err: err})
			}
		}
	}); hr < 0 {
		return hresultError("Geolocator.StatusChanged", hr)
	}
	if hr := position.add(geo, vtGeoAddPosition, iidStrPositionHandler, 0, func(args comObject) {
		var a geoAnswer
		a.at, a.err = readPosition(args)
		say(a)
	}); hr < 0 {
		return hresultError("Geolocator.PositionChanged", hr)
	}
	// It may be off already, with no change to tell.
	var now int32
	if geo.call(vtGeoLocationStatus, uintptr(unsafe.Pointer(&now))) >= 0 && now == positionDisabled {
		return platform.ErrLocationDenied
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case a := <-answers:
			if a.err != nil && !errors.Is(a.err, platform.ErrLocationUnavailable) {
				return a.err
			}
			if ctx.Err() == nil {
				f(a.at, a.err)
			}
		}
	}
}

// readPosition reads the arguments of PositionChanged.
func readPosition(args comObject) (platform.Location, error) {
	p := args.property(vtGeoArgsPosition)
	defer p.release()
	if p == 0 {
		return platform.Location{}, platform.ErrLocationUnavailable
	}
	c := p.property(vtGeoCoordinate)
	defer c.release()
	if c == 0 {
		return platform.Location{}, platform.ErrLocationUnavailable
	}
	var l platform.Location
	var at int64
	ok := true
	for vt, v := range map[int]unsafe.Pointer{
		vtCoordLatitude: unsafe.Pointer(&l.Latitude), vtCoordLongitude: unsafe.Pointer(&l.Longitude),
		vtCoordAccuracy: unsafe.Pointer(&l.Accuracy), vtCoordTimestamp: unsafe.Pointer(&at),
	} {
		ok = c.call(vt, uintptr(v)) >= 0 && ok
	}
	if !ok {
		return platform.Location{}, platform.ErrLocationUnavailable
	}
	l.Time = universalTime(at)
	optional := func(vt int, v *float64) bool {
		r := c.property(vt)
		defer r.release()
		return r != 0 && r.call(vtReferenceValue, uintptr(unsafe.Pointer(v))) >= 0
	}
	l.HasAltitude = optional(vtCoordAltitude, &l.Altitude)
	l.HasHeading = optional(vtCoordHeading, &l.Heading)
	l.HasSpeed = optional(vtCoordSpeed, &l.Speed)
	return platform.CheckLocationAnswer(l)
}
