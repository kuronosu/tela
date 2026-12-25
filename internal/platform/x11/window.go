//go:build linux

package x11

import (
	"fmt"
	"image"
	"math"
	"os"
	"strings"
	"time"

	"github.com/kuronosu/tela/internal/platform/x11/internal/xgb/xproto"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/atspi"
	"github.com/kuronosu/tela/internal/platform/internal/loop"
)

// maxWindowSide is the largest X11 window side (a CARD16 that the server
// also treats as INT16 in coordinates).
const maxWindowSide = 32767

// windowEvents is the core event mask of every window. KeymapState makes
// the server send KeymapNotify (the keys down) after every FocusIn.
// PropertyChange reports _NET_WM_STATE and WM_STATE changes (windowctl.go).
const windowEvents = xproto.EventMaskExposure |
	xproto.EventMaskStructureNotify |
	xproto.EventMaskPropertyChange |
	xproto.EventMaskFocusChange |
	xproto.EventMaskKeyPress |
	xproto.EventMaskKeyRelease |
	xproto.EventMaskKeymapState

// corePointerEvents are the core pointer events a window selects when the
// server has no XInput2 2.1 (otherwise it selects the XI2 ones: a client
// gets either for a window, and XI2 brings smooth scrolling).
const corePointerEvents = xproto.EventMaskButtonPress |
	xproto.EventMaskButtonRelease |
	xproto.EventMaskPointerMotion |
	xproto.EventMaskEnterWindow |
	xproto.EventMaskLeaveWindow

// Window is an X11 top-level window. All methods run on the UI thread.
type Window struct {
	// WindowState holds the delivered metrics, closed, the frame requests
	// and the iconified veto (SetHidden), and provides Metrics and
	// RequestFrame.
	loop.WindowState

	b  *Backend
	id xproto.Window
	// saved ends its unsaved changes, nil while it has none (unsaved.go).
	saved func()
	// depth is the window's depth: the root visual's, or 32 for the ARGB
	// visual of a transparent window, whose input mask is input and
	// which has argb (transparent.go).
	depth byte
	argb  bool
	input platform.InputMask
	// handles are the resize handles in the input shape (window pixels),
	// backdrop the one asked for and blurred whether the blur region
	// property is set (transparent.go).
	handles  []image.Rectangle
	backdrop platform.Backdrop
	blurred  bool
	// acc is the window's side of the AT-SPI bridge (access.go).
	acc  *atspi.Window
	gc   xproto.Gcontext
	opts platform.WindowOptions

	// mapped: MapWindow was sent (at the first Present, or when shown
	// again) and not undone by hiding: the window manager manages the
	// window. osUnmapped: the server reports it unmapped (iconified by
	// the window manager, or hidden).
	mapped     bool
	osUnmapped bool
	visible    bool // not hidden by SetVisible or WindowOptions.Hidden

	osSize image.Point // latest physical size from the server

	// Retained copy of the window content in the server's pixel layout
	// (BGRX, stride 4*pixSize.X), used to answer Expose.
	pix     []byte
	pixSize image.Point
	expose  image.Rectangle // Expose rectangles accumulated until Count == 0
	// dmabuf is the window's side of presenting dmabufs (dmabuf.go): while
	// its front buffer holds the frame there is no retained copy.
	dmabuf dmabufState

	// Pointer state.
	inside       bool
	leavePending bool // the pointer left while a button was held (see LeaveNotify)
	focused      bool
	extra        platform.Buttons // held buttons the core state mask lacks (back, forward)
	lastPos      platform.Point
	cursor       platform.Cursor // the app's (SetCursor)
	shown        platform.Cursor // the server's: the app's, or a resize cursor

	// Window control (windowctl.go).
	parent      *Window       // WindowOptions.Parent
	modal       bool          // WindowOptions.Modal
	parentWin   xproto.Window // the server's parent: the root, or a frame
	osState     platform.WindowState
	req         wantState
	startIconic bool // minimized while withdrawn: map it iconified
	iconicHint  bool // WM_HINTS says Iconic
	posDirty    bool // read the root position at the end of the batch
	regions     []platform.HitRegion
	edge        platform.Edge    // resize band under the pointer, or 0
	osHeld      platform.Buttons // buttons of a press sequence the OS owns
	resizeMin   platform.Size    // minimum size during a resize from our edges (startResize), or zero
	// The last primary caption press, for double clicks.
	captions platform.CaptionClicks
	// A primary caption press waiting for the drag threshold before the
	// window manager's move starts (captionPending, with the press:
	// captionPress and its logical position captionAt); captionClick
	// while it can still be a click (no other button pressed meanwhile).
	captionPending, captionClick bool
	captionPress                 ptr
	captionAt                    platform.Point

	// The fit of a position given at creation (screens.go): fitPending
	// until the first map (SetPosition cancels it), extWait while the
	// _NET_REQUEST_FRAME_EXTENTS sent at extSent is unanswered, ext the
	// answer, mapWaiting while the first map waits for it (extStop stops
	// the timeout).
	fitPending, extWait, mapWaiting bool
	extSent                         time.Duration
	ext                             frameExtents
	extStop                         func()

	// Drag and drop (dnd.go, dragsource.go): the target-side state, and
	// the buttons of the app's press sequence (delivered presses not
	// yet released), which StartDrag needs.
	dnd         windowDnD
	pressed     platform.Buttons
	pressDevice uint16 // the XInput2 master pointer of the latest press, 0 for core

	// Text input (ime.go): the app's state, a restart (SetTextInput(nil))
	// and a reset requested in this loop iteration, the input context,
	// and whether an IME session was reported.
	textInput *platform.TextInputState
	tiRestart bool
	tiReset   bool
	ic        *xic
	icFailed  bool // the server refused or ignored its CREATE_IC: no input method
	imeActive bool
}

