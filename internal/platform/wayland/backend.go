//go:build linux

package wayland

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/atspi"
	"github.com/kuronosu/tela/internal/platform/internal/freedesktop"
	"github.com/kuronosu/tela/internal/platform/internal/loop"
	"github.com/kuronosu/tela/internal/platform/internal/xkb"
	"github.com/kuronosu/tela/internal/platform/wayland/protocols"
	"github.com/kuronosu/tela/internal/platform/wayland/wire"
)

// Highest protocol versions this backend has been written against. Globals
// are bound at min(advertised, these): binding a newer version could bring
// events or requirements this code does not know about.
const (
	compositorVersion  = 6 // 4: damage_buffer; 5: attach offset must be 0; 6: preferred_buffer_scale
	shmVersion         = 1
	wmBaseVersion      = 6 // 6: suspended state; 7 (constrained_*) not needed
	seatVersion        = 8 // 5: wl_pointer.frame; 8: axis_value120
	outputVersion      = 4 // 2: scale + done; 3: release
	cursorShapeVersion = 1
	gesturesVersion    = 2 // zwp_pointer_gestures_v1; 2: release; 3 (hold gestures) not needed
	decorationVersion  = 1
	fractionalVersion  = 1 // wp_fractional_scale_manager_v1
	viewporterVersion  = 1
	// The window control protocols (windowctl.go), all optional.
	activationVersion = 1 // xdg_activation_v1
	dialogVersion     = 1 // xdg_wm_dialog_v1
	iconVersion       = 1 // xdg_toplevel_icon_manager_v1
	sessionVersion    = 1 // xdg_session_manager_v1
	// wl_data_device_manager: dataDeviceManagerVersion in clipboard.go.
	// zwp_text_input_manager_v3: textInputVersion in textinput.go.
	// The pointer lock's two: pointerlock.go.
)

// startupTimeout bounds the roundtrips done by New.
const startupTimeout = 5 * time.Second

