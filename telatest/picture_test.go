package telatest_test

import (
	"slices"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
)

// zoomed mounts a box and enlarges it three times.
func zoomed(t *testing.T, class string, opts ...telatest.Option) *telatest.App {
	var zoom *tela.Value[float32]
	app := telatest.Mount(t, tela.C(func() tela.Node {
		zoom = tela.UseValue[float32](1)
		return Div(Class("size-full overflow-hidden bg-white"),
			Div(Class("size-10 origin-top-left rounded-lg bg-black "+class),
				Style(tela.ScaleFn(func() (x, y float32) { return zoom.Get(), zoom.Get() }))))
	}), append(opts, telatest.Size(200, 200))...)
	zoom.Set(3)
	return app
}

func waitsForSharp(app *telatest.App) bool {
	return slices.ContainsFunc(app.Pending(), func(p telatest.Pending) bool { return p.Kind == telatest.PendingAnimation })
}

// TestSettleWaitsForTheSharpFrame: a box with will-change-transform that moved
// is drawn from a picture for a moment (ADR-359). Settling waits for that to
// end, as for the end of a transition: a screenshot does not show it.
func TestSettleWaitsForTheSharpFrame(t *testing.T) {
	want := zoomed(t, "").Screenshot()
	app := zoomed(t, "will-change-transform")
	if got := app.Screenshot(); !slices.Equal(got.Pix, want.Pix) {
		t.Error("the screenshot shows the picture, not the sharp frame")
	}
	if waitsForSharp(app) {
		t.Errorf("still pending after settling: %v", app.Pending())
	}
}

// TestNoSettleKeepsThePicture: with NoSettle the frame of the movement stays.
func TestNoSettleKeepsThePicture(t *testing.T) {
	app := zoomed(t, "will-change-transform", telatest.NoSettle())
	moving := app.Screenshot()
	if !waitsForSharp(app) {
		t.Fatalf("pending: %v, want the sharp frame", app.Pending())
	}
	if again := app.Screenshot(); !slices.Equal(again.Pix, moving.Pix) {
		t.Error("a second screenshot moved the clock")
	}
	app.Advance(300 * time.Millisecond)
	if waitsForSharp(app) {
		t.Errorf("pending: %v", app.Pending())
	}
}

// TestSettleWithEndlessPictures: a box that never stops is not waited for, as
// without the class; one that stopped is, whatever else moves.
func TestSettleWithEndlessPictures(t *testing.T) {
	took := func(class string) time.Duration { // mounting settles
		return telatest.Mount(t, Div(Class("size-10 bg-black animate-spin "+class)), telatest.Size(200, 200)).Now()
	}
	if plain, d := took(""), took("will-change-transform"); d > plain+100*time.Millisecond {
		t.Errorf("a box that spins settled after %v of app time, %v without the class", d, plain)
	}

	var zoom *tela.Value[float32]
	mount := func(class string) *telatest.App {
		app := telatest.Mount(t, tela.C(func() tela.Node {
			zoom = tela.UseValue[float32](1)
			return Div(Class("size-full bg-white"),
				Div(Class("absolute right-0 size-4 bg-black animate-spin")),
				Div(Class("size-10 origin-top-left rounded-lg bg-black "+class),
					Style(tela.ScaleFn(func() (x, y float32) { return zoom.Get(), zoom.Get() }))))
		}), telatest.Size(200, 200))
		zoom.Set(3)
		return app
	}
	want, got := mount("").Screenshot(), mount("will-change-transform").Screenshot()
	for y := range 150 {
		if a, b := want.Pix[y*want.Stride:][:4*150], got.Pix[y*got.Stride:][:4*150]; !slices.Equal(a, b) {
			t.Fatalf("beside a box that spins, row %d is not of the sharp frame", y)
		}
	}
}
