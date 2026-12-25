package corelocation

import (
	"errors"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

func TestFailure(t *testing.T) {
	for code, want := range map[int]error{
		0: platform.ErrLocationUnavailable, // kCLErrorLocationUnknown
		1: platform.ErrLocationDenied,
		2: platform.ErrLocationUnavailable, // kCLErrorNetwork
		// kCLErrorPromptDeclined
		18: platform.ErrLocationDenied,
	} {
		err, last := Texts{Name: "cocoa"}.failure(code)
		if !errors.Is(err, want) || last != (want == platform.ErrLocationDenied) {
			t.Errorf("failure(%d) = %v, %t, want %v", code, err, last, want)
		}
	}
}

func TestAnswer(t *testing.T) {
	at := time.Date(2026, 12, 24, 4, 5, 6, 250e6, time.UTC)
	seconds := float64(at.UnixMicro()) / 1e6
	got, err := clLocation{latitude: 38.7, longitude: -9.1, horizontalAccuracy: 35, altitude: 12, verticalAccuracy: 5, course: 90, speed: 1.5, timestamp: seconds}.answer()
	want := platform.Location{Latitude: 38.7, Longitude: -9.1, Accuracy: 35, Altitude: 12, HasAltitude: true, Heading: 90, HasHeading: true, Speed: 1.5, HasSpeed: true}
	if !got.Time.Equal(at) {
		t.Errorf("Time = %v, want %v", got.Time, at)
	}
	if got.Time = want.Time; err != nil || got != want {
		t.Errorf("answer = %+v, %v, want %+v", got, err, want)
	}
	got, err = clLocation{latitude: 1, longitude: 2, horizontalAccuracy: 3, verticalAccuracy: -1, course: -1, speed: -1}.answer()
	if time.Since(got.Time) > time.Minute {
		t.Errorf("Time without a timestamp = %v, want now", got.Time)
	}
	if got.Time = (time.Time{}); err != nil || got != (platform.Location{Latitude: 1, Longitude: 2, Accuracy: 3}) {
		t.Errorf("answer = %+v, %v, want only the coordinates", got, err)
	}
	if got, err := (clLocation{horizontalAccuracy: -1}).answer(); !errors.Is(err, platform.ErrLocationUnavailable) || got != (platform.Location{}) {
		t.Errorf("answer of an invalid one = %+v, %v, want ErrLocationUnavailable", got, err)
	}
}
