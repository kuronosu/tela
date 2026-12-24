package platform

import (
	"errors"
	"math"
	"testing"
)

// What a system answers becomes a place whose unknown values are zero, or an
// error.
func TestCheckLocationAnswer(t *testing.T) {
	nan, inf := math.NaN(), math.Inf(1)
	for _, c := range []struct{ in, want Location }{
		{Location{Latitude: 1, Longitude: 2, Altitude: nan, HasAltitude: true, Heading: nan, HasHeading: true, Speed: -1, HasSpeed: true},
			Location{Latitude: 1, Longitude: 2}},
		{Location{Altitude: -3, HasAltitude: true, Heading: 360, HasHeading: true, HasSpeed: true},
			Location{Altitude: -3, HasAltitude: true, HasHeading: true, HasSpeed: true}},
		{Location{Altitude: 5, Heading: 6, Speed: 7}, Location{}},
		{Location{Latitude: -90, Longitude: 180, Accuracy: 1e7, Altitude: inf, HasAltitude: true}, Location{Latitude: -90, Longitude: 180, Accuracy: 1e7}},
	} {
		if got, err := CheckLocationAnswer(c.in); got != c.want || err != nil {
			t.Errorf("CheckLocationAnswer(%+v) = %+v, %v", c.in, got, err)
		}
	}
	for _, in := range []Location{{Latitude: nan}, {Latitude: 91}, {Longitude: -180.1}, {Accuracy: -1}, {Accuracy: inf}, {Longitude: nan}} {
		if got, err := CheckLocationAnswer(in); got != (Location{}) || !errors.Is(err, ErrLocationUnavailable) {
			t.Errorf("CheckLocationAnswer(%+v) = %+v, %v", in, got, err)
		}
	}
}