var _ platform.Window = (*Window)(nil)

// NewWindow creates an unmapped window; it is mapped at its first Present
// (or, for a Hidden window, at its first Present after SetVisible(true)).
// Its first event is a ConfigureEvent with the requested size (an unmapped
// window has the size it was created with); the window manager's decision
// arrives as a later ConfigureEvent once the window is mapped. A frameless
// window then gets a WindowStateEvent with ClientSideDecorations. A
// Parent must be an open window of this backend.
func (b *Backend) NewWindow(opts platform.WindowOptions) (platform.Window, error) {
	// Window managers draw no window buttons over a client: a
	// TitleBarOverlay window is a Frameless one (ADR-225).
	opts = opts.Resolve().OverlayAsFrameless()
	if b.closed {
		return nil, errClosed
	}
	parent := b.parentOf(opts)
	size := clampPhysical(platform.PhysicalSize(opts.Size, b.scale))
	id, err := xproto.NewWindowId(b.conn)
	if err != nil {
		return nil, fmt.Errorf("x11: allocating a window id: %w", err)
	}
	gc, err := xproto.NewGcontextId(b.conn)
	if err != nil {
		return nil, fmt.Errorf("x11: allocating a graphics context id: %w", err)
	}
	// Background None: the server never clears the window, so exposed or
	// newly grown areas keep stale pixels until Expose is answered from the
	// retained copy, instead of flashing a background color. NorthWest bit
	// gravity keeps the content in place on resize instead of discarding it.
	mask := uint32(xproto.CwBackPixmap | xproto.CwBitGravity | xproto.CwEventMask | xproto.CwCursor)
	events := uint32(windowEvents)
	if !b.xi.ok {
		events |= corePointerEvents
	}
	values := []uint32{xproto.BackPixmapNone, xproto.GravityNorthWest, events, uint32(b.cursorFor(platform.CursorDefault))}
	depth, visual := b.depth, b.visual
	argb := opts.Transparent && b.argbVisual != 0 && b.argbColormap() != 0
	if argb {
		// The ARGB visual of a transparent window (transparent.go): a
		// border pixel and a colormap of the visual, in the mask's bit
		// order (BorderPixel after BackPixmap, Colormap before Cursor).
		depth, visual = 32, b.argbVisual
		mask |= xproto.CwBorderPixel | xproto.CwColormap
		values = []uint32{xproto.BackPixmapNone, 0, xproto.GravityNorthWest, events, uint32(b.argbCmap), uint32(b.cursorFor(platform.CursorDefault))}
	}
	var x, y int16
	if opts.HasPosition {
		// With StaticGravity (WM_NORMAL_HINTS) this is the content
		// area's position, which window managers read at map; the first
		// map fits it onto the monitors present and sets it again
		// (requestFit).
		x, y = clampInt16(opts.Position.X), clampInt16(opts.Position.Y)
	}
	err = xproto.CreateWindowChecked(b.conn, depth, id, b.root, x, y, uint16(size.X), uint16(size.Y), 0,
		xproto.WindowClassInputOutput, visual, mask, values).Check()
	if err != nil {
		return nil, fmt.Errorf("x11: CreateWindow: %w", err)
	}
	// GraphicsExposures off: PutImage never generates them, but the
	// default GC would make any later CopyArea send NoExpose events.
	xproto.CreateGC(b.conn, gc, xproto.Drawable(id), xproto.GcGraphicsExposures, []uint32{0})
	if b.xi.ok {
		b.sendRequest(xiSelectEventsRequest(b.xi.opcode, id, xiAllMasterDevices, b.xi.events))
	}

	w := &Window{b: b, id: id, depth: depth, gc: gc, opts: opts, osSize: size, parent: parent}
	a := b.atoms
	b.setProperty(id, a.wmProtocols, xproto.AtomAtom, 32, card32s(uint32(a.wmDeleteWindow), uint32(a.netWMPing)))
	b.setProperty(id, xproto.AtomWmClass, xproto.AtomString, 8, wmClass(opts.AppID, platform.DefaultAppID()))
	b.setProperty(id, xproto.AtomWmHints, xproto.AtomWmHints, 32, wmHints(false))
	b.setProperty(id, a.xdndAware, xproto.AtomAtom, 32, card32s(xdndVersion))
	w.initCtl(opts)
	if opts.Transparent {
		w.initTransparent(argb)
	}
	// _NET_WM_PING requires _NET_WM_PID and WM_CLIENT_MACHINE (EWMH).
	b.setProperty(id, a.netWMPID, xproto.AtomCardinal, 32, card32s(uint32(os.Getpid())))
	if host, err := os.Hostname(); err == nil {
		b.setProperty(id, xproto.AtomWmClientMachine, xproto.AtomString, 8, []byte(host))
	}
	w.setTitle(opts.Title)
	w.updateNormalHints()
	// A position from an earlier run may be on a monitor that is gone.
	w.requestFit()

	b.windows[id] = w
	b.loop.Add(w)
	w.acc = b.accessBridge().NewWindow(w, opts.Title)
	b.queueConfigure(w)
	b.loop.UpdateState(w, w.osState) // frameless: client-side decorations
	w.updateHidden()
	return w, nil
}