// Backend is the Wayland backend. Create it with New. Except for Wake, Quit
// and Now, its methods must be called on the UI thread (see package
// platform).
type Backend struct {
	conn     *wire.Conn
	display  *protocols.WlDisplay
	registry *protocols.WlRegistry

	compositor  *protocols.WlCompositor
	shm         *protocols.WlShm
	wm          *protocols.XdgWmBase
	cursorShape *protocols.WpCursorShapeManagerV1
	// cursors are the images shown without it (cursor.go); nil for one that
	// could not be read.
	cursors map[cursorKey]themeCursor
	// gestures is nil without zwp_pointer_gestures_v1: then a touchpad's
	// pinch does not reach the app (pinch.go).
	gestures   *protocols.ZwpPointerGesturesV1
	decoration *protocols.ZxdgDecorationManagerV1
	// fractionalScale and viewporter are nil when the compositor lacks
	// them; windows scale fractionally only with both (see fractional).
	fractionalScale *protocols.WpFractionalScaleManagerV1
	viewporter      *protocols.WpViewporter
	dataManager     *protocols.WlDataDeviceManager // nil without a clipboard
	// primaryManager is nil without a primary selection (primary.go).
	primaryManager *protocols.ZwpPrimarySelectionDeviceManagerV1
	// textInputManager is nil without zwp_text_input_manager_v3: then
	// SetTextInput only records the state (textinput.go).
	textInputManager *protocols.ZwpTextInputManagerV3
	// Window control (windowctl.go); each is nil when the compositor
	// lacks it: Activate does nothing without xdg_activation_v1, modal
	// windows are only enforced by core without xdg_wm_dialog_v1, SetIcon
	// only records the icon without xdg_toplevel_icon_manager_v1, and
	// RestoreToken is "" without xdg_session_manager_v1.
	activation     *protocols.XdgActivationV1
	dialogManager  *protocols.XdgWmDialogV1
	iconManager    *protocols.XdgToplevelIconManagerV1
	sessionManager *protocols.XdgSessionManagerV1
	session        session
	// exporter is zxdg_exporter_v2 (foreign.go), nil when the compositor
	// lacks it: portal requests then have no parent window.
	exporter *protocols.ZxdgExporterV2
	idle     idleState   // idle.go
	locks    lockGlobals // pointerlock.go
	// backgroundEffect is ext_background_effect_manager_v1, nil when the
	// compositor lacks it, and canBlur its blur capability: transparent
	// windows with a backdrop blur what is behind their content
	// (transparent.go).
	backgroundEffect *protocols.ExtBackgroundEffectManagerV1
	canBlur          bool
	// dmabuf is zwp_linux_dmabuf_v1 and what the compositor accepts
	// through it (dmabuf.go).
	dmabuf dmabufGlobal

	shmFormats map[protocols.WlShmFormat]bool
	format     protocols.WlShmFormat // pixel format of every buffer
	appID      string                // default xdg_toplevel.app_id

	seats   []*seat
	outputs []*output

	// hyprland: the compositor has protocols of its own that only Hyprland
	// has (see toplevelStates.untold).
	hyprland bool

	// loop holds the open windows (creation order), the event queue, the
	// wake/quit flags and the frame pacing state shared with the other
	// backends.
	loop     *loop.Loop[*Window]
	surfaces map[*protocols.WlSurface]*Window

	start time.Time // origin of Now

	// eventfd wakes poll. efdMu guards it against a Wake or Quit from
	// another goroutine racing with release: a write after close could hit
	// a reused descriptor.
	efdMu        sync.Mutex
	eventfd      int
	wakeSignaled atomic.Bool // the eventfd was written and not yet drained

	ran      bool
	released bool
	// iterations counts loop iterations (UI thread), for pacing tests.
	iterations int
	// lastSerial is the serial of the latest input event of any seat, and
	// lastSeat that seat, for requests that need one (activation tokens;
	// the clipboard uses the serial of its own seat, seat.serial, and
	// move and resize the serial of their press).
	lastSerial uint32
	lastSeat   *seat
	lastTouch  platform.PointerID // the latest finger's (touch.go)

	// drag is the drag this app started (dnd.go), nil when none.
	drag *dragSource

	// Clipboard and drag-and-drop transfers in progress (clipboard.go),
	// polled with the display socket, and the time a transfer may go
	// without progress.
	transfers       []*transfer
	transferTimeout time.Duration
	pollFds         []unix.PollFd

	// Keyboard: the Compose table shared by the seats (loaded at the
	// first keymap; nil without a Compose file), a loader tests use
	// instead of the system files, and the last keymap or Compose error.
	compose       *xkb.ComposeTable
	composeLoaded bool
	composeLoader func() *xkb.ComposeTable
	keyboardErr   error

	// desktop is the D-Bus desktop services (services.go), created by the
	// first Desktop call.
	desktop *freedesktop.Desktop
	// access is the AT-SPI bridge, made with the first window (access.go).
	access *atspi.Bridge
}

var _ platform.Backend = (*Backend)(nil)

// New connects to the compositor named by WAYLAND_DISPLAY (or the socket
// inherited through WAYLAND_SOCKET) and binds the globals the backend
// needs. Errors that mean "Wayland cannot be used here" (no display, the
// connection fails, a required global is missing) wrap
// platform.ErrUnavailable, so a backend selector can fall back to X11.
func New() (*Backend, error) {
	if os.Getenv("WAYLAND_DISPLAY") == "" && os.Getenv("WAYLAND_SOCKET") == "" {
		return nil, fmt.Errorf("wayland: WAYLAND_DISPLAY is not set: %w", platform.ErrUnavailable)
	}
	conn, err := wire.Dial()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", platform.ErrUnavailable, err)
	}
	b, err := newBackend(conn)
	if err != nil {
		conn.Close()
		return nil, err
	}
	return b, nil
}

