package desktop

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/platform"
)

// UseKeepAwake keeps the screen on, and the computer from sleeping by itself,
// while on is true and the component is mounted, as Expo's useKeepAwake and the
// web's Screen Wake Lock do: for a recipe that is read, a presentation, a map
// that guides.
//
//	func Recipe(p RecipeProps) tela.Node {
//	    cooking, setCooking := tela.UseState(false)
//	    desktop.UseKeepAwake(cooking)
//	    ...
//	}
//
// It returns nil, or why the system does not, wrapping [ErrUnsupported] where it
// cannot: an app that offers a switch for it hides the switch then, and the
// others need not look. In a browser it holds while the page is seen, and starts
// again when the user comes back to it; one on a low battery may refuse without
// telling. Linux asks the desktop (its portal, or the screen saver's service, or
// Wayland's idle inhibitors, which count while a window is seen), and may answer
// a moment later: the component builds again if it cannot. On macOS it is a power
// assertion, which needs no permission. Windows does not have it yet.
//
// Several components may ask at once: the screen stays on until the last one
// stops. package video asks by itself while a video plays. Tests read it with
// telatest's App.KeepsAwake.
func UseKeepAwake(on bool) error {
	w := tela.UseWindow()
	err, setErr := tela.UseState[error](nil)
	tela.UseEffect(func() func() {
		if !on {
			return nil
		}
		d, ok := core.DesktopOf(w)
		if !ok { // a picture of the app
			setErr.Set(wrap("UseKeepAwake", platform.ErrUnsupported))
			return nil
		}
		release, err := d.KeepAwake(func(err error) { setErr.Set(wrap("UseKeepAwake", err)) })
		setErr.Set(wrap("UseKeepAwake", err))
		return release
	}, on)
	return err
}
