package platform

import (
	"errors"
	"fmt"
	"math"
	"time"
)

// The device's position (ADR-371). See "Location" in
// the package documentation.

// Locator is an optional interface of a [Desktop] whose system can tell where
// the device is. Its method is safe from any goroutine.
type Locator interface {
	// FollowLocation asks the system for the device's position, and calls f
	// with it now and each time it changes, until stop is called. The system
	// asks the user first where it does so.
	//
	// f runs on any goroutine, one call at a time, maybe before FollowLocation
	// returns, and must not block. It gets a valid Location
	// ([Location.Valid]) or an error: ErrLocationUnavailable may be followed
	// by positions, and after any other nothing follows. A call that is on its
	// way when stop is called may still arrive. stop is safe from any
	// goroutine, and more than once.
	FollowLocation(precise bool, f func(Location, error)) (stop func())
}

// Location is where the device was at Time.
type Location struct {
	// Latitude and Longitude are in degrees (WGS 84), north and east positive.
	Latitude, Longitude float64
	// Accuracy is the radius in metres that the device is likely within.
	Accuracy float64
	Time     time.Time
	// Altitude is in metres, when HasAltitude: above the WGS 84 ellipsoid in
	// a browser, elsewhere above what the system counts from.
	Altitude    float64
	HasAltitude bool
	// Heading is the direction of travel in degrees clockwise from the north,
	// from 0 up to 360, when HasHeading.
	Heading    float64
	HasHeading bool
	// Speed is in metres per second, when HasSpeed.
	Speed    float64
	HasSpeed bool
}

// Valid reports whether l is a place: finite numbers in their ranges. What is
// not known (HasAltitude and the others) is not looked at.
func (l Location) Valid() bool {
	in := func(v, low, high float64) bool { return v >= low && v <= high } // false for a NaN
	return in(l.Latitude, -90, 90) && in(l.Longitude, -180, 180) && in(l.Accuracy, 0, math.MaxFloat64) &&
		(!l.HasAltitude || in(l.Altitude, -math.MaxFloat64, math.MaxFloat64)) &&
		(!l.HasHeading || in(l.Heading, 0, 360) && l.Heading < 360) &&
		(!l.HasSpeed || in(l.Speed, 0, math.MaxFloat64))
}

// The errors of a [Locator]. None of them, nor what wraps them, says a
// position.
var (
	// ErrLocationDenied: the user, or the system's settings, do not let the
	// app know the position.
	ErrLocationDenied = errors.New("the app is not allowed to know the location")
	// ErrLocationInsecure: the page came over plain http, to which browsers
	// give no position.
	ErrLocationInsecure = errors.New("browsers give the location only to pages over https or on localhost")
	// ErrLocationUnavailable: the system could not find the position now.
	ErrLocationUnavailable = errors.New("the system cannot find the location now")
)

// errInvalidLocation is what a system that answers nonsense is taken for.
var errInvalidLocation = fmt.Errorf("%w: it answered one that is not on Earth", ErrLocationUnavailable)

// CheckLocationAnswer returns what a [Locator] gives its caller for l, read
// from the system: l without the optional values that are out of range, or an
// ErrLocationUnavailable error.
func CheckLocationAnswer(l Location) (Location, error) {
	finite := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
	if !l.HasAltitude || !finite(l.Altitude) {
		l.Altitude, l.HasAltitude = 0, false
	}
	if l.HasHeading && l.Heading == 360 {
		l.Heading = 0
	}
	if !l.HasHeading || !(l.Heading >= 0 && l.Heading < 360) {
		l.Heading, l.HasHeading = 0, false
	}
	if !l.HasSpeed || !finite(l.Speed) || l.Speed < 0 {
		l.Speed, l.HasSpeed = 0, false
	}
	if !l.Valid() {
		return Location{}, errInvalidLocation
	}
	return l, nil
}
