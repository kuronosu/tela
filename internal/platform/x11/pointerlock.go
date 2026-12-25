//go:build linux

package x11

import (
	"cmp"
	"math"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/x11/internal/xgb/xproto"
)

// The pointer lock (platform.PointerLockWindow, ADR-404). X11 has none: as SDL
// and GLFW do, the pointer is grabbed with an invisible cursor and put back in
// the middle of the window whenever it goes far from it, so that it never
// reaches an edge, and at the end where it was. The server drops the grab and
// the selection of the raw events if the client dies.
//
//   - With XInput2 the grab is XIGrabDevice's, not the core one: under a core
//     grab there are only core events, without smooth scrolling, and the server
//     refuses it while the press that asked for the lock holds its implicit XI2
//     grab. The motion comes from XI_RawMotion, which has no acceleration and
//     goes on at the edges. XI2 grabs do not confine the pointer; what it does
//     outside the window is the grab's too.
//   - Without it, a core grab confined to the window, and the distances between
//     the positions of MotionNotify, accelerated.
//   - Xwayland asks the compositor for a real lock when a client warps a hidden
//     pointer, and moves the pointer by its last warp at the end: the cursor is
//     hidden before the first warp, and the last one comes before the ungrab.
//   - The positions that the server sent before the grab, or during it once the
//     lock ended, must not move anything. A message to the window itself marks
//     them (fence): the events that come before it are older.
//   - Another client cannot take the grab, but the server can end it; the first
//     enter or leave, which the grab does not select, tells.

const (
	xiOpGrabDevice = 51
	xiRawMotion    = 17
	xiModeAbsolute = 1
)

var _ platform.PointerLockWindow = (*Window)(nil)

// pointerLock is the lock of the pointer, or the last one while events of its
// time may still come.
type pointerLock struct {
	w      *Window
	on     bool
	device uint16 // the XInput2 master pointer, 0 with a core grab
	// atX and atY are where the pointer was, in the window's physical pixels.
	atX, atY int
	// held and mods are those of the latest event: raw ones have none.
	held platform.Buttons
	mods platform.Modifiers
	// center is where the pointer was warped to, warping while the event of
	// that warp has not come, and last the last position (core grab).
	centerX, centerY float64
	lastX, lastY     float64
	warping          bool
	// fence numbers the latest message sent, and passed the latest received.
	fence, passed uint32
	// missed are the enters and leaves from before the grab, for its end.
	missed []func()
}

// stale reports whether the events that come now are from before the latest
// change of the lock.
func (l *pointerLock) stale() bool { return l.fence != l.passed }

// has reports whether the pointer events of w are a locked pointer's.
func (l *pointerLock) has(w *Window) bool { return l.w == w && (l.on || l.stale()) }

// LockPointer: see platform.PointerLockWindow.
func (w *Window) LockPointer() {
	b := w.b
	if w.Closed() || b.lock.on && b.lock.w == w {
		return
	}
	locked := b.lockPointer(w)
	b.enqueue(w, platform.PointerLockEvent{Locked: locked, Time: b.Now()})
}

func (b *Backend) lockPointer(w *Window) bool {
	if !w.focused || !w.mapped || w.osUnmapped || b.lock.on || b.dragGrabbed() || w.osHeld != 0 {
		return false
	}
	at, ok := b.xs.queryPointer(w.id)
	if !ok {
		return false // on another screen
	}
	var device uint16
	if b.xi.ok {
		device = cmp.Or(w.pressDevice, corePointerDevice)
	}
	if !b.xs.lockPointer(w.id, device) {
		return false
	}
	for _, d := range b.xi.devices {
		d.pos[0].valid, d.pos[1].valid = false, false
	}
	b.lock = pointerLock{w: w, on: true, device: device, atX: int(at.winX), atY: int(at.winY),
		held: buttonsFromState(at.mask) | w.extra, mods: b.kbd.mods(uint32(at.mask)),
		fence: b.lock.fence, passed: b.lock.passed}
	w.lastPos = w.posf(float64(at.winX), float64(at.winY))
	b.centerPointer()
	b.lock.lastX, b.lock.lastY = b.lock.centerX, b.lock.centerY
	b.lock.warping = false // its event comes before the fence
	b.sendFence()
	return true
}

