//go:build linux

package wayland

import (
	"fmt"
	"image"
	"slices"
	"time"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/atspi"
	"github.com/kuronosu/tela/internal/platform/internal/loop"
	"github.com/kuronosu/tela/internal/platform/wayland/protocols"
)

// maxDamageRects bounds the damage_buffer requests of one Present; beyond
// it the damage is sent as its bounding box.
const maxDamageRects = 32

// frameInterval paces frame requests that cannot wait for a frame callback
// (see paceFrame), and defines "has not drawn recently": a request made more
// than one interval after the previous FrameEvent is delivered on the next
// loop iteration. 60 Hz, like the X11 and headless backends.
const frameInterval = time.Second / 60

// Window is a Wayland toplevel: wl_surface + xdg_surface + xdg_toplevel.
// Its methods must be called on the UI thread.
type Window struct {
	// WindowState holds the delivered metrics, closed, the frame requests
	// and the frame callback gate (VsyncRequested / VsyncDone), and
	// provides Metrics and RequestFrame.
	loop.WindowState

	b    *Backend
	opts platform.WindowOptions

	// The wl_surface lives as long as the window; the role objects
	// (xdg_surface, xdg_toplevel and the decoration) are nil while the
	// window is hidden (ctl.unmapped) and new ones are made to show it
	// again (createRole, destroyRole).
	surface    *protocols.WlSurface
	xdgSurface *protocols.XdgSurface
	toplevel   *protocols.XdgToplevel
	decoration *protocols.ZxdgToplevelDecorationV1

	cursor platform.Cursor
	title  string // the latest title, sent to the new toplevel when a hidden window is shown
	// acc is the window's side of the AT-SPI bridge (access.go).
	acc *atspi.Window

	// ctl is the window control state (windowctl.go): requests,
	// visibility, decorations, hit regions, icon, parent, session.
	ctl windowCtl

	// Configure state. xdg_toplevel.configure is latched in pendingW/H and
	// pendingStates and applied by the xdg_surface.configure that ends
	// the sequence.
	pendingW, pendingH int32
	pendingStates      toplevelStates
	states             toplevelStates
	configured         bool // the first xdg_surface.configure arrived
	sizes              sizeChoice

	// Focus: the xdg_toplevel activated state and the number of seats
	// whose keyboard focus is on the window; focused is what the app was
	// told (see updateFocus).
	activated bool
	kbdFocus  int
	focused   bool

	// Scale: see scaleFor.
	fractionalScale uint32 // wp_fractional_scale_v1.preferred_scale (120ths); 0 = not received
	preferredScale  int32  // wl_surface.preferred_buffer_scale; 0 = not received
	outputs         []*output
	scale           float64

	// Fractional scaling (Backend.fractional; nil otherwise): the surface's
	// wp_fractional_scale_v1 and wp_viewport. With them every scale,
	// integer or not, is applied the same way: the buffer is
	// PhysicalSize(logical, scale) pixels, set_buffer_scale stays 1, and the
	// viewport's destination is the logical size, so the compositor maps
	// the buffer onto the logical surface. destination is the committed
	// destination (zero before the first buffer).
	fractional  *protocols.WpFractionalScaleV1
	viewport    *protocols.WpViewport
	destination image.Point

	// announced is the metrics of the latest queued ConfigureEvent (the
	// latest delivered one is Metrics).
	announced platform.Metrics

	// Pending acknowledgement: the serial of the latest configure not yet
	// acked, and the logical size the next buffer must have to ack it.
	// xdg_surface.ack_configure is sent right before the commit of the
	// first buffer of that size (the Present following the ConfigureEvent),
	// so the compositor never sees an ack followed by a buffer of the old
	// size.
	ackPending bool
	ackSerial  uint32
	ackSize    image.Point

	chain       swapchain
	bufferScale int32       // scale committed with set_buffer_scale (protocol default 1)
	surfaceSize image.Point // logical size of the committed buffer, for wl_surface.damage
	mapped      bool        // a buffer was committed

	// Text input (textinput.go): the app's latest state (a clone), whether
	// a nil state came since the last sync (restart the session) or a
	// reset was asked, and the number of seats with an enabled text input
	// on the window (the IME session is active while it is non-zero).
	textInput   *platform.TextInputState
	tiRestart   bool
	tiReset     bool
	imeSessions int

	// dropping is the drag session whose DragDrop the app is handling
	// (dnd.go): SetDropEffect sets its final effect.
	dropping *dndSession

	// export is the toplevel's xdg-foreign export, the parent of portal
	// dialogs (foreign.go).
	export exportState

	// callbacks counts the frame callbacks given up on (voidCallback): a
	// callback requested before is ignored when it fires late.
	callbacks uint64

	// input is the input region of a transparent window (transparent.go).
	input inputState

	// dmabuf is the window's side of presenting dmabufs (dmabuf.go).
	dmabuf dmabufState

	// lock is the lock of the pointer, nil without one (pointerlock.go).
	lock *pointerLock

	// saved ends its unsaved changes, nil while it has none (unsaved.go).
	saved func()
}

