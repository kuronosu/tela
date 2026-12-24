//go:build android && cgobindings

package android

import (
	"errors"
	"time"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/loop"
)

// Backend is Android's. See the package documentation.
type Backend struct {
	loop    *loop.Loop[*Window]
	start   time.Time
	win     *Window
	refresh time.Duration
	dark    bool
	ran     bool
	clip    clipboard

	// The surface of the Activity, which may come before the window.
	shown   bool
	metrics platform.Metrics
	focused bool
}

var _ platform.Backend = (*Backend)(nil)

// New returns the backend of the Activity that loaded the program.
func New() (platform.Backend, error) {
	b := &Backend{start: time.Now()}
	host.mu.Lock()
	b.dark = host.dark
	host.mu.Unlock()
	b.clip.b = b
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
	return platform.SystemSettings{DarkMode: b.dark, LightMode: !b.dark}
}

// Clipboard: see platform.Backend. It is the app's own for now.
func (b *Backend) Clipboard() platform.Clipboard { return &b.clip }

// Desktop: see platform.Backend.
func (b *Backend) Desktop() platform.Desktop { return platform.UnsupportedDesktop{} }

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
	if b.ran {
		panic("android: Run called twice; a Backend runs one event loop")
	}
	b.ran = true
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for !b.loop.Quitting() {
		for _, f := range host.take() {
			f(b)
		}
		if b.loop.Deliver(h) > 0 {
			continue
		}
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

func (b *Backend) setDark(dark bool) {
	if b.dark != dark {
		b.dark = dark
		b.loop.Enqueue(nil, platform.SettingsEvent{Settings: b.Settings()})
	}
}

// surfaceChanged follows the Activity's surface: shown is false while the
// app is in the background, which leaves it without one.
func (b *Backend) surfaceChanged(shown bool, w, h int, scale float64) {
	if shown {
		m := platform.Metrics{Size: platform.LogicalSize(imagePoint(w, h), scale), Scale: scale}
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
}

func (b *Backend) focus(focused bool) {
	b.focused = focused
	b.tellFocus()
}

// tellFocus gives the window the Activity's focus, once it has a size.
func (b *Backend) tellFocus() {
	if w := b.window(); w != nil && b.metrics.Scale != 0 && w.focused != b.focused {
		w.focused = b.focused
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
	if a == platform.PointerUp {
		// A tap on a field that has the focus already brings back a keyboard
		// the user put away.
		b.loop.Post(func() {
			if w.text != nil {
				host.ask(flagShowKeys, flagHideKeys)
			}
		})
	}
}

func (b *Backend) key(e platform.KeyEvent) {
	if w := b.window(); w != nil {
		e.Time = b.Now()
		b.loop.Enqueue(w, e)
	}
}

// imeText: see Shim.ime.
func (b *Backend) imeText(kind int, s string) {
	w := b.window()
	if w == nil || w.text == nil {
		return
	}
	switch kind {
	case 0:
		if s == "\n" {
			// The core takes a key during a composition for the input
			// method's, so the word is committed first.
			b.imeText(2, "")
			for _, a := range []platform.KeyAction{platform.KeyPress, platform.KeyRelease} {
				b.key(platform.KeyEvent{Action: a, Code: platform.CodeEnter, Key: platform.KeyEnter})
			}
			return
		}
		if s == "" && w.preedit == "" {
			return
		}
		w.preedit = ""
		b.loop.Enqueue(w, platform.IMEEvent{Commit: s})
	case 1:
		if s != w.preedit {
			w.preedit = s
			b.loop.Enqueue(w, platform.IMEEvent{Preedit: s, CursorStart: len(s), CursorEnd: len(s)})
		}
	case 2:
		if w.preedit != "" {
			s, w.preedit = w.preedit, ""
			b.loop.Enqueue(w, platform.IMEEvent{Commit: s})
		}
	}
}

func (b *Backend) imeDelete(before, after int) {
	w := b.window()
	if w == nil || w.text == nil {
		return
	}
	e := platform.IMEEvent{Preedit: w.preedit, CursorStart: len(w.preedit), CursorEnd: len(w.preedit)}
	if s := w.text.Surrounding; s != nil {
		lo, hi := min(s.Cursor, s.Anchor), max(s.Cursor, s.Anchor)
		e.DeleteBefore, e.DeleteAfter = utf16Tail(s.Text[:lo], before), utf16Head(s.Text[hi:], after)
	} else if before > 0 {
		e.DeleteBefore = utf8.RuneLen('x') // a password: a character at a time
	}
	if e.DeleteBefore != 0 || e.DeleteAfter != 0 {
		b.loop.Enqueue(w, e)
	}
}