// clampInt16 keeps a coordinate inside the core protocol's INT16.
func clampInt16(v int) int16 { return int16(min(max(v, math.MinInt16), math.MaxInt16)) }

// clampPhysical keeps a physical size inside what X11 accepts.
func clampPhysical(p image.Point) image.Point {
	p.X = min(max(p.X, 1), maxWindowSide)
	p.Y = min(max(p.Y, 1), maxWindowSide)
	return p
}

// osMetrics returns the metrics for the latest server size at the current
// scale.
func (w *Window) osMetrics() platform.Metrics {
	return platform.Metrics{Size: platform.LogicalSize(w.osSize, w.b.scale), Scale: w.b.scale}
}

// Metrics and RequestFrame come from loop.WindowState. Frames requested
// while the window is iconified (SetHidden) stay pending until it is mapped
// again, like frame callbacks of a hidden Wayland surface.

// SetTitle sets WM_NAME and _NET_WM_NAME.
func (w *Window) SetTitle(title string) {
	if !w.Closed() {
		w.setTitle(title)
		if w.acc != nil {
			w.acc.SetTitle(title)
		}
	}
}

func (w *Window) setTitle(title string) {
	title = strings.ToValidUTF8(title, "�")
	w.b.setProperty(w.id, w.b.atoms.netWMName, w.b.atoms.utf8String, 8, []byte(title))
	w.b.setProperty(w.id, xproto.AtomWmName, xproto.AtomString, 8, latin1(title))
}

// SetCursor sets the cursor shown over the window (except over the resize
// band of a frameless window, where the resize cursor shows).
func (w *Window) SetCursor(c platform.Cursor) {
	if !c.Valid() {
		panic(fmt.Sprintf("x11: SetCursor(%d): invalid cursor; use one of the platform.Cursor constants", c))
	}
	if w.Closed() {
		return
	}
	w.cursor = c
	w.applyCursor()
}

