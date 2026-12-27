package desktop

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/platform"
)

// Where the device is (ADR-371).

// Location is a position of the device, as [CurrentLocation] and
// [UseLocation] give it. It is personal data: Tela writes it nowhere, and an
// app that logs, keeps or sends one says so to its user.
type Location struct {
	// Latitude and Longitude are in degrees (WGS 84), north and east positive.
	Latitude, Longitude float64
	// Accuracy is the radius in metres of the circle that the device is likely
	// in: a few with a satellite receiver, kilometres from a network address.
	Accuracy float64
	// Time is when the device was there.
	Time time.Time
	// Altitude is in metres. It is known only when HasAltitude, as few devices
	// measure it: without it, 0 is not the height of the sea.
	Altitude    float64
	HasAltitude bool
	// Heading is where the device moves to, in degrees clockwise from the north
	// (90 is east). It is known only when HasHeading: not of one that is still.
	Heading    float64
	HasHeading bool
	// Speed is in metres per second. It is known only when HasSpeed.
	Speed    float64
	HasSpeed bool
}

// LocationAccuracy is how exact a location an app asks for.
type LocationAccuracy uint8

const (
	// ApproximateLocation is enough for the weather, a time zone or what is
	// around: the system answers sooner and spends less battery. It is a wish,
	// and the answer may still be exact: round what you keep or send.
	ApproximateLocation LocationAccuracy = iota
	// PreciseLocation is the best that the device has, to guide someone or
	// record a route.
	PreciseLocation
)

// The errors of a location, to tell apart with errors.Is. Without a way to
// find it at all, the error wraps [ErrUnsupported].
var (
	// ErrLocationDenied: the user said no, now or before, or the system's
	// settings do. Offer another way, such as typing a city, and do not ask
	// again by yourself: only the user can change it, in the settings.
	ErrLocationDenied = platform.ErrLocationDenied
	// ErrLocationInsecure: the page came over plain http. Browsers give the
	// location to pages over https, or on localhost while developing.
	ErrLocationInsecure = platform.ErrLocationInsecure
	// ErrLocationUnavailable: the app may know the location, and the system
	// cannot find it now. Later it may.
	ErrLocationUnavailable = platform.ErrLocationUnavailable
)

// CurrentLocation asks once where the device is, and waits for the answer. The
// first time, the system or the browser asks the user whether the app may know,
// so call it in answer to something the user did that needs it ("Near me"), and
// say why beside it: nobody allows what they do not understand, and a browser
// does not ask twice.
//
//	near := tela.UseCallback(func() {
//	    go func() {
//	        ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
//	        defer cancel()
//	        here, err := desktop.CurrentLocation(ctx, desktop.ApproximateLocation)
//	        tela.Post(func() { show(here, err) })
//	    }()
//	})
//
// It ends when ctx does, with an error that wraps ctx's
// (context.DeadlineExceeded after a timeout). The time the user takes to answer
// counts. The other errors are [ErrLocationDenied], [ErrLocationInsecure],
// [ErrLocationUnavailable] and [ErrUnsupported]; none of them has a position in
// its text.
//
// It blocks: call it from a goroutine, not from a handler or an effect, which
// would freeze the app (dev mode warns). It is safe from any goroutine, and
// needs a running app (tela.Run or telatest). In a browser it is the
// Geolocation API, on Linux the desktop portal's Location with GeoClue, which
// asks the user only for a sandboxed app (Flatpak, Snap): elsewhere the reason
// beside the button is all that tells them. On macOS it is Core Location, which
// shows the user the text of the app's Services.Location ([tela.App]) and answers
// only a program with one, started from its bundle (tela run, tela build): any
// other gets [ErrUnsupported]. On Windows 10 and later it is the system's
// location, which the user allows in Settings. A phone answers while the app is
// on the screen, and the user may give it only an approximate one, whatever it
// asks for; iOS shows the reason that the app was built with, and an app built
// without one gets [ErrUnsupported]. Tests answer with telatest's App.SetLocation
// and App.FailLocation.
func CurrentLocation(ctx context.Context, accuracy LocationAccuracy) (Location, error) {
	const what = "CurrentLocation"
	checkAccuracy(what, accuracy)
	svc, d, onUI, ok := core.RunningServices()
	if !ok {
		return Location{}, errors.New("desktop." + what + " needs a running app (tela.Run, or telatest in tests)")
	}
	if onUI {
		d.WarnAnyGoroutine("desktop-location-ui", func() string {
			return "desktop." + what + " runs on the UI thread: it blocks while the user is asked and the device looks for its position, freezing the app; call it from a goroutine and give the result back with tela.Post or a state setter, or use desktop.UseLocation"
		})
	}
	if err := ctx.Err(); err != nil {
		return Location{}, locationError(what, err) // without asking the user
	}
	l, ok := svc.(platform.Locator)
	if !ok {
		return Location{}, locationError(what, platform.ErrUnsupported)
	}
	type answer struct {
		at  platform.Location
		err error
	}
	first := make(chan answer, 1)
	stop := l.FollowLocation(accuracy == PreciseLocation, func(at platform.Location, err error) {
		select {
		case first <- answer{at, err}:
		default: // the second, before stop
		}
	})
	defer stop()
	select {
	case a := <-first:
		return Location(a.at), locationError(what, a.err)
	case <-ctx.Done():
		return Location{}, locationError(what, ctx.Err())
	}
}