// newBackend sets up a backend on an established connection. Tests call it
// with a connection to a fake compositor.
func newBackend(conn *wire.Conn) (*Backend, error) {
	efd, err := unix.Eventfd(0, unix.EFD_CLOEXEC|unix.EFD_NONBLOCK)
	if err != nil {
		return nil, fmt.Errorf("wayland: cannot create eventfd: %w", err)
	}
	b := &Backend{
		conn:       conn,
		eventfd:    efd,
		start:      time.Now(),
		shmFormats: map[protocols.WlShmFormat]bool{},
		surfaces:   map[*protocols.WlSurface]*Window{},
		appID:      platform.DefaultAppID(),

		transferTimeout: defaultTransferTimeout,
	}
	b.loop = loop.New(loop.Options[*Window]{
		Now:      b.Now,
		Notify:   b.signal,
		Interval: frameInterval,
		Pace:     (*Window).paceFrame,
		Refresh:  (*Window).refresh,
	})
	b.display = protocols.NewWlDisplay(conn)
	b.registry = b.display.GetRegistry()
	b.registry.SetGlobalHandler(b.onGlobal)
	b.registry.SetGlobalRemoveHandler(b.onGlobalRemove)

	// First roundtrip: the globals (bound from onGlobal). Second: the
	// events of the bound globals (shm formats, output scales, seat
	// capabilities).
	for range 2 {
		if err := conn.RoundtripTimeout(startupTimeout); err != nil {
			unix.Close(efd)
			return nil, fmt.Errorf("%w: wayland: initial roundtrip failed: %w", platform.ErrUnavailable, err)
		}
	}
	var missing []string
	if b.compositor == nil {
		missing = append(missing, protocols.WlCompositorInterfaceName)
	}
	if b.shm == nil {
		missing = append(missing, protocols.WlShmInterfaceName)
	}
	if b.wm == nil {
		missing = append(missing, protocols.XdgWmBaseInterfaceName)
	}
	if len(missing) > 0 {
		unix.Close(efd)
		return nil, fmt.Errorf("%w: wayland: the compositor does not provide %v", platform.ErrUnavailable, missing)
	}
	b.format = chooseFormat(b.shmFormats)
	return b, nil
}

// chooseFormat picks the buffer format. XBGR8888 has the byte order of Go's
// image.RGBA (R, G, B, X in memory), so frames are copied without a
// swizzle; it is optional in wl_shm, so XRGB8888 (always supported) is the
// fallback. Opaque windows use the X variants, so the compositor can skip
// blending; transparent ones (ADR-249) their A twins (alphaFormat). TELA_WAYLAND_SHM_FORMAT=xrgb8888 forces the
// fallback (the live tests check both paths on screen).
func chooseFormat(formats map[protocols.WlShmFormat]bool) protocols.WlShmFormat {
	if formats[protocols.WlShmFormatXbgr8888] && os.Getenv("TELA_WAYLAND_SHM_FORMAT") != "xrgb8888" {
		return protocols.WlShmFormatXbgr8888
	}
	return protocols.WlShmFormatXrgb8888
}

