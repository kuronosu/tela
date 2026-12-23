//go:build linux

package wayland

import (
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/wayland/protocols"
)

// pinchGesture is the pinch of two fingers on a touchpad (zwp_pointer_gestures_v1),
// which the app gets as the wheel with Ctrl (platform.PinchScroll). It has no
// frames: each update is an event.
type pinchGesture struct {
	wl    *protocols.ZwpPointerGesturePinchV1
	w     *Window // the one it began over, nil without a pinch
	scale platform.Pinch
}

// attachPinch creates the pinch gesture of the pointer, once both exist.
func (s *seat) attachPinch() {
	if s.pinch.wl != nil || s.pointer == nil || s.b.gestures == nil {
		return
	}
	g := &s.pinch
	g.wl = s.b.gestures.GetPinchGesture(s.pointer)
	g.wl.SetBeginHandler(func(e protocols.ZwpPointerGesturePinchV1BeginEvent) {
		g.w = s.b.surfaces[e.Surface]
		g.scale.Begin()
	})
	g.wl.SetUpdateHandler(func(e protocols.ZwpPointerGesturePinchV1UpdateEvent) {
		if g.w == nil || g.w != s.ptr.focus || s.ptr.taken {
			return
		}
		if ev, ok := g.scale.To(s.ptr.pos, e.Scale, s.ptr.mods, s.b.eventTime(e.Time)); ok {
			s.b.enqueue(g.w, ev)
		}
	})
	g.wl.SetEndHandler(func(protocols.ZwpPointerGesturePinchV1EndEvent) { g.w = nil })
}

func (s *seat) releasePinch() {
	if s.pinch.wl != nil {
		s.pinch.wl.Destroy()
		s.pinch = pinchGesture{}
	}
}
