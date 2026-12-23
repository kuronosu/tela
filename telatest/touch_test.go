package telatest_test

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
)

// swipes is a list of 300 by 200 with a map below it that hears the fingers
// and the wheel.
type swipes struct {
	class string // of the map
	top   float32
	log   []string
	zoom  float64
}

func (s *swipes) Build() tela.Node {
	note := func(name string) func(tela.PointerEvent) {
		return func(e tela.PointerEvent) {
			s.log = append(s.log, fmt.Sprintf("%s %v %d %.0f,%.0f", name, e.Kind, e.PointerID, e.LocalX, e.LocalY))
		}
	}
	rows := []tela.Child{Class("h-[200px] w-[300px] shrink-0 overflow-y-auto"), Role("list"), OnScroll(func(e tela.ScrollEvent) { s.top = e.ScrollTop })}
	for i := range 100 {
		rows = append(rows, Div(Class("h-6"), Key(fmt.Sprint(i))))
	}
	return Div(Class("flex h-full flex-col"), Div(rows...),
		Div(Class("grow"), Class(s.class), TestID("map"),
			OnPointerDown(note("down")), OnPointerMove(note("move")), OnPointerUp(note("up")),
			OnPointerCancel(func(e tela.PointerEvent) { s.log = append(s.log, fmt.Sprint("cancel ", e.PointerID)) }),
			OnClick(func() { s.log = append(s.log, "click") }),
			OnWheel(func(e tela.WheelEvent) {
				if e.Ctrl {
					s.zoom *= math.Exp(float64(-e.DeltaY) / 100)
				}
			})))
}

func (s *swipes) mount(t *testing.T) *telatest.App {
	s.zoom = 1
	return telatest.Mount(t, tela.C(s.Build), telatest.Size(300, 500))
}

func (s *swipes) flick(app *telatest.App, hold time.Duration) *telatest.Finger {
	f := app.Finger()
	f.Down(20, 180)
	for i := 1; i <= 10; i++ {
		f.Move(20, 180-float32(i)*12)
	}
	app.Advance(hold)
	return f
}

func TestFingerFlick(t *testing.T) {
	var s swipes
	app := s.mount(t)
	f := s.flick(app, 0)
	// The slop is not scrolled.
	at := s.top
	if at < 90 || at > 120 {
		t.Errorf("a finger that moved 120 pixels scrolled %g", at)
	}
	f.Up()
	if s.top < at+100 {
		t.Errorf("the flick went from %g to %g", at, s.top)
	}

	// Held still first, nothing flies.
	var held swipes
	f = held.flick(held.mount(t), 200*time.Millisecond)
	at = held.top
	if f.Up(); held.top != at {
		t.Errorf("a finger that rested flung the list from %g to %g", at, held.top)
	}
}

func TestFingers(t *testing.T) {
	var s swipes
	app := s.mount(t)
	a, b := app.Finger(), app.Finger()
	a.Down(20, 220)
	b.Down(120, 220)
	a.Move(10, 220)
	b.Up()
	a.Up()
	a.Down(20, 230)
	a.Cancel()
	// Whatever the ids are, each finger has its own.
	i, j := strings.Fields(s.log[0])[2], strings.Fields(s.log[1])[2]
	want := fmt.Sprintf("down touch %[1]s 20,20 | down touch %[2]s 120,20 | move touch %[1]s 10,20 | up touch %[2]s 120,20 | up touch %[1]s 10,20 | click | down touch %[1]s 20,30 | cancel %[1]s", i, j)
	if i == j {
		t.Errorf("both fingers are %s", i)
	}
	if got := strings.Join(s.log, " | "); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestPinchAt(t *testing.T) {
	for _, scale := range []float32{2, 0.5} {
		var s swipes
		app := s.mount(t)
		app.PinchAt(150, 300, scale)
		var from, to [2]float32 // of the left and the right one
		ids := map[int]int{}
		for _, l := range s.log {
			var name string
			var id int
			var x, y float32
			if _, err := fmt.Sscanf(l, "%s touch %d %f,%f", &name, &id, &x, &y); err != nil {
				continue
			}
			if name == "down" {
				ids[id] = len(ids)
				from[ids[id]] = x
			}
			to[ids[id]] = x
		}
		if got := (to[1] - to[0]) / (from[1] - from[0]); got != scale || from[0]+from[1] != 300 || to[0]+to[1] != 300 {
			t.Errorf("a pinch by %g goes from %v to %v", scale, from, to)
		}
		if s.top != 0 || s.zoom != 1 {
			t.Errorf("a pinch scrolled to %g and zoomed by %g", s.top, s.zoom)
		}
		app.TouchpadPinchAt(150, 300, scale)
		if math.Abs(s.zoom-float64(scale)) > 1e-5 {
			t.Errorf("a touchpad's pinch by %g zoomed by %g", scale, s.zoom)
		}
		app.TouchpadPinchAt(150, 100, scale)
		app.ScrollAt(150, 100, 0, 40) // Ctrl does not stay
		if s.top != 40 {
			t.Errorf("a touchpad's pinch and a scroll moved the list to %g", s.top)
		}
	}
}

func TestFingerMisuse(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(*telatest.App)
		want string
	}{
		{"not down", func(app *telatest.App) { app.Finger().Move(1, 1) }, "Finger.Move: the finger is not down"},
		{"down twice", func(app *telatest.App) { f := app.Finger(); f.Down(1, 1); f.Down(1, 1) }, "the finger is down already"},
		{"outside", func(app *telatest.App) { app.Finger().Down(1, 900) }, "outside the window"},
		{"a scale of 0", func(app *telatest.App) { app.PinchAt(10, 10, 0) }, "the scale is 0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mustFail(t, func(tb testing.TB) {
				var s swipes
				tc.do(telatest.Mount(tb, tela.C(s.Build), telatest.Size(300, 500)))
			}, tc.want)
		})
	}
}
