package telatest

import (
	"fmt"
	"image"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/audio/system"
	camera "github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/gamepad"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/headless"
	"github.com/kuronosu/tela/internal/semantics"
	"github.com/kuronosu/tela/internal/testutil/damagesample"
)

// Stats counts the work of the app's tree since it was mounted: frames,
// component builds and skipped builds, style, layout and paint passes. A
// test uses the difference between two readings to assert how narrow an
// update was. Layouts counts layout phases, including the empty ones of a
// frame that only restyled (a color change), so "nothing was laid out
// again" is asserted on LaidOut, the boxes laid out, and Shapes and Breaks
// for text.
type Stats = core.Stats

// idPrefix starts the strings of tela.UseID in mounted apps, so they do
// not depend on how many trees the process made before.
const idPrefix = "tt-"

// App is a UI mounted in a headless window: Tela's real pipeline and event
// dispatch with a window that is a record in memory and a clock that only
// moves when the app waits or the test calls [App.Advance].
//
// Actions and expectations settle the app first: they apply the pending
// state updates and run frames, advancing the clock to each frame, until
// nothing is dirty and no animation or scroll fling is running. A held
// pointer's long-press timer, and the fade of overlay scrollbars, fire only
// when the clock reaches them, with [App.Advance] or while an expectation
// waits.
//
// An App must be used from the goroutine of its test; the state setters
// and tela.Post may be called from any goroutine.
type App struct {
	tb      testing.TB
	cfg     config
	backend *headless.Backend
	host    *core.Host
	// win and tree are the window this App is scoped to and its tree: the
	// main window's for the App Mount returns, another window's for the
	// ones [App.Windows] returns (window.go).
	win  *headless.Window
	tree *core.Tree
	// sh is the state shared by the App of every window of the app.
	sh *appShared

	// The pointer of this window: its last position, whether it ever
	// entered the window, and the buttons held.
	pos    platform.Point
	hasPos bool
	held   platform.Buttons
	// keys are those that KeyDown holds.
	keys map[platform.KeyCode]bool
	// mods are the modifiers among them, or those of Modifiers during a click or a
	// drag.
	mods platform.Modifiers

	fingers int // handed out by Finger

	// dev is whether the tree runs in dev mode (the options and
	// TELA_DEV).
	dev bool

	// The damage check's sampling (internal/testutil/damagesample): it
	// compares every damageEvery-th frame, counted in damageFrames;
	// damageOwed is set while the last frame drawn was not compared.
	damageEvery, damageFrames int
	damageOwed                bool
}

// appShared is what the windows of one app share: the end of the app, the
// settling state and the dev messages.
type appShared struct {
	// root is the component the app was mounted with (print.go).
	root tela.Component
	stop func() // ends the delivery of tela.Post
	// stopStrings ends the host's following of the app's language (ADR-251).
	stopStrings func()
	// closed: the app ended (App.Close, or quit); quit: it ended because
	// the app quit (tela.Quit, or the main window's close policy).
	closed, quit bool
	// busy: the last settle gave up waiting for the app to go quiet.
	busy bool
	// views are the App of each window, so that a window is always the
	// same *App (and keeps its pointer state).
	views map[*headless.Window]*App

	mu    sync.Mutex // guards logs and warns (dev messages may come from any goroutine)
	logs  []string   // dev errors
	warns []string   // dev warnings

	// damage is the App whose frames CheckDamage compares (the main
	// window's), when it compares only some of them (damagesample).
	damage *App

	// tex is what the app's textures report to the test (texture.go).
	tex *texState

	// audio is where the app plays and captures (audio.go).
	audio *audioState

	// cams is the cameras of the computer (camera.go).
	cams *camera.Fake

	// pads are the gamepads (gamepad.go), and padID the last one connected.
	pads  *gamepad.Pads
	padID gamepad.ID
}

