package core

import (
	"fmt"
	"image"
	"io"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/kuronosu/tela/internal/gamepad"
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/auto"
)

func init() {
	// The UI thread must be the main OS thread (Cocoa requires it, Win32
	// requires the thread that created the windows). Locking in init
	// keeps the main goroutine on the main thread until Run.
	runtime.LockOSThread()
}

// Options configures Run and NewHost.
type Options struct {
	Config
	// AppID identifies the application to the desktop (see
	// platform.WindowOptions.AppID).
	AppID string
	// Window describes the main window: title, size, limits, state, icon,
	// placement, title bar and backdrop. The rest of what a window has is
	// elsewhere: its classes are Config.RootClass, its content Root and
	// what its close request does OnClose.
	Window WindowSpec
	// OnClose runs when the user asks to close the main window (the OS's
	// close button, a WindowClose control, WindowHandle.Close). Nil quits
	// the app.
	OnClose func(WindowHandle)
	// OnQuit runs when the user or the OS asks the app to quit
	// (platform.QuitRequestedEvent: macOS's Cmd+Q, the Dock's Quit, a
	// logout). Nil sends every open window a close request, as its close
	// button does (so without the main window's OnClose the app quits).
	OnQuit func()
	// Root is the content of the window, usually Component(App).
	Root Node
	// DevSave and DevRestore are the app's state outside the tree for
	// tela dev (tela.App.DevState): used only by a teladev build running
	// under tela dev, ignored otherwise (ADR-114).
	DevSave    func() ([]byte, error)
	DevRestore func([]byte) error
	// AppFonts are the app's fonts (tela.App.Fonts): Run makes them the
	// first families of its collection, before the installed fonts, and
	// returns an error before it opens a window when one cannot be used
	// (CheckFonts). Ignored when Config.Fonts is set.
	AppFonts []Font
	// AppHyphenation are the app's hyphenation dictionaries
	// (tela.App.Hyphenation): Run gives them to its collection (also to
	// Config.Fonts) and returns an error before it opens a window when one
	// cannot be used (CheckHyphenation).
	AppHyphenation []Hyphenation
	// Gamepads are the gamepads of the app; nil opens those of the system when
	// it asks for one. For package telatest.
	Gamepads *gamepad.Pads
	// ErrorLog receives platform errors (a failed Present). Nil means
	// stderr.
	ErrorLog io.Writer
	// Instrument turns the DevTools instrumentation (instrument.go) on
	// before the root mounts, so the elements built first have their
	// creation sites and build records; telatest.Instrument sets it.
	Instrument bool
	// StartLaunch is the app's own start for Desktop.StartLaunch, in place
	// of the process's (telatest.StartLaunch), and StartAtLogin whether
	// the desktop made it at login. Nil: the process's.
	StartLaunch  *platform.Launch
	StartAtLogin bool
	// Services are what the app has of its own in place of the process's, by
	// the keys of the packages that use them (Owner.Service): telatest's fake
	// audio devices. The map is not written afterwards.
	Services map[any]any
}

// Run opens a window on the platform's native backend (platform/auto),
// mounts opts.Root and runs the event loop on the calling goroutine,
// which must be the main goroutine (the package locks it to the main OS
// thread in its init). It returns when the app quits (closing the main
// window without Options.OnClose, or Quit; ARCHITECTURE section 15) or
// the platform fails, after unmounting every window.
//
// Without opts.Fonts, the text uses opts.AppFonts and then the installed system fonts, the
// generic families (system-ui, sans-serif, monospace, emoji...) resolved
// per operating system (ADR-244), or the default font set when the binary
// registers one (internal/stdfonts, in tests); Run reports on ErrorLog,
// once, when no font is installed at all (NoFontMessage). Without
// opts.Debug, the debug overlays are the ones TELA_DEBUG names (debug.go).
// opts.Dev (with TELA_DEV) also becomes the process default of dev mode,
// which the node constructors called outside any build check (devNow).
func Run(opts Options) error {
	defer crashRecover(PanicUI) // logtee.go: a panic goes to the crash reports, then on
	runtime.LockOSThread()
	prefetchGPU() // gpuhost.go
	if !devStateEnabled {
		// The system settings the first frame needs (the portal's on
		// Linux) are read beside the font index and the display
		// connection; NewHost's Settings waits for them, bounded.
		auto.Prefetch()
		defer auto.DropPrefetch() // when the app ends before a backend takes it
	}
	// The app's dev mode is the process default of the node constructors
	// (one app per process; ADR-085).
	devAny.Store(configDev(opts.Dev))
	fonts, err := runCollection(opts)
	if err != nil {
		return err
	}
	opts.Fonts = fonts
	if devStateEnabled {
		// tela dev: report a panic of the UI thread to the supervisor
		// and exit with status 2 (ADR-114).
		defer devRecover()
	}
	var b platform.Backend
	if devStateEnabled {
		// Under tela dev the backend is the supervisor's window, not a
		// native one; nil, nil when the process is not a tela dev child.
		if b, err = devBackend(&opts); err != nil {
			return err
		}
	}
	if b == nil {
		if b, err = auto.New(); err != nil {
			return err
		}
	}
	// Before any window opens: package desktop claims the single instance
	// (desktop.go); a second instance ends here, having forwarded its
	// launch.
	rs := RunStart{Backend: b, AppID: opts.AppID, Dev: configDev(opts.Dev), Log: errorLog(opts.ErrorLog)}
	rs.DevChild, rs.Reload = devChildState()
	if !runStartHooks(rs) {
		return nil
	}
	h, err := NewHost(b, opts)
	if err != nil {
		return err
	}
	running.Store(h) // drive.go
	// The renderer of the windows' frames: the CPU rasterizer, or the GPU
	// in a build that has it (gpuhost.go, ADR-281).
	h.openGPU()
	// The window's tree runs the functions given to Post, including the
	// ones posted before Run.
	stop := h.tree.ReceivePosts()
	stopStrings := h.WatchStrings() // labels.go: a new language reaches the backend
	if devStateEnabled {
		err = devRun(b, h)
	} else {
		err = b.Run(h)
	}
	stop()
	stopStrings()
	h.stopTimer()
	h.end()
	runEndHooks() // desktop.go: package desktop writes what it holds
	return err
}

