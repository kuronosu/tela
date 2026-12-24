//go:build linux

package wayland

import (
	"slices"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/wayland/protocols"
)

// Keeping the screen on with zwp_idle_inhibit_manager_v1 (ADR-375), for a
// session where neither the portal nor org.freedesktop.ScreenSaver does it,
// which is sway's: its portals.conf turns the portal's Inhibit off for programs
// to use this. They come first because an inhibitor belongs to a surface and
// counts only while the user sees it: not on another workspace, nor minimized.
// So every window has one.

const idleVersion = 1 // zwp_idle_inhibit_manager_v1

// idleState is what the backend knows of idle inhibitors. UI thread.
type idleState struct {
	name    uint32 // the global's, 0 without it
	manager *protocols.ZwpIdleInhibitManagerV1
	held    map[*Window]*protocols.ZwpIdleInhibitorV1
	// sync gives each window its inhibitor, nil while they are off: so an app
	// that never keeps the screen on does not link them.
	sync func()
}

// windows is called when a window opened or closed.
func (s *idleState) windows() {
	if s.sync != nil {
		s.sync()
	}
}

var _ platform.AwakeDesktop = desktop{}

// KeepAwake: see platform.AwakeDesktop.
func (d desktop) KeepAwake(on bool, reason string, failed func(error)) error {
	var own func(bool) error
	if d.b.idle.name != 0 {
		own = d.b.inhibitIdle
	}
	return d.Desktop.KeepAwakeOr(on, reason, failed, own)
}

// inhibitIdle gives the windows, those that open later too, an idle inhibitor.
func (b *Backend) inhibitIdle(on bool) error {
	s := &b.idle
	if !on {
		s.sync = nil
		for w, i := range s.held {
			i.Destroy()
			delete(s.held, w)
		}
		return nil
	}
	if s.manager == nil {
		s.manager = protocols.WlRegistryBind[protocols.ZwpIdleInhibitManagerV1](b.registry, s.name, idleVersion)
		s.held = map[*Window]*protocols.ZwpIdleInhibitorV1{}
	}
	s.sync = func() {
		open := b.loop.Windows()
		for w, i := range s.held {
			if !slices.Contains(open, w) {
				i.Destroy()
				delete(s.held, w)
			}
		}
		for _, w := range open {
			if s.held[w] == nil {
				s.held[w] = s.manager.CreateInhibitor(w.surface)
			}
		}
	}
	s.sync()
	return nil
}
