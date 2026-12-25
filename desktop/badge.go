package desktop

import (
	"fmt"

	"github.com/kuronosu/tela/internal/platform"
)

// SetBadge shows the number n on the app's icon, such as how many messages are
// not read, and takes it away with 0, as the web's setAppBadge:
//
//	tela.UseEffectDo(func() { _ = desktop.SetBadge(unread) }, unread)
//
// Call it on the UI thread. The error wraps [ErrUnsupported] where icons have no
// numbers, as in Firefox. A nil error does not say that the user
// sees it, so show the number in the window or its title too: the other
// browsers show it once the user installed the page as an app, and do not say
// whether they did, and on Linux nobody answers. KDE's task bar and docks such as
// Ubuntu's show it there, for an app with a desktop entry named after [AppID];
// GNOME's own dash and most bars do not. On macOS it is on the icon in the Dock,
// and on Windows over the task bar button of each window, unless the user turned
// the badges off. Large numbers are shortened (99+). In a browser it stays when
// the app ends, as on an iPhone, elsewhere it goes with it. An iPhone asks the user
// as for the first [Notify], and Android has no such number. Tests read it with
// telatest's App.Badge.
func SetBadge(n int) error {
	if n < 0 {
		panic(fmt.Sprintf("desktop.SetBadge(%d): the number is not negative; 0 takes it away", n))
	}
	d, err := running("SetBadge")
	if err != nil {
		return err
	}
	svc, ok := d.Services().(platform.BadgeDesktop)
	if !ok {
		return wrap("SetBadge", platform.ErrUnsupported)
	}
	id := serviceID(AppID())
	return wrap("SetBadge", svc.SetBadge(platform.HandlerApp{ID: id, Name: nameOf(id)}, n))
}
