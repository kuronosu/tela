package headless

import "github.com/kuronosu/tela/internal/platform"

var _ platform.AwakeDesktop = desktop{}

// KeepAwake records whether the screen is kept on. ServiceKeepAwake makes it
// unsupported.
func (d desktop) KeepAwake(on bool, _ string) error {
	if !d.supported(ServiceKeepAwake) {
		return platform.ErrUnsupported
	}
	d.b.mu.Lock()
	defer d.b.mu.Unlock()
	d.b.desktop.awake = on
	return nil
}

// KeptAwake reports whether the app keeps the screen on (KeepAwake). Safe from
// any goroutine.
func (b *Backend) KeptAwake() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.desktop.awake
}
