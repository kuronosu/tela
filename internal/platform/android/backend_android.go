//go:build android && cgobindings

package android

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/keyboard"
	"github.com/kuronosu/tela/internal/platform/internal/loop"
	"github.com/kuronosu/tela/internal/platform/internal/network"
	"github.com/kuronosu/tela/internal/platform/internal/notes"
	"github.com/kuronosu/tela/internal/platform/internal/userfiles"
)

// Backend is Android's. See the package documentation.
type Backend struct {
	loop    *loop.Loop[*Window]
	start   time.Time
	win     *Window
	refresh time.Duration
	look    platform.SystemSettings
	handler platform.Handler
	clip    clipboard
	text    textSync      // text_android.go
	held    keyboard.Held // the keys that are down
	network network.State
	follows bool             // the Activity was asked for the network
	share   sharing          // desktop_android.go
	copies  *userfiles.Place // dialogs_android.go
	dialog  dialog
	saved   saved
	notes   notes.State // notify_android.go
	noted   string      // the prefix of their names, of this run

	// back is how far a Back is (goBack): 0 for none, else the next event
	// of backKeys, a press and a release for each; backUsed: the app used
	// the last press.
	back     int
	backUsed bool
	pressed  platform.PointerEvent // the last press of a finger

	access accessBridge // access_android.go

	// The surface of the Activity, which may come before the window.
	shown   bool
	metrics platform.Metrics
	covered covered
	focused bool
}

// covered is what the system has over the window, in pixels: the bars and the
// cutout along its edges, and the keyboard.
type covered struct{ left, top, right, bottom, keyboard int32 }

var _ platform.Backend = (*Backend)(nil)

// New returns the backend of the Activity that loaded the program.
func New() (platform.Backend, error) {
	b := &Backend{start: time.Now()}
	host.mu.Lock()
	b.look = host.look
	host.mu.Unlock()
	b.clip.b = b
	b.copies = userfiles.NewPlace(os.TempDir())
	b.notes = notes.State{Ask: b.askNotes, Event: func(e platform.NotificationEvent) { b.loop.Enqueue(nil, e) }}
	b.noted = fmt.Sprintf("tela.%d.", b.start.UnixNano())
	b.loop = loop.New(loop.Options[*Window]{
		Now:     b.Now,
		Notify:  host.signal,
		Pace:    b.pace,
		Refresh: func(*Window) time.Duration { return b.refresh },
	})
	return b, nil
}

// Name returns "android".
func (b *Backend) Name() string { return "android" }

// Now: see platform.Backend.
func (b *Backend) Now() time.Duration { return time.Since(b.start) }

// Wake: see platform.Backend.
func (b *Backend) Wake() { b.loop.Wake() }

// Quit: see platform.Backend.
func (b *Backend) Quit() { b.loop.Quit() }

// Settings: see platform.Backend.
func (b *Backend) Settings() platform.SystemSettings {
	return b.look
}

// Clipboard: see platform.Backend.
func (b *Backend) Clipboard() platform.Clipboard { return &b.clip }

// Desktop: see platform.Backend.
func (b *Backend) Desktop() platform.Desktop { return desktop{b: b} }

// NewWindow: see platform.Backend. An Activity has one window, so the layers
// above draw dialogs inside it.
func (b *Backend) NewWindow(opts platform.WindowOptions) (platform.Window, error) {
	opts = opts.Resolve()
	if b.win != nil && !b.win.Closed() {
		return nil, errors.Join(errors.New("android: an app has one window"), platform.ErrUnsupported)
	}
	w := &Window{b: b, visible: !opts.Hidden}
	b.win = w
	b.loop.Add(w)
	b.place()
	return w, nil
}

// Run: see platform.Backend.
func (b *Backend) Run(h platform.Handler) error {
	if h == nil {
		panic("android: Run called with a nil Handler")
	}
	if b.handler != nil {
		panic("android: Run called twice; a Backend runs one event loop")
	}
	b.handler = h
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for !b.loop.Quitting() {
		for _, f := range host.take() {
			f(b)
		}
		if b.loop.Deliver(h) > 0 {
			continue
		}
		if b.answerBack() {
			continue
		}
		b.syncText()
		at, ok := b.loop.Pace()
		if b.loop.Ready() { // after Pace: a frame may become due between the two
			continue
		}
		var due <-chan time.Time
		if ok {
			timer.Reset(max(at-b.Now(), 0))
			due = timer.C
		} else {
			timer.Stop()
		}
		select {
		case <-host.notify:
		case <-due:
		}
	}
	if b.win != nil {
		b.win.Close()
	}
	b.loop.Discard()
	return nil
}

// pace asks for the display's next frame.
func (b *Backend) pace(w *Window, _ time.Duration) bool {
	w.VsyncRequested()
	host.ask(flagFrame, 0)
	return true
}

