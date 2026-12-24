//go:build darwin

package cocoa

import (
	"fmt"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/platform"
)

// The device's position (ADR-371, ADR-375): a CLLocationManager for each
// request, as WebKit has one for each page (CoreLocationGeolocationProvider).
//
//   - The manager lives on the main thread, whose run loop calls its delegate.
//   - A new manager tells its delegate the authorization by itself, and again
//     when it changes: the question to the user, the first position and a
//     refusal start there, and nothing asks for the status, which may wait for
//     locationd. The location services turned off count as a refusal.
//   - A manager that does not find the position at once says so
//     (kCLErrorLocationUnknown) and goes on looking, so that is told only when no
//     position comes soon after.
//   - Without a text for the question in the Info.plist macOS neither asks nor
//     answers, so that is an error at once.

// locationFollow is one request.
type locationFollow struct {
	b       *Backend
	f       func(platform.Location, error)
	precise bool
	over    atomic.Bool // stopped, or told an error that nothing follows

	// Main thread.
	manager  darwin.ID // CLLocationManager (+1), or 0
	delegate darwin.ID // TelaLocationDelegate (+1), or 0
	asked    bool
	updating bool
	unknown  bool // it does not find the position, and the app does not know yet
}

// locationPatience is how long a position may come after the manager did not
// find it.
const locationPatience = 10 * time.Second

// follows maps the delegates to their requests.
var follows = struct {
	sync.Mutex
	m map[darwin.ID]*locationFollow
}{m: map[darwin.ID]*locationFollow{}}

// Not a sync.OnceValues, which every app would link.
var locationDelegateClass struct {
	once  sync.Once
	class darwin.Class
	err   error
}

func locationClass() (darwin.Class, error) {
	c := &locationDelegateClass
	c.once.Do(func() {
		c.class, c.err = darwin.RegisterClass("TelaLocationDelegate", darwin.GetClass("NSObject"), nil, []darwin.Method{
			{Sel: darwin.Sel("locationManagerDidChangeAuthorization:"), Fn: locationAuthorization},
			{Sel: darwin.Sel("locationManager:didUpdateLocations:"), Fn: locationUpdated},
			{Sel: darwin.Sel("locationManager:didFailWithError:"), Fn: locationFailed},
		})
	})
	return c.class, c.err
}

var _ platform.Locator = desktop{}

// FollowLocation: see platform.Locator.
func (d desktop) FollowLocation(precise bool, f func(platform.Location, error)) (stop func()) {
	b := d.b
	b.mu.Lock()
	stopped := b.stopped
	b.mu.Unlock()
	switch {
	case stopped:
		f(platform.Location{}, errClosed)
		return func() {}
	case !locationKey():
		f(platform.Location{}, errLocationKey())
		return func() {}
	}
	l := &locationFollow{b: b, f: f, precise: precise}
	b.onMain(l.start)
	return func() {
		if !l.over.Swap(true) {
			b.onMain(l.end)
		}
	}
}

// locationKeys are the Info.plist keys with the text that macOS shows when it
// asks: tela package writes the first, and the second is the older one of macOS.
var locationKeys = [...]string{"NSLocationWhenInUseUsageDescription", "NSLocationUsageDescription"}

// errLocationKey: without the key macOS does not ask, and tells nothing.
func errLocationKey() error {
	return fmt.Errorf("cocoa: FollowLocation: the program has no %s in an Info.plist, without which macOS does not answer; "+
		"declare Services: tela.Services{Location: \"why the app needs it\"} in the tela.App, and start the bundle that tela run, tela build or tela package makes: %w",
		locationKeys[0], platform.ErrUnsupported)
}

// locationKey reports whether the program has a text for the question. Any
// goroutine.
func locationKey() bool {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := darwin.PoolPush()
	defer darwin.PoolPop(pool)
	bundle := darwin.SendClass(darwin.GetClass("NSBundle"), darwin.Sel("mainBundle"))
	return bundle != 0 && slices.ContainsFunc(locationKeys[:], func(key string) bool {
		return darwin.GoString(darwin.Send(bundle, darwin.Sel("objectForInfoDictionaryKey:"), darwin.AutoString(key))) != ""
	})
}

// start makes the manager. Main thread.
func (l *locationFollow) start() {
	if l.over.Load() {
		return
	}
	accuracies, err := darwin.LoadCoreLocation()
	if err == nil {
		err = l.newDelegate()
	}
	if err != nil {
		l.fail(fmt.Errorf("cocoa: FollowLocation: %w: %w", err, platform.ErrUnsupported))
		return
	}
	l.manager = darwin.Send(darwin.SendClass(darwin.GetClass("CLLocationManager"), sel.alloc), sel.init)
	accuracy := accuracies.Kilometer
	if l.precise {
		accuracy = accuracies.Best
	}
	darwin.Send(l.manager, darwin.Sel("setDesiredAccuracy:"), accuracy)
	darwin.Send(l.manager, sel.setDelegate, l.delegate)
}

