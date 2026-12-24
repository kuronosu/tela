package win32

import (
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// The pure half of the location (location_windows.go): the runtime classes, the
// interface IDs, from the windows crate (windows-rs 0.62), and what Windows'
// answers mean. TestLocationIIDs derives the IDs of the handlers.
const (
	geolocatorRuntimeClass      = "Windows.Devices.Geolocation.Geolocator"
	positionChangedRuntimeClass = "Windows.Devices.Geolocation.PositionChangedEventArgs"
	statusChangedRuntimeClass   = "Windows.Devices.Geolocation.StatusChangedEventArgs"

	iidStrGeolocator          = "a9c3bf62-4524-4989-8aa9-de019d2e551f" // IGeolocator
	iidStrGeolocatorStatics   = "9a8e7571-2df5-4591-9f87-eb5fd894e9b7" // IGeolocatorStatics
	iidStrPositionChangedArgs = "37859ce5-9d1e-46c5-bf3b-6ad8cac1a093" // IPositionChangedEventArgs
	iidStrStatusChangedArgs   = "3453d2da-8c93-4111-a205-9aecfc9be5c0" // IStatusChangedEventArgs

	iidStrPositionHandler = "df3c6164-4e7b-5e8e-9a7e-13da059dec1e" // TypedEventHandler<Geolocator, PositionChangedEventArgs>
	iidStrStatusHandler   = "97fcf582-de6b-5cd3-9690-e2ecbb66da4d" // TypedEventHandler<Geolocator, StatusChangedEventArgs>
)

// The PositionStatus values that say something is wrong
// (windows.devices.geolocation.h). The others are of a source that starts.
const (
	positionNoData       = 2
	positionDisabled     = 3
	positionNotAvailable = 5
)

// positionStatusError returns what a PositionStatus means to a caller of
// FollowLocation, nil for nothing yet.
func positionStatusError(status int32) error {
	switch status {
	case positionNoData:
		return platform.ErrLocationUnavailable
	case positionDisabled:
		return platform.ErrLocationDenied
	case positionNotAvailable: // this Windows has no location at all
		return platform.ErrUnsupported
	}
	return nil
}

// universalTime converts a WinRT DateTime: 100 ns units since 1601.
func universalTime(t int64) time.Time {
	const perSecond, epoch = 10_000_000, 11_644_473_600
	return time.Unix(t/perSecond-epoch, t%perSecond*100)
}
