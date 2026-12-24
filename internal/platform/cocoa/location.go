package cocoa

import (
	"fmt"
	"math"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// CLError codes (CLError.h).
const (
	clErrorLocationUnknown = 0 // not now: it goes on looking
	clErrorDenied          = 1
	clErrorPromptDeclined  = 18 // the question was not shown to the user
)

func errLocationDenied() error {
	return fmt.Errorf("cocoa: %w (System Settings, Privacy & Security, Location Services)", platform.ErrLocationDenied)
}

// locationError returns what the error of a CLLocationManager means, and whether
// no position follows it: it goes on looking after any that is not a refusal.
func locationError(code int) (err error, last bool) {
	switch code {
	case clErrorDenied, clErrorPromptDeclined:
		return errLocationDenied(), true
	}
	return fmt.Errorf("cocoa: %w (CoreLocation error %d)", platform.ErrLocationUnavailable, code), false
}

// clLocation is what a CLLocation says. The accuracies, course and speed are
// negative when what they are of is not known.
type clLocation struct {
	latitude, longitude, horizontalAccuracy float64
	altitude, verticalAccuracy              float64
	course, speed                           float64
	timestamp                               float64 // seconds since 1970
}

// answer returns the position as the platform gives it.
func (l clLocation) answer() (platform.Location, error) {
	at := time.Now()
	if l.timestamp > 0 && l.timestamp < 1e11 {
		at = time.UnixMicro(int64(math.Round(l.timestamp * 1e6)))
	}
	return platform.CheckLocationAnswer(platform.Location{
		Latitude: l.latitude, Longitude: l.longitude, Accuracy: l.horizontalAccuracy, Time: at,
		Altitude: l.altitude, HasAltitude: l.verticalAccuracy > 0,
		Heading: l.course, HasHeading: l.course >= 0,
		Speed: l.speed, HasSpeed: l.speed >= 0,
	})
}