// End ends a Host whose loop the caller ran itself (b.Run(h) on a Host of
// NewHost: a live test), as Run does after its own: the timer stops, the
// windows unmount and the GPU closes. The backend is not called.
func (h *Host) End() {
	h.stopTimer()
	h.end()
}

// end runs after the loop: the windows unmount, running the cleanups of
// their effects, without waking the loop, asking for frames or calling
// the backend (it is gone once Run returned).
func (h *Host) end() {
	h.ended = true
	for _, v := range h.views {
		v.tree.SetWake(nil)
		v.tree.SetRequestFrame(nil)
	}
	h.tree.Unmount() // the child windows close with it (window.go)
	h.tree.SetInstrument(false)
	h.closeGPU() // gpuhost.go: the windows' targets and the device
	h.closePads()
}

// SetInstrument turns the DevTools instrumentation (instrument.go) on or
// off in the trees of every window of the app; the windows opened while
// it is on are instrumented too. Call it on the UI thread.
func (h *Host) SetInstrument(on bool) {
	for _, v := range h.views {
		v.tree.SetInstrument(on)
	}
}

// Trees returns the trees of the app's open windows, the main window's
// first, then the others in the order they opened.
func (h *Host) Trees() []*Tree {
	out := make([]*Tree, len(h.views))
	for i, v := range h.views {
		out[i] = v.tree
	}
	return out
}

func errorLog(w io.Writer) io.Writer {
	if w == nil {
		return os.Stderr
	}
	return w
}