func (b *Backend) onGlobal(e protocols.WlRegistryGlobalEvent) {
	b.hyprland = b.hyprland || strings.HasPrefix(e.Interface, "hyprland_")
	switch e.Interface {
	case protocols.WlCompositorInterfaceName:
		if b.compositor == nil {
			b.compositor = protocols.WlRegistryBind[protocols.WlCompositor](b.registry, e.Name, min(e.Version, compositorVersion))
		}
	case protocols.WlShmInterfaceName:
		if b.shm == nil {
			b.shm = protocols.WlRegistryBind[protocols.WlShm](b.registry, e.Name, min(e.Version, shmVersion))
			b.shm.SetFormatHandler(func(f protocols.WlShmFormatEvent) { b.shmFormats[f.Format] = true })
		}
	case protocols.XdgWmBaseInterfaceName:
		if b.wm == nil {
			b.wm = protocols.WlRegistryBind[protocols.XdgWmBase](b.registry, e.Name, min(e.Version, wmBaseVersion))
			// The compositor pings to detect unresponsive clients; answer
			// at once (the loop flushes right after dispatching).
			b.wm.SetPingHandler(func(p protocols.XdgWmBasePingEvent) { b.wm.Pong(p.Serial) })
		}
	case protocols.WpCursorShapeManagerV1InterfaceName:
		if b.cursorShape == nil {
			b.cursorShape = protocols.WlRegistryBind[protocols.WpCursorShapeManagerV1](b.registry, e.Name, min(e.Version, cursorShapeVersion))
			for _, s := range b.seats {
				s.attachCursorShape()
			}
		}
	case protocols.ZwpPointerGesturesV1InterfaceName:
		if b.gestures == nil {
			b.gestures = protocols.WlRegistryBind[protocols.ZwpPointerGesturesV1](b.registry, e.Name, min(e.Version, gesturesVersion))
			for _, s := range b.seats {
				s.attachPinch()
			}
		}
	case protocols.ZwpPointerConstraintsV1InterfaceName:
		if g := &b.locks; g.constraints == nil {
			g.constraints = protocols.WlRegistryBind[protocols.ZwpPointerConstraintsV1](b.registry, e.Name, min(e.Version, pointerConstraintsVersion))
			g.constraintsName = e.Name
		}
	case protocols.ZwpRelativePointerManagerV1InterfaceName:
		if g := &b.locks; g.relative == nil {
			g.relative = protocols.WlRegistryBind[protocols.ZwpRelativePointerManagerV1](b.registry, e.Name, min(e.Version, relativePointerVersion))
			g.relativeName = e.Name
		}
	case protocols.ZxdgDecorationManagerV1InterfaceName:
		if b.decoration == nil {
			b.decoration = protocols.WlRegistryBind[protocols.ZxdgDecorationManagerV1](b.registry, e.Name, min(e.Version, decorationVersion))
		}
	case protocols.WpFractionalScaleManagerV1InterfaceName:
		if b.fractionalScale == nil {
			b.fractionalScale = protocols.WlRegistryBind[protocols.WpFractionalScaleManagerV1](b.registry, e.Name, min(e.Version, fractionalVersion))
		}
	case protocols.WpViewporterInterfaceName:
		if b.viewporter == nil {
			b.viewporter = protocols.WlRegistryBind[protocols.WpViewporter](b.registry, e.Name, min(e.Version, viewporterVersion))
		}
	case protocols.XdgActivationV1InterfaceName:
		if b.activation == nil {
			b.activation = protocols.WlRegistryBind[protocols.XdgActivationV1](b.registry, e.Name, min(e.Version, activationVersion))
		}
	case protocols.XdgWmDialogV1InterfaceName:
		if b.dialogManager == nil {
			b.dialogManager = protocols.WlRegistryBind[protocols.XdgWmDialogV1](b.registry, e.Name, min(e.Version, dialogVersion))
		}
	case protocols.XdgToplevelIconManagerV1InterfaceName:
		if b.iconManager == nil {
			// icon_size preferences are not needed: SetIcon sends every
			// size the app gave, as the protocol recommends.
			b.iconManager = protocols.WlRegistryBind[protocols.XdgToplevelIconManagerV1](b.registry, e.Name, min(e.Version, iconVersion))
		}
	case protocols.XdgSessionManagerV1InterfaceName:
		if b.sessionManager == nil {
			b.sessionManager = protocols.WlRegistryBind[protocols.XdgSessionManagerV1](b.registry, e.Name, min(e.Version, sessionVersion))
		}
	case protocols.ZxdgExporterV2InterfaceName:
		if b.exporter == nil {
			b.exporter = protocols.WlRegistryBind[protocols.ZxdgExporterV2](b.registry, e.Name, min(e.Version, foreignVersion))
		}
	case protocols.ZwpIdleInhibitManagerV1InterfaceName:
		// Only noted: bound at the first use (idle.go).
		b.idle.name = e.Name
	case protocols.ExtBackgroundEffectManagerV1InterfaceName:
		b.bindBackgroundEffect(e.Name, e.Version)
	case protocols.ZwpLinuxDmabufV1InterfaceName:
		// Only noted: bound when a window is first asked for its dmabuf
		// feedback (dmabuf.go), so an app that never presents dmabufs
		// gets none of its events.
		if b.dmabuf.version == 0 {
			b.dmabuf.name, b.dmabuf.version = e.Name, e.Version
		}
	case protocols.WpLinuxDrmSyncobjManagerV1InterfaceName:
		b.dmabuf.sync.name = e.Name // bound with the first dmabuf buffer (dmabufsync.go)
	case protocols.WlDataDeviceManagerInterfaceName:
		b.bindDataDeviceManager(e.Name, e.Version)
	case protocols.ZwpPrimarySelectionDeviceManagerV1InterfaceName:
		b.bindPrimaryManager(e.Name)
	case protocols.ZwpTextInputManagerV3InterfaceName:
		b.bindTextInputManager(e.Name, e.Version)
	case protocols.WlSeatInterfaceName:
		b.addSeat(e.Name, e.Version)
	case protocols.WlOutputInterfaceName:
		b.addOutput(e.Name, e.Version)
	}
}