var _ platform.Window = (*Window)(nil)

// NewWindow creates a toplevel. Its first event, a ConfigureEvent with the
// size the compositor granted, follows the compositor's initial configure;
// it is mapped (shown) by its first Present.
func (b *Backend) NewWindow(opts platform.WindowOptions) (platform.Window, error) {
	// Wayland compositors draw no window buttons over a client: a
	// TitleBarOverlay window is a Frameless one (ADR-225).
	opts = opts.Resolve().OverlayAsFrameless()
	if b.released {
		return nil, fmt.Errorf("wayland: NewWindow called after Run returned; the backend's connection is closed")
	}
	if err := b.conn.Err(); err != nil {
		return nil, err
	}
	parent := b.checkParent(opts.Parent)
	w := &Window{b: b, opts: opts, bufferScale: 1, title: opts.Title}
	w.input.backdrop = opts.Backdrop // a transparent window's blur (transparent.go)
	size := logicalPoint(opts.Size)
	w.sizes = sizeChoice{
		current:   size,
		stateless: size,
		min:       ceilPoint(opts.MinSize),
		max:       floorPoint(opts.MaxSize),
		fixed:     opts.FixedSize,
	}
	w.ctl.parent = parent
	w.ctl.hidden = opts.Hidden
	w.ctl.wantMax, w.ctl.wantFull = opts.Maximized, opts.Fullscreen
	w.scale = 1
	if b.canScale() {
		w.scale = float64(b.maxOutputScale())
	}

	w.surface = b.compositor.CreateSurface()
	w.surface.SetEnterHandler(w.onSurfaceEnter)
	w.surface.SetLeaveHandler(w.onSurfaceLeave)
	w.surface.SetPreferredBufferScaleHandler(func(e protocols.WlSurfacePreferredBufferScaleEvent) {
		w.preferredScale = max(1, e.Factor)
		w.updateScale()
	})
	if b.fractional() {
		// Both objects exist from the start: the compositor may send
		// preferred_scale at once (before the first configure, which then
		// carries it), and the viewport's destination must be set before
		// the first buffer is committed, or the surface would be the
		// buffer's physical size for that frame.
		w.viewport = b.viewporter.GetViewport(w.surface)
		w.fractional = b.fractionalScale.GetFractionalScale(w.surface)
		w.fractional.SetPreferredScaleHandler(func(e protocols.WpFractionalScaleV1PreferredScaleEvent) {
			if e.Scale == 0 {
				return // invalid; keep the scale in use
			}
			w.fractionalScale = e.Scale
			w.updateScale()
		})
	}
	// The role objects and the toplevel's attributes, then session
	// restore, which must be asked before the initial commit.
	w.createRole()
	w.joinSession(opts.RestoreToken)
	// The initial commit, without a buffer, asks for the first configure.
	// A Hidden window makes it too: it gets its ConfigureEvent, and is
	// mapped by its first Present after SetVisible(true).
	w.surface.Commit()

	b.loop.Add(w)
	b.surfaces[w.surface] = w
	w.acc = b.accessBridge().NewWindow(w, opts.Title)
	w.SetHidden(opts.Hidden)
	b.idle.windows()
	return w, nil
}

