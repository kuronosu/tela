package android

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

func TestLocated(t *testing.T) {
	at := fix{time: 1766635506250, latitude: 1.5, longitude: -2.5, altitude: 12, accuracy: 35, heading: 90, speed: 1.5}
	l, last, err := located(locationFound, at)
	want := platform.Location{Latitude: 1.5, Longitude: -2.5, Accuracy: 35, Time: time.UnixMilli(at.time)}
	if l != want || last || err != nil {
		t.Errorf("a bare one is %+v, %t, %v", l, last, err)
	}
	at.has = hasAltitude | hasHeading | hasSpeed
	want.Altitude, want.HasAltitude, want.Heading, want.HasHeading, want.Speed, want.HasSpeed = 12, true, 90, true, 1.5, true
	if l, _, err = located(locationFound, at); l != want || err != nil {
		t.Errorf("a full one is %+v, %v", l, err)
	}
	at.accuracy = float32(math.NaN()) // Locate.java's for one that it does not know
	if l, last, err = located(locationFound, at); l != (platform.Location{}) || last || !errors.Is(err, platform.ErrLocationUnavailable) {
		t.Errorf("without an accuracy: %+v, %t, %v", l, last, err)
	}
	for how, want := range map[int32]error{
		locationDenied: platform.ErrLocationDenied, locationOff: platform.ErrLocationDenied,
		locationUnavailable: platform.ErrLocationUnavailable, locationUndeclared: platform.ErrUnsupported,
	} {
		if l, last, err := located(how, fix{}); l != (platform.Location{}) || last != (how != locationUnavailable) || !errors.Is(err, want) {
			t.Errorf("%d: %+v, %t, %v; want %v", how, l, last, err, want)
		}
	}
}
