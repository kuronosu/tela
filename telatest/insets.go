package telatest

import (
	"fmt"
	"math"

	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/platform"
)

func init() { core.UsePhone() }

// Insets is what a phone's system has over the window, in logical pixels:
// its bars and the cutouts of the screen along the edges, and the on-screen
// keyboard at the bottom, measured from the edge of the window. The zero
// value is a desktop's window, with nothing over it.
type Insets struct {
	Top, Right, Bottom, Left float32
	Keyboard                 float32
}

func (in Insets) safe() platform.Insets {
	return platform.Insets{Top: in.Top, Right: in.Right, Bottom: in.Bottom, Left: in.Left}
}

func (in Insets) check() error {
	for _, v := range [...]float32{in.Top, in.Right, in.Bottom, in.Left, in.Keyboard} {
		if !(v >= 0) || math.IsInf(float64(v), 0) {
			return fmt.Errorf("%+v: give lengths in logical pixels that are not negative, such as Insets{Top: 47, Bottom: 34}", in)
		}
	}
	return nil
}

// WithInsets gives the main window the insets of a phone: the content stays
// inside them, or under them with [EdgeToEdge], as in [tela.App].EdgeToEdge.
// The size of the window ([Size]) is that of the whole screen, and a golden
// shows what is painted under the bars, but not the bars.
//
//	app := telatest.Mount(t, Player(), telatest.Size(390, 844), telatest.WithInsets(telatest.Insets{Top: 47, Bottom: 34}))
//	app.Golden("player_phone.png")
func WithInsets(in Insets) Option { return func(c *config) { c.insets = in } }

// SetInsets changes the insets of the window, as a phone whose keyboard
// comes in or goes away; [App.Resize] keeps them. The app is settled
// afterwards (with [NoSettle], only the work due is handled). It fails the
// test for an inset that is negative.
//
//	app.SetInsets(telatest.Insets{Top: 47, Bottom: 34, Keyboard: 336})
//	app.Click(telatest.ByRole("button", "Send")) // still in sight
func (a *App) SetInsets(in Insets) {
	a.tb.Helper()
	a.mustBeOpen()
	if err := in.check(); err != nil {
		a.fatalf("SetInsets: %v", err)
	}
	a.win.SetInsets(in.safe(), in.Keyboard)
	a.settleAfter()
}
