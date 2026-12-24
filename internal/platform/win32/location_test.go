package win32

import (
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

func TestLocationIIDs(t *testing.T) {
	for _, tc := range []struct{ class, args, want string }{
		{positionChangedRuntimeClass, iidStrPositionChangedArgs, iidStrPositionHandler},
		{statusChangedRuntimeClass, iidStrStatusChangedArgs, iidStrStatusHandler},
	} {
		got := pinterfaceIID("pinterface({" + iidStrTypedEventHandler + "};rc(" + geolocatorRuntimeClass + ";{" + iidStrGeolocator + "});rc(" + tc.class + ";{" + tc.args + "}))")
		if got != tc.want {
			t.Errorf("the handler of %s: %s, want %s", tc.class, got, tc.want)
		}
	}
}

func TestPositionStatusError(t *testing.T) {
	want := []error{nil, nil, platform.ErrLocationUnavailable, platform.ErrLocationDenied, nil, platform.ErrUnsupported}
	for status, want := range want {
		if got := positionStatusError(int32(status)); got != want {
			t.Errorf("status %d: %v, want %v", status, got, want)
		}
	}
}

func TestUniversalTime(t *testing.T) {
	want := time.Date(2026, 12, 24, 3, 4, 5, 678_900_000, time.UTC)
	if got := universalTime((want.Unix()+11_644_473_600)*10_000_000 + 6_789_000); !got.Equal(want) {
		t.Errorf("universalTime = %v, want %v", got.UTC(), want)
	}
}
