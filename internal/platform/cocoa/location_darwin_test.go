//go:build darwin

package cocoa

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/platform"
)

// TestLocationWithoutKey: a test binary has no Info.plist, so the answer is an
// error at once, and nobody is asked.
func TestLocationWithoutKey(t *testing.T) {
	b := newBackend(t)
	d := b.Desktop().(platform.Locator)
	follow := func(want error) {
		t.Helper()
		var got []error
		stop := d.FollowLocation(true, func(l platform.Location, err error) {
			if l != (platform.Location{}) {
				t.Errorf("got the location %+v", l)
			}
			got = append(got, err)
		})
		stop()
		stop()
		if len(got) != 1 || !errors.Is(got[0], want) {
			t.Errorf("FollowLocation answered %v, want one %v", got, want)
		}
	}
	follow(platform.ErrUnsupported) // from this goroutine, before Run
	desktopRun(t, b, 20*time.Second, func(*Window) { follow(platform.ErrUnsupported) },
		func(*Window, platform.Event) bool { return true })
	if b.desk.locationEnd != nil {
		t.Error("a location manager was made")
	}
	follow(errClosed)
}

// TestLocationDelegate tells the delegate of requests, which have no manager so
// that nobody is asked, what macOS would.
func TestLocationDelegate(t *testing.T) {
	b := newBackend(t)
	desktopRun(t, b, 20*time.Second, func(*Window) {
		accuracies, err := darwin.LoadCoreLocation()
		if err != nil {
			t.Errorf("LoadCoreLocation: %v", err)
			return
		}
		if accuracies != (darwin.CLLocationAccuracies{Best: -1, Kilometer: 1000}) {
			t.Errorf("the accuracies are %+v, want -1 and 1000", accuracies)
		}
		type answer struct {
			at  platform.Location
			err error
		}
		var got []answer
		request := func() *locationFollow {
			got = nil
			l := &locationFollow{b: b, f: func(at platform.Location, err error) { got = append(got, answer{at, err}) }}
			if err := l.newDelegate(); err != nil {
				t.Errorf("newDelegate: %v", err)
			}
			return l
		}

		at := time.Date(2026, 12, 24, 4, 5, 6, 0, time.UTC)
		date := darwin.SendClass(darwin.GetClass("NSDate"), darwin.Sel("dateWithTimeIntervalSince1970:"), float64(at.Unix()))
		place := func(latitude float64) darwin.ID {
			return darwin.Send(darwin.Send(darwin.SendClass(darwin.GetClass("CLLocation"), sel.alloc),
				darwin.Sel("initWithCoordinate:altitude:horizontalAccuracy:verticalAccuracy:course:speed:timestamp:"),
				darwin.CGPoint{X: latitude, Y: -9.25}, 12.5, 35.0, 5.0, 90.0, 1.5, date), darwin.Sel("autorelease"))
		}
		update := func(l *locationFollow, places ...darwin.ID) {
			darwin.Send(l.delegate, darwin.Sel("locationManager:didUpdateLocations:"), darwin.ID(0), darwin.NSArray(places...))
		}
		failed := func(l *locationFollow, code int) {
			darwin.Send(l.delegate, darwin.Sel("locationManager:didFailWithError:"), darwin.ID(0), nsError("kCLErrorDomain", code))
		}

		l := request()
		if b.desk.locationEnd == nil {
			t.Error("nothing ends the request when Run returns")
		}
		// Without a manager its status is that of nil: not determined.
		darwin.Send(l.delegate, darwin.Sel("locationManagerDidChangeAuthorization:"), darwin.ID(0))
		if !l.asked || l.updating || len(got) != 0 {
			t.Errorf("not determined: asked %t, updating %t, answers %v; want only asked", l.asked, l.updating, got)
		}
		l.authorization(darwin.CLAuthorizationStatusAuthorizedAlways)
		if !l.updating || len(got) != 0 {
			t.Errorf("authorized: updating %t, answers %v; want updating", l.updating, got)
		}
		update(l)
		update(l, place(1), place(38.75))
		failed(l, clErrorLocationUnknown) // told later, if no position comes
		update(l)
		l.notFound(errors.New("a position came"))
		failed(l, 2) // kCLErrorNetwork
		update(l, place(2))
		want := platform.Location{Latitude: 38.75, Longitude: -9.25, Accuracy: 35, Altitude: 12.5, HasAltitude: true, Heading: 90, HasHeading: true, Speed: 1.5, HasSpeed: true}
		if len(got) != 3 {
			t.Errorf("the answers are %+v, want a place, an error and a place", got)
		} else {
			if !got[0].at.Time.Equal(at) {
				t.Errorf("the time is %v, want %v", got[0].at.Time, at)
			}
			got[0].at.Time = time.Time{}
			if got[0].at != want || got[0].err != nil {
				t.Errorf("the place is %+v, %v, want %+v", got[0].at, got[0].err, want)
			}
			if !errors.Is(got[1].err, platform.ErrLocationUnavailable) {
				t.Errorf("CoreLocation's error 2 is %v, want ErrLocationUnavailable", got[1].err)
			}
			if got[2].at.Latitude != 2 || got[2].err != nil {
				t.Errorf("after an error the place is %+v, %v", got[2].at, got[2].err)
			}
		}
		// The user takes the permission back.
		l.authorization(darwin.CLAuthorizationStatusDenied)
		if len(got) != 4 || !errors.Is(got[len(got)-1].err, platform.ErrLocationDenied) || l.delegate != 0 {
			t.Errorf("denied: answers %+v, delegate %#x; want ErrLocationDenied and none", got, l.delegate)
		}

		l = request()
		failed(l, clErrorDenied)
		if len(got) != 1 || !errors.Is(got[0].err, platform.ErrLocationDenied) || l.delegate != 0 {
			t.Errorf("CoreLocation's error 1: answers %+v, delegate %#x; want ErrLocationDenied and none", got, l.delegate)
		}

		l = request()
		failed(l, clErrorLocationUnknown)
		if len(got) != 0 || !l.unknown {
			t.Errorf("CoreLocation's error 0: answers %+v, waiting %t; want none and true", got, l.unknown)
		}
		l.notFound(platform.ErrLocationUnavailable)
		l.notFound(platform.ErrLocationUnavailable)
		if len(got) != 1 || got[0].err != platform.ErrLocationUnavailable {
			t.Errorf("CoreLocation's error 0, later: answers %+v, want one ErrLocationUnavailable", got)
		}
		l.end()

		l = request()
		l.over.Store(true) // stopped, on another goroutine
		update(l, place(3))
		if len(got) != 0 {
			t.Errorf("a stopped request got %+v", got)
		}
		l.end()

		// A CLLocation that knows only the coordinate.
		bare := darwin.Send(darwin.Send(darwin.SendClass(darwin.GetClass("CLLocation"), sel.alloc),
			darwin.Sel("initWithLatitude:longitude:"), 1.5, 2.5), darwin.Sel("autorelease"))
		r := readLocation(bare)
		t.Logf("a location from its coordinate: %+v", r)
		if r.latitude != 1.5 || r.longitude != 2.5 || r.course >= 0 || r.speed >= 0 || math.IsNaN(r.verticalAccuracy) {
			t.Errorf("a location from its coordinate is %+v, want 1.5, 2.5 and no course nor speed", r)
		}
		request() // open when Run returns
	}, func(*Window, platform.Event) bool { return true })
	if len(follows.m) != 0 {
		t.Errorf("%d requests outlived Run", len(follows.m))
	}
}
