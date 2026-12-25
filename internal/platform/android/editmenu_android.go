//go:build android && cgobindings

package android

import (
	"math"

	"github.com/kuronosu/tela/internal/platform"
)

// The edit menu is the system's floating toolbar (EditMenu.java), with the
// system's words, over the selection that the app draws.

var _ platform.EditMenuer = (*Window)(nil)

// HasEditMenu: see platform.EditMenuer.
func (w *Window) HasEditMenu() bool { return true }

// SetEditMenu: see platform.EditMenuer.
func (w *Window) SetEditMenu(m *platform.EditMenu) {
	var v [5]int32
	if m != nil && !w.Closed() {
		px := func(dp float32) int32 { return int32(math.Round(float64(dp) * w.b.metrics.Scale)) }
		v = [5]int32{int32(m.Items), px(m.Area.X), px(m.Area.Y), px(m.Area.X + m.Area.W), px(m.Area.Y + m.Area.H)}
	}
	host.mu.Lock()
	host.menu = v
	host.mu.Unlock()
	host.ask(flagMenu, 0)
}

// menuChosen runs a command of the menu, or none when it went away.
func (b *Backend) menuChosen(item platform.EditItems) {
	w := b.window()
	h, ok := b.handler.(platform.EditMenuHandler)
	if w == nil || !ok {
		return
	}
	switch item {
	case 0:
		b.loop.Post(func() { h.EditMenuClosed(w) })
	case platform.EditPaste:
		b.clip.read(func(d platform.Data) {
			s, _ := d.Text()
			h.EditMenuChosen(w, item, s)
		})
	default:
		b.loop.Post(func() { h.EditMenuChosen(w, item, "") })
	}
}