// Mount shows root in a headless window and returns the running app. The
// window starts focused, so key events reach the focused element; it is
// unmounted when the test ends, running the cleanups of its effects. root
// is a node or a component: a struct component value, or a function
// component through its public wrapper, a function that returns its
// tela.C or tela.CP node (or use [MountFunc]). A [tela.Preview]'s Theme
// and ColorScheme apply after the options, as in `tela snapshot`.
//
//	app := telatest.Mount(t, Counter(), telatest.Size(400, 300))
//	app := telatest.Mount(t, Card{Title: "Inbox"})
//
// Mount makes the app receive the functions given to tela.Post, and the
// calls that act on the running app (tela.SetColorScheme, tela.SetTheme,
// tela.Quit, package desktop's). Apps of parallel tests each get the
// ones made on their test's goroutine (their handlers, effects and
// timers, and the test itself) and by their tela.UseGo goroutines; any
// other goroutine's go to the app mounted last, so an app that posts
// from such a goroutine (a plain go statement, a time.AfterFunc) belongs
// in a test that does not run in parallel.
//
// The windows a tela.Window opens are opened in the headless backend too,
// by a fake window manager. The returned App is scoped to the main window;
// [App.Windows], [App.Window] and [App.WaitForWindow] give an App scoped
// to each of the others, with the same queries, actions, snapshots and
// goldens (see "Windows" in the package documentation).
func Mount(tb testing.TB, root tela.Component, opts ...Option) *App {
	tb.Helper()
	cfg := newConfig(withPreview(root, opts))
	if err := cfg.validate(); err != nil {
		tb.Fatalf("telatest: %v", err)
	}
	rootNode, err := rootOf(root)
	if err != nil {
		tb.Fatalf("telatest: Mount: %v", err)
	}
	a := &App{tb: tb, cfg: cfg, dev: cfg.devMode(), sh: &appShared{root: root, views: map[*headless.Window]*App{}, tex: newTexState(), audio: newAudioState(cfg), cams: newCameras(cfg)}}
	size := platform.Size{W: cfg.width, H: cfg.height}
	a.backend = headless.New(headless.Options{
		Size:     size,
		Scale:    cfg.scale,
		Safe:     cfg.insets.safe(),
		Keyboard: cfg.insets.Keyboard,
		Screen:   cfg.screen,
		Settings: cfg.systemSettings(),

		NoServerDecorations: cfg.noServerDeco,
		TitleBarControls:    cfg.titleBarControls(),
		NoCompositing:       cfg.noCompositing,
		Screens:             cfg.monitors,
		History:             cfg.url,
	})
	if hs, _ := headlessServices(cfg.unsupported); len(hs) > 0 {
		a.backend.SetUnsupported(hs...)
	}
	// The headless trash moves what the app trashes into a temporary
	// folder (App.Trashed), never the user's trash. It is made with the first
	// file rather than with tb.TempDir, which a testing.TB of the caller's may
	// lack, and beside its folders, as a file is not moved to another file system.
	var trash atomic.Pointer[string]
	a.backend.SetTrashDir(sync.OnceValues(func() (string, error) {
		dir, err := os.MkdirTemp(os.Getenv("GOTMPDIR"), "telatest-trash-")
		if err == nil {
			trash.Store(&dir)
		}
		return dir, err
	}))
	tb.Cleanup(func() {
		if dir := trash.Load(); dir != nil {
			os.RemoveAll(*dir)
		}
	})
	a.sh.pads = gamepad.NewFake(func() time.Time { return time.Unix(0, int64(a.backend.Now())) })
	cc := cfg.coreConfig()
	cc.IDPrefix = idPrefix
	cc.Log = a.log
	cc.Warn = a.warn
	copts := cfg.win.coreOptions()
	copts.Config = cc
	copts.Window.Width, copts.Window.Height = cfg.width, cfg.height
	copts.Root = rootNode
	copts.Instrument = cfg.instrument
	copts.StartLaunch, copts.StartAtLogin = cfg.start, cfg.startAtLogin
	copts.Services = map[any]any{system.Key: a.sh.audio.sys, camera.Key: a.sh.cams}
	copts.Gamepads = a.sh.pads
	copts.ErrorLog = testWriter{tb}
	if copts.Window.Title == "" {
		copts.Window.Title = "telatest"
	}
	host, err := core.NewHost(a.backend, copts)
	if err != nil {
		tb.Fatalf("telatest: cannot create the headless window: %v", err)
	}
	a.host, a.tree = host, host.Tree()
	a.win = host.Window().(*headless.Window)
	a.setupTextures()
	if cfg.checkDamage {
		host.AfterFrame = a.checkDamage
		if a.damageEvery = damagesample.Every(tb); a.damageEvery > 1 {
			a.sh.damage = a
		}
	}
	a.sh.views[a.win] = a
	if !cfg.win.hidden {
		a.win.SetFocused(true) // a hidden window is not the active one; Show activates it
	}
	a.sh.stop = a.tree.ReceivePosts()
	a.sh.stopStrings = host.WatchStrings() // what tela.Run does: a new language reaches the backend
	// The cleanup forgets the app once it has run: the testing package
	// keeps a parallel test's cleanups until the whole run ends, and an
	// App holds its windows' framebuffers.
	open := a
	tb.Cleanup(func() {
		if c := open; c != nil {
			open = nil
			c.Close()
		}
	})
	a.settleAfter()
	return a
}

