package telatest

import (
	"github.com/kuronosu/tela/desktop"
	"github.com/kuronosu/tela/internal/platform"
)

// The device's position in tests (ADR-371).

// SetLocation allows the app to know where the device is, puts it at l and
// settles the app: what follows the position (desktop.UseLocation) gets it, and
// so does a desktop.CurrentLocation, now or later. Call it again to move:
//
//	app.Click(telatest.ByRole("button", "Near me"))
//	app.ExpectText("Looking for you…") // the user has not answered
//	app.SetLocation(desktop.Location{Latitude: 4.711, Longitude: -74.0721, Accuracy: 20})
//	app.ExpectText("Bogotá")
//
// Until SetLocation or [App.FailLocation] the app's requests wait, as while the
// user reads the question. A zero Time stays zero. It fails the test if a value
// of l is out of its range.
func (a *App) SetLocation(l desktop.Location) {
	a.tb.Helper()
	a.mustRun()
	if !platform.Location(l).Valid() {
		a.fatalf("SetLocation: out of range: Latitude goes from -90 to 90, Longitude from -180 to 180, Heading from 0 up to 360, and Accuracy and Speed are not negative")
	}
	a.settleQuery() // what is about to ask, asks
	a.backend.SetLocation(platform.Location(l))
	a.settleAfter()
}

// FailLocation answers the app's requests for the location with err, now and
// from now on, and settles the app: desktop.ErrLocationDenied is the user who
// says no, desktop.ErrLocationInsecure a page over http, and
// desktop.ErrLocationUnavailable a device that does not find itself, which a
// later SetLocation ends. After FailLocation(nil) requests wait for an answer
// again. (A system that has no location is App.Unsupported(telatest.Location).)
func (a *App) FailLocation(err error) {
	a.tb.Helper()
	a.mustRun()
	a.settleQuery()
	a.backend.SetLocationError(err)
	a.settleAfter()
}

// LocationRequests returns the accuracy of each request for the location that
// goes on after settling the app, oldest first. Empty, the app follows nothing:
// before the user asked for it, and after the component is gone.
func (a *App) LocationRequests() []desktop.LocationAccuracy {
	a.tb.Helper()
	a.settleAfter()
	var out []desktop.LocationAccuracy
	for _, precise := range a.backend.LocationRequests() {
		if precise {
			out = append(out, desktop.PreciseLocation)
		} else {
			out = append(out, desktop.ApproximateLocation)
		}
	}
	return out
}
