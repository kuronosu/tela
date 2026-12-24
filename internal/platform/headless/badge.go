package headless

import "github.com/kuronosu/tela/internal/platform"

var _ platform.BadgeDesktop = desktop{}

// SetBadge records the number on the app's icon. ServiceBadge makes it
// unsupported.
func (d desktop) SetBadge(app platform.HandlerApp, n int) error {
	platform.CheckHandlerApp("SetBadge", app, false)
	platform.CheckBadge(n)
	if !d.supported(ServiceBadge) {
		return platform.ErrUnsupported
	}
	d.b.mu.Lock()
	defer d.b.mu.Unlock()
	d.b.desktop.badge = n
	return nil
}

// Badge returns the number on the app's icon (SetBadge), 0 for none. Safe from
// any goroutine.
func (b *Backend) Badge() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.desktop.badge
}
