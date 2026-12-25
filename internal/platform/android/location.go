package android

import (
	"fmt"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// What Locate.java tells of a request for the position. Keep in step.
const (
	locationFound = iota
	locationDenied
	locationOff
	locationUnavailable
	locationUndeclared
)

// Which of the values that few positions have this one has.
const (
	hasAltitude = 1 << iota
	hasHeading
	hasSpeed
)

// fix is an android.location.Location.
type fix struct {
	time                     int64 // ms since 1970
	has                      int32
	latitude, longitude      float64
	altitude                 float64
	accuracy, heading, speed float32
}

// located returns what an answer means, and whether nothing follows it.
func located(how int32, at fix) (l platform.Location, last bool, err error) {
	switch how {
	case locationFound:
		l, err = platform.CheckLocationAnswer(platform.Location{
			Latitude: at.latitude, Longitude: at.longitude, Accuracy: float64(at.accuracy), Time: time.UnixMilli(at.time),
			Altitude: at.altitude, HasAltitude: at.has&hasAltitude != 0,
			Heading: float64(at.heading), HasHeading: at.has&hasHeading != 0,
			Speed: float64(at.speed), HasSpeed: at.has&hasSpeed != 0,
		})
		return l, false, err
	case locationUnavailable:
		return l, false, fmt.Errorf("android: %w", platform.ErrLocationUnavailable)
	case locationOff:
		return l, true, fmt.Errorf("android: %w: the location of this device is off (Settings, Location)", platform.ErrLocationDenied)
	case locationUndeclared:
		return l, true, fmt.Errorf("android: FollowLocation: the app was built without LOCATION=\"why the app needs the location\", which puts its permissions in the manifest: %w", platform.ErrUnsupported)
	}
	return l, true, fmt.Errorf("android: %w (Settings, Apps, Permissions)", platform.ErrLocationDenied)
}