// createRole gives the wl_surface the xdg_toplevel role: a new xdg_surface
// and xdg_toplevel, the objects that hang off the toplevel (decoration,
// dialog), and the toplevel's attributes (sendToplevelState). It runs at
// creation and when a hidden window is shown again (hiding destroyed the
// previous objects, see unmap); the caller adds the toplevel to the
// session and makes the initial commit. Events still in flight for
// destroyed objects are dropped by the wire layer, so the handlers bound
// here see only the new objects' events.
func (w *Window) createRole() {
	b := w.b
	w.pendingW, w.pendingH, w.pendingStates = 0, 0, toplevelStates{}
	w.ctl.pendingDeco = 0
	w.xdgSurface = b.wm.GetXdgSurface(w.surface)
	w.xdgSurface.SetConfigureHandler(w.onConfigure)
	w.toplevel = w.xdgSurface.GetToplevel()
	w.toplevel.SetConfigureHandler(func(e protocols.XdgToplevelConfigureEvent) {
		w.pendingW, w.pendingH = e.Width, e.Height
		w.pendingStates = decodeStates(e.States)
		if b.hyprland {
			w.pendingStates = w.pendingStates.untold(w.maximizedByAsking(image.Pt(int(e.Width), int(e.Height)), w.pendingStates.resizing))
		}
	})
	w.toplevel.SetCloseHandler(func(protocols.XdgToplevelCloseEvent) {
		// A close before the first configure would be the window's first
		// event; the contract says that is a ConfigureEvent, so drop it.
		if w.configured {
			b.enqueue(w, platform.CloseRequestedEvent{})
		}
	})

	w.ctl.decorated = b.decoration != nil
	if b.decoration != nil {
		// Server-side decorations, or client-side ones for a frameless
		// window (winit's set_decorations(false)): without the request a
		// tiling compositor such as sway keeps drawing its title bar. The
		// compositor may choose otherwise; its configure reports the mode
		// (windowctl.go). The surface has no buffer committed here, as the
		// protocol requires (hiding committed a null one).
		w.decoration = b.decoration.GetToplevelDecoration(w.toplevel)
		w.decoration.SetConfigureHandler(func(e protocols.ZxdgToplevelDecorationV1ConfigureEvent) {
			w.ctl.pendingDeco = e.Mode
		})
	}
	if w.opts.Modal && b.dialogManager != nil {
		w.ctl.dialog = b.dialogManager.GetXdgDialog(w.toplevel)
	}
	w.sendToplevelState()
}

// destroyRole destroys the role objects in the order the protocols
// require: the decoration before its toplevel
// (zxdg_toplevel_decoration_v1.orphaned), the dialog and session objects
// (releaseCtl), the toplevel before its xdg_surface
// (xdg_surface.defunct_role_object). The wl_surface keeps its role
// (wl_surface: a role is permanent, and giving it again is allowed) and
// its own state: viewport, fractional scale, buffer scale, text input.
// Nothing happens if the objects are already gone (a hidden window).
func (w *Window) destroyRole() {
	if w.toplevel == nil {
		return
	}
	w.unexport() // the handle names this toplevel
	if w.decoration != nil {
		w.decoration.Destroy()
		w.decoration = nil
	}
	w.releaseCtl()
	w.toplevel.Destroy()
	w.toplevel = nil
	w.sizes.floor = image.Point{} // a resize ends with its toplevel
	w.xdgSurface.Destroy()
	w.xdgSurface = nil
}

// appID is the window's xdg_toplevel app_id.
func (w *Window) appID() string {
	if w.opts.AppID != "" {
		return w.opts.AppID
	}
	return w.b.appID
}

// applySizeHints sends min/max size (double-buffered: applied by the next
// commit). FixedSize pins both to the current size.
func (w *Window) applySizeHints() {
	min, max := w.sizes.hints()
	w.toplevel.SetMinSize(int32(min.X), int32(min.Y))
	w.toplevel.SetMaxSize(int32(max.X), int32(max.Y))
}

