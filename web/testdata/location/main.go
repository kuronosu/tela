//go:build js

// Command location is the app of TestLocationInChromium. A click on its left
// half asks once where the device is; one on its right half follows it, and
// another ends that. It prints what it learns.
package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	. "github.com/kuronosu/tela/h"
)

func say(what string, l desktop.Location, err error) {
	switch {
	case errors.Is(err, desktop.ErrLocationDenied):
		fmt.Println(what, "denied")
	case errors.Is(err, desktop.ErrLocationInsecure):
		fmt.Println(what, "insecure")
	case errors.Is(err, desktop.ErrLocationUnavailable):
		fmt.Println(what, "unavailable")
	case errors.Is(err, context.DeadlineExceeded):
		fmt.Println(what, "timeout")
	case err != nil:
		fmt.Println(what, err)
	default:
		fmt.Printf("%s %.4f %.4f %.0f altitude %v %v heading %v %v speed %v %v fresh %v\n", what, l.Latitude, l.Longitude, l.Accuracy,
			l.Altitude, l.HasAltitude, l.Heading, l.HasHeading, l.Speed, l.HasSpeed, time.Since(l.Time).Abs() < time.Minute)
	}
}

func root() tela.Node {
	on, setOn := tela.UseState(false)
	here := desktop.UseLocation(on, desktop.PreciseLocation)
	tela.UseEffectDo(func() {
		if here.Known || here.Err != nil {
			say("following", here.Location, here.Err)
		}
	}, here.Location, here.Err)
	tela.UseEffectDo(func() { fmt.Println("on", on) }, on)
	once := func() {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			l, err := desktop.CurrentLocation(ctx, desktop.ApproximateLocation)
			say("once", l, err)
		}()
	}
	return Div(Class("flex h-full w-full"),
		Button(Class("h-full flex-1 bg-sky-200"), AriaLabel("once"), OnClick(once)),
		Button(Class("h-full flex-1 bg-rose-200"), AriaLabel("follow"), OnClick(func() { setOn.Set(!on) })))
}

func main() { tela.Main(tela.App{Title: "Location", Root: tela.C(root)}) }