// checkDamage compares the window with a full rendering of the tree
// ([CheckDamage]) when the tree has nothing left to draw.
func (a *App) checkDamage() {
	tr := a.tree
	if tr.Dirty() || tr.Debug() != 0 {
		return // the window shows an older state than the tree, or overlays
	}
	if a.damageEvery > 1 {
		// A test of this repository under -short (damagesample): every
		// damageEvery-th frame, and the last one when the app closes.
		if a.damageFrames++; a.damageFrames%a.damageEvery != 0 {
			a.damageOwed = true
			return
		}
		a.damageOwed = false
	}
	a.compareDamage()
}

// checkOwedDamage compares the last frame with a full rendering if the
// sampled damage check skipped it.
func (a *App) checkOwedDamage() {
	m := a.sh.damage
	if m == nil || !m.damageOwed {
		return
	}
	m.damageOwed = false
	if tr := m.tree; !tr.Dirty() && tr.Debug() == 0 {
		m.compareDamage()
	}
}

// compareDamage fails the test on the first pixel of the window that
// differs from a full rendering of the tree.
func (a *App) compareDamage() {
	tr := a.tree
	got := a.win.Frame()
	want := tr.Rasterize(tr.ReferenceFrame(false), tr.Scale())
	if got == nil || got.Rect != want.Rect {
		a.tb.Fatalf("telatest: damage check: the window holds %v, a full rendering %v", got.Bounds(), want.Rect)
	}
	for y := got.Rect.Min.Y; y < got.Rect.Max.Y; y++ {
		g := got.Pix[got.PixOffset(0, y):][:4*got.Rect.Dx()]
		w := want.Pix[want.PixOffset(0, y):][:4*want.Rect.Dx()]
		if string(g) == string(w) {
			continue
		}
		for i := range g {
			if g[i] != w[i] {
				x := got.Rect.Min.X + i/4
				a.tb.Fatalf("telatest: damage check: pixel (%d, %d) is %v in the window, %v in a full rendering (last damage %+v)",
					x, y, got.RGBAAt(x, y), want.RGBAAt(x, y), tr.LastDamage())
			}
		}
	}
}

// testWriter sends the host's error log (a failed present) to the test log.
type testWriter struct{ tb testing.TB }

// Write logs p as part of the test's output; it makes testWriter an
// io.Writer for the host's error log.
func (w testWriter) Write(p []byte) (int, error) {
	w.tb.Logf("%s", strings.TrimRight(string(p), "\n"))
	return len(p), nil
}

// Close unmounts the whole app now (every window, not only the one this App
// is scoped to), running the cleanups of its effects. The test does it when
// it ends; call it to test unmounting. Using the app afterwards fails the
// test. To test what the user closing a window does, use
// [App.RequestClose].
func (a *App) Close() {
	if a.sh.closed {
		return
	}
	a.checkOwedDamage()
	a.end()
}

// end unmounts the app: what Close does, and what Run does when the app
// quits (the cleanups of every window's effects run, children first).
func (a *App) end() {
	sh := a.sh
	sh.closed = true
	sh.stop()
	sh.stopStrings()
	a.host.Tree().Unmount()
	a.sh.audio.end()
	a.host.SetInstrument(false) // the node constructors stop capturing call stacks
	a.host.Window().Close()
	a.backend.Quit()
	a.checkReleased()
	a.flushDev()
}

// endIfQuitting ends the app, like Run returning, once it asked to quit
// (tela.Quit, or closing the main window without an OnClose), and reports
// whether the app is over.
func (a *App) endIfQuitting() bool {
	sh := a.sh
	if sh.closed {
		return true
	}
	if !a.backend.Quitting() {
		return false
	}
	sh.quit = true
	a.end()
	return true
}

// log collects a dev error.
func (a *App) log(msg string) {
	a.sh.mu.Lock()
	a.sh.logs = append(a.sh.logs, msg)
	a.sh.mu.Unlock()
}

// warn collects a dev warning.
func (a *App) warn(msg string) {
	a.sh.mu.Lock()
	a.sh.warns = append(a.sh.warns, msg)
	a.sh.mu.Unlock()
}