// SetSize asks the window manager to resize the window to size (logical
// pixels, clamped to the size limits). The outcome arrives as a
// ConfigureEvent.
func (w *Window) SetSize(size platform.Size) {
	platform.CheckSize("SetSize size", size)
	if w.Closed() {
		return
	}
	w.endResize() // the app's size, not the user's
	w.opts.Size = w.opts.ClampSize(size)
	p := clampPhysical(platform.PhysicalSize(w.opts.Size, w.b.scale))
	if w.opts.FixedSize {
		// The hints must allow the new size before the request, or the
		// window manager rejects it.
		w.updateNormalHints()
	}
	w.b.srv.configure(w.id, xproto.ConfigWindowWidth|xproto.ConfigWindowHeight, []uint32{uint32(p.X), uint32(p.Y)})
}

// updateNormalHints writes WM_NORMAL_HINTS from the options (size limits;
// the minimum of the resize in progress, if any) and the wanted position at
// the current scale.
func (w *Window) updateNormalHints() {
	s := w.b.scale
	minSize := w.opts.MinSize
	if w.resizeMin != (platform.Size{}) {
		minSize = w.resizeMin
	}
	h := normalHints{
		size:   clampPhysical(platform.PhysicalSize(w.opts.Size, s)),
		min:    platform.PhysicalSize(minSize, s),
		max:    platform.PhysicalSize(w.opts.MaxSize, s),
		fixed:  w.opts.FixedSize,
		pos:    w.req.pos,
		hasPos: w.req.hasPos,
	}
	// The minimum wins where the maximum is below it (platform.ClampSize).
	if h.max.X > 0 {
		h.max.X = min(max(h.max.X, h.min.X), maxWindowSide)
	}
	if h.max.Y > 0 {
		h.max.Y = min(max(h.max.Y, h.min.Y), maxWindowSide)
	}
	w.b.setProperty(w.id, xproto.AtomWmNormalHints, xproto.AtomWmSizeHints, 32, sizeHints(h))
}

// Close destroys the window, after its child windows (in creation order).
// Queued events for them are dropped.
func (w *Window) Close() {
	if w.Closed() {
		return
	}
	w.closeChildren()
	b := w.b
	w.UnlockPointer()
	b.dragWindowClosed(w)
	b.endSessions(w)
	b.imeWindowClosed(w)
	b.loop.Remove(w) // marks it closed and drops its queued events
	if w.saved != nil {
		w.saved()
	}
	if w.acc != nil {
		w.acc.Close()
	}
	b.kbd.dropWindow(w)
	b.cancelTouch(w) // nothing is delivered: w is closed
	delete(b.windows, w.id)
	w.releaseDmabuf() // pixmaps are not freed with the window
	w.destroy()
}

// destroy frees the window's server resources.
func (w *Window) destroy() {
	w.pix = nil
	w.b.srv.destroy(w.id, w.gc)
}

// Present stores the damaged pixels of fb in the retained copy and sends
// them to the server; see platform.Window.
func (w *Window) Present(fb *image.RGBA, damage []image.Rectangle) error {
	if w.Closed() {
		return nil
	}
	if w.Metrics().Scale == 0 {
		panic("x11: Present called before the window's first ConfigureEvent was delivered; present from the FrameEvent that follows it")
	}
	platform.CheckFramebuffer(fb, w.Metrics())
	if w.b.lost.Load() {
		return errConnLost
	}
	size := fb.Rect.Size()
	full := w.NeedsFull() || w.pixSize != size
	rects := platform.ClipDamage(damage, fb.Rect, full)
	if len(rects) == 0 {
		return nil // every damage rectangle was clipped away: nothing changed
	}
	if full {
		w.ClearNeedsFull()
		if w.pixSize != size {
			w.pix = make([]byte, 4*size.X*size.Y)
			w.pixSize = size
		}
	}
	stride := 4 * size.X
	for _, r := range rects {
		platform.CopyRGBAToBGRA(w.pix, stride, fb, r)
	}
	w.syncInputShape(fb, rects) // a transparent window (transparent.go)
	// The retained copy holds the frame again: a dmabuf that did is no
	// longer what Expose is answered from (dmabuf.go). The copy above was
	// a full one, since a dmabuf present drops the retained copy.
	w.setFront(nil)
	if !w.mapped {
		// An unmapped window has no contents, so drawing now would be
		// lost. The Expose that follows the map paints the retained copy.
		// A hidden window keeps the frame for when it is shown.
		if w.visible {
			w.mapWindow()
		}
		return nil
	}
	for _, r := range rects {
		w.putImage(r)
	}
	if w.b.lost.Load() {
		return errConnLost
	}
	return nil
}