// UnlockPointer: see platform.PointerLockWindow.
func (w *Window) UnlockPointer() {
	l := &w.b.lock
	if !l.on || l.w != w {
		return
	}
	l.on = false
	w.b.xs.warpPointer(w.id, l.atX, l.atY)
	w.b.xs.unlockPointer(l.device)
	w.b.sendFence()
	for _, f := range l.missed {
		f()
	}
	l.missed = nil
}

// endLock ends the lock of w, if it has it, and tells the app.
func (b *Backend) endLock(w *Window) {
	if b.lock.on && b.lock.w == w {
		// Before what UnlockPointer replays.
		b.enqueue(w, platform.PointerLockEvent{Time: b.Now()})
		w.UnlockPointer()
	}
}

// sendFence sends the message that tells the older events from the newer ones.
func (b *Backend) sendFence() {
	l := &b.lock
	l.fence++
	ev := xproto.ClientMessageEvent{Format: 32, Window: l.w.id, Type: b.atoms.telaFence,
		Data: xproto.ClientMessageDataUnionData32New([]uint32{l.fence, 0, 0, 0, 0})}
	b.xs.sendEvent(l.w.id, 0, ev.Bytes())
}

// centerPointer warps the pointer to the middle of the window.
func (b *Backend) centerPointer() {
	l := &b.lock
	x, y := l.w.osSize.X/2, l.w.osSize.Y/2
	l.centerX, l.centerY, l.warping = float64(x), float64(y), true
	b.xs.warpPointer(l.w.id, x, y)
}

// lockedMotion takes a position of the locked pointer: it says when to warp it
// and, with a core grab, how far it moved.
func (b *Backend) lockedMotion(p ptr) {
	l := &b.lock
	if !l.on || l.stale() {
		return
	}
	l.held, l.mods = p.held, p.mods
	dx, dy := p.x-l.lastX, p.y-l.lastY
	l.lastX, l.lastY = p.x, p.y
	if l.warping && p.x == l.centerX && p.y == l.centerY {
		l.warping = false // the warp itself
		return
	}
	if l.device == 0 {
		b.lockMoved(dx/b.scale, dy/b.scale)
	}
	size := l.w.osSize
	if !l.warping && (math.Abs(p.x-l.centerX) > float64(size.X)/4 || math.Abs(p.y-l.centerY) > float64(size.Y)/4) {
		b.centerPointer()
	}
}

// lockMoved queues a motion of the locked pointer.
func (b *Backend) lockMoved(dx, dy float64) {
	l := &b.lock
	if dx == 0 && dy == 0 {
		return
	}
	if b.kbd.lookupKnown {
		l.mods = b.kbd.mods(b.kbd.lookupMods)
	}
	b.pointer(l.w, platform.PointerEvent{
		Action:  platform.PointerMove,
		Pos:     l.w.lastPos,
		Motion:  platform.Point{X: float32(dx), Y: float32(dy)},
		Buttons: l.held,
		Mods:    l.mods,
	})
}

// lockedCrossing takes an enter or a leave of w under the lock, which deliver
// delivers, and reports whether it did.
func (b *Backend) lockedCrossing(w *Window, deliver func()) bool {
	l := &b.lock
	if !l.on || l.w != w {
		return false
	}
	if !l.stale() {
		b.endLock(w) // the grab is gone
		return false
	}
	l.missed = append(l.missed, deliver)
	return true
}

// posAxis is the x or the y valuator of a device.
type posAxis struct {
	// absolute: its values are positions (a tablet, the mouse of a virtual
	// machine), in a range of span units over the screen; else distances.
	absolute bool
	span     float64
	value    float64 // the last raw position, if valid
	valid    bool
}