// flushDev reports the dev messages logged since the last call: errors
// fail the test in dev mode unless allowed ([AllowDev]) and are test logs
// otherwise; warnings are test logs.
func (a *App) flushDev() {
	a.tb.Helper()
	a.sh.mu.Lock()
	logs, warns := a.sh.logs, a.sh.warns
	a.sh.logs, a.sh.warns = nil, nil
	a.sh.mu.Unlock()
	for _, m := range logs {
		if a.dev && !a.devAllowed(m) {
			a.tb.Errorf("telatest: dev message: %s\n(telatest.AllowDev(%q) lets a test accept it)", m, firstLine(m))
		} else {
			a.tb.Logf("dev message: %s", m)
		}
	}
	for _, m := range warns {
		a.tb.Logf("dev warning: %s", m)
	}
}

func (a *App) devAllowed(m string) bool {
	for _, s := range a.cfg.allowDev {
		if strings.Contains(m, s) {
			return true
		}
	}
	return false
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	if len(line) > 40 {
		line = line[:40]
	}
	return line
}

// fatalf fails the test with a message, followed by the app's aria
// snapshot.
func (a *App) fatalf(format string, args ...any) {
	a.tb.Helper()
	a.tb.Fatalf("telatest: %s%s", fmt.Sprintf(format, args...), a.snapshotSuffix())
}

// snapshotSuffix returns the aria snapshot, indented, for error messages.
func (a *App) snapshotSuffix() string {
	if a.sh.closed || a.win.Closed() {
		return ""
	}
	snap := semantics.Snapshot(a.tree.Semantics())
	if snap == "" {
		return "\n\naria snapshot: (empty: nothing visible has a role or text)"
	}
	lines := strings.Split(snap, "\n")
	const maxLines = 60
	more := ""
	if len(lines) > maxLines {
		more = fmt.Sprintf("\n  ... (%d more lines)", len(lines)-maxLines)
		lines = lines[:maxLines]
	}
	return "\n\naria snapshot:\n  " + strings.Join(lines, "\n  ") + more
}

// mustRun fails the test when the app is over (it was closed or it quit).
func (a *App) mustRun() {
	a.tb.Helper()
	if a.sh.quit {
		a.tb.Fatalf("telatest: the app quit (tela.Quit, or closing the main window), which unmounted it; mount it again")
	}
	if a.sh.closed {
		a.tb.Fatalf("telatest: the app was closed (App.Close or the end of the test); mount it again")
	}
}

// mustBeOpen fails the test when the app is over or this App's window was
// closed.
func (a *App) mustBeOpen() {
	a.tb.Helper()
	a.mustRun()
	if a.win.Closed() {
		a.tb.Fatalf("telatest: the window %q was closed; get another one with App.Windows, App.Window(title) or App.WaitForWindow", a.win.Title())
	}
}

// ---------------------------------------------------------------------
// The clock and settling.

// deliver handles everything the backend has ready at the current time,
// and ends the app when that made it quit (a.sh.closed is then set).
func (a *App) deliver() {
	a.backend.Drain(a.host)
	a.endIfQuitting()
}

// drawn reports whether window w gets frames: the fake window manager
// paces neither hidden nor minimized windows. The host commits the builds
// and effects of their trees without frames (core.Host.PausedWork); their
// drawing waits until the window is shown.
func drawn(w *headless.Window) bool { return w.Visible() && !w.OSState().Minimized }

// workDue reports whether the app has work to do now: queued events, a
// frame owed, a commit owed to a window without frames, or a dirty tree in
// a window that is drawn.
func (a *App) workDue() bool {
	if a.backend.Pending() || a.host.NeedsFrame() {
		return true
	}
	if _, ok := a.host.PausedWork(); ok {
		return true
	}
	for _, w := range a.host.Windows() {
		if hw := w.(*headless.Window); drawn(hw) && a.host.TreeOf(w).Dirty() {
			return true
		}
	}
	return false
}

// pendingWork reports whether the app has work: queued events, a frame
// requested, or a dirty tree.
func (a *App) pendingWork() bool {
	if a.workDue() {
		return true
	}
	// A frame requested for the debug overlays alone (a fading flash, the
	// fps meter), or for infinite animations alone (a spinner, a pulse), or
	// for the goroutines that loop on Texture.NextFrame, or for canvases that
	// call RequestFrame, is not work the app must finish. Finite transitions
	// and animations are: settle advances the clock until they end.
	for _, w := range a.host.Windows() {
		hw := w.(*headless.Window)
		if !drawn(hw) || !hw.FrameRequested() {
			continue
		}
		if t := a.host.TreeOf(w); !t.DebugWantsFrame() && !t.OnlyEndlessAnimations() && !t.OnlyTextureFrames() && !t.OnlyCanvasFrames() {
			return true
		}
	}
	return a.soundEnding()
}

