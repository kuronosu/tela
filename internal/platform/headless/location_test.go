package headless

import (
	"errors"
	"math"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

func TestLocation(t *testing.T) {
	b := New(Options{})
	var got []platform.Location
	var errs []error
	follow := func(precise bool) (stop func()) {
		return b.Desktop().(platform.Locator).FollowLocation(precise, func(l platform.Location, err error) {
			if err != nil {
				errs = append(errs, err)
				return
			}
			got = append(got, l)
		})
	}
	stop := follow(true)
	if r := b.LocationRequests(); len(r) != 1 || !r[0] || len(got)+len(errs) != 0 {
		t.Fatalf("before an answer: requests %v, got %v, %v", r, got, errs)
	}
	b.SetLocation(platform.Location{Latitude: 1})
	b.SetLocationError(platform.ErrLocationUnavailable)
	b.SetLocation(platform.Location{Latitude: 2})
	stop()
	b.SetLocation(platform.Location{Latitude: 3})
	if len(got) != 2 || got[1].Latitude != 2 || len(errs) != 1 || len(b.LocationRequests()) != 0 {
		t.Errorf("got %v, %v, requests %v", got, errs, b.LocationRequests())
	}
	follow(false) // there is an answer already
	b.SetLocationError(platform.ErrLocationDenied)
	b.SetLocation(platform.Location{Latitude: 4})
	if len(got) != 3 || got[2].Latitude != 3 || len(errs) != 2 || len(b.LocationRequests()) != 0 {
		t.Errorf("after a refusal: got %v, %v, requests %v", got, errs, b.LocationRequests())
	}
	b.SetUnsupported(ServiceLocation)
	follow(false)
	if len(errs) != 3 || !errors.Is(errs[2], platform.ErrUnsupported) {
		t.Errorf("without the service: %v", errs)
	}
	expectPanic(t, "out of its range", func() { b.SetLocation(platform.Location{Latitude: math.NaN()}) })
}
