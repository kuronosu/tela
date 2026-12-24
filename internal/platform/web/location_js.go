package web

import (
	"errors"
	"fmt"
	"math"
	"syscall/js"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

var _ platform.Locator = (*desktop)(nil)

// FollowLocation: see platform.Locator. It is navigator.geolocation's
// watchPosition, for one position too: getCurrentPosition cannot be ended, and
// the browser would go on showing that the page looks for it. The browser asks
// the user when nobody answered for this site before.
//
// The browser takes precise as a wish, and gives what the user allowed: on a
// phone, that is the place to choose between the two.
func (d *desktop) FollowLocation(precise bool, f func(platform.Location, error)) (stop func()) {
	api := global.Get("navigator").Get("geolocation")
	switch {
	case !global.Get("isSecureContext").Truthy():
		// Some browsers have the API there and say that the user refused.
		f(platform.Location{}, platform.ErrLocationInsecure)
		return func() {}
	case !api.Truthy():
		f(platform.Location{}, fmt.Errorf("web: this browser gives pages no location: %w", platform.ErrUnsupported))
		return func() {}
	}
	stopped := false
	give := func(l platform.Location, err error) {
		if !stopped {
			f(l, err)
		}
	}
	got := js.FuncOf(func(_ js.Value, args []js.Value) any {
		give(platform.CheckLocationAnswer(location(args[0])))
		return nil
	})
	failed := js.FuncOf(func(_ js.Value, args []js.Value) any {
		give(platform.Location{}, locationError(args[0]))
		return nil
	})
	id := undef
	stop = func() { // the page has one thread
		if stopped {
			return
		}
		stopped = true
		if id.Type() == js.TypeNumber {
			api.Call("clearWatch", id)
		}
		// Nothing is called after clearWatch.
		got.Release()
		failed.Release()
	}
	if err := try(func() { id = api.Call("watchPosition", got, failed, props("enableHighAccuracy", precise)) }); err != nil {
		stop()
		f(platform.Location{}, errors.Join(platform.ErrLocationUnavailable, err))
		return func() {}
	}
	return stop
}

// location reads a GeolocationPosition, whose unknown values are null. The
// heading of a device that is still is NaN.
func location(p js.Value) platform.Location {
	c := p.Get("coords")
	need := func(name string) float64 { return number(c.Get(name), math.NaN()) }
	l := platform.Location{Latitude: need("latitude"), Longitude: need("longitude"), Accuracy: need("accuracy"),
		Time: time.UnixMilli(int64(number(p.Get("timestamp"), 0)))}
	known := func(name string) (float64, bool) {
		v := c.Get(name)
		return number(v, 0), v.Type() == js.TypeNumber
	}
	l.Altitude, l.HasAltitude = known("altitude")
	l.Heading, l.HasHeading = known("heading")
	l.Speed, l.HasSpeed = known("speed")
	return l
}

// locationError reads a GeolocationPositionError. Its message is the
// browser's, about the permission or the network.
func locationError(v js.Value) error {
	err := platform.ErrLocationUnavailable // 2, or 3 for a timeout, which is not asked for
	if number(v.Get("code"), 0) == 1 {
		err = platform.ErrLocationDenied // by the user, or by the policy of the page around this one
	}
	if m := v.Get("message"); m.Type() == js.TypeString && m.String() != "" {
		return fmt.Errorf("%w (%s)", err, m.String())
	}
	return err
}