// sharpAt returns when the next box with will-change-transform that moved is
// drawn sharp again (ADR-359). Until then no frame is owed, but what the window
// shows is not final, as in the middle of a transition.
func (a *App) sharpAt() (at time.Duration, ok bool) {
	for _, w := range a.host.Windows() {
		if !drawn(w.(*headless.Window)) {
			continue
		}
		if d, has := a.host.TreeOf(w).PictureDeadline(); has && (!ok || d < at) {
			at, ok = d, true
		}
	}
	return at, ok
}

// nextDeadline returns the earliest deadline (a long press, a fade) of
// the trees of the app's windows.
func (a *App) nextDeadline() (at time.Duration, ok bool) {
	for _, w := range a.host.Windows() {
		if d, has := a.host.TreeOf(w).NextDeadline(); has && (!ok || d < at) {
			at, ok = d, true
		}
	}
	return at, ok
}

// nextStep returns how far settling moves the clock for the work the app
// waits for: to the next paced frame, or to the next paced commit of a
// window without frames (core.Host.PausedWork). It is 0 when some of that
// work is due now, or none waits: another round delivers it without moving
// the clock.
func (a *App) nextStep(now time.Duration) time.Duration {
	var step time.Duration
	if next, ok := a.backend.NextFrameTime(); ok {
		if next <= now {
			return 0
		}
		step = next - now
	}
	if at, ok := a.host.PausedWork(); ok {
		if at <= now {
			return 0
		}
		if step == 0 || at-now < step {
			step = at - now
		}
	}
	if step == 0 && a.soundEnding() {
		return a.backend.FrameInterval()
	}
	return step
}

// busyFrames is how many frames settle runs once the app has shown that it
// never goes quiet.
const busyFrames = 3

// settle runs the app until it is quiet: state updates applied, frames run
// (the clock advancing to each frame the window waits for) and animations
// and flings finished.
//
// An app that never goes quiet cannot be waited for, as in Playwright.
// That is decided in app time, so the machine's speed never changes it: a
// finite animation runs to its end however long its frames take in real
// time, and an app still requesting frames after the timeout of app time
// (an animation that never ends, a goroutine that sets state all the
// time) is given up on. Real time bounds only the rounds that do not move
// the clock (a stall: work to deliver but no frame to wait for, such as a
// goroutine that posts slow functions all the time). Either way settle
// logs it once and from then on runs only a few frames per call until a
// call finds the app quiet again.
func (a *App) settle() {
	a.tb.Helper()
	a.mustRun()
	a.backend.Wake() // posted functions and state set from other goroutines
	start := a.backend.Now()
	quietLimit := min(a.cfg.timeout, DefaultTimeout)
	limit := quietLimit
	if a.sh.busy {
		limit = busyFrames * a.backend.FrameInterval()
	}
	var st stall
	var asyncSince time.Time
	var sharp time.Duration // the sharp frame waited for (sharpAt)
	a.sh.audio.sys.Touch()
	for {
		a.syncSound()
		a.deliver()
		if a.sh.closed {
			return // the app quit
		}
		if a.sh.audio.sys.Busy() {
			continue
		}
		// The runs in flight are read before the work: a run queues its
		// result before it ends (core's endRun), so a run that ends between
		// the two reads leaves its result in pendingWork, never in neither.
		inFlight := !a.cfg.noSettle && (a.asyncInFlight() || a.texturesInTransit())
		pending := a.pendingWork()
		if at, ok := a.sharpAt(); pending || !ok {
			sharp = 0
		} else if sharp == 0 || at <= sharp {
			sharp, pending = at, true
		} // else it moved again on its own: it never stops
		if !pending {
			if inFlight {
				// A UseAsync run is on its goroutine and its result comes
				// in real time: wait for it, up to the timeout (ADR-307).
				if asyncSince.IsZero() {
					asyncSince = time.Now()
				}
				if time.Since(asyncSince) > a.cfg.timeout {
					if len(a.asyncRuns()) == 0 {
						a.fatalf("a frame of a texture was still being finished after %v of real time: settling waits for the goroutines that Tela starts to wait for a frame's Fence and to copy its pixels once the Fence returned, and this one has not ended.\n"+
							"A Fence of the app's own whose Wait returns only after the test does something, or a Wait that ignores its context, keeps it from ending: make Wait return when its context is done, or signal it", a.cfg.timeout)
					}
					a.fatalf("%s was still in flight after %v of real time: settling waits for the UseAsync runs of the app, and this one has not returned.\n"+
						"A function that never returns, or waits for something the test controls, keeps the app from settling: make it return when its context is done, "+
						"test the loading state with telatest.NoSettle(), which leaves the runs alone, or give a longer telatest.Timeout(d)",
						strings.Join(a.asyncRuns(), ", "), a.cfg.timeout)
				}
				time.Sleep(core.AsyncPollInterval)
				a.backend.Wake()
				continue
			}
			a.sh.busy = false
			break
		}
		now := a.backend.Now()
		step := a.nextStep(now)
		if step == 0 && sharp > now && !a.workDue() {
			step = sharp - now
		}
		if step == 0 {
			// Dirty or pending without a frame to wait for: another
			// round delivers it, without moving the clock.
			if st.tooLong(a, quietLimit) {
				if !a.sh.busy {
					a.tb.Logf("telatest: the app kept handling work for %v of real time without a frame to run: a goroutine that "+
						"posts functions or sets state all the time. Actions will not wait for it to go quiet; use App.Advance(d) to run a fixed time", quietLimit)
				}
				a.sh.busy = true
				break
			}
			a.backend.Wake()
			continue
		}
		st = stall{}
		if now+step-start > limit {
			if !a.sh.busy {
				a.tb.Logf("telatest: the app was still requesting frames after %v of app time: an endless animation, or a goroutine that "+
					"updates state all the time. Actions will not wait for it to go quiet; use App.Advance(d) to run a fixed time", quietLimit)
			}
			a.sh.busy = true
			break
		}
		a.passTime(step)
		a.backend.Wake()
	}
	a.flushDev()
}