// onConfigure ends a configure sequence: it applies the latched toplevel
// state and decides what the app must be told.
func (w *Window) onConfigure(e protocols.XdgSurfaceConfigureEvent) {
	if w.Closed() {
		return
	}
	st := w.pendingStates
	if w.ctl.pendingDeco != 0 {
		w.ctl.decoMode = w.ctl.pendingDeco
	}
	size := w.sizes.choose(w.pendingW, w.pendingH, st)
	// Suspended (xdg-shell 6: minimized, on a hidden workspace, occluded,
	// the screen locked): the compositor sends no frame callbacks, so
	// none is waited for, and frames pause like a hidden window's while
	// the state reports Minimized, which makes core commit the window's
	// work without frames (ADR-185, ADR-233). Resumed, a frame requested
	// meanwhile is due at once, without waiting for a callback asked for
	// before.
	was, resized := w.suspended(), w.states.resizing && !st.resizing
	w.states = st
	if w.suspended() != was {
		w.voidCallback()
	}
	if w.ctl.ask == nil || !w.ctl.ask.pending {
		w.ctl.wantMax = st.maximized
	}
	w.ctl.wantFull = st.fullscreen
	first := !w.configured
	w.configured = true
	// The configure of a window shown again resumes its frames.
	w.ctl.awaitConfigure = false
	w.syncHidden()

	target := platform.Metrics{Size: sizeOf(size), Scale: w.scale}
	// The state goes before the size it comes with (maximizing), except
	// for the first configure: nothing precedes the first ConfigureEvent.
	if !first {
		w.b.loop.UpdateState(w, w.osState())
	}
	switch {
	case first || target != w.announced:
		w.announce(target)
		w.ackPending, w.ackSerial, w.ackSize = true, e.Serial, size
	case w.ackPending:
		// An earlier configure is waiting for its frame and this one
		// asks for the same size: the frame acks the newer serial, which
		// supersedes the older one.
		w.ackSerial = e.Serial
	case !w.mapped:
		// Nothing for the app to redraw, but nothing shown either (the
		// configure of a hidden window shown again): the retained frame
		// maps it now, or else the app's next Present.
		w.ackPending, w.ackSerial, w.ackSize = true, e.Serial, size
		w.mapRetained()
		w.remapDmabuf()
	default:
		// Nothing for the app to redraw (activation, a no-op resize):
		// ack and commit now, so the compositor applies the new state
		// without waiting for the next frame.
		w.xdgSurface.AckConfigure(e.Serial)
		w.surface.Commit()
	}
	if first {
		w.b.loop.UpdateState(w, w.osState())
	}
	if resized {
		w.endResize()
	}
	w.activated = st.activated
	w.updateFocus()
}

// updateFocus reports a focus change to the app. The window is focused
// while it is activated (xdg_toplevel) or has keyboard focus
// (wl_keyboard.enter), whichever comes first: compositors send the two in
// either order, and the FocusEvent must precede the first key. It is
// unfocused once both are gone; the keyboard's leave queues the synthetic
// releases of held keys before calling this, so they precede the
// FocusEvent (ADR-050). A window that stays activated while another
// surface (a launcher, a lock screen) takes the keyboard keeps focus but
// gets its releases at once.
func (w *Window) updateFocus() {
	if w.Closed() || !w.configured {
		return // the first event must be the ConfigureEvent; onConfigure calls again
	}
	f := w.activated || w.kbdFocus > 0
	if f == w.focused {
		return
	}
	if !f {
		w.endLock()
	}
	w.focused = f
	w.b.enqueue(w, platform.FocusEvent{Focused: f})
}

// announce queues a ConfigureEvent with new metrics.
func (w *Window) announce(m platform.Metrics) {
	w.announced = m
	w.b.enqueue(w, platform.ConfigureEvent{Metrics: m})
}

func (w *Window) onSurfaceEnter(e protocols.WlSurfaceEnterEvent) {
	o := w.b.outputFor(e.Output)
	if o == nil || slices.Contains(w.outputs, o) {
		return
	}
	w.outputs = append(w.outputs, o)
	w.updateScale()
}

func (w *Window) onSurfaceLeave(e protocols.WlSurfaceLeaveEvent) {
	o := w.b.outputFor(e.Output)
	if i := slices.Index(w.outputs, o); o != nil && i >= 0 {
		w.outputs = slices.Delete(w.outputs, i, i+1)
		// Keep the scale when the surface left every output (it is
		// hidden or moving): rendering for no output helps nobody.
		if len(w.outputs) > 0 {
			w.updateScale()
		}
	}
}

// updateScale recomputes the scale and reports a change to the app once
// the window is configured. The new scale reaches the compositor with the
// first buffer rendered for it (its size, plus set_buffer_scale without a
// viewport). A scale change needs no ack: only the buffer changes, and the
// logical size the compositor configured stays. If a configure is waiting
// for its frame, the ConfigureEvent below carries the size it announced,
// and that frame acks it.
func (w *Window) updateScale() {
	if w.Closed() {
		return
	}
	if !w.b.canScale() {
		return
	}
	s := scaleFor(w.fractionalScale, w.preferredScale, w.outputs, w.scale)
	if s == w.scale {
		return
	}
	w.scale = s
	if !w.configured {
		return // the first ConfigureEvent will carry it
	}
	w.announce(platform.Metrics{Size: w.announced.Size, Scale: s})
}