func (b *Backend) onGlobalRemove(e protocols.WlRegistryGlobalRemoveEvent) {
	for i, s := range b.seats {
		if s.name == e.Name {
			s.destroy()
			b.seats = append(b.seats[:i], b.seats[i+1:]...)
			if b.lastSeat == s {
				b.lastSeat = nil
			}
			b.pointersChanged()
			return
		}
	}
	for i, o := range b.outputs {
		if o.name == e.Name {
			b.outputs = append(b.outputs[:i], b.outputs[i+1:]...)
			b.removeOutput(o)
			return
		}
	}
	b.lockGlobalRemoved(e.Name)
	// Removing another singleton (compositor, shm, xdg_wm_base) only happens
	// when the compositor shuts down; the connection error follows.
}

// Name returns "wayland".
func (b *Backend) Name() string { return "wayland" }

// Now returns the monotonic time since the backend was created. Safe from
// any goroutine.
func (b *Backend) Now() time.Duration { return time.Since(b.start) }

// eventTime converts a wl_pointer/wl_keyboard timestamp (milliseconds,
// 32 bits, undefined base) to the time base of Now. Compositors in practice
// use CLOCK_MONOTONIC, which is also Go's monotonic clock on Linux; the
// timestamp is trusted when it lies within the last second (computed modulo
// 2^32, so wrap-around is harmless), otherwise the arrival time is used.
func (b *Backend) eventTime(ms uint32) time.Duration {
	now := b.Now()
	var ts unix.Timespec
	if unix.ClockGettime(unix.CLOCK_MONOTONIC, &ts) != nil {
		return now
	}
	monoMs := uint32(ts.Nano() / int64(time.Millisecond))
	age := time.Duration(int32(monoMs-ms)) * time.Millisecond
	if age < 0 || age > time.Second || age > now {
		return now
	}
	return now - age
}

// Wake makes the loop deliver a WakeEvent. Safe from any goroutine; never
// blocks; coalesces. The flag avoids an eventfd write per call when a
// signal is already pending.
func (b *Backend) Wake() { b.loop.Wake() }

// Quit makes Run return after the current handler call. Safe from any
// goroutine; idempotent.
func (b *Backend) Quit() { b.loop.Quit() }

func (b *Backend) signal() {
	if b.wakeSignaled.Swap(true) {
		return
	}
	var one [8]byte
	one[0] = 1 // eventfd counters are host-endian; Linux targets are little-endian
	b.efdMu.Lock()
	defer b.efdMu.Unlock()
	if b.eventfd < 0 {
		return // released: nobody to wake
	}
	for {
		// EAGAIN means the counter is saturated: still readable.
		if _, err := unix.Write(b.eventfd, one[:]); err != unix.EINTR {
			return
		}
	}
}