// stall counts the consecutive rounds of settle and flush that do not move
// the clock, and when they began in real time.
type stall struct {
	rounds int
	since  time.Time
}

// tooLong records a round that does not move the clock and reports
// whether those rounds have lasted longer than limit in real time. A tree
// that stays dirty with nothing to deliver would spin forever: the 101st
// round in a row fails the test.
func (s *stall) tooLong(a *App, limit time.Duration) bool {
	a.tb.Helper()
	now := time.Now()
	if s.rounds == 0 {
		s.since = now
	}
	if s.rounds++; s.rounds > 100 {
		a.fatalf("the app did not settle: the tree reports pending work but no frame is requested (is the window zero-sized?)")
	}
	return now.Sub(s.since) > limit
}

// settleAfter settles the app after the events of an action (or at
// Mount): fully, or under [NoSettle] only the work due, leaving running
// animations where they are.
func (a *App) settleAfter() {
	a.tb.Helper()
	if a.cfg.noSettle {
		a.flush()
		return
	}
	a.settle()
}

// flush handles the work due without waiting for animations: the events
// queued, the state updates and the frames they request, advancing the
// clock only to those frames, until the tree has nothing left to do but
// the frames of running animations (NoSettle).
func (a *App) flush() {
	a.tb.Helper()
	a.mustRun()
	a.backend.Wake()
	start := a.backend.Now()
	limit := min(a.cfg.timeout, DefaultTimeout)
	var st stall
	a.sh.audio.sys.Touch()
	for {
		a.syncSound()
		a.deliver()
		if a.sh.closed {
			return // the app quit
		}
		if a.sh.audio.sys.Busy() {
			continue
		}
		if !a.workDue() {
			break
		}
		now := a.backend.Now()
		step := a.nextStep(now)
		if step == 0 {
			if st.tooLong(a, limit) {
				break // a goroutine that posts slow functions all the time
			}
			a.backend.Wake()
			continue
		}
		st = stall{}
		if now+step-start > limit {
			break // a goroutine that sets state all the time (app time, as settle)
		}
		a.passTime(step)
		a.backend.Wake()
	}
	a.flushDev()
}