// paceFrame is the loop's Pace hook: it handles a frame request that is
// not due at now (visible, not forced, no callback outstanding). With a
// buffer on screen it requests a frame callback with a commit that
// attaches no new buffer, so the FrameEvent follows the compositor's pacing
// (vsync) and stops while the window is hidden; the commit changes nothing
// the user can see (see "Frame pacing" in doc.go).
//
// Before the window shows a buffer, or while a configure waits for the
// buffer that acks it (a commit cannot apply the new state yet), it returns
// false: the loop falls back to interval pacing like the X11 backend, and
// the frame's due time becomes the poll timeout.
func (w *Window) paceFrame(time.Duration) bool {
	if w.mapped && !w.ackPending {
		w.requestCallback()
		w.surface.Commit()
		return true
	}
	return false
}

// requestCallback requests a wl_surface.frame callback, committed by the
// caller, unless one is outstanding. The callback is the loop's display
// signal: a requested frame waits for its done event, then is due.
func (w *Window) requestCallback() {
	if w.VsyncPending() {
		return
	}
	w.VsyncRequested()
	cb := w.surface.Frame()
	gen := w.callbacks
	cb.SetDoneHandler(func(protocols.WlCallbackDoneEvent) {
		// The compositor destroys the callback after done.
		if gen == w.callbacks {
			w.VsyncDone()
		}
	})
}

// syncHidden pauses or resumes frame delivery (internal/loop SetHidden):
// paused while the app hides the window, while a window shown again waits
// for the configure of its new initial commit, and while the compositor
// suspends it.
func (w *Window) syncHidden() {
	w.SetHidden(w.ctl.hidden || w.ctl.awaitConfigure || w.suspended())
}

// suspended reports whether the compositor suspended the window (the
// xdg_toplevel suspended state). A window that shows no buffer is not: it
// must present its first frame to be mapped at all (a window opened on a
// hidden workspace is suspended from its first configure); onMapped
// applies the state then.
func (w *Window) suspended() bool { return w.states.suspended && w.mapped }

// voidCallback stops waiting for the outstanding frame callback, which
// may never fire (an unmapped or suspended surface): a requested frame no
// longer waits for it, and when it fires late it is ignored, so it cannot
// release a frame meant for the next callback.
func (w *Window) voidCallback() {
	if w.VsyncPending() {
		w.callbacks++
		w.VsyncDone()
	}
}

// --- platform.Window ---
//
// Metrics and RequestFrame come from loop.WindowState. A requested frame is
// delivered at the next frame callback if one is outstanding (the
// compositor paces it to the display, and stops it while the window is
// hidden), on the next loop iteration if the window has not had a frame
// recently, otherwise at a frame callback requested for it (see paceFrame).

// Present shows fb; see platform.Window. The pixels are copied into a
// wl_shm buffer the compositor does not hold, the buffer is attached with
// its damage and a frame callback, and the surface is committed. The
// requests are flushed by the loop when the handler returns.
func (w *Window) Present(fb *image.RGBA, damage []image.Rectangle) error {
	if w.Closed() {
		return nil
	}
	m := w.Metrics()
	if m.Scale == 0 {
		panic("wayland: Present called before the window's first ConfigureEvent was delivered; present from the FrameEvent that follows it")
	}
	platform.CheckFramebuffer(fb, m)
	b := w.b
	if err := b.conn.Err(); err != nil {
		return err
	}
	if !w.showable() {
		// Hidden, or shown again and waiting for the configure of its new
		// initial commit (a buffer before it is a protocol error): the
		// frame is dropped, and the next Present is still full.
		return nil
	}
	size := fb.Rect.Max
	full := w.NeedsFull() || w.chain.prev == nil || w.chain.size != size
	rects := platform.ClipDamage(damage, fb.Rect, full)
	if len(rects) == 0 {
		return nil // everything was clipped away: nothing changed
	}
	if w.chain.alloc == nil {
		format := w.windowFormat()
		w.chain.alloc = func(size image.Point) (*shmBuffer, error) {
			buf, err := allocShm(b.shm, format, size)
			if err != nil {
				return nil, err
			}
			buf.wl.SetReleaseHandler(func(protocols.WlBufferReleaseEvent) { w.chain.released(buf) })
			return buf, nil
		}
		w.chain.now = b.Now // unused third buffers are trimmed (shm.go)
		// Both copies keep the alpha byte, which the X formats ignore.
		w.chain.copyRect = copyXRGB
		if format == protocols.WlShmFormatXbgr8888 || format == protocols.WlShmFormatAbgr8888 {
			w.chain.copyRect = copyXBGR
		}
	}
	buf, err := w.chain.acquire(size)
	if err != nil {
		return err
	}
	w.chain.fill(buf, fb, rects)
	w.ClearNeedsFull()

	logical := w.beginCommit(m)
	w.syncInputRegion(fb, rects, logical)
	w.endSync()
	w.commitBuffer(buf.wl, rects, size)
	w.chain.submitted(buf, rects)
	w.dmabuf.shown = false // the newest frame is the swapchain's (dmabuf.go)
	w.committed()
	return nil
}