// newDelegate makes the delegate of the request, which ends with the backend.
func (l *locationFollow) newDelegate() error {
	class, err := locationClass()
	if err != nil {
		return err
	}
	l.delegate = darwin.Send(darwin.SendClass(class, sel.alloc), sel.init)
	follows.Lock()
	follows.m[l.delegate] = l
	follows.Unlock()
	l.b.desk.locationEnd = l.b.endLocations
	return nil
}

// end lets the manager go. Main thread.
func (l *locationFollow) end() {
	if l.delegate == 0 {
		return
	}
	follows.Lock()
	delete(follows.m, l.delegate)
	follows.Unlock()
	darwin.Send(l.manager, darwin.Sel("stopUpdatingLocation"))
	darwin.Send(l.manager, sel.setDelegate, darwin.ID(0))
	// Later: the manager may be calling the delegate.
	l.b.releaseLater(l.manager, l.delegate)
	l.manager, l.delegate = 0, 0
}

// endLocations ends every request, when Run returns.
func (b *Backend) endLocations() {
	follows.Lock()
	var mine []*locationFollow
	for _, l := range follows.m {
		if l.b == b {
			mine = append(mine, l)
		}
	}
	follows.Unlock()
	for _, l := range mine {
		l.over.Store(true)
		l.end()
	}
}

// fail tells an error that nothing follows.
func (l *locationFollow) fail(err error) {
	if !l.over.Swap(true) {
		l.f(platform.Location{}, err)
		l.end()
	}
}

// authorization does what the CLAuthorizationStatus says.
func (l *locationFollow) authorization(status int32) {
	switch status {
	case darwin.CLAuthorizationStatusNotDetermined:
		if !l.asked {
			l.asked = true
			darwin.Send(l.manager, darwin.Sel("requestWhenInUseAuthorization"))
		}
	case darwin.CLAuthorizationStatusRestricted, darwin.CLAuthorizationStatusDenied:
		l.fail(errLocationDenied())
	default: // AuthorizedAlways, the only one of macOS
		if !l.updating {
			l.updating = true
			darwin.Send(l.manager, darwin.Sel("startUpdatingLocation"))
		}
	}
}

// followCall runs f with the request of a delegate, while it goes on.
func followCall(delegate darwin.ID, f func(l *locationFollow)) {
	follows.Lock()
	l := follows.m[delegate]
	follows.Unlock()
	if l != nil && !l.over.Load() {
		l.b.guard(func() { f(l) })
	}
}

func locationAuthorization(self darwin.ID, _ darwin.SEL, manager darwin.ID) {
	followCall(self, func(l *locationFollow) {
		l.authorization(int32(darwin.SendInt(manager, darwin.Sel("authorizationStatus"))))
	})
}

func locationUpdated(self darwin.ID, _ darwin.SEL, _, locations darwin.ID) {
	followCall(self, func(l *locationFollow) {
		l.unknown = false
		if list := darwin.ArrayItems(locations); len(list) > 0 { // the newest is the last
			l.f(readLocation(list[len(list)-1]).answer())
		}
	})
}

func locationFailed(self darwin.ID, _ darwin.SEL, _, nserr darwin.ID) {
	followCall(self, func(l *locationFollow) {
		_, code, _ := darwin.ErrorInfo(nserr)
		err, last := locationError(code)
		switch {
		case last:
			l.fail(err)
		case code != clErrorLocationUnknown:
			l.f(platform.Location{}, err)
		case !l.unknown:
			l.unknown = true
			time.AfterFunc(locationPatience, func() { l.b.onMain(func() { l.notFound(err) }) })
		}
	})
}

// notFound tells err if no position came meanwhile.
func (l *locationFollow) notFound(err error) {
	if l.unknown && !l.over.Load() {
		l.unknown = false
		l.f(platform.Location{}, err)
	}
}

// readLocation reads a CLLocation.
func readLocation(at darwin.ID) clLocation {
	number := func(name string) float64 { return darwin.SendFloat(at, darwin.Sel(name)) }
	// A CLLocationCoordinate2D, two doubles, is returned as an NSPoint is.
	c := darwin.SendPoint(at, darwin.Sel("coordinate"))
	return clLocation{
		latitude: c.X, longitude: c.Y, horizontalAccuracy: number("horizontalAccuracy"),
		altitude: number("altitude"), verticalAccuracy: number("verticalAccuracy"),
		course: number("course"), speed: number("speed"),
		timestamp: darwin.SendFloat(darwin.Send(at, darwin.Sel("timestamp")), darwin.Sel("timeIntervalSince1970")),
	}
}