// Host connects the Trees of an app to its platform windows: it handles
// the backend's events (platform.Handler), runs the pipeline of a window
// on its frame events, rasterizes into a framebuffer it reuses per
// window, and presents. Frames are requested only when a tree has work
// (ARCHITECTURE section 8: no change, no frame). The main window is the
// Host's own; the windows of Window components are opened and closed by
// their trees (window.go).
type Host struct {
	backend platform.Backend
	// win and tree are the main window's.
	win  platform.Window
	tree *Tree
	log  io.Writer

	// main is the main window's view; views are the open windows, the
	// main window first, then the others in the order they opened.
	main  *winView
	views []*winView
	// ahead is what the visitor of a page did before the app was shown, nil
	// until it is taken, from readAhead (ahead.go).
	ahead     *aheadState
	readAhead func() aheadState
	// appID is the AppID of every window; onClose is Options.OnClose,
	// onQuit Options.OnQuit.
	appID   string
	onClose func(WindowHandle)
	onQuit  func()
	// start is Options.StartLaunch, startAtLogin Options.StartAtLogin.
	start        *platform.Launch
	startAtLogin bool
	// name is the title the main window opened with, and ownServices
	// Options.Services (owner.go).
	name        string
	ownServices map[any]any
	// quitters are the UseQuitRequest handlers of the app (closereq.go).
	quitters []*requestListener[QuitRequestEvent]
	// ended: Run's loop is over, the backend must not be called.
	ended bool
	// used is what InputUsed reports.
	used bool
	// firstDone: the functions of OnFirstCommit ran (logtee.go).
	firstDone bool
	// serial counts the windows opened (UseID prefixes of their trees).
	serial int
	// uiG is the UI thread's goroutine in dev mode (0 otherwise), for the
	// check of OpenURL and OpenPath.
	uiG uint64
	// later is work deferred to the next WakeEvent (a window that must not
	// close under its own tree's dispatch, window.go).
	later []func()
	// early are the app-scoped events that came before the main window's
	// first commit, delivered after it (desktop.go, appEvent).
	early []platform.Event
	// desk is package desktop's state (desktop.go), nil until used.
	desk *hostDesktop
	// services are the backend's OS services, read once on the UI thread
	// so that RunningServices can give them to any goroutine.
	services platform.Desktop
	// pads are the gamepads (gameinput.go): Options.Gamepads, or nil until a
	// GameFrame asks for one.
	padsMu sync.Mutex
	pads   *gamepad.Pads

	// FullFrames rasterizes every frame fully, as before damage tracking
	// (benchmarks and debugging).
	FullFrames bool
	// AfterFrame, when set, runs after each frame of the main window that
	// rasterized, presented or not (tests check the window's pixels
	// there).
	AfterFrame func()

	// gpu is the GPU renderer of the windows' frames in a build that has
	// one (gpuhost.go, ADR-281); empty otherwise.
	gpu hostGPU

	// texImp imports the memory of the app's textures into the GPU's
	// device (texture_buffer.go), nil without one; any goroutine, under
	// texMu. clockBase is the time of the backend's clock 0 (frameTime).
	texMu     sync.Mutex
	texImp    textureImporter
	texReady  <-chan struct{} // closed once texImp is set, nil when it is
	clockBase time.Time
	// texHooks is what a test harness attaches to the app's textures
	// (texture_testhook.go), nil outside tests; set before the first frame.
	texHooks textureHooker

	// timer wakes the loop at timerAt (backend clock) for the gesture
	// arenas (a long press); nil when nothing waits.
	timerMu sync.Mutex
	timer   *time.Timer
	timerAt time.Duration
	// timerFired: the timer woke the loop already.
	timerFired bool
}

// NewHost creates the main window on backend b and mounts opts.Root in a
// new Tree. Pass the Host to b.Run.
func NewHost(b platform.Backend, opts Options) (*Host, error) {
	spec := opts.Window
	checkWindowSpec("tela.App", "", &spec)
	wo := spec.options(opts.AppID, nil)
	win, err := b.NewWindow(wo)
	if err != nil {
		return nil, err
	}
	cfg := opts.Config
	cfg.setSystem(b.Settings())
	if cfg.Debug == 0 {
		// TELA_DEBUG selects overlays unless the options say otherwise
		// (DebugOff). A malformed value is reported once and its valid
		// flags still apply.
		var err error
		if cfg.Debug, err = DebugFromEnv(); err != nil {
			fmt.Fprintln(errorLog(opts.ErrorLog), "tela:", err)
		}
	}
	t := NewTree(cfg)
	if opts.Instrument {
		t.SetInstrument(true)
	}
	if devStateEnabled {
		t.devAdoptSeed() // tela dev: the state given to SetDevSeed (ADR-113)
	}
	// The frame clock drives the tree from its first frame on, so the
	// animations its first builds start (UseSpring) wait for it instead
	// of jumping to their targets as in a tree without a clock (Render).
	t.anim.driven = true
	// The log keeps its errors in the main tree's log while it is
	// instrumented (instrument_log.go).
	log := insHostLog{w: hostLog(errorLog(opts.ErrorLog)), t: t}
	h := &Host{backend: b, win: win, tree: t, log: log, name: opts.Window.Title, ownServices: opts.Services, appID: opts.AppID, onClose: opts.OnClose, onQuit: opts.OnQuit, services: b.Desktop(), start: opts.StartLaunch, startAtLogin: opts.StartAtLogin, readAhead: aheadInput, pads: opts.Gamepads}
	if t.dev {
		h.uiG = goid()
	}
	// labels.go: the texts the backend shows itself.
	h.syncStrings()
	t.chrome.buttons = b.Settings().TitleBarButtons // the fallback title bar (chrome.go)
	h.main = h.newView(win, t, nil, &spec, wo)
	h.views = []*winView{h.main}
	h.setDesktopFonts(b.Settings()) // fonts.go
	h.watchFonts()
	t.SetWake(b.Wake)
	t.SetClipboard(b.Clipboard())
	// The window has keyboard focus from its first FocusEvent on.
	t.SetWindowFocused(false)
	if len(spec.Icon) > 0 {
		win.SetIcon(spec.Icon)
	}
	if l, ok := win.(tabLeaver); ok {
		t.tabLeaves = l.TabLeaves()
	}
	t.Mount(opts.Root)
	t.windowStateValue()
	// The first frame follows the window's first ConfigureEvent.
	t.SetRequestFrame(win.RequestFrame)
	return h, nil
}

