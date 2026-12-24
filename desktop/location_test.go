package desktop_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
)

var bogota = desktop.Location{Latitude: 4.711, Longitude: -74.0721, Accuracy: 20, Time: time.Unix(1766500000, 0)}

// tracker follows the location while its button is on and it is shown.
func tracker() tela.Node {
	on, setOn := tela.UseState(false)
	shown, setShown := tela.UseState(true)
	accuracy, setAccuracy := tela.UseState(desktop.ApproximateLocation)
	return Div(
		Button(OnClick(func() { setOn.Set(!on) }), Text("toggle")),
		Button(OnClick(func() { setShown.Set(!shown) }), Text("show")),
		Button(OnClick(func() { setAccuracy.Set(desktop.PreciseLocation) }), Text("precise")),
		If(shown, tela.C(func() tela.Node {
			here := desktop.UseLocation(on, accuracy)
			l := here.Location
			return P(Textf("known=%t at=%.3f,%.3f altitude=%v/%t denied=%t unavailable=%t unsupported=%t",
				here.Known, l.Latitude, l.Longitude, l.Altitude, l.HasAltitude, errors.Is(here.Err, desktop.ErrLocationDenied),
				errors.Is(here.Err, desktop.ErrLocationUnavailable), errors.Is(here.Err, desktop.ErrUnsupported)))
		})),
	)
}

func TestUseLocation(t *testing.T) {
	app := telatest.MountFunc(t, tracker)
	click := func(name string) { app.Click(telatest.ByRole("button", name)) }
	requests := func(want ...desktop.LocationAccuracy) {
		t.Helper()
		if got := app.LocationRequests(); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("requests %v, want %v", got, want)
		}
	}
	const nothing = "known=false at=0.000,0.000 altitude=0/false denied=false unavailable=false unsupported=false"
	requests() // nothing is asked before the app wants it
	click("toggle")
	requests(desktop.ApproximateLocation)
	app.ExpectText(nothing) // the user has not answered

	app.SetLocation(bogota)
	app.ExpectText("known=true at=4.711,-74.072 altitude=0/false denied=false unavailable=false unsupported=false")
	moved := bogota
	moved.Latitude, moved.HasAltitude = 4.8, true // at the height of the sea, which is not unknown
	app.SetLocation(moved)
	app.ExpectText("known=true at=4.800,-74.072 altitude=0/true denied=false unavailable=false unsupported=false")
	click("precise")
	requests(desktop.PreciseLocation)

	// It comes back by itself after a place without a signal.
	app.FailLocation(desktop.ErrLocationUnavailable)
	app.ExpectText("known=true at=4.800,-74.072 altitude=0/true denied=false unavailable=true unsupported=false")
	app.SetLocation(bogota)
	app.ExpectText("known=true at=4.711,-74.072 altitude=0/false denied=false unavailable=false unsupported=false")

	click("show")
	requests() // the component is gone
	click("show")
	requests(desktop.PreciseLocation)
	click("toggle")
	requests()
	app.ExpectText(nothing)

	app.FailLocation(desktop.ErrLocationDenied)
	click("toggle")
	app.ExpectText("known=false at=0.000,0.000 altitude=0/false denied=true unavailable=false unsupported=false")
	requests()
	click("toggle")
	app.Unsupported(telatest.Location)
	click("toggle")
	app.ExpectText("known=false at=0.000,0.000 altitude=0/false denied=false unavailable=false unsupported=true")
}

func TestCurrentLocation(t *testing.T) {
	ask := func(ctx context.Context, a desktop.LocationAccuracy) (desktop.Location, error) {
		type result struct {
			at  desktop.Location
			err error
		}
		c := make(chan result)
		go func() {
			at, err := desktop.CurrentLocation(ctx, a)
			c <- result{at, err}
		}()
		r := <-c
		return r.at, r.err
	}
	ctx := t.Context()
	if _, err := ask(ctx, desktop.ApproximateLocation); err == nil || !strings.Contains(err.Error(), "needs a running app") {
		t.Errorf("without an app: %v", err)
	}
	app := telatest.MountFunc(t, func() tela.Node { return Div() })

	short, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
	defer cancel()
	if _, err := ask(short, desktop.PreciseLocation); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a user who does not answer: %v", err)
	}
	if got := app.LocationRequests(); len(got) != 0 {
		t.Errorf("after the timeout the app still asks: %v", got)
	}
	want := bogota
	want.HasSpeed = true // still, which is not unknown
	app.SetLocation(want)
	if got, err := ask(ctx, desktop.PreciseLocation); got != want || err != nil {
		t.Errorf("got %+v, %v", got, err)
	}
	if _, err := ask(short, desktop.PreciseLocation); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("with a context that is over: %v", err)
	}
	all := []error{desktop.ErrLocationDenied, desktop.ErrLocationInsecure, desktop.ErrLocationUnavailable, desktop.ErrUnsupported, context.DeadlineExceeded}
	only := func(err, want error) {
		t.Helper()
		for _, e := range all {
			if errors.Is(err, e) != (e == want) {
				t.Errorf("errors.Is(%q, %q) = %t", err, e, e != want)
			}
		}
	}
	for _, e := range all[:3] {
		app.FailLocation(e)
		_, err := ask(ctx, desktop.ApproximateLocation)
		only(err, e)
	}
	app.Unsupported(telatest.Location)
	_, err := ask(ctx, desktop.ApproximateLocation)
	only(err, desktop.ErrUnsupported)
	if got := app.LocationRequests(); len(got) != 0 {
		t.Errorf("requests that go on: %v", got)
	}
}

// Asked in answer to a click, with the reason beside the button.
func ExampleCurrentLocation() {
	_ = tela.C(func() tela.Node {
		status, setStatus := tela.UseState("")
		find := func() {
			setStatus.Set("Looking for you…")
			go func() { // the user may take a while to answer
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				here, err := desktop.CurrentLocation(ctx, desktop.ApproximateLocation)
				switch {
				case err == nil:
					setStatus.Set(fmt.Sprintf("Shops within %.0f m", here.Accuracy))
				case errors.Is(err, desktop.ErrLocationDenied):
					setStatus.Set("Type your city instead")
				default:
					setStatus.Set("Your location is not known now")
				}
			}()
		}
		return Div(
			P(Text("We use your location to sort the shops, and do not keep it.")),
			Button(OnClick(find), Text("Near me")), Text(status))
	})
}