// Settings returns the system settings from the XDG desktop portal (read
// on the first call, or before it by auto.Prefetch; changes arrive as
// SettingsEvents), shared with X11 in internal/platform/internal/freedesktop.
// Zero without a portal, but for the pointers, which are the seats'.
func (b *Backend) Settings() platform.SystemSettings {
	b.Desktop()
	b.desktop.SetPointers(b.pointerDevices())
	return b.desktop.SystemSettings()
}

// Clipboard returns the clipboard: the wl_data_device selection
// (clipboard.go).
func (b *Backend) Clipboard() platform.Clipboard { return clipboard{b} }

// enqueue queues an event for delivery by the loop.
func (b *Backend) enqueue(w *Window, ev platform.Event) {
	if f, ok := ev.(platform.FocusEvent); ok && w.acc != nil {
		w.acc.SetFocused(f.Focused) // the frame's active state
	}
	b.loop.Enqueue(w, ev)
}

// Run runs the event loop on the calling goroutine until Quit (nil) or a
// connection or protocol error (non-nil). When it returns, every window and
// the connection are closed.
func (b *Backend) Run(h platform.Handler) error {
	if h == nil {
		panic("wayland: Run called with a nil Handler")
	}
	if b.ran {
		panic("wayland: Run called twice; a Backend runs one event loop and releases its connection when Run returns")
	}
	b.ran = true
	defer b.release()

	for {
		b.iterations++
		if b.loop.Quitting() {
			return nil
		}
		now := b.Now()
		b.keyRepeats(now)
		b.expireTransfers(now)
		b.trimBuffers(now)
		b.animateCursors(now)
		b.dispatchDesktop()
		b.dispatchAccess()
		b.loop.Deliver(h)
		if b.loop.Quitting() {
			return nil
		}
		// Frame requests that are not due get a frame callback (paceFrame)
		// or, without a buffer on screen, a poll timeout.
		deadline, timed := b.loop.Pace()
		// A held key's next repeat is another deadline of the same wait
		// (client-side repeat; no timer goroutine).
		if rep, ok := b.repeatDeadline(); ok && (!timed || rep < deadline) {
			deadline, timed = rep, true
		}
		// So is the deadline of a stalled clipboard transfer.
		if td, ok := b.transferDeadline(); ok && (!timed || td < deadline) {
			deadline, timed = td, true
		}
		// And the trim of a window's unused third buffer (shm.go).
		if sd, ok := b.trimDeadline(); ok && (!timed || sd < deadline) {
			deadline, timed = sd, true
		}
		// And the next frame of an animated cursor (cursor.go).
		if cd, ok := b.cursorDeadline(); ok && (!timed || cd < deadline) {
			deadline, timed = cd, true
		}
		// The text input changes of this iteration (the handler's
		// SetTextInput calls, enter and leave) go out with one commit
		// each.
		b.syncTextInputs()
		// So do the answers to drags over our windows (dnd.go): sent
		// once the handlers saw the drag events of this pass.
		b.syncDrops()
		if err := b.flush(); err != nil {
			return err
		}
		timeout := -1
		switch {
		case b.loop.Ready():
			timeout = 0 // still read what arrived, but do not block
		case timed:
			timeout = pollMillis(deadline - b.Now())
		}
		if err := b.poll(timeout); err != nil {
			return err
		}
	}
}

// pollMillis converts a wait to a poll(2) timeout in milliseconds, rounded
// up: rounding down would wake the loop before the frame is due, and a
// remaining wait under 1 ms would become a busy poll(0).
func pollMillis(d time.Duration) int {
	if d <= 0 {
		return 0
	}
	return int((d + time.Millisecond - 1) / time.Millisecond)
}

// flush sends buffered requests. A full socket is not an error: poll waits
// for POLLOUT. A hang-up usually follows a protocol error that is still
// waiting in the socket, so it is read and returned instead.
func (b *Backend) flush() error {
	err := b.conn.Flush()
	if err == nil || err == wire.ErrWouldBlock {
		return nil
	}
	b.conn.Read()
	if _, derr := b.conn.Dispatch(); derr != nil {
		return derr
	}
	return err
}