// Tree returns the main window's tree.
func (h *Host) Tree() *Tree { return h.tree }

// Window returns the main window.
func (h *Host) Window() platform.Window { return h.win }

// Presents returns the number of frames presented in the main window.
func (h *Host) Presents() int { return h.main.presents }

// HandleEvent implements platform.Handler. After each event, the windows
// that get no frames commit the work it left them (paused.go), and the
// windows with an active accessibility bridge send it what changed
// (access.go).
func (h *Host) HandleEvent(w platform.Window, e platform.Event) {
	h.handle(w, e)
	h.commitPaused()
	h.releaseEarly()       // desktop.go: app-scoped events from before the first commit
	h.releaseFirstCommit() // logtee.go: the functions of OnFirstCommit
	h.syncAccess()         // access.go: the accessibility bridges' updates
}

// handle handles one event of the backend.
func (h *Host) handle(w platform.Window, e platform.Event) {
	switch e := e.(type) {
	case platform.WakeEvent:
		// State setters or the gesture timer woke the loop: apply the
		// updates of every window's tree, which requests a frame of the
		// windows whose components must build, and let a long press that
		// is due fire.
		if len(h.later) > 0 {
			later := h.later
			h.later = nil
			for _, f := range later {
				f()
			}
		}
		for i := 0; i < len(h.views); i++ {
			vt := h.views[i].tree
			if ins := vt.ins; ins != nil {
				d := ins.prof.spanBegin(PhaseInput) // the frame profile (instrument_prof.go)
				vt.ApplyUpdates()
				ins.prof.spanEnd(d)
				continue
			}
			vt.ApplyUpdates()
		}
		h.tick(h.backend.Now())
		return
	case platform.SettingsEvent:
		h.setDesktopFonts(e.Settings) // fonts.go
		for i := 0; i < len(h.views); i++ {
			h.views[i].tree.SetSystemSettings(e.Settings)
		}
		return
	case platform.NotificationEvent, platform.TrayEvent, platform.ShortcutEvent, platform.ShortcutStatusEvent, platform.LaunchEvent,
		platform.AppMenuEvent, platform.MediaSessionEvent, platform.HistoryEvent:
		h.appEvent(e) // package desktop's listeners (desktop.go)
		return
	case platform.QuitRequestedEvent:
		h.quitRequested() // window.go
		return
	}
	v := h.main
	if w != v.win {
		if v = h.viewOf(w); v == nil {
			return // a closed window
		}
	}
	t := v.tree
	if ins := t.ins; ins != nil && inputEvent(e) {
		d := ins.prof.spanBegin(PhaseInput) // the frame profile (instrument_prof.go)
		defer ins.prof.spanEnd(d)
	}
	switch e := e.(type) {
	case platform.ConfigureEvent:
		// A FrameEvent follows every ConfigureEvent.
		v.configured, v.sized = true, true
		if s := e.Metrics.Size; s.W > 0 && s.H > 0 {
			// An empty size is a window the OS does not show (Win32 reports
			// a minimized window's client area as 0x0): the tree keeps the
			// last size, which its commits without frames lay out at.
			t.SetViewport(gfx.Size{W: s.W, H: s.H})
		}
		t.SetScale(float32(e.Metrics.Scale))
		v.setInsets(e.Metrics.Safe, e.Metrics.Keyboard)
		v.notePlacement(e.Metrics.Size)
		v.placementMoved()
	case platform.InsetsEvent:
		v.setInsets(e.Safe, e.Keyboard)
	case platform.WindowStateEvent:
		v.os, v.opening = e.State, false
		if e.State.Minimized {
			v.dropGPU() // gpuhost.go: a minimized window holds no target
		}
		v.notePlacement(platform.Size{})
		v.placementMoved()
		v.syncCanvas() // a Transparent window the OS shows opaque, or again with alpha
		v.syncState()
		h.syncTexturesOn()
		h.dropPausedPictures()
	case platform.FrameEvent:
		// The state of a new window comes before its first frame, if
		// it comes at all (an OS that refused to maximize sends none).
		v.opening = false
		ins := t.ins
		var span int
		if ins != nil {
			ins.prof.frameEvent() // the frame profile (instrument_prof.go)
			span = ins.prof.spanBegin(PhaseAnimate)
		}
		if len(t.tex.views) > 0 {
			t.startTextureFrame(h.frameTime(e)) // Texture.NextFrame
		}
		h.tick(e.Time)
		// Phase 2 of the pipeline: scroll animations, flings and fades
		// advance with the frame clock.
		t.Animate(e.Time)
		if ins != nil {
			ins.prof.spanEnd(span)
		}
		h.frame(v, e.Time)
		if v == h.main && h.ahead != nil && h.ahead.click != nil {
			h.pressAhead()
		}
		t.paceTextures() // a frame that painted nothing
		if devStateEnabled {
			if v == h.main {
				devAfterFrame(h) // tela dev: the state report
			}
			if t.ins != nil {
				devToolsFrame(h) // tela dev: the tools socket's frames and logs (ADR-299)
			}
		}
		h.updateCursor(v)
		h.syncTextInput(v)
		v.syncEditMenu()
		h.syncRegions(v)
		h.armTimer()
	case platform.PointerEvent:
		if e.Action == platform.PointerDown {
			h.takeAhead(v) // the keyboard is the app's from now on
		}
		// A long press due before the event fires first.
		h.tick(e.Time)
		if h.cut(v, e.Action == platform.PointerDown, e.Time) {
			return
		}
		t.HandlePointer(e)
		h.used = t.inputUsed
		h.updateCursor(v)
		h.syncTextInput(v)
		h.armTimer()
	case platform.PointerLockEvent:
		t.HandlePointerLock(e)
		h.updateCursor(v)
		h.syncTextInput(v)
		if t.lock.on {
			h.syncRegions(v)
		}
		h.armTimer()
	case platform.CaptionClickEvent:
		// A click the OS took in a caption region: a press outside the
		// open overlays (overlay.go, ADR-252). Pick mode keeps it from the
		// app, as it keeps the pointer (instrument_pick.go).
		h.tick(e.Time)
		if h.cut(v, false, e.Time) || t.Picking() {
			return
		}
		t.HandleCaptionClick(e)
		h.updateCursor(v)
		h.syncTextInput(v)
		h.armTimer()
	case platform.ScrollEvent:
		h.tick(e.Time)
		if h.cut(v, false, e.Time) {
			return
		}
		t.HandleScroll(e)
		h.used = t.inputUsed
		h.updateCursor(v)
		h.armTimer()
	case platform.KeyEvent:
		if h.cut(v, false, e.Time) {
			return
		}
		t.HandleKey(e)
		h.used = t.inputUsed
		h.updateCursor(v)
		h.syncTextInput(v)
		h.armTimer()
	case platform.IMEEvent:
		if h.cut(v, false, h.backend.Now()) {
			return
		}
		t.HandleIME(e)
		h.syncTextInput(v)
		h.armTimer()
	case platform.IMESessionEvent:
		t.HandleIMESession(e.Active)
		h.syncTextInput(v)
		h.armTimer()
	case platform.FocusEvent:
		v.focused = e.Focused
		t.SetWindowFocused(e.Focused)
		v.syncState()
		h.syncTextInput(v)
		h.armTimer()
	case platform.DragEvent:
		if len(h.views) > 1 && h.modalOf(v) != nil {
			// A modal child window blocks v: it refuses drags, as it
			// takes no input.
			t.RefuseDrag()
			if e.Action != platform.DragLeave {
				v.win.SetDropEffect(platform.DropNone)
			}
			return
		}
		effect, types := t.HandleDrag(e)
		if e.Action != platform.DragLeave {
			v.win.SetDropEffect(effect, types...)
		}
		h.updateCursor(v)
		h.syncTextInput(v)
		h.armTimer()
	case platform.MenuEvent:
		h.windowEvent(v, e) // package desktop's menu bars (desktop.go)
		h.updateCursor(v)
		h.syncTextInput(v)
		h.armTimer()
	case platform.DragDoneEvent:
		t.HandleDragDone(e.Effect)
		h.updateCursor(v)
		h.syncTextInput(v)
		h.armTimer()
	case platform.CloseRequestedEvent:
		h.closeRequested(v)
	case platform.AccessibilityEvent:
		h.setAccessActive(v, e.Active) // access.go
	case platform.AccessActionEvent:
		if h.cut(v, false, h.backend.Now()) {
			return
		}
		h.accessAction(v, e)
		h.updateCursor(v)
		h.syncTextInput(v)
		h.armTimer()
	}
}

