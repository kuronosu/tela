//go:build linux

package wayland

import (
	"slices"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/wayland/protocols"
)

// touchState is the seat's wl_touch and the fingers on this client's windows.
type touchState struct {
	wl      *protocols.WlTouch // nil without the touch capability
	fingers []*finger
	last    *finger       // the one that came down or moved last
	out     []windowEvent // of the frame in progress
}

// finger is a touch point, from its down to its up or a cancel.
type finger struct {
	wl     int32              // the compositor's id, which the next finger may get
	id     platform.PointerID // the app's, which none gets again
	w      *Window
	serial uint32 // of its down
	pos    platform.Point
	// os: it came down on a resize edge or in a caption region, and the app
	// hears nothing of it. caption: it has not moved out of the drag
	// threshold of the caption, around press.
	os, caption bool
	press       platform.Point
}

func (s *seat) bindTouch() {
	t := s.wl.GetTouch()
	s.touch.wl = t
	t.SetDownHandler(s.touchDown)
	t.SetMotionHandler(s.touchMotion)
	t.SetUpHandler(s.touchUp)
	t.SetFrameHandler(func(protocols.WlTouchFrameEvent) { s.flushTouch() })
	// All of this client's fingers, and no frame follows.
	t.SetCancelHandler(func(protocols.WlTouchCancelEvent) { s.cancelTouch(nil) })
}

func (s *seat) releaseTouch() {
	s.cancelTouch(nil)
	if s.touch.wl.Version() >= 3 {
		s.touch.wl.Release()
	}
	s.touch.wl = nil
}

// touchDown starts a finger. As with a mouse, one on a resize edge starts the
// compositor's resize, and one in a HitCaption region moves the window once it
// leaves the drag threshold, maximizes it with a double tap, and otherwise is
// a CaptionClickEvent.
func (s *seat) touchDown(e protocols.WlTouchDownEvent) {
	b := s.b
	s.inputSerial(e.Serial)
	if f := s.finger(e.Id); f != nil { // its up went to a grab
		s.touchLost(f)
	}
	w := b.surfaces[e.Surface]
	if w == nil {
		return // not ours (or already destroyed)
	}
	w.endResize() // the compositor is done with the finger before
	b.lastTouch++
	pos := platform.Point{X: float32(e.X), Y: float32(e.Y)}
	f := &finger{wl: e.Id, id: b.lastTouch, w: w, serial: e.Serial, pos: pos, press: pos}
	alone := len(s.touch.fingers) == 0
	s.touch.fingers = append(s.touch.fingers, f)
	s.touch.last = f
	t := b.eventTime(e.Time)
	if w.mapped {
		if edge := w.resizeEdgeAt(pos); edge != 0 {
			f.os = true
			w.startResize(s, e.Serial, edge)
			return
		}
		if platform.HitTest(w.ctl.regions, pos) == platform.HitCaption {
			f.os = true
			switch {
			case !alone:
				w.ctl.captions.Reset() // two fingers are not two taps
			case w.ctl.captions.Tap(t, pos):
				w.SetMaximized(!w.states.maximized)
			default:
				f.caption = true
			}
			return
		}
	}
	s.touchEvent(f, platform.PointerEvent{Action: platform.PointerDown, Button: platform.ButtonPrimary, Buttons: platform.ButtonPrimary.Mask(), Time: t})
}

func (s *seat) touchMotion(e protocols.WlTouchMotionEvent) {
	f := s.finger(e.Id)
	if f == nil {
		return
	}
	f.pos = platform.Point{X: float32(e.X), Y: float32(e.Y)}
	s.touch.last = f
	if !f.os {
		s.touchEvent(f, platform.PointerEvent{Action: platform.PointerMove, Buttons: platform.ButtonPrimary.Mask(), Time: s.b.eventTime(e.Time)})
		return
	}
	dx, dy := f.pos.X-f.press.X, f.pos.Y-f.press.Y
	if f.caption && dx*dx+dy*dy >= captionDragThreshold*captionDragThreshold {
		f.caption = false
		f.w.ctl.captions.Reset() // a drag is not half of a double tap
		if f.w.toplevel != nil { // hidden meanwhile: nothing to move
			f.w.toplevel.Move(s.wl, f.serial)
		}
	}
}

func (s *seat) touchUp(e protocols.WlTouchUpEvent) {
	s.inputSerial(e.Serial)
	f := s.finger(e.Id)
	if f == nil {
		return
	}
	s.dropFinger(f)
	t := s.b.eventTime(e.Time)
	switch {
	case !f.os:
		s.touchEvent(f, platform.PointerEvent{Action: platform.PointerUp, Button: platform.ButtonPrimary, Time: t})
	case f.caption:
		s.touch.out = append(s.touch.out, windowEvent{f.w, platform.CaptionClickEvent{Pos: f.pos, Time: t}})
	default:
		f.w.endResize() // the compositor did not take the finger
	}
}

// cancelTouch ends the fingers of w (nil: of every window) for the app: the
// compositor, a drag or the window's end took them.
func (s *seat) cancelTouch(w *Window) {
	for _, f := range slices.Clone(s.touch.fingers) {
		if w == nil || f.w == w {
			s.touchLost(f)
		}
	}
	s.flushTouch()
}

func (s *seat) touchLost(f *finger) {
	s.dropFinger(f)
	if !f.os {
		s.touchEvent(f, platform.PointerEvent{Action: platform.PointerCancel, Time: s.b.Now()})
	}
}

func (s *seat) finger(wl int32) *finger {
	for _, f := range s.touch.fingers {
		if f.wl == wl {
			return f
		}
	}
	return nil
}

func (s *seat) dropFinger(f *finger) {
	s.touch.fingers = slices.DeleteFunc(s.touch.fingers, func(g *finger) bool { return g == f })
	if s.touch.last == f {
		s.touch.last = nil
	}
}

// dragFinger is the finger that a drag from w starts with, nil without one.
func (s *seat) dragFinger(w *Window) *finger {
	if f := s.touch.last; f != nil && f.w == w && !f.os {
		return f
	}
	return nil
}

func (s *seat) touchEvent(f *finger, e platform.PointerEvent) {
	e.Kind, e.ID, e.Pos, e.Mods = platform.PointerTouch, f.id, f.pos, s.ptr.mods
	s.touch.out = append(s.touch.out, windowEvent{f.w, e})
}

// flushTouch queues the events of the finished frame.
func (s *seat) flushTouch() {
	for _, e := range s.touch.out {
		if p, ok := e.ev.(platform.PointerEvent); ok {
			s.b.loop.QueuePointer(e.w, p)
		} else {
			s.b.enqueue(e.w, e.ev)
		}
	}
	s.touch.out = nil
}
