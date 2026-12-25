//go:build darwin

package corelocation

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
//   - Without a text for the question in the Info.plist the system neither asks
//     nor answers, so that is an error at once.

// Host is the backend that a request is of.
type Host struct {
	Texts
	// Owner tells the backends of a process apart, for End.
	Owner any
	// Main runs a function on the main thread later, from any goroutine.
	Main func(func())
	// Guard runs what the system calls.
	Guard func(func())
	// Release releases objects later, on the main thread, which calls it.
	Release func(...darwin.ID)
	// Began is called on the main thread when a request has something to End.
	// It may be nil.
	Began func()
}

// follow is one request.
type follow struct {
	h       *Host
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

// patience is how long a position may come after the manager did not
// find it.
const patience = 10 * time.Second

// follows maps the delegates to their requests.
var follows = struct {
	sync.Mutex
	m map[darwin.ID]*follow
}{m: map[darwin.ID]*follow{}}

// Not a sync.OnceValues, which every app would link.
var delegateClass struct {
	once  sync.Once
	class darwin.Class
	err   error
}

func registered() (darwin.Class, error) {
	c := &delegateClass
	c.once.Do(func() {
		c.class, c.err = darwin.RegisterClass("TelaLocationDelegate", darwin.GetClass("NSObject"), nil, []darwin.Method{
			{Sel: darwin.Sel("locationManagerDidChangeAuthorization:"), Fn: authorizationChanged},
			{Sel: darwin.Sel("locationManager:didUpdateLocations:"), Fn: updated},
			{Sel: darwin.Sel("locationManager:didFailWithError:"), Fn: failed},
		})
	})
	return c.class, c.err
}

// Follow is platform.Locator's FollowLocation. Package darwin is loaded.
func Follow(h *Host, precise bool, f func(platform.Location, error)) (stop func()) {
	if !hasKey() {
		f(platform.Location{}, fmt.Errorf("%s: FollowLocation: %s: %w", h.Name, h.NoKey, platform.ErrUnsupported))
		return func() {}
	}
	l := &follow{h: h, f: f, precise: precise}
	h.Main(l.start)
	return func() {
		if !l.over.Swap(true) {
			h.Main(l.end)
		}
	}
}

// Key is the Info.plist key with the text that the system shows when it asks,
// and keys has the older one of macOS too.
const Key = "NSLocationWhenInUseUsageDescription"

var keys = [...]string{Key, "NSLocationUsageDescription"}

// hasKey reports whether the program has a text for the question. Any
// goroutine.
func hasKey() bool {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := darwin.PoolPush()
	defer darwin.PoolPop(pool)
	bundle := darwin.SendClass(darwin.GetClass("NSBundle"), darwin.Sel("mainBundle"))
	return bundle != 0 && slices.ContainsFunc(keys[:], func(key string) bool {
		return darwin.GoString(darwin.Send(bundle, darwin.Sel("objectForInfoDictionaryKey:"), darwin.AutoString(key))) != ""
	})
}

// start makes the manager. Main thread.
func (l *follow) start() {
	if l.over.Load() {
		return
	}
	accuracies, err := darwin.LoadCoreLocation()
	if err == nil {
		err = l.newDelegate()
	}
	if err != nil {
		l.fail(fmt.Errorf("%s: FollowLocation: %w: %w", l.h.Name, err, platform.ErrUnsupported))
		return
	}
	l.manager = darwin.Send(darwin.SendClass(darwin.GetClass("CLLocationManager"), darwin.Sel("alloc")), darwin.Sel("init"))
	accuracy := accuracies.Kilometer
	if l.precise {
		accuracy = accuracies.Best
	}
	darwin.Send(l.manager, darwin.Sel("setDesiredAccuracy:"), accuracy)
	if runtime.GOOS == "ios" {
		// Or it stops for good once the device is still, and nobody is told.
		darwin.Send(l.manager, darwin.Sel("setPausesLocationUpdatesAutomatically:"), false)
	}
	darwin.Send(l.manager, darwin.Sel("setDelegate:"), l.delegate)
}

// newDelegate makes the delegate of the request, which ends with the backend.
func (l *follow) newDelegate() error {
	class, err := registered()
	if err != nil {
		return err
	}
	l.delegate = darwin.Send(darwin.SendClass(class, darwin.Sel("alloc")), darwin.Sel("init"))
	follows.Lock()
	follows.m[l.delegate] = l
	follows.Unlock()
	if l.h.Began != nil {
		l.h.Began()
	}
	return nil
}

// end lets the manager go. Main thread.
func (l *follow) end() {
	if l.delegate == 0 {
		return
	}
	follows.Lock()
	delete(follows.m, l.delegate)
	follows.Unlock()
	darwin.Send(l.manager, darwin.Sel("stopUpdatingLocation"))
	darwin.Send(l.manager, darwin.Sel("setDelegate:"), darwin.ID(0))
	// Later: the manager may be calling the delegate.
	l.h.Release(l.manager, l.delegate)
	l.manager, l.delegate = 0, 0
}

// End ends every request of an owner, when its Run returns. Main thread.
func End(owner any) {
	follows.Lock()
	var mine []*follow
	for _, l := range follows.m {
		if l.h.Owner == owner {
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
func (l *follow) fail(err error) {
	if !l.over.Swap(true) {
		l.f(platform.Location{}, err)
		l.end()
	}
}

// authorization does what the CLAuthorizationStatus says.
func (l *follow) authorization(status int32) {
	switch status {
	case darwin.CLAuthorizationStatusNotDetermined:
		if !l.asked {
			l.asked = true
			darwin.Send(l.manager, darwin.Sel("requestWhenInUseAuthorization"))
		}
	case darwin.CLAuthorizationStatusRestricted, darwin.CLAuthorizationStatusDenied:
		l.fail(l.h.denied())
	default: // AuthorizedAlways, the only one of macOS, or AuthorizedWhenInUse
		if !l.updating {
			l.updating = true
			darwin.Send(l.manager, darwin.Sel("startUpdatingLocation"))
		}
	}
}

// followCall runs f with the request of a delegate, while it goes on.
func followCall(delegate darwin.ID, f func(l *follow)) {
	follows.Lock()
	l := follows.m[delegate]
	follows.Unlock()
	if l != nil && !l.over.Load() {
		l.h.Guard(func() { f(l) })
	}
}

func authorizationChanged(self darwin.ID, _ darwin.SEL, manager darwin.ID) {
	followCall(self, func(l *follow) {
		l.authorization(int32(darwin.SendInt(manager, darwin.Sel("authorizationStatus"))))
	})
}

func updated(self darwin.ID, _ darwin.SEL, _, locations darwin.ID) {
	followCall(self, func(l *follow) {
		l.unknown = false
		if list := darwin.ArrayItems(locations); len(list) > 0 { // the newest is the last
			l.f(readLocation(list[len(list)-1]).answer())
		}
	})
}

func failed(self darwin.ID, _ darwin.SEL, _, nserr darwin.ID) {
	followCall(self, func(l *follow) {
		_, code, _ := darwin.ErrorInfo(nserr)
		err, last := l.h.failure(code)
		switch {
		case last:
			l.fail(err)
		case code != clErrorLocationUnknown:
			l.f(platform.Location{}, err)
		case !l.unknown:
			l.unknown = true
			time.AfterFunc(patience, func() { l.h.Main(func() { l.notFound(err) }) })
		}
	})
}

// notFound tells err if no position came meanwhile.
func (l *follow) notFound(err error) {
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