// inputEvent reports the window events whose handling the frame profile
// charges to PhaseInput: the user's input.
func inputEvent(e platform.Event) bool {
	switch e.(type) {
	case platform.PointerEvent, platform.CaptionClickEvent, platform.ScrollEvent, platform.KeyEvent,
		platform.IMEEvent, platform.IMESessionEvent, platform.DragEvent, platform.DragDoneEvent,
		platform.MenuEvent, platform.AccessActionEvent, platform.PointerLockEvent:
		return true
	}
	return false
}

// tick lets the gesture arenas act on the deadlines at or before now (a
// long press), then arms the timer for the next one.
func (h *Host) tick(now time.Duration) {
	for i := 0; i < len(h.views); i++ {
		v := h.views[i]
		v.past = 0
		if at, ok := v.tree.NextDeadline(); ok && at <= now {
			v.tree.TickGestures(now)
			h.updateCursor(v)
			if at, ok := v.tree.NextDeadline(); ok && at <= now {
				v.past = now
			}
		}
		if v.fbTrimAt != 0 && v.fbTrimAt <= now {
			v.trimFramebuffer()
		}
		if v.rasterTrimAt != 0 && v.rasterTrimAt <= now {
			v.rasterTrimAt = 0
			v.tree.TrimRaster(&v.renderer)
		}
	}
	h.gpuTick(now) // gpuhost.go: the trim of the GPU renderer's memory
	h.armTimer()
}