// advance moves the app clock forward by d, running every frame and
// deadline (a long press, scrollbars starting to fade) on the way.
func (a *App) advance(d time.Duration) {
	a.tb.Helper()
	if a.sh.closed {
		return
	}
	// The frames of the clock's moves pace the goroutines that loop on
	// Texture.NextFrame, which the frames of settling do not (texture.go).
	a.sh.tex.releasing.Add(1)
	defer a.sh.tex.releasing.Add(-1)
	a.askTextureFrames()
	target := a.backend.Now() + d
	a.backend.Wake() // let the deadlines that are already due fire
	a.sh.audio.sys.Touch()
	for {
		a.syncSound()
		a.deliver()
		if a.sh.closed {
			return // the app quit
		}
		a.syncSound() // what it woke starts now, not a step later
		now := a.backend.Now()
		if now >= target {
			a.refreshSound()
			break
		}
		next := target
		if t, ok := a.backend.NextFrameTime(); ok && t > now && t < next {
			next = t
		}
		if t, ok := a.nextDeadline(); ok && t > now && t < next {
			next = t
		}
		if t, ok := a.host.PausedWork(); ok && t > now && t < next {
			next = t // a paced commit of a window without frames
		}
		a.passTime(a.soundStep(next - now))
		a.backend.Wake()
	}
	a.flushDev()
}

// Advance runs the app's clock forward by d: the frames, animations,
// scroll animations and flings, long-press timers and other deadlines that
// fall within d happen in order, each frame at its own time. It does not
// settle the app afterwards: work requested at the very end is handled by
// the next action, expectation or Advance.
func (a *App) Advance(d time.Duration) {
	a.tb.Helper()
	a.mustRun()
	if d < 0 {
		a.tb.Fatalf("telatest: Advance(%v): the clock cannot go backwards; pass a positive duration such as 300*time.Millisecond", d)
	}
	a.advance(d)
}

// idle lets time pass between two checks of a wait (ADR-311): app time
// for what the app has on its clock, and a moment of real time for other
// goroutines (a UseGo, a ticker that sets state) to run.
//
// The clock moves one frame while work is due or a frame is owed (an
// animation), or, when nothing is due before it, to the app's next
// deadline (a UseTimeout or UseInterval, a long press, a fade), so that a
// wait for a long timer takes a few tries, not one per frame (ADR-307).
// The caret's blink is not such a deadline (core.Tree.NextWaitDeadline),
// and with nothing on the clock the clock stays where it is: what the
// check waits for comes from a goroutine, in real time, and a clock moved
// once per failed try would leave the caret in a blink phase that depends
// on the machine's speed. Blinks on the way to a deadline still run.
func (a *App) idle(round int) {
	if step, ok := a.idleStep(); ok {
		a.advance(step)
	}
	if round < 50 {
		runtime.Gosched()
	} else {
		time.Sleep(time.Millisecond)
	}
}

// idleStep reports how far idle moves the clock: false when nothing on
// the app's clock is due or owed.
func (a *App) idleStep() (time.Duration, bool) {
	frame := a.backend.FrameInterval()
	due := a.workDue()
	if !due {
		if a.soundPlaying() {
			return soundWait, true
		}
		if at, ok := a.nextWaitDeadline(); ok {
			return max(at-a.backend.Now(), frame), true
		}
	}
	if _, owed := a.backend.NextFrameTime(); due || owed || a.texturesParked() {
		return frame, true
	}
	return 0, false
}

// nextWaitDeadline is nextDeadline without the caret's blink
// (core.Tree.NextWaitDeadline).
func (a *App) nextWaitDeadline() (at time.Duration, ok bool) {
	for _, w := range a.host.Windows() {
		if d, has := a.host.TreeOf(w).NextWaitDeadline(); has && (!ok || d < at) {
			at, ok = d, true
		}
	}
	return at, ok
}

// settleQuery brings the app up to date for a query or an expectation:
// fully, or under [NoSettle] only the work due, so that reading the app
// never moves its animations (ADR-097).
func (a *App) settleQuery() {
	a.tb.Helper()
	if a.cfg.noSettle {
		a.flush()
		return
	}
	a.settle()
}

// waitFor is wait for expectations and queries: the app is settled before
// each try, but under [NoSettle] only the work due is handled.
func (a *App) waitFor(check func() (done bool, why string)) {
	a.tb.Helper()
	a.wait(a.settleQuery, check)
}

// waitSettled is wait for the target of an action, which settles the app
// fully even under [NoSettle]: the animations an earlier step started end
// before the action acts (ADR-080).
func (a *App) waitSettled(check func() (done bool, why string)) {
	a.tb.Helper()
	a.wait(a.settle, check)
}

// wait calls settle and then check until check reports done, or fails the
// test with the message check returned at the timeout. A failed try lets
// time pass before the next (idle). A check that cannot succeed by waiting
// fails the test itself.
func (a *App) wait(settle func(), check func() (done bool, why string)) {
	a.tb.Helper()
	a.waitIn(true, settle, check)
}

