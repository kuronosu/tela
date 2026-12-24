//go:build darwin

package darwin

import (
	"math"
	"sync"

	"github.com/ebitengine/purego/objc"
)

// CoreLocation (CLLocationManager.h, CLLocation.h), for the position of the
// device. Opened on first use.

const frameworkCoreLocation = "/System/Library/Frameworks/CoreLocation.framework/CoreLocation"

// CLAuthorizationStatus values: an int, not an NSInteger, so only the low 32
// bits of a result count.
const (
	CLAuthorizationStatusNotDetermined    = 0
	CLAuthorizationStatusRestricted       = 1
	CLAuthorizationStatusDenied           = 2
	CLAuthorizationStatusAuthorizedAlways = 3 // kCLAuthorizationStatusAuthorized too
)

// CLLocationAccuracies are values of a manager's desiredAccuracy (doubles).
type CLLocationAccuracies struct {
	Best      float64 // kCLLocationAccuracyBest
	Kilometer float64 // kCLLocationAccuracyKilometer
}

var (
	clOnce       sync.Once
	clAccuracies CLLocationAccuracies
	clErr        error
)

// LoadCoreLocation opens the framework once, and returns its constants.
func LoadCoreLocation() (CLLocationAccuracies, error) {
	clOnce.Do(func() {
		clErr = loadOptional(frameworkCoreLocation, func(lib uintptr) {
			double := func(name string) float64 { return math.Float64frombits(uint64(symbolValue(lib, name))) }
			clAccuracies = CLLocationAccuracies{Best: double("kCLLocationAccuracyBest"), Kilometer: double("kCLLocationAccuracyKilometer")}
			if objc.GetClass("CLLocationManager") == 0 {
				panic("no class CLLocationManager")
			}
		})
	})
	return clAccuracies, clErr
}
