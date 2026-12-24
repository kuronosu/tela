package headless

import "github.com/kuronosu/tela/internal/platform"

var _ platform.AwakeDesktop = desktop{}

// KeepAwake records whether the screen is kept on. ServiceKeepAwake makes it
// unsupported.
func (d desktop) KeepAwake(on bool, _ string, failed func(error)) error {
	if !d.supported(ServiceKeepAwake) {
		return platform.ErrUnsupported
	}
	d.b.mu.Lock()
	defer d.b.mu.Unlock()
	d.b.desktop.awake, d.b.desktop.awakeFailed = on, failed
	return nil
}

// KeptAwake reports whether the app keeps the screen on (KeepAwake). Safe from
// any goroutine.
func (b *Backend) KeptAwake() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.desktop.awake
}

// FailAwake plays a system that answers late that it does not keep the screen
// on, if the app asked for it. Safe from any goroutine.
func (b *Backend) FailAwake(err error) {
	b.mu.Lock()
	b.loop.Post(func() {
		b.mu.Lock()
		on, failed := b.desktop.awake, b.desktop.awakeFailed
		b.desktop.awake, b.desktop.awakeFailed = false, nil
		b.mu.Unlock()
		if on && failed != nil {
			failed(err)
		}
	})
	b.mu.Unlock()
	b.signal()
}
