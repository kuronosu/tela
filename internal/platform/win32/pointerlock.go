package win32

import (
	"image"

	"github.com/kuronosu/tela/internal/platform"
)

// The pure half of the pointer lock (pointerlock_windows.go,
// platform.PointerLockWindow): the motion of absolute mice and where the
// pointer is held. What the lock changes in the pointer events is
// pointerState's.

// vec is a position or a distance on the screen, in physical pixels: the
// absolute positions fall between them.
type vec struct{ x, y float64 }

func (a vec) sub(b vec) vec { return vec{a.x - b.x, a.y - b.y} }

func (a vec) dist2(b vec) float64 { d := a.sub(b); return d.x*d.x + d.y*d.y }

// absolutePoint converts a position of 0 to 65535 over screen to pixels.
func absolutePoint(x, y int32, screen image.Rectangle) vec {
	return vec{
		float64(screen.Min.X) + float64(x)*float64(screen.Dx())/65535,
		float64(screen.Min.Y) + float64(y)*float64(screen.Dy())/65535,
	}
}

// absoluteMotion turns the positions of an absolute mouse (a remote desktop,
// a virtual machine, a tablet) into distances.
type absoluteMotion struct {
	device uintptr
	known  bool // last is a position of device
	last   vec
	// The backend moved the pointer to warp, and no position shows it yet.
	warping bool
	warp    vec
}

// move returns the distance from the position before, zero for the first one
// of a device. After a warp, positions sent before it may still come: the
// jump is the first position nearer to the warp than to the one before, and
// counts from the warp.
func (a *absoluteMotion) move(device uintptr, p vec) vec {
	if !a.known || a.device != device {
		*a = absoluteMotion{device: device, known: true, last: p}
		return vec{}
	}
	from := a.last
	if a.warping && p.dist2(a.warp) < p.dist2(a.last) {
		from, a.warping = a.warp, false
	}
	a.last = p
	return p.sub(from)
}

func (a *absoluteMotion) warped(to vec) { a.warping, a.warp = true, to }

// nearEdge reports whether p is out of the middle half of area, where a remote
// pointer goes back to the center.
func nearEdge(p vec, area image.Rectangle) bool {
	mx, my := float64(area.Dx())/4, float64(area.Dy())/4
	return p.x < float64(area.Min.X)+mx || p.x > float64(area.Max.X)-mx ||
		p.y < float64(area.Min.Y)+my || p.y > float64(area.Max.Y)-my
}

// holdRect returns the rectangle (screen pixels) that the pointer is confined
// to during a lock, empty when there is none. It is always over the window,
// because Windows gives the presses and the wheel to the window under the
// pointer.
//
//   - It is the pixel where the pointer is, at from, if the app has it there
//     (over); else, as when a key asked for the lock, the center of visible, the
//     part of the app's area on its monitor.
//   - In a remote session it is all of visible: the pointer that moves is the
//     client's, and it must have room between two warps.
func holdRect(from image.Point, over bool, visible image.Rectangle, remote bool) image.Rectangle {
	if visible.Empty() || remote {
		return visible
	}
	if !over {
		from = visible.Min.Add(visible.Size().Div(2))
	}
	return image.Rectangle{Min: from, Max: from.Add(image.Pt(1, 1))}
}

// clipIsOurs reports whether the pointer's confinement cur is what is left of
// ours. Another program may have set its own by the time a lock ends, as a
// game that takes the focus does.
func clipIsOurs(cur, ours image.Rectangle) bool {
	return !ours.Empty() && cur.In(ours)
}

// movesHold reports whether after a message the pointer has to be held again:
// the window changed, or Windows dropped the confinement.
func movesHold(msg uint32, wparam uintptr) bool {
	switch msg {
	case wmMove, wmSize, wmDPIChanged, wmDisplayChange:
		return true
	case wmActivate:
		return loword(wparam) != 0 // not WA_INACTIVE
	}
	return false
}

// endsLock reports whether a message ends the lock: the window goes, or
// Windows starts a modal loop, whose menu or frame needs the pointer. Losing
// the focus ends it too (setFocused).
func endsLock(msg uint32, wparam uintptr) bool {
	switch msg {
	case wmEnterMenuLoop, wmEnterSizeMove, wmCancelMode, wmDestroy:
		return true
	case wmEnable, wmShowWindow:
		return wparam == 0 // disabled, hidden
	case wmSize:
		return wparam == sizeMinimized
	}
	return false
}

// lock makes every event come from pos until unlock, with no enter, leave nor
// move but motion's. The app still believes the pointer where it was.
func (p *pointerState) lock(pos platform.Point) {
	p.locked, p.pos = true, pos
	p.leavePending = false // the window asks again after the lock
}

func (p *pointerState) unlock() { p.locked = false }

// motion reports how far a locked mouse moved.
func (p *pointerState) motion(d platform.Point, emit func(platform.PointerEvent)) {
	if p.locked && d != (platform.Point{}) {
		emit(platform.PointerEvent{Action: platform.PointerMove, Pos: p.pos, Motion: d, Buttons: p.held})
	}
}