// beginCommit sends the surface state that goes with a buffer for the
// metrics m, before the buffer is attached: the ack of the configure this
// size answers, and the viewport's destination or the buffer scale. It
// returns the logical size of the surface. Present and PresentDmabuf share
// it, with commitBuffer and committed, so both show a buffer the same way.
func (w *Window) beginCommit(m platform.Metrics) image.Point {
	logical := logicalPoint(m.Size)
	if w.ackPending && logical == w.ackSize {
		w.xdgSurface.AckConfigure(w.ackSerial)
		w.ackPending = false
	}
	switch {
	case w.viewport != nil:
		// Double-buffered like the buffer: both apply at this commit, so
		// the surface never shows a buffer at the wrong size. Sizes are
		// whole logical pixels on Wayland, so the destination is exact.
		if logical != w.destination {
			w.viewport.SetDestination(int32(logical.X), int32(logical.Y))
			w.destination = logical
		}
	default:
		// Integer scales only (scaleFor without preferred_scale).
		if scale := int32(m.Scale); scale != w.bufferScale {
			w.surface.SetBufferScale(scale) // scale > 1 implies version 3+ (canScale)
			w.bufferScale = scale
		}
	}
	w.surfaceSize = logical
	return logical
}

// commitBuffer attaches a buffer of the given physical size with its
// damage and a frame callback, and commits the surface.
func (w *Window) commitBuffer(buf *protocols.WlBuffer, rects []image.Rectangle, size image.Point) {
	w.surface.Attach(buf, 0, 0)
	w.damage(rects, size)
	w.requestCallback()
	w.surface.Commit()
}

// committed records that a buffer was committed: the first one maps the
// window.
func (w *Window) committed() {
	if !w.mapped {
		w.mapped = true
		w.onMapped()
	}
}

// damage sends the damaged rectangles of a buffer of the given physical
// size: damage_buffer in buffer (physical) pixels on wl_compositor 4+,
// else wl_surface.damage in surface (logical) pixels, rounded outward (see
// surfaceDamage).
func (w *Window) damage(rects []image.Rectangle, buffer image.Point) {
	if len(rects) > maxDamageRects {
		u := rects[0]
		for _, r := range rects[1:] {
			u = u.Union(r)
		}
		rects = []image.Rectangle{u}
	}
	if w.surface.Version() >= 4 {
		for _, r := range rects {
			w.surface.DamageBuffer(int32(r.Min.X), int32(r.Min.Y), int32(r.Dx()), int32(r.Dy()))
		}
		return
	}
	for _, r := range rects {
		d := surfaceDamage(r, buffer, w.surfaceSize)
		w.surface.Damage(int32(d.Min.X), int32(d.Min.Y), int32(d.Dx()), int32(d.Dy()))
	}
}

// surfaceDamage maps a damaged rectangle of a buffer of the given physical
// size to the surface's logical size, rounded outward. The buffer covers
// the surface exactly (set_buffer_scale divides it by an integer scale; a
// viewport stretches it to its destination), so the map is the ratio of
// the two sizes, not the scale: with a fractional scale the buffer size was
// rounded, and logical / physical is the factor the compositor applies.
func surfaceDamage(r image.Rectangle, buffer, surface image.Point) image.Rectangle {
	if buffer.X <= 0 || buffer.Y <= 0 {
		return image.Rectangle{}
	}
	floor := func(v, l, p int) int { return v * l / p }
	ceil := func(v, l, p int) int { return (v*l + p - 1) / p }
	return image.Rect(
		floor(r.Min.X, surface.X, buffer.X), floor(r.Min.Y, surface.Y, buffer.Y),
		ceil(r.Max.X, surface.X, buffer.X), ceil(r.Max.Y, surface.Y, buffer.Y))
}