// moved returns the distance that a raw value of the axis tells. Those of an
// absolute one are in logical pixels, of a screen of size physical ones.
func (a *posAxis) moved(v, size, scale float64) float64 {
	if !a.absolute {
		return v
	}
	d := v - a.value
	if !a.valid {
		d = 0
	}
	a.value, a.valid = v, true
	if a.span > 0 {
		d *= size / a.span
	}
	return d / scale
}

// xiRawEvent handles an XI_RawMotion (xXIRawEvent in XI2proto.h): the mask of
// the valuators at 32, their values, then the same without acceleration.
func (b *Backend) xiRawEvent(raw []byte) {
	l := &b.lock
	if !l.on || le.Uint16(raw[10:]) != l.device {
		return
	}
	mask := 32
	values := mask + 4*int(le.Uint16(raw[22:]))
	if values > len(raw) || values == mask {
		return
	}
	n := 0
	for i := range 8 * (values - mask) {
		if raw[mask+i/8]&(1<<(i%8)) != 0 {
			n++
		}
	}
	if values+16*n > len(raw) {
		return
	}
	d := b.xi.device(le.Uint16(raw[20:]))
	size := [2]float64{1, 1}
	if b.screen != nil {
		size = [2]float64{float64(b.screen.WidthInPixels), float64(b.screen.HeightInPixels)}
	}
	var delta [2]float64
	off := values + 8*n
	for i := range delta { // valuators 0 and 1 are x and y
		if raw[mask]&(1<<i) != 0 {
			delta[i] = d.pos[i].moved(fp3232(raw[off:]), size[i], b.scale)
			off += 8
		}
	}
	b.lockMoved(delta[0], delta[1])
}

// --- connServer ---

// xiGrabDeviceRequest encodes an XIGrabDevice of win with the events in mask,
// asynchronous and with owner_events false.
func xiGrabDeviceRequest(opcode byte, win xproto.Window, cursor xproto.Cursor, device uint16, mask uint32) []byte {
	req := newRequest(opcode, xiOpGrabDevice, 28)
	le.PutUint32(req[4:], uint32(win))
	le.PutUint32(req[8:], xproto.TimeCurrentTime)
	le.PutUint32(req[12:], uint32(cursor))
	le.PutUint16(req[16:], device)
	req[18], req[19] = xproto.GrabModeAsync, xproto.GrabModeAsync
	le.PutUint16(req[22:], 1) // mask_len
	le.PutUint32(req[24:], mask)
	return req
}

func (s connServer) lockPointer(win xproto.Window, device uint16) bool {
	b := s.b
	none := b.cursorFor(platform.CursorNone)
	if device == 0 {
		r, err := xproto.GrabPointer(b.conn, false, win, dragPointerEvents, xproto.GrabModeAsync, xproto.GrabModeAsync,
			win, none, xproto.TimeCurrentTime).Reply()
		return err == nil && r != nil && r.Status == xproto.GrabStatusSuccess
	}
	r, err := b.roundTrip(xiGrabDeviceRequest(b.xi.opcode, win, none, device, b.xi.events&^(1<<xiEnter|1<<xiLeave)), 32)
	if err != nil || r[8] != xproto.GrabStatusSuccess {
		return false
	}
	b.sendRequest(xiSelectEventsRequest(b.xi.opcode, b.root, xiAllMasterDevices, 1<<xiRawMotion))
	return true
}

func (s connServer) unlockPointer(device uint16) {
	s.b.srv.ungrabPointer(device)
	if device != 0 {
		s.b.sendRequest(xiSelectEventsRequest(s.b.xi.opcode, s.b.root, xiAllMasterDevices, 0))
	}
}

func (s connServer) warpPointer(win xproto.Window, x, y int) {
	xproto.WarpPointer(s.b.conn, 0, win, 0, 0, 0, 0, clampInt16(x), clampInt16(y))
}