func (b *Backend) vsync(period time.Duration) {
	b.refresh = period
	if w := b.window(); w != nil && w.VsyncPending() {
		w.VsyncDone()
	}
}

// window is the open window, or nil.
func (b *Backend) window() *Window {
	if b.win == nil || b.win.Closed() {
		return nil
	}
	return b.win
}

func (b *Backend) setLook(look platform.SystemSettings) {
	if b.look != look {
		b.look = look
		b.loop.Enqueue(nil, platform.SettingsEvent{Settings: look})
	}
}

// newMetrics returns the metrics of a surface of w x h pixels, with what
// covers it.
func (b *Backend) newMetrics(w, h int, scale float64) platform.Metrics {
	dp := func(px int32) float32 { return float32(float64(max(px, 0)) / scale) }
	c := &b.covered
	return platform.Metrics{Size: platform.LogicalSize(imagePoint(w, h), scale), Scale: scale,
		Safe:     platform.Insets{Top: dp(c.top), Right: dp(c.right), Bottom: dp(c.bottom), Left: dp(c.left)},
		Keyboard: dp(c.keyboard)}
}

// insetsChanged follows the bars and the keyboard. Before the surface has a
// size it only keeps them.
func (b *Backend) insetsChanged(c covered) {
	if b.covered == c {
		return
	}
	b.covered = c
	if b.metrics.Scale == 0 {
		return
	}
	m := b.newMetrics(0, 0, b.metrics.Scale)
	b.metrics.Safe, b.metrics.Keyboard = m.Safe, m.Keyboard
	if w := b.window(); w != nil {
		b.loop.Enqueue(w, platform.InsetsEvent{Safe: m.Safe, Keyboard: m.Keyboard})
	}
}

// surfaceChanged follows the Activity's surface: shown is false while the
// app is in the background, which leaves it without one.
func (b *Backend) surfaceChanged(shown bool, w, h int, scale float64) {
	if shown {
		m := b.newMetrics(w, h, scale)
		if b.shown && b.metrics == m {
			// Another surface of the same size has none of the pixels.
			if win := b.window(); win != nil {
				b.loop.Enqueue(win, platform.ConfigureEvent{Metrics: m})
			}
			return
		}
		b.metrics = m
	}
	b.shown = shown
	b.place()
}

// place gives the window the surface's size and state.
func (b *Backend) place() {
	w := b.window()
	if w == nil {
		return
	}
	if b.metrics.Scale == 0 {
		return // no surface yet: the window waits for its first size
	}
	b.loop.Enqueue(w, platform.ConfigureEvent{Metrics: b.metrics})
	b.tellFocus()
	w.updateState()
	b.syncAccess()
}

func (b *Backend) focus(focused bool) {
	b.focused = focused
	b.tellFocus()
}

// tellFocus gives the window the Activity's focus, once it has a size.
func (b *Backend) tellFocus() {
	if w := b.window(); w != nil && b.metrics.Scale != 0 && w.focused != b.focused {
		w.focused = b.focused
		if !w.focused {
			for _, e := range b.held.ReleaseAll(b.Now()) {
				b.loop.Enqueue(w, e)
			}
		}
		b.loop.Enqueue(w, platform.FocusEvent{Focused: b.focused})
	}
}

func (b *Backend) touch(a platform.PointerAction, id int32, x, y float32, at time.Time) {
	w := b.window()
	if w == nil || b.metrics.Scale == 0 {
		return
	}
	s := float32(b.metrics.Scale)
	e := platform.PointerEvent{Action: a, Kind: platform.PointerTouch, ID: platform.PointerID(id + 1),
		Pos: platform.Point{X: x / s, Y: y / s}, Time: max(at.Sub(b.start), 0)}
	switch a {
	case platform.PointerDown:
		e.Button, e.Buttons = platform.ButtonPrimary, platform.ButtonPrimary.Mask()
	case platform.PointerMove:
		e.Buttons = platform.ButtonPrimary.Mask()
	case platform.PointerUp:
		e.Button = platform.ButtonPrimary
	}
	b.loop.QueuePointer(w, e)
	const slop = 18 // of a tap: a scroll leaves the keyboard as it is
	if a == platform.PointerDown {
		b.pressed = e
	} else if d := b.pressed; a == platform.PointerUp && d.ID == e.ID && max(d.Pos.X-e.Pos.X, e.Pos.X-d.Pos.X, d.Pos.Y-e.Pos.Y, e.Pos.Y-d.Pos.Y) <= slop {
		// A tap on a field that has the focus already brings back a keyboard
		// the user put away.
		b.loop.Post(func() {
			if w.text != nil {
				host.ask(flagShowKeys, flagHideKeys)
			}
		})
	}
}