// SetTitle sets the window title.
func (w *Window) SetTitle(title string) {
	if w.Closed() {
		return
	}
	w.title = title
	if w.acc != nil {
		w.acc.SetTitle(title)
	}
	if !w.ctl.unmapped {
		w.toplevel.SetTitle(title)
	}
}

// SetCursor sets the cursor shown over the window. It takes effect at once
// if a pointer is over the window, otherwise at the next pointer enter.
func (w *Window) SetCursor(c platform.Cursor) {
	if !c.Valid() {
		panic(fmt.Sprintf("wayland: SetCursor(%d): invalid cursor; use one of the platform.Cursor constants", c))
	}
	if w.Closed() || c == w.cursor {
		return
	}
	w.cursor = c
	for _, s := range w.b.seats {
		if s.ptr.focus == w && s.ptr.edge == 0 {
			// Over a resize edge the edge's cursor stays (windowctl.go).
			s.applyCursor(c)
		}
	}
}

// SetSize asks for a new logical size. Wayland has no request for it: a
// floating window simply picks its size, so the backend adopts it (within
// the size limits) and reports it with a ConfigureEvent. A maximized,
// fullscreen or tiled window keeps the size the compositor imposed, and the
// request is ignored (like winit's request_surface_size).
func (w *Window) SetSize(size platform.Size) {
	platform.CheckSize("SetSize size", size)
	if w.Closed() {
		return
	}
	w.endResize() // the app's size, not the user's
	p := w.sizes.limit(logicalPoint(size))
	if p.X == 0 || p.Y == 0 {
		return
	}
	if w.states.constrained() {
		return
	}
	w.sizes.stateless = p
	if w.opts.FixedSize && !w.ctl.unmapped {
		w.applySizeHints() // committed with the next buffer
	}
	w.adoptSize(p)
}

// adoptSize makes p, a size the window picked while floating, its current
// size: it is reported with a ConfigureEvent, and a configure waiting for
// its frame is acked by the frame of that size.
func (w *Window) adoptSize(p image.Point) {
	if !w.configured {
		// Not configured yet: the size answers a 0x0 initial configure.
		w.sizes.current = p
		return
	}
	w.sizes.current = p
	if w.ackPending {
		// The pending configure is acked by the frame of the new size;
		// a floating window may answer a configure with any size.
		w.ackSize = p
	}
	if m := (platform.Metrics{Size: sizeOf(p), Scale: w.announced.Scale}); m != w.announced {
		w.announce(m)
	}
}

// Close destroys the window, after its child windows (in creation order).
// Queued events for it are dropped.
func (w *Window) Close() {
	if w.Closed() {
		return
	}
	b := w.b
	w.closeChildren()
	w.UnlockPointer() // the lock goes before its surface
	b.loop.Remove(w)  // marks it closed and drops its queued events
	if w.saved != nil {
		w.saved()
	}
	if w.acc != nil {
		w.acc.Close()
	}
	for _, s := range b.seats {
		if s.ptr.focus == w {
			s.ptr = pointerState{mods: s.ptr.mods}
		}
		s.cancelTouch(w) // nothing is delivered: w is closed
		if s.kbd != nil {
			s.kbd.dropWindow(w)
		}
	}
	w.closeTextInput()
	w.closeDrags()
	b.idle.windows()
	delete(b.surfaces, w.surface)

	// Destruction order matters: the role objects first (destroyRole; a
	// hidden window has none left), the xdg_surface before its wl_surface.
	// Buffers last: destroying a wl_buffer the compositor still holds is
	// allowed once nothing shows it.
	w.ctl.activationToken = ""
	w.destroyRole()
	// The scale objects before their surface: requests on them after it
	// is gone would be a protocol error (wp_viewport.no_surface).
	if w.fractional != nil {
		w.fractional.Destroy()
		w.viewport.Destroy()
	}
	w.releaseBlur()
	w.endSync()
	w.surface.Destroy()
	w.chain.destroy()
	w.releaseDmabuf()
}