// waitIn is wait; with live, the app and this App's window must stay open
// while waiting (a wait for the end of the window or the app is not live).
func (a *App) waitIn(live bool, settle func(), check func() (done bool, why string)) {
	a.tb.Helper()
	deadline := time.Now().Add(a.cfg.timeout)
	for round := 0; ; round++ {
		if live || !a.sh.closed {
			settle()
		}
		if live {
			a.mustBeOpen()
		}
		done, why := check()
		if done {
			return
		}
		if time.Now().After(deadline) {
			a.fatalf("%s\n(waited %v)", why, a.cfg.timeout)
		}
		a.idle(round)
	}
}

// WaitFor waits until cond reports true, settling the app and letting
// time pass between tries, until the timeout (see [Timeout]): a moment of
// real time, and the app's clock runs a frame, or to the app's next
// deadline (a UseTimeout) when nothing is due before it; with nothing on
// the clock (a caret's blink does not count) the clock stays put. Under
// [NoSettle] the first try handles only the work due, and the clock moves
// only between failed tries. It is for
// conditions the locators cannot see:
// a value computed from [App.Bounds], or Go state that a goroutine sets.
// what names the condition in the failure message ("the progress bar
// reached 3 s"). cond runs on the test goroutine.
func (a *App) WaitFor(what string, cond func() bool) {
	a.tb.Helper()
	a.mustBeOpen()
	a.waitFor(func() (bool, string) {
		a.tb.Helper()
		if cond() {
			return true, ""
		}
		return false, "timed out waiting for " + what
	})
}

// ---------------------------------------------------------------------
// Inspection.

// Screenshot returns a copy of the window's content, in physical pixels
// (the logical size times the scale), after settling the app; with
// [NoSettle], the content at the current time, running animations where
// they are.
func (a *App) Screenshot() *image.RGBA {
	a.tb.Helper()
	a.mustBeOpen()
	a.settleAfter()
	a.mustBeOpen() // the settle may have quit the app or closed the window
	img := a.win.Frame()
	if img == nil {
		a.fatalf("%s", a.noFrameMessage())
	}
	return img
}

// noFrameMessage explains why the window has no frame.
func (a *App) noFrameMessage() string {
	switch {
	case !a.win.Visible():
		return "the window has not presented a frame: it is hidden, and the fake window manager gives hidden windows no frames; show it first (a Show request of the app, or the app's own Hidden state)"
	case a.win.OSState().Minimized:
		return "the window has not presented a frame: it is minimized, and the fake window manager gives minimized windows no frames; restore it first with App.Restore or App.BringToFront"
	}
	return "the window has not presented a frame yet (is the window zero-sized?)"
}

// AriaSnapshot returns the app's semantics tree as a Playwright aria
// snapshot, the YAML that `tela inspect` prints without its [src=...]
// ([App.AriaSnapshotSources] has them) nor a trailing newline, after
// settling the app (under [NoSettle], handling only the work due: running
// animations stay where they are). For a counter:
//
//	snap := app.AriaSnapshot()
//	// - heading "Count: 1" [level=1]
//	// - button "Increment"
func (a *App) AriaSnapshot() string {
	a.tb.Helper()
	a.mustBeOpen()
	a.settleQuery()
	a.mustBeOpen()
	return semantics.Snapshot(a.tree.Semantics())
}

// Stats returns the work counters of the app's tree, after settling it
// (under [NoSettle], handling only the work due).
func (a *App) Stats() Stats {
	a.tb.Helper()
	a.mustBeOpen()
	a.settleQuery()
	return a.tree.Stats()
}

// Cursor returns the CSS name of the mouse cursor the window shows ("default",
// "pointer", "not-allowed"...), after settling the app (under [NoSettle],
// handling only the work due).
func (a *App) Cursor() string {
	a.tb.Helper()
	a.mustBeOpen()
	a.settleQuery()
	return a.win.Cursor().String()
}

// SelectedText returns the text selected in the window outside text
// fields, as copying it gives it (what getSelection().toString() returns
// in a browser), "" when nothing is selected, after settling the app
// (under [NoSettle], handling only the work due). Select text with
// [App.DragFromTo], double and triple clicks, or Ctrl+A ([App.Press]); a
// text field's selection is its own ([App.ExpectValue] and the field's
// ref).
func (a *App) SelectedText() string {
	a.tb.Helper()
	a.mustBeOpen()
	a.settleQuery()
	return a.tree.SelectedText()
}

// Now returns the app's clock: the time since the window was created, as
// moved by waits and [App.Advance].
func (a *App) Now() time.Duration { return a.backend.Now() }