// nextDeadline returns the earliest deadline of the windows' trees, of
// the trims of their framebuffers (trimFramebuffer) and renderers
// (Tree.TrimRaster; the GPU renderer's, gpuhost.go), and of the commits
// that windows without frames wait for (paused.go). A deadline that came and
// still stands waits for a frame (winView.past): it does not hide the later
// ones, since a window without frames may keep it for hours.
func (h *Host) nextDeadline() (at time.Duration, ok bool) {
	if d := h.gpuTrimAt(); d != 0 {
		at, ok = d, true
	}
	for _, v := range h.views {
		if d, has := v.tree.nextDeadline(v.past); has && (!ok || d < at) {
			at, ok = d, true
		}
		if d := v.fbTrimAt; d != 0 && (!ok || d < at) {
			at, ok = d, true
		}
		if d := v.rasterTrimAt; d != 0 && (!ok || d < at) {
			at, ok = d, true
		}
	}
	// A commit due now runs after the event being handled (commitPaused):
	// only a later one needs the timer.
	if d, has := h.PausedWork(); has && d > h.backend.Now() && (!ok || d < at) {
		at, ok = d, true
	}
	return at, ok
}

// armTimer arms one wake-up for the gesture arenas' next deadline (or the
// next paced commit of a window without frames, or the trim of a
// framebuffer or of a renderer's scratch memory), or stops the timer when nothing waits (an idle app has no timer). The
// platform layer has no timer API: a goroutine timer calls Wake, and the
// WakeEvent compares the deadline with the backend clock, so a timer that
// fires early only re-arms.
func (h *Host) armTimer() {
	at, ok := h.nextDeadline()
	h.timerMu.Lock()
	defer h.timerMu.Unlock()
	if !ok {
		if h.timer != nil {
			h.timer.Stop()
			h.timer = nil
		}
		return
	}
	if h.timer != nil && h.timerAt == at && !h.timerFired {
		return
	}
	if h.timer != nil {
		h.timer.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(max(at-h.backend.Now(), 0), func() {
		h.timerMu.Lock()
		if h.timer == timer {
			h.timerFired = true
		}
		h.timerMu.Unlock()
		h.backend.Wake()
	})
	h.timer, h.timerAt, h.timerFired = timer, at, false
}

// stopTimer stops the gesture timer.
func (h *Host) stopTimer() {
	h.timerMu.Lock()
	defer h.timerMu.Unlock()
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
}

// TimerArmed reports whether the host waits for a gesture deadline or a
// paced commit of a window without frames, and when (backend clock).
func (h *Host) TimerArmed() (at time.Duration, ok bool) {
	h.timerMu.Lock()
	defer h.timerMu.Unlock()
	return h.timerAt, h.timer != nil
}

// syncTextInput gives window v the text input state of its tree's
// focused text field (Tree.TextInput): nil first when the field changed,
// so the IME restarts its session for the new field (ADR-068), and a
// reset when core finished a composition itself. Backends ignore equal
// states.
func (h *Host) syncTextInput(v *winView) {
	key, st, reset := v.tree.TextInput()
	if key != v.imeField {
		if v.imeField != nil {
			v.win.SetTextInput(nil)
		}
		v.imeField = key
	} else if reset && st != nil {
		v.win.ResetTextInput()
	}
	v.win.SetTextInput(st)
}

// updateCursor sets window v's cursor when its tree's changed. While the
// mouse is locked there is none to see.
func (h *Host) updateCursor(v *winView) {
	if v.tree.lock.on {
		return
	}
	if c := v.tree.Cursor(); c != v.cursor {
		v.cursor = c
		v.win.SetCursor(c)
	}
}

// syncRegions gives window v the hit regions of its custom title bar
// (winregion.go) after a frame that ran the pipeline, when they changed.
// A tree without title bar props costs one comparison.
func (h *Host) syncRegions(v *winView) {
	t := v.tree
	if t.reg.n == 0 && len(v.regions) == 0 {
		return
	}
	pick := t.Picking() || t.lock.on
	if f := t.stats.Frames; v.regInit && f == v.regFrame && pick == v.regPick {
		return
	}
	v.regInit, v.regFrame, v.regPick = true, t.stats.Frames, pick
	out := v.regBuf[:0]
	if !pick {
		// Pick mode sends none: a press on the title bar picks what is
		// there instead of moving the window (instrument_pick.go). Nor does
		// a lock of the mouse, whose presses are the locked element's.
		out = t.hitRegions(out)
	}
	v.regBuf = out
	if platform.EqualHitRegions(out, v.regions) {
		return
	}
	v.regions = append(v.regions[:0], out...)
	if len(v.regions) == 0 {
		v.win.SetHitRegions(nil)
		return
	}
	v.win.SetHitRegions(v.regions)
}

// scheduleRasterTrim sets when the renderer of window v is trimmed
// (Tree.RasterTrimAt), after each frame: RasterSettle after a frame that
// left nothing pending, unless a frame comes first (one timer wake-up
// after the last frame; none while frames come). A later deadline needs no
// new timer: one that fires early re-arms.
func (h *Host) scheduleRasterTrim(v *winView) {
	now := h.backend.Now()
	at := v.tree.RasterTrimAt(&v.renderer, now)
	was := v.rasterTrimAt
	v.rasterTrimAt = at
	if h.gpuScheduleTrim(now) || (was == 0) != (at == 0) {
		h.armTimer()
	}
}

// fbSettle is how long the size of a window must stay the same before
// its framebuffer, which a resize left with more room than the size needs,
// is trimmed to the size (trimFramebuffer).
const fbSettle = 500 * time.Millisecond

// resizeFramebuffer returns a framebuffer of size size. The first one (fb
// nil) has exactly the room it needs. A later one reuses the pixel memory
// of fb when it is large enough and less than twice what size needs, and
// a new one gets a quarter more room, so that an interactive resize does
// not allocate one on every frame; the host trims it once the size
// settles (trimFramebuffer). Its pixels are left as they are: the frame
// after a resize is rasterized in full, which clears them (rasterizeApp),
// and Present copies out of the framebuffer and never retains it
// (platform.Window), so no backend still reads the old one.
func resizeFramebuffer(fb *image.RGBA, size image.Point) *image.RGBA {
	n := 4 * size.X * size.Y
	var pix []byte
	switch {
	case fb == nil:
		pix = make([]byte, n)
	case fb.Pix == nil: // the GPU's frames need none (needPixels)
	case n <= cap(fb.Pix) && cap(fb.Pix) < 2*n:
		pix = fb.Pix[:n]
	default:
		pix = make([]byte, n, n+n/4)
	}
	return &image.RGBA{Pix: pix, Stride: 4 * size.X, Rect: image.Rectangle{Max: size}}
}

// trimFramebuffer gives the framebuffer of window v exactly the room its
// size needs, copying its pixels (the previous frame, which the next
// frame's damage is rasterized over), once its size has not changed for
// fbSettle: the end of an interactive resize, or a single resize.
func (v *winView) trimFramebuffer() {
	v.fbTrimAt = 0
	if fb := v.fb; fb != nil && cap(fb.Pix) != len(fb.Pix) {
		pix := make([]byte, len(fb.Pix)) // not bytes.Clone: append rounds the capacity up
		copy(pix, fb.Pix)
		v.fb = &image.RGBA{Pix: pix, Stride: fb.Stride, Rect: fb.Rect}
	}
}

// frame runs window v's pipeline, rasterizes at the window's scale when
// anything changed, presents, and then runs the passive effects
// (UseEffect). now is the frame clock of the FrameEvent. With debug
// overlays on (debug.go), a frame also runs when only an overlay changed,
// and the next one is requested while an overlay needs it.
func (h *Host) frame(v *winView, now time.Duration) {
	m := v.win.Metrics()
	phys := m.Physical()
	if phys.X <= 0 || phys.Y <= 0 {
		return
	}
	t := v.tree
	var kind DebugFrameKind
	var start time.Duration
	if dbg := t.Debug(); dbg != 0 {
		if dbg&DebugFPS != 0 {
			start = t.DebugNow()
		}
		defer func() {
			if dbg&DebugFPS != 0 {
				t.DebugRecordFrame(now, t.DebugNow()-start, kind)
			}
			if t.DebugWantsFrame() {
				v.win.RequestFrame()
			}
		}()
	}
	t.SetScale(float32(m.Scale))          // box edges snap to device pixels
	defer func() { v.committed = true }() // after the effects below
	defer func() {
		if len(t.lay.pics) > 0 {
			t.picturesShown(h.backend.Now())
		}
	}()
	_, changed := t.Frame()
	defer t.FlushEffects()
	if h.awaitsFonts(v) { // fonts.go
		v.stale = true // the frame after the wait draws everything
		return
	}
	if h.takeAhead(v) {
		t.Frame() // the first frame shows it, without a wait for its fonts
	}
	full := false
	if want := image.Rect(0, 0, phys.X, phys.Y); v.fb == nil || v.fb.Rect != want {
		v.fb = resizeFramebuffer(v.fb, want.Max)
		changed, full = true, true
		v.fbTrimAt = 0
		if cap(v.fb.Pix) != len(v.fb.Pix) {
			v.fbTrimAt = h.backend.Now() + fbSettle
			h.armTimer()
		}
	}
	if m.Scale != v.scale {
		v.scale = m.Scale
		changed, full = true, true
	}
	if v.stale {
		// The tree committed without frames (paused.go) since fb was
		// rasterized: fb is brought to the current frame whole.
		v.stale = false
		changed, full = true, true
	}
	if !changed && !v.configured && !t.DebugPending() && !h.presentOwed(v) {
		h.scheduleRasterTrim(v) // the frame that ends an animation may draw nothing new
		v.tellBarColors(noDamage)
		return // nothing new to show
	}
	// The framebuffer keeps the previous frame: only the damage is
	// rasterized (layer.go), and presented. The first Present after a
	// ConfigureEvent is full for the platform anyway. rasterize is
	// Tree.RasterizeFrame, or the GPU's frame, read back into the
	// framebuffer or kept on the device for a window presented without a
	// copy (gpuhost.go); present is Window.Present, or that window's
	// PresentDmabuf.
	d := h.rasterize(v, full || h.FullFrames)
	h.scheduleRasterTrim(v)
	if t.Debug() != 0 {
		switch app := t.LastDamage(); {
		case app.Full:
			kind = DebugFrameFull
		case !app.Empty():
			kind = DebugFrameIncremental
		}
	}
	if h.AfterFrame != nil && v == h.main {
		defer h.AfterFrame()
	}
	var damage []image.Rectangle
	if !v.configured {
		if d.Empty() && !h.presentOwed(v) {
			v.tellBarColors(noDamage)
			return // nothing visible changed
		}
		damage = d.Changed()
	}
	v.configured = false
	var shown bool
	var err error
	if ins := t.ins; ins != nil {
		span := ins.prof.spanBegin(PhasePresent) // the frame profile (instrument_prof.go)
		shown, err = h.present(v, d, damage)
		ins.prof.spanEnd(span)
	} else {
		shown, err = h.present(v, d, damage)
	}
	if err != nil {
		fmt.Fprintln(h.log, "tela: present:", err)
		return
	}
	if shown {
		v.presents++
		t.texturesPresented()
		v.tellBarColors(damage)
	}
}

// frameTime returns the FrameTime of the frame e. The times of an app's
// frames differ as their backend times do.
func (h *Host) frameTime(e platform.FrameEvent) FrameTime {
	if h.clockBase.IsZero() {
		h.clockBase = time.Now().Add(-h.backend.Now())
	}
	return FrameTime{Time: h.clockBase.Add(e.Time), Refresh: e.Refresh}
}

// syncTexturesOn tells the textures and the canvases of the windows, after
// one was hidden, minimized or shown again (its child windows with it),
// whether they are on screen.
func (h *Host) syncTexturesOn() {
	for _, v := range h.views {
		v.tree.syncTexturesOn()
		if v.tree.cnv != nil {
			v.tree.cnv.syncOn()
		}
	}
}

// FramePixels returns the pixels of the last frame rasterized for window
// w: the Host's own framebuffer, valid until the window's next frame and
// not to be modified. A window the GPU presents without a copy has its
// frame read back for the call. It returns nil before the window's first
// frame, while it is hidden, and when such a window's frame is gone from
// the device (minimized). For what looks at a window's pixels outside the
// frame's own path (AfterFrame, tests).
func (h *Host) FramePixels(w platform.Window) *image.RGBA {
	v := h.viewOf(w)
	if v == nil || v.fb == nil || !v.syncPixels(v.fb.Rect) {
		return nil
	}
	return v.fb
}

// NeedsFrame reports that a frame must still render: a ConfigureEvent
// arrived whose frame did not run yet, in any window that gets frames (the
// platform paces neither hidden nor minimized windows: their frame waits
// until they are shown; their builds and effects do not, see PausedWork).
func (h *Host) NeedsFrame() bool {
	for _, v := range h.views {
		if v.configured && !v.hidden && !v.os.Minimized && !v.os.Suspended {
			return true
		}
	}
	return false
}