// poll blocks until the display socket, the eventfd or a clipboard
// transfer is ready (or timeout ms pass; -1 blocks indefinitely), then does
// the transfers' I/O, reads and dispatches.
func (b *Backend) poll(timeout int) error {
	fds := append(b.pollFds[:0],
		unix.PollFd{Fd: int32(b.conn.Fd()), Events: unix.POLLIN},
		unix.PollFd{Fd: int32(b.eventfd), Events: unix.POLLIN},
	)
	for _, t := range b.transfers {
		fds = append(fds, unix.PollFd{Fd: int32(t.fd), Events: t.events()})
	}
	b.pollFds = fds
	if b.conn.HasPendingWrites() {
		fds[0].Events |= unix.POLLOUT
	}
	_, err := unix.Poll(fds, timeout)
	if err == unix.EINTR {
		return nil
	}
	if err != nil {
		return fmt.Errorf("wayland: poll failed: %w", err)
	}
	if fds[1].Revents != 0 {
		// Drain first, then clear the flag. The other order loses
		// wakeups: a Wake between the clear and the drain writes, the
		// drain consumes that write too (an eventfd read resets the
		// counter), and the flag stays set with nothing left to read, so
		// every later Wake and Quit skips its write and poll never
		// returns. In this order a Wake that sees the flag still set has
		// already stored wakePending (or quitting), which the delivery
		// pass after this poll reads.
		var buf [8]byte
		unix.Read(b.eventfd, buf[:])
		b.wakeSignaled.Store(false)
	}
	b.serviceTransfers(fds[2:])
	if fds[0].Revents&(unix.POLLIN|unix.POLLHUP|unix.POLLERR) != 0 {
		if _, err := b.conn.Read(); err != nil {
			// On EOF, messages already buffered may include the
			// compositor's wl_display.error: dispatch them first.
			if _, derr := b.conn.Dispatch(); derr != nil {
				return derr
			}
			return err
		}
	}
	_, err = b.conn.Dispatch()
	// A key event waits for a modifiers event that may follow it; at the
	// end of what arrived, it is queued as is.
	b.flushKeys()
	b.flushMotion()
	return err
}

// release destroys every window and closes the connection.
func (b *Backend) release() {
	if b.released {
		return
	}
	b.released = true
	for ws := b.loop.Windows(); len(ws) > 0; ws = b.loop.Windows() {
		ws[len(ws)-1].Close()
	}
	b.releaseSync()
	if b.conn.Err() == nil {
		for _, s := range b.seats {
			s.destroy()
		}
		for _, o := range b.outputs {
			o.release()
		}
		b.releaseCursors()
		if b.cursorShape != nil {
			b.cursorShape.Destroy()
		}
		if b.gestures != nil && b.gestures.Version() >= 2 {
			b.gestures.Release()
		}
		if b.locks.constraints != nil {
			b.locks.constraints.Destroy()
		}
		if b.locks.relative != nil {
			b.locks.relative.Destroy()
		}
		if b.decoration != nil {
			b.decoration.Destroy()
		}
		if b.fractionalScale != nil {
			b.fractionalScale.Destroy()
		}
		if b.viewporter != nil {
			b.viewporter.Destroy()
		}
		if b.textInputManager != nil {
			b.textInputManager.Destroy()
		}
		if b.exporter != nil {
			b.exporter.Destroy()
		}
		if b.backgroundEffect != nil {
			b.backgroundEffect.Destroy()
		}
		b.releaseDmabuf()
		b.releaseCtl()
		b.wm.Destroy()
		// Best effort: the compositor frees everything when the socket
		// closes anyway.
		b.conn.Flush()
	}
	b.closeTransfers()
	b.closeDesktop()
	b.closeAccess()
	b.loop.Discard()
	b.conn.Close()
	b.efdMu.Lock()
	unix.Close(b.eventfd)
	b.eventfd = -1
	b.efdMu.Unlock()
}