// LocationState is what [UseLocation] knows. Before the first answer it is the
// zero value: the user is being asked, or the device looks for its position.
type LocationState struct {
	// Location is the last position, when Known. It stays when an Err follows.
	Location Location
	Known    bool
	// Err is what went wrong since the last position, one of the errors of
	// [CurrentLocation], or nil. After [ErrLocationUnavailable] positions may
	// come again, which clears it. After the others none does, until on is
	// false and true again.
	Err error
}

// UseLocation follows where the device is while on is true: the component
// builds again with each new position. It stops when on is false and when the
// component unmounts.
//
//	func Tracker() tela.Node {
//	    on, setOn := tela.UseState(false)
//	    here := desktop.UseLocation(on, desktop.PreciseLocation)
//	    return Div(
//	        P(Text("Your position draws the route, and stays on this device.")),
//	        Button(OnClick(func() { setOn.Set(!on) }), Text("Record a route")),
//	        If(here.Known, Route(here.Location)),
//	        If(errors.Is(here.Err, desktop.ErrLocationDenied), Text("Allow the location in the settings to record.")),
//	    )
//	}
//
// The first time on is true the system or the browser asks the user whether the
// app may know, as for [CurrentLocation]: start it with false and let an action
// turn it on. The battery pays for it as long as it is on. In a picture of the
// app (tela snapshot, a page that a server makes) nothing is asked.
func UseLocation(on bool, accuracy LocationAccuracy) LocationState {
	checkAccuracy("UseLocation", accuracy)
	w := tela.UseWindow()
	_, build := tela.UseState(0)
	// Not in a UseState: tela dev would keep the position across a reload.
	s := tela.UseOnce(func() *locationHook { return &locationHook{} })
	tela.UseEffect(func() func() {
		if !on {
			s.now = LocationState{}
			return nil
		}
		d, ok := core.DesktopOf(w)
		if !ok {
			return nil // a picture of the app
		}
		changed := func() { build.Update(func(n int) int { return n + 1 }) }
		l, ok := d.Services().(platform.Locator)
		if !ok {
			s.now.Err = locationError("UseLocation", platform.ErrUnsupported)
			changed()
			return nil
		}
		stopped := false // of the UI thread, as s.now
		stop := l.FollowLocation(accuracy == PreciseLocation, func(at platform.Location, err error) {
			d.Post(func() {
				switch {
				case stopped:
					return
				case err != nil:
					s.now.Err = locationError("UseLocation", err)
				default:
					s.now = LocationState{Location: Location(at), Known: true}
				}
				changed()
			})
		})
		return func() {
			stopped = true
			stop()
		}
	}, on, accuracy)
	if !on {
		return LocationState{}
	}
	return s.now
}

// locationHook is what a UseLocation knows, of the UI thread.
type locationHook struct{ now LocationState }

func checkAccuracy(what string, a LocationAccuracy) {
	if a > PreciseLocation {
		panic(fmt.Sprintf("desktop.%s: LocationAccuracy(%d) is neither desktop.ApproximateLocation nor desktop.PreciseLocation", what, a))
	}
}

// locationError is wrap with what to do about err.
func locationError(what string, err error) error {
	do := ""
	switch {
	case errors.Is(err, ErrLocationDenied) && runtime.GOOS == "js":
		do = "the user allows it in the browser's settings of this site"
	case errors.Is(err, ErrLocationDenied):
		do = "the user allows it in the system's privacy settings"
	case errors.Is(err, ErrLocationInsecure):
		do = "serve the page over https, or open it on this computer as localhost"
	}
	if do != "" {
		err = fmt.Errorf("%w: %s", err, do)
	}
	return wrap(what, err)
}
