package web

import (
	"fmt"
	"syscall/js"

	"github.com/kuronosu/tela/internal/platform"
)

var _ platform.BadgeDesktop = (*desktop)(nil)

// SetBadge: see platform.BadgeDesktop. The icon is that of the installed page.
func (d *desktop) SetBadge(app platform.HandlerApp, n int) error {
	platform.CheckHandlerApp("SetBadge", app, false)
	platform.CheckBadge(n)
	nav := global.Get("navigator")
	if !nav.Get("setAppBadge").Truthy() {
		return platform.ErrUnsupported
	}
	// What is not installed has no icon: the promise may say so, to nobody.
	if err := try(func() { await(nav.Call("setAppBadge", n), func(js.Value, error) {}) }); err != nil {
		return fmt.Errorf("web: SetBadge: %w", err)
	}
	return nil
}
